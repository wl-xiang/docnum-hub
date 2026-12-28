package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
)

// Handler 输出干净的单行文本日志：时间 [级别] 消息，不输出 key=value 字段。
type Handler struct {
	mu       *sync.Mutex
	w        io.Writer
	minLevel slog.Level
}

func New(w io.Writer) slog.Handler {
	return &Handler{mu: &sync.Mutex{}, w: w, minLevel: slog.LevelInfo}
}

func (h *Handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.minLevel
}

func (h *Handler) Handle(_ context.Context, r slog.Record) error {
	line := fmt.Sprintf("%s [%s] %s\n", r.Time.Local().Format("2006-01-02 15:04:05"), levelLabel(r.Level), r.Message)
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, line)
	return err
}

func (h *Handler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *Handler) WithGroup(_ string) slog.Handler      { return h }

func levelLabel(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "ERROR"
	case level >= slog.LevelWarn:
		return "WARN"
	case level >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}
