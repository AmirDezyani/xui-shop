package api

import (
	"context"
	"net/http"
	"time"

	cxui "github.com/dimasmir03/client3xui"

	"github.com/AmirDezyani/xui-seller/internal/xui"
)

// inboundInfo is the dashboard-facing subset of a panel inbound, used
// by the inbound picker.
type inboundInfo struct {
	ID       int    `json:"id"`
	Remark   string `json:"remark"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Enable   bool   `json:"enable"`
}

func inboundInfos(in []cxui.Inbound) []inboundInfo {
	out := make([]inboundInfo, 0, len(in))
	for _, i := range in {
		out = append(out, inboundInfo{
			ID: i.ID, Remark: i.Remark, Port: i.Port, Protocol: i.Protocol, Enable: i.Enable,
		})
	}
	return out
}

type xuiTestRequest struct {
	BaseURL  string `json:"base_url"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type xuiTestResponse struct {
	OK       bool          `json:"ok"`
	Detail   string        `json:"detail,omitempty"`
	Inbounds []inboundInfo `json:"inbounds,omitempty"`
}

// handleTestXUI checks the SUBMITTED 3x-ui connection values (so the
// operator can verify before saving). An empty password falls back to
// the stored one — retesting after a save must not require retyping
// the secret.
func (s *Server) handleTestXUI(w http.ResponseWriter, r *http.Request) {
	var req xuiTestRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.BaseURL == "" || req.Username == "" {
		writeErr(w, http.StatusBadRequest, "base_url and username are required")
		return
	}
	password := req.Password
	if password == "" {
		st, err := s.deps.Settings.Get(r.Context())
		if err != nil || st.XUIPassword == "" {
			writeJSON(w, http.StatusOK, xuiTestResponse{OK: false, Detail: "no password submitted and none stored"})
			return
		}
		password = st.XUIPassword
	}
	s.runXUIProbe(w, r, req.BaseURL, req.Username, password)
}

// handleListInbounds proxies the panel's inbound list using the SAVED
// settings (Settings page reload, Configs revoke pre-check).
func (s *Server) handleListInbounds(w http.ResponseWriter, r *http.Request) {
	st, err := s.deps.Settings.Get(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read settings failed")
		return
	}
	if st.XUIBaseURL == "" || st.XUIUsername == "" || st.XUIPassword == "" {
		writeErr(w, http.StatusConflict, "3x-ui connection is not configured")
		return
	}
	s.runXUIProbe(w, r, st.XUIBaseURL, st.XUIUsername, st.XUIPassword)
}

// runXUIProbe builds a throwaway client, lists inbounds, and writes a
// testResult-style payload. Per-request clients keep the API stateless
// and decoupled from boot order; a login per click is cheap at
// dashboard frequency.
func (s *Server) runXUIProbe(w http.ResponseWriter, r *http.Request, baseURL, username, password string) {
	client, err := s.deps.NewXUI(xui.Config{
		BaseURL:  baseURL,
		Username: username,
		Password: password,
		Timeout:  15 * time.Second,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, xuiTestResponse{OK: false, Detail: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	inbounds, err := client.ListInbounds(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, xuiTestResponse{OK: false, Detail: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, xuiTestResponse{OK: true, Inbounds: inboundInfos(inbounds)})
}
