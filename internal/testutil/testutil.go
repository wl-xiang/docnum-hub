package testutil

import (
	"context"
	"path/filepath"
	"testing"

	"docnumhub/internal/auth"
	"docnumhub/internal/config"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
)

const TestPassword = "TestPass#2026abc"

func NewDB(t *testing.T) (*store.DB, config.Config) {
	t.Helper()
	root := t.TempDir()
	cfg := config.Default(root)
	cfg.DataDir = filepath.Join(root, "data")
	cfg.BackupDir = filepath.Join(root, "backups")
	cfg.ExportDir = filepath.Join(root, "exports")
	cfg.JWTSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cfg.BcryptCost = 10
	db, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if _, err := store.Migrate(context.Background(), db.DB, cfg.BackupDir); err != nil {
		db.Close()
		t.Fatalf("store.Migrate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, cfg
}

func CreateUser(t *testing.T, db *store.DB, username string, superAdmin bool) string {
	t.Helper()
	hash, err := auth.HashPassword(TestPassword, 10)
	if err != nil {
		t.Fatal(err)
	}
	id := platform.UUID()
	now := platform.NowMillis()
	if _, err := db.Exec(`INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_at, updated_at)
VALUES (?,?,?,?,'active',0,1,?,?)`, id, username, hash, "姓名"+username, now, now); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if superAdmin {
		if _, err := db.Exec("INSERT INTO system_roles(user_id, role) VALUES (?, 'super_admin')", id); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func CreateWorkspace(t *testing.T, db *store.DB, name string) string {
	t.Helper()
	id := platform.UUID()
	now := platform.NowMillis()
	if _, err := db.Exec("INSERT INTO workspaces(id, name, code, status, created_at, updated_at) VALUES (?,?,?,'active',?,?)", id, name, "WS"+id[:6], now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO workspace_settings(workspace_id, export_enabled, export_time, export_timezone, export_retention_count, updated_at) VALUES (?,0,'18:00','Asia/Shanghai',10,?)", id, now); err != nil {
		t.Fatal(err)
	}
	return id
}

func AddMember(t *testing.T, db *store.DB, wsID, userID string, roles ...string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO workspace_members(workspace_id, user_id, created_at) VALUES (?,?,?)", wsID, userID, platform.NowMillis()); err != nil {
		t.Fatal(err)
	}
	for _, r := range roles {
		if _, err := db.Exec("INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,?)", wsID, userID, r); err != nil {
			t.Fatal(err)
		}
	}
}
