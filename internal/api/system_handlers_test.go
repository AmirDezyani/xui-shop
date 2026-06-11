package api

import (
	"net/http"
	"testing"
	"time"
)

func TestHealth_Unauthenticated(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/api/health", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health: %d, want 200", rec.Code)
	}
	if got := decodeJSON[map[string]string](t, rec); got["status"] != "ok" {
		t.Errorf("health body: %v", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("content type: %q", ct)
	}
}

func TestRestart_RequiresAuth(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodPost, "/api/restart", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated restart: %d, want 401", rec.Code)
	}
}

func TestRestart_NotSupervised409(t *testing.T) {
	srv, _ := newTestServer(t)
	fired := make(chan struct{}, 1)
	srv.deps.RequestShutdown = func() { fired <- struct{}{} }
	// Supervised stays false (default).
	token := login(t, srv)

	rec := do(t, srv, http.MethodPost, "/api/restart", "", token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unsupervised restart: %d, want 409", rec.Code)
	}
	select {
	case <-fired:
		t.Fatal("shutdown hook must NOT fire when unsupervised")
	case <-time.After(800 * time.Millisecond):
		// good — nothing fired
	}
}

func TestRestart_SupervisedFiresShutdown(t *testing.T) {
	srv, _ := newTestServer(t)
	fired := make(chan struct{})
	srv.deps.Supervised = true
	srv.deps.RequestShutdown = func() { close(fired) }
	token := login(t, srv)

	rec := do(t, srv, http.MethodPost, "/api/restart", "", token)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("restart: %d body %s, want 202", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[map[string]string](t, rec); got["status"] != "restarting" {
		t.Errorf("restart body: %v", got)
	}
	// The 202 returned already; the hook fires shortly after.
	select {
	case <-fired:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown hook never fired")
	}
}

func TestStatus_SupervisedField(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/status", "", token)
	if got := decodeJSON[statusResponse](t, rec); got.Supervised {
		t.Errorf("default must be unsupervised")
	}

	// Supervised env alone is not enough — the shutdown hook must be
	// wired too, or the SPA would show a button that 409s.
	srv.deps.Supervised = true
	rec = do(t, srv, http.MethodGet, "/api/status", "", token)
	if got := decodeJSON[statusResponse](t, rec); got.Supervised {
		t.Errorf("supervised without a shutdown hook must report false")
	}

	srv.deps.RequestShutdown = func() {}
	rec = do(t, srv, http.MethodGet, "/api/status", "", token)
	if got := decodeJSON[statusResponse](t, rec); !got.Supervised {
		t.Errorf("supervised with hook must report true")
	}
}
