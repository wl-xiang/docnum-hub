package exporter_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"docnumhub/internal/exporter"
	"docnumhub/internal/platform"
	"docnumhub/internal/testutil"
)

func TestExportFormulaInjectionAndKeysetPaginationAndRetention(t *testing.T) {
	db, cfg := testutil.NewDB(t)
	cfg.ExportDefaultRetention = 2
	ws := testutil.CreateWorkspace(t, db, "导出测试办公室")
	uid := testutil.CreateUser(t, db, "exporterUser", false)
	tpl := platform.UUID()
	now := platform.NowMillis()
	if _, err := db.Exec(`INSERT INTO number_templates(id, workspace_id, code, name, year, format_template, format_blocks, start_number, status, created_at, updated_at)
VALUES (?,?,?,?,2026,'[x]','[]',1,'active',?,?)`, tpl, ws, "EXPTPL", "=危险模板名", now, now); err != nil {
		t.Fatal(err)
	}

	const totalRows = 1150
	baseTime := now - 100000
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO applications(id, workspace_id, template_id, applicant_id, number, display_snapshot, template_format_snapshot, placeholder_snapshots, template_name_snapshot, template_year, status, review_comment, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,2026,'approved','=审核公式',?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= totalRows; i++ {
		// 每 3 条共享同一个 created_at 毫秒值，随机 UUID 顺序混乱，用来验证 (created_at,id) 复合游标不漏不重。
		ts := baseTime + int64(i/3)
		if _, err := stmt.Exec(platform.UUID(), ws, tpl, uid, i, fmt.Sprintf("=HYPERLINK-%d", i), "fmt", "{}", "=危险模板名", ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// 保留份数设为 1 以验证超额清理只清文件不删记录。
	_, _ = db.Exec("UPDATE workspace_settings SET export_retention_count=1 WHERE workspace_id=?", ws)

	m := exporter.NewManager(db.DB, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop(context.Background())

	job, created, err := m.Enqueue(ctx, ws, "manual", exporter.Filter{Status: "approved"}, uid)
	if err != nil || !created {
		t.Fatalf("enqueue failed: created=%v err=%v", created, err)
	}
	// 同一工作区存在进行中任务时重复入队返回 created=false 且不报新任务。
	jobDup, createdDup, err := m.Enqueue(ctx, ws, "manual", exporter.Filter{}, uid)
	if err != nil || createdDup || jobDup.ID != job.ID {
		t.Fatalf("expected idempotent active-job dedup, got %+v created=%v err=%v", jobDup, createdDup, err)
	}

	var final *exporter.Job
	for i := 0; i < 60; i++ {
		time.Sleep(100 * time.Millisecond)
		final, err = m.GetJob(ctx, ws, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if final.Status == "succeeded" || final.Status == "failed" {
			break
		}
	}
	if final.Status != "succeeded" {
		t.Fatalf("export failed or timed out: %+v", final)
	}
	if final.RowCount != totalRows {
		t.Fatalf("expected %d rows (no loss across keyset pages), got %d", totalRows, final.RowCount)
	}

	path, _, err := m.FileForDownload(ctx, ws, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatalf("open generated xlsx: %v", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != totalRows+1 {
		t.Fatalf("expected header + %d rows, got %d", totalRows, len(rows))
	}
	// 模板名和渲染文号、审核意见以 = 开头，必须全部被单引号中和且不是公式。
	if !strings.HasPrefix(rows[1][1], "'=") || !strings.HasPrefix(rows[1][2], "'=") || !strings.HasPrefix(rows[1][9], "'=") {
		t.Fatalf("formula injection not neutralized: %v", rows[1])
	}
	for r := 2; r <= 20; r++ {
		formula, err := f.GetCellFormula(sheets[0], fmt.Sprintf("C%d", r))
		if err != nil || formula != "" {
			t.Fatalf("cell C%d became formula %q err=%v", r, formula, err)
		}
	}

	// 触发第二次导出并等待成功，第一份文件应被保留策略清理，但任务记录仍在。
	job2, _, err := m.Enqueue(ctx, ws, "manual", exporter.Filter{}, uid)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		time.Sleep(100 * time.Millisecond)
		j2, _ := m.GetJob(ctx, ws, job2.ID)
		if j2 != nil && (j2.Status == "succeeded" || j2.Status == "failed") {
			if j2.Status != "succeeded" {
				t.Fatalf("second export failed: %+v", j2)
			}
			break
		}
	}
	if _, _, err := m.FileForDownload(ctx, ws, job.ID); err == nil {
		t.Fatal("expected oldest export file to be cleaned by retention policy")
	} else {
		var ae *platform.AppError
		if !errors.As(err, &ae) || ae.Code != "EXPORT_FILE_EXPIRED" {
			t.Fatalf("expected EXPORT_FILE_EXPIRED, got %v", err)
		}
	}
	// 过滤条件参数校验：拒绝非法状态或非法日期。
	if _, _, err := m.Enqueue(ctx, ws, "manual", exporter.Filter{DateFrom: "2026/01/01"}, uid); err == nil {
		t.Fatal("expected invalid date filter to be rejected")
	}
}
