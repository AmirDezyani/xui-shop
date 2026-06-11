package db

import (
	"context"
	"testing"
)

func TestMigrate_AppliesOnceAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	db, err := Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	n, err := Migrate(ctx, db)
	if err != nil {
		t.Fatalf("Migrate (first): %v", err)
	}
	if n < 1 {
		t.Fatalf("expected at least 1 migration applied, got %d", n)
	}

	// Second run must apply nothing.
	n2, err := Migrate(ctx, db)
	if err != nil {
		t.Fatalf("Migrate (second): %v", err)
	}
	if n2 != 0 {
		t.Errorf("expected 0 migrations on second run, got %d", n2)
	}

	// Spot-check a few tables from BUILD_SPEC §5.
	for _, table := range []string{
		"operator", "settings", "payment_networks", "plans",
		"users", "orders", "configs", "seen_tx", "sessions",
	} {
		var name string
		err := db.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`,
			table).Scan(&name)
		if err != nil {
			t.Errorf("table %s missing: %v", table, err)
		}
	}

	// Settings singleton row should exist.
	var id int
	if err := db.QueryRowContext(ctx, `SELECT id FROM settings`).Scan(&id); err != nil {
		t.Errorf("settings row missing: %v", err)
	}

	// TRC-20 network should be seeded (disabled until operator configures it).
	var code string
	if err := db.QueryRowContext(ctx,
		`SELECT code FROM payment_networks WHERE code='TRC20'`).Scan(&code); err != nil {
		t.Errorf("TRC20 seed missing: %v", err)
	}

	// BEP-20 seed (0003): disabled, 18 decimals, 15 confs.
	var bepEnabled, bepDecimals, bepConfs int
	if err := db.QueryRowContext(ctx,
		`SELECT enabled, decimals, required_confs FROM payment_networks WHERE code='BEP20'`,
	).Scan(&bepEnabled, &bepDecimals, &bepConfs); err != nil {
		t.Errorf("BEP20 seed missing: %v", err)
	} else if bepEnabled != 0 || bepDecimals != 18 || bepConfs != 15 {
		t.Errorf("BEP20 seed wrong: enabled=%d decimals=%d confs=%d", bepEnabled, bepDecimals, bepConfs)
	}

	// Partial unique index should exist and be scoped per network.
	var idxCount int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master
		 WHERE type='index' AND name='orders_pending_amount_per_network_uniq'`,
	).Scan(&idxCount); err != nil || idxCount != 1 {
		t.Errorf("partial unique index missing: count=%d err=%v", idxCount, err)
	}
}
