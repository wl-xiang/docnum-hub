package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/platform"
)

type userDTO struct {
	ID                 string  `json:"id"`
	Username           string  `json:"username"`
	DisplayName        string  `json:"display_name"`
	Status             string  `json:"status"`
	MustChangePassword bool    `json:"must_change_password"`
	IsSuperAdmin       bool    `json:"is_super_admin"`
	LastLoginAt        *string `json:"last_login_at"`
	CreatedAt          string  `json:"created_at"`
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	page, size := platform.PageParams(r)
	keyword := strings.TrimSpace(r.URL.Query().Get("q"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	where := "WHERE 1=1"
	args := []any{}
	if keyword != "" {
		where += " AND (u.username LIKE ? OR u.display_name LIKE ?)"
		args = append(args, "%"+keyword+"%", "%"+keyword+"%")
	}
	if status == "active" || status == "disabled" {
		where += " AND u.status=?"
		args = append(args, status)
	}
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users u "+where, args...).Scan(&total); err != nil {
		s.fail(w, r, err)
		return
	}
	args = append(args, size, (page-1)*size)
	rows, err := s.db.QueryContext(r.Context(), `SELECT u.id, u.username, u.display_name, u.status, u.must_change_password,
EXISTS(SELECT 1 FROM system_roles sr WHERE sr.user_id=u.id AND sr.role='super_admin'), u.last_login_at, u.created_at
FROM users u `+where+` ORDER BY u.created_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	list := []userDTO{}
	for rows.Next() {
		var u userDTO
		var must int
		var createdAt int64
		var last sql.NullInt64
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status, &must, &u.IsSuperAdmin, &last, &createdAt); err != nil {
			s.fail(w, r, err)
			return
		}
		u.MustChangePassword = must == 1
		u.LastLoginAt = platform.FormatTimePtr(last)
		u.CreatedAt = platform.FormatTime(createdAt)
		list = append(list, u)
	}
	platform.WriteJSON(w, 200, map[string]any{"items": list, "page": page, "page_size": size, "total": total})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	body.DisplayName = strings.TrimSpace(body.DisplayName)
	if !validUsername(body.Username) {
		s.fail(w, r, platform.BadRequest("INVALID_USERNAME", "登录名须为 3–64 位字母、数字或 . _ - @ 字符"))
		return
	}
	if body.DisplayName == "" || utf8.RuneCountInString(body.DisplayName) > 64 {
		s.fail(w, r, platform.BadRequest("INVALID_DISPLAY_NAME", "显示姓名不能为空且不能超过 64 个字符"))
		return
	}
	initialPassword := body.Password
	generated := initialPassword == ""
	if generated {
		generatedPw, genErr := platform.RandomPassword(16)
		if genErr != nil {
			s.fail(w, r, genErr)
			return
		}
		initialPassword = generatedPw
	}
	if err := platform.ValidatePassword(initialPassword); err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := auth.HashPassword(initialPassword, s.cfg.BcryptCost)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	id := platform.UUID()
	now := platform.NowMillis()
	u, _ := auth.UserFrom(r.Context())
	m := s.metaFrom(r)
	err = s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, 'active', 1, 1, ?, ?, ?)`, id, body.Username, hash, body.DisplayName, u.ID, now, now); err != nil {
			return err
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{ActorID: u.ID, Action: "user_created", TargetType: "user", TargetID: id,
			After: map[string]any{"username": body.Username, "display_name": body.DisplayName}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			s.fail(w, r, platform.Conflict("USERNAME_EXISTS", "登录名已被占用"))
		} else {
			s.fail(w, r, err)
		}
		return
	}
	resp := map[string]any{"id": id, "username": body.Username, "display_name": body.DisplayName, "status": "active", "must_change_password": true}
	if generated {
		resp["initial_password"] = initialPassword
	}
	platform.WriteJSON(w, 201, resp)
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	var body struct {
		DisplayName *string `json:"display_name"`
		Status      *string `json:"status"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	actor, _ := auth.UserFrom(r.Context())
	m := s.metaFrom(r)
	var updated map[string]any
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var name, status string
		if err := conn.QueryRowContext(ctx, "SELECT display_name, status FROM users WHERE id=?", uid).Scan(&name, &status); err != nil {
			return platform.NotFound("USER_NOT_FOUND", "用户不存在")
		}
		if body.DisplayName != nil {
			v := strings.TrimSpace(*body.DisplayName)
			if v == "" || utf8.RuneCountInString(v) > 64 {
				return platform.BadRequest("INVALID_DISPLAY_NAME", "显示姓名不能为空且不能超过 64 个字符")
			}
			name = v
		}
		newStatus := status
		if body.Status != nil {
			if *body.Status != "active" && *body.Status != "disabled" {
				return platform.BadRequest("INVALID_STATUS", "账号状态只能是 active 或 disabled")
			}
			newStatus = *body.Status
		}
		if status == "active" && newStatus == "disabled" {
			if uid == actor.ID {
				return platform.Conflict("CANNOT_DISABLE_SELF", "不能停用当前登录的本人账号")
			}
			var pending int
			if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM applications WHERE applicant_id=? AND status='pending'", uid).Scan(&pending); err != nil {
				return err
			}
			if pending > 0 {
				e := platform.Conflict("USER_HAS_PENDING_APPLICATIONS", "该用户仍有待审核申请，请先由本人取消或由审核员处理后再停用")
				e.Details = map[string]any{"pending_count": pending}
				return e
			}
		}
		now := platform.NowMillis()
		if status != newStatus {
			if _, err := conn.ExecContext(ctx, "UPDATE users SET display_name=?, status=?, token_version=token_version+1, updated_at=? WHERE id=?", name, newStatus, now, uid); err != nil {
				return err
			}
		} else {
			if _, err := conn.ExecContext(ctx, "UPDATE users SET display_name=?, updated_at=? WHERE id=?", name, now, uid); err != nil {
				return err
			}
		}
		if err := auditlog.Write(ctx, conn, auditlog.Entry{ActorID: actor.ID, Action: "user_updated", TargetType: "user", TargetID: uid,
			Before: map[string]any{"display_name": "", "status": status}, After: map[string]any{"display_name": name, "status": newStatus},
			IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}); err != nil {
			return err
		}
		updated = map[string]any{"id": uid, "display_name": name, "status": newStatus}
		return nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, updated)
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	uid := chi.URLParam(r, "uid")
	actor, _ := auth.UserFrom(r.Context())
	password, genErr := platform.RandomPassword(16)
	if genErr != nil {
		s.fail(w, r, genErr)
		return
	}
	hash, err := auth.HashPassword(password, s.cfg.BcryptCost)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	err = s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, "UPDATE users SET password_hash=?, must_change_password=1, token_version=token_version+1, updated_at=? WHERE id=?", hash, platform.NowMillis(), uid)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return platform.NotFound("USER_NOT_FOUND", "用户不存在")
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{ActorID: actor.ID, Action: "user_password_reset", TargetType: "user", TargetID: uid, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"initial_password": password, "must_change_password": true})
}

func (s *Server) handleAdminGrantSuper(w http.ResponseWriter, r *http.Request) {
	s.changeSuperRole(w, r, true)
}
func (s *Server) handleAdminRevokeSuper(w http.ResponseWriter, r *http.Request) {
	s.changeSuperRole(w, r, false)
}

func (s *Server) changeSuperRole(w http.ResponseWriter, r *http.Request, grant bool) {
	uid := chi.URLParam(r, "uid")
	actor, _ := auth.UserFrom(r.Context())
	m := s.metaFrom(r)
	action := "super_admin_revoked"
	if grant {
		action = "super_admin_granted"
	}
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var status string
		if err := conn.QueryRowContext(ctx, "SELECT status FROM users WHERE id=?", uid).Scan(&status); err != nil {
			return platform.NotFound("USER_NOT_FOUND", "用户不存在")
		}
		var exists int
		qErr := conn.QueryRowContext(ctx, "SELECT 1 FROM system_roles WHERE user_id=? AND role='super_admin'", uid).Scan(&exists)
		hasRole := qErr == nil
		if grant {
			if status != "active" {
				return platform.Conflict("USER_DISABLED", "已停用账号不能被授予超级管理员")
			}
			if !hasRole {
				if _, err := conn.ExecContext(ctx, "INSERT INTO system_roles(user_id, role) VALUES (?, 'super_admin')", uid); err != nil {
					return err
				}
			}
		} else if hasRole {
			var count int
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM system_roles sr JOIN users u ON u.id=sr.user_id WHERE sr.role='super_admin' AND u.status='active'`).Scan(&count); err != nil {
				return err
			}
			if count <= 1 {
				return platform.Conflict("LAST_SUPER_ADMIN", "系统必须至少保留一名有效的超级管理员")
			}
			if _, err := conn.ExecContext(ctx, "DELETE FROM system_roles WHERE user_id=? AND role='super_admin'", uid); err != nil {
				return err
			}
		}
		if _, err := conn.ExecContext(ctx, "UPDATE users SET token_version=token_version+1, updated_at=? WHERE id=?", platform.NowMillis(), uid); err != nil {
			return err
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{ActorID: actor.ID, Action: action, TargetType: "user", TargetID: uid, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"id": uid, "is_super_admin": grant})
}

func (s *Server) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	s.listAuditLogs(w, r, false)
}

func (s *Server) listAuditLogs(w http.ResponseWriter, r *http.Request, workspaceOnly bool) {
	wsID := chi.URLParam(r, "ws")
	page, size := platform.PageParams(r)
	clauses := []string{"1=1"}
	args := []any{}
	if workspaceOnly {
		clauses = append(clauses, "l.workspace_id=?")
		args = append(args, wsID)
	} else if v := strings.TrimSpace(r.URL.Query().Get("workspace_id")); v != "" {
		clauses = append(clauses, "l.workspace_id=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("action")); v != "" {
		clauses = append(clauses, "l.action=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("actor_id")); v != "" {
		clauses = append(clauses, "l.actor_id=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("target_id")); v != "" {
		clauses = append(clauses, "l.target_id=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("date_from")); v != "" {
		ms, err := platform.ParseISODate(v, false)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		clauses = append(clauses, "l.created_at>=?")
		args = append(args, ms)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("date_to")); v != "" {
		ms, err := platform.ParseISODate(v, true)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		clauses = append(clauses, "l.created_at<=?")
		args = append(args, ms)
	}
	where := strings.Join(clauses, " AND ")
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM audit_logs l WHERE "+where, args...).Scan(&total); err != nil {
		s.fail(w, r, err)
		return
	}
	qArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(r.Context(), `SELECT l.id, l.workspace_id, COALESCE(w.name,''), COALESCE(l.actor_id,''), COALESCE(u.display_name,'系统'), COALESCE(u.username,''),
l.action, l.target_type, l.target_id, l.reason, l.before_json, l.after_json, l.ip, l.user_agent, l.request_id, l.created_at
FROM audit_logs l LEFT JOIN users u ON u.id=l.actor_id LEFT JOIN workspaces w ON w.id=l.workspace_id
WHERE `+where+` ORDER BY l.created_at DESC, l.id DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, wsName, actorID, actorName, actorUsername, action, targetType, targetID, reason, beforeRaw, afterRaw, ip, ua, reqID string
		var ws sql.NullString
		var createdAt int64
		if err := rows.Scan(&id, &ws, &wsName, &actorID, &actorName, &actorUsername, &action, &targetType, &targetID, &reason, &beforeRaw, &afterRaw, &ip, &ua, &reqID, &createdAt); err != nil {
			s.fail(w, r, err)
			return
		}
		var beforeObj, afterObj any
		_ = json.Unmarshal([]byte(beforeRaw), &beforeObj)
		_ = json.Unmarshal([]byte(afterRaw), &afterObj)
		var wsVal any
		if ws.Valid {
			wsVal = ws.String
		}
		items = append(items, map[string]any{
			"id": id, "workspace_id": wsVal, "workspace_name": wsName, "actor_id": actorID, "actor_name": actorName, "actor_username": actorUsername,
			"action": action, "target_type": targetType, "target_id": targetID, "reason": reason, "before": beforeObj, "after": afterObj,
			"ip": ip, "user_agent": ua, "request_id": reqID, "created_at": platform.FormatTime(createdAt),
		})
	}
	platform.WriteJSON(w, 200, map[string]any{"items": items, "page": page, "page_size": size, "total": total})
}
