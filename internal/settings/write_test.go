package settings

import (
	"context"
	"errors"
	"testing"
)

func TestUpdateSettings_KeepSecretSemantics(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	base := UpdateSettingsInput{
		BotUsername: "mybot", XUIBaseURL: "https://p.example:54321", XUIUsername: "admin",
		XUIInboundID: 3, XUISubURL: "https://p.example:2096", XUISubPath: "/sub/",
		TrialEnabled: true, TrialGB: 2, TrialDays: 5, TrialOncePerUser: true,
		CurrencyLabel: "USDT", PaymentWindowMin: 45,
		BotToken: "secret-token", SetBotToken: true,
		XUIPassword: "secret-pw", SetXUIPassword: true,
	}
	if err := s.UpdateSettings(ctx, base); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	got, _ := s.Get(ctx)
	if got.BotToken != "secret-token" || got.XUIPassword != "secret-pw" {
		t.Fatalf("secrets not written: %+v", got)
	}
	if got.PaymentWindowMin != 45 || got.XUISubURL != "https://p.example:2096" || got.XUIInboundID != 3 {
		t.Errorf("plain fields not written: %+v", got)
	}

	// Save again WITHOUT the Set flags (untouched form fields) — the
	// stored secrets must survive while plain fields update.
	next := base
	next.BotToken, next.SetBotToken = "", false
	next.XUIPassword, next.SetXUIPassword = "", false
	next.PaymentWindowMin = 60
	if err := s.UpdateSettings(ctx, next); err != nil {
		t.Fatalf("UpdateSettings (keep): %v", err)
	}
	got, _ = s.Get(ctx)
	if got.BotToken != "secret-token" || got.XUIPassword != "secret-pw" {
		t.Errorf("untouched save wiped a secret: %+v", got)
	}
	if got.PaymentWindowMin != 60 {
		t.Errorf("plain field should update: %d", got.PaymentWindowMin)
	}
}

func TestPlanCRUD(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	p, err := s.CreatePlan(ctx, PlanInput{Name: "1m/50GB", Days: 30, GB: 50, DeviceLimit: 2, PriceMicroUSDT: 2_500_000, SortOrder: 1, Enabled: true})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if p.ID == 0 || p.Name != "1m/50GB" || !p.Enabled {
		t.Fatalf("created plan wrong: %+v", p)
	}

	p2, err := s.UpdatePlan(ctx, p.ID, PlanInput{Name: "1m/80GB", Days: 30, GB: 80, DeviceLimit: 2, PriceMicroUSDT: 3_000_000, SortOrder: 1, Enabled: false})
	if err != nil {
		t.Fatalf("UpdatePlan: %v", err)
	}
	if p2.GB != 80 || p2.Enabled {
		t.Errorf("update not applied: %+v", p2)
	}

	all, err := s.ListAllPlans(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("ListAllPlans: %v %v", all, err)
	}
	enabled, _ := s.ListEnabledPlans(ctx)
	if len(enabled) != 0 {
		t.Errorf("disabled plan leaked into enabled list")
	}

	if _, err := s.UpdatePlan(ctx, 9999, PlanInput{Name: "x", PriceMicroUSDT: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: want ErrNotFound, got %v", err)
	}

	if err := s.DeletePlan(ctx, p.ID); err != nil {
		t.Fatalf("DeletePlan: %v", err)
	}
	if err := s.DeletePlan(ctx, p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("double delete: want ErrNotFound, got %v", err)
	}
}

func TestDeletePlan_InUse(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	p, err := s.CreatePlan(ctx, PlanInput{Name: "1m", Days: 30, GB: 50, DeviceLimit: 1, PriceMicroUSDT: 1_000_000, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO users (tg_id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	var netID int64
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&netID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`
		INSERT INTO orders (user_id, plan_id, network_id, status, price_micro_usdt, expected_micro_usdt, pay_to_address, expires_at)
		VALUES (1, ?, ?, 'pending', 1000000, 1000001, 'TW', CURRENT_TIMESTAMP)`, p.ID, netID); err != nil {
		t.Fatal(err)
	}

	if err := s.DeletePlan(ctx, p.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("plan with orders: want ErrInUse, got %v", err)
	}
}

func TestNetworkCRUD(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	n, err := s.CreateNetwork(ctx, NetworkInput{
		Code: "TESTNET", DisplayName: "USDT (BSC)", Asset: "USDT",
		WalletAddress: "0xabc", ContractAddress: "0x55d3", Decimals: 18,
		RequiredConfs: 15, RPCURL: "https://bsc.example", PollSeconds: 30,
		Enabled: true, SortOrder: 2,
		APIKey: "key-1", SetAPIKey: true,
	})
	if err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}
	if n.Code != "TESTNET" || n.APIKey != "key-1" || n.Decimals != 18 {
		t.Fatalf("created network wrong: %+v", n)
	}

	// Duplicate code → ErrDuplicateCode.
	if _, err := s.CreateNetwork(ctx, NetworkInput{Code: "TESTNET", DisplayName: "dup", ContractAddress: "0x1", Decimals: 18}); !errors.Is(err, ErrDuplicateCode) {
		t.Errorf("want ErrDuplicateCode, got %v", err)
	}

	// Update without SetAPIKey keeps the stored key.
	n2, err := s.UpdateNetwork(ctx, n.ID, NetworkInput{
		DisplayName: "USDT (BSC v2)", Asset: "USDT",
		WalletAddress: "0xdef", ContractAddress: "0x55d3", Decimals: 18,
		RequiredConfs: 20, RPCURL: "https://bsc2.example", PollSeconds: 25,
		Enabled: false, SortOrder: 3,
	})
	if err != nil {
		t.Fatalf("UpdateNetwork: %v", err)
	}
	if n2.APIKey != "key-1" {
		t.Errorf("untouched update wiped api_key: %+v", n2)
	}
	if n2.WalletAddress != "0xdef" || n2.Enabled {
		t.Errorf("update not applied: %+v", n2)
	}

	// Update WITH SetAPIKey rotates it.
	n3, err := s.UpdateNetwork(ctx, n.ID, NetworkInput{
		DisplayName: "USDT (BSC v2)", Asset: "USDT",
		WalletAddress: "0xdef", ContractAddress: "0x55d3", Decimals: 18,
		RequiredConfs: 20, RPCURL: "https://bsc2.example", PollSeconds: 25,
		Enabled: false, SortOrder: 3,
		APIKey: "key-2", SetAPIKey: true,
	})
	if err != nil || n3.APIKey != "key-2" {
		t.Errorf("api key rotate failed: %+v %v", n3, err)
	}

	if err := s.DeleteNetwork(ctx, n.ID); err != nil {
		t.Fatalf("DeleteNetwork: %v", err)
	}
	if err := s.DeleteNetwork(ctx, n.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("double delete: want ErrNotFound, got %v", err)
	}
}

func TestDeleteNetwork_InUse(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	var netID int64
	if err := conn.QueryRow(`SELECT id FROM payment_networks WHERE code='TRC20'`).Scan(&netID); err != nil {
		t.Fatal(err)
	}
	// seen_tx references the network.
	if _, err := conn.Exec(`
		INSERT INTO seen_tx (network_id, tx_hash, to_address, amount_micro_usdt, block_ts)
		VALUES (?, 'tx', 'TW', 1, 1)`, netID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteNetwork(ctx, netID); !errors.Is(err, ErrInUse) {
		t.Errorf("network with seen_tx: want ErrInUse, got %v", err)
	}
}
