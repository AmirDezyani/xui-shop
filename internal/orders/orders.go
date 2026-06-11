// Package orders owns the chain-agnostic order lifecycle. Every value
// in this package is in micro-USDT (1 USDT = 1_000_000) — chain-specific
// decimals were normalised by the ChainWatcher before any function here
// is called.
//
// State machine:
//
//	pending ──── on-chain match ────► paid ──── xui provision ────► provisioned
//	   │
//	   └──── expires_at passed ────► expired
//
// All transitions use conditional UPDATEs so concurrent watcher
// callbacks (and a retry from the bot's "I've paid" button) cannot
// double-fire.
package orders

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// uniqueAmountOffsetRange caps the per-order offset we add to the plan
// price. 10,000 values = up to 0.009999 USDT extra, which is invisible
// to users while supporting 10,000 concurrent pending orders per
// network. The partial unique index on orders(network_id, expected,
// status='pending') is the source of truth — if we exhaust the range,
// Create returns ErrUniqueAmountExhausted and the caller should ask
// the user to retry in a moment.
const uniqueAmountOffsetRange = 10_000

// Repo is the orders package's tiny "service" layer. It bundles the DB
// handle so callers don't pass it through every method. No interface
// here yet — there's only one implementation and the tests cover it
// directly against a real (in-memory) SQLite.
type Repo struct {
	db *sql.DB
}

func New(db *sql.DB) *Repo { return &Repo{db: db} }

// Order is the orders-row reshaped for callers.
type Order struct {
	ID                int64
	UserID            int64
	PlanID            int64
	NetworkID         int64
	Status            string
	PriceMicroUSDT    int64
	ExpectedMicroUSDT int64
	PayToAddress      string
	TxHash            string
	PaidAt            *time.Time
	ExpiresAt         time.Time
	CreatedAt         time.Time
}

// CreateInput is what callers pass to Create. Everything is required.
type CreateInput struct {
	UserID         int64
	PlanID         int64
	NetworkID      int64
	PriceMicroUSDT int64
	PayToAddress   string
	PaymentWindow  time.Duration // e.g. 30 * time.Minute
}

// Create inserts a new pending order. The expected_micro_usdt is
// price + random offset in [0, uniqueAmountOffsetRange); we retry on
// unique-constraint conflicts so concurrent buyers on the same network
// don't collide.
//
// Returns ErrUniqueAmountExhausted after enough retries.
func (r *Repo) Create(ctx context.Context, in CreateInput) (*Order, error) {
	if in.UserID == 0 || in.PlanID == 0 || in.NetworkID == 0 || in.PriceMicroUSDT <= 0 || in.PayToAddress == "" {
		return nil, errors.New("orders.Create: missing required field")
	}
	if in.PaymentWindow <= 0 {
		in.PaymentWindow = 30 * time.Minute
	}
	expiresAt := time.Now().Add(in.PaymentWindow).UTC()

	const maxAttempts = 50
	for attempt := 0; attempt < maxAttempts; attempt++ {
		offset, err := randOffset(uniqueAmountOffsetRange)
		if err != nil {
			return nil, fmt.Errorf("random offset: %w", err)
		}
		expected := in.PriceMicroUSDT + int64(offset)
		res, err := r.db.ExecContext(ctx, `
			INSERT INTO orders (
				user_id, plan_id, network_id, status,
				price_micro_usdt, expected_micro_usdt, pay_to_address,
				expires_at
			) VALUES (?, ?, ?, 'pending', ?, ?, ?, ?)
		`, in.UserID, in.PlanID, in.NetworkID, in.PriceMicroUSDT, expected, in.PayToAddress, expiresAt)
		if err != nil {
			if isUniqueViolation(err) {
				continue
			}
			return nil, fmt.Errorf("insert order: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("last insert id: %w", err)
		}
		return r.Get(ctx, id)
	}
	return nil, ErrUniqueAmountExhausted
}

// Get returns one order by id.
func (r *Repo) Get(ctx context.Context, id int64) (*Order, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, user_id, plan_id, network_id, status,
		       price_micro_usdt, expected_micro_usdt, pay_to_address,
		       COALESCE(tx_hash, ''), paid_at, expires_at, created_at
		FROM orders WHERE id = ?`, id)
	return scanOrder(row)
}

// FindPendingByAmount finds a pending order on `networkID` whose
// expected amount equals `amountMicro`. Returns (nil, ErrNoMatch) when
// no such order exists. Multiple matches are impossible by the partial
// unique index.
func (r *Repo) FindPendingByAmount(ctx context.Context, networkID int64, amountMicro int64) (*Order, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, user_id, plan_id, network_id, status,
		       price_micro_usdt, expected_micro_usdt, pay_to_address,
		       COALESCE(tx_hash, ''), paid_at, expires_at, created_at
		FROM orders
		WHERE network_id = ? AND expected_micro_usdt = ? AND status = 'pending'
		LIMIT 1`, networkID, amountMicro)
	o, err := scanOrder(row)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoMatch
	}
	return o, err
}

// FindExpiredByAmount finds the most recent EXPIRED order on
// `networkID` whose expected amount equals `amountMicro`. The watcher
// uses it to flag late payments (tx confirmed after the payment window
// closed) for operator review — strict policy: late payments are never
// auto-provisioned. Returns ErrNoMatch when no expired order carries
// that amount. Multiple hits are possible here (the partial unique
// index only covers pending), so we take the newest.
func (r *Repo) FindExpiredByAmount(ctx context.Context, networkID int64, amountMicro int64) (*Order, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, user_id, plan_id, network_id, status,
		       price_micro_usdt, expected_micro_usdt, pay_to_address,
		       COALESCE(tx_hash, ''), paid_at, expires_at, created_at
		FROM orders
		WHERE network_id = ? AND expected_micro_usdt = ? AND status = 'expired'
		ORDER BY id DESC
		LIMIT 1`, networkID, amountMicro)
	o, err := scanOrder(row)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoMatch
	}
	return o, err
}

// FormatMicroUSDT renders an integer micro-USDT value as a 6-decimal
// human-readable string, e.g. 2500004 → "2.500004". No trailing-zero
// trim: the exact precision is the payment-matching signature.
func FormatMicroUSDT(v int64) string {
	return fmt.Sprintf("%d.%06d", v/1_000_000, v%1_000_000)
}

// MarkPaidWithSeenTx atomically:
//  1. Records the tx in seen_tx (PK network_id, tx_hash). If the row
//     already exists we treat the payment as already processed and
//     return ErrAlreadySeen — the caller skips it.
//  2. Transitions the order pending → paid, recording tx_hash + paid_at.
//
// If `orderID == 0` we only record seen_tx (the tx didn't match any
// pending order). That still gets recorded so the next poll cycle
// doesn't reprocess it.
//
// Both operations live in the same transaction; partial application
// is impossible.
func (r *Repo) MarkPaidWithSeenTx(
	ctx context.Context,
	networkID int64,
	txHash, toAddress string,
	amountMicro int64,
	blockTs int64,
	orderID int64,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	_, err = tx.ExecContext(ctx, `
		INSERT INTO seen_tx (network_id, tx_hash, to_address, amount_micro_usdt, block_ts)
		VALUES (?, ?, ?, ?, ?)`,
		networkID, txHash, toAddress, amountMicro, blockTs)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrAlreadySeen
		}
		return fmt.Errorf("insert seen_tx: %w", err)
	}

	if orderID > 0 {
		res, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = 'paid', tx_hash = ?, paid_at = CURRENT_TIMESTAMP
			WHERE id = ? AND status = 'pending'`,
			txHash, orderID)
		if err != nil {
			return fmt.Errorf("mark paid: %w", err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			// Lost the race — the order moved out of pending (expired by
			// the sweeper, or another watcher already marked it paid).
			// seen_tx insert above is still valid; commit it so we never
			// reprocess this tx.
			if err := tx.Commit(); err != nil {
				return fmt.Errorf("commit: %w", err)
			}
			return ErrOrderNotPending
		}
	}
	return tx.Commit()
}

// MarkProvisioned transitions paid → provisioned. Idempotent: a no-op
// when the order is already provisioned. Returns ErrNotPaid if the
// order isn't in the 'paid' or 'provisioned' state (shouldn't happen
// in healthy operation).
func (r *Repo) MarkProvisioned(ctx context.Context, orderID int64) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE orders SET status = 'provisioned' WHERE id = ? AND status = 'paid'`,
		orderID)
	if err != nil {
		return fmt.Errorf("mark provisioned: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 1 {
		return nil
	}
	o, err := r.Get(ctx, orderID)
	if err != nil {
		return err
	}
	if o.Status == "provisioned" {
		return nil // idempotent success
	}
	return ErrNotPaid
}

// ExpirePending bulk-transitions pending orders whose expires_at has
// passed into 'expired'. Returns the count expired. Run periodically by
// the watcher supervisor.
func (r *Repo) ExpirePending(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE orders SET status = 'expired' WHERE status = 'pending' AND expires_at <= CURRENT_TIMESTAMP`)
	if err != nil {
		return 0, fmt.Errorf("expire pending: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListStuckPaid returns ids of orders sitting in 'paid' longer than
// olderThan — payment confirmed but provisioning failed (panel down,
// transient error). The watcher's retry sweeper feeds them back into
// the idempotent Provisioner. Oldest first, capped at limit.
//
// The cutoff is computed SQLite-side (datetime('now', '-N seconds'))
// so both comparison operands share CURRENT_TIMESTAMP's canonical
// 'YYYY-MM-DD HH:MM:SS' UTC format — binding a Go time.Time here would
// compare a differently-formatted string lexicographically.
func (r *Repo) ListStuckPaid(ctx context.Context, olderThan time.Duration, limit int) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id FROM orders
		WHERE status = 'paid'
		  AND paid_at IS NOT NULL
		  AND paid_at <= datetime('now', ?)
		ORDER BY paid_at ASC, id ASC
		LIMIT ?`,
		fmt.Sprintf("-%d seconds", int64(olderThan.Seconds())), limit)
	if err != nil {
		return nil, fmt.Errorf("list stuck paid: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan stuck paid: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LatestSeenBlockTs returns the highest block_ts recorded in seen_tx
// for the given network. The watcher uses it as the `sinceBlockTs`
// argument to ChainWatcher.FetchIncoming so we don't reprocess history
// on every poll. Returns 0 if no rows yet.
func (r *Repo) LatestSeenBlockTs(ctx context.Context, networkID int64) (int64, error) {
	var ts sql.NullInt64
	err := r.db.QueryRowContext(ctx,
		`SELECT MAX(block_ts) FROM seen_tx WHERE network_id = ?`,
		networkID,
	).Scan(&ts)
	if err != nil {
		return 0, fmt.Errorf("latest seen ts: %w", err)
	}
	if !ts.Valid {
		return 0, nil
	}
	return ts.Int64, nil
}

// Sentinel errors.
var (
	ErrNotFound              = errors.New("orders: order not found")
	ErrNoMatch               = errors.New("orders: no pending order matches amount")
	ErrAlreadySeen           = errors.New("orders: tx already in seen_tx")
	ErrOrderNotPending       = errors.New("orders: order not in pending state")
	ErrNotPaid               = errors.New("orders: order not in paid state")
	ErrUniqueAmountExhausted = errors.New("orders: could not find unique amount offset")
)

// rowScanner abstracts *sql.Row and *sql.Rows so scanOrder works for both.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanOrder(rs rowScanner) (*Order, error) {
	var (
		o            Order
		paidAt       sql.NullTime
		expiresAt    time.Time
		createdAt    time.Time
	)
	err := rs.Scan(
		&o.ID, &o.UserID, &o.PlanID, &o.NetworkID, &o.Status,
		&o.PriceMicroUSDT, &o.ExpectedMicroUSDT, &o.PayToAddress,
		&o.TxHash, &paidAt, &expiresAt, &createdAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan order: %w", err)
	}
	if paidAt.Valid {
		t := paidAt.Time
		o.PaidAt = &t
	}
	o.ExpiresAt = expiresAt
	o.CreatedAt = createdAt
	return &o, nil
}

// isUniqueViolation reports whether err is a SQLite UNIQUE-constraint
// failure. We string-match because modernc.org/sqlite returns a typed
// error whose Code() varies across versions; the message is stable.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}

// randOffset returns a uniformly random integer in [0, n). Reads 8
// bytes from crypto/rand and reduces mod n; the bias is negligible for
// n ≤ 10_000.
func randOffset(n int) (int, error) {
	if n <= 0 {
		return 0, errors.New("n must be > 0")
	}
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0, err
	}
	x := binary.BigEndian.Uint64(buf[:])
	return int(x % uint64(n)), nil
}
