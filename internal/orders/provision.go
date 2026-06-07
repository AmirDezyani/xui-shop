package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/notify"
	"github.com/AmirDezyani/xui-seller/internal/settings"
	"github.com/AmirDezyani/xui-seller/internal/xui"
)

// Provisioner runs the paid → provisioned transition: calls 3x-ui to
// add the client, persists a `configs` row, notifies the user, and
// flips the order's status. Idempotent: if the order is already
// provisioned (configs row exists) we resend the link instead of
// creating a duplicate 3x-ui client.
//
// Used by the watcher's payment-match path and by manual reconciliation.
type Provisioner struct {
	Repo     *Repo
	DB       *sql.DB
	XUI      *xui.Client
	Settings *settings.Store
	Notifier notify.Notifier

	// DisplayName goes into the vless link's # fragment so the user
	// sees a recognisable label in their VPN client (e.g. "MyVPN-Pro").
	DisplayName string
	// SubPath, if non-empty, makes the Provisioner prefer the panel's
	// subscription URL over a raw vless:// link.
	SubPath string
}

// Provision drives a paid order to provisioned. Safe to call repeatedly
// for the same order id — only the first call creates the 3x-ui client
// and the configs row; subsequent calls re-send the existing link.
//
// Caller is responsible for ensuring the order is in 'paid' or
// 'provisioned' state. Calling on a pending order returns an error
// (we never provision before payment is confirmed).
func (p *Provisioner) Provision(ctx context.Context, orderID int64) error {
	order, err := p.Repo.Get(ctx, orderID)
	if err != nil {
		return fmt.Errorf("get order: %w", err)
	}
	switch order.Status {
	case "paid", "provisioned":
		// ok, fall through
	case "pending":
		return errors.New("provision: order still pending")
	default:
		return fmt.Errorf("provision: order in unprovisionable state %q", order.Status)
	}

	plan, err := p.Settings.GetPlan(ctx, order.PlanID)
	if err != nil {
		return fmt.Errorf("load plan: %w", err)
	}
	st, err := p.Settings.Get(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	if st.XUIInboundID == 0 {
		return errors.New("provision: xui_inbound_id not set in settings")
	}

	// Reuse an existing configs row if any (idempotency).
	existing, err := lookupExistingConfig(ctx, p.DB, order.ID)
	if err != nil {
		return fmt.Errorf("lookup existing config: %w", err)
	}
	if existing != nil {
		// Idempotent path: re-send the link to the user.
		return p.deliver(ctx, order, plan, existing.VlessLink)
	}

	// Build the client identifiers up-front so a panel call that
	// "fails" with an empty body (3x-ui #3052/#3236) is still recoverable
	// by the verify-by-list step inside xui.Provision.
	tgID, err := tgIDForUser(ctx, p.DB, order.UserID)
	if err != nil {
		return fmt.Errorf("lookup tg_id: %w", err)
	}
	email, err := xui.NewEmail(tgID)
	if err != nil {
		return err
	}
	uuid, err := xui.NewUUID()
	if err != nil {
		return err
	}
	subID, err := xui.NewSubID()
	if err != nil {
		return err
	}

	totalBytes := uint64(plan.GB) * 1024 * 1024 * 1024 // 0 = unlimited
	var expiryMillis uint64
	if plan.Days > 0 {
		expiryMillis = uint64(time.Now().UnixMilli()) + uint64(plan.Days)*86_400_000
	}

	result, err := p.XUI.Provision(ctx, xui.ProvisionParams{
		InboundID:    uint(st.XUIInboundID),
		UUID:         uuid,
		Email:        email,
		SubID:        subID,
		TotalBytes:   totalBytes,
		ExpiryMillis: expiryMillis,
		LimitIP:      uint(plan.DeviceLimit),
	})
	if err != nil {
		// Operator alert; order stays in 'paid' so a retry sweeper can
		// pick it up later.
		_ = p.Notifier.NotifyOperator(ctx,
			fmt.Sprintf("provision FAILED for order %d (user_id=%d): %v", order.ID, order.UserID, err))
		return fmt.Errorf("xui provision: %w", err)
	}

	link := ""
	if p.SubPath != "" {
		link = p.XUI.SubscriptionLink(p.SubPath, result.SubID)
	}
	if link == "" {
		raw, vlErr := p.XUI.VLESSLink(result.Inbound, result.UUID, p.linkRemark(plan))
		if vlErr != nil {
			return fmt.Errorf("build vless link: %w", vlErr)
		}
		link = raw
	}

	if err := insertOrderConfig(
		ctx, p.DB, order.UserID, order.ID,
		result.Email, result.UUID, result.SubID, link,
		int64(expiryMillis), int64(plan.GB),
	); err != nil {
		return fmt.Errorf("insert config: %w", err)
	}
	if err := p.Repo.MarkProvisioned(ctx, order.ID); err != nil {
		return fmt.Errorf("mark provisioned: %w", err)
	}
	_ = p.Notifier.NotifyOperator(ctx,
		fmt.Sprintf("sale: order %d plan=%s amount=%d", order.ID, plan.Name, order.PriceMicroUSDT))

	return p.deliver(ctx, order, plan, link)
}

// deliver sends the link + QR to the user.
func (p *Provisioner) deliver(ctx context.Context, order *Order, plan *settings.Plan, link string) error {
	tgID, err := tgIDForUser(ctx, p.DB, order.UserID)
	if err != nil {
		return fmt.Errorf("lookup tg_id: %w", err)
	}
	qr, qrErr := xui.QRPNG(link, 512)
	if qrErr != nil {
		// Not fatal — try the link-only path.
		slog.Warn("qr encode failed; sending link only", "order_id", order.ID, "err", qrErr)
		qr = nil
	}
	caption := fmt.Sprintf("✅ Order #%d ready\n📦 %s\n", order.ID, plan.Name)
	if err := p.Notifier.NotifyConfigReady(ctx, tgID, caption, link, qr); err != nil {
		// We've already provisioned + recorded. Operator can see in
		// dashboard; logging is the safety net.
		slog.Error("notify config ready failed", "order_id", order.ID, "err", err)
		return fmt.Errorf("notify: %w", err)
	}
	return nil
}

func (p *Provisioner) linkRemark(plan *settings.Plan) string {
	name := p.DisplayName
	if name == "" {
		name = "xui-seller"
	}
	return name + "-" + plan.Name
}

// existingConfig is the subset of `configs` we need to re-send an order.
type existingConfig struct {
	VlessLink string
}

// lookupExistingConfig returns the configs row for an order, or nil
// when none exists yet.
func lookupExistingConfig(ctx context.Context, db *sql.DB, orderID int64) (*existingConfig, error) {
	var c existingConfig
	err := db.QueryRowContext(ctx,
		`SELECT vless_link FROM configs WHERE order_id = ? LIMIT 1`, orderID,
	).Scan(&c.VlessLink)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// tgIDForUser maps a users.id back to the Telegram tg_id for notify calls.
func tgIDForUser(ctx context.Context, db *sql.DB, userID int64) (int64, error) {
	var tgID int64
	err := db.QueryRowContext(ctx,
		`SELECT tg_id FROM users WHERE id = ?`, userID,
	).Scan(&tgID)
	return tgID, err
}

// insertOrderConfig writes a paid-config row tied to the given order.
func insertOrderConfig(
	ctx context.Context,
	db *sql.DB,
	userID, orderID int64,
	email, uuid, subID, link string,
	expiryMillis, totalGB int64,
) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO configs (user_id, order_id, kind, xui_email, xui_uuid, sub_id, vless_link, expiry_time, total_gb)
		VALUES (?, ?, 'paid', ?, ?, ?, ?, ?, ?)
	`, userID, orderID, email, uuid, subID, link, expiryMillis, totalGB)
	return err
}
