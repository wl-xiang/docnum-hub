package exporter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
	"github.com/xuri/excelize/v2"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/config"
	"docnumhub/internal/platform"
)

type Filter struct {
	Status     string `json:"status,omitempty"`
	TemplateID string `json:"template_id,omitempty"`
	DateFrom   string `json:"date_from,omitempty"`
	DateTo     string `json:"date_to,omitempty"`
}

type Job struct {
	ID           string  `json:"id"`
	WorkspaceID  string  `json:"workspace_id"`
	TriggerType  string  `json:"trigger_type"`
	Status       string  `json:"status"`
	Filter       Filter  `json:"filter"`
	FileName     string  `json:"file_name"`
	RowCount     int64   `json:"row_count"`
	FileSize     int64   `json:"file_size"`
	ErrorMessage string  `json:"error_message"`
	RequestedBy  *string `json:"requested_by"`
	CreatedAt    string  `json:"created_at"`
	StartedAt    *string `json:"started_at"`
	FinishedAt   *string `json:"finished_at"`
	HasFile      bool    `json:"has_file"`
}

type WorkspaceSchedule struct {
	WorkspaceID   string `json:"workspace_id"`
	ExportEnabled bool   `json:"export_enabled"`
	ExportTime    string `json:"export_time"`
	Timezone      string `json:"export_timezone"`
	Retention     int    `json:"export_retention_count"`
}

type Manager struct {
	db      *sql.DB
	cfg     config.Config
	cron    *cron.Cron
	mu      sync.Mutex
	entries map[string]cron.EntryID
	wake    chan struct{}
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
}

func NewManager(db *sql.DB, cfg config.Config) *Manager {
	return &Manager{db: db, cfg: cfg, cron: cron.New(), entries: map[string]cron.EntryID{}, wake: make(chan struct{}, 64)}
}

func ValidateFilter(f Filter) error {
	if f.Status != "" {
		switch f.Status {
		case "pending", "approved", "rejected", "cancelled", "voided":
		default:
			return platform.BadRequest("INVALID_EXPORT_STATUS", "导出的申请状态筛选值无效")
		}
	}
	if len(f.TemplateID) > 64 {
		return platform.BadRequest("INVALID_EXPORT_FILTER", "模板筛选参数无效")
	}
	if f.DateFrom != "" {
		if _, err := platform.ParseISODate(f.DateFrom, false); err != nil {
			return err
		}
	}
	if f.DateTo != "" {
		if _, err := platform.ParseISODate(f.DateTo, true); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return nil
	}
	m.started = true
	m.mu.Unlock()

	now := platform.NowMillis()
	if _, err := m.db.ExecContext(ctx, `UPDATE export_jobs SET status='failed', error_message=?, finished_at=?, updated_at=?
WHERE status IN ('pending','running')`, "服务重启或异常退出导致导出中断，请重新导出", now, now); err != nil {
		return err
	}
	if err := m.ReloadAll(ctx); err != nil {
		return err
	}
	m.cron.Start()
	workerCtx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	for i := 0; i < m.cfg.ExportWorkerConcurrency; i++ {
		m.wg.Add(1)
		go m.workerLoop(workerCtx)
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context) {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return
	}
	m.started = false
	m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
	stopCtx := m.cron.Stop()
	select {
	case <-stopCtx.Done():
	case <-ctx.Done():
	}
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (m *Manager) ReloadAll(ctx context.Context) error {
	rows, err := m.db.QueryContext(ctx, `SELECT workspace_id, export_enabled, export_time, export_timezone, export_retention_count FROM workspace_settings`)
	if err != nil {
		return err
	}
	var list []WorkspaceSchedule
	for rows.Next() {
		var s WorkspaceSchedule
		var enabled int
		if err := rows.Scan(&s.WorkspaceID, &enabled, &s.ExportTime, &s.Timezone, &s.Retention); err != nil {
			rows.Close()
			return err
		}
		s.ExportEnabled = enabled == 1
		list = append(list, s)
	}
	rows.Close()
	seen := map[string]bool{}
	for _, s := range list {
		seen[s.WorkspaceID] = true
		if err := m.applySchedule(s); err != nil {
			slog.Error(fmt.Sprintf("工作区 %s 的导出计划注册失败：%v", s.WorkspaceID, err))
		}
	}
	m.mu.Lock()
	for id, entry := range m.entries {
		if !seen[id] {
			m.cron.Remove(entry)
			delete(m.entries, id)
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) ReloadWorkspace(ctx context.Context, wsID string) error {
	var s WorkspaceSchedule
	var enabled int
	err := m.db.QueryRowContext(ctx, `SELECT workspace_id, export_enabled, export_time, export_timezone, export_retention_count FROM workspace_settings WHERE workspace_id=?`, wsID).
		Scan(&s.WorkspaceID, &enabled, &s.ExportTime, &s.Timezone, &s.Retention)
	if err != nil {
		return err
	}
	s.ExportEnabled = enabled == 1
	return m.applySchedule(s)
}

func (m *Manager) applySchedule(s WorkspaceSchedule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.entries[s.WorkspaceID]; ok {
		m.cron.Remove(old)
		delete(m.entries, s.WorkspaceID)
	}
	if !s.ExportEnabled {
		return nil
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return fmt.Errorf("无效时区: %w", err)
	}
	t, err := time.ParseInLocation("15:04", s.ExportTime, loc)
	if err != nil {
		return fmt.Errorf("无效导出时间: %w", err)
	}
	wsID := s.WorkspaceID
	spec := fmt.Sprintf("CRON_TZ=%s %d %d * * *", s.Timezone, t.Minute(), t.Hour())
	entryID, err := m.cron.AddFunc(spec, func() {
		_, _, enqErr := m.Enqueue(context.Background(), wsID, "scheduled", Filter{}, "")
		if enqErr != nil {
			slog.Error(fmt.Sprintf("工作区 %s 的定时导出任务入队失败：%v", wsID, enqErr))
		}
	})
	if err != nil {
		return err
	}
	m.entries[s.WorkspaceID] = entryID
	return nil
}

func (m *Manager) NextRun(wsID string) *string {
	m.mu.Lock()
	entryID, ok := m.entries[wsID]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	entry := m.cron.Entry(entryID)
	if entry.ID == 0 {
		return nil
	}
	next := entry.Schedule.Next(time.Now())
	if next.IsZero() {
		return nil
	}
	s := next.UTC().Format(time.RFC3339)
	return &s
}

func (m *Manager) Enqueue(ctx context.Context, wsID, triggerType string, f Filter, requestedBy string) (*Job, bool, error) {
	if err := ValidateFilter(f); err != nil {
		return nil, false, err
	}
	fj, _ := json.Marshal(f)
	id := platform.UUID()
	now := platform.NowMillis()
	wsDir := filepath.Join(m.cfg.ExportDir, wsID)
	if err := os.MkdirAll(wsDir, 0o750); err != nil {
		return nil, false, err
	}
	var actor any
	if requestedBy != "" {
		actor = requestedBy
	}
	fileName := "文号台账-" + time.Now().UTC().Format("20060102-150405") + ".xlsx"
	_, err := m.db.ExecContext(ctx, `INSERT INTO export_jobs
(id, workspace_id, trigger_type, status, filter_json, snapshot_cutoff_at, file_name, file_path, requested_by, created_at, updated_at)
VALUES (?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?)`,
		id, wsID, triggerType, string(fj), now, fileName, filepath.Join(wsDir, id+".xlsx"), actor, now, now)
	if err != nil && platform.IsUniqueViolation(err) {
		existing, findErr := m.findActiveJob(ctx, wsID)
		if findErr == nil {
			return existing, false, nil
		}
		return nil, false, findErr
	}
	if err != nil {
		return nil, false, err
	}
	if triggerType == "manual" && requestedBy != "" {
		_ = auditlog.Write(ctx, m.db, auditlog.Entry{WorkspaceID: wsID, ActorID: requestedBy, Action: "export_enqueued", TargetType: "export_job", TargetID: id, After: map[string]any{"filter": f}})
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	job, err := m.GetJob(ctx, wsID, id)
	return job, true, err
}

func (m *Manager) findActiveJob(ctx context.Context, wsID string) (*Job, error) {
	rows, err := m.db.QueryContext(ctx, jobSelectSQL+` WHERE j.workspace_id=? AND j.status IN ('pending','running') ORDER BY j.created_at DESC LIMIT 1`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanJobs(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, platform.Conflict("EXPORT_NOT_ACTIVE", "导出任务状态已变化，请刷新")
	}
	return &list[0], nil
}

func (m *Manager) workerLoop(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-ticker.C:
		}
		for {
			if ctx.Err() != nil {
				return
			}
			ok, err := m.claimOne(ctx)
			if err != nil {
				slog.Error(fmt.Sprintf("领取导出任务失败：%v", err))
				break
			}
			if !ok {
				break
			}
		}
	}
}

func (m *Manager) claimOne(ctx context.Context) (bool, error) {
	var id string
	err := m.db.QueryRowContext(ctx, `SELECT id FROM export_jobs WHERE status='pending' ORDER BY created_at ASC LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := platform.NowMillis()
	res, err := m.db.ExecContext(ctx, `UPDATE export_jobs SET status='running', started_at=?, updated_at=? WHERE id=? AND status='pending'`, now, now, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return false, nil
	}
	m.process(ctx, id)
	return true, nil
}

func (m *Manager) process(ctx context.Context, jobID string) {
	var wsID, filterJSON, filePath, fileName string
	var cutoff int64
	if err := m.db.QueryRowContext(ctx, `SELECT workspace_id, filter_json, file_path, file_name, snapshot_cutoff_at FROM export_jobs WHERE id=?`, jobID).
		Scan(&wsID, &filterJSON, &filePath, &fileName, &cutoff); err != nil {
		slog.Error(fmt.Sprintf("读取导出任务 %s 详情失败：%v", jobID, err))
		return
	}
	var filter Filter
	_ = json.Unmarshal([]byte(filterJSON), &filter)
	var tzName string
	if err := m.db.QueryRowContext(ctx, `SELECT export_timezone FROM workspace_settings WHERE workspace_id=?`, wsID).Scan(&tzName); err != nil {
		tzName = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	workspaceName := ""
	_ = m.db.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id=?", wsID).Scan(&workspaceName)

	count, writeErr := m.writeWorkbook(ctx, wsID, workspaceName, filePath, cutoff, filter, loc)
	if writeErr != nil {
		_ = os.Remove(strings.TrimSuffix(filePath, ".xlsx") + ".tmp.xlsx")
		msg := writeErr.Error()
		if ctx.Err() != nil {
			msg = "服务停止导致导出中断，请稍后重新导出"
		} else if len([]rune(msg)) > 200 {
			msg = string([]rune(msg)[:200])
		}
		now := platform.NowMillis()
		_, _ = m.db.ExecContext(context.Background(), `UPDATE export_jobs SET status='failed', error_message=?, finished_at=?, updated_at=? WHERE id=?`, msg, now, now, jobID)
		slog.Error(fmt.Sprintf("工作区 %s 的导出任务 %s Excel 导出失败：%v", wsID, jobID, writeErr))
		return
	}

	info, err := os.Stat(filePath)
	if err != nil {
		now := platform.NowMillis()
		_, _ = m.db.ExecContext(context.Background(), `UPDATE export_jobs SET status='failed', error_message=?, finished_at=? WHERE id=?`, "导出文件写入校验失败", now, jobID)
		return
	}
	now := platform.NowMillis()
	if _, err := m.db.ExecContext(ctx, `UPDATE export_jobs SET status='succeeded', row_count=?, file_size=?, finished_at=?, updated_at=? WHERE id=? AND status='running'`,
		count, info.Size(), now, now, jobID); err != nil {
		slog.Error(fmt.Sprintf("更新导出任务 %s 成功状态失败：%v", jobID, err))
		return
	}
	m.cleanRetention(wsID)
}

func safeExcelText(s string) string {
	if s == "" {
		return ""
	}
	first := s[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' {
		return "'" + s
	}
	return s
}

func (m *Manager) writeWorkbook(ctx context.Context, wsID, workspaceName, finalPath string, cutoff int64, filter Filter, loc *time.Location) (int64, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Sheet1"
	f.SetSheetName("Sheet1", sheet)
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return 0, err
	}
	styleID, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#E2E8F0"}}})
	if err != nil {
		return 0, err
	}
	headers := []string{"Workspace", "模板名", "渲染文号", "数值", "申请人", "状态", "申请时间", "审核人", "审核时间", "审核意见", "作废人", "作废时间", "作废原因"}
	widths := []float64{20, 24, 28, 12, 14, 14, 22, 14, 22, 32, 14, 22, 36}
	for i, w := range widths {
		if err := sw.SetColWidth(i+1, i+1, w); err != nil {
			return 0, err
		}
	}
	headCells := make([]any, len(headers))
	for i, h := range headers {
		headCells[i] = excelize.Cell{StyleID: styleID, Value: h}
	}
	if err := sw.SetRow("A1", headCells, excelize.RowOpts{Height: 24}); err != nil {
		return 0, err
	}

	var lastCreated int64
	var lastID string
	hasCursor := false
	rowNum := 1
	var count int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		where, args, err := buildExportWhere(wsID, cutoff, filter, hasCursor, lastCreated, lastID)
		if err != nil {
			return 0, err
		}
		query := `SELECT a.id, a.template_name_snapshot, a.display_snapshot, a.number, u.display_name, a.status, a.created_at,
COALESCE(r.display_name,''), a.reviewed_at, a.review_comment, COALESCE(v.display_name,''), a.voided_at, a.void_reason
FROM applications a
JOIN users u ON u.id=a.applicant_id
LEFT JOIN users r ON r.id=a.reviewed_by
LEFT JOIN users v ON v.id=a.voided_by
WHERE ` + where + ` ORDER BY a.created_at ASC, a.id ASC LIMIT 1000`
		rows, err := m.db.QueryContext(ctx, query, args...)
		if err != nil {
			return 0, err
		}
		type exportRow struct {
			id, tplName, display, applicant, status, reviewer, comment, voider, voidReason string
			number, createdAt                                                              int64
			reviewedAt, voidedAt                                                           sql.NullInt64
		}
		var batch []exportRow
		for rows.Next() {
			var r exportRow
			if err := rows.Scan(&r.id, &r.tplName, &r.display, &r.number, &r.applicant, &r.status, &r.createdAt, &r.reviewer, &r.reviewedAt, &r.comment, &r.voider, &r.voidedAt, &r.voidReason); err != nil {
				rows.Close()
				return 0, err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		for _, r := range batch {
			rowNum++
			lastCreated, lastID, hasCursor = r.createdAt, r.id, true
			vals := []any{
				safeExcelText(workspaceName), safeExcelText(r.tplName), safeExcelText(r.display), r.number,
				safeExcelText(r.applicant), statusChinese(r.status), time.UnixMilli(r.createdAt).In(loc).Format("2006-01-02 15:04:05"),
				safeExcelText(r.reviewer), formatInLoc(r.reviewedAt, loc), safeExcelText(r.comment),
				safeExcelText(r.voider), formatInLoc(r.voidedAt, loc), safeExcelText(r.voidReason),
			}
			startCell, _ := excelize.CoordinatesToCellName(1, rowNum)
			if err := sw.SetRow(startCell, vals); err != nil {
				return 0, err
			}
			count++
		}
		if len(batch) < 1000 {
			break
		}
	}
	if err := sw.Flush(); err != nil {
		return 0, err
	}
	tmpPath := strings.TrimSuffix(finalPath, ".xlsx") + ".tmp.xlsx"
	_ = os.Remove(tmpPath)
	if err := f.SaveAs(tmpPath); err != nil {
		return 0, err
	}
	fsyncFile(tmpPath)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	return count, nil
}

func fsyncFile(path string) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
}

func formatInLoc(v sql.NullInt64, loc *time.Location) string {
	if !v.Valid || v.Int64 <= 0 {
		return ""
	}
	return time.UnixMilli(v.Int64).In(loc).Format("2006-01-02 15:04:05")
}

func buildExportWhere(wsID string, cutoff int64, f Filter, hasCursor bool, lastCreated int64, lastID string) (string, []any, error) {
	if err := ValidateFilter(f); err != nil {
		return "", nil, err
	}
	clauses := []string{"a.workspace_id=?", "a.created_at<=?"}
	args := []any{wsID, cutoff}
	if f.Status != "" {
		clauses = append(clauses, "a.status=?")
		args = append(args, f.Status)
	}
	if f.TemplateID != "" {
		clauses = append(clauses, "a.template_id=?")
		args = append(args, f.TemplateID)
	}
	if f.DateFrom != "" {
		ms, _ := platform.ParseISODate(f.DateFrom, false)
		clauses = append(clauses, "a.created_at>=?")
		args = append(args, ms)
	}
	if f.DateTo != "" {
		ms, _ := platform.ParseISODate(f.DateTo, true)
		clauses = append(clauses, "a.created_at<=?")
		args = append(args, ms)
	}
	if hasCursor {
		clauses = append(clauses, "(a.created_at>? OR (a.created_at=? AND a.id>?))")
		args = append(args, lastCreated, lastCreated, lastID)
	}
	return strings.Join(clauses, " AND "), args, nil
}

func statusChinese(s string) string {
	switch s {
	case "pending":
		return "待审核"
	case "approved":
		return "已通过"
	case "rejected":
		return "已驳回"
	case "cancelled":
		return "已取消"
	case "voided":
		return "已作废"
	default:
		return s
	}
}

func (m *Manager) cleanRetention(wsID string) {
	var retention int
	if err := m.db.QueryRow(`SELECT export_retention_count FROM workspace_settings WHERE workspace_id=?`, wsID).Scan(&retention); err != nil {
		retention = m.cfg.ExportDefaultRetention
	}
	if retention < 1 {
		retention = m.cfg.ExportDefaultRetention
	}
	rows, err := m.db.Query(`SELECT id, COALESCE(file_path,'') FROM export_jobs WHERE workspace_id=? AND status='succeeded' ORDER BY finished_at DESC, created_at DESC`, wsID)
	if err != nil {
		return
	}
	type oldFile struct{ id, path string }
	var all []oldFile
	for rows.Next() {
		var x oldFile
		if rows.Scan(&x.id, &x.path) == nil {
			all = append(all, x)
		}
	}
	rows.Close()
	for i := retention; i < len(all); i++ {
		if all[i].path != "" {
			_ = os.Remove(all[i].path)
		}
		_, _ = m.db.Exec(`UPDATE export_jobs SET file_path=NULL, updated_at=? WHERE id=?`, platform.NowMillis(), all[i].id)
	}
}

const jobSelectSQL = `SELECT j.id, j.workspace_id, j.trigger_type, j.status, j.filter_json, j.file_name,
       CASE WHEN j.file_path IS NOT NULL AND j.file_path<>'' THEN 1 ELSE 0 END AS has_file,
       j.row_count, j.file_size, j.error_message, j.requested_by, j.created_at, j.started_at, j.finished_at
FROM export_jobs j`

func scanJobs(rows *sql.Rows) ([]Job, error) {
	return scanJobRows(rows)
}

func scanJobRows(rows *sql.Rows) ([]Job, error) {
	out := []Job{}
	for rows.Next() {
		var j Job
		var fj string
		var hasFile int
		var createdAt int64
		var started, finished sql.NullInt64
		var requested sql.NullString
		if err := rows.Scan(&j.ID, &j.WorkspaceID, &j.TriggerType, &j.Status, &fj, &j.FileName, &hasFile, &j.RowCount, &j.FileSize, &j.ErrorMessage, &requested, &createdAt, &started, &finished); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(fj), &j.Filter)
		j.HasFile = hasFile == 1
		j.CreatedAt = platform.FormatTime(createdAt)
		j.StartedAt = platform.FormatTimePtr(started)
		j.FinishedAt = platform.FormatTimePtr(finished)
		if requested.Valid {
			s := requested.String
			j.RequestedBy = &s
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (m *Manager) ListJobs(ctx context.Context, wsID string, page, size int) ([]Job, int, error) {
	var total int
	if err := m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM export_jobs WHERE workspace_id=?`, wsID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := m.db.QueryContext(ctx, jobSelectSQL+` WHERE j.workspace_id=? ORDER BY j.created_at DESC LIMIT ? OFFSET ?`, wsID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list, err := scanJobRows(rows)
	return list, total, err
}

func (m *Manager) LatestSucceeded(ctx context.Context, wsID string) (*Job, error) {
	rows, err := m.db.QueryContext(ctx, jobSelectSQL+` WHERE j.workspace_id=? AND j.status='succeeded' AND j.file_path IS NOT NULL AND j.file_path<>'' ORDER BY j.finished_at DESC LIMIT 1`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanJobRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (m *Manager) GetJob(ctx context.Context, wsID, id string) (*Job, error) {
	return m.getJobWhere(ctx, ` WHERE j.workspace_id=? AND j.id=?`, wsID, id)
}

func (m *Manager) GetJobAny(ctx context.Context, id string) (*Job, error) {
	return m.getJobWhere(ctx, ` WHERE j.id=?`, id)
}

func (m *Manager) getJobWhere(ctx context.Context, condition string, args ...any) (*Job, error) {
	rows, err := m.db.QueryContext(ctx, jobSelectSQL+condition, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanJobRows(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, platform.NotFound("EXPORT_JOB_NOT_FOUND", "导出任务不存在")
	}
	return &list[0], nil
}

// FileForDownload 返回经工作区与状态校验的文件路径及文件名。
func (m *Manager) FileForDownload(ctx context.Context, wsID, jobID string) (string, string, error) {
	var relPath, fileName, status string
	err := m.db.QueryRowContext(ctx, `SELECT COALESCE(file_path,''), file_name, status FROM export_jobs WHERE workspace_id=? AND id=?`, wsID, jobID).Scan(&relPath, &fileName, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", platform.NotFound("EXPORT_JOB_NOT_FOUND", "导出文件记录不存在")
	}
	if err != nil {
		return "", "", err
	}
	if status != "succeeded" || relPath == "" {
		return "", "", platform.NotFound("EXPORT_FILE_EXPIRED", "导出文件尚未生成或已过期清理，请重新导出")
	}
	root, _ := filepath.Abs(filepath.Join(m.cfg.ExportDir, wsID))
	clean, _ := filepath.Abs(relPath)
	if !strings.HasPrefix(clean, root+string(os.PathSeparator)) {
		return "", "", platform.Forbidden("INVALID_FILE_PATH", "文件路径不合法")
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return "", "", platform.NotFound("EXPORT_FILE_EXPIRED", "导出文件已被清理，请重新导出")
	}
	return clean, fileName, nil
}
