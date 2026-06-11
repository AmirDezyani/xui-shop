package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// ctxKey namespaces context values set by middleware.
type ctxKey int

const (
	ctxOperatorID ctxKey = iota
	ctxSessionToken
)

// operatorIDFrom returns the authenticated operator id stored by
// requireAuth. Zero means unauthenticated (only possible on routes
// that skip the middleware).
func operatorIDFrom(ctx context.Context) int64 {
	id, _ := ctx.Value(ctxOperatorID).(int64)
	return id
}

func sessionTokenFrom(ctx context.Context) string {
	t, _ := ctx.Value(ctxSessionToken).(string)
	return t
}

// requireAuth gates a handler behind a valid session cookie. The
// operator id and raw token ride the request context for /api/me and
// the password-change handler.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			writeErr(w, http.StatusUnauthorized, "not logged in")
			return
		}
		opID, ok, err := s.sessions.lookup(r.Context(), c.Value)
		if err != nil {
			slog.Error("session lookup", "err", err)
			writeErr(w, http.StatusInternalServerError, "session lookup failed")
			return
		}
		if !ok {
			writeErr(w, http.StatusUnauthorized, "session expired")
			return
		}
		ctx := context.WithValue(r.Context(), ctxOperatorID, opID)
		ctx = context.WithValue(ctx, ctxSessionToken, c.Value)
		next(w, r.WithContext(ctx))
	}
}

// statusRecorder captures the response code for the request log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// logRequests logs every API call (method, path, status, duration).
// Query strings are deliberately omitted — they could carry secrets.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		slog.Debug("http",
			"method", r.Method, "path", r.URL.Path,
			"status", rec.status, "dur_ms", time.Since(start).Milliseconds())
	})
}
