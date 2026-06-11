package settings

import (
	"context"
	"testing"
)

func TestSeedFromEnv_FirstBootSeedsNonEmptyFields(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	seeded, err := SeedFromEnv(ctx, conn, SeedInput{
		BotToken:         "tok-123",
		XUIBaseURL:       "https://panel.example.com:54321",
		XUIUsername:      "admin",
		XUIPassword:      "pw",
		XUIInboundID:     7,
		TrialEnabled:     false, // customised away from the schema default
		TrialGB:          5,
		TrialDays:        1,
		TrialOncePerUser: true,
	})
	if err != nil {
		t.Fatalf("SeedFromEnv: %v", err)
	}
	if !seeded {
		t.Fatal("first call must seed")
	}

	got, err := s.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.BotToken != "tok-123" || got.XUIBaseURL != "https://panel.example.com:54321" ||
		got.XUIUsername != "admin" || got.XUIPassword != "pw" || got.XUIInboundID != 7 {
		t.Errorf("text fields not seeded: %+v", got)
	}
	if got.TrialEnabled || got.TrialGB != 5 || got.TrialDays != 1 {
		t.Errorf("trial fields not seeded: %+v", got)
	}
	// Unset env fields must not blank anything (bot_username stays NULL/'').
	if got.BotUsername != "" || got.XUISubURL != "" {
		t.Errorf("unset env fields should stay empty: %+v", got)
	}
}

func TestSeedFromEnv_SecondCallIsNoOp(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)
	s := New(conn)

	if _, err := SeedFromEnv(ctx, conn, SeedInput{BotToken: "first", TrialEnabled: true, TrialGB: 1, TrialDays: 3, TrialOncePerUser: true}); err != nil {
		t.Fatal(err)
	}
	// Simulate a dashboard edit, then a restart with DIFFERENT env.
	if err := s.UpdateSettings(ctx, UpdateSettingsInput{
		TrialEnabled: true, TrialGB: 1, TrialDays: 3, TrialOncePerUser: true,
		CurrencyLabel: "USDT", PaymentWindowMin: 30,
		BotToken: "dashboard-edit", SetBotToken: true,
	}); err != nil {
		t.Fatal(err)
	}

	seeded, err := SeedFromEnv(ctx, conn, SeedInput{BotToken: "stale-env-token", TrialEnabled: true, TrialGB: 9, TrialDays: 9, TrialOncePerUser: true})
	if err != nil {
		t.Fatal(err)
	}
	if seeded {
		t.Fatal("second SeedFromEnv must be a no-op")
	}
	got, _ := s.Get(ctx)
	if got.BotToken != "dashboard-edit" {
		t.Errorf("stale env clobbered a dashboard edit: token = %q", got.BotToken)
	}
	if got.TrialGB == 9 {
		t.Errorf("stale env clobbered trial settings")
	}
}

func TestSeedFromEnv_EmptyEnvStillSetsMarker(t *testing.T) {
	ctx := context.Background()
	conn := newTestDB(t)

	seeded, err := SeedFromEnv(ctx, conn, SeedInput{TrialEnabled: true, TrialGB: 1, TrialDays: 3, TrialOncePerUser: true})
	if err != nil || !seeded {
		t.Fatalf("seed: %v %v", seeded, err)
	}
	// Marker set → second call no-ops even though nothing was written.
	seeded, err = SeedFromEnv(ctx, conn, SeedInput{BotToken: "late-arrival"})
	if err != nil || seeded {
		t.Fatalf("marker should block re-seed: %v %v", seeded, err)
	}
	got, _ := New(conn).Get(ctx)
	if got.BotToken != "" {
		t.Errorf("env value after first boot must be ignored, got %q", got.BotToken)
	}
}
