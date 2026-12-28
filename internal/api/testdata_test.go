package api_test

import (
	"testing"

	"docnumhub/internal/testutil"
)

func TestGenerateTestData(t *testing.T) {
	c, db := setupEnv(t)
	testutil.CreateUser(t, db, "rootadmin", true)
	testutil.CreateUser(t, db, "normaluser", false)
	rootToken, _ := loginToken(c, "rootadmin", testutil.TestPassword)
	userToken, _ := loginToken(c, "normaluser", testutil.TestPassword)

	// 普通用户无权调用
	if code, body := c.do("POST", "/admin/test-data", userToken, nil); code != 403 || errCode(body) != "SUPER_ADMIN_REQUIRED" {
		t.Fatalf("expected 403 SUPER_ADMIN_REQUIRED, got %d %v", code, body)
	}

	code, body := c.do("POST", "/admin/test-data", rootToken, nil)
	if code != 201 {
		t.Fatalf("generate test data failed: %d %v", code, body)
	}
	if body["password"] != "test@1234" {
		t.Fatalf("unexpected test password: %v", body["password"])
	}
	users, _ := body["users"].([]any)
	workspaces, _ := body["workspaces"].([]any)
	if len(users) < 6 || len(users) > 10 {
		t.Fatalf("unexpected user count: %d", len(users))
	}
	if len(workspaces) < 2 || len(workspaces) > 4 {
		t.Fatalf("unexpected workspace count: %d", len(workspaces))
	}

	joined, unjoined := 0, 0
	var joinedUsername, unjoinedUsername string
	for _, raw := range users {
		u := raw.(map[string]any)
		if u["joined"] == true {
			joined++
			joinedUsername = u["username"].(string)
			if len(u["workspaces"].([]any)) == 0 {
				t.Fatalf("joined user %v has no workspace", u["username"])
			}
		} else {
			unjoined++
			unjoinedUsername = u["username"].(string)
			if len(u["workspaces"].([]any)) != 0 {
				t.Fatalf("unjoined user %v should have no workspace", u["username"])
			}
		}
	}
	if joined == 0 || unjoined == 0 {
		t.Fatalf("expected both joined and unjoined users, got joined=%d unjoined=%d", joined, unjoined)
	}

	// 每个工作区至少有管理员、审核员和普通成员
	totalMemberships := 0
	for _, raw := range workspaces {
		ws := raw.(map[string]any)
		members := ws["members"].([]any)
		totalMemberships += len(members)
		if len(members) < 3 {
			t.Fatalf("workspace %v has too few members: %d", ws["code"], len(members))
		}
		hasAdmin, hasReviewer, hasPlain := false, false, false
		for _, mr := range members {
			m := mr.(map[string]any)
			roles := m["roles"].([]any)
			if len(roles) == 0 {
				hasPlain = true
			}
			for _, role := range roles {
				if role == "workspace_admin" {
					hasAdmin = true
				}
				if role == "reviewer" {
					hasReviewer = true
				}
			}
		}
		if !hasAdmin || !hasReviewer || !hasPlain {
			t.Fatalf("workspace %v missing roles: admin=%v reviewer=%v plain=%v", ws["code"], hasAdmin, hasReviewer, hasPlain)
		}
	}

	// 测试账号可直接用 test@1234 登录，无需改密；并验证权限范围
	jtok, juser := loginToken(c, joinedUsername, "test@1234")
	if juser["must_change_password"] != false || juser["is_super_admin"] != false {
		t.Fatalf("unexpected joined test user flags: %v", juser)
	}
	if code, wb := c.do("GET", "/workspaces", jtok, nil); code != 200 || len(wb["items"].([]any)) == 0 {
		t.Fatalf("joined user should see workspaces: %d %v", code, wb)
	}
	utok, _ := loginToken(c, unjoinedUsername, "test@1234")
	if code, wb := c.do("GET", "/workspaces", utok, nil); code != 200 || len(wb["items"].([]any)) != 0 {
		t.Fatalf("unjoined user should see no workspace: %d %v", code, wb)
	}

	var summaryCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='test_data_generated'`).Scan(&summaryCount); err != nil || summaryCount != 1 {
		t.Fatalf("summary audit log missing: count=%d err=%v", summaryCount, err)
	}

	// 必须走真实创建流程：每个用户/工作区/成员加入各自产生对应审计与初始化数据
	var rootID string
	if err := db.QueryRow(`SELECT id FROM users WHERE username='rootadmin'`).Scan(&rootID); err != nil {
		t.Fatalf("query rootadmin id: %v", err)
	}
	actionCount := func(action string) int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action=?`, action).Scan(&n); err != nil {
			t.Fatalf("count audit %s: %v", action, err)
		}
		return n
	}
	if got := actionCount("user_created"); got != len(users) {
		t.Fatalf("user_created audit count=%d, want %d", got, len(users))
	}
	if got := actionCount("workspace_created"); got != len(workspaces) {
		t.Fatalf("workspace_created audit count=%d, want %d", got, len(workspaces))
	}
	wantMemberAdded := totalMemberships - len(workspaces) // 初始管理员随工作区创建，其余成员走添加成员流程
	if got := actionCount("member_added"); got != wantMemberAdded {
		t.Fatalf("member_added audit count=%d, want %d", got, wantMemberAdded)
	}
	var settingsCount, settingsOK, createdByOK int
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN export_enabled=1 AND export_time='18:00' AND export_timezone='Asia/Shanghai' THEN 1 ELSE 0 END),0) FROM workspace_settings ws JOIN workspaces w ON w.id=ws.workspace_id WHERE w.code LIKE 'TD-%'`).Scan(&settingsCount, &settingsOK); err != nil {
		t.Fatalf("query workspace_settings: %v", err)
	}
	if settingsCount != len(workspaces) || settingsOK != len(workspaces) {
		t.Fatalf("workspace settings not initialized by real flow: count=%d ok=%d want=%d", settingsCount, settingsOK, len(workspaces))
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE username LIKE 'test_%' AND created_by=? AND must_change_password=0`, rootID).Scan(&createdByOK); err != nil {
		t.Fatalf("query test users: %v", err)
	}
	if createdByOK != len(users) {
		t.Fatalf("test users created_by/must_change mismatch: %d/%d", createdByOK, len(users))
	}
}
