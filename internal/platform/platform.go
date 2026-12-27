package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type AppError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
	Cause   error  `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return e.Code + ": " + e.Message + ": " + e.Cause.Error()
	}
	return e.Code + ": " + e.Message
}
func (e *AppError) Unwrap() error { return e.Cause }

func Err(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}
func BadRequest(code, msg string) *AppError { return Err(http.StatusBadRequest, code, msg) }
func Unauthorized(msg string) *AppError     { return Err(http.StatusUnauthorized, "UNAUTHORIZED", msg) }
func Forbidden(code, msg string) *AppError  { return Err(http.StatusForbidden, code, msg) }
func NotFound(code, msg string) *AppError   { return Err(http.StatusNotFound, code, msg) }
func Conflict(code, msg string) *AppError   { return Err(http.StatusConflict, code, msg) }

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return BadRequest("EMPTY_BODY", "请求内容不能为空")
		}
		return BadRequest("INVALID_JSON", "请求格式不正确，请检查 JSON 字段与类型")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return BadRequest("INVALID_JSON", "请求体中只能包含一个 JSON 对象")
	}
	return nil
}

func UUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func NowMillis() int64 { return time.Now().UnixMilli() }

func FormatTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func FormatTimePtr(ms sql.NullInt64) *string {
	if !ms.Valid || ms.Int64 <= 0 {
		return nil
	}
	s := FormatTime(ms.Int64)
	return &s
}

func PageParams(r *http.Request) (page, size int) {
	page, size = 1, 20
	if v, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && v > 0 {
		page = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && v > 0 {
		size = v
	}
	if size > 100 {
		size = 100
	}
	return
}

func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) && coded.Code()&0xff == 19 {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "UNIQUE constraint failed") || strings.Contains(s, "SQLITE_CONSTRAINT")
}

func ParseISODate(value string, endOfDay bool) (int64, error) {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(value), time.UTC)
	if err != nil {
		return 0, BadRequest("INVALID_DATE", "日期格式应为 YYYY-MM-DD")
	}
	if endOfDay {
		t = t.Add(24*time.Hour - time.Millisecond)
	}
	return t.UnixMilli(), nil
}

func RandomPassword(length int) (string, error) {
	if length < 12 {
		length = 12
	}
	sets := []string{
		"ABCDEFGHJKLMNPQRSTUVWXYZ",
		"abcdefghijkmnopqrstuvwxyz",
		"23456789",
		"!@#$%&*?",
	}
	all := strings.Join(sets, "")
	pick := func(chars string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return 0, err
		}
		return chars[n.Int64()], nil
	}
	buf := make([]byte, length)
	for i := range sets {
		c, err := pick(sets[i])
		if err != nil {
			return "", err
		}
		buf[i] = c
	}
	for i := len(sets); i < length; i++ {
		c, err := pick(all)
		if err != nil {
			return "", err
		}
		buf[i] = c
	}
	// 密码学随机洗牌，避免固定位置字符类别可预测。
	for i := len(buf) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		j := int(n.Int64())
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), nil
}

func ValidatePassword(password string) error {
	if len(password) < 10 || len(password) > 72 {
		return BadRequest("WEAK_PASSWORD", "密码长度须为 10–72 字节")
	}
	var hasLetter, hasOther bool
	for _, r := range password {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
		} else {
			hasOther = true
		}
	}
	if !hasLetter || !hasOther {
		return BadRequest("WEAK_PASSWORD", "密码须同时包含字母以及数字或符号")
	}
	return nil
}

func ShortID() string {
	id := UUID()
	return fmt.Sprintf("%s-%s", time.Now().UTC().Format("20060102T150405Z"), id[:8])
}
