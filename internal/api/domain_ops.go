package api

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/platform"
)

// validateNewUserFields 与管理员创建用户接口使用同一套字段校验。
func validateNewUserFields(username, displayName string) error {
	if !validUsername(username) {
		return platform.BadRequest("INVALID_USERNAME", "登录名须为 3–64 位字母、数字或 . _ - @ 字符")
	}
	if displayName == "" || utf8.RuneCountInString(displayName) > 64 {
		return platform.BadRequest("INVALID_DISPLAY_NAME", "显示姓名不能为空且不能超过 64 个字符")
	}
	return nil
}

type newUserRecord struct {
	Username           string
	DisplayName        string
	PasswordHash       string
	MustChangePassword bool
	ActorID            string
	Meta               requestMeta
}

// createUserRecord 在事务内按真实创建用户流程写入用户并记录 user_created 审计。
func createUserRecord(ctx context.Context, conn *sql.Conn, p newUserRecord) (string, error) {
	id := platform.UUID()
	now := platform.NowMillis()
	mustChange := 0
	if p.MustChangePassword {
		mustChange = 1
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO users(id, username, password_hash, display_name, status, must_change_password, token_version, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, 'active', ?, 1, ?, ?, ?)`, id, p.Username, p.PasswordHash, p.DisplayName, mustChange, p.ActorID, now, now); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, conn, auditlog.Entry{
		ActorID: p.ActorID, Action: "user_created", TargetType: "user", TargetID: id,
		After: map[string]any{"username": p.Username, "display_name": p.DisplayName},
		IP:    p.Meta.IP, UserAgent: p.Meta.UserAgent, RequestID: p.Meta.RequestID,
	}); err != nil {
		return "", err
	}
	return id, nil
}

type createWorkspaceInput struct {
	Name         string
	Code         string
	AdminUserIDs []string
	ActorID      string
	Meta         requestMeta
}

// createWorkspace 按真实创建工作区流程完成字段校验、默认导出设置初始化、初始管理员加入、
// workspace_created 审计与导出调度热注册，供 HTTP 接口和测试数据生成共用。
func (s *Server) createWorkspace(ctx context.Context, in createWorkspaceInput) (string, error) {
	name := strings.TrimSpace(in.Name)
	code := strings.TrimSpace(in.Code)
	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 64 {
		return "", platform.BadRequest("INVALID_WORKSPACE_NAME", "工作区名称长度须为 2–64 个字符")
	}
	if !workspaceCodePattern.MatchString(code) {
		return "", platform.BadRequest("INVALID_WORKSPACE_CODE", "工作区编码须为 2–32 位字母、数字、下划线或连字符")
	}
	id := platform.UUID()
	now := platform.NowMillis()
	err := s.db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, "INSERT INTO workspaces(id, name, code, status, created_at, updated_at) VALUES (?,?,?,'active',?,?)", id, name, code, now, now); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO workspace_settings(workspace_id, export_enabled, export_time, export_timezone, export_retention_count, updated_at)
VALUES (?, 1, '18:00', 'Asia/Shanghai', ?, ?)`, id, s.cfg.ExportDefaultRetention, now); err != nil {
			return err
		}
		for _, uid := range in.AdminUserIDs {
			uid = strings.TrimSpace(uid)
			if uid == "" {
				continue
			}
			var one int
			if err := conn.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id=? AND status='active'", uid).Scan(&one); err != nil {
				return platform.BadRequest("INVALID_MEMBER_USER", "指定的初始管理员用户不存在或未启用")
			}
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_members(workspace_id, user_id, created_at) VALUES (?,?,?)", id, uid, now); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,'workspace_admin')", id, uid); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{
			ActorID: in.ActorID, Action: "workspace_created", TargetType: "workspace", TargetID: id,
			After: map[string]any{"name": name, "code": code},
			IP:    in.Meta.IP, UserAgent: in.Meta.UserAgent, RequestID: in.Meta.RequestID,
		})
	})
	if err != nil {
		return "", err
	}
	_ = s.exporter.ReloadWorkspace(ctx, id)
	return id, nil
}

type addMemberInput struct {
	WorkspaceID string
	UserID      string
	Username    string
	Roles       []string
	ActorID     string
	Meta        requestMeta
}

// addMemberInTx 在事务内按真实「添加成员」流程校验角色与用户状态、写入成员及角色并记录 member_added 审计。
func addMemberInTx(ctx context.Context, conn *sql.Conn, in addMemberInput) error {
	if err := validateRoles(in.Roles); err != nil {
		return err
	}
	uid := strings.TrimSpace(in.UserID)
	if uid == "" && strings.TrimSpace(in.Username) != "" {
		if err := conn.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", strings.TrimSpace(in.Username)).Scan(&uid); err != nil {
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
	if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_members(workspace_id, user_id, created_at) VALUES (?,?,?) ON CONFLICT(workspace_id,user_id) DO NOTHING", in.WorkspaceID, uid, platform.NowMillis()); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "DELETE FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", in.WorkspaceID, uid); err != nil {
		return err
	}
	for _, role := range in.Roles {
		if _, err := conn.ExecContext(ctx, "INSERT INTO workspace_member_roles(workspace_id, user_id, role) VALUES (?,?,?)", in.WorkspaceID, uid, role); err != nil {
			return err
		}
	}
	return auditlog.Write(ctx, conn, auditlog.Entry{
		WorkspaceID: in.WorkspaceID, ActorID: in.ActorID, Action: "member_added", TargetType: "user", TargetID: uid,
		After: map[string]any{"roles": in.Roles},
		IP:    in.Meta.IP, UserAgent: in.Meta.UserAgent, RequestID: in.Meta.RequestID,
	})
}

// addWorkspaceMember 在独立事务中执行真实添加成员流程。
func (s *Server) addWorkspaceMember(ctx context.Context, in addMemberInput) error {
	return s.db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		return addMemberInTx(ctx, conn, in)
	})
}
