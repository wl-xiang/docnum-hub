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
	created, username, err := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || !created || username != "admin" {
		t.Fatalf("first seed failed: created=%v username=%s err=%v", created, username, err)
	}

	// 接口级验证：admin/admin@1234 可登录、是超管、强制首次改密，改密后旧 token 失效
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
	if userObj["is_super_admin"] != true || userObj["must_change_password"] != true {
		t.Fatalf("unexpected default admin flags: %v", userObj)
	}
	token := loginBody["token"].(string)
	code, _ = doReq("POST", "/auth/change-password", token, `{"old_password":"admin@1234","new_password":"NewAdmin#2026ok"}`)
	if code != 200 {
		t.Fatalf("change password failed: %d", code)
	}

	// 改密后再次执行引导：绝不能重建或重置密码
	created, _, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || created {
		t.Fatalf("second seed must be no-op, got created=%v err=%v", created, err)
	}
	code, _ = doReq("POST", "/auth/login", "", `{"username":"admin","password":"admin@1234"}`)
	if code == 200 {
		t.Fatalf("old default password must no longer work after password change")
	}
	code, _ = doReq("POST", "/auth/login", "", `{"username":"admin","password":"NewAdmin#2026ok"}`)
	if code != 200 {
		t.Fatalf("new password login failed: %d", code)
	}

	// 审计记录存在
	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='default_admin_seeded'`).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("audit log missing: count=%d err=%v", auditCount, err)
	}
}

func TestEnsureDefaultSuperAdminSkipsNonEmptyUsersAndDisabled(t *testing.T) {
	db, cfg := testutil.NewDB(t)
	// 先有一个非超管普通用户（如 init-admin 只建了其他账号的场景），不应强插 admin
	testutil.CreateUser(t, db, "existinguser", false)
	created, _, err := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg)
	if err != nil || created {
		t.Fatalf("expected skip on non-empty users table, got created=%v err=%v", created, err)
	}
	var count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	if count != 1 {
		t.Fatalf("user count changed: %d", count)
	}

	// 关闭默认账号开关时保持空库
	db2, cfg2 := testutil.NewDB(t)
	cfg2.DefaultAdminEnabled = false
	created, _, err = bootstrap.EnsureDefaultSuperAdmin(context.Background(), db2, cfg2)
	if err != nil || created {
		t.Fatalf("disabled default admin should not create user: created=%v err=%v", created, err)
	}
	// 自定义弱密码应报错
	cfg.DefaultAdminPassword = "123"
	if _, _, err := bootstrap.EnsureDefaultSuperAdmin(context.Background(), db, cfg); err == nil {
		t.Fatalf("weak custom password should be rejected")
	}
}
