package allocation_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"docnumhub/internal/allocation"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
	"docnumhub/internal/testutil"
)

func seedTemplate(t *testing.T, db *store.DB, wsID, format string, year, start int64, blocks string) string {
	t.Helper()
	id := platform.UUID()
	now := platform.NowMillis()
	if _, err := db.Exec(`INSERT INTO number_templates(id, workspace_id, code, name, year, format_template, format_blocks, start_number, status, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?, 'active', ?, ?)`, id, wsID, "C"+id[:8], "模板"+id[:4], year, format, blocks, start, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO number_sequences(workspace_id, template_id, next_number) VALUES (?,?,?)", wsID, id, start-1); err != nil {
		t.Fatal(err)
	}
	return id
}

func isCode(err error, code string) bool {
	var ae *platform.AppError
	return errors.As(err, &ae) && ae.Code == code
}

func TestConcurrentTakeFiftyApplicantsUniqueNumbers(t *testing.T) {
	db, _ := testutil.NewDB(t)
	svc := allocation.NewService(db)
	ws := testutil.CreateWorkspace(t, db, "并发办公室")
	tpl := seedTemplate(t, db, ws, "并发〔[YEAR:2026]〕[x]号", 2026, 1, `[{"type":"text","value":"并发〔"},{"type":"year","value":2026},{"type":"text","value":"〕"},{"type":"number"},{"type":"text","value":"号"}]`)

	const N = 50
	results := make([]*allocation.TakeResult, N)
	errs := make([]error, N)
	var wg sync.WaitGroup
	startGate := make(chan struct{})
	for i := 0; i < N; i++ {
		uid := testutil.CreateUser(t, db, fmt.Sprintf("user%d", i), false)
		testutil.AddMember(t, db, ws, uid)
		wg.Add(1)
		go func(i int, uid string) {
			defer wg.Done()
			<-startGate
			results[i], errs[i] = svc.Take(context.Background(), ws, tpl, fmt.Sprintf("conc-key-%08d", i), allocation.Actor{UserID: uid})
		}(i, uid)
	}
	close(startGate)
	wg.Wait()

	seenNum := map[int64]bool{}
	seenID := map[string]bool{}
	for i := 0; i < N; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d take error: %v", i, errs[i])
		}
		if seenNum[results[i].Number] || seenID[results[i].ID] {
			t.Fatalf("duplicate number or application id at %d: %+v", i, results[i])
		}
		seenNum[results[i].Number] = true
		seenID[results[i].ID] = true
	}
	var pendingCount, reservedCount int
	_ = db.QueryRow("SELECT COUNT(*) FROM applications WHERE workspace_id=? AND status='pending'", ws).Scan(&pendingCount)
	_ = db.QueryRow("SELECT COUNT(*) FROM document_numbers WHERE workspace_id=? AND status='reserved'", ws).Scan(&reservedCount)
	if pendingCount != N || reservedCount != N {
		t.Fatalf("expected %d pending and reserved, got %d/%d", N, pendingCount, reservedCount)
	}
}

func TestIdempotentReplayAfterDisableAndNewTakeBlocked(t *testing.T) {
	db, _ := testutil.NewDB(t)
	svc := allocation.NewService(db)
	ws := testutil.CreateWorkspace(t, db, "幂等办公室")
	uid := testutil.CreateUser(t, db, "memberA", false)
	testutil.AddMember(t, db, ws, uid)
	tpl := seedTemplate(t, db, ws, "幂等〔[YEAR:2026]〕[x]", 2026, 1, `[{"type":"year","value":2026},{"type":"number"}]`)

	first, err := svc.Take(context.Background(), ws, tpl, "idem-key-123456", allocation.Actor{UserID: uid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE number_templates SET status='disabled' WHERE id=?", tpl); err != nil {
		t.Fatal(err)
	}
	replay, err := svc.Take(context.Background(), ws, tpl, "idem-key-123456", allocation.Actor{UserID: uid})
	if err != nil || !replay.Replay || replay.ID != first.ID {
		t.Fatalf("replay failed after template disable: %+v err=%v", replay, err)
	}
	_, err = svc.Take(context.Background(), ws, tpl, "idem-key-999999", allocation.Actor{UserID: uid})
	if !isCode(err, "TEMPLATE_DISABLED") {
		t.Fatalf("expected TEMPLATE_DISABLED for new key, got %v", err)
	}
}

func TestCrossTemplateDisplayCollisionBlockedAndNeverReused(t *testing.T) {
	db, _ := testutil.NewDB(t)
	svc := allocation.NewService(db)
	ws := testutil.CreateWorkspace(t, db, "冲突办公室")
	uid := testutil.CreateUser(t, db, "collider", false)
	testutil.AddMember(t, db, ws, uid)
	// 两个不同 format_template：YEAR+x 与 x+YEAR，在 number=2026 时均渲染 "20262026"。
	t1 := seedTemplate(t, db, ws, "[YEAR:2026][x]", 2026, 2026, `[{"type":"year","value":2026},{"type":"number"}]`)
	t2 := seedTemplate(t, db, ws, "[x][YEAR:2026]", 2026, 2026, `[{"type":"number"},{"type":"year","value":2026}]`)

	r1, err := svc.Take(context.Background(), ws, t1, "t1-first-2026", allocation.Actor{UserID: uid})
	if err != nil || r1.Number != 2026 || r1.DisplaySnapshot != "20262026" {
		t.Fatalf("t1 unexpected result %+v err=%v", r1, err)
	}
	r2, err := svc.Take(context.Background(), ws, t2, "t2-first-2026", allocation.Actor{UserID: uid})
	if err != nil {
		t.Fatalf("t2 take error: %v", err)
	}
	if r2.Number != 2027 || r2.DisplaySnapshot != "20272026" {
		t.Fatalf("expected skip colliding 2026 and allocate 2027, got %+v", r2)
	}
	var blockedCount int
	_ = db.QueryRow("SELECT COUNT(*) FROM document_numbers WHERE template_id=? AND number=2026 AND status='blocked' AND display_snapshot IS NULL", t2).Scan(&blockedCount)
	if blockedCount != 1 {
		t.Fatalf("expected 1 blocked row with NULL snapshot for t2 number 2026, got %d", blockedCount)
	}
	// 取消 t1 也不会让 2026 从 t2 的阻塞记录被复用，同时审计存在 blocked 记录。
	_, _ = svc.Cancel(context.Background(), ws, r1.ID, allocation.Actor{UserID: uid})
	var blockAudits int
	_ = db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE workspace_id=? AND action='number_blocked_display_conflict'", ws).Scan(&blockAudits)
	if blockAudits != 1 {
		t.Fatalf("expected 1 conflict block audit, got %d", blockAudits)
	}
}

func TestApproveVsCancelMutualExclusion(t *testing.T) {
	db, _ := testutil.NewDB(t)
	svc := allocation.NewService(db)
	ws := testutil.CreateWorkspace(t, db, "互斥办公室")
	uid := testutil.CreateUser(t, db, "applicant", false)
	rev := testutil.CreateUser(t, db, "reviewer1", false)
	testutil.AddMember(t, db, ws, uid)
	testutil.AddMember(t, db, ws, rev, "reviewer")
	tpl := seedTemplate(t, db, ws, "互斥[x]", 2026, 1, `[{"type":"number"}]`)

	app, err := svc.Take(context.Background(), ws, tpl, "mutex-key-0001", allocation.Actor{UserID: uid})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var apErr, caErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, apErr = svc.Approve(context.Background(), ws, app.ID, "ok", allocation.Actor{UserID: rev})
	}()
	go func() {
		defer wg.Done()
		_, caErr = svc.Cancel(context.Background(), ws, app.ID, allocation.Actor{UserID: uid})
	}()
	wg.Wait()
	if (apErr == nil) == (caErr == nil) {
		t.Fatalf("expected exactly one winner: approveErr=%v cancelErr=%v", apErr, caErr)
	}
	loser := apErr
	if apErr == nil {
		loser = caErr
	}
	if !isCode(loser, "APPLICATION_STATE_CONFLICT") {
		t.Fatalf("loser should receive APPLICATION_STATE_CONFLICT, got %v", loser)
	}

	// 超管没有 membership 时即使调用申请或审核也必须被拒绝。
	superID := testutil.CreateUser(t, db, "rootUser", true)
	_, err = svc.Take(context.Background(), ws, tpl, "super-nomember1", allocation.Actor{UserID: superID, IsSuperAdmin: true})
	if !isCode(err, "MEMBERSHIP_REQUIRED") {
		t.Fatalf("super admin without membership Take should fail, got %v", err)
	}
	app2, _ := svc.Take(context.Background(), ws, tpl, "member-second-key", allocation.Actor{UserID: uid})
	_, err = svc.Approve(context.Background(), ws, app2.ID, "", allocation.Actor{UserID: superID, IsSuperAdmin: true})
	if !isCode(err, "MEMBERSHIP_REQUIRED") {
		t.Fatalf("super admin without membership approve should fail, got %v", err)
	}
	// 普通成员无 reviewer 角色不能审核。
	_, err = svc.Approve(context.Background(), ws, app2.ID, "", allocation.Actor{UserID: uid})
	if !isCode(err, "REVIEWER_REQUIRED") {
		t.Fatalf("member without reviewer approve should fail, got %v", err)
	}
	// 超管无 reviewer 角色（仅 membership）也不能审核。
	testutil.AddMember(t, db, ws, superID)
	_, err = svc.Approve(context.Background(), ws, app2.ID, "", allocation.Actor{UserID: superID, IsSuperAdmin: true})
	if !isCode(err, "REVIEWER_REQUIRED") {
		t.Fatalf("super admin with membership but no reviewer should fail, got %v", err)
	}
}

var _ = store.QueueTimeoutError{}
