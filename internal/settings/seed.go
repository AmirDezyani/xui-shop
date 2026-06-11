// One-shot env -> DB settings seed. From Phase 3 the dashboard-edited
// settings row is authoritative; env vars only matter the FIRST time a
// Phase-3 binary boots against a database (fresh install or a Phase-2
// upgrade). After that boot the env values for these fields are
// ignored — by design, so a stale .env can never clobber dashboard
// edits on restart.

package settings

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
)

// SeedInput mirrors the env-derived settings fields (built from
// internal/config in main.go — settings must not import config).
type SeedInput struct {
	BotToken     string
	BotUsername  string
	XUIBaseURL   string
	XUISubURL    string
	XUIUsername  string
	XUIPassword  string
	XUIInboundID int

	TrialEnabled     bool
	TrialGB          int
	TrialDays        int
	TrialOncePerUser bool
}

// SeedFromEnv copies env values into the settings row exactly once per
// database, marked by env_seeded_at. Text fields are written only when
// non-empty (so an unset env var never blanks a column); trial fields
// are written unconditionally — the config loader's defaults equal the
// schema defaults, so that is a no-op unless the operator customised
// them. Returns true when this call performed the seed.
func SeedFromEnv(ctx context.Context, db *sql.DB, in SeedInput) (bool, error) {
	var seededAt sql.NullTime
	if err := db.QueryRowContext(ctx,
		`SELECT env_seeded_at FROM settings WHERE id = 1`,
	).Scan(&seededAt); err != nil {
		return false, fmt.Errorf("read seed marker: %w", err)
	}
	if seededAt.Valid {
		return false, nil
	}

	sets := []string{
		"trial_enabled = ?", "trial_gb = ?", "trial_days = ?", "trial_once_per_user = ?",
		"env_seeded_at = CURRENT_TIMESTAMP", "updated_at = CURRENT_TIMESTAMP",
	}
	args := []any{
		boolToInt(in.TrialEnabled), in.TrialGB, in.TrialDays, boolToInt(in.TrialOncePerUser),
	}
	seeded := []string{"trial_enabled", "trial_gb", "trial_days", "trial_once_per_user"}

	addText := func(col, val string) {
		if val == "" {
			return
		}
		sets = append(sets, col+" = ?")
		args = append(args, val)
		seeded = append(seeded, col)
	}
	addText("bot_token", in.BotToken)
	addText("bot_username", in.BotUsername)
	addText("xui_base_url", in.XUIBaseURL)
	addText("xui_sub_url", in.XUISubURL)
	addText("xui_username", in.XUIUsername)
	addText("xui_password", in.XUIPassword)
	if in.XUIInboundID > 0 {
		sets = append(sets, "xui_inbound_id = ?")
		args = append(args, in.XUIInboundID)
		seeded = append(seeded, "xui_inbound_id")
	}

	query := "UPDATE settings SET "
	for i, s := range sets {
		if i > 0 {
			query += ", "
		}
		query += s
	}
	query += " WHERE id = 1"
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		return false, fmt.Errorf("seed settings from env: %w", err)
	}
	// Field names only — values may be secrets.
	slog.Info("settings seeded from env", "fields", seeded)
	return true, nil
}
