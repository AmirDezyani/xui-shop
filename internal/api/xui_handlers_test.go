package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakePanel mimics the 3x-ui endpoints client3xui talks to: form login
// issuing the "3x-ui" session cookie, the inbound list, and delClient.
// deleteStatus lets revoke tests force a panel failure.
type fakePanel struct {
	srv          *httptest.Server
	password     string
	deleteStatus int // 0 → success JSON; else that HTTP status
	deleted      []string
}

func newFakePanel(t *testing.T, password string) *fakePanel {
	t.Helper()
	p := &fakePanel{password: password}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostFormValue("password") != p.password {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "msg": "bad credentials"})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "3x-ui", Value: "sess", Expires: time.Now().Add(48 * time.Hour)})
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	})
	mux.HandleFunc("GET /panel/api/inbounds/list", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"success":true,"msg":"","obj":[
			{"id":1,"remark":"main-vless","port":443,"protocol":"vless","enable":true},
			{"id":2,"remark":"backup","port":8443,"protocol":"vless","enable":false}
		]}`)
	})
	mux.HandleFunc("POST /panel/api/inbounds/{id}/delClient/{uuid}", func(w http.ResponseWriter, r *http.Request) {
		if p.deleteStatus != 0 {
			w.WriteHeader(p.deleteStatus)
			return
		}
		p.deleted = append(p.deleted, r.PathValue("uuid"))
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func TestTestXUI_SubmittedCreds(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)
	panel := newFakePanel(t, "panel-pw")

	rec := do(t, srv, http.MethodPost, "/api/test/xui",
		`{"base_url":"`+panel.srv.URL+`","username":"padmin","password":"panel-pw"}`, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	got := decodeJSON[xuiTestResponse](t, rec)
	if !got.OK || len(got.Inbounds) != 2 || got.Inbounds[0].ID != 1 || got.Inbounds[0].Remark != "main-vless" {
		t.Errorf("response: %+v", got)
	}

	// Bad password → ok:false with the panel's message, still HTTP 200.
	rec = do(t, srv, http.MethodPost, "/api/test/xui",
		`{"base_url":"`+panel.srv.URL+`","username":"padmin","password":"wrong"}`, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("bad creds: %d", rec.Code)
	}
	if got := decodeJSON[xuiTestResponse](t, rec); got.OK || got.Detail == "" {
		t.Errorf("bad creds should be ok:false with detail: %+v", got)
	}
}

func TestTestXUI_EmptyPasswordUsesStored(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)
	panel := newFakePanel(t, "stored-pw")

	if _, err := conn.Exec(`UPDATE settings SET xui_password='stored-pw' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	rec := do(t, srv, http.MethodPost, "/api/test/xui",
		`{"base_url":"`+panel.srv.URL+`","username":"padmin","password":""}`, token)
	if got := decodeJSON[xuiTestResponse](t, rec); !got.OK {
		t.Errorf("stored-password fallback failed: %+v", got)
	}

	// No stored password either → ok:false, clear detail.
	if _, err := conn.Exec(`UPDATE settings SET xui_password=NULL WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	rec = do(t, srv, http.MethodPost, "/api/test/xui",
		`{"base_url":"`+panel.srv.URL+`","username":"padmin","password":""}`, token)
	if got := decodeJSON[xuiTestResponse](t, rec); got.OK || got.Detail == "" {
		t.Errorf("no password anywhere should fail cleanly: %+v", got)
	}
}

func TestListInbounds_FromSavedSettings(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)

	// Unconfigured → 409.
	if rec := do(t, srv, http.MethodGet, "/api/inbounds", "", token); rec.Code != http.StatusConflict {
		t.Errorf("unconfigured: %d, want 409", rec.Code)
	}

	panel := newFakePanel(t, "pw")
	if _, err := conn.Exec(`UPDATE settings SET xui_base_url=?, xui_username='padmin', xui_password='pw' WHERE id=1`, panel.srv.URL); err != nil {
		t.Fatal(err)
	}
	rec := do(t, srv, http.MethodGet, "/api/inbounds", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("inbounds: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[xuiTestResponse](t, rec); !got.OK || len(got.Inbounds) != 2 {
		t.Errorf("inbounds: %+v", got)
	}
}

func TestRevokeConfig(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)
	panel := newFakePanel(t, "pw")

	if _, err := conn.Exec(`UPDATE settings SET xui_base_url=?, xui_username='padmin', xui_password='pw', xui_inbound_id=1 WHERE id=1`, panel.srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO users (tg_id) VALUES (10)`); err != nil {
		t.Fatal(err)
	}
	res, err := conn.Exec(`
		INSERT INTO configs (user_id, order_id, kind, xui_email, xui_uuid, sub_id, vless_link, expiry_time, total_gb)
		VALUES (1, NULL, 'trial', 'tg10_ab', 'uuid-1', 'sub-1', 'vless://x', 0, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	cfgID, _ := res.LastInsertId()

	// Panel failure → 502, row untouched.
	panel.deleteStatus = http.StatusInternalServerError
	rec := do(t, srv, http.MethodDelete, fmt.Sprintf("/api/configs/%d", cfgID), "", token)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("panel down: %d, want 502", rec.Code)
	}
	var revoked any
	_ = conn.QueryRow(`SELECT revoked_at FROM configs WHERE id=?`, cfgID).Scan(&revoked)
	if revoked != nil {
		t.Fatal("revoked_at must stay NULL after a failed panel delete")
	}

	// Healthy panel → revoke succeeds.
	panel.deleteStatus = 0
	rec = do(t, srv, http.MethodDelete, fmt.Sprintf("/api/configs/%d", cfgID), "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	if len(panel.deleted) != 1 || panel.deleted[0] != "uuid-1" {
		t.Errorf("panel delete calls: %v", panel.deleted)
	}
	_ = conn.QueryRow(`SELECT revoked_at FROM configs WHERE id=?`, cfgID).Scan(&revoked)
	if revoked == nil {
		t.Fatal("revoked_at not set")
	}

	// Idempotent second revoke → 204, no extra panel call.
	rec = do(t, srv, http.MethodDelete, fmt.Sprintf("/api/configs/%d", cfgID), "", token)
	if rec.Code != http.StatusNoContent {
		t.Errorf("second revoke: %d, want 204", rec.Code)
	}
	if len(panel.deleted) != 1 {
		t.Errorf("second revoke must not hit the panel again: %v", panel.deleted)
	}

	if rec := do(t, srv, http.MethodDelete, "/api/configs/9999", "", token); rec.Code != http.StatusNotFound {
		t.Errorf("missing config: %d, want 404", rec.Code)
	}
}
