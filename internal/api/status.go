package api

import (
	"net/http"
	"sync"
)

// Subsystem states surfaced by GET /api/status.
const (
	StateRunning       = "running"
	StateNotConfigured = "not_configured"
	StateDisabled      = "disabled"
	StateError         = "error"
)

// SubsystemStatus is one entry on the status board.
type SubsystemStatus struct {
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// StatusBoard is set by main.go at boot to tell the dashboard which
// subsystems are running, skipped (not configured yet), or failed to
// construct. It is intentionally write-once-ish: states change only at
// boot in the current design.
type StatusBoard struct {
	mu   sync.Mutex
	mode string
	subs map[string]SubsystemStatus
}

func NewStatusBoard(mode string) *StatusBoard {
	return &StatusBoard{mode: mode, subs: map[string]SubsystemStatus{}}
}

// Set records a subsystem's state.
func (b *StatusBoard) Set(name, state, detail string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs[name] = SubsystemStatus{State: state, Detail: detail}
}

func (b *StatusBoard) snapshot() (string, map[string]SubsystemStatus) {
	if b == nil {
		return "", map[string]SubsystemStatus{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]SubsystemStatus, len(b.subs))
	for k, v := range b.subs {
		out[k] = v
	}
	return b.mode, out
}

type statusResponse struct {
	Mode            string                     `json:"mode"`
	RestartRequired bool                       `json:"restart_required"`
	Supervised      bool                       `json:"supervised"`
	Subsystems      map[string]SubsystemStatus `json:"subsystems"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	mode, subs := s.deps.Status.snapshot()
	writeJSON(w, http.StatusOK, statusResponse{
		Mode:            mode,
		RestartRequired: s.restartRequired(r.Context()),
		Supervised:      s.deps.Supervised && s.deps.RequestShutdown != nil,
		Subsystems:      subs,
	})
}
