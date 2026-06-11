package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"
)

// sessionCookie is the cookie name carrying the raw session token.
const sessionCookie = "xs_session"

// sessionStore manages the server-side session rows. The cookie holds
// the raw random token; the DB stores only hex(SHA-256(token)) in
// sessions.id, so a leaked database yields no usable cookies.
type sessionStore struct {
	db  *sql.DB
	ttl time.Duration
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// create mints a session for operatorID and returns the raw token to
// put in the cookie.
func (s *sessionStore) create(ctx context.Context, operatorID int64, userAgent, ip string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	expires := time.Now().Add(s.ttl).UTC()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, operator_id, expires_at, user_agent, ip)
		VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), operatorID, expires, userAgent, ip); err != nil {
		return "", fmt.Errorf("insert session: %w", err)
	}
	return token, nil
}

// lookup resolves a raw token to its operator. Expiry is checked in Go
// (not SQL) so timestamp formatting can never bite; expired rows are
// reaped by the cleanup loop. The TTL slides: when less than half the
// window remains, the expiry is pushed out again — an active operator
// stays logged in, an abandoned session still dies within ttl.
func (s *sessionStore) lookup(ctx context.Context, token string) (operatorID int64, ok bool, err error) {
	var expires time.Time
	err = s.db.QueryRowContext(ctx,
		`SELECT operator_id, expires_at FROM sessions WHERE id = ?`,
		hashToken(token),
	).Scan(&operatorID, &expires)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("lookup session: %w", err)
	}
	now := time.Now()
	if !expires.After(now) {
		return 0, false, nil
	}
	if expires.Sub(now) < s.ttl/2 {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE sessions SET expires_at = ? WHERE id = ?`,
			now.Add(s.ttl).UTC(), hashToken(token)); err != nil {
			// Refresh failure is not fatal — the session is still valid.
			return operatorID, true, nil
		}
	}
	return operatorID, true, nil
}

// delete removes one session (logout).
func (s *sessionStore) delete(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, hashToken(token))
	return err
}

// deleteOthers removes every session of the operator EXCEPT the given
// token. Called after a password change.
func (s *sessionStore) deleteOthers(ctx context.Context, operatorID int64, keepToken string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE operator_id = ? AND id <> ?`,
		operatorID, hashToken(keepToken))
	return err
}

// deleteExpired reaps stale rows. Run periodically by the server.
func (s *sessionStore) deleteExpired(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// secureCookie reports whether the Secure flag should be set: direct
// TLS or behind a TLS-terminating proxy. Plain-HTTP LAN installs (and
// the Vite dev proxy) keep working without it; HTTPS deployments get
// it automatically.
func secureCookie(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   secureCookie(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secureCookie(r),
		SameSite: http.SameSiteLaxMode,
	})
}
