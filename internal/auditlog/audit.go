package auditlog

import (
	"context"
	"encoding/json"
	"strings"

	"docnumhub/internal/platform"
)

type Entry struct {
	WorkspaceID string
	ActorID     string
	Action      string
	TargetType  string
	TargetID    string
	Reason      string
	Before      any
	After       any
	IP          string
	UserAgent   string
	RequestID   string
}

func marshalObject(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "{}"
	}
	return string(b)
}

func Write(ctx context.Context, ex platform.Executor, e Entry) error {
	ws := any(nil)
	if e.WorkspaceID != "" {
		ws = e.WorkspaceID
	}
	actor := any(nil)
	if e.ActorID != "" {
		actor = e.ActorID
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO audit_logs
(id, workspace_id, actor_id, action, target_type, target_id, reason, before_json, after_json, ip, user_agent, request_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		platform.UUID(), ws, actor, e.Action, e.TargetType, e.TargetID, strings.TrimSpace(e.Reason), marshalObject(e.Before), marshalObject(e.After),
		e.IP, e.UserAgent, e.RequestID, platform.NowMillis())
	return err
}
