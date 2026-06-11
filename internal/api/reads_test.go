package api

import (
	"database/sql"
	"net/http"
	"testing"
)

// seedReadFixtures populates users/plans/orders/configs/seen_tx with a
// known shape:
//
//	users:   alice (tg 100, trial claimed), bob (tg 200)
//	plan:    "1m" @ 2.5 USDT
//	orders:  #1 alice provisioned (paid now, tx tx-a), #2 bob pending
//	configs: paid (alice, order 1), trial (alice, revoked)
//	seen_tx: tx-a (matched), tx-stray (unmatched)
func seedReadFixtures(t *testing.T, conn *sql.DB) (networkID int64) {
	t.Helper()
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	mustExec(`INSERT INTO users (tg_id, tg_username, language, trial_claimed) VALUES (100, 'alice', 'fa', 1)`)
	mustExec(`INSERT INTO users (tg_id, tg_username, language, trial_claimed) VALUES (200, 'bob', 'en', 0)`)
	mustExec(`INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt) VALUES ('1m', 30, 50, 1, 2500000)`)
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&networkID); err != nil {
		t.Fatal(err)
	}
	mustExec(`UPDATE payment_networks SET wallet_address='TW', enabled=1 WHERE id=?`, networkID)
	mustExec(`
		INSERT INTO orders (user_id, plan_id, network_id, status, price_micro_usdt, expected_micro_usdt, pay_to_address, tx_hash, paid_at, expires_at)
		VALUES (1, 1, ?, 'provisioned', 2500000, 2500007, 'TW', 'tx-a', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, networkID)
	mustExec(`
		INSERT INTO orders (user_id, plan_id, network_id, status, price_micro_usdt, expected_micro_usdt, pay_to_address, expires_at)
		VALUES (2, 1, ?, 'pending', 2500000, 2500011, 'TW', '2099-01-01 00:00:00')`, networkID)
	mustExec(`
		INSERT INTO configs (user_id, order_id, kind, xui_email, xui_uuid, sub_id, vless_link, expiry_time, total_gb)
		VALUES (1, 1, 'paid', 'tg100_aa', 'uuid-a', 'sub-a', 'vless://a', 0, 50)`)
	mustExec(`
		INSERT INTO configs (user_id, order_id, kind, xui_email, xui_uuid, sub_id, vless_link, expiry_time, total_gb, revoked_at)
		VALUES (1, NULL, 'trial', 'tg100_bb', 'uuid-b', 'sub-b', 'vless://b', 0, 1, CURRENT_TIMESTAMP)`)
	mustExec(`INSERT INTO seen_tx (network_id, tx_hash, to_address, amount_micro_usdt, block_ts) VALUES (?, 'tx-a', 'TW', 2500007, 1700000000)`, networkID)
	mustExec(`INSERT INTO seen_tx (network_id, tx_hash, to_address, amount_micro_usdt, block_ts) VALUES (?, 'tx-stray', 'TW', 999, 1700000100)`, networkID)
	return networkID
}

// pageOf decodes a pageEnvelope whose items are T.
type pageOf[T any] struct {
	Items   []T   `json:"items"`
	Total   int64 `json:"total"`
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
}

func TestUsers_SearchAndCounts(t *testing.T) {
	srv, conn := newTestServer(t)
	seedReadFixtures(t, conn)
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/users", "", token)
	got := decodeJSON[pageOf[userItem]](t, rec)
	if got.Total != 2 || len(got.Items) != 2 {
		t.Fatalf("all users: %+v", got)
	}
	// Newest first → bob (id 2) leads; alice carries 2 configs.
	if got.Items[0].TgUsername != "bob" || got.Items[1].ConfigsCount != 2 {
		t.Errorf("ordering/counts: %+v", got.Items)
	}

	// Username substring.
	rec = do(t, srv, http.MethodGet, "/api/users?q=ali", "", token)
	if got := decodeJSON[pageOf[userItem]](t, rec); got.Total != 1 || got.Items[0].TgUsername != "alice" {
		t.Errorf("q=ali: %+v", got)
	}
	// Numeric → exact tg_id.
	rec = do(t, srv, http.MethodGet, "/api/users?q=200", "", token)
	if got := decodeJSON[pageOf[userItem]](t, rec); got.Total != 1 || got.Items[0].TgID != 200 {
		t.Errorf("q=200: %+v", got)
	}
	// Pagination caps.
	rec = do(t, srv, http.MethodGet, "/api/users?per_page=1&page=2", "", token)
	if got := decodeJSON[pageOf[userItem]](t, rec); got.Total != 2 || len(got.Items) != 1 || got.Page != 2 {
		t.Errorf("paged: %+v", got)
	}
}

func TestOrders_FiltersAndJoins(t *testing.T) {
	srv, conn := newTestServer(t)
	networkID := seedReadFixtures(t, conn)
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/orders", "", token)
	got := decodeJSON[pageOf[orderItem]](t, rec)
	if got.Total != 2 {
		t.Fatalf("all orders: %+v", got)
	}
	first := got.Items[0] // newest = pending bob order
	if first.PlanName != "1m" || first.NetworkCode != "TRC20" || first.TgUsername != "bob" {
		t.Errorf("join fields: %+v", first)
	}

	rec = do(t, srv, http.MethodGet, "/api/orders?status=provisioned", "", token)
	if got := decodeJSON[pageOf[orderItem]](t, rec); got.Total != 1 || got.Items[0].TxHash != "tx-a" || got.Items[0].PaidAt == nil {
		t.Errorf("status filter: %+v", got)
	}
	rec = do(t, srv, http.MethodGet, "/api/orders?user_id=2", "", token)
	if got := decodeJSON[pageOf[orderItem]](t, rec); got.Total != 1 || got.Items[0].Status != "pending" {
		t.Errorf("user filter: %+v", got)
	}
	rec = do(t, srv, http.MethodGet, "/api/orders?network_id=999999", "", token)
	if got := decodeJSON[pageOf[orderItem]](t, rec); got.Total != 0 {
		t.Errorf("bogus network filter should be empty: %+v", got)
	}
	_ = networkID
}

func TestConfigsAndTransactions(t *testing.T) {
	srv, conn := newTestServer(t)
	networkID := seedReadFixtures(t, conn)
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/configs", "", token)
	got := decodeJSON[pageOf[configItem]](t, rec)
	if got.Total != 2 {
		t.Fatalf("configs: %+v", got)
	}
	if got.Items[0].Kind != "trial" || got.Items[0].RevokedAt == nil {
		t.Errorf("revoked trial should be newest with revoked_at: %+v", got.Items[0])
	}
	rec = do(t, srv, http.MethodGet, "/api/configs?kind=paid", "", token)
	if got := decodeJSON[pageOf[configItem]](t, rec); got.Total != 1 || got.Items[0].OrderID == nil {
		t.Errorf("kind filter: %+v", got)
	}

	rec = do(t, srv, http.MethodGet, "/api/transactions", "", token)
	txs := decodeJSON[pageOf[txItem]](t, rec)
	if txs.Total != 2 {
		t.Fatalf("transactions: %+v", txs)
	}
	var matched, stray *txItem
	for i := range txs.Items {
		switch txs.Items[i].TxHash {
		case "tx-a":
			matched = &txs.Items[i]
		case "tx-stray":
			stray = &txs.Items[i]
		}
	}
	if matched == nil || matched.OrderID == nil || matched.OrderStatus != "provisioned" {
		t.Errorf("matched tx should link its order: %+v", matched)
	}
	if stray == nil || stray.OrderID != nil {
		t.Errorf("stray tx must not link an order: %+v", stray)
	}
	_ = networkID
}

func TestStats(t *testing.T) {
	srv, conn := newTestServer(t)
	seedReadFixtures(t, conn)
	token := login(t, srv)

	rec := do(t, srv, http.MethodGet, "/api/stats", "", token)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats: %d %s", rec.Code, rec.Body.String())
	}
	got := decodeJSON[statsResponse](t, rec)
	if got.RevenueTodayMicroUSDT != 2_500_000 || got.Revenue7dMicroUSDT != 2_500_000 || got.Revenue30dMicroUSDT != 2_500_000 {
		t.Errorf("revenue: %+v", got)
	}
	if got.UsersTotal != 2 || got.OrdersPending != 1 {
		t.Errorf("counts: %+v", got)
	}
	// Active = not revoked && not expired → only the paid config.
	if got.ConfigsActive != 1 {
		t.Errorf("configs_active = %d, want 1", got.ConfigsActive)
	}
	// alice claimed the trial AND has a provisioned order → converted.
	if got.TrialClaimedCount != 1 || got.TrialConvertedCount != 1 {
		t.Errorf("trial conversion: %+v", got)
	}
	if len(got.RecentOrders) != 1 || got.RecentOrders[0].PlanName != "1m" || got.RecentOrders[0].NetworkCode != "TRC20" {
		t.Errorf("recent orders: %+v", got.RecentOrders)
	}
}
