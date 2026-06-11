package api

import (
	"log/slog"
	"net/http"
	"time"
)

// handleHealth is the liveness probe: 200 when the process can serve
// HTTP. No auth, no DB touch (cheap and flap-proof — a broken DB
// would have failed boot), and no detail beyond "ok" because the
// endpoint may be internet-reachable behind a reverse proxy.
func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleRestart gracefully exits the process (code 0) so the
// supervisor — Docker `restart: unless-stopped`, systemd `Restart=` —
// brings it back binding the current DB settings. Refused when no
// supervisor would revive us: killing an unsupervised process from
// its own dashboard is a brick, not a restart.
func (s *Server) handleRestart(w http.ResponseWriter, _ *http.Request) {
	if !s.deps.Supervised || s.deps.RequestShutdown == nil {
		writeErr(w, http.StatusConflict,
			"not running under a supervisor; restart the xui-seller process manually")
		return
	}
	slog.Info("restart requested via dashboard")
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
	go func() {
		// Let the 202 flush to the client before shutdown begins; the
		// server's graceful Shutdown drains in-flight requests anyway,
		// this just keeps the happy path race-free.
		time.Sleep(500 * time.Millisecond)
		s.deps.RequestShutdown()
	}()
}
