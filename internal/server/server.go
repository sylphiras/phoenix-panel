// Package server wires up the HTTP routes of the panel.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/config"
	"github.com/sylphiras/phoenix-panel/internal/version"
	"github.com/sylphiras/phoenix-panel/internal/webui"
)

// Server holds the dependencies shared by HTTP handlers.
type Server struct {
	cfg *config.Config
	db  *sqlx.DB
	log *slog.Logger
}

// New creates a Server. db may be nil in tests.
func New(cfg *config.Config, db *sqlx.DB, log *slog.Logger) *Server {
	return &Server{cfg: cfg, db: db, log: log}
}

// Routes returns the root HTTP handler.
//
// Route layout mirrors Pterodactyl so existing integrations keep working:
//
//	/api/application/*  Application API (admin, API keys with key_type 2)
//	/api/client/*       Client API (users, API keys with key_type 1)
//	/api/remote/*       Endpoints Wings calls on the panel
//	/api/phoenix/*      Phoenix-only endpoints
//	/*                  The web UI
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(s.requestLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5))
	r.Use(securityHeaders)

	r.Route("/api", func(r chi.Router) {
		r.Route("/phoenix", func(r chi.Router) {
			r.Get("/health", s.health)
			r.Get("/meta", s.meta)
		})

		// Compatibility APIs arrive in the next milestone.
		notYet := func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotImplemented, "NotImplementedHttpException", "This endpoint is not implemented in Phoenix yet.")
		}
		r.HandleFunc("/application/*", notYet)
		r.HandleFunc("/client/*", notYet)
		r.HandleFunc("/remote/*", notYet)

		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "NotFoundHttpException", "The requested resource could not be found on the server.")
		})
	})

	r.Handle("/*", webui.Handler())
	return r
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	status := map[string]string{"status": "ok", "database": "ok"}
	code := http.StatusOK
	if s.db == nil {
		status["database"] = "not configured"
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.db.PingContext(ctx); err != nil {
			s.log.Error("health check: database unreachable", "error", err)
			status["status"], status["database"] = "degraded", "unreachable"
			code = http.StatusServiceUnavailable
		}
	}
	writeJSON(w, code, status)
}

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"name":           s.cfg.AppName,
		"version":        version.Version,
		"default_locale": s.cfg.Locale,
	})
}

func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)
		s.log.Debug("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"duration", time.Since(start),
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
