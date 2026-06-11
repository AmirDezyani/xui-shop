package api

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/xui"
)

func (s *Server) handleListConfigs(w http.ResponseWriter, r *http.Request) {
	page, perPage, offset := pageParams(r)
	q := r.URL.Query()
	f := configFilter{
		UserID: int64(atoiDefault(q.Get("user_id"), 0)),
		Kind:   q.Get("kind"),
	}
	items, total, err := listConfigs(r.Context(), s.deps.DB, f, perPage, offset)
	if err != nil {
		slog.Error("list configs", "err", err)
		writeErr(w, http.StatusInternalServerError, "list configs failed")
		return
	}
	if items == nil {
		items = []configItem{}
	}
	writeJSON(w, http.StatusOK, pageEnvelope{Items: items, Total: total, Page: page, PerPage: perPage})
}

// handleRevokeConfig soft-revokes: delete the client on the panel,
// then stamp revoked_at — the row stays for history/stats. A panel
// that no longer knows the client counts as success; any other panel
// failure leaves the row untouched (502, operator retries).
func (s *Server) handleRevokeConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	var uuid string
	var revokedAt sql.NullTime
	err := s.deps.DB.QueryRowContext(r.Context(),
		`SELECT xui_uuid, revoked_at FROM configs WHERE id = ?`, id,
	).Scan(&uuid, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "config not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read config failed")
		return
	}
	if revokedAt.Valid {
		w.WriteHeader(http.StatusNoContent) // already revoked — idempotent
		return
	}

	st, err := s.deps.Settings.Get(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read settings failed")
		return
	}
	if st.XUIBaseURL == "" || st.XUIUsername == "" || st.XUIPassword == "" || st.XUIInboundID == 0 {
		writeErr(w, http.StatusConflict, "3x-ui connection is not configured")
		return
	}

	client, err := s.deps.NewXUI(xui.Config{
		BaseURL:  st.XUIBaseURL,
		Username: st.XUIUsername,
		Password: st.XUIPassword,
		Timeout:  15 * time.Second,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, "build 3x-ui client: "+err.Error())
		return
	}
	if err := client.DeleteClient(r.Context(), uint(st.XUIInboundID), uuid); err != nil {
		// "no longer on the panel" is the goal state, not a failure.
		if !strings.Contains(strings.ToLower(err.Error()), "not found") {
			slog.Error("revoke: panel delete", "config_id", id, "err", err)
			writeErr(w, http.StatusBadGateway, "panel delete failed: "+err.Error())
			return
		}
	}

	if _, err := s.deps.DB.ExecContext(r.Context(),
		`UPDATE configs SET revoked_at = CURRENT_TIMESTAMP WHERE id = ? AND revoked_at IS NULL`, id); err != nil {
		slog.Error("revoke: mark revoked", "config_id", id, "err", err)
		writeErr(w, http.StatusInternalServerError, "mark revoked failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "revoked": true})
}
