package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEnsureOperator_BootstrapAndIdempotent(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	// Empty table + empty env → actionable error.
	if err := EnsureOperator(ctx, conn, "", ""); err == nil {
		t.Fatal("want error when no operator and no env")
	}

	if err := EnsureOperator(ctx, conn, "admin", "pw"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	// Second call with DIFFERENT env must not touch the row.
	if err := EnsureOperator(ctx, conn, "other", "other-pw"); err != nil {
		t.Fatalf("idempotent call: %v", err)
	}
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM operator`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("operator rows = %d (%v), want 1", n, err)
	}
	var username, hash string
	_ = conn.QueryRow(`SELECT username, password_hash FROM operator`).Scan(&username, &hash)
	if username != "admin" {
		t.Errorf("env after bootstrap must be ignored, username = %q", username)
	}
	if hash == "pw" || len(hash) < 50 {
		t.Errorf("password stored unhashed or truncated: %q", hash)
	}
}

func TestLogin_SetsHardenedCookie(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodPost, "/api/login",
		`{"username":"admin","password":"secret123"}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("want 1 cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.Name != sessionCookie || c.Value == "" {
		t.Errorf("cookie wrong: %+v", c)
	}
	if !c.HttpOnly {
		t.Error("cookie must be HttpOnly")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", c.SameSite)
	}
	if c.Secure {
		t.Error("Secure must be off for plain-HTTP requests (LAN installs)")
	}
}

func TestLogin_Failures(t *testing.T) {
	srv, _ := newTestServer(t)

	// Wrong password and unknown username are indistinguishable 401s.
	for _, body := range []string{
		`{"username":"admin","password":"wrong"}`,
		`{"username":"ghost","password":"whatever"}`,
	} {
		rec := do(t, srv, http.MethodPost, "/api/login", body, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("body %s: status %d, want 401", body, rec.Code)
		}
		if got := decodeJSON[errBody](t, rec).Error; got != "invalid credentials" {
			t.Errorf("error message = %q (must not leak which field was wrong)", got)
		}
	}

	// Non-JSON content type → 415 (cross-site HTML forms can't send
	// application/json; this plus SameSite=Lax is the CSRF posture).
	req := httptest.NewRequest(http.MethodPost, "/api/login",
		strings.NewReader("username=admin&password=secret123"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form-encoded login: status %d, want 415", rec.Code)
	}
}

func TestLogin_RateLimitWindow(t *testing.T) {
	srv, _ := newTestServer(t)
	now := time.Now()
	srv.limiter.now = func() time.Time { return now }

	for i := 0; i < 5; i++ {
		rec := do(t, srv, http.MethodPost, "/api/login", `{"username":"admin","password":"wrong"}`, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d", i, rec.Code)
		}
	}
	rec := do(t, srv, http.MethodPost, "/api/login", `{"username":"admin","password":"secret123"}`, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt: status %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("429 must carry Retry-After")
	}

	// Window expiry restores access.
	now = now.Add(16 * time.Minute)
	rec = do(t, srv, http.MethodPost, "/api/login", `{"username":"admin","password":"secret123"}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("after window: status %d, want 204", rec.Code)
	}
}

func TestAuthMiddleware(t *testing.T) {
	srv, _ := newTestServer(t)

	if rec := do(t, srv, http.MethodGet, "/api/me", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no cookie: %d, want 401", rec.Code)
	}
	if rec := do(t, srv, http.MethodGet, "/api/me", "", "garbage-token"); rec.Code != http.StatusUnauthorized {
		t.Errorf("garbage cookie: %d, want 401", rec.Code)
	}

	token := login(t, srv)
	rec := do(t, srv, http.MethodGet, "/api/me", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid cookie: %d body %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[map[string]string](t, rec); got["username"] != "admin" {
		t.Errorf("/api/me = %v", got)
	}

	// Unknown API path is JSON 404 even when authed.
	rec = do(t, srv, http.MethodGet, "/api/nope", "", token)
	if rec.Code != http.StatusNotFound || decodeJSON[errBody](t, rec).Error == "" {
		t.Errorf("unknown api path: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSession_ExpiryAndSlidingRefresh(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)

	// Force-expire → 401.
	if _, err := conn.Exec(`UPDATE sessions SET expires_at = ?`, time.Now().Add(-time.Minute).UTC()); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, srv, http.MethodGet, "/api/me", "", token); rec.Code != http.StatusUnauthorized {
		t.Errorf("expired session: %d, want 401", rec.Code)
	}

	// Fresh login; push expiry under half the TTL → a request slides it.
	token = login(t, srv)
	nearExpiry := time.Now().Add(srv.deps.SessionTTL / 4).UTC()
	if _, err := conn.Exec(`UPDATE sessions SET expires_at = ? WHERE id = ?`, nearExpiry, hashToken(token)); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, srv, http.MethodGet, "/api/me", "", token); rec.Code != http.StatusOK {
		t.Fatalf("near-expiry session should still work: %d", rec.Code)
	}
	var expires time.Time
	if err := conn.QueryRow(`SELECT expires_at FROM sessions WHERE id = ?`, hashToken(token)).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if !expires.After(time.Now().Add(srv.deps.SessionTTL / 2)) {
		t.Errorf("expiry was not slid forward: %v", expires)
	}
}

func TestLogout(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)

	rec := do(t, srv, http.MethodPost, "/api/logout", "", token)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	// Session gone server-side.
	if rec := do(t, srv, http.MethodGet, "/api/me", "", token); rec.Code != http.StatusUnauthorized {
		t.Errorf("after logout: %d, want 401", rec.Code)
	}
	// Idempotent without any cookie.
	if rec := do(t, srv, http.MethodPost, "/api/logout", "", ""); rec.Code != http.StatusNoContent {
		t.Errorf("cookie-less logout: %d, want 204", rec.Code)
	}
}

func TestChangePassword(t *testing.T) {
	srv, _ := newTestServer(t)
	tokenA := login(t, srv)
	tokenB := login(t, srv) // second device

	// Wrong current password.
	rec := do(t, srv, http.MethodPost, "/api/operator/password",
		`{"current_password":"nope","new_password":"longenough"}`, tokenA)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong current: %d, want 401", rec.Code)
	}
	// Too short.
	rec = do(t, srv, http.MethodPost, "/api/operator/password",
		`{"current_password":"secret123","new_password":"short"}`, tokenA)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("short new: %d, want 400", rec.Code)
	}

	rec = do(t, srv, http.MethodPost, "/api/operator/password",
		`{"current_password":"secret123","new_password":"new-password-1"}`, tokenA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("change: %d body %s", rec.Code, rec.Body.String())
	}

	// The other device's session is dead; ours survives.
	if rec := do(t, srv, http.MethodGet, "/api/me", "", tokenB); rec.Code != http.StatusUnauthorized {
		t.Errorf("other session must be invalidated: %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodGet, "/api/me", "", tokenA); rec.Code != http.StatusOK {
		t.Errorf("current session must survive: %d", rec.Code)
	}

	// Old password no longer logs in; new one does.
	if rec := do(t, srv, http.MethodPost, "/api/login", `{"username":"admin","password":"secret123"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("old password still works: %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodPost, "/api/login", `{"username":"admin","password":"new-password-1"}`, ""); rec.Code != http.StatusNoContent {
		t.Errorf("new password rejected: %d", rec.Code)
	}
}

func TestStatusEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.deps.Status.Set("bot", StateNotConfigured, "bot token not set")
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/status", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d", rec.Code)
	}
	got := decodeJSON[statusResponse](t, rec)
	if got.Mode != "test" || got.Subsystems["bot"].State != StateNotConfigured {
		t.Errorf("status payload: %+v", got)
	}
	if got.RestartRequired {
		t.Errorf("fresh boot must not require restart")
	}
}
