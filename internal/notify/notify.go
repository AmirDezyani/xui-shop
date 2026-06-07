// Package notify defines the small interface that order/payment code
// uses to push messages to users and the operator. Splitting this out
// of the bot package lets orders/provisioning depend on a tiny
// boundary without dragging in Telegram or pulling the bot in
// transitively. The bot package implements it; tests use Noop.
package notify

import "context"

// Notifier is the surface other packages depend on. Implementations
// own the transport (Telegram in production, no-op in tests).
type Notifier interface {
	// NotifyConfigReady delivers a freshly-provisioned VLESS link to a
	// user. caption is a short summary (data cap, expiry); the
	// implementation decides how to render it (message + QR photo for
	// Telegram). Should be best-effort: an error from this call must
	// not roll back the on-chain payment or the provisioned config.
	NotifyConfigReady(ctx context.Context, tgID int64, caption, link string, qrPNG []byte) error

	// NotifyOperator pushes an operator-facing alert (sale,
	// underpayment, provisioning failure). Implementation MAY drop or
	// rate-limit — the operator's primary signal is the dashboard.
	NotifyOperator(ctx context.Context, message string) error
}

// Noop discards everything. Use in tests and in modes where the bot
// isn't running (api-only, watcher-only with a separate notification
// channel).
type Noop struct{}

// NotifyConfigReady implements Notifier.
func (Noop) NotifyConfigReady(context.Context, int64, string, string, []byte) error { return nil }

// NotifyOperator implements Notifier.
func (Noop) NotifyOperator(context.Context, string) error { return nil }
