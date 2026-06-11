package api

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/AmirDezyani/xui-seller/internal/settings"
)

// settingsResponse is the GET /api/settings shape. Secrets never
// appear — only *_set flags and a last-4 hint for the bot token.
type settingsResponse struct {
	BotUsername      string `json:"bot_username"`
	XUIBaseURL       string `json:"xui_base_url"`
	XUIUsername      string `json:"xui_username"`
	XUIInboundID     int    `json:"xui_inbound_id"`
	XUISubURL        string `json:"xui_sub_url"`
	XUISubPath       string `json:"xui_sub_path"`
	TrialEnabled     bool   `json:"trial_enabled"`
	TrialGB          int    `json:"trial_gb"`
	TrialDays        int    `json:"trial_days"`
	TrialOncePerUser bool   `json:"trial_once_per_user"`
	CurrencyLabel    string `json:"currency_label"`
	PaymentWindowMin int    `json:"payment_window_min"`
	SupportContact   string `json:"support_contact"`
	AdminTgID        int64  `json:"admin_tg_id"`

	BotTokenSet     bool   `json:"bot_token_set"`
	BotTokenHint    string `json:"bot_token_hint"`
	XUIPasswordSet  bool   `json:"xui_password_set"`
	RestartRequired bool   `json:"restart_required"`
}

// settingsUpdateRequest is the PUT body. Secret fields follow the
// "non-empty sets, empty/absent keeps" contract — an untouched form
// must never wipe a stored secret.
type settingsUpdateRequest struct {
	BotUsername      string `json:"bot_username"`
	XUIBaseURL       string `json:"xui_base_url"`
	XUIUsername      string `json:"xui_username"`
	XUIInboundID     int    `json:"xui_inbound_id"`
	XUISubURL        string `json:"xui_sub_url"`
	XUISubPath       string `json:"xui_sub_path"`
	TrialEnabled     bool   `json:"trial_enabled"`
	TrialGB          int    `json:"trial_gb"`
	TrialDays        int    `json:"trial_days"`
	TrialOncePerUser bool   `json:"trial_once_per_user"`
	CurrencyLabel    string `json:"currency_label"`
	PaymentWindowMin int    `json:"payment_window_min"`
	SupportContact   string `json:"support_contact"`
	AdminTgID        int64  `json:"admin_tg_id"`

	BotToken    string `json:"bot_token"`
	XUIPassword string `json:"xui_password"`
}

func lastFour(s string) string {
	if len(s) < 8 {
		return ""
	}
	return s[len(s)-4:]
}

func (s *Server) settingsResponseFrom(r *http.Request, st *settings.Settings) settingsResponse {
	return settingsResponse{
		BotUsername:      st.BotUsername,
		XUIBaseURL:       st.XUIBaseURL,
		XUIUsername:      st.XUIUsername,
		XUIInboundID:     st.XUIInboundID,
		XUISubURL:        st.XUISubURL,
		XUISubPath:       st.XUISubPath,
		TrialEnabled:     st.TrialEnabled,
		TrialGB:          st.TrialGB,
		TrialDays:        st.TrialDays,
		TrialOncePerUser: st.TrialOncePerUser,
		CurrencyLabel:    st.CurrencyLabel,
		PaymentWindowMin: st.PaymentWindowMin,
		SupportContact:   st.SupportContact,
		AdminTgID:        st.AdminTgID,
		BotTokenSet:      st.BotToken != "",
		BotTokenHint:     lastFour(st.BotToken),
		XUIPasswordSet:   st.XUIPassword != "",
		RestartRequired:  s.restartRequired(r.Context()),
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.deps.Settings.Get(r.Context())
	if err != nil {
		slog.Error("get settings", "err", err)
		writeErr(w, http.StatusInternalServerError, "read settings failed")
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponseFrom(r, st))
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsUpdateRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := validateSettings(&req); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}

	err := s.deps.Settings.UpdateSettings(r.Context(), settings.UpdateSettingsInput{
		BotUsername:      req.BotUsername,
		XUIBaseURL:       req.XUIBaseURL,
		XUIUsername:      req.XUIUsername,
		XUIInboundID:     req.XUIInboundID,
		XUISubURL:        req.XUISubURL,
		XUISubPath:       req.XUISubPath,
		TrialEnabled:     req.TrialEnabled,
		TrialGB:          req.TrialGB,
		TrialDays:        req.TrialDays,
		TrialOncePerUser: req.TrialOncePerUser,
		CurrencyLabel:    req.CurrencyLabel,
		PaymentWindowMin: req.PaymentWindowMin,
		SupportContact:   req.SupportContact,
		AdminTgID:        req.AdminTgID,
		BotToken:         req.BotToken,
		SetBotToken:      req.BotToken != "",
		XUIPassword:      req.XUIPassword,
		SetXUIPassword:   req.XUIPassword != "",
	})
	if err != nil {
		slog.Error("update settings", "err", err)
		writeErr(w, http.StatusInternalServerError, "update settings failed")
		return
	}

	st, err := s.deps.Settings.Get(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read settings failed")
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponseFrom(r, st))
}

// validateSettings returns an error message or "".
func validateSettings(req *settingsUpdateRequest) string {
	if req.PaymentWindowMin < 1 || req.PaymentWindowMin > 1440 {
		return "payment_window_min must be between 1 and 1440"
	}
	if req.TrialGB < 0 || req.TrialDays < 0 || req.XUIInboundID < 0 {
		return "trial_gb, trial_days and xui_inbound_id must be >= 0"
	}
	if req.CurrencyLabel == "" {
		return "currency_label is required"
	}
	if req.AdminTgID < 0 {
		return "admin_tg_id must be >= 0"
	}
	if len(req.SupportContact) > 256 {
		return "support_contact must be at most 256 characters"
	}
	for name, raw := range map[string]string{"xui_base_url": req.XUIBaseURL, "xui_sub_url": req.XUISubURL} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return name + " must be a valid http(s) URL"
		}
	}
	return ""
}
