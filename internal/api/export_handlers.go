package api

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auth"
	"docnumhub/internal/exporter"
	"docnumhub/internal/platform"
)

func (s *Server) handleListExports(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	page, size := platform.PageParams(r)
	list, total, err := s.exporter.ListJobs(r.Context(), acc.WorkspaceID, page, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	latest, _ := s.exporter.LatestSucceeded(r.Context(), acc.WorkspaceID)
	platform.WriteJSON(w, 200, map[string]any{"items": list, "page": page, "page_size": size, "total": total, "latest_succeeded": latest, "next_scheduled_at": s.exporter.NextRun(acc.WorkspaceID)})
}

func (s *Server) handleRunExport(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireWorkspaceAdmin(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var body exporter.Filter
	if r.Body != nil && r.ContentLength != 0 {
		if err := platform.DecodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	job, created, err := s.exporter.Enqueue(r.Context(), acc.WorkspaceID, "manual", body, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	code := 201
	if !created {
		code = 202
	}
	platform.WriteJSON(w, code, map[string]any{"job": job, "created": created})
}

func (s *Server) findAccessibleExport(r *http.Request, jobID string) (*exporter.Job, error) {
	u, _ := auth.UserFrom(r.Context())
	jobs, err := s.exporter.GetJobAny(r.Context(), jobID)
	if err != nil {
		return nil, err
	}
	if u.IsSuperAdmin {
		return jobs, nil
	}
	var isAdmin bool
	err = s.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM workspace_members m JOIN workspace_member_roles r ON r.workspace_id=m.workspace_id AND r.user_id=m.user_id AND r.role='workspace_admin' WHERE m.workspace_id=? AND m.user_id=?)`, jobs.WorkspaceID, u.ID).Scan(&isAdmin)
	if err != nil || !isAdmin {
		return nil, platform.Forbidden("EXPORT_ADMIN_REQUIRED", "下载或查看导出任务需要该工作区的管理员权限")
	}
	return jobs, nil
}

func (s *Server) handleGetExportAny(w http.ResponseWriter, r *http.Request) {
	job, err := s.findAccessibleExport(r, chi.URLParam(r, "job_id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"job": job})
}

func (s *Server) handleLatestExportAny(w http.ResponseWriter, r *http.Request) {
	// 跨工作区查询最近导出需要明确指定 workspace_id 参数，防止越权遍历。
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "" {
		s.fail(w, r, platform.BadRequest("WORKSPACE_REQUIRED", "请提供 workspace_id 参数"))
		return
	}
	u, _ := auth.UserFrom(r.Context())
	acc := &workspaceAccess{WorkspaceID: wsID}
	_ = s.db.QueryRowContext(r.Context(), "SELECT status FROM workspaces WHERE id=?", wsID).Scan(&acc.Status)
	var isAdmin bool
	_ = s.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM workspace_members m JOIN workspace_member_roles r ON r.workspace_id=m.workspace_id AND r.user_id=m.user_id AND r.role='workspace_admin' WHERE m.workspace_id=? AND m.user_id=?)`, wsID, u.ID).Scan(&isAdmin)
	if err := requireWorkspaceAdmin(u, &workspaceAccess{WorkspaceID: wsID, Member: isAdmin || u.IsSuperAdmin, Admin: isAdmin}); err != nil {
		s.fail(w, r, err)
		return
	}
	_ = acc
	job, err := s.exporter.LatestSucceeded(r.Context(), wsID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, map[string]any{"job": job})
}

func (s *Server) handleDownloadExportAny(w http.ResponseWriter, r *http.Request) {
	job, err := s.findAccessibleExport(r, chi.URLParam(r, "job_id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pathOnDisk, fileName, err := s.exporter.FileForDownload(r.Context(), job.WorkspaceID, job.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	escaped := url.PathEscape(fileName)
	asciiFallback := "docnumhub-export-" + job.ID[:8] + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+asciiFallback+`"; filename*=UTF-8''`+escaped)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, pathOnDisk)
}
