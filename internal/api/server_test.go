package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"docnumhub/internal/api"
	"docnumhub/internal/exporter"
	"docnumhub/internal/store"
	"docnumhub/internal/testutil"
)

type testClient struct {
	base string
	t    *testing.T
}

func (c *testClient) do(method, path, token string, body any) (int, map[string]any) {
	c.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.base+"/api/v1"+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw.Bytes(), &out)
	return resp.StatusCode, out
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		if s, ok := e["code"].(string); ok {
			return s
		}
	}
	return ""
}

func loginToken(c *testClient, username, password string) (string, map[string]any) {
	c.t.Helper()
	code, body := c.do("POST", "/auth/login", "", map[string]any{"username": username, "password": password})
	if code != 200 {
		c.t.Fatalf("login %s failed: %d %v", username, code, body)
	}
	return body["token"].(string), body["user"].(map[string]any)
}

func setupEnv(t *testing.T) (*testClient, *store.DB) {
	t.Helper()
	db, cfg := testutil.NewDB(t)
	exp := exporter.NewManager(db.DB, cfg)
	srv := api.NewServer(cfg, db, exp, api.BuildInfo{Version: "test"}).Handler()
	httpSrv := httptest.NewServer(srv)
	t.Cleanup(httpSrv.Close)
	return &testClient{base: httpSrv.URL, t: t}, db
}

func createUserViaAPI(t *testing.T, c *testClient, rootToken, username string) (string, string) {
	t.Helper()
	code, body := c.do("POST", "/admin/users", rootToken, map[string]any{"username": username, "display_name": "用户" + username})
	if code != 201 {
		t.Fatalf("create user %s failed: %d %v", username, code, body)
	}
	return body["id"].(string), body["initial_password"].(string)
}

func TestForcedPasswordChangeAndTokenRevocation(t *testing.T) {
	c, db := setupEnv(t)
	rootID := testutil.CreateUser(t, db, "rootadmin", true)
	rootToken, _ := loginToken(c, "rootadmin", testutil.TestPassword)

	uid, initPw := createUserViaAPI(t, c, rootToken, "newstaff")
	tok, u := loginToken(c, "newstaff", initPw)
	if u["must_change_password"] != true {
		t.Fatalf("expected must_change_password=true, got %v", u)
	}
	if code, body := c.do("GET", "/workspaces", tok, nil); code != 403 || errCode(body) != "PASSWORD_CHANGE_REQUIRED" {
		t.Fatalf("expected password gate 403, got %d %v", code, body)
	}
	code, chBody := c.do("POST", "/auth/change-password", tok, map[string]any{"old_password": initPw, "new_password": "BrandNew#2026pass"})
	if code != 200 {
		t.Fatalf("change password failed: %d %v", code, chBody)
	}
	newTok := chBody["token"].(string)
	if code, _ := c.do("GET", "/workspaces", newTok, nil); code != 200 {
		t.Fatalf("new token should work, got %d", code)
	}
	if code, _ := c.do("GET", "/workspaces", tok, nil); code != 401 {
		t.Fatalf("old token must be invalidated after password change, got %d", code)
	}
	_ = uid
	_ = rootID
}

func TestWorkspaceRolesPendingRemovalGuardsAndVoidPermissions(t *testing.T) {
	c, db := setupEnv(t)
	rootID := testutil.CreateUser(t, db, "rootadmin", true)
	rootToken, _ := loginToken(c, "rootadmin", testutil.TestPassword)

	// 通过 API 创建工作区并将 rootadmin 初始设为管理员成员。
	code, ws := c.do("POST", "/workspaces", rootToken, map[string]any{"name": "权限测试办公室", "code": "PERM01", "admin_user_ids": []string{rootID}})
	if code != 201 {
		t.Fatalf("create workspace: %d %v", code, ws)
	}
	wsID := ws["id"].(string)
	wsBase := "/workspaces/" + wsID

	waID, _ := createUserViaAPI(t, c, rootToken, "wsadmin1")
	revID, _ := createUserViaAPI(t, c, rootToken, "reviewer1")
	m1ID, _ := createUserViaAPI(t, c, rootToken, "member001")
	m2ID, _ := createUserViaAPI(t, c, rootToken, "member002")
	for uid, roles := range map[string][]string{
		waID:  {"workspace_admin"},
		revID: {"reviewer"},
		m1ID:  {},
		m2ID:  {},
	} {
		if code, body := c.do("POST", wsBase+"/members", rootToken, map[string]any{"user_id": uid, "roles": roles}); code != 201 {
			t.Fatalf("add member failed: %d %v", code, body)
		}
	}
	// 强制改密后用各自身份登录（先改密或直接以测试密码改密获得 token）。
	changeFor := func(username, initPw, newPw string) string {
		tk, _ := loginToken(c, username, initPw)
		sc, b := c.do("POST", "/auth/change-password", tk, map[string]any{"old_password": initPw, "new_password": newPw})
		if sc != 200 {
			t.Fatalf("pw change for %s: %d %v", username, sc, b)
		}
		return b["token"].(string)
	}
	// 重新查取初始密码不方便，直接通过 DB 改密哈希不可行；改用 reset-password 返回一次性密码。
	resetAndLogin := func(uid, username, newPw string) string {
		_, rb := c.do("POST", "/admin/users/"+uid+"/reset-password", rootToken, nil)
		pw := rb["initial_password"].(string)
		return changeFor(username, pw, newPw)
	}
	rootToken = resetAndLogin(rootID, "rootadmin", "RootPass#2026abc")
	waToken := resetAndLogin(waID, "wsadmin1", "WaPass#2026abc12")
	revToken := resetAndLogin(revID, "reviewer1", "RevPass#2026abc")
	m1Token := resetAndLogin(m1ID, "member001", "M1Pass#2026abc")
	m2Token := resetAndLogin(m2ID, "member002", "M2Pass#2026abc")

	// 创建模板：reviewer 看不到 format_template，普通成员也看不到，工作区管理员看得到。
	blocks := []any{
		map[string]any{"type": "text", "value": "粤政〔"},
		map[string]any{"type": "year", "value": 2026},
		map[string]any{"type": "text", "value": "〕"},
		map[string]any{"type": "number"},
		map[string]any{"type": "text", "value": "号"},
	}
	code, tpl := c.do("POST", wsBase+"/templates", waToken, map[string]any{"name": "权限发文模板", "year": 2026, "blocks": blocks})
	if code != 201 {
		t.Fatalf("create template: %d %v", code, tpl)
	}
	tplID := tpl["id"].(string)
	_, revList := c.do("GET", wsBase+"/templates", revToken, nil)
	revItems := revList["items"].([]any)
	if _, exposed := revItems[0].(map[string]any)["format_template"]; exposed {
		t.Fatal("reviewer must not see format_template token")
	}
	_, adminList := c.do("GET", wsBase+"/templates", waToken, nil)
	if _, exposed := adminList["items"].([]any)[0].(map[string]any)["format_template"]; !exposed {
		t.Fatal("workspace admin should see format_template")
	}
	// reviewer 不能访问 token 预览接口，管理员可以。
	if code, _ := c.do("POST", wsBase+"/templates/preview", revToken, map[string]any{"year": 2026, "blocks": blocks}); code != 403 {
		t.Fatalf("reviewer preview token should be 403, got %d", code)
	}
	if code, _ := c.do("POST", wsBase+"/templates/preview", waToken, map[string]any{"year": 2026, "blocks": blocks}); code != 200 {
		t.Fatalf("admin preview token should be 200, got %d", code)
	}

	// m1 申请；m2 不能取消；workspace_admin 无 reviewer 角色不能审核。
	code, app := c.do("POST", wsBase+"/applications", m1Token, map[string]any{"template_id": tplID, "idempotency_key": "m1-first-app-0001"})
	if code != 201 {
		t.Fatalf("m1 apply: %d %v", code, app)
	}
	appID := app["id"].(string)
	if code, _ := c.do("POST", wsBase+"/applications/"+appID+"/cancel", m2Token, nil); code != 403 {
		t.Fatalf("other member cancel should be 403, got %d", code)
	}
	if code, _ := c.do("POST", wsBase+"/applications/"+appID+"/approve", waToken, map[string]any{"comment": "ok"}); code != 403 {
		t.Fatalf("workspace_admin without reviewer cannot approve, got %d", code)
	}
	// m1 有 pending 时移除成员或停用账号均被 409 拦截。
	if code, body := c.do("DELETE", wsBase+"/members/"+m1ID, rootToken, nil); code != 409 || errCode(body) != "MEMBER_HAS_PENDING_APPLICATIONS" {
		t.Fatalf("member removal with pending should be 409, got %d %v", code, body)
	}
	if code, body := c.do("PATCH", "/admin/users/"+m1ID, rootToken, map[string]any{"status": "disabled"}); code != 409 || errCode(body) != "USER_HAS_PENDING_APPLICATIONS" {
		t.Fatalf("user disable with pending should be 409, got %d %v", code, body)
	}
	// reviewer 可以审核通过；超管非 reviewer 也可作废但不能用审核代替角色。rootadmin 本身不在初始角色中可通过申请审核? rootadmin 由 initial admin_user_ids 加入，无 reviewer，测试其 approve 被拒。
	if code, _ := c.do("POST", wsBase+"/applications/"+appID+"/approve", rootToken, map[string]any{"comment": "x"}); code != 403 {
		t.Fatalf("rootadmin without reviewer role should not approve via super bypass, got %d", code)
	}
	if code, _ := c.do("POST", wsBase+"/applications/"+appID+"/approve", revToken, map[string]any{"comment": "同意发文"}); code != 200 {
		t.Fatalf("reviewer approve should succeed, got %d", code)
	}
	// reviewer 不能看工作区审计，工作区管理员可以。
	if code, _ := c.do("GET", wsBase+"/audit-logs", revToken, nil); code != 403 {
		t.Fatalf("reviewer audit view should be 403, got %d", code)
	}
	if code, _ := c.do("GET", wsBase+"/audit-logs", waToken, nil); code != 200 {
		t.Fatalf("admin audit view should be 200, got %d", code)
	}
	// 超管非成员身份亦可作废，但必须填原因。
	if code, _ := c.do("POST", wsBase+"/applications/"+appID+"/void", rootToken, map[string]any{"reason": "测试收回文号作废"}); code != 200 {
		t.Fatalf("super admin void should succeed, got %d", code)
	}
	// 模板已产生记录，改格式锁定，仅改名称成功。
	if code, body := c.do("PUT", wsBase+"/templates/"+tplID, waToken, map[string]any{"blocks": []any{map[string]any{"type": "number"}, map[string]any{"type": "year", "value": 2026}}}); code != 409 || errCode(body) != "TEMPLATE_FORMAT_LOCKED" {
		t.Fatalf("locked template edit should be 409, got %d %v", code, body)
	}
	if code, _ := c.do("PUT", wsBase+"/templates/"+tplID, waToken, map[string]any{"name": "更名后的发文模板"}); code != 200 {
		t.Fatalf("rename template should be allowed, got %d", code)
	}

	// 最后一个有效超管保护：先 revoke root 被拒；授予 wa 后再 revoke root 成功且旧 token 立即 401。
	if code, body := c.do("DELETE", "/admin/users/"+rootID+"/super-admin", rootToken, nil); code != 409 || errCode(body) != "LAST_SUPER_ADMIN" {
		t.Fatalf("last super admin revoke should be 409, got %d %v", code, body)
	}
	if code, _ := c.do("POST", "/admin/users/"+waID+"/super-admin", rootToken, nil); code != 200 {
		t.Fatalf("grant wa super admin failed")
	}
	_ = revID
	waSuperToken, _ := loginToken(c, "wsadmin1", "WaPass#2026abc12")
	if code, _ := c.do("DELETE", "/admin/users/"+rootID+"/super-admin", waSuperToken, nil); code != 200 {
		// waToken 是在授予超管前签发的，JWT 不存角色而 LoadUser 实时查库，所以应仍然有效。
		t.Fatalf("wa super admin should revoke root")
	}
	if code, _ := c.do("GET", "/admin/users", rootToken, nil); code != 401 {
		t.Fatalf("root token version bump should invalidate old JWT, got %d", code)
	}
}
