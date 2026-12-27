package api

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/platform"
)

var workspaceCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)
var timePattern = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         string   `json:"name"`
		Code         string   `json:"code"`
		AdminUserIDs []string `json:"admin_user_ids"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Code = strings.TrimSpace(body.Code)
	if utf8.RuneCountInString(body.Name) < 2 || utf8.RuneCountInString(body.Name) > 64 {
		s.fail(w, r, platform.BadRequest("INVALID_WORKSPACE_NAME", "工作区名称长度须为 2–64 个字符"))
		return
	}
	if !workspaceCodePattern.MatchString(body.Code) {
		s.fail(w, r, platform.BadRequest("INVALID_WORKSPACE_CODE", "工作区编码须为 2–32 位字母、数字、下划线或连字符"))
		return
	}
	id := platform.UUID()
	now := platform.NowMillis()
	actor, _ := auth.UserFrom(r.Context())
	m := s.metaFrom(r)
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, "INSERT INTO workspaces(id, name, code, status, created_at, updated_at) VALUES (?,?,?,'active',?,?)", id, body.Name, body.Code, now, now); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO workspace_settings(workspace_id, export_enabled, export_time, export_timezone, export_retention_count, updated_at)
VALUES (?, 1, '18:00', 'Asia/Shanghai', ?, ?)`, id, s.cfg.ExportDefaultRetention, now); err != nil {
			return err
		}
		for _, uid := range body.AdminUserIDs {
			uid = strings.TrimSpace(uid)
			if uid == "" {
				continue
			}
			var one int
			err := conn.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id=? AND status='active'", uid).Scan(&one)
			if err != nil {
				return platform.BadRequest("INVALID_MEMBER_USER", "指定的初始管理员用户不存在或未启用")
			}
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_members(workspace_id, user_id, created_at) VALUES (?,?,?)", id, uid, now); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,'workspace_admin')", id, uid); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{ActorID: actor.ID, Action: "workspace_created", TargetType: "workspace", TargetID: id,
			After: map[string]any{"name": body.Name, "code": body.Code}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			s.fail(w, r, platform.Conflict("WORKSPACE_CODE_EXISTS", "工作区编码已存在"))
		} else {
			s.fail(w, r, err)
		}
		return
	}
	_ = s.exporter.ReloadWorkspace(r.Context(), id)
	platform.WriteJSON(w, 201, map[string]any{"id": id, "name": body.Name, "code": body.Code, "status": "active"})
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	list, err := s.userWorkspaceSummaries(r, u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"items": list, "total": len(list)})
}

func (s *Server) handleGetWorkspace(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if !acc.Member && !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "无权查看该工作区"))
		return
	}
	var name, code, status string
	var createdAt int64
	if err := s.db.QueryRowContext(r.Context(), "SELECT name, code, status, created_at FROM workspaces WHERE id=?", acc.WorkspaceID).Scan(&name, &code, &status, &createdAt); err != nil {
		s.fail(w, r, platform.NotFound("WORKSPACE_NOT_FOUND", "工作区不存在"))
		return
	}
	var memberCount, templateCount, pendingCount int
	_ = s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM workspace_members WHERE workspace_id=?", acc.WorkspaceID).Scan(&memberCount)
	_ = s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM number_templates WHERE workspace_id=? AND status='active'", acc.WorkspaceID).Scan(&templateCount)
	_ = s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM applications WHERE workspace_id=? AND status='pending'", acc.WorkspaceID).Scan(&pendingCount)
	platform.WriteJSON(w, 200, map[string]any{
		"id": acc.WorkspaceID, "name": name, "code": code, "status": status, "created_at": platform.FormatTime(createdAt),
		"is_member": acc.Member, "is_admin": u.IsSuperAdmin || acc.Admin, "is_reviewer": acc.Member && acc.Reviewer,
		"is_super_admin": u.IsSuperAdmin, "member_count": memberCount, "active_template_count": templateCount, "pending_count": pendingCount,
	})
}

func (s *Server) handlePatchWorkspace(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	if !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("SUPER_ADMIN_REQUIRED", "修改工作区名称、编码或启停状态仅超级管理员可操作"))
		return
	}
	acc, _ := accessFrom(r.Context())
	var body struct {
		Name   *string `json:"name"`
		Code   *string `json:"code"`
		Status *string `json:"status"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	var out map[string]any
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var name, code, status string
		if err := conn.QueryRowContext(ctx, "SELECT name, code, status FROM workspaces WHERE id=?", acc.WorkspaceID).Scan(&name, &code, &status); err != nil {
			return err
		}
		before := map[string]any{"name": name, "code": code, "status": status}
		if body.Name != nil {
			name = strings.TrimSpace(*body.Name)
			if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 64 {
				return platform.BadRequest("INVALID_WORKSPACE_NAME", "工作区名称长度须为 2–64 个字符")
			}
		}
		if body.Code != nil {
			code = strings.TrimSpace(*body.Code)
			if !workspaceCodePattern.MatchString(code) {
				return platform.BadRequest("INVALID_WORKSPACE_CODE", "工作区编码格式不正确")
			}
		}
		if body.Status != nil {
			if *body.Status != "active" && *body.Status != "disabled" {
				return platform.BadRequest("INVALID_STATUS", "工作区状态只能是 active 或 disabled")
			}
			status = *body.Status
		}
		if _, err := conn.ExecContext(ctx, "UPDATE workspaces SET name=?, code=?, status=?, updated_at=? WHERE id=?", name, code, status, platform.NowMillis(), acc.WorkspaceID); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "workspace_updated", TargetType: "workspace", TargetID: acc.WorkspaceID,
			Before: before, After: map[string]any{"name": name, "code": code, "status": status}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}); err != nil {
			return err
		}
		out = map[string]any{"id": acc.WorkspaceID, "name": name, "code": code, "status": status}
		return nil
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			s.fail(w, r, platform.Conflict("WORKSPACE_CODE_EXISTS", "工作区编码已存在"))
		} else {
			s.fail(w, r, err)
		}
		return
	}
	platform.WriteJSON(w, 200, out)
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT u.id, u.username, u.display_name, u.status FROM workspace_members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? ORDER BY u.display_name`, acc.WorkspaceID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type memberRow struct {
		ID, Username, DisplayName, Status string
	}
	var list []memberRow
	for rows.Next() {
		var m memberRow
		if err := rows.Scan(&m.ID, &m.Username, &m.DisplayName, &m.Status); err != nil {
			rows.Close()
			s.fail(w, r, err)
			return
		}
		list = append(list, m)
	}
	rows.Close()
	out := []map[string]any{}
	for _, m := range list {
		rrows, err := s.db.QueryContext(r.Context(), "SELECT role FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", acc.WorkspaceID, m.ID)
		if err != nil {
			continue
		}
		roles := []string{}
		for rrows.Next() {
			var role string
			if rrows.Scan(&role) == nil {
				roles = append(roles, role)
			}
		}
		rrows.Close()
		out = append(out, map[string]any{"user_id": m.ID, "username": m.Username, "display_name": m.DisplayName, "status": m.Status, "roles": roles})
	}
	platform.WriteJSON(w, 200, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		UserID   string   `json:"user_id"`
		Username string   `json:"username"`
		Roles    []string `json:"roles"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := validateRoles(body.Roles); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		uid := strings.TrimSpace(body.UserID)
		if uid == "" && strings.TrimSpace(body.Username) != "" {
			if err := conn.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", strings.TrimSpace(body.Username)).Scan(&uid); err != nil {
				return platform.NotFound("USER_NOT_FOUND", "未找到该登录名对应的用户")
			}
		}
		var status string
		if err := conn.QueryRowContext(ctx, "SELECT status FROM users WHERE id=?", uid).Scan(&status); err != nil {
			return platform.NotFound("USER_NOT_FOUND", "用户不存在")
		}
		if status != "active" {
			return platform.Conflict("USER_DISABLED", "不能将已停用用户加入工作区")
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_members(workspace_id, user_id, created_at) VALUES (?,?,?) ON CONFLICT(workspace_id,user_id) DO NOTHING", acc.WorkspaceID, uid, platform.NowMillis()); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, "DELETE FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", acc.WorkspaceID, uid); err != nil {
			return err
		}
		for _, role := range body.Roles {
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,?)", acc.WorkspaceID, uid, role); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "member_added", TargetType: "user", TargetID: uid,
			After: map[string]any{"roles": body.Roles}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 201, map[string]any{"ok": true})
}

func validateRoles(roles []string) error {
	for _, r := range roles {
		if r != "workspace_admin" && r != "reviewer" {
			return platform.BadRequest("INVALID_MEMBER_ROLE", "工作区角色只支持 workspace_admin 或 reviewer")
		}
	}
	return nil
}

func (s *Server) handleUpdateMemberRoles(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	uid := chi.URLParam(r, "uid")
	var body struct {
		Roles []string `json:"roles"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := validateRoles(body.Roles); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var one int
		if err := conn.QueryRowContext(ctx, "SELECT 1 FROM workspace_members WHERE workspace_id=? AND user_id=?", acc.WorkspaceID, uid).Scan(&one); err != nil {
			return platform.NotFound("MEMBER_NOT_FOUND", "该用户不是当前工作区成员")
		}
		if _, err := conn.ExecContext(ctx, "DELETE FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", acc.WorkspaceID, uid); err != nil {
			return err
		}
		for _, role := range body.Roles {
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,?)", acc.WorkspaceID, uid, role); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "member_roles_updated", TargetType: "user", TargetID: uid,
			After: map[string]any{"roles": body.Roles}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	uid := chi.URLParam(r, "uid")
	m := s.metaFrom(r)
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var pending int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM applications WHERE workspace_id=? AND applicant_id=? AND status='pending'", acc.WorkspaceID, uid).Scan(&pending); err != nil {
			return err
		}
		if pending > 0 {
			e := platform.Conflict("MEMBER_HAS_PENDING_APPLICATIONS", "该成员在当前工作区仍有待审核申请，不能移除。请先由本人取消或由审核员处理。")
			e.Details = map[string]any{"pending_count": pending}
			return e
		}
		res, err := conn.ExecContext(ctx, "DELETE FROM workspace_members WHERE workspace_id=? AND user_id=?", acc.WorkspaceID, uid)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return platform.NotFound("MEMBER_NOT_FOUND", "该用户不是当前工作区成员")
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "member_removed", TargetType: "user", TargetID: uid, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var enabled int
	var t, tz string
	var retention int
	if err := s.db.QueryRowContext(r.Context(), "SELECT export_enabled, export_time, export_timezone, export_retention_count FROM workspace_settings WHERE workspace_id=?", acc.WorkspaceID).
		Scan(&enabled, &t, &tz, &retention); err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"export_enabled": enabled == 1, "export_time": t, "export_timezone": tz, "export_retention_count": retention, "next_run_at": s.exporter.NextRun(acc.WorkspaceID)})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		ExportEnabled        bool   `json:"export_enabled"`
		ExportTime           string `json:"export_time"`
		ExportTimezone       string `json:"export_timezone"`
		ExportRetentionCount int    `json:"export_retention_count"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.ExportTime = strings.TrimSpace(body.ExportTime)
	body.ExportTimezone = strings.TrimSpace(body.ExportTimezone)
	if !timePattern.MatchString(body.ExportTime) {
		s.fail(w, r, platform.BadRequest("INVALID_EXPORT_TIME", "导出时间须为 HH:MM 24 小时格式，例如 18:00"))
		return
	}
	if body.ExportTimezone == "" || body.ExportTimezone == "Local" {
		s.fail(w, r, platform.BadRequest("INVALID_TIMEZONE", "请选择明确的 IANA 时区，例如 Asia/Shanghai"))
		return
	}
	if _, err := time.LoadLocation(body.ExportTimezone); err != nil {
		s.fail(w, r, platform.BadRequest("INVALID_TIMEZONE", "时区不是有效的 IANA 时区名称"))
		return
	}
	if body.ExportRetentionCount < 1 || body.ExportRetentionCount > 100 {
		s.fail(w, r, platform.BadRequest("INVALID_RETENTION", "保留份数须为 1–100"))
		return
	}
	m := s.metaFrom(r)
	enabled := 0
	if body.ExportEnabled {
		enabled = 1
	}
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `UPDATE workspace_settings SET export_enabled=?, export_time=?, export_timezone=?, export_retention_count=?, updated_at=? WHERE workspace_id=?`,
			enabled, body.ExportTime, body.ExportTimezone, body.ExportRetentionCount, platform.NowMillis(), acc.WorkspaceID); err != nil {
			return err
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "export_settings_updated", TargetType: "workspace", TargetID: acc.WorkspaceID,
			After: body, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.exporter.ReloadWorkspace(r.Context(), acc.WorkspaceID); err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"ok": true, "next_run_at": s.exporter.NextRun(acc.WorkspaceID)})
}

func (s *Server) handleWorkspaceAuditLogs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	s.listAuditLogs(w, r, true)
}
