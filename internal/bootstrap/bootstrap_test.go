package bootstrap_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"docnumhub/internal/api"
	"docnumhub/internal/bootstrap"
	"docnumhub/internal/exporter"
	"docnumhub/internal/testutil"
)

func TestEnsureDefaultSuperAdmin(t *testing.T) {
	db, cfg := testutil.NewDB(t)
	created, reset, err := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || !created || reset {
		t.Fatalf("first seed failed: created=%v reset=%v err=%v", created, reset, err)
	}

	// 接口级验证：admin/admin@1234 可登录、是超管、不再强制改密
	exp := exporter.NewManager(db.DB, cfg)
	httpSrv := httptest.NewServer(api.NewServer(cfg, db, exp, api.BuildInfo{Version: "test"}).Handler())
	defer httpSrv.Close()

	doReq := func(method, path, token string, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, httpSrv.URL+"/api/v1"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		buf := map[string]any{}
		_ = json.Unmarshal(raw, &buf)
		return resp.StatusCode, buf
	}

	code, loginBody := doReq("POST", "/auth/login", "", `{"username":"admin","password":"admin@1234"}`)
	if code != 200 {
		t.Fatalf("default admin login failed: %d %v", code, loginBody)
	}
	userObj := loginBody["user"].(map[string]any)
	if userObj["is_super_admin"] != true || userObj["must_change_password"] != false {
		t.Fatalf("unexpected default admin flags: %v", userObj)
	}
	token := loginBody["token"].(string)

	// 用户自行改密后再次启动：内置账号必须被重置回 admin/admin@1234，且旧令牌失效
	code, _ = doReq("POST", "/auth/change-password", token, `{"old_password":"admin@1234","new_password":"NewAdmin#2026ok"}`)
	if code != 200 {
		t.Fatalf("change password failed: %d", code)
	}
	code, changedBody := doReq("POST", "/auth/login", "", `{"username":"admin","password":"NewAdmin#2026ok"}`)
	if code != 200 {
		t.Fatalf("new password login failed: %d", code)
	}
	changedToken := changedBody["token"].(string)

	created, reset, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || created || !reset {
		t.Fatalf("expected reset on second seed, got created=%v reset=%v err=%v", created, reset, err)
	}
	code, _ = doReq("GET", "/auth/me", changedToken, "")
	if code != 401 {
		t.Fatalf("old token must be revoked after reset, got %d", code)
	}
	code, _ = doReq("POST", "/auth/login", "", `{"username":"admin","password":"NewAdmin#2026ok"}`)
	if code == 200 {
		t.Fatalf("changed password must no longer work after startup reset")
	}
	code, loginBody = doReq("POST", "/auth/login", "", `{"username":"admin","password":"admin@1234"}`)
	if code != 200 {
		t.Fatalf("default password must work again after reset: %d %v", code, loginBody)
	}

	// 已经是默认密码时再次启动：幂等，不重复写审计
	created, reset, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || created || reset {
		t.Fatalf("idempotent seed expected, got created=%v reset=%v err=%v", created, reset, err)
	}
	var seededCount, resetCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='builtin_admin_seeded'`).Scan(&seededCount); err != nil || seededCount != 1 {
		t.Fatalf("seeded audit count unexpected: count=%d err=%v", seededCount, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='builtin_admin_reset'`).Scan(&resetCount); err != nil || resetCount != 1 {
		t.Fatalf("reset audit count unexpected: count=%d err=%v", resetCount, err)
	}
}

func TestEnsureDefaultSuperAdminRepairsExisting(t *testing.T) {
	// 已有其他用户但还没有 admin：仍要创建内置管理员
	db, cfg := testutil.NewDB(t)
	testutil.CreateUser(t, db, "existinguser", false)
	created, reset, err := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || !created || reset {
		t.Fatalf("expected builtin admin creation alongside existing users, got created=%v reset=%v err=%v", created, reset, err)
	}
	var count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	if count != 2 {
		t.Fatalf("expected 2 users, got %d", count)
	}

	// 已存在 admin 但被停用、待改密、非超管、密码被改：启动时全部修复为 admin/admin@1234 + 超管
	db2, cfg2 := testutil.NewDB(t)
	adminID := testutil.CreateUser(t, db2, "admin", false)
	if _, err := db2.Exec(`UPDATE users SET status='disabled', must_change_password=1, token_version=7 WHERE id=?`, adminID); err != nil {
		t.Fatal(err)
	}
	created, reset, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db2, cfg2)
	if err != nil || created || !reset {
		t.Fatalf("expected repair/reset of existing admin, got created=%v reset=%v err=%v", created, reset, err)
	}
	var status string
	var mustChange, tokenVersion int
	if err := db2.QueryRow(`SELECT status, must_change_password, token_version FROM users WHERE id=?`, adminID).Scan(&status, &mustChange, &tokenVersion); err != nil {
		t.Fatal(err)
	}
	if status != "active" || mustChange != 0 || tokenVersion <= 7 {
		t.Fatalf("admin not repaired: status=%s must_change=%d token_version=%d", status, mustChange, tokenVersion)
	}
	var roleCount int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM system_roles WHERE user_id=? AND role='super_admin'`, adminID).Scan(&roleCount); err != nil || roleCount != 1 {
		t.Fatalf("admin must have super_admin role: count=%d err=%v", roleCount, err)
	}
	if created, reset, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db2, cfg2); err != nil || created || reset {
		t.Fatalf("repair should be idempotent: created=%v reset=%v err=%v", created, reset, err)
	}
}
