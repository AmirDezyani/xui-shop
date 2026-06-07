package watcher

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/chains"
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
func seedFixtures(t *testing.T, conn *sql.DB) (networkID, userID, planID int64) {
	t.Helper()
	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='TWalletXXX', api_key='kkk', enabled=1, poll_seconds=1, required_confs=1 WHERE code='TRC20'`); err != nil {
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
