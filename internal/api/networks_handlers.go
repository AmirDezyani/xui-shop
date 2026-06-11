package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

type networkResponse struct {
	ID              int64  `json:"id"`
	Code            string `json:"code"`
	DisplayName     string `json:"display_name"`
	Asset           string `json:"asset"`
	WalletAddress   string `json:"wallet_address"`
	ContractAddress string `json:"contract_address"`
	Decimals        int    `json:"decimals"`
	RequiredConfs   int    `json:"required_confs"`
	RPCURL          string `json:"rpc_url"`
	PollSeconds     int    `json:"poll_seconds"`
	Enabled         bool   `json:"enabled"`
	SortOrder       int    `json:"sort_order"`
	APIKeySet       bool   `json:"api_key_set"`
	APIKeyHint      string `json:"api_key_hint"`
}

func networkFromStore(n *settings.PaymentNetwork) networkResponse {
	return networkResponse{
		ID: n.ID, Code: n.Code, DisplayName: n.DisplayName, Asset: n.Asset,
		WalletAddress: n.WalletAddress, ContractAddress: n.ContractAddress,
		Decimals: n.Decimals, RequiredConfs: n.RequiredConfs, RPCURL: n.RPCURL,
		PollSeconds: n.PollSeconds, Enabled: n.Enabled, SortOrder: n.SortOrder,
		APIKeySet: n.APIKey != "", APIKeyHint: lastFour(n.APIKey),
	}
}

// networkUpsertRequest covers POST (code required) and PUT (code
// ignored — the registry key is immutable once watchers exist).
// api_key: non-empty sets, empty keeps (POST writes as-is).
type networkUpsertRequest struct {
	Code            string `json:"code"`
	DisplayName     string `json:"display_name"`
	Asset           string `json:"asset"`
	WalletAddress   string `json:"wallet_address"`
	ContractAddress string `json:"contract_address"`
	Decimals        int    `json:"decimals"`
	RequiredConfs   int    `json:"required_confs"`
	RPCURL          string `json:"rpc_url"`
	PollSeconds     int    `json:"poll_seconds"`
	Enabled         bool   `json:"enabled"`
	SortOrder       int    `json:"sort_order"`
	APIKey          string `json:"api_key"`
}

func (r *networkUpsertRequest) validate(requireCode bool) string {
	switch {
	case requireCode && r.Code == "":
		return "code is required"
	case r.DisplayName == "":
		return "display_name is required"
	case r.ContractAddress == "":
		return "contract_address is required"
	case r.Decimals <= 0:
		return "decimals must be > 0"
	case r.RequiredConfs < 1:
		return "required_confs must be >= 1"
	case r.PollSeconds < 5:
		return "poll_seconds must be >= 5"
	}
	return ""
}

func (r *networkUpsertRequest) toInput(setKeyAlways bool) settings.NetworkInput {
	asset := r.Asset
	if asset == "" {
		asset = "USDT"
	}
	return settings.NetworkInput{
		Code: r.Code, DisplayName: r.DisplayName, Asset: asset,
		WalletAddress: r.WalletAddress, ContractAddress: r.ContractAddress,
		Decimals: r.Decimals, RequiredConfs: r.RequiredConfs, RPCURL: r.RPCURL,
		PollSeconds: r.PollSeconds, Enabled: r.Enabled, SortOrder: r.SortOrder,
		APIKey: r.APIKey, SetAPIKey: setKeyAlways || r.APIKey != "",
	}
}

// nudgeReconcile pokes the watcher supervisor (same process only) so
// network edits take effect without waiting a full interval.
func (s *Server) nudgeReconcile() {
	if s.deps.Reconcile != nil {
		s.deps.Reconcile()
	}
}

func (s *Server) handleListNetworks(w http.ResponseWriter, r *http.Request) {
	nets, err := s.deps.Settings.ListAllNetworks(r.Context())
	if err != nil {
		slog.Error("list networks", "err", err)
		writeErr(w, http.StatusInternalServerError, "list networks failed")
		return
	}
	out := make([]networkResponse, 0, len(nets))
	for i := range nets {
		out = append(out, networkFromStore(&nets[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateNetwork(w http.ResponseWriter, r *http.Request) {
	var req networkUpsertRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.validate(true); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	n, err := s.deps.Settings.CreateNetwork(r.Context(), req.toInput(true))
	switch {
	case errors.Is(err, settings.ErrDuplicateCode):
		writeErr(w, http.StatusConflict, "a network with this code already exists")
		return
	case err != nil:
		slog.Error("create network", "err", err)
		writeErr(w, http.StatusInternalServerError, "create network failed")
		return
	}
	s.nudgeReconcile()
	writeJSON(w, http.StatusCreated, networkFromStore(n))
}

func (s *Server) handleUpdateNetwork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req networkUpsertRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.validate(false); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	n, err := s.deps.Settings.UpdateNetwork(r.Context(), id, req.toInput(false))
	switch {
	case errors.Is(err, settings.ErrNotFound):
		writeErr(w, http.StatusNotFound, "network not found")
		return
	case err != nil:
		slog.Error("update network", "err", err)
		writeErr(w, http.StatusInternalServerError, "update network failed")
		return
	}
	s.nudgeReconcile()
	writeJSON(w, http.StatusOK, networkFromStore(n))
}

func (s *Server) handleDeleteNetwork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	switch err := s.deps.Settings.DeleteNetwork(r.Context(), id); {
	case errors.Is(err, settings.ErrInUse):
		writeErr(w, http.StatusConflict, "network has orders or transactions; disable it instead of deleting")
	case errors.Is(err, settings.ErrNotFound):
		writeErr(w, http.StatusNotFound, "network not found")
	case err != nil:
		slog.Error("delete network", "err", err)
		writeErr(w, http.StatusInternalServerError, "delete network failed")
	default:
		s.nudgeReconcile()
		w.WriteHeader(http.StatusNoContent)
	}
}

// testResult is shared by the network and 3x-ui Test buttons: HTTP 200
// either way; ok tells the SPA whether the config works.
type testResult struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// handleTestNetwork validates the SAVED row's wallet/contract/rpc/key
// through the chain's own ValidateConfig (dashboard "Test" button).
// Chain-specific knowledge stays behind the registry — this package
// never imports internal/chains/tron.
func (s *Server) handleTestNetwork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	n, err := s.deps.Settings.GetNetwork(r.Context(), id)
	if errors.Is(err, settings.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "network not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read network failed")
		return
	}

	cfg := chains.NetworkConfig{
		Code:            n.Code,
		WalletAddress:   n.WalletAddress,
		ContractAddress: n.ContractAddress,
		RPCURL:          n.RPCURL,
		APIKey:          n.APIKey,
		Decimals:        n.Decimals,
		RequiredConfs:   n.RequiredConfs,
		PollSeconds:     n.PollSeconds,
	}
	cw, err := chains.New(n.Code, cfg)
	if err != nil {
		if errors.Is(err, chains.ErrUnknownCode) {
			writeJSON(w, http.StatusOK, testResult{OK: false, Detail: "network code is not built into this binary"})
			return
		}
		writeJSON(w, http.StatusOK, testResult{OK: false, Detail: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := cw.ValidateConfig(ctx, cfg); err != nil {
		writeJSON(w, http.StatusOK, testResult{OK: false, Detail: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, testResult{OK: true})
}

func (s *Server) handleNetworkCodes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string][]string{"codes": chains.RegisteredCodes()})
}
