package api

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// dummyHash is compared against when the username is unknown so login
// timing does not reveal whether an account exists. Generated once.
var (
	dummyHashOnce sync.Once
	dummyHash     []byte
)

func getDummyHash() []byte {
	dummyHashOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("xui-seller-dummy-password"), bcrypt.DefaultCost)
		if err != nil {
			// bcrypt only fails on cost/length misuse — unreachable with
			// constants, but never panic the login path.
			h = []byte("$2a$10$invalidinvalidinvalidinvalidinvalidinvalidinvalidinv")
		}
		dummyHash = h
	})
	return dummyHash
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if ok, retry := s.limiter.allowed(ip); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		writeErr(w, http.StatusTooManyRequests, "too many failed attempts; try again later")
		return
	}

	var req loginRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Username == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "username and password are required")
		return
	}

	op, err := getOperatorByUsername(r.Context(), s.deps.DB, req.Username)
	switch {
	case errors.Is(err, errOperatorNotFound):
		// Burn the same bcrypt cost as a real compare, then fail
		// identically to a wrong password.
		_ = bcrypt.CompareHashAndPassword(getDummyHash(), []byte(req.Password))
		s.limiter.fail(ip)
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	case err != nil:
		slog.Error("login: read operator", "err", err)
		writeErr(w, http.StatusInternalServerError, "login failed")
		return
	}

	if bcrypt.CompareHashAndPassword([]byte(op.PasswordHash), []byte(req.Password)) != nil {
		s.limiter.fail(ip)
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	s.limiter.success(ip)
	token, err := s.sessions.create(r.Context(), op.ID, r.UserAgent(), ip)
	if err != nil {
		slog.Error("login: create session", "err", err)
		writeErr(w, http.StatusInternalServerError, "login failed")
		return
	}
	setSessionCookie(w, r, token, s.deps.SessionTTL)
	w.WriteHeader(http.StatusNoContent)
}

// handleLogout is deliberately unauthenticated: clearing an already
// invalid session must still succeed (idempotent, leaks nothing).
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.sessions.delete(r.Context(), c.Value); err != nil {
			slog.Error("logout: delete session", "err", err)
		}
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	op, err := getOperatorByID(r.Context(), s.deps.DB, operatorIDFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read operator failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"username": op.Username})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.NewPassword) < 8 {
		writeErr(w, http.StatusBadRequest, "new password must be at least 8 characters")
		return
	}
	opID := operatorIDFrom(r.Context())
	op, err := getOperatorByID(r.Context(), s.deps.DB, opID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read operator failed")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(op.PasswordHash), []byte(req.CurrentPassword)) != nil {
		writeErr(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash failed")
		return
	}
	if err := updateOperatorPassword(r.Context(), s.deps.DB, opID, string(newHash)); err != nil {
		slog.Error("change password", "err", err)
		writeErr(w, http.StatusInternalServerError, "update failed")
		return
	}
	// Kill every other session — a stolen cookie dies with the old
	// password. The current session (this token) stays valid.
	if err := s.sessions.deleteOthers(r.Context(), opID, sessionTokenFrom(r.Context())); err != nil {
		slog.Error("change password: invalidate sessions", "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}
