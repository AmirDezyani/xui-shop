package settings

import (
	"context"
	"database/sql"
	"errors"
	"testing"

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

func TestGet_ReturnsSeededDefaults(t *testing.T) {
	conn := newTestDB(t)
	s := New(conn)
	got, err := s.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !got.TrialEnabled {
		t.Errorf("trial should be enabled by default")
	}
	if got.PaymentWindowMin != 30 {
		t.Errorf("payment window default = %d, want 30", got.PaymentWindowMin)
	}
	if got.CurrencyLabel != "USDT" {
		t.Errorf("currency label = %q", got.CurrencyLabel)
	}
}

func TestListEnabledNetworks_HidesUnconfiguredSeed(t *testing.T) {
	conn := newTestDB(t)
	s := New(conn)

	// TRC-20 is seeded with enabled=0 AND wallet_address='' so it's
	// hidden from operators-not-yet-configured.
	list, err := s.ListEnabledNetworks(context.Background())
	if err != nil {
		t.Fatalf("ListEnabledNetworks: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("seed should not appear until operator fills it: %+v", list)
	}

	// Configure it.
	if _, err := conn.Exec(`UPDATE payment_networks SET wallet_address='TWallet1', api_key='kkk', enabled=1 WHERE code='TRC20'`); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListEnabledNetworks(context.Background())
	if len(list) != 1 || list[0].Code != "TRC20" || list[0].WalletAddress != "TWallet1" {
		t.Errorf("after enable, expected [TRC20]; got %+v", list)
	}
}

func TestPlans_ListAndGet(t *testing.T) {
	conn := newTestDB(t)
	s := New(conn)

	if _, err := conn.Exec(`
		INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt, sort_order, enabled)
		VALUES
		    ('1 month / 50GB', 30, 50, 1, 2500000, 1, 1),
		    ('3 months / 200GB', 90, 200, 2, 7000000, 2, 1),
		    ('disabled', 30, 50, 1, 999000, 3, 0)
	`); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListEnabledPlans(context.Background())
	if err != nil {
		t.Fatalf("ListEnabledPlans: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 enabled plans, got %d", len(list))
	}
	if list[0].Name != "1 month / 50GB" || list[0].PriceMicroUSDT != 2_500_000 {
		t.Errorf("first plan wrong: %+v", list[0])
	}

	p, err := s.GetPlan(context.Background(), list[1].ID)
	if err != nil {
		t.Fatalf("GetPlan: %v", err)
	}
	if p.GB != 200 {
		t.Errorf("plan2.GB = %d", p.GB)
	}

	_, err = s.GetPlan(context.Background(), 9999)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound for missing plan, got %v", err)
	}
}
