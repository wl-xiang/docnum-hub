package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"docnumhub/internal/config"
	"docnumhub/internal/platform"
)

type User struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	DisplayName        string `json:"display_name"`
	Status             string `json:"status"`
	MustChangePassword bool   `json:"must_change_password"`
	TokenVersion       int64  `json:"-"`
	IsSuperAdmin       bool   `json:"is_super_admin"`
}

type Manager struct {
	cfg   config.Config
	db    *sql.DB
	mu    sync.Mutex
	fails map[string]*failState
}

type failState struct {
	times        []time.Time
	blockedUntil time.Time
}

func NewManager(cfg config.Config, db *sql.DB) *Manager {
	return &Manager{cfg: cfg, db: db, fails: make(map[string]*failState)}
}

func HashPassword(password string, cost int) (string, error) {
	if err := platform.ValidatePassword(password); err != nil {
		return "", err
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	return string(b), err
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("docnumhub-dummy-password"), 12)

type rateBucket struct {
	blocked  bool
	retrySec int
}

func (m *Manager) allowLogin(key string) rateBucket {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	s := m.fails[key]
	if s == nil {
		return rateBucket{}
	}
	if now.Before(s.blockedUntil) {
		return rateBucket{blocked: true, retrySec: int(time.Until(s.blockedUntil).Seconds()) + 1}
	}
	cutoff := now.Add(-5 * time.Minute)
	kept := s.times[:0]
	for _, t := range s.times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.times = kept
	if len(kept) == 0 {
		delete(m.fails, key)
	}
	return rateBucket{}
}

func (m *Manager) failLogin(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.fails[key]
	if s == nil {
		s = &failState{}
		m.fails[key] = s
	}
	now := time.Now()
	s.times = append(s.times, now)
	if len(s.times) >= 6 {
		s.blockedUntil = now.Add(15 * time.Minute)
		s.times = nil
	}
}

func (m *Manager) clearLogin(key string) {
	m.mu.Lock()
	delete(m.fails, key)
	m.mu.Unlock()
}

func (m *Manager) LoadUser(ctx context.Context, userID string) (*User, error) {
	var u User
	var must int
	err := m.db.QueryRowContext(ctx, `SELECT u.id, u.username, u.display_name, u.status, u.must_change_password, u.token_version,
EXISTS(SELECT 1 FROM system_roles sr WHERE sr.user_id=u.id AND sr.role='super_admin')
FROM users u WHERE u.id=?`, userID).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Status, &must, &u.TokenVersion, &u.IsSuperAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Unauthorized("账号不存在或登录状态已失效")
	}
	u.MustChangePassword = must == 1
	return &u, err
}

func (m *Manager) Login(ctx context.Context, username, password, ip string) (string, time.Time, *User, error) {
	username = strings.TrimSpace(username)
	rateKey := strings.ToLower(ip + "|" + username)
	bucket := m.allowLogin(rateKey)
	if bucket.blocked {
		return "", time.Time{}, nil, platform.Err(429, "LOGIN_RATE_LIMITED", "登录失败次数过多，请稍后再试")
	}
	var id, hash, status string
	err := m.db.QueryRowContext(ctx, "SELECT id, password_hash, status FROM users WHERE username=?", username).Scan(&id, &hash, &status)
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		m.failLogin(rateKey)
		return "", time.Time{}, nil, platform.Unauthorized("用户名或密码错误")
	}
	if !CheckPassword(hash, password) || status != "active" {
		m.failLogin(rateKey)
		return "", time.Time{}, nil, platform.Unauthorized("用户名或密码错误")
	}
	u, err := m.LoadUser(ctx, id)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	token, expires, err := m.IssueToken(u.ID, u.TokenVersion)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	_, _ = m.db.ExecContext(ctx, "UPDATE users SET last_login_at=? WHERE id=?", platform.NowMillis(), u.ID)
	m.clearLogin(rateKey)
	return token, expires, u, nil
}

func (m *Manager) IssueToken(userID string, version int64) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(time.Duration(m.cfg.JWTTTLMinutes) * time.Minute)
	claims := Claims{
		TokenVersion: version,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: m.cfg.JWTIssuer, Audience: jwt.ClaimStrings{m.cfg.JWTAudience},
			Subject: userID, ExpiresAt: jwt.NewNumericDate(exp), IssuedAt: jwt.NewNumericDate(now), ID: platform.UUID(),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(m.cfg.JWTSecret))
	return s, exp, err
}

type Claims struct {
	TokenVersion int64 `json:"tv"`
	jwt.RegisteredClaims
}

func (m *Manager) ParseToken(tokenString string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, errors.New("unexpected JWT alg")
		}
		return []byte(m.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(m.cfg.JWTIssuer), jwt.WithAudience(m.cfg.JWTAudience), jwt.WithExpirationRequired(), jwt.WithLeeway(15*time.Second))
	if err != nil || claims.Subject == "" || claims.TokenVersion < 1 {
		return nil, platform.Unauthorized("登录已过期，请重新登录")
	}
	return claims, nil
}

type ctxKey string

const userContextKey ctxKey = "auth_user"

func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userContextKey, u)
}

func UserFrom(ctx context.Context) (*User, bool) {
	u, ok := ctx.Value(userContextKey).(*User)
	return u, ok && u != nil
}

func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
			platform.WriteJSON(w, 401, map[string]any{"error": platform.Unauthorized("请先登录")})
			return
		}
		tokenString := strings.TrimSpace(header[7:])
		claims, err := m.ParseToken(tokenString)
		if err != nil {
			platform.WriteJSON(w, 401, map[string]any{"error": platform.Unauthorized("登录已过期，请重新登录")})
			return
		}
		u, err := m.LoadUser(r.Context(), claims.Subject)
		if err != nil || u.Status != "active" || u.TokenVersion != claims.TokenVersion {
			platform.WriteJSON(w, 401, map[string]any{"error": platform.Unauthorized("账号状态已变更或登录已失效，请重新登录")})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

func (m *Manager) RequirePasswordReady(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if !ok {
			platform.WriteJSON(w, 401, map[string]any{"error": platform.Unauthorized("请先登录")})
			return
		}
		if u.MustChangePassword {
			e := platform.Forbidden("PASSWORD_CHANGE_REQUIRED", "首次登录或密码被重置后，请先修改密码")
			platform.WriteJSON(w, e.Status, map[string]any{"error": e})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) RequireSuperAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if !ok || !u.IsSuperAdmin {
			e := platform.Forbidden("SUPER_ADMIN_REQUIRED", "该操作仅超级管理员可执行")
			platform.WriteJSON(w, e.Status, map[string]any{"error": e})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) ChangePassword(ctx context.Context, u *User, oldPassword, newPassword string) (string, time.Time, *User, error) {
	if err := platform.ValidatePassword(newPassword); err != nil {
		return "", time.Time{}, nil, err
	}
	var hash string
	if err := m.db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=? AND status='active'", u.ID).Scan(&hash); err != nil {
		return "", time.Time{}, nil, platform.Unauthorized("账号状态异常，请重新登录")
	}
	if !CheckPassword(hash, oldPassword) {
		return "", time.Time{}, nil, platform.BadRequest("OLD_PASSWORD_WRONG", "原密码不正确")
	}
	if CheckPassword(hash, newPassword) {
		return "", time.Time{}, nil, platform.BadRequest("PASSWORD_UNCHANGED", "新密码不能与原密码相同")
	}
	newHash, err := HashPassword(newPassword, m.cfg.BcryptCost)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	res, err := m.db.ExecContext(ctx, "UPDATE users SET password_hash=?, must_change_password=0, token_version=token_version+1, updated_at=? WHERE id=? AND status='active'", newHash, platform.NowMillis(), u.ID)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", time.Time{}, nil, platform.Conflict("ACCOUNT_CHANGED", "账号状态已变更，请重新登录")
	}
	fresh, err := m.LoadUser(ctx, u.ID)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	tok, exp, err := m.IssueToken(fresh.ID, fresh.TokenVersion)
	return tok, exp, fresh, err
}
