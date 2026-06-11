package api

import (
	"log/slog"
	"net/http"
	"strconv"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	page, perPage, offset := pageParams(r)
	items, total, err := listUsers(r.Context(), s.deps.DB, r.URL.Query().Get("q"), perPage, offset)
	if err != nil {
		slog.Error("list users", "err", err)
		writeErr(w, http.StatusInternalServerError, "list users failed")
		return
	}
	if items == nil {
		items = []userItem{}
	}
	writeJSON(w, http.StatusOK, pageEnvelope{Items: items, Total: total, Page: page, PerPage: perPage})
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	page, perPage, offset := pageParams(r)
	q := r.URL.Query()
	f := orderFilter{
		Status:    q.Get("status"),
		NetworkID: int64(atoiDefault(q.Get("network_id"), 0)),
		UserID:    int64(atoiDefault(q.Get("user_id"), 0)),
	}
	items, total, err := listOrders(r.Context(), s.deps.DB, f, perPage, offset)
	if err != nil {
		slog.Error("list orders", "err", err)
		writeErr(w, http.StatusInternalServerError, "list orders failed")
		return
	}
	if items == nil {
		items = []orderItem{}
	}
	writeJSON(w, http.StatusOK, pageEnvelope{Items: items, Total: total, Page: page, PerPage: perPage})
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	page, perPage, offset := pageParams(r)
	networkID, _ := strconv.ParseInt(r.URL.Query().Get("network_id"), 10, 64)
	items, total, err := listTransactions(r.Context(), s.deps.DB, networkID, perPage, offset)
	if err != nil {
		slog.Error("list transactions", "err", err)
		writeErr(w, http.StatusInternalServerError, "list transactions failed")
		return
	}
	if items == nil {
		items = []txItem{}
	}
	writeJSON(w, http.StatusOK, pageEnvelope{Items: items, Total: total, Page: page, PerPage: perPage})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := readStats(r.Context(), s.deps.DB)
	if err != nil {
		slog.Error("read stats", "err", err)
		writeErr(w, http.StatusInternalServerError, "read stats failed")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
