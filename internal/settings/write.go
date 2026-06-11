// Write methods for the dashboard API. Phase 3 makes the DB the source
// of truth for operator config; these are the only places that mutate
// the settings/plans/payment_networks tables.

package settings

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Write-side sentinel errors.
var (
	// ErrInUse is returned by Delete* when other rows reference the
	// target (orders pointing at a plan/network). The dashboard tells
	// the operator to disable instead.
	ErrInUse = errors.New("settings: row is referenced by existing data")
	// ErrDuplicateCode is returned by CreateNetwork when the network
	// code already exists.
	ErrDuplicateCode = errors.New("settings: network code already exists")
)

// UpdateSettingsInput carries every dashboard-editable settings field.
// Secrets are applied only when their Set* flag is true — an untouched
// (empty) form field must never wipe a stored secret.
type UpdateSettingsInput struct {
	BotUsername      string
	XUIBaseURL       string
	XUIUsername      string
	XUIInboundID     int
	XUISubURL        string
	XUISubPath       string
	TrialEnabled     bool
	TrialGB          int
	TrialDays        int
	TrialOncePerUser bool
	CurrencyLabel    string
	PaymentWindowMin int
	SupportContact   string
	AdminTgID        int64

	BotToken       string
	SetBotToken    bool
	XUIPassword    string
	SetXUIPassword bool
}

// UpdateSettings writes the singleton settings row (id=1) in one
// UPDATE. Validation belongs to the API layer; this only guarantees
// the keep-secret semantics.
func (s *Store) UpdateSettings(ctx context.Context, in UpdateSettingsInput) error {
	sets := []string{
		"bot_username = ?", "xui_base_url = ?", "xui_username = ?",
		"xui_inbound_id = ?", "xui_sub_url = ?", "xui_sub_path = ?",
		"trial_enabled = ?", "trial_gb = ?", "trial_days = ?", "trial_once_per_user = ?",
		"currency_label = ?", "payment_window_min = ?",
		"support_contact = ?", "admin_tg_id = ?",
	}
	args := []any{
		in.BotUsername, in.XUIBaseURL, in.XUIUsername,
		in.XUIInboundID, in.XUISubURL, in.XUISubPath,
		boolToInt(in.TrialEnabled), in.TrialGB, in.TrialDays, boolToInt(in.TrialOncePerUser),
		in.CurrencyLabel, in.PaymentWindowMin,
		in.SupportContact, in.AdminTgID,
	}
	if in.SetBotToken {
		sets = append(sets, "bot_token = ?")
		args = append(args, in.BotToken)
	}
	if in.SetXUIPassword {
		sets = append(sets, "xui_password = ?")
		args = append(args, in.XUIPassword)
	}
	sets = append(sets, "updated_at = CURRENT_TIMESTAMP")

	query := "UPDATE settings SET " + strings.Join(sets, ", ") + " WHERE id = 1"
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("update settings: %w", err)
	}
	return nil
}

// PlanInput is the dashboard's create/update payload for a plan.
type PlanInput struct {
	Name           string
	Days           int
	GB             int
	DeviceLimit    int
	PriceMicroUSDT int64
	SortOrder      int
	Enabled        bool
}

// CreatePlan inserts a plan and returns the stored row.
func (s *Store) CreatePlan(ctx context.Context, in PlanInput) (*Plan, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO plans (name, days, gb, device_limit, price_micro_usdt, sort_order, enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.Name, in.Days, in.GB, in.DeviceLimit, in.PriceMicroUSDT, in.SortOrder, boolToInt(in.Enabled))
	if err != nil {
		return nil, fmt.Errorf("insert plan: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("plan insert id: %w", err)
	}
	return s.GetPlan(ctx, id)
}

// UpdatePlan overwrites a plan and returns the stored row.
func (s *Store) UpdatePlan(ctx context.Context, id int64, in PlanInput) (*Plan, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE plans SET name = ?, days = ?, gb = ?, device_limit = ?,
		       price_micro_usdt = ?, sort_order = ?, enabled = ?
		WHERE id = ?`,
		in.Name, in.Days, in.GB, in.DeviceLimit, in.PriceMicroUSDT, in.SortOrder, boolToInt(in.Enabled), id)
	if err != nil {
		return nil, fmt.Errorf("update plan: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("plan %d: %w", id, ErrNotFound)
	}
	return s.GetPlan(ctx, id)
}

// DeletePlan removes a plan. Plans referenced by orders return ErrInUse
// (disable them instead — history must stay intact).
func (s *Store) DeletePlan(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM plans WHERE id = ?`, id)
	if err != nil {
		if isFKViolation(err) {
			return ErrInUse
		}
		return fmt.Errorf("delete plan: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("plan %d: %w", id, ErrNotFound)
	}
	return nil
}

// NetworkInput is the dashboard's create/update payload for a payment
// network. APIKey follows the same keep-when-unset rule as settings
// secrets: applied only when SetAPIKey is true.
type NetworkInput struct {
	Code            string
	DisplayName     string
	Asset           string
	WalletAddress   string
	ContractAddress string
	Decimals        int
	RequiredConfs   int
	RPCURL          string
	PollSeconds     int
	Enabled         bool
	SortOrder       int

	APIKey    string
	SetAPIKey bool
}

// CreateNetwork inserts a payment network row. The API key is written
// as submitted (a fresh row has no stored secret to preserve).
func (s *Store) CreateNetwork(ctx context.Context, in NetworkInput) (*PaymentNetwork, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO payment_networks
		    (code, display_name, asset, wallet_address, contract_address,
		     decimals, required_confs, rpc_url, api_key, poll_seconds, enabled, sort_order)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Code, in.DisplayName, in.Asset, in.WalletAddress, in.ContractAddress,
		in.Decimals, in.RequiredConfs, in.RPCURL, in.APIKey, in.PollSeconds,
		boolToInt(in.Enabled), in.SortOrder)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicateCode
		}
		return nil, fmt.Errorf("insert network: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("network insert id: %w", err)
	}
	return s.GetNetwork(ctx, id)
}

// UpdateNetwork overwrites a network row. Code is immutable after
// creation (it is the registry key watchers are built from); the API
// layer never sends it here.
func (s *Store) UpdateNetwork(ctx context.Context, id int64, in NetworkInput) (*PaymentNetwork, error) {
	sets := []string{
		"display_name = ?", "asset = ?", "wallet_address = ?", "contract_address = ?",
		"decimals = ?", "required_confs = ?", "rpc_url = ?", "poll_seconds = ?",
		"enabled = ?", "sort_order = ?",
	}
	args := []any{
		in.DisplayName, in.Asset, in.WalletAddress, in.ContractAddress,
		in.Decimals, in.RequiredConfs, in.RPCURL, in.PollSeconds,
		boolToInt(in.Enabled), in.SortOrder,
	}
	if in.SetAPIKey {
		sets = append(sets, "api_key = ?")
		args = append(args, in.APIKey)
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx,
		"UPDATE payment_networks SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return nil, fmt.Errorf("update network: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("network %d: %w", id, ErrNotFound)
	}
	return s.GetNetwork(ctx, id)
}

// DeleteNetwork removes a network row. Networks referenced by orders or
// seen_tx return ErrInUse.
func (s *Store) DeleteNetwork(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM payment_networks WHERE id = ?`, id)
	if err != nil {
		if isFKViolation(err) {
			return ErrInUse
		}
		return fmt.Errorf("delete network: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("network %d: %w", id, ErrNotFound)
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isUniqueViolation / isFKViolation string-match because
// modernc.org/sqlite's typed error codes vary across versions; the
// messages are stable. Same idiom as internal/orders.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}

func isFKViolation(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}
