package bot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// userRow is the bot's view of a row in the users table.
type userRow struct {
	ID           int64
	TgID         int64
	Language     string
	TrialClaimed bool
}

// upsertUser ensures a row exists for the Telegram user and refreshes
// the cached username. The unique key is tg_id.
func upsertUser(ctx context.Context, db *sql.DB, tgID int64, tgUsername, language string) (userRow, error) {
	if language == "" {
		language = "fa"
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (tg_id, tg_username, language)
		VALUES (?, ?, ?)
		ON CONFLICT(tg_id) DO UPDATE SET tg_username = excluded.tg_username
	`, tgID, tgUsername, language); err != nil {
		return userRow{}, fmt.Errorf("upsert user: %w", err)
	}
	var u userRow
	var claimed int64
	err := db.QueryRowContext(ctx,
		`SELECT id, tg_id, language, trial_claimed FROM users WHERE tg_id = ?`,
		tgID,
	).Scan(&u.ID, &u.TgID, &u.Language, &claimed)
	if err != nil {
		return userRow{}, fmt.Errorf("read user: %w", err)
	}
	u.TrialClaimed = claimed != 0
	return u, nil
}

// ErrTrialAlreadyClaimed is returned by claimTrial when the user already
// took their one allowed trial. Race-safe via the partial-condition UPDATE.
var ErrTrialAlreadyClaimed = errors.New("trial already claimed")

// claimTrial atomically marks the user's trial as claimed iff it wasn't
// already. SQLite turns the UPDATE...WHERE...trial_claimed=0 into a
// per-row CAS — concurrent double-taps from the same user can't both
// succeed.
//
// If provisioning later fails, callers can choose to release the claim
// (releaseTrial) — current design does NOT release, to keep the abuse
// vector closed (operator helps support if it was a real failure).
func claimTrial(ctx context.Context, db *sql.DB, userID int64) error {
	res, err := db.ExecContext(ctx,
		`UPDATE users SET trial_claimed = 1 WHERE id = ? AND trial_claimed = 0`,
		userID,
	)
	if err != nil {
		return fmt.Errorf("claim trial: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("claim trial rows: %w", err)
	}
	if n == 0 {
		return ErrTrialAlreadyClaimed
	}
	return nil
}

// releaseTrial undoes a claim. Used by tests; production code leaves
// failed-provision claims in place on purpose (see claimTrial comment).
func releaseTrial(ctx context.Context, db *sql.DB, userID int64) error {
	_, err := db.ExecContext(ctx,
		`UPDATE users SET trial_claimed = 0 WHERE id = ?`, userID)
	return err
}

// insertConfig records a successfully provisioned config so we can list
// the user's configs later. expiryTime is ms since epoch (0 = never) so
// it matches what 3x-ui stores.
func insertConfig(
	ctx context.Context,
	db *sql.DB,
	userID int64,
	kind, xuiEmail, xuiUUID, subID, vlessLink string,
	expiryMillis int64,
	totalGB int64,
) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO configs (user_id, order_id, kind, xui_email, xui_uuid, sub_id, vless_link, expiry_time, total_gb)
		VALUES (?, NULL, ?, ?, ?, ?, ?, ?, ?)
	`, userID, kind, xuiEmail, xuiUUID, subID, vlessLink, expiryMillis, totalGB)
	if err != nil {
		return fmt.Errorf("insert config: %w", err)
	}
	return nil
}

// nowUnixMillis returns the current time in milliseconds, used to
// compute 3x-ui-compatible expiryTime values.
func nowUnixMillis() int64 {
	return time.Now().UnixMilli()
}
