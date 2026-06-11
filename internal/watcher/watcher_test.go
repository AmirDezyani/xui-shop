package watcher

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
	_ "github.com/AmirDezyani/xui-seller/internal/chains/bsc"  // ensures BEP20 is registered for tests
	_ "github.com/AmirDezyani/xui-seller/internal/chains/tron" // ensures TRC20 is registered for tests
	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	conn, err := db.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

// fakeProv records every Provision call.
type fakeProv struct {
	mu       sync.Mutex
	provisioned []int64
}

func (f *fakeProv) Provision(_ context.Context, orderID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.provisioned = append(f.provisioned, orderID)
	return nil
}

// fakeNotifier records operator alerts.
type fakeNotifier struct {
	mu       sync.Mutex
	operator []string
}

func (f *fakeNotifier) NotifyConfigReady(context.Context, int64, string, string, []byte) error {
	return nil
}

func (f *fakeNotifier) NotifyOperator(_ context.Context, msg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.operator = append(f.operator, msg)
	return nil
}

func (f *fakeNotifier) messages() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.operator...)
}

// fakeChain returns canned payments and counts FetchIncoming calls.
type fakeChain struct {
	code     string
	payments []chains.Payment
	calls    int64
}

func (f *fakeChain) Code() string { return f.code }
func (f *fakeChain) FetchIncoming(_ context.Context, _ string, _ int64) ([]chains.Payment, error) {
	atomic.AddInt64(&f.calls, 1)
	return f.payments, nil
}
func (f *fakeChain) ValidateConfig(context.Context, chains.NetworkConfig) error { return nil }

// seedFixtures sets up an enabled TRC-20 row, a user, a plan, and a
// pending order whose ExpectedMicroUSDT is known to the caller.
// required_confs deliberately keeps the migration's production default
// (19) — tests must exercise the config a real install runs with.
func seedFixtures(t *testing.T, conn *sql.DB) (networkID, userID, planID int64) {
	t.Helper()
	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='TWalletXXX', api_key='kkk', enabled=1, poll_seconds=1 WHERE code='TRC20'`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&networkID); err != nil {
		t.Fatal(err)
	}
	res, err := conn.Exec(`INSERT INTO users (tg_id, tg_username, language) VALUES (1, 'a', 'fa')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ = res.LastInsertId()
	res, err = conn.Exec(`INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt) VALUES ('1m/50GB', 30, 50, 1, 2500000)`)
	if err != nil {
		t.Fatal(err)
	}
	planID, _ = res.LastInsertId()
	return
}

// Verify the end-to-end: a confirmed Payment whose amount matches a
// pending order's expected_micro_usdt triggers Provisioner.Provision
// with that order's id.
func TestHandlePayment_MatchesAndProvisions(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)
	o, err := r.Create(ctx, orders.CreateInput{
		UserID:         userID,
		PlanID:         planID,
		NetworkID:      networkID,
		PriceMicroUSDT: 2_500_000,
		PayToAddress:   "TWalletXXX",
		PaymentWindow:  time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)
	net, _ := settings.New(conn).GetNetwork(ctx, networkID)
	sup.handlePayment(ctx, *net, chains.Payment{
		TxHash:        "tx-1",
		ToAddress:     "TWalletXXX",
		AmountMicro:   o.ExpectedMicroUSDT,
		Confirmations: 19,
		BlockTime:     1_700_000_000,
	})

	if len(fp.provisioned) != 1 || fp.provisioned[0] != o.ID {
		t.Fatalf("provisioned wrong order: %v (expected [%d])", fp.provisioned, o.ID)
	}
	// Order is now 'paid'.
	got, _ := r.Get(ctx, o.ID)
	if got.Status != "paid" || got.TxHash != "tx-1" {
		t.Errorf("after handle: %+v", got)
	}
}

// An unmatched tx (amount no order is waiting for) must still be
// recorded in seen_tx so the next poll cycle doesn't redo the
// expensive matching work.
func TestHandlePayment_UnmatchedRecordsSeen(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, _, _ := seedFixtures(t, conn)
	r := orders.New(conn)
	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)

	net, _ := settings.New(conn).GetNetwork(ctx, networkID)
	sup.handlePayment(ctx, *net, chains.Payment{
		TxHash: "tx-stray", ToAddress: "TWalletXXX",
		AmountMicro: 12345, Confirmations: 19, BlockTime: 1_700_000_000,
	})
	if len(fp.provisioned) != 0 {
		t.Errorf("nothing should be provisioned for unmatched tx")
	}
	// Replay the same tx must be a no-op (already seen).
	sup.handlePayment(ctx, *net, chains.Payment{
		TxHash: "tx-stray", ToAddress: "TWalletXXX",
		AmountMicro: 12345, Confirmations: 19, BlockTime: 1_700_000_000,
	})

	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM seen_tx WHERE tx_hash='tx-stray'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("seen_tx should have exactly 1 row for tx-stray, got %d", n)
	}
}

// An unmatched payment must raise exactly one operator alert — on the
// tx's first sighting only; seen_tx dedupes the replay.
func TestHandlePayment_UnmatchedAlertsOperatorOnce(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, _, _ := seedFixtures(t, conn)
	r := orders.New(conn)
	fn := &fakeNotifier{}
	sup := New(r, settings.New(conn), &fakeProv{})
	sup.Notifier = fn

	net, _ := settings.New(conn).GetNetwork(ctx, networkID)
	pay := chains.Payment{
		TxHash: "tx-under", ToAddress: "TWalletXXX",
		AmountMicro: 1_111_111, Confirmations: 19, BlockTime: 1_700_000_000,
	}
	sup.handlePayment(ctx, *net, pay)
	sup.handlePayment(ctx, *net, pay) // replay must not re-alert

	msgs := fn.messages()
	if len(msgs) != 1 {
		t.Fatalf("want exactly 1 operator alert, got %d: %v", len(msgs), msgs)
	}
	if !strings.Contains(msgs[0], "unmatched payment") || !strings.Contains(msgs[0], "tx-under") {
		t.Errorf("alert content wrong: %q", msgs[0])
	}
}

// A confirmed payment whose amount matches an EXPIRED order must alert
// the operator with the order id for manual review — and must NOT
// provision (strict policy).
func TestHandlePayment_LatePaymentAlertsWithOrderID(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)
	o, err := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE orders SET status = 'expired' WHERE id = ?`, o.ID); err != nil {
		t.Fatal(err)
	}

	fn := &fakeNotifier{}
	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)
	sup.Notifier = fn

	net, _ := settings.New(conn).GetNetwork(ctx, networkID)
	sup.handlePayment(ctx, *net, chains.Payment{
		TxHash: "tx-late", ToAddress: "TWalletXXX",
		AmountMicro: o.ExpectedMicroUSDT, Confirmations: 19, BlockTime: 1_700_000_000,
	})

	if len(fp.provisioned) != 0 {
		t.Errorf("late payment must never provision, got %v", fp.provisioned)
	}
	msgs := fn.messages()
	if len(msgs) != 1 {
		t.Fatalf("want exactly 1 operator alert, got %d: %v", len(msgs), msgs)
	}
	wantRef := fmt.Sprintf("order #%d", o.ID)
	if !strings.Contains(msgs[0], "late payment") || !strings.Contains(msgs[0], wantRef) {
		t.Errorf("alert should flag %q, got: %q", wantRef, msgs[0])
	}
	got, _ := r.Get(ctx, o.ID)
	if got.Status != "expired" {
		t.Errorf("order status must stay expired, got %q", got.Status)
	}
}

// Confirmations below required_confs must be ignored.
func TestFetchAndMatch_RespectsRequiredConfs(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	// bump required confs to 50; one-conf payment must NOT be processed.
	if _, err := conn.Exec(`UPDATE payment_networks SET required_confs = 50 WHERE id = ?`, networkID); err != nil {
		t.Fatal(err)
	}
	r := orders.New(conn)
	o, _ := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})

	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)
	net, _ := settings.New(conn).GetNetwork(ctx, networkID)
	cw := &fakeChain{
		code: "TRC20",
		payments: []chains.Payment{{
			TxHash: "tx-baby", ToAddress: "TWalletXXX",
			AmountMicro: o.ExpectedMicroUSDT, Confirmations: 1, BlockTime: 1_700_000_000,
		}},
	}
	sup.fetchAndMatch(ctx, *net, cw)

	if len(fp.provisioned) != 0 {
		t.Errorf("low-confirmation payment must not provision")
	}
	got, _ := r.Get(ctx, o.ID)
	if got.Status != "pending" {
		t.Errorf("status changed despite insufficient confs: %s", got.Status)
	}
}

// End-to-end regression for the confirmations bug: drive fetchAndMatch
// with the REAL TRC-20 watcher (built through the chains registry, like
// production) against a fake TronGrid, using the network row exactly as
// migration 0001 seeds it (required_confs=19). TronGrid reports
// solidified txs without a numeric confirmation count; if the tron
// package maps that to fewer than RequiredConfs, every real payment is
// skipped forever and this test fails with the order stuck in pending.
func TestFetchAndMatch_RealTronWatcher_DefaultConfs(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)
	o, err := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{
			"data": [{
				"transaction_id": "tx-real",
				"block_timestamp": 1700000000000,
				"from": "TSender",
				"to": "TWalletXXX",
				"value": "%d",
				"type": "Transfer",
				"token_info": {"symbol":"USDT","address":"TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t","decimals":6,"name":"Tether USD"}
			}],
			"success": true
		}`, o.ExpectedMicroUSDT)
	}))
	defer srv.Close()
	if _, err := conn.Exec(`UPDATE payment_networks SET rpc_url = ? WHERE id = ?`, srv.URL, networkID); err != nil {
		t.Fatal(err)
	}

	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)
	net, err := settings.New(conn).GetNetwork(ctx, networkID)
	if err != nil {
		t.Fatal(err)
	}
	if net.RequiredConfs != 19 {
		t.Fatalf("fixture drift: required_confs = %d, want the seeded default 19", net.RequiredConfs)
	}
	cw, err := buildWatcher(*net)
	if err != nil {
		t.Fatal(err)
	}

	sup.fetchAndMatch(ctx, *net, cw)

	got, _ := r.Get(ctx, o.ID)
	if got.Status != "paid" {
		t.Fatalf("solidified payment was not matched: order status = %q (confirmations reported below required_confs?)", got.Status)
	}
	if len(fp.provisioned) != 1 || fp.provisioned[0] != o.ID {
		t.Fatalf("provisioner not invoked for matched order: %v", fp.provisioned)
	}
}

// End-to-end through the REAL BEP-20 watcher built via the chains
// registry, using the network row exactly as migration 0003 seeds it
// (18 decimals, required_confs=15). Order A's raw value exceeds
// MaxInt64 (expected micro × 10^12) — the big.Int normalization path
// is exercised end-to-end. Order B arrives with too few confirmations
// and must stay pending: unlike Tron's solidified mapping, BSC reports
// real numeric counts and the supervisor's gate must actually gate.
func TestFetchAndMatch_RealBSCWatcher_SeededRow(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	var networkID int64
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='BEP20'`).Scan(&networkID); err != nil {
		t.Fatalf("BEP20 seed missing: %v", err)
	}
	res, err := conn.Exec(`INSERT INTO users (tg_id, tg_username, language) VALUES (2, 'b', 'fa')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := res.LastInsertId()
	res, err = conn.Exec(`INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt) VALUES ('1m/100GB', 30, 100, 1, 25000000)`)
	if err != nil {
		t.Fatal(err)
	}
	planID, _ := res.LastInsertId()

	r := orders.New(conn)
	mkOrder := func() *orders.Order {
		t.Helper()
		o, err := r.Create(ctx, orders.CreateInput{
			UserID: userID, PlanID: planID, NetworkID: networkID,
			PriceMicroUSDT: 25_000_000, PayToAddress: "0xWallet",
			PaymentWindow: time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	orderA := mkOrder() // will be paid with 120 confs
	orderB := mkOrder() // only 3 confs — must stay pending

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"status":"1","message":"OK","result":[
			{"timeStamp":"1700000000","hash":"0xbsc-a","from":"0xs","to":"0xwallet",
			 "value":"%d000000000000","contractAddress":"0x55d398326f99059ff775485246999027b3197955","confirmations":"120"},
			{"timeStamp":"1700000001","hash":"0xbsc-b","from":"0xs","to":"0xwallet",
			 "value":"%d000000000000","contractAddress":"0x55d398326f99059ff775485246999027b3197955","confirmations":"3"}
		]}`, orderA.ExpectedMicroUSDT, orderB.ExpectedMicroUSDT)
	}))
	defer srv.Close()

	if _, err := conn.Exec(
		`UPDATE payment_networks SET wallet_address='0xWallet', api_key='k', enabled=1, rpc_url=? WHERE id=?`,
		srv.URL, networkID); err != nil {
		t.Fatal(err)
	}

	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)
	net, err := settings.New(conn).GetNetwork(ctx, networkID)
	if err != nil {
		t.Fatal(err)
	}
	if net.RequiredConfs != 15 || net.Decimals != 18 {
		t.Fatalf("fixture drift: confs=%d decimals=%d, want seeded 15/18", net.RequiredConfs, net.Decimals)
	}
	cw, err := buildWatcher(*net)
	if err != nil {
		t.Fatal(err)
	}

	sup.fetchAndMatch(ctx, *net, cw)

	gotA, _ := r.Get(ctx, orderA.ID)
	if gotA.Status != "paid" || gotA.TxHash != "0xbsc-a" {
		t.Fatalf("order A (120 confs, >MaxInt64 raw) not matched: %+v", gotA)
	}
	if len(fp.provisioned) != 1 || fp.provisioned[0] != orderA.ID {
		t.Fatalf("provisioner calls wrong: %v", fp.provisioned)
	}
	gotB, _ := r.Get(ctx, orderB.ID)
	if gotB.Status != "pending" {
		t.Fatalf("order B (3 confs < 15) must stay pending, got %q", gotB.Status)
	}
}

func TestExpireSweep_BulkExpires(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)
	for i := 0; i < 3; i++ {
		o, _ := r.Create(ctx, orders.CreateInput{
			UserID: userID, PlanID: planID, NetworkID: networkID,
			PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
			PaymentWindow: time.Minute,
		})
		_, _ = conn.Exec(`UPDATE orders SET expires_at='2000-01-01 00:00:00' WHERE id = ?`, o.ID)
	}

	// Drive a single tick of the sweeper directly.
	n, err := r.ExpirePending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("expected 3 expired, got %d", n)
	}
}

// The retry sweeper must re-provision orders stuck in 'paid' past the
// grace window — and only on the damped cadence.
func TestSweepOnce_RetriesStuckPaid(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)

	stuck, err := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(
		`UPDATE orders SET status='paid', paid_at=datetime('now','-10 minutes') WHERE id=?`, stuck.ID); err != nil {
		t.Fatal(err)
	}
	fresh, _ := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})
	if _, err := conn.Exec(
		`UPDATE orders SET status='paid', paid_at=CURRENT_TIMESTAMP WHERE id=?`, fresh.ID); err != nil {
		t.Fatal(err)
	}

	fp := &fakeProv{}
	sup := New(r, settings.New(conn), fp)

	// Ticks 1..RetryEvery-1 must NOT retry (damping); the RetryEvery-th
	// tick retries exactly the out-of-grace order.
	for tick := 1; tick < sup.RetryEvery; tick++ {
		sup.sweepOnce(ctx, tick)
	}
	if len(fp.provisioned) != 0 {
		t.Fatalf("retry fired before the damped tick: %v", fp.provisioned)
	}
	sup.sweepOnce(ctx, sup.RetryEvery)
	if len(fp.provisioned) != 1 || fp.provisioned[0] != stuck.ID {
		t.Fatalf("want exactly [%d] retried (fresh is inside grace), got %v", stuck.ID, fp.provisioned)
	}
}

// The sweepLoop refactor must not change expiry behavior: overdue
// pending orders expire on EVERY tick, damping or not.
func TestSweepOnce_StillExpiresPendingEveryTick(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	networkID, userID, planID := seedFixtures(t, conn)
	r := orders.New(conn)
	o, _ := r.Create(ctx, orders.CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: time.Minute,
	})
	if _, err := conn.Exec(`UPDATE orders SET expires_at='2000-01-01 00:00:00' WHERE id=?`, o.ID); err != nil {
		t.Fatal(err)
	}

	sup := New(r, settings.New(conn), &fakeProv{})
	sup.sweepOnce(ctx, 1) // tick 1 — not a retry tick
	got, _ := r.Get(ctx, o.ID)
	if got.Status != "expired" {
		t.Errorf("expiry must run every tick, got %q", got.Status)
	}
}

func TestTrigger_NudgePending(t *testing.T) {
	conn := newTestDB(t)
	networkID, _, _ := seedFixtures(t, conn)
	sup := New(orders.New(conn), settings.New(conn), &fakeProv{})
	// Manually install a trigger channel as if a polling goroutine had registered it.
	ch := make(chan struct{}, 1)
	sup.tmu.Lock()
	sup.triggers[networkID] = ch
	sup.tmu.Unlock()

	if !sup.Trigger(networkID) {
		t.Fatalf("Trigger should return true for known network")
	}
	select {
	case <-ch:
		// good
	case <-time.After(50 * time.Millisecond):
		t.Errorf("trigger channel never received signal")
	}

	// Second trigger while channel is full must drop without blocking.
	sup.Trigger(networkID) // first signal puts one in
	sup.Trigger(networkID) // this one must drop, not deadlock

	if sup.Trigger(99999) {
		t.Errorf("Trigger should return false for unknown network")
	}
}
