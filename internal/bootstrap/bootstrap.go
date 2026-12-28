package bootstrap

import (
	"context"
	"database/sql"
	"errors"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/config"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
)

// 内置管理员账号固定为 admin/admin@1234，不提供配置覆盖或单独初始化命令。
const (
	DefaultUsername    = "admin"
	DefaultPassword    = "admin@1234"
	DefaultDisplayName = "超级管理员"
)

// EnsureDefaultSuperAdmin 每次启动确保内置超级管理员 admin/admin@1234 可直接登录：
//   - 账号不存在：自动创建并授予 super_admin；
//   - 账号已存在：恢复启用、取消强制改密、补授 super_admin；若密码已不是默认值，则重置回 admin@1234 并吊销旧令牌。
//
// 返回 (created, reset, err)。
func EnsureDefaultSuperAdmin(ctx context.Context, db *store.DB, cfg config.Config) (bool, bool, error) {
	if err := platform.ValidatePassword(DefaultPassword); err != nil {
		return false, false, err
	}
	hash, err := auth.HashPassword(DefaultPassword, cfg.BcryptCost)
	if err != nil {
		return false, false, err
	}
	created, reset := false, false
	now := platform.NowMillis()
	err = db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		var id, existingHash, status string
		var mustChange int
		qErr := conn.QueryRowContext(ctx,
			`SELECT id, password_hash, status, must_change_password FROM users WHERE username=?`, DefaultUsername).
			Scan(&id, &existingHash, &status, &mustChange)
		switch {
		case errors.Is(qErr, sql.ErrNoRows):
			id = platform.UUID()
			if _, err := conn.ExecContext(ctx, `INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_at, updated_at)
VALUES (?, ?, ?, ?, 'active', 0, 1, ?, ?)`, id, DefaultUsername, hash, DefaultDisplayName, now, now); err != nil {
				return err
			}
			created = true
		case qErr != nil:
			return qErr
		default:
			if !auth.CheckPassword(existingHash, DefaultPassword) {
				if _, err := conn.ExecContext(ctx, `UPDATE users SET password_hash=?, status='active', must_change_password=0, token_version=token_version+1, updated_at=? WHERE id=?`, hash, now, id); err != nil {
					return err
				}
				reset = true
			} else if status != "active" || mustChange != 0 {
				if _, err := conn.ExecContext(ctx, `UPDATE users SET status='active', must_change_password=0, updated_at=? WHERE id=?`, now, id); err != nil {
					return err
				}
			}
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO system_roles(user_id, role) VALUES (?, 'super_admin') ON CONFLICT(user_id, role) DO NOTHING`, id); err != nil {
			return err
		}
		action, reason := "", ""
		if created {
			action = "builtin_admin_seeded"
			reason = "启动时自动创建内置超级管理员 admin/admin@1234"
		} else if reset {
			action = "builtin_admin_reset"
			reason = "启动时将内置超级管理员 admin 的密码重置为 admin@1234"
		}
		if action != "" {
			if err := auditlog.Write(ctx, conn, auditlog.Entry{
				ActorID:    id,
				Action:     action,
				TargetType: "user",
				TargetID:   id,
				Reason:     reason,
				After:      map[string]any{"username": DefaultUsername, "must_change_password": false, "role": "super_admin", "password_reset": reset},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, false, err
	}
	return created, reset, nil
}
