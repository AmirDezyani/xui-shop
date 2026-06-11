package api

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Hand-written presentation SQL for the dashboard's read endpoints.
// These shapes (JOINed display fields, filters, pagination) are
// dashboard-only, so they live here rather than in the domain
// packages.

type userItem struct {
	ID           int64     `json:"id"`
	TgID         int64     `json:"tg_id"`
	TgUsername   string    `json:"tg_username"`
	Language     string    `json:"language"`
	TrialClaimed bool      `json:"trial_claimed"`
	CreatedAt    time.Time `json:"created_at"`
	ConfigsCount int       `json:"configs_count"`
}

// listUsers searches by exact tg_id when q is numeric, otherwise by
// username substring.
func listUsers(ctx context.Context, db *sql.DB, q string, limit, offset int) ([]userItem, int64, error) {
	where, args := "", []any{}
	if q != "" {
		if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			where = "WHERE u.tg_id = ?"
			args = append(args, id)
		} else {
			where = "WHERE u.tg_username LIKE ?"
			args = append(args, "%"+q+"%")
		}
	}

	var total int64
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users u "+where, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT u.id, u.tg_id, COALESCE(u.tg_username, ''), u.language, u.trial_claimed, u.created_at,
		       (SELECT COUNT(*) FROM configs c WHERE c.user_id = u.id)
		FROM users u `+where+`
		ORDER BY u.id DESC
		LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var out []userItem
	for rows.Next() {
		var u userItem
		var claimed int64
		if err := rows.Scan(&u.ID, &u.TgID, &u.TgUsername, &u.Language, &claimed, &u.CreatedAt, &u.ConfigsCount); err != nil {
			return nil, 0, fmt.Errorf("scan user: %w", err)
		}
		u.TrialClaimed = claimed != 0
		out = append(out, u)
	}
	return out, total, rows.Err()
}

type orderItem struct {
	ID                int64      `json:"id"`
	UserID            int64      `json:"user_id"`
	TgID              int64      `json:"tg_id"`
	TgUsername        string     `json:"tg_username"`
	PlanID            int64      `json:"plan_id"`
	PlanName          string     `json:"plan_name"`
	NetworkID         int64      `json:"network_id"`
	NetworkCode       string     `json:"network_code"`
	Status            string     `json:"status"`
	PriceMicroUSDT    int64      `json:"price_micro_usdt"`
	ExpectedMicroUSDT int64      `json:"expected_micro_usdt"`
	PayToAddress      string     `json:"pay_to_address"`
	TxHash            string     `json:"tx_hash"`
	PaidAt            *time.Time `json:"paid_at"`
	ExpiresAt         time.Time  `json:"expires_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

type orderFilter struct {
	Status    string
	NetworkID int64
	UserID    int64
}

func listOrders(ctx context.Context, db *sql.DB, f orderFilter, limit, offset int) ([]orderItem, int64, error) {
	var conds []string
	var args []any
	if f.Status != "" {
		conds = append(conds, "o.status = ?")
		args = append(args, f.Status)
	}
	if f.NetworkID > 0 {
		conds = append(conds, "o.network_id = ?")
		args = append(args, f.NetworkID)
	}
	if f.UserID > 0 {
		conds = append(conds, "o.user_id = ?")
		args = append(args, f.UserID)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM orders o "+where, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count orders: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT o.id, o.user_id, u.tg_id, COALESCE(u.tg_username, ''),
		       o.plan_id, p.name, o.network_id, n.code,
		       o.status, o.price_micro_usdt, o.expected_micro_usdt, o.pay_to_address,
		       COALESCE(o.tx_hash, ''), o.paid_at, o.expires_at, o.created_at
		FROM orders o
		JOIN users u            ON u.id = o.user_id
		JOIN plans p            ON p.id = o.plan_id
		JOIN payment_networks n ON n.id = o.network_id
		`+where+`
		ORDER BY o.id DESC
		LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()

	var out []orderItem
	for rows.Next() {
		var o orderItem
		var paidAt sql.NullTime
		if err := rows.Scan(
			&o.ID, &o.UserID, &o.TgID, &o.TgUsername,
			&o.PlanID, &o.PlanName, &o.NetworkID, &o.NetworkCode,
			&o.Status, &o.PriceMicroUSDT, &o.ExpectedMicroUSDT, &o.PayToAddress,
			&o.TxHash, &paidAt, &o.ExpiresAt, &o.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan order: %w", err)
		}
		if paidAt.Valid {
			t := paidAt.Time
			o.PaidAt = &t
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

type configItem struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"user_id"`
	TgID       int64      `json:"tg_id"`
	TgUsername string     `json:"tg_username"`
	OrderID    *int64     `json:"order_id"`
	Kind       string     `json:"kind"`
	XUIEmail   string     `json:"xui_email"`
	SubID      string     `json:"sub_id"`
	VlessLink  string     `json:"vless_link"`
	ExpiryTime int64      `json:"expiry_time"` // ms epoch; 0 = never
	TotalGB    int64      `json:"total_gb"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

type configFilter struct {
	UserID int64
	Kind   string
}

func listConfigs(ctx context.Context, db *sql.DB, f configFilter, limit, offset int) ([]configItem, int64, error) {
	var conds []string
	var args []any
	if f.UserID > 0 {
		conds = append(conds, "c.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Kind != "" {
		conds = append(conds, "c.kind = ?")
		args = append(args, f.Kind)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM configs c "+where, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count configs: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT c.id, c.user_id, u.tg_id, COALESCE(u.tg_username, ''),
		       c.order_id, c.kind, c.xui_email, COALESCE(c.sub_id, ''), c.vless_link,
		       COALESCE(c.expiry_time, 0), COALESCE(c.total_gb, 0), c.created_at, c.revoked_at
		FROM configs c
		JOIN users u ON u.id = c.user_id
		`+where+`
		ORDER BY c.id DESC
		LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list configs: %w", err)
	}
	defer rows.Close()

	var out []configItem
	for rows.Next() {
		var c configItem
		var orderID sql.NullInt64
		var revokedAt sql.NullTime
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.TgID, &c.TgUsername,
			&orderID, &c.Kind, &c.XUIEmail, &c.SubID, &c.VlessLink,
			&c.ExpiryTime, &c.TotalGB, &c.CreatedAt, &revokedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan config: %w", err)
		}
		if orderID.Valid {
			v := orderID.Int64
			c.OrderID = &v
		}
		if revokedAt.Valid {
			t := revokedAt.Time
			c.RevokedAt = &t
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// txItem is one seen_tx row joined with its network and (when the
// hash matched) the order it paid. The Transactions tab is the
// dashboard surface for the watcher's unmatched/late-payment alerts.
type txItem struct {
	NetworkID       int64     `json:"network_id"`
	NetworkCode     string    `json:"network_code"`
	TxHash          string    `json:"tx_hash"`
	ToAddress       string    `json:"to_address"`
	AmountMicroUSDT int64     `json:"amount_micro_usdt"`
	BlockTs         int64     `json:"block_ts"`
	ProcessedAt     time.Time `json:"processed_at"`
	OrderID         *int64    `json:"order_id"`
	OrderStatus     string    `json:"order_status"`
}

func listTransactions(ctx context.Context, db *sql.DB, networkID int64, limit, offset int) ([]txItem, int64, error) {
	where, args := "", []any{}
	if networkID > 0 {
		where = "WHERE t.network_id = ?"
		args = append(args, networkID)
	}

	var total int64
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM seen_tx t "+where, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count seen_tx: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT t.network_id, n.code, t.tx_hash, t.to_address, t.amount_micro_usdt,
		       t.block_ts, t.processed_at, o.id, COALESCE(o.status, '')
		FROM seen_tx t
		JOIN payment_networks n ON n.id = t.network_id
		LEFT JOIN orders o ON o.network_id = t.network_id AND o.tx_hash = t.tx_hash
		`+where+`
		ORDER BY t.processed_at DESC, t.tx_hash ASC
		LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list seen_tx: %w", err)
	}
	defer rows.Close()

	var out []txItem
	for rows.Next() {
		var t txItem
		var orderID sql.NullInt64
		if err := rows.Scan(
			&t.NetworkID, &t.NetworkCode, &t.TxHash, &t.ToAddress, &t.AmountMicroUSDT,
			&t.BlockTs, &t.ProcessedAt, &orderID, &t.OrderStatus,
		); err != nil {
			return nil, 0, fmt.Errorf("scan seen_tx: %w", err)
		}
		if orderID.Valid {
			v := orderID.Int64
			t.OrderID = &v
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

type recentOrder struct {
	ID             int64      `json:"id"`
	TgID           int64      `json:"tg_id"`
	TgUsername     string     `json:"tg_username"`
	PlanName       string     `json:"plan_name"`
	NetworkCode    string     `json:"network_code"`
	PriceMicroUSDT int64      `json:"price_micro_usdt"`
	PaidAt         *time.Time `json:"paid_at"`
}

type statsResponse struct {
	RevenueTodayMicroUSDT int64         `json:"revenue_today_micro_usdt"`
	Revenue7dMicroUSDT    int64         `json:"revenue_7d_micro_usdt"`
	Revenue30dMicroUSDT   int64         `json:"revenue_30d_micro_usdt"`
	UsersTotal            int64         `json:"users_total"`
	ConfigsActive         int64         `json:"configs_active"`
	OrdersPending         int64         `json:"orders_pending"`
	TrialClaimedCount     int64         `json:"trial_claimed_count"`
	TrialConvertedCount   int64         `json:"trial_converted_count"`
	RecentOrders          []recentOrder `json:"recent_orders"`
}

func readStats(ctx context.Context, db *sql.DB) (*statsResponse, error) {
	var out statsResponse
	now := time.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	revenue := func(since time.Time) (int64, error) {
		var v sql.NullInt64
		err := db.QueryRowContext(ctx, `
			SELECT SUM(price_micro_usdt) FROM orders
			WHERE status IN ('paid', 'provisioned') AND paid_at >= ?`, since,
		).Scan(&v)
		if err != nil {
			return 0, err
		}
		return v.Int64, nil
	}

	var err error
	if out.RevenueTodayMicroUSDT, err = revenue(dayStart); err != nil {
		return nil, fmt.Errorf("revenue today: %w", err)
	}
	if out.Revenue7dMicroUSDT, err = revenue(now.Add(-7 * 24 * time.Hour)); err != nil {
		return nil, fmt.Errorf("revenue 7d: %w", err)
	}
	if out.Revenue30dMicroUSDT, err = revenue(now.Add(-30 * 24 * time.Hour)); err != nil {
		return nil, fmt.Errorf("revenue 30d: %w", err)
	}

	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&out.UsersTotal); err != nil {
		return nil, fmt.Errorf("users total: %w", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM configs
		WHERE revoked_at IS NULL
		  AND (expiry_time IS NULL OR expiry_time = 0 OR expiry_time > ?)`,
		now.UnixMilli(),
	).Scan(&out.ConfigsActive); err != nil {
		return nil, fmt.Errorf("configs active: %w", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM orders WHERE status = 'pending'`,
	).Scan(&out.OrdersPending); err != nil {
		return nil, fmt.Errorf("orders pending: %w", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE trial_claimed = 1`,
	).Scan(&out.TrialClaimedCount); err != nil {
		return nil, fmt.Errorf("trial claimed: %w", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT u.id) FROM users u
		JOIN orders o ON o.user_id = u.id
		WHERE u.trial_claimed = 1 AND o.status IN ('paid', 'provisioned')`,
	).Scan(&out.TrialConvertedCount); err != nil {
		return nil, fmt.Errorf("trial converted: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT o.id, u.tg_id, COALESCE(u.tg_username, ''), p.name, n.code, o.price_micro_usdt, o.paid_at
		FROM orders o
		JOIN users u            ON u.id = o.user_id
		JOIN plans p            ON p.id = o.plan_id
		JOIN payment_networks n ON n.id = o.network_id
		WHERE o.status IN ('paid', 'provisioned')
		ORDER BY o.paid_at DESC
		LIMIT 10`)
	if err != nil {
		return nil, fmt.Errorf("recent orders: %w", err)
	}
	defer rows.Close()
	out.RecentOrders = []recentOrder{}
	for rows.Next() {
		var ro recentOrder
		var paidAt sql.NullTime
		if err := rows.Scan(&ro.ID, &ro.TgID, &ro.TgUsername, &ro.PlanName, &ro.NetworkCode, &ro.PriceMicroUSDT, &paidAt); err != nil {
			return nil, fmt.Errorf("scan recent order: %w", err)
		}
		if paidAt.Valid {
			t := paidAt.Time
			ro.PaidAt = &t
		}
		out.RecentOrders = append(out.RecentOrders, ro)
	}
	return &out, rows.Err()
}
