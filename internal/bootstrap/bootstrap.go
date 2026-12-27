package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/config"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
)

const (
	DefaultUsername = "admin"
	DefaultPassword = "admin@1234"
)

// EnsureDefaultSuperAdmin 仅在 users 表完全为空（首次初始化）时写入默认超级管理员。
// 一旦库中已有任何用户（无论后续重启、改名或改密），都不会再次写入或重置密码。
// 返回 (created, username, err)。
func EnsureDefaultSuperAdmin(ctx context.Context, db *store.DB, cfg config.Config) (bool, string, error) {
	if !cfg.DefaultAdminEnabled {
		return false, "", nil
	}
	username := strings.TrimSpace(cfg.DefaultAdminUsername)
	if username == "" {
		username = DefaultUsername
	}
	if len(username) < 3 || len(username) > 64 {
		return false, "", errors.New("default_admin_username 长度须为 3–64 位")
	}
	password := cfg.DefaultAdminPassword
	if password == "" {
		password = DefaultPassword
	}
	if err := platform.ValidatePassword(password); err != nil {
		return false, "", err
	}
	hash, err := auth.HashPassword(password, cfg.BcryptCost)
	if err != nil {
		return false, "", err
	}

	created := false
	now := platform.NowMillis()
	err = db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		var count int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		uid := platform.UUID()
		if _, err := conn.ExecContext(ctx, `INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_at, updated_at)
VALUES (?, ?, ?, '超级管理员', 'active', 1, 1, ?, ?)`, uid, username, hash, now, now); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO system_roles(user_id, role) VALUES (?, 'super_admin')`, uid); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, conn, auditlog.Entry{
			ActorID:    uid,
			Action:     "default_admin_seeded",
			TargetType: "user",
			TargetID:   uid,
			Reason:     "首次启动自动初始化默认超级管理员，首次登录强制改密",
			After:      map[string]any{"username": username, "must_change_password": true, "role": "super_admin"},
		}); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, "", err
	}
	return created, username, nil
}
