package api

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
	"github.com/AmirDezyani/xui-seller/internal/xui"
)

// Deps bundles everything the API server needs. main.go fills it per
// mode; tests inject fakes.
type Deps struct {
	DB       *sql.DB
	Settings *settings.Store
	Orders   *orders.Repo

	// BootSettings is the settings snapshot captured at process start
	// (after the env seed). restart_required compares the current DB
	// row against it for the fields subsystems bind at boot. nil
	// disables the banner.
	BootSettings *settings.Settings

	// NewXUI builds a throwaway 3x-ui client for the Test button and
	// the inbound list. Defaults to xui.New.
	NewXUI func(xui.Config) (*xui.Client, error)

	// Reconcile nudges the watcher supervisor after a network mutation
	// so dashboard edits apply without waiting a full interval. nil in
	// api-only mode (the watcher process's own ticker converges).
	Reconcile func()

	// Status is the boot-time subsystem board for GET /api/status.
	Status *StatusBoard

	// Supervised reports whether a supervisor (Docker restart policy,
	// systemd Restart=) revives the process after exit. Gates
	// POST /api/restart and is surfaced on /api/status so the SPA can
	// decide between the Restart button and the manual hint.
	Supervised bool

	// RequestShutdown begins a graceful process shutdown — main.go
	// wires it to the signal-context cancel, so run() unwinds normally
	// and exits 0 (the supervisor then restarts with fresh settings).
	// nil disables POST /api/restart.
	RequestShutdown func()

	// SPA is the embedded dashboard build (web.Dist()). nil serves a
	// plain "SPA not embedded" page.
	SPA fs.FS

	ListenAddr string
	SessionTTL time.Duration // default 7 days
}

// Server is the dashboard REST API + SPA host.
type Server struct {
	deps     Deps
	sessions *sessionStore
	limiter  *loginLimiter
	mux      *http.ServeMux
}

// New wires the route table. Call Handler() to serve (or to drive with
// httptest), Run(ctx) for the managed listener.
func New(d Deps) *Server {
	if d.SessionTTL <= 0 {
		d.SessionTTL = 7 * 24 * time.Hour
	}
	if d.NewXUI == nil {
		d.NewXUI = xui.New
	}
	s := &Server{
		deps:     d,
		sessions: &sessionStore{db: d.DB, ttl: d.SessionTTL},
		limiter:  newLoginLimiter(),
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux

	// Liveness probe for container healthchecks and the SPA's
	// restart-wait loop. Deliberately unauthenticated.
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("POST /api/restart", s.requireAuth(s.handleRestart))

	// Auth (login/logout stay outside requireAuth).
	m.HandleFunc("POST /api/login", s.handleLogin)
	m.HandleFunc("POST /api/logout", s.handleLogout)
	m.HandleFunc("GET /api/me", s.requireAuth(s.handleMe))
	m.HandleFunc("POST /api/operator/password", s.requireAuth(s.handleChangePassword))
	m.HandleFunc("GET /api/status", s.requireAuth(s.handleStatus))

	// Settings.
	m.HandleFunc("GET /api/settings", s.requireAuth(s.handleGetSettings))
	m.HandleFunc("PUT /api/settings", s.requireAuth(s.handlePutSettings))

	// Plans.
	m.HandleFunc("GET /api/plans", s.requireAuth(s.handleListPlans))
	m.HandleFunc("POST /api/plans", s.requireAuth(s.handleCreatePlan))
	m.HandleFunc("PUT /api/plans/{id}", s.requireAuth(s.handleUpdatePlan))
	m.HandleFunc("DELETE /api/plans/{id}", s.requireAuth(s.handleDeletePlan))

	// Payment networks.
	m.HandleFunc("GET /api/networks", s.requireAuth(s.handleListNetworks))
	m.HandleFunc("POST /api/networks", s.requireAuth(s.handleCreateNetwork))
	m.HandleFunc("PUT /api/networks/{id}", s.requireAuth(s.handleUpdateNetwork))
	m.HandleFunc("DELETE /api/networks/{id}", s.requireAuth(s.handleDeleteNetwork))
	m.HandleFunc("POST /api/test/network/{id}", s.requireAuth(s.handleTestNetwork))
	m.HandleFunc("GET /api/network-codes", s.requireAuth(s.handleNetworkCodes))

	// 3x-ui.
	m.HandleFunc("POST /api/test/xui", s.requireAuth(s.handleTestXUI))
	m.HandleFunc("GET /api/inbounds", s.requireAuth(s.handleListInbounds))

	// Reads.
	m.HandleFunc("GET /api/users", s.requireAuth(s.handleListUsers))
	m.HandleFunc("GET /api/orders", s.requireAuth(s.handleListOrders))
	m.HandleFunc("GET /api/configs", s.requireAuth(s.handleListConfigs))
	m.HandleFunc("DELETE /api/configs/{id}", s.requireAuth(s.handleRevokeConfig))
	m.HandleFunc("GET /api/transactions", s.requireAuth(s.handleListTransactions))
	m.HandleFunc("GET /api/stats", s.requireAuth(s.handleStats))

	// Unknown /api/* paths answer JSON, not the SPA fallback.
	m.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})

	// Everything else is the SPA (client-side routes fall back to
	// index.html).
	m.HandleFunc("/", s.spaHandler())
}

// Handler returns the full middleware-wrapped handler.
func (s *Server) Handler() http.Handler {
	return logRequests(s.mux)
}

// Run serves until ctx is cancelled, then shuts down gracefully. An
// expired-session reaper runs hourly alongside.
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.deps.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	reaperDone := make(chan struct{})
	go func() {
		defer close(reaperDone)
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := s.sessions.deleteExpired(ctx); err != nil {
					slog.Error("session reaper", "err", err)
				} else if n > 0 {
					slog.Info("expired sessions reaped", "count", n)
				}
			}
		}
	}()

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}()

	slog.Info("api listening", "addr", s.deps.ListenAddr)
	err := srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		<-shutdownDone
		<-reaperDone
		return nil
	}
	// Real listen failure (port in use, bad addr): report it; the
	// helper goroutines exit when main cancels the shared ctx.
	return err
}

// restartRequired compares the current settings row against the boot
// snapshot for the fields subsystems bind at startup (bot token, 3x-ui
// connection, subscription URL/path). Live-read fields (trial, payment
// window, inbound id, currency) never trip it.
func (s *Server) restartRequired(ctx context.Context) bool {
	b := s.deps.BootSettings
	if b == nil {
		return false
	}
	cur, err := s.deps.Settings.Get(ctx)
	if err != nil {
		slog.Error("restart check: read settings", "err", err)
		return false
	}
	return cur.BotToken != b.BotToken ||
		cur.BotUsername != b.BotUsername ||
		cur.XUIBaseURL != b.XUIBaseURL ||
		cur.XUIUsername != b.XUIUsername ||
		cur.XUIPassword != b.XUIPassword ||
		cur.XUISubURL != b.XUISubURL ||
		cur.XUISubPath != b.XUISubPath
}
