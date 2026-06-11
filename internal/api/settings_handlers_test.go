package api

import (
	"net/http"
	"strings"
	"testing"
)

// fullSettingsBody returns a valid PUT body; callers patch fields by
// string surgery only when it keeps the test readable — otherwise
// build a new literal.
const baseSettingsBody = `{
	"bot_username": "mybot",
	"xui_base_url": "https://panel.example.com:54321",
	"xui_username": "padmin",
	"xui_inbound_id": 3,
	"xui_sub_url": "",
	"xui_sub_path": "/sub/",
	"trial_enabled": true,
	"trial_gb": 2,
	"trial_days": 5,
	"trial_once_per_user": true,
	"currency_label": "USDT",
	"payment_window_min": 45,
	"support_contact": "@my_admin",
	"admin_tg_id": 777,
	"bot_token": "123456789:secret-bot-token",
	"xui_password": "panel-secret"
}`

func TestSettings_MaskingRoundTrip(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)

	rec := do(t, srv, http.MethodPut, "/api/settings", baseSettingsBody, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body.String())
	}
	for _, leak := range []string{"secret-bot-token", "panel-secret"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("secret %q leaked into PUT response", leak)
		}
	}

	rec = do(t, srv, http.MethodGet, "/api/settings", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, leak := range []string{"secret-bot-token", "panel-secret"} {
		if strings.Contains(body, leak) {
			t.Fatalf("secret %q leaked into GET response", leak)
		}
	}
	got := decodeJSON[settingsResponse](t, rec)
	if !got.BotTokenSet || got.BotTokenHint != "oken" {
		t.Errorf("token masking wrong: set=%v hint=%q", got.BotTokenSet, got.BotTokenHint)
	}
	if !got.XUIPasswordSet {
		t.Errorf("xui_password_set should be true")
	}
	if got.PaymentWindowMin != 45 || got.XUIInboundID != 3 {
		t.Errorf("plain fields wrong: %+v", got)
	}
	if got.SupportContact != "@my_admin" || got.AdminTgID != 777 {
		t.Errorf("phase-5 fields wrong: %+v", got)
	}
}

func TestSettings_EmptySecretKeepsStored(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)

	if rec := do(t, srv, http.MethodPut, "/api/settings", baseSettingsBody, token); rec.Code != http.StatusOK {
		t.Fatalf("seed PUT: %d", rec.Code)
	}
	// Save again with empty secrets (untouched form).
	body := strings.Replace(baseSettingsBody, `"bot_token": "123456789:secret-bot-token"`, `"bot_token": ""`, 1)
	body = strings.Replace(body, `"xui_password": "panel-secret"`, `"xui_password": ""`, 1)
	if rec := do(t, srv, http.MethodPut, "/api/settings", body, token); rec.Code != http.StatusOK {
		t.Fatalf("second PUT: %d", rec.Code)
	}

	var storedToken, storedPw string
	if err := conn.QueryRow(`SELECT bot_token, xui_password FROM settings WHERE id = 1`).Scan(&storedToken, &storedPw); err != nil {
		t.Fatal(err)
	}
	if storedToken != "123456789:secret-bot-token" || storedPw != "panel-secret" {
		t.Errorf("untouched save wiped secrets: token=%q pw=%q", storedToken, storedPw)
	}
}

func TestSettings_RestartRequiredFlips(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)

	// Live-only changes (trial gb, support contact, admin id) → no
	// restart banner. Boot snapshot was captured from defaults, so keep
	// restart-sensitive fields at their defaults here. The phase-5
	// fields are sent with non-default values ON PURPOSE: this test
	// documents that they are live-read, never restart-gated.
	liveOnly := `{
		"bot_username": "", "xui_base_url": "", "xui_username": "",
		"xui_inbound_id": 0, "xui_sub_url": "", "xui_sub_path": "/user/",
		"trial_enabled": false, "trial_gb": 9, "trial_days": 1, "trial_once_per_user": false,
		"currency_label": "USDT", "payment_window_min": 30,
		"support_contact": "@live_admin", "admin_tg_id": 5,
		"bot_token": "", "xui_password": ""
	}`
	rec := do(t, srv, http.MethodPut, "/api/settings", liveOnly, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT live-only: %d %s", rec.Code, rec.Body.String())
	}
	if decodeJSON[settingsResponse](t, rec).RestartRequired {
		t.Errorf("live-field edit must not require restart")
	}

	// Restart-sensitive change (bot token) → banner on.
	rec = do(t, srv, http.MethodPut, "/api/settings",
		strings.Replace(liveOnly, `"bot_token": ""`, `"bot_token": "12345678:new-token"`, 1), token)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT token: %d", rec.Code)
	}
	if !decodeJSON[settingsResponse](t, rec).RestartRequired {
		t.Errorf("bot token change must require restart")
	}
	// And it sticks on subsequent GETs (banner survives reloads).
	rec = do(t, srv, http.MethodGet, "/api/settings", "", token)
	if !decodeJSON[settingsResponse](t, rec).RestartRequired {
		t.Errorf("restart_required must persist on GET until reboot")
	}
}

func TestSettings_Validation(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)

	bad := []string{
		strings.Replace(baseSettingsBody, `"payment_window_min": 45`, `"payment_window_min": 0`, 1),
		strings.Replace(baseSettingsBody, `"payment_window_min": 45`, `"payment_window_min": 99999`, 1),
		strings.Replace(baseSettingsBody, `"xui_base_url": "https://panel.example.com:54321"`, `"xui_base_url": "not a url"`, 1),
		strings.Replace(baseSettingsBody, `"trial_gb": 2`, `"trial_gb": -1`, 1),
		strings.Replace(baseSettingsBody, `"admin_tg_id": 777`, `"admin_tg_id": -1`, 1),
	}
	for i, body := range bad {
		if rec := do(t, srv, http.MethodPut, "/api/settings", body, token); rec.Code != http.StatusBadRequest {
			t.Errorf("bad body %d: status %d, want 400", i, rec.Code)
		}
	}
}

func TestSettings_RequiresAuth(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodGet, "/api/settings", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated GET settings: %d, want 401", rec.Code)
	}
}
