package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"docnumhub/internal/allocation"
	"docnumhub/internal/auth"
	"docnumhub/internal/config"
	"docnumhub/internal/exporter"
	"docnumhub/internal/platform"
	"docnumhub/internal/store"
	webui "docnumhub/web"
)

type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"build_time"`
}

type Server struct {
	cfg      config.Config
	db       *store.DB
	auth     *auth.Manager
	alloc    *allocation.Service
	exporter *exporter.Manager
	build    BuildInfo
	trusted  []*net.IPNet
}

func NewServer(cfg config.Config, db *store.DB, exp *exporter.Manager, build BuildInfo) *Server {
	s := &Server{
		cfg: cfg, db: db, auth: auth.NewManager(cfg, db.DB), alloc: allocation.NewService(db), exporter: exp, build: build,
	}
	for _, cidr := range cfg.TrustedProxies {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			s.trusted = append(s.trusted, n)
		} else if ip := net.ParseIP(cidr); ip != nil {
			_, n, _ := net.ParseCIDR(ip.String() + "/32")
			s.trusted = append(s.trusted, n)
		}
	}
	return s
}

type metaContextKey struct{}

type requestMeta struct {
	IP        string
	UserAgent string
	RequestID string
}

func (s *Server) metaFrom(r *http.Request) requestMeta {
	if m, ok := r.Context().Value(metaContextKey{}).(requestMeta); ok {
		return m
	}
	return requestMeta{IP: clientIP(r, nil), UserAgent: r.UserAgent(), RequestID: middleware.GetReqID(r.Context())}
}

func (s *Server) actorFrom(r *http.Request) allocation.Actor {
	u, _ := auth.UserFrom(r.Context())
	m := s.metaFrom(r)
	a := allocation.Actor{IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}
	if u != nil {
		a.UserID = u.ID
		a.IsSuperAdmin = u.IsSuperAdmin
	}
	return a
}

func clientIP(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	trust := false
	for _, n := range trusted {
		if ip != nil && n.Contains(ip) {
			trust = true
			break
		}
	}
	if trust {
		xff := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		for _, candidate := range xff {
			candidate = strings.TrimSpace(candidate)
			if parsed := net.ParseIP(candidate); parsed != nil {
				return parsed.String()
			}
		}
	}
	if ip != nil {
		return ip.String()
	}
	return host
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *platform.AppError
	if errors.As(err, &ae) {
		platform.WriteJSON(w, ae.Status, map[string]any{"error": ae, "request_id": middleware.GetReqID(r.Context())})
		return
	}
	var qte *store.QueueTimeoutError
	if errors.As(err, &qte) {
		ae := platform.Err(http.StatusServiceUnavailable, "DB_BUSY", "当前并发操作较多，请稍后重试")
		platform.WriteJSON(w, ae.Status, map[string]any{"error": ae, "request_id": middleware.GetReqID(r.Context())})
		return
	}
	slog.Error(fmt.Sprintf("未处理的请求错误：%s %s，请求 %s，错误：%v", r.Method, r.URL.Path, middleware.GetReqID(r.Context()), err))
	ae = platform.Err(http.StatusInternalServerError, "INTERNAL_ERROR", "服务器处理请求时发生内部错误，请稍后重试")
	platform.WriteJSON(w, ae.Status, map[string]any{"error": ae, "request_id": middleware.GetReqID(r.Context())})
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(s.requestMetaMiddleware)
	r.Use(s.securityHeaders)
	r.Use(middleware.Timeout(30 * time.Second))

	distFS, err := webui.DistFS()
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(distFS))
	spaHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		rel := strings.TrimPrefix(clean, "/")
		if strings.HasPrefix(rel, "api/") {
			s.fail(w, r, platform.NotFound("API_NOT_FOUND", "接口不存在"))
			return
		}
		isIndex := rel == "" || rel == "index.html"
		if !isIndex {
			if f, openErr := distFS.Open(rel); openErr == nil {
				_ = f.Close()
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		if !isIndex {
			if ext := filepath.Ext(rel); ext != "" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("Not Found"))
				return
			}
		}
		indexBytes, readErr := fs.ReadFile(distFS, "index.html")
		if readErr != nil {
			s.fail(w, r, readErr)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(indexBytes))
	})

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		platform.WriteJSON(w, 200, map[string]any{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.db.PingContext(ctx); err != nil {
			platform.WriteJSON(w, 503, map[string]any{"status": "not_ready"})
			return
		}
		platform.WriteJSON(w, 200, map[string]any{"status": "ready"})
	})
	r.Get("/version", s.handleVersion)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/version", s.handleVersion)
		r.Post("/auth/login", s.handleLogin)
		r.With(s.auth.Middleware).Group(func(r chi.Router) {
			r.Get("/auth/me", s.handleMe)
			r.Post("/auth/change-password", s.handleChangePassword)
			r.Post("/auth/logout", s.handleLogout)
			r.Post("/auth/logout-all", s.handleLogoutAll)

			r.With(s.auth.RequirePasswordReady).Group(func(r chi.Router) {
				r.Group(func(r chi.Router) {
					r.Use(s.auth.RequireSuperAdmin)
					r.Get("/admin/users", s.handleAdminListUsers)
					r.Post("/admin/users", s.handleAdminCreateUser)
					r.Patch("/admin/users/{uid}", s.handleAdminUpdateUser)
					r.Post("/admin/users/{uid}/reset-password", s.handleAdminResetPassword)
					r.Post("/admin/users/{uid}/super-admin", s.handleAdminGrantSuper)
					r.Delete("/admin/users/{uid}/super-admin", s.handleAdminRevokeSuper)
					r.Get("/admin/audit-logs", s.handleAdminAuditLogs)
					r.Post("/admin/test-data", s.handleGenerateTestData)
					r.Post("/workspaces", s.handleCreateWorkspace)
				})

				r.Get("/workspaces", s.handleListWorkspaces)
				r.Get("/exports/latest", s.handleLatestExportAny)
				r.Get("/exports/{job_id}", s.handleGetExportAny)
				r.Get("/exports/{job_id}/download", s.handleDownloadExportAny)

				r.Route("/workspaces/{ws}", func(r chi.Router) {
					r.Use(s.workspaceContext)
					r.Get("/", s.handleGetWorkspace)
					r.Patch("/", s.handlePatchWorkspace)
					r.Get("/settings", s.handleGetSettings)
					r.Put("/settings", s.handlePutSettings)
					r.Get("/members", s.handleListMembers)
					r.Post("/members", s.handleAddMember)
					r.Put("/members/{uid}/roles", s.handleUpdateMemberRoles)
					r.Delete("/members/{uid}", s.handleRemoveMember)

					r.Get("/templates", s.handleListTemplates)
					r.Post("/templates", s.handleCreateTemplate)
					r.Put("/templates/{id}", s.handleUpdateTemplate)
					r.Post("/templates/preview", s.handlePreviewTemplate)
					r.Post("/templates/{id}/clone", s.handleCloneTemplate)
					r.Post("/templates/{id}/disable", s.handleTemplateStatus("disabled"))
					r.Post("/templates/{id}/enable", s.handleTemplateStatus("active"))
					r.Get("/numbers", s.handleNumbers)

					r.Get("/applications", s.handleListApplications)
					r.Post("/applications", s.handleCreateApplication)
					r.Get("/applications/{id}", s.handleGetApplication)
					r.Post("/applications/{id}/cancel", s.handleCancelApplication)
					r.Post("/applications/{id}/approve", s.handleApproveApplication)
					r.Post("/applications/{id}/reject", s.handleRejectApplication)
					r.Post("/applications/{id}/void", s.handleVoidApplication)

					r.Get("/audit-logs", s.handleWorkspaceAuditLogs)
					r.Get("/exports", s.handleListExports)
					r.Post("/exports/run", s.handleRunExport)
				})
			})
		})
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.fail(w, r, platform.NotFound("API_NOT_FOUND", "接口不存在"))
			return
		}
		spaHandler.ServeHTTP(w, r)
	})
	r.Handle("/*", spaHandler)
	return r
}

func (s *Server) requestMetaMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := middleware.GetReqID(r.Context())
		if reqID == "" {
			reqID = platform.UUID()
		}
		meta := requestMeta{IP: clientIP(r, s.trusted), UserAgent: r.UserAgent(), RequestID: reqID}
		w.Header().Set("X-Request-Id", reqID)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), metaContextKey{}, meta)))
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	platform.WriteJSON(w, 200, map[string]any{
		"version": s.build.Version, "commit": s.build.Commit, "build_time": s.build.BuildTime,
		"chrome_baseline": "Blink/V8 M82", "min_chrome_version": 82,
	})
}
