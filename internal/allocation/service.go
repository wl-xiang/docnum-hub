package allocation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"docnumhub/internal/auditlog"
	"docnumhub/internal/numfmt"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
)

type Service struct{ db *store.DB }

type Actor struct {
	UserID       string
	IsSuperAdmin bool
	IP           string
	UserAgent    string
	RequestID    string
}

type TakeResult struct {
	ID              string `json:"id"`
	TemplateID      string `json:"template_id"`
	Number          int64  `json:"number"`
	DisplaySnapshot string `json:"display_snapshot"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
	Replay          bool   `json:"idempotent_replay,omitempty"`
}

type TransitionResult struct {
	ID              string `json:"id"`
	Number          int64  `json:"number"`
	DisplaySnapshot string `json:"display_snapshot"`
	Status          string `json:"status"`
}

func NewService(db *store.DB) *Service { return &Service{db: db} }

func queryOneString(ctx context.Context, q platform.Executor, sqlText string, args ...any) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, sqlText, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) isMemberAndRole(ctx context.Context, ex platform.Executor, wsID, userID string, roles ...string) (bool, map[string]bool, error) {
	ok, err := queryOneString(ctx, ex, "SELECT 1 FROM workspace_members WHERE workspace_id=? AND user_id=?", wsID, userID)
	if err != nil || !ok {
		return false, nil, err
	}
	found := map[string]bool{}
	if len(roles) > 0 {
		for _, r := range roles {
			has, err := queryOneString(ctx, ex, "SELECT 1 FROM workspace_member_roles WHERE workspace_id=? AND user_id=? AND role=?", wsID, userID, r)
			if err != nil {
				return false, nil, err
			}
			if has {
				found[r] = true
			}
		}
	}
	return true, found, nil
}

func (s *Service) Take(ctx context.Context, wsID, templateID, idemKey string, actor Actor) (*TakeResult, error) {
	idemKey = strings.TrimSpace(idemKey)
	if len(idemKey) < 8 || len(idemKey) > 120 {
		return nil, platform.BadRequest("INVALID_IDEMPOTENCY_KEY", "幂等键长度须为 8–120 个字符")
	}
	applicationID := platform.UUID()
	now := platform.NowMillis()
	var out *TakeResult

	err := s.db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		// 1. 幂等重放优先于模板状态检查：已成功占号的请求即使稍后模板停用，重试也返回原结果。
		var existing TakeResult
		var createdMs int64
		err := conn.QueryRowContext(ctx, `SELECT id, template_id, number, display_snapshot, status, created_at
FROM applications WHERE workspace_id=? AND applicant_id=? AND idempotency_key=?`, wsID, actor.UserID, idemKey).
			Scan(&existing.ID, &existing.TemplateID, &existing.Number, &existing.DisplaySnapshot, &existing.Status, &createdMs)
		if err == nil {
			existing.CreatedAt = platform.FormatTime(createdMs)
			existing.Replay = true
			out = &existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		isMember, _, err := s.isMemberAndRole(ctx, conn, wsID, actor.UserID)
		if err != nil {
			return err
		}
		if !isMember {
			return platform.Forbidden("MEMBERSHIP_REQUIRED", "申请文号需要该工作区的成员身份")
		}
		var wsStatus string
		if err := conn.QueryRowContext(ctx, "SELECT status FROM workspaces WHERE id=?", wsID).Scan(&wsStatus); err != nil {
			return platform.NotFound("WORKSPACE_NOT_FOUND", "工作区不存在")
		}
		if wsStatus != "active" {
			return platform.Conflict("WORKSPACE_DISABLED", "工作区当前已停用，不能发起新申请")
		}

		var formatText, tplName, tplStatus string
		var year, startNumber int64
		err = conn.QueryRowContext(ctx, `SELECT format_template, name, status, year, start_number FROM number_templates WHERE id=? AND workspace_id=?`, templateID, wsID).
			Scan(&formatText, &tplName, &tplStatus, &year, &startNumber)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("TEMPLATE_NOT_FOUND", "所选模板不存在")
		}
		if err != nil {
			return err
		}
		if tplStatus != "active" {
			return platform.Conflict("TEMPLATE_DISABLED", "所选模板已停用，不能发起新申请")
		}

		placeholderJSON := fmt.Sprintf(`{"YEAR":"%04d"}`, year)
		chosen := false
		for attempt := 0; attempt < 100; attempt++ {
			var rowID string
			var n int64
			err = conn.QueryRowContext(ctx, `SELECT id, number FROM document_numbers
WHERE workspace_id=? AND template_id=? AND status='available' ORDER BY number ASC LIMIT 1`, wsID, templateID).Scan(&rowID, &n)

			if errors.Is(err, sql.ErrNoRows) {
				// 池中没有可用号：推进高水位并生成候选新号。
				if _, err = conn.ExecContext(ctx, `INSERT INTO number_sequences(workspace_id, template_id, next_number) VALUES (?, ?, ?)
ON CONFLICT(workspace_id, template_id) DO NOTHING`, wsID, templateID, startNumber-1); err != nil {
					return err
				}
				err = conn.QueryRowContext(ctx, `UPDATE number_sequences
SET next_number = MAX(next_number + 1, COALESCE((SELECT MAX(number) FROM document_numbers WHERE workspace_id=? AND template_id=?), 0) + 1)
WHERE workspace_id=? AND template_id=? RETURNING next_number`, wsID, templateID, wsID, templateID).Scan(&n)
				if err != nil {
					return err
				}
				candidateDisplay := numfmt.Render(formatText, year, n)
				conflict, checkErr := hasActiveDisplay(ctx, conn, wsID, candidateDisplay)
				if checkErr != nil {
					return checkErr
				}
				if conflict {
					if _, err = conn.ExecContext(ctx, `INSERT INTO document_numbers
(id, workspace_id, template_id, number, status, status_reason, created_at, updated_at)
VALUES (?, ?, ?, ?, 'blocked', 'display_conflict', ?, ?)`, platform.UUID(), wsID, templateID, n, now, now); err != nil {
						return err
					}
					if err = writeBlockAudit(ctx, conn, wsID, actor, templateID, n, "新候选序号与现有显示文号冲突，已安全跳过"); err != nil {
						return err
					}
					continue
				}
				rowID = platform.UUID()
				_, err = conn.ExecContext(ctx, `INSERT INTO document_numbers
(id, workspace_id, template_id, number, status, reserved_by, reserved_at, application_id, display_snapshot, created_at, updated_at)
VALUES (?, ?, ?, ?, 'reserved', ?, ?, ?, ?, ?, ?)`, rowID, wsID, templateID, n, actor.UserID, now, applicationID, candidateDisplay, now, now)
				if err != nil {
					if platform.IsUniqueViolation(err) {
						return platform.Conflict("NUMBER_CONFLICT", "号码并发冲突，请重新提交申请")
					}
					return err
				}
				out = &TakeResult{ID: applicationID, TemplateID: templateID, Number: n, DisplaySnapshot: candidateDisplay, Status: "pending", CreatedAt: platform.FormatTime(now)}
				chosen = true
				break
			}
			if err != nil {
				return err
			}

			candidateDisplay := numfmt.Render(formatText, year, n)
			conflict, checkErr := hasActiveDisplay(ctx, conn, wsID, candidateDisplay)
			if checkErr != nil {
				return checkErr
			}
			if conflict {
				res, upErr := conn.ExecContext(ctx, `UPDATE document_numbers
SET status='blocked', display_snapshot=NULL, reserved_by=NULL, reserved_at=NULL, application_id=NULL,
    status_reason='display_conflict', updated_at=?
WHERE id=? AND workspace_id=? AND status='available'`, now, rowID, wsID)
				if upErr != nil {
					return upErr
				}
				if cnt, _ := res.RowsAffected(); cnt != 1 {
					return errors.New("回池号屏蔽行数异常")
				}
				if err = writeBlockAudit(ctx, conn, wsID, actor, templateID, n, "回池号与现有显示文号冲突，已屏蔽防止重号"); err != nil {
					return err
				}
				continue
			}

			res, upErr := conn.ExecContext(ctx, `UPDATE document_numbers
SET status='reserved', reserved_by=?, reserved_at=?, allocated_at=NULL, application_id=?,
    display_snapshot=?, status_reason='', updated_at=?
WHERE id=? AND workspace_id=? AND status='available'`, actor.UserID, now, applicationID, candidateDisplay, now, rowID, wsID)
			if upErr != nil {
				return upErr
			}
			if cnt, _ := res.RowsAffected(); cnt != 1 {
				return errors.New("可用号更新行数异常")
			}
			out = &TakeResult{ID: applicationID, TemplateID: templateID, Number: n, DisplaySnapshot: candidateDisplay, Status: "pending", CreatedAt: platform.FormatTime(now)}
			chosen = true
			break
		}

		if !chosen || out == nil {
			return platform.Conflict("TEMPLATE_DISPLAY_CONFLICT", "候选号码显示冲突次数过多，请联系管理员检查模板格式")
		}

		_, err = conn.ExecContext(ctx, `INSERT INTO applications
(id, workspace_id, template_id, applicant_id, number, display_snapshot, template_format_snapshot,
 placeholder_snapshots, template_name_snapshot, template_year, status, review_comment, idempotency_key, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', ?, ?, ?)`,
			applicationID, wsID, templateID, actor.UserID, out.Number, out.DisplaySnapshot, formatText,
			placeholderJSON, tplName, year, idemKey, now, now)
		if err != nil {
			if platform.IsUniqueViolation(err) {
				return platform.Conflict("IDEMPOTENCY_CONFLICT", "重复提交请求存在冲突，请刷新列表核对")
			}
			return err
		}
		return auditlog.Write(ctx, conn, auditlog.Entry{
			WorkspaceID: wsID, ActorID: actor.UserID, Action: "application_created", TargetType: "application", TargetID: applicationID,
			After: map[string]any{"template_id": templateID, "number": out.Number, "display_snapshot": out.DisplaySnapshot, "status": "pending"},
			IP:    actor.IP, UserAgent: actor.UserAgent, RequestID: actor.RequestID,
		})
	})
	if err != nil {
		return nil, normalizeErr(err)
	}
	return out, nil
}

func hasActiveDisplay(ctx context.Context, conn *sql.Conn, wsID, display string) (bool, error) {
	var one int
	err := conn.QueryRowContext(ctx, `SELECT 1 FROM document_numbers
WHERE workspace_id=? AND display_snapshot=? AND status IN ('reserved','allocated','voided') LIMIT 1`, wsID, display).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func writeBlockAudit(ctx context.Context, conn *sql.Conn, wsID string, actor Actor, templateID string, n int64, reason string) error {
	return auditlog.Write(ctx, conn, auditlog.Entry{
		WorkspaceID: wsID, ActorID: actor.UserID, Action: "number_blocked_display_conflict", TargetType: "number_template", TargetID: templateID,
		Reason: reason, After: map[string]any{"template_id": templateID, "number": n},
		IP: actor.IP, UserAgent: actor.UserAgent, RequestID: actor.RequestID,
	})
}

type transitionSpec struct {
	action       string
	toStatus     string
	note         string
	requireNote  bool
	needReviewer bool
}

func (s *Service) changeState(ctx context.Context, wsID, appID, comment string, actor Actor, spec transitionSpec) (*TransitionResult, error) {
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > 500 {
		return nil, platform.BadRequest("COMMENT_TOO_LONG", spec.note+"不能超过 500 个字符")
	}
	if spec.requireNote && comment == "" {
		return nil, platform.BadRequest("COMMENT_REQUIRED", spec.note+"不能为空")
	}
	now := platform.NowMillis()
	var result *TransitionResult

	err := s.db.WithWriteTx(ctx, func(ctx context.Context, conn *sql.Conn) error {
		var tplID, applicantID, display, curStatus string
		var number int64
		err := conn.QueryRowContext(ctx, `SELECT template_id, applicant_id, number, display_snapshot, status
FROM applications WHERE id=? AND workspace_id=?`, appID, wsID).Scan(&tplID, &applicantID, &number, &display, &curStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return platform.NotFound("APPLICATION_NOT_FOUND", "申请记录不存在")
		}
		if err != nil {
			return err
		}

		if spec.action == "void" {
			// 作废只认数据库内实时超管角色，不信任令牌角色缓存。
			ok, checkErr := queryOneString(ctx, conn, `SELECT 1 FROM system_roles sr JOIN users u ON u.id=sr.user_id
WHERE sr.user_id=? AND sr.role='super_admin' AND u.status='active'`, actor.UserID)
			if checkErr != nil {
				return checkErr
			}
			if !ok {
				return platform.Forbidden("SUPER_ADMIN_REQUIRED", "仅超级管理员可以作废已分配文号")
			}
		} else {
			isMember, roles, err := s.isMemberAndRole(ctx, conn, wsID, actor.UserID, "reviewer")
			if err != nil {
				return err
			}
			if !isMember {
				return platform.Forbidden("MEMBERSHIP_REQUIRED", "处理该工作区申请需要成员身份")
			}
			if spec.action == "cancel" {
				if applicantID != actor.UserID {
					return platform.Forbidden("NOT_APPLICANT", "只能取消本人提交的申请")
				}
			} else if spec.needReviewer && !roles["reviewer"] {
				return platform.Forbidden("REVIEWER_REQUIRED", "审核操作需要审核员角色")
			}
		}

		var wsStatus string
		if err := conn.QueryRowContext(ctx, "SELECT status FROM workspaces WHERE id=?", wsID).Scan(&wsStatus); err != nil {
			return err
		}
		if wsStatus != "active" && spec.action == "approve" {
			return platform.Conflict("WORKSPACE_DISABLED", "工作区已停用，不能新审核通过文号，可驳回或取消存量申请")
		}
		if curStatus != "pending" && spec.action != "void" {
			return platform.Conflict("APPLICATION_STATE_CONFLICT", fmt.Sprintf("该申请当前状态为 %s，不能重复执行此操作，请刷新后查看", statusChinese(curStatus)))
		}
		if spec.action == "void" && curStatus != "approved" {
			return platform.Conflict("VOID_STATE_CONFLICT", "只能作废已审核通过的文号")
		}

		switch spec.action {
		case "approve":
			_, err = conn.ExecContext(ctx, `UPDATE applications SET status='approved', reviewed_by=?, reviewed_at=?, review_comment=?, updated_at=? WHERE id=? AND workspace_id=? AND status='pending'`, actor.UserID, now, comment, now, appID, wsID)
		case "reject":
			_, err = conn.ExecContext(ctx, `UPDATE applications SET status='rejected', reviewed_by=?, reviewed_at=?, review_comment=?, updated_at=? WHERE id=? AND workspace_id=? AND status='pending'`, actor.UserID, now, comment, now, appID, wsID)
		case "cancel":
			_, err = conn.ExecContext(ctx, `UPDATE applications SET status='cancelled', cancelled_at=?, updated_at=? WHERE id=? AND workspace_id=? AND status='pending'`, now, now, appID, wsID)
		case "void":
			_, err = conn.ExecContext(ctx, `UPDATE applications SET status='voided', voided_by=?, voided_at=?, void_reason=?, updated_at=? WHERE id=? AND workspace_id=? AND status='approved'`, actor.UserID, now, comment, now, appID, wsID)
		}
		if err != nil {
			return err
		}

		var numRes sql.Result
		switch spec.action {
		case "approve":
			numRes, err = conn.ExecContext(ctx, `UPDATE document_numbers SET status='allocated', allocated_at=?, updated_at=?
WHERE workspace_id=? AND template_id=? AND number=? AND status='reserved' AND application_id=? AND reserved_by=?`, now, now, wsID, tplID, number, appID, applicantID)
		case "cancel", "reject":
			numRes, err = conn.ExecContext(ctx, `UPDATE document_numbers SET status='available', reserved_by=NULL, reserved_at=NULL, application_id=NULL, display_snapshot=NULL, status_reason='', updated_at=?
WHERE workspace_id=? AND template_id=? AND number=? AND status='reserved' AND application_id=? AND reserved_by=?`, now, wsID, tplID, number, appID, applicantID)
		case "void":
			numRes, err = conn.ExecContext(ctx, `UPDATE document_numbers SET status='voided', updated_at=?
WHERE workspace_id=? AND template_id=? AND number=? AND status='allocated' AND application_id=?`, now, wsID, tplID, number, appID)
		}
		if err != nil {
			return err
		}
		if cnt, _ := numRes.RowsAffected(); cnt != 1 {
			return platform.Conflict("APPLICATION_STATE_CONFLICT", "号码占用状态与申请状态不一致或已被并发处理，本次操作已回滚，请刷新后重试")
		}

		afterStatus := spec.toStatus
		if err := auditlog.Write(ctx, conn, auditlog.Entry{
			WorkspaceID: wsID, ActorID: actor.UserID, Action: spec.auditAction(), TargetType: "application", TargetID: appID, Reason: comment,
			Before: map[string]any{"status": curStatus}, After: map[string]any{"status": afterStatus, "number": number, "display_snapshot": display},
			IP: actor.IP, UserAgent: actor.UserAgent, RequestID: actor.RequestID,
		}); err != nil {
			return err
		}
		result = &TransitionResult{ID: appID, Number: number, DisplaySnapshot: display, Status: afterStatus}
		return nil
	})
	if err != nil {
		return nil, normalizeErr(err)
	}
	return result, nil
}

func (sp transitionSpec) auditAction() string {
	switch sp.action {
	case "approve":
		return "application_approved"
	case "reject":
		return "application_rejected"
	case "cancel":
		return "application_cancelled"
	default:
		return "application_voided"
	}
}

func (s *Service) Approve(ctx context.Context, wsID, appID, comment string, actor Actor) (*TransitionResult, error) {
	return s.changeState(ctx, wsID, appID, comment, actor, transitionSpec{action: "approve", toStatus: "approved", needReviewer: true, note: "审核意见"})
}
func (s *Service) Reject(ctx context.Context, wsID, appID, comment string, actor Actor) (*TransitionResult, error) {
	return s.changeState(ctx, wsID, appID, comment, actor, transitionSpec{action: "reject", toStatus: "rejected", needReviewer: true, requireNote: true, note: "驳回意见"})
}
func (s *Service) Cancel(ctx context.Context, wsID, appID string, actor Actor) (*TransitionResult, error) {
	return s.changeState(ctx, wsID, appID, "", actor, transitionSpec{action: "cancel", toStatus: "cancelled", note: "取消原因"})
}
func (s *Service) Void(ctx context.Context, wsID, appID, reason string, actor Actor) (*TransitionResult, error) {
	return s.changeState(ctx, wsID, appID, reason, actor, transitionSpec{action: "void", toStatus: "voided", requireNote: true, note: "作废原因"})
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

func normalizeErr(err error) error {
	var qte *store.QueueTimeoutError
	if errors.As(err, &qte) {
		return platform.Err(503, "DB_BUSY", "当前并发操作较多，请稍后重试")
	}
	return err
}
