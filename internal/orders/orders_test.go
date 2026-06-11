package orders

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/db"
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

// seedFixtures inserts the minimum rows the orders queries depend on:
// a user, a plan, and an enabled payment network.
func seedFixtures(t *testing.T, conn *sql.DB) (userID, planID, networkID int64) {
	t.Helper()
	res, err := conn.Exec(`INSERT INTO users (tg_id, tg_username, language) VALUES (1, 'alice', 'fa')`)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ = res.LastInsertId()

	res, err = conn.Exec(`INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt) VALUES ('1m/50GB', 30, 50, 1, 2500000)`)
	if err != nil {
		t.Fatal(err)
	}
	planID, _ = res.LastInsertId()

	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='TWalletXXX', api_key='kkk', enabled=1 WHERE code='TRC20'`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&networkID); err != nil {
		t.Fatal(err)
	}
	return
}

func TestCreate_UniqueAmountAcrossConcurrentBuyers(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	const N = 50
	var wg sync.WaitGroup
	results := make(chan int64, N)
	errs := make(chan error, N)
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := r.Create(ctx, CreateInput{
				UserID:         userID,
				PlanID:         planID,
				NetworkID:      networkID,
				PriceMicroUSDT: 2_500_000,
				PayToAddress:   "TWalletXXX",
				PaymentWindow:  30 * time.Minute,
			})
			if err != nil {
				errs <- err
				return
			}
			results <- o.ExpectedMicroUSDT
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Errorf("Create: %v", err)
	}

	seen := make(map[int64]bool)
	for amt := range results {
		if seen[amt] {
			t.Errorf("duplicate expected_micro_usdt: %d", amt)
		}
		seen[amt] = true
		if amt < 2_500_000 || amt >= 2_500_000+uniqueAmountOffsetRange {
			t.Errorf("amount out of range: %d", amt)
		}
	}
	if len(seen) != N {
		t.Errorf("expected %d unique amounts, got %d", N, len(seen))
	}
}

func TestFindPendingByAmount(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	o, err := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	found, err := r.FindPendingByAmount(ctx, networkID, o.ExpectedMicroUSDT)
	if err != nil {
		t.Fatalf("FindPendingByAmount: %v", err)
	}
	if found.ID != o.ID {
		t.Errorf("wrong order: got %d, want %d", found.ID, o.ID)
	}

	// Nothing matches a different amount.
	_, err = r.FindPendingByAmount(ctx, networkID, 999)
	if !errors.Is(err, ErrNoMatch) {
		t.Errorf("want ErrNoMatch, got %v", err)
	}
}

func TestFindExpiredByAmount(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	mkExpired := func() *Order {
		t.Helper()
		o, err := r.Create(ctx, CreateInput{
			UserID: userID, PlanID: planID, NetworkID: networkID,
			PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
			PaymentWindow: 30 * time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(`UPDATE orders SET status = 'expired' WHERE id = ?`, o.ID); err != nil {
			t.Fatal(err)
		}
		return o
	}

	first := mkExpired()

	found, err := r.FindExpiredByAmount(ctx, networkID, first.ExpectedMicroUSDT)
	if err != nil {
		t.Fatalf("FindExpiredByAmount: %v", err)
	}
	if found.ID != first.ID {
		t.Errorf("wrong order: got %d, want %d", found.ID, first.ID)
	}

	// A pending order with the same amount must NOT come back from the
	// expired lookup. (Same amount is legal now that first is expired —
	// the partial unique index only covers pending rows.)
	pending, err := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`UPDATE orders SET expected_micro_usdt = ? WHERE id = ?`, first.ExpectedMicroUSDT, pending.ID); err != nil {
		t.Fatal(err)
	}
	found, err = r.FindExpiredByAmount(ctx, networkID, first.ExpectedMicroUSDT)
	if err != nil || found.ID != first.ID {
		t.Errorf("expired lookup leaked a pending order: %+v %v", found, err)
	}

	// Two expired orders with the same amount → newest wins.
	second := mkExpired()
	if _, err := conn.Exec(`UPDATE orders SET expected_micro_usdt = ? WHERE id = ?`, first.ExpectedMicroUSDT, second.ID); err != nil {
		t.Fatal(err)
	}
	found, err = r.FindExpiredByAmount(ctx, networkID, first.ExpectedMicroUSDT)
	if err != nil || found.ID != second.ID {
		t.Errorf("want newest expired (%d), got %+v %v", second.ID, found, err)
	}

	// Unknown amount → ErrNoMatch.
	if _, err := r.FindExpiredByAmount(ctx, networkID, 42); !errors.Is(err, ErrNoMatch) {
		t.Errorf("want ErrNoMatch, got %v", err)
	}
}

func TestFormatMicroUSDT(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{2_500_004, "2.500004"},
		{1_000_000, "1.000000"},
		{999, "0.000999"},
		{0, "0.000000"},
	}
	for _, tc := range cases {
		if got := FormatMicroUSDT(tc.in); got != tc.want {
			t.Errorf("FormatMicroUSDT(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMarkPaidWithSeenTx_HappyAndIdempotent(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	o, _ := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})

	if err := r.MarkPaidWithSeenTx(ctx, networkID, "tx-1", "TWalletXXX",
		o.ExpectedMicroUSDT, 1_700_000_000, o.ID); err != nil {
		t.Fatalf("first MarkPaid: %v", err)
	}
	got, _ := r.Get(ctx, o.ID)
	if got.Status != "paid" || got.TxHash != "tx-1" {
		t.Errorf("after mark: %+v", got)
	}

	// Replay: same tx hash should report ErrAlreadySeen (not double-process).
	err := r.MarkPaidWithSeenTx(ctx, networkID, "tx-1", "TWalletXXX",
		o.ExpectedMicroUSDT, 1_700_000_000, o.ID)
	if !errors.Is(err, ErrAlreadySeen) {
		t.Errorf("replay: want ErrAlreadySeen, got %v", err)
	}
}

// An incoming tx that doesn't match any pending order must still be
// recorded in seen_tx (so the next poll doesn't reprocess it forever).
func TestMarkPaidWithSeenTx_UnmatchedTxStillRecorded(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	_, _, networkID := seedFixtures(t, conn)
	r := New(conn)

	if err := r.MarkPaidWithSeenTx(ctx, networkID, "tx-unmatched", "TWalletXXX", 99, 0, 0); err != nil {
		t.Fatalf("MarkPaidWithSeenTx (unmatched): %v", err)
	}
	// Replay: ErrAlreadySeen confirms it was recorded.
	err := r.MarkPaidWithSeenTx(ctx, networkID, "tx-unmatched", "TWalletXXX", 99, 0, 0)
	if !errors.Is(err, ErrAlreadySeen) {
		t.Errorf("want ErrAlreadySeen on replay, got %v", err)
	}
}

func TestMarkProvisioned_Idempotent(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	o, _ := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})
	_ = r.MarkPaidWithSeenTx(ctx, networkID, "tx-a", "TWalletXXX", o.ExpectedMicroUSDT, 0, o.ID)

	if err := r.MarkProvisioned(ctx, o.ID); err != nil {
		t.Fatalf("MarkProvisioned: %v", err)
	}
	// Second call must be a no-op (idempotent), not an error.
	if err := r.MarkProvisioned(ctx, o.ID); err != nil {
		t.Errorf("second MarkProvisioned should be idempotent, got %v", err)
	}
}

func TestExpirePending_BulkSweep(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	// Three orders, all expired by setting expires_at to the past.
	for i := 0; i < 3; i++ {
		o, _ := r.Create(ctx, CreateInput{
			UserID: userID, PlanID: planID, NetworkID: networkID,
			PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
			PaymentWindow: 30 * time.Minute,
		})
		// Backdate.
		if _, err := conn.Exec(`UPDATE orders SET expires_at = '2000-01-01 00:00:00' WHERE id = ?`, o.ID); err != nil {
			t.Fatal(err)
		}
	}
	// One fresh order that must NOT be expired.
	fresh, _ := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})

	n, err := r.ExpirePending(ctx)
	if err != nil {
		t.Fatalf("ExpirePending: %v", err)
	}
	if n != 3 {
		t.Errorf("expected 3 expired, got %d", n)
	}
	freshAfter, _ := r.Get(ctx, fresh.ID)
	if freshAfter.Status != "pending" {
		t.Errorf("fresh order got swept: %+v", freshAfter)
	}
}

func TestListStuckPaid(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)

	mk := func() *Order {
		t.Helper()
		o, err := r.Create(ctx, CreateInput{
			UserID: userID, PlanID: planID, NetworkID: networkID,
			PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
			PaymentWindow: 30 * time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	set := func(id int64, status, paidAtExpr string) {
		t.Helper()
		if _, err := conn.Exec(
			`UPDATE orders SET status = ?, paid_at = `+paidAtExpr+` WHERE id = ?`, status, id); err != nil {
			t.Fatal(err)
		}
	}

	stuck := mk()
	set(stuck.ID, "paid", `datetime('now', '-10 minutes')`)
	fresh := mk()
	set(fresh.ID, "paid", `CURRENT_TIMESTAMP`) // inside the grace window
	done := mk()
	set(done.ID, "provisioned", `datetime('now', '-10 minutes')`)
	_ = mk() // stays pending, no paid_at

	got, err := r.ListStuckPaid(ctx, 2*time.Minute, 10)
	if err != nil {
		t.Fatalf("ListStuckPaid: %v", err)
	}
	if len(got) != 1 || got[0] != stuck.ID {
		t.Fatalf("want exactly [%d], got %v", stuck.ID, got)
	}

	// Limit: a second old-paid order; oldest wins.
	older := mk()
	set(older.ID, "paid", `datetime('now', '-20 minutes')`)
	got, err = r.ListStuckPaid(ctx, 2*time.Minute, 1)
	if err != nil || len(got) != 1 || got[0] != older.ID {
		t.Fatalf("limit/order wrong: %v %v", got, err)
	}
}

func TestLatestSeenBlockTs(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	_, _, networkID := seedFixtures(t, conn)
	r := New(conn)

	got, err := r.LatestSeenBlockTs(ctx, networkID)
	if err != nil || got != 0 {
		t.Errorf("empty: got %d %v", got, err)
	}

	_ = r.MarkPaidWithSeenTx(ctx, networkID, "tx-a", "TWalletXXX", 99, 1_700_000_000, 0)
	_ = r.MarkPaidWithSeenTx(ctx, networkID, "tx-b", "TWalletXXX", 99, 1_700_000_500, 0)
	_ = r.MarkPaidWithSeenTx(ctx, networkID, "tx-c", "TWalletXXX", 99, 1_700_000_100, 0)

	got, _ = r.LatestSeenBlockTs(ctx, networkID)
	if got != 1_700_000_500 {
		t.Errorf("LatestSeenBlockTs = %d, want 1_700_000_500", got)
	}
}

// Stress: a concurrent burst of MarkPaidWithSeenTx for the SAME tx hash
// must result in exactly one successful "paid" transition. The other
// callers must see ErrAlreadySeen (idempotency).
func TestMarkPaidWithSeenTx_ConcurrentSameTxHash(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	userID, planID, networkID := seedFixtures(t, conn)
	r := New(conn)
	o, _ := r.Create(ctx, CreateInput{
		UserID: userID, PlanID: planID, NetworkID: networkID,
		PriceMicroUSDT: 2_500_000, PayToAddress: "TWalletXXX",
		PaymentWindow: 30 * time.Minute,
	})

	var success, alreadySeen int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := r.MarkPaidWithSeenTx(ctx, networkID, "tx-stress", "TWalletXXX",
				o.ExpectedMicroUSDT, 1_700_000_000, o.ID)
			switch {
			case err == nil:
				atomic.AddInt64(&success, 1)
			case errors.Is(err, ErrAlreadySeen):
				atomic.AddInt64(&alreadySeen, 1)
			default:
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	wg.Wait()

	if got := atomic.LoadInt64(&success); got != 1 {
		t.Errorf("expected exactly 1 winner, got %d", got)
	}
	if got := atomic.LoadInt64(&alreadySeen); got != 7 {
		t.Errorf("expected 7 already-seen, got %d", got)
	}
}
