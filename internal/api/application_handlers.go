package api

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auth"
	"docnumhub/internal/platform"
)

type applicationRow struct {
	ID, WorkspaceID, TemplateID          string
	ApplicantID, ApplicantName, Username string
	Number                               int64
	Display, TplName, Status             string
	TplYear                              int64
	ReviewedBy, ReviewerName             string
	ReviewedAt                           sql.NullInt64
	ReviewComment                        string
	CancelledAt                          sql.NullInt64
	VoidedBy, VoiderName                 string
	VoidedAt                             sql.NullInt64
	VoidReason                           string
	CreatedAt, UpdatedAt                 int64
}

func (r applicationRow) toMap() map[string]any {
	return map[string]any{
		"id": r.ID, "workspace_id": r.WorkspaceID, "template_id": r.TemplateID,
		"applicant_id": r.ApplicantID, "applicant_name": r.ApplicantName, "applicant_username": r.Username,
		"number": r.Number, "display_snapshot": r.Display, "template_name_snapshot": r.TplName, "template_year": r.TplYear,
		"status": r.Status, "reviewed_by": r.ReviewedBy, "reviewer_name": r.ReviewerName,
		"reviewed_at": platform.FormatTimePtr(r.ReviewedAt), "review_comment": r.ReviewComment,
		"cancelled_at": platform.FormatTimePtr(r.CancelledAt), "voided_by": r.VoidedBy, "voider_name": r.VoiderName,
		"voided_at": platform.FormatTimePtr(r.VoidedAt), "void_reason": r.VoidReason,
		"created_at": platform.FormatTime(r.CreatedAt), "updated_at": platform.FormatTime(r.UpdatedAt),
	}
}

const applicationColumns = `SELECT a.id, a.workspace_id, a.template_id, a.applicant_id, COALESCE(u.display_name,''), COALESCE(u.username,''),
a.number, a.display_snapshot, a.template_name_snapshot, a.template_year, a.status,
COALESCE(a.reviewed_by,''), COALESCE(ru.display_name,''), a.reviewed_at, a.review_comment, a.cancelled_at,
COALESCE(a.voided_by,''), COALESCE(vu.display_name,''), a.voided_at, a.void_reason, a.created_at, a.updated_at
FROM applications a JOIN users u ON u.id=a.applicant_id
LEFT JOIN users ru ON ru.id=a.reviewed_by LEFT JOIN users vu ON vu.id=a.voided_by`

func scanApplicationRow(rows *sql.Rows) (applicationRow, error) {
	var r applicationRow
	err := rows.Scan(&r.ID, &r.WorkspaceID, &r.TemplateID, &r.ApplicantID, &r.ApplicantName, &r.Username,
		&r.Number, &r.Display, &r.TplName, &r.TplYear, &r.Status, &r.ReviewedBy, &r.ReviewerName, &r.ReviewedAt,
		&r.ReviewComment, &r.CancelledAt, &r.VoidedBy, &r.VoiderName, &r.VoidedAt, &r.VoidReason, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (s *Server) handleCreateApplication(w http.ResponseWriter, r *http.Request) {
	acc, _ := accessFrom(r.Context())
	if !acc.Member {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "申请文号需要该工作区成员身份"))
		return
	}
	var body struct {
		TemplateID     string `json:"template_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.alloc.Take(r.Context(), acc.WorkspaceID, strings.TrimSpace(body.TemplateID), strings.TrimSpace(body.IdempotencyKey), s.actorFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	statusCode := 201
	if result.Replay {
		statusCode = 200
	}
	platform.WriteJSON(w, statusCode, result)
}

func (s *Server) applicationScopeWhere(r *http.Request, prefix string) (string, []any, error) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	mineOnly := r.URL.Query().Get("mine") == "1"
	canFull := !mineOnly && (u.IsSuperAdmin || (acc.Member && (acc.Admin || acc.Reviewer)))
	clauses := []string{prefix + ".workspace_id=?"}
	args := []any{acc.WorkspaceID}
	if !canFull {
		clauses = append(clauses, prefix+".applicant_id=?")
		args = append(args, u.ID)
	}
	if st := strings.TrimSpace(r.URL.Query().Get("status")); st != "" {
		switch st {
		case "pending", "approved", "rejected", "cancelled", "voided":
			clauses = append(clauses, prefix+".status=?")
			args = append(args, st)
		default:
			return "", nil, platform.BadRequest("INVALID_STATUS_FILTER", "申请状态筛选值无效")
		}
	}
	if tid := strings.TrimSpace(r.URL.Query().Get("template_id")); tid != "" {
		clauses = append(clauses, prefix+".template_id=?")
		args = append(args, tid)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		clauses = append(clauses, "("+prefix+".display_snapshot LIKE ? OR "+prefix+".template_name_snapshot LIKE ? OR COALESCE(u.display_name,'') LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	if v := strings.TrimSpace(r.URL.Query().Get("date_from")); v != "" {
		ms, err := platform.ParseISODate(v, false)
		if err != nil {
			return "", nil, err
		}
		clauses = append(clauses, prefix+".created_at>=?")
		args = append(args, ms)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("date_to")); v != "" {
		ms, err := platform.ParseISODate(v, true)
		if err != nil {
			return "", nil, err
		}
		clauses = append(clauses, prefix+".created_at<=?")
		args = append(args, ms)
	}
	return strings.Join(clauses, " AND "), args, nil
}

func (s *Server) queryApplications(r *http.Request, where string, args []any, limit int) ([]applicationRow, error) {
	q := applicationColumns + " WHERE " + where + " ORDER BY a.created_at DESC, a.id DESC"
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(r.Context(), q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []applicationRow{}
	for rows.Next() {
		r, err := scanApplicationRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Server) handleListApplications(w http.ResponseWriter, r *http.Request) {
	acc, _ := accessFrom(r.Context())
	u, _ := auth.UserFrom(r.Context())
	if !acc.Member && !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "查看申请记录需要工作区成员或超级管理员身份"))
		return
	}
	page, size := platform.PageParams(r)
	where, args, err := s.applicationScopeWhere(r, "a")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var total int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM applications a JOIN users u ON u.id=a.applicant_id WHERE `+where, args...).Scan(&total); err != nil {
		s.fail(w, r, err)
		return
	}
	pagedArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(r.Context(), applicationColumns+" WHERE "+where+" ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?", pagedArgs...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		row, err := scanApplicationRow(rows)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		items = append(items, row.toMap())
	}
	platform.WriteJSON(w, 200, map[string]any{"items": items, "page": page, "page_size": size, "total": total})
}

func (s *Server) handleGetApplication(w http.ResponseWriter, r *http.Request) {
	acc, _ := accessFrom(r.Context())
	u, _ := auth.UserFrom(r.Context())
	if !acc.Member && !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "无权查看该申请"))
		return
	}
	where, args, err := s.applicationScopeWhere(r, "a")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	where += " AND a.id=?"
	args = append(args, chi.URLParam(r, "id"))
	list, err := s.queryApplications(r, where, args, 1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(list) == 0 {
		s.fail(w, r, platform.NotFound("APPLICATION_NOT_FOUND", "申请记录不存在或你无权查看"))
		return
	}
	platform.WriteJSON(w, 200, list[0].toMap())
}

func (s *Server) handleCancelApplication(w http.ResponseWriter, r *http.Request) {
	acc, _ := accessFrom(r.Context())
	if !acc.Member {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "取消申请需要成员身份"))
		return
	}
	res, err := s.alloc.Cancel(r.Context(), acc.WorkspaceID, chi.URLParam(r, "id"), s.actorFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, res)
}

func (s *Server) handleApproveApplication(w http.ResponseWriter, r *http.Request) {
	s.handleReviewTransition(w, r, "approve")
}
func (s *Server) handleRejectApplication(w http.ResponseWriter, r *http.Request) {
	s.handleReviewTransition(w, r, "reject")
}
func (s *Server) handleVoidApplication(w http.ResponseWriter, r *http.Request) {
	s.handleReviewTransition(w, r, "void")
}

func (s *Server) handleReviewTransition(w http.ResponseWriter, r *http.Request, action string) {
	var body struct {
		Comment string `json:"comment"`
		Reason  string `json:"reason"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := platform.DecodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	actor := s.actorFrom(r)
	acc, _ := accessFrom(r.Context())
	appID := chi.URLParam(r, "id")
	var out any
	var err error
	switch action {
	case "approve":
		out, err = s.alloc.Approve(r.Context(), acc.WorkspaceID, appID, body.Comment, actor)
	case "reject":
		out, err = s.alloc.Reject(r.Context(), acc.WorkspaceID, appID, body.Comment, actor)
	default:
		reason := body.Reason
		if reason == "" {
			reason = body.Comment
		}
		out, err = s.alloc.Void(r.Context(), acc.WorkspaceID, appID, reason, actor)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, out)
}
