// Package settings reads operator-editable rows from the DB. In Phase 1
// the bot/xui config came from env vars; from Phase 2 onward, plans,
// payment networks, and the singleton `settings` row are DB-backed.
//
// The Store is read-mostly: the dashboard (Phase 3) does the writes,
// and the bot/watcher just call Get/List on each operation. We don't
// cache across calls — SQLite reads on a single-writer DB are cheap
// and this avoids stale-cache footguns when the operator edits via the
// dashboard.
package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Store is the read interface other packages depend on. Keeping it
// concrete (no interface) until a second implementation appears.
type Store struct {
	db *sql.DB
}

// New returns a Store backed by the given DB.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// Settings is the singleton row from the `settings` table. Fields not
// yet wired to behaviour in Phase 2 are still loaded — Phase 3
// surfaces them in the dashboard.
type Settings struct {
	BotToken          string
	BotUsername       string
	XUIBaseURL        string
	XUIUsername       string
	XUIPassword       string
	XUIInboundID      int
	XUISubPort        int
	XUISubURL         string
	XUISubPath        string
	TrialEnabled      bool
	TrialGB           int
	TrialDays         int
	TrialOncePerUser  bool
	CurrencyLabel     string
	PaymentWindowMin  int

	// SupportContact is shown by the bot's Support button; AdminTgID
	// receives operator alerts as bot DMs (0 = off). Both live-read,
	// dashboard-only — no env seed, no restart needed.
	SupportContact string
	AdminTgID      int64
}

// Get returns the singleton settings row. Always returns a row because
// migration 0001 seeds it.
func (s *Store) Get(ctx context.Context) (*Settings, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT
		    COALESCE(bot_token, ''), COALESCE(bot_username, ''),
		    COALESCE(xui_base_url, ''), COALESCE(xui_username, ''), COALESCE(xui_password, ''),
		    COALESCE(xui_inbound_id, 0), xui_sub_port, COALESCE(xui_sub_url, ''), xui_sub_path,
		    trial_enabled, trial_gb, trial_days, trial_once_per_user,
		    currency_label, payment_window_min,
		    support_contact, admin_tg_id
		FROM settings WHERE id = 1
	`)
	var (
		out                                 Settings
		trialEnabled, trialOnce             int64
	)
	if err := row.Scan(
		&out.BotToken, &out.BotUsername,
		&out.XUIBaseURL, &out.XUIUsername, &out.XUIPassword,
		&out.XUIInboundID, &out.XUISubPort, &out.XUISubURL, &out.XUISubPath,
		&trialEnabled, &out.TrialGB, &out.TrialDays, &trialOnce,
		&out.CurrencyLabel, &out.PaymentWindowMin,
		&out.SupportContact, &out.AdminTgID,
	); err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	out.TrialEnabled = trialEnabled != 0
	out.TrialOncePerUser = trialOnce != 0
	return &out, nil
}

// PaymentNetwork is one row from payment_networks.
type PaymentNetwork struct {
	ID              int64
	Code            string
	DisplayName     string
	Asset           string
	WalletAddress   string
	ContractAddress string
	Decimals        int
	RequiredConfs   int
	RPCURL          string
	APIKey          string
	PollSeconds     int
	Enabled         bool
	SortOrder       int
}

// ListEnabledNetworks returns all enabled payment networks ordered by
// sort_order then code. Used by the bot's network picker and by the
// watcher supervisor to spawn one goroutine per network.
func (s *Store) ListEnabledNetworks(ctx context.Context) ([]PaymentNetwork, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, code, display_name, asset,
		       wallet_address, contract_address, decimals, required_confs,
		       COALESCE(rpc_url, ''), COALESCE(api_key, ''),
		       poll_seconds, enabled, sort_order
		FROM payment_networks
		WHERE enabled = 1 AND wallet_address <> ''
		ORDER BY sort_order ASC, code ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	defer rows.Close()
	return scanNetworks(rows)
}

// ListAllNetworks returns enabled and disabled networks. Used by the
// dashboard CRUD (Phase 3).
func (s *Store) ListAllNetworks(ctx context.Context) ([]PaymentNetwork, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, code, display_name, asset,
		       wallet_address, contract_address, decimals, required_confs,
		       COALESCE(rpc_url, ''), COALESCE(api_key, ''),
		       poll_seconds, enabled, sort_order
		FROM payment_networks
		ORDER BY sort_order ASC, code ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	defer rows.Close()
	return scanNetworks(rows)
}

// GetNetwork returns one network by id.
func (s *Store) GetNetwork(ctx context.Context, id int64) (*PaymentNetwork, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, code, display_name, asset,
		       wallet_address, contract_address, decimals, required_confs,
		       COALESCE(rpc_url, ''), COALESCE(api_key, ''),
		       poll_seconds, enabled, sort_order
		FROM payment_networks WHERE id = ?`, id)
	var n PaymentNetwork
	var enabled int64
	if err := row.Scan(
		&n.ID, &n.Code, &n.DisplayName, &n.Asset,
		&n.WalletAddress, &n.ContractAddress, &n.Decimals, &n.RequiredConfs,
		&n.RPCURL, &n.APIKey, &n.PollSeconds, &enabled, &n.SortOrder,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("network %d: %w", id, ErrNotFound)
		}
		return nil, fmt.Errorf("get network: %w", err)
	}
	n.Enabled = enabled != 0
	return &n, nil
}

func scanNetworks(rows *sql.Rows) ([]PaymentNetwork, error) {
	var out []PaymentNetwork
	for rows.Next() {
		var n PaymentNetwork
		var enabled int64
		if err := rows.Scan(
			&n.ID, &n.Code, &n.DisplayName, &n.Asset,
			&n.WalletAddress, &n.ContractAddress, &n.Decimals, &n.RequiredConfs,
			&n.RPCURL, &n.APIKey, &n.PollSeconds, &enabled, &n.SortOrder,
		); err != nil {
			return nil, fmt.Errorf("scan network: %w", err)
		}
		n.Enabled = enabled != 0
		out = append(out, n)
	}
	return out, rows.Err()
}

// Plan is one row from `plans`.
type Plan struct {
	ID             int64
	Name           string
	Days           int
	GB             int
	DeviceLimit    int
	PriceMicroUSDT int64
	SortOrder      int
	Enabled        bool
}

// ListEnabledPlans returns all enabled plans, ordered for display.
func (s *Store) ListEnabledPlans(ctx context.Context) ([]Plan, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, days, gb, device_limit, price_micro_usdt, sort_order, enabled
		FROM plans WHERE enabled = 1
		ORDER BY sort_order ASC, price_micro_usdt ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer rows.Close()
	return scanPlans(rows)
}

// ListAllPlans returns every plan, enabled or not. Used by the
// dashboard plans editor.
func (s *Store) ListAllPlans(ctx context.Context) ([]Plan, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, days, gb, device_limit, price_micro_usdt, sort_order, enabled
		FROM plans
		ORDER BY sort_order ASC, price_micro_usdt ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer rows.Close()
	return scanPlans(rows)
}

// GetPlan returns a plan by id.
func (s *Store) GetPlan(ctx context.Context, id int64) (*Plan, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, days, gb, device_limit, price_micro_usdt, sort_order, enabled
		FROM plans WHERE id = ?`, id)
	var p Plan
	var enabled int64
	if err := row.Scan(&p.ID, &p.Name, &p.Days, &p.GB, &p.DeviceLimit, &p.PriceMicroUSDT, &p.SortOrder, &enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("plan %d: %w", id, ErrNotFound)
		}
		return nil, fmt.Errorf("get plan: %w", err)
	}
	p.Enabled = enabled != 0
	return &p, nil
}

func scanPlans(rows *sql.Rows) ([]Plan, error) {
	var out []Plan
	for rows.Next() {
		var p Plan
		var enabled int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Days, &p.GB, &p.DeviceLimit, &p.PriceMicroUSDT, &p.SortOrder, &enabled); err != nil {
			return nil, fmt.Errorf("scan plan: %w", err)
		}
		p.Enabled = enabled != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// ErrNotFound is returned by Get* methods when no row matches.
var ErrNotFound = errors.New("settings: not found")
