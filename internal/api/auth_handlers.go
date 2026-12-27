package api

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/platform"
)

type workspaceAccess struct {
	WorkspaceID string
	Status      string
	Member      bool
	Admin       bool
	Reviewer    bool
}

type accessContextKey struct{}

func accessFrom(ctx context.Context) (*workspaceAccess, bool) {
	a, ok := ctx.Value(accessContextKey{}).(*workspaceAccess)
	return a, ok && a != nil
}

func (s *Server) workspaceContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.UserFrom(r.Context())
		wsID := chi.URLParam(r, "ws")
		acc := &workspaceAccess{WorkspaceID: wsID, Status: "missing"}
		err := s.db.QueryRowContext(r.Context(), "SELECT status FROM workspaces WHERE id=?", wsID).Scan(&acc.Status)
		if err != nil {
			s.fail(w, r, platform.NotFound("WORKSPACE_NOT_FOUND", "工作区不存在"))
			return
		}
		var memberFlag int
		if mErr := s.db.QueryRowContext(r.Context(), "SELECT 1 FROM workspace_members WHERE workspace_id=? AND user_id=?", wsID, u.ID).Scan(&memberFlag); mErr == nil {
			acc.Member = true
		}
		rrows, qErr := s.db.QueryContext(r.Context(), "SELECT role FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", wsID, u.ID)
		if qErr == nil {
			for rrows.Next() {
				var role string
				if rrows.Scan(&role) == nil {
					if role == "workspace_admin" {
						acc.Admin = true
					} else if role == "reviewer" {
						acc.Reviewer = true
					}
				}
			}
			rrows.Close()
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accessContextKey{}, acc)))
	})
}

func requireMember(acc *workspaceAccess) error {
	if !acc.Member {
		return platform.Forbidden("MEMBERSHIP_REQUIRED", "你需要是该工作区成员才能执行此操作")
	}
	return nil
}

func requireWorkspaceAdmin(u *auth.User, acc *workspaceAccess) error {
	if u.IsSuperAdmin || (acc.Member && acc.Admin) {
		return nil
	}
	return platform.Forbidden("WORKSPACE_ADMIN_REQUIRED", "该操作需要工作区管理员权限")
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	token, expires, u, err := s.auth.Login(r.Context(), body.Username, body.Password, m.IP)
	if err != nil {
		if strings.Contains(err.Error(), "LOGIN_RATE_LIMITED") {
			w.Header().Set("Retry-After", "900")
		}
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{
		"token": token, "expires_at": expires.UTC().Format("2006-01-02T15:04:05Z"), "user": u,
	})
}

func (s *Server) userWorkspaceSummaries(r *http.Request, u *auth.User) ([]map[string]any, error) {
	query := `SELECT w.id, w.name, w.code, w.status,
COALESCE(m.user_id IS NOT NULL, 0) AS is_member
FROM workspaces w LEFT JOIN workspace_members m ON m.workspace_id=w.id AND m.user_id=?`
	args := []any{u.ID}
	if !u.IsSuperAdmin {
		query += " WHERE m.user_id IS NOT NULL"
	}
	query += " ORDER BY w.name"
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, code, status string
		var isMember int
		if err := rows.Scan(&id, &name, &code, &status, &isMember); err != nil {
			return nil, err
		}
		roles := []string{}
		rrows, err := s.db.QueryContext(r.Context(), "SELECT role FROM workspace_member_roles WHERE workspace_id=? AND user_id=?", id, u.ID)
		if err != nil {
			return nil, err
		}
		for rrows.Next() {
			var role string
			if rrows.Scan(&role) == nil {
				roles = append(roles, role)
			}
		}
		rrows.Close()
		out = append(out, map[string]any{
			"id": id, "name": name, "code": code, "status": status, "is_member": isMember == 1,
			"roles": roles, "can_manage": u.IsSuperAdmin || containsString(roles, "workspace_admin"),
			"can_review": isMember == 1 && containsString(roles, "reviewer"),
		})
	}
	return out, rows.Err()
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	workspaces, err := s.userWorkspaceSummaries(r, u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"user": u, "workspaces": workspaces})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	var body struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	token, expires, fresh, err := s.auth.ChangePassword(r.Context(), u, body.OldPassword, body.NewPassword)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	_ = auditlog.Write(r.Context(), s.db, auditlog.Entry{ActorID: u.ID, Action: "password_changed", TargetType: "user", TargetID: u.ID, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	platform.WriteJSON(w, 200, map[string]any{"token": token, "expires_at": expires.UTC().Format("2006-01-02T15:04:05Z"), "user": fresh})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	platform.WriteJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	_, err := s.db.ExecContext(r.Context(), "UPDATE users SET token_version=token_version+1, updated_at=? WHERE id=?", platform.NowMillis(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"ok": true})
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func validUsername(username string) bool {
	if len(username) < 3 || len(username) > 64 {
		return false
	}
	for _, r := range username {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._-@", r) {
			continue
		}
		return false
	}
	return true
}
