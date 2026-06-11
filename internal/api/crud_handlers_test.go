package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	// Register TRC20 in this test binary so /api/network-codes and the
	// per-row Test button exercise the real registry path.
	_ "github.com/AmirDezyani/xui-seller/internal/chains/tron"
)

func TestPlans_CRUDOverHTTP(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)

	rec := do(t, srv, http.MethodPost, "/api/plans",
		`{"name":"1m/50GB","days":30,"gb":50,"device_limit":2,"price_micro_usdt":2500000,"sort_order":1,"enabled":true}`, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	created := decodeJSON[planPayload](t, rec)
	if created.ID == 0 || created.PriceMicroUSDT != 2_500_000 {
		t.Fatalf("created: %+v", created)
	}

	// Validation.
	if rec := do(t, srv, http.MethodPost, "/api/plans",
		`{"name":"","days":1,"gb":1,"device_limit":1,"price_micro_usdt":1,"sort_order":0,"enabled":true}`, token); rec.Code != http.StatusBadRequest {
		t.Errorf("empty name: %d, want 400", rec.Code)
	}

	rec = do(t, srv, http.MethodPut, fmt.Sprintf("/api/plans/%d", created.ID),
		`{"name":"1m/80GB","days":30,"gb":80,"device_limit":2,"price_micro_usdt":3000000,"sort_order":1,"enabled":false}`, token)
	if rec.Code != http.StatusOK || decodeJSON[planPayload](t, rec).GB != 80 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, srv, http.MethodGet, "/api/plans", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	if list := decodeJSON[[]planPayload](t, rec); len(list) != 1 || list[0].Enabled {
		t.Errorf("list should include the disabled plan: %+v", list)
	}

	// In-use delete → 409.
	if _, err := conn.Exec(`INSERT INTO users (tg_id) VALUES (5)`); err != nil {
		t.Fatal(err)
	}
	var netID int64
	_ = conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&netID)
	if _, err := conn.Exec(`
		INSERT INTO orders (user_id, plan_id, network_id, status, price_micro_usdt, expected_micro_usdt, pay_to_address, expires_at)
		VALUES (1, ?, ?, 'expired', 1, 2, 'TW', CURRENT_TIMESTAMP)`, created.ID, netID); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, srv, http.MethodDelete, fmt.Sprintf("/api/plans/%d", created.ID), "", token); rec.Code != http.StatusConflict {
		t.Errorf("in-use delete: %d, want 409", rec.Code)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/plans/9999", "", token); rec.Code != http.StatusNotFound {
		t.Errorf("missing delete: %d, want 404", rec.Code)
	}
}

func TestNetworks_CRUDMaskingAndReconcileNudge(t *testing.T) {
	srv, _ := newTestServer(t)
	var nudges atomic.Int64
	srv.deps.Reconcile = func() { nudges.Add(1) }
	token := login(t, srv)

	// Code TESTNET, not a real chain: TRC20 and BEP20 are both seeded by
	// migrations now, so fixtures must use a non-seeded code.
	rec := do(t, srv, http.MethodPost, "/api/networks", `{
		"code":"TESTNET","display_name":"USDT (BSC)","asset":"USDT",
		"wallet_address":"0xabc","contract_address":"0x55d3","decimals":18,
		"required_confs":15,"rpc_url":"https://bsc.example","poll_seconds":30,
		"enabled":false,"sort_order":2,"api_key":"super-secret-key"}`, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "super-secret-key") {
		t.Fatal("api_key leaked into response")
	}
	created := decodeJSON[networkResponse](t, rec)
	if !created.APIKeySet || created.APIKeyHint != "-key" {
		t.Errorf("api key masking: %+v", created)
	}
	if nudges.Load() != 1 {
		t.Errorf("create must nudge reconcile, got %d", nudges.Load())
	}

	// Duplicate code.
	if rec := do(t, srv, http.MethodPost, "/api/networks", `{
		"code":"TESTNET","display_name":"dup","contract_address":"0x1","decimals":18,
		"required_confs":1,"poll_seconds":20,"enabled":false,"sort_order":0,
		"asset":"USDT","wallet_address":"","rpc_url":"","api_key":""}`, token); rec.Code != http.StatusConflict {
		t.Errorf("duplicate code: %d, want 409", rec.Code)
	}

	// Update without api_key keeps the stored secret.
	rec = do(t, srv, http.MethodPut, fmt.Sprintf("/api/networks/%d", created.ID), `{
		"code":"","display_name":"USDT (BSC v2)","asset":"USDT",
		"wallet_address":"0xdef","contract_address":"0x55d3","decimals":18,
		"required_confs":20,"rpc_url":"https://bsc2.example","poll_seconds":25,
		"enabled":true,"sort_order":3,"api_key":""}`, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	updated := decodeJSON[networkResponse](t, rec)
	if !updated.APIKeySet || updated.WalletAddress != "0xdef" {
		t.Errorf("update lost key or fields: %+v", updated)
	}
	if nudges.Load() != 2 {
		t.Errorf("update must nudge reconcile, got %d", nudges.Load())
	}

	// List masks every row.
	rec = do(t, srv, http.MethodGet, "/api/networks", "", token)
	if strings.Contains(rec.Body.String(), "super-secret-key") {
		t.Fatal("api_key leaked into list")
	}
	if list := decodeJSON[[]networkResponse](t, rec); len(list) != 3 { // TRC20 seed + BEP20 seed + created TESTNET
		t.Errorf("want 3 networks, got %d", len(list))
	}

	if rec := do(t, srv, http.MethodDelete, fmt.Sprintf("/api/networks/%d", created.ID), "", token); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d", rec.Code)
	}
	if nudges.Load() != 3 {
		t.Errorf("delete must nudge reconcile, got %d", nudges.Load())
	}
}

func TestNetworkCodes_ListsRegistered(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv)
	rec := do(t, srv, http.MethodGet, "/api/network-codes", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("codes: %d", rec.Code)
	}
	got := decodeJSON[map[string][]string](t, rec)
	found := false
	for _, c := range got["codes"] {
		if c == "TRC20" {
			found = true
		}
	}
	if !found {
		t.Errorf("TRC20 missing from codes: %v", got)
	}
}

func TestTestNetwork_ValidatesThroughRegistry(t *testing.T) {
	srv, conn := newTestServer(t)
	token := login(t, srv)

	// Fake TronGrid: any GET returns an empty confirmed-transfer list.
	grid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[],"success":true}`))
	}))
	defer grid.Close()

	var netID int64
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&netID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='TWalletXXX', api_key='k', rpc_url=? WHERE id=?`, grid.URL, netID); err != nil {
		t.Fatal(err)
	}

	rec := do(t, srv, http.MethodPost, fmt.Sprintf("/api/test/network/%d", netID), `{}`, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[testResult](t, rec); !got.OK {
		t.Errorf("expected ok=true, got %+v", got)
	}

	// Missing wallet → chain constructor refuses → ok:false, still 200.
	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='' WHERE id=?`, netID); err != nil {
		t.Fatal(err)
	}
	rec = do(t, srv, http.MethodPost, fmt.Sprintf("/api/test/network/%d", netID), `{}`, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("test (bad cfg): %d", rec.Code)
	}
	if got := decodeJSON[testResult](t, rec); got.OK || got.Detail == "" {
		t.Errorf("expected ok=false with detail, got %+v", got)
	}

	// Unregistered code → ok:false with a "not built in" detail.
	res, err := conn.Exec(`INSERT INTO payment_networks (code, display_name, asset, wallet_address, contract_address, decimals, required_confs, poll_seconds, enabled, sort_order) VALUES ('GHOST','Ghost','USDT','w','c',6,1,20,0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	ghostID, _ := res.LastInsertId()
	rec = do(t, srv, http.MethodPost, fmt.Sprintf("/api/test/network/%d", ghostID), `{}`, token)
	if got := decodeJSON[testResult](t, rec); got.OK || !strings.Contains(got.Detail, "not built into") {
		t.Errorf("unregistered code: %+v", got)
	}
}
