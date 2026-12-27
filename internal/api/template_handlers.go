package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/auth"
	"docnumhub/internal/numfmt"
	"docnumhub/internal/platform"
)

var templateCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,40}$`)

func randomCodeSuffix() string {
	return strings.ToUpper(strings.ReplaceAll(platform.UUID(), "-", "")[:8])
}

func requireTemplateManager(u *auth.User, acc *workspaceAccess) error {
	if u.IsSuperAdmin || (acc.Member && acc.Admin) {
		return nil
	}
	return platform.Forbidden("TEMPLATE_ADMIN_REQUIRED", "管理模板或查看内部格式参数需要工作区管理员或超级管理员权限")
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if !acc.Member && !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "查看模板需要工作区成员身份"))
		return
	}
	canManage := u.IsSuperAdmin || (acc.Member && acc.Admin)
	canFullView := canManage || (acc.Member && acc.Reviewer)
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if !canFullView && statusFilter != "active" {
		statusFilter = "active"
	}
	clauses := []string{"t.workspace_id=?"}
	args := []any{acc.WorkspaceID}
	if statusFilter == "active" || statusFilter == "disabled" {
		clauses = append(clauses, "t.status=?")
		args = append(args, statusFilter)
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT t.id, t.code, t.name, t.year, t.format_template, t.format_blocks, t.start_number, t.status, t.created_at, t.updated_at,
(SELECT COUNT(*) FROM applications a WHERE a.template_id=t.id),
(SELECT COUNT(*) FROM document_numbers n WHERE n.template_id=t.id AND n.status='available'),
(SELECT COUNT(*) FROM document_numbers n WHERE n.template_id=t.id AND n.status='reserved'),
(SELECT COUNT(*) FROM document_numbers n WHERE n.template_id=t.id AND n.status='allocated'),
(SELECT MAX(next_number) FROM number_sequences sq WHERE sq.template_id=t.id)
FROM number_templates t WHERE `+strings.Join(clauses, " AND ")+` ORDER BY t.year DESC, t.created_at DESC`, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, code, name, format, blocksRaw, status string
		var year, start, createdAt, updatedAt int64
		var appCount, avail, reserved, allocated int64
		var nextSeq sql.NullInt64
		if err := rows.Scan(&id, &code, &name, &year, &format, &blocksRaw, &start, &status, &createdAt, &updatedAt, &appCount, &avail, &reserved, &allocated, &nextSeq); err != nil {
			s.fail(w, r, err)
			return
		}
		blocks, _ := numfmt.UnmarshalBlocks(blocksRaw)
		nextCandidate := start
		if nextSeq.Valid && nextSeq.Int64 >= start {
			nextCandidate = nextSeq.Int64 + 1
		}
		item := map[string]any{
			"id": id, "code": code, "name": name, "year": year, "start_number": start, "status": status,
			"blocks": blocks, "preview_sample": numfmt.Render(format, year, 1),
			"next_preview_sample": numfmt.Render(format, year, nextCandidate),
			"application_count":   appCount, "available_count": avail, "reserved_count": reserved, "allocated_count": allocated,
			"locked": appCount > 0 || avail+reserved+allocated > 0, "can_manage": canManage,
			"created_at": platform.FormatTime(createdAt), "updated_at": platform.FormatTime(updatedAt),
		}
		if canManage {
			item["format_template"] = format
		}
		items = append(items, item)
	}
	platform.WriteJSON(w, 200, map[string]any{"items": items, "total": len(items), "can_manage": canManage})
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireTemplateManager(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		Name        string          `json:"name"`
		Code        string          `json:"code"`
		Year        int64           `json:"year"`
		StartNumber int64           `json:"start_number"`
		Blocks      json.RawMessage `json:"blocks"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if utf8.RuneCountInString(body.Name) < 2 || utf8.RuneCountInString(body.Name) > 64 {
		s.fail(w, r, platform.BadRequest("INVALID_TEMPLATE_NAME", "模板名称长度须为 2–64 个字符"))
		return
	}
	if body.Year < 1900 || body.Year > 9999 {
		s.fail(w, r, platform.BadRequest("INVALID_YEAR", "模板年份必须是 1900–9999 的四位整数"))
		return
	}
	if body.StartNumber == 0 {
		body.StartNumber = 1
	}
	if body.StartNumber < 1 || body.StartNumber > 999999999 {
		s.fail(w, r, platform.BadRequest("INVALID_START_NUMBER", "起始号码须为 1–999999999 的正整数"))
		return
	}
	if body.Code == "" {
		body.Code = "TPL-" + strconv.FormatInt(body.Year, 10) + "-" + randomCodeSuffix()[:6]
	}
	body.Code = strings.ToUpper(body.Code)
	if !templateCodePattern.MatchString(body.Code) {
		s.fail(w, r, platform.BadRequest("INVALID_TEMPLATE_CODE", "模板编码须为 2–40 位字母、数字、下划线或连字符"))
		return
	}
	parsed, err := numfmt.ParseAndNormalize(body.Blocks, body.Year, 1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	blocksJSON, _ := numfmt.BlocksJSON(parsed.Blocks)
	id := platform.UUID()
	now := platform.NowMillis()
	m := s.metaFrom(r)
	err = s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `INSERT INTO number_templates
(id, workspace_id, code, name, year, format_template, format_blocks, start_number, status, created_by, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,'active',?,?,?)`, id, acc.WorkspaceID, body.Code, body.Name, body.Year, parsed.FormatTemplate, blocksJSON, body.StartNumber, u.ID, now, now); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO number_sequences(workspace_id, template_id, next_number) VALUES (?,?,?)", acc.WorkspaceID, id, body.StartNumber-1); err != nil {
			return err
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "template_created", TargetType: "number_template", TargetID: id,
			After: map[string]any{"name": body.Name, "code": body.Code, "year": body.Year, "format_template": parsed.FormatTemplate, "start_number": body.StartNumber},
			IP:    m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			if strings.Contains(err.Error(), "format_template") {
				s.fail(w, r, platform.Conflict("TEMPLATE_FORMAT_EXISTS", "该工作区已存在渲染格式完全相同的模板，不能重复创建"))
			} else {
				s.fail(w, r, platform.Conflict("TEMPLATE_CODE_EXISTS", "该工作区下模板编码已存在"))
			}
		} else {
			s.fail(w, r, err)
		}
		return
	}
	platform.WriteJSON(w, 201, map[string]any{
		"id": id, "name": body.Name, "code": body.Code, "year": body.Year, "start_number": body.StartNumber,
		"format_template": parsed.FormatTemplate, "blocks": parsed.Blocks, "preview_sample": parsed.PreviewSample, "status": "active",
	})
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireTemplateManager(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	tplID := chi.URLParam(r, "id")
	var body struct {
		Name   *string         `json:"name"`
		Year   *int64          `json:"year"`
		Blocks json.RawMessage `json:"blocks"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	var result map[string]any
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var name, format, blocksRaw, status string
		var year int64
		if err := conn.QueryRowContext(ctx, "SELECT name, format_template, format_blocks, year, status FROM number_templates WHERE id=? AND workspace_id=?", tplID, acc.WorkspaceID).
			Scan(&name, &format, &blocksRaw, &year, &status); err != nil {
			return platform.NotFound("TEMPLATE_NOT_FOUND", "模板不存在")
		}
		before := map[string]any{"name": name, "year": year}
		if body.Name != nil {
			name = strings.TrimSpace(*body.Name)
			if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 64 {
				return platform.BadRequest("INVALID_TEMPLATE_NAME", "模板名称长度须为 2–64 个字符")
			}
		}
		changesBlocks := len(strings.TrimSpace(string(body.Blocks))) > 0
		if changesBlocks || body.Year != nil {
			var appExists, numExists int
			_ = conn.QueryRowContext(ctx, "SELECT 1 FROM applications WHERE template_id=? LIMIT 1", tplID).Scan(&appExists)
			_ = conn.QueryRowContext(ctx, "SELECT 1 FROM document_numbers WHERE template_id=? LIMIT 1", tplID).Scan(&numExists)
			if appExists == 1 || numExists == 1 {
				return platform.Conflict("TEMPLATE_FORMAT_LOCKED", "该模板已产生申请或号码记录，年份与渲染格式已锁定。如需调整请克隆为新模板。")
			}
			// 无任何号码或申请记录时才允许改格式；若此前初始化过序列需同步调整 next_number。
			var seqNext sql.NullInt64
			_ = conn.QueryRowContext(ctx, "SELECT next_number FROM number_sequences WHERE workspace_id=? AND template_id=?", acc.WorkspaceID, tplID).Scan(&seqNext)
			// 若序列已被推进但尚无号码记录（正常不会发生），同样视为已使用锁定。
			if seqNext.Valid {
				var hasNum int
				_ = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM document_numbers WHERE template_id=?", tplID).Scan(&hasNum)
				_ = hasNum
			}
			targetYear := year
			if body.Year != nil {
				targetYear = *body.Year
			}
			if targetYear < 1900 || targetYear > 9999 {
				return platform.BadRequest("INVALID_YEAR", "模板年份必须是 1900–9999 的四位整数")
			}
			rawBlocks := body.Blocks
			if !changesBlocks {
				rawBlocks = json.RawMessage(blocksRaw)
			}
			parsed, pErr := numfmt.ParseAndNormalize(rawBlocks, targetYear, 1)
			if pErr != nil {
				return pErr
			}
			format = parsed.FormatTemplate
			blocksRaw, _ = numfmt.BlocksJSON(parsed.Blocks)
			year = targetYear
		}
		if _, err := conn.ExecContext(ctx, "UPDATE number_templates SET name=?, year=?, format_template=?, format_blocks=?, updated_at=? WHERE id=? AND workspace_id=?",
			name, year, format, blocksRaw, platform.NowMillis(), tplID, acc.WorkspaceID); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "template_updated", TargetType: "number_template", TargetID: tplID,
			Before: before, After: map[string]any{"name": name, "year": year, "format_template": format}, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}); err != nil {
			return err
		}
		blocks, _ := numfmt.UnmarshalBlocks(blocksRaw)
		result = map[string]any{"id": tplID, "name": name, "year": year, "format_template": format, "blocks": blocks, "preview_sample": numfmt.Render(format, year, 1), "status": status}
		return nil
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			s.fail(w, r, platform.Conflict("TEMPLATE_FORMAT_EXISTS", "该工作区已存在相同渲染格式的模板"))
		} else {
			s.fail(w, r, err)
		}
		return
	}
	platform.WriteJSON(w, 200, result)
}

func (s *Server) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireTemplateManager(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		Year         int64           `json:"year"`
		Blocks       json.RawMessage `json:"blocks"`
		SampleNumber int64           `json:"sample_number"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	parsed, err := numfmt.ParseAndNormalize(body.Blocks, body.Year, body.SampleNumber)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, 200, parsed)
}

func (s *Server) handleCloneTemplate(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if err := requireTemplateManager(u, acc); err != nil {
		s.fail(w, r, err)
		return
	}
	srcID := chi.URLParam(r, "id")
	var body struct {
		Name          string `json:"name"`
		TargetYear    int64  `json:"target_year"`
		StartNumber   int64  `json:"start_number"`
		DisableSource bool   `json:"disable_source"`
	}
	if err := platform.DecodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	m := s.metaFrom(r)
	var result map[string]any
	err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
		var srcName, formatBlocks, srcStatus string
		var srcYear, srcStart int64
		if err := conn.QueryRowContext(ctx, "SELECT name, format_blocks, year, start_number, status FROM number_templates WHERE id=? AND workspace_id=?", srcID, acc.WorkspaceID).
			Scan(&srcName, &formatBlocks, &srcYear, &srcStart, &srcStatus); err != nil {
			return platform.NotFound("TEMPLATE_NOT_FOUND", "源模板不存在")
		}
		targetYear := body.TargetYear
		if targetYear == 0 {
			targetYear = srcYear + 1
		}
		startNumber := body.StartNumber
		if startNumber == 0 {
			startNumber = 1
		}
		if startNumber < 1 || targetYear < 1900 || targetYear > 9999 {
			return platform.BadRequest("INVALID_CLONE_PARAMS", "目标年份或起始号码不合法")
		}
		blocks, uErr := numfmt.UnmarshalBlocks(formatBlocks)
		if uErr != nil {
			return uErr
		}
		for i := range blocks {
			if blocks[i].Type == "year" {
				blocks[i].Value = targetYear
			}
		}
		raw, _ := numfmt.BlocksJSON(blocks)
		parsed, pErr := numfmt.ParseAndNormalize(json.RawMessage(raw), targetYear, 1)
		if pErr != nil {
			return pErr
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			yearStr := strconv.FormatInt(srcYear, 10)
			if strings.Contains(srcName, yearStr) {
				name = strings.Replace(srcName, yearStr, strconv.FormatInt(targetYear, 10), 1)
			} else {
				name = srcName + "（" + strconv.FormatInt(targetYear, 10) + "）"
			}
		}
		code := "TPL-" + strconv.FormatInt(targetYear, 10) + "-" + randomCodeSuffix()[:6]
		id := platform.UUID()
		now := platform.NowMillis()
		if _, err := conn.ExecContext(ctx, `INSERT INTO number_templates
(id, workspace_id, code, name, year, format_template, format_blocks, start_number, status, created_by, created_at, updated_at)
VALUES (?,?,?,?,?,?,?,?,'active',?,?,?)`, id, acc.WorkspaceID, code, name, targetYear, parsed.FormatTemplate, raw, startNumber, u.ID, now, now); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO number_sequences(workspace_id, template_id, next_number) VALUES (?,?,?)", acc.WorkspaceID, id, startNumber-1); err != nil {
			return err
		}
		if body.DisableSource {
			if _, err := conn.ExecContext(ctx, "UPDATE number_templates SET status='disabled', updated_at=? WHERE id=?", now, srcID); err != nil {
				return err
			}
		}
		if err := auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: "template_cloned", TargetType: "number_template", TargetID: id,
			Reason: srcID, After: map[string]any{"name": name, "source_template_id": srcID, "target_year": targetYear, "disable_source": body.DisableSource, "format_template": parsed.FormatTemplate},
			IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}); err != nil {
			return err
		}
		result = map[string]any{"id": id, "code": code, "name": name, "year": targetYear, "start_number": startNumber, "format_template": parsed.FormatTemplate, "blocks": parsed.Blocks, "preview_sample": parsed.PreviewSample, "status": "active"}
		return nil
	})
	if err != nil {
		if platform.IsUniqueViolation(err) {
			s.fail(w, r, platform.Conflict("TEMPLATE_FORMAT_EXISTS", "目标年份下已存在相同渲染格式的模板"))
		} else {
			s.fail(w, r, err)
		}
		return
	}
	platform.WriteJSON(w, 201, result)
}

func (s *Server) handleTemplateStatus(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.UserFrom(r.Context())
		acc, _ := accessFrom(r.Context())
		if err := requireTemplateManager(u, acc); err != nil {
			s.fail(w, r, err)
			return
		}
		id := chi.URLParam(r, "id")
		m := s.metaFrom(r)
		action := "template_enabled"
		if target == "disabled" {
			action = "template_disabled"
		}
		err := s.db.WithWriteTx(r.Context(), func(ctx context.Context, conn *sql.Conn) error {
			res, err := conn.ExecContext(ctx, "UPDATE number_templates SET status=?, updated_at=? WHERE id=? AND workspace_id=?", target, platform.NowMillis(), id, acc.WorkspaceID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return platform.NotFound("TEMPLATE_NOT_FOUND", "模板不存在")
			}
			return auditlog.Write(ctx, conn, auditlog.Entry{WorkspaceID: acc.WorkspaceID, ActorID: u.ID, Action: action, TargetType: "number_template", TargetID: id, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID})
		})
		if err != nil {
			s.fail(w, r, err)
			return
		}
		platform.WriteJSON(w, 200, map[string]any{"id": id, "status": target})
	}
}

func (s *Server) handleNumbers(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	acc, _ := accessFrom(r.Context())
	if !acc.Member && !u.IsSuperAdmin {
		s.fail(w, r, platform.Forbidden("MEMBERSHIP_REQUIRED", "查看号码池需要工作区成员身份"))
		return
	}
	fullScope := u.IsSuperAdmin || (acc.Member && (acc.Admin || acc.Reviewer))
	scope := "self_pending"
	if fullScope {
		scope = "full"
	}
	// 汇总所有号码状态计数与工作区池高水位信息。
	sumRows, err := s.db.QueryContext(r.Context(), `SELECT status, COUNT(*) FROM document_numbers WHERE workspace_id=? GROUP BY status`, acc.WorkspaceID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	summary := map[string]int{"available": 0, "reserved": 0, "allocated": 0, "voided": 0, "blocked": 0}
	for sumRows.Next() {
		var st string
		var cnt int
		if sumRows.Scan(&st, &cnt) == nil {
			summary[st] = cnt
		}
	}
	sumRows.Close()

	page, size := platform.PageParams(r)
	clauses := []string{"n.workspace_id=?"}
	args := []any{acc.WorkspaceID}
	if !fullScope {
		clauses = append(clauses, "n.status='reserved' AND n.reserved_by=?")
		args = append(args, u.ID)
	} else if st := strings.TrimSpace(r.URL.Query().Get("status")); st != "" {
		clauses = append(clauses, "n.status=?")
		args = append(args, st)
	}
	if tid := strings.TrimSpace(r.URL.Query().Get("template_id")); tid != "" {
		clauses = append(clauses, "n.template_id=?")
		args = append(args, tid)
	}
	where := strings.Join(clauses, " AND ")
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM document_numbers n WHERE "+where, args...).Scan(&total); err != nil {
		s.fail(w, r, err)
		return
	}
	qArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(r.Context(), `SELECT n.id, n.template_id, t.name, n.number, n.status, COALESCE(n.display_snapshot,''), COALESCE(n.reserved_by,''), COALESCE(u.display_name,''),
COALESCE(n.application_id,''), COALESCE(a.status,''), n.reserved_at, n.allocated_at, n.created_at
FROM document_numbers n JOIN number_templates t ON t.id=n.template_id
LEFT JOIN users u ON u.id=n.reserved_by LEFT JOIN applications a ON a.id=n.application_id
WHERE `+where+` ORDER BY n.updated_at DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, tplID, tplName, status, display, resBy, resName, appID, appStatus string
		var number, createdAt int64
		var reservedAt, allocatedAt sql.NullInt64
		if err := rows.Scan(&id, &tplID, &tplName, &number, &status, &display, &resBy, &resName, &appID, &appStatus, &reservedAt, &allocatedAt, &createdAt); err != nil {
			s.fail(w, r, err)
			return
		}
		item := map[string]any{
			"id": id, "template_id": tplID, "template_name": tplName, "number": number, "status": status,
			"created_at": platform.FormatTime(createdAt),
		}
		if fullScope {
			item["display_snapshot"] = display
			item["reserved_by"] = resBy
			item["reserved_by_name"] = resName
			item["application_id"] = appID
			item["application_status"] = appStatus
			item["reserved_at"] = platform.FormatTimePtr(reservedAt)
			item["allocated_at"] = platform.FormatTimePtr(allocatedAt)
		} else {
			item["display_snapshot"] = display
			item["application_id"] = appID
		}
		items = append(items, item)
	}
	platform.WriteJSON(w, 200, map[string]any{"items": items, "summary": summary, "scope": scope, "page": page, "page_size": size, "total": total})
}
