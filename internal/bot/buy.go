package bot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

// handleBuy lists enabled plans and prompts the user to pick one.
// Callback emitted on each plan button: "buy:p:<plan_id>".
func (b *Bot) handleBuy(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	plans, err := b.deps.Settings.ListEnabledPlans(ctx)
	if err != nil {
		slog.Error("list enabled plans", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}
	if len(plans) == 0 {
		b.sendText(ctx, chatID, b.loc.T("buy.no_plans"))
		return
	}

	rows := make([][]models.InlineKeyboardButton, 0, len(plans))
	for _, p := range plans {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: b.planButtonLabel(p), CallbackData: "buy:p:" + strconv.FormatInt(p.ID, 10)},
		})
	}
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        b.loc.T("buy.choose_plan"),
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}); err != nil {
		slog.Error("send plan list", "err", err)
	}
}

// handleBuyPickPlan handles "buy:p:<plan_id>". If only one payment
// network is enabled, jumps straight to invoice creation; otherwise
// asks the user to pick a network.
func (b *Bot) handleBuyPickPlan(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	planID, ok := parseTrailingID(cb.Data, "buy:p:")
	if !ok {
		return
	}
	plan, err := b.deps.Settings.GetPlan(ctx, planID)
	if err != nil {
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	nets, err := b.deps.Settings.ListEnabledNetworks(ctx)
	if err != nil {
		slog.Error("list enabled networks", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}
	if len(nets) == 0 {
		b.sendText(ctx, chatID, b.loc.T("buy.no_networks"))
		return
	}

	if len(nets) == 1 {
		b.createOrderAndSendInvoice(ctx, chatID, cb.From.ID, cb.From.Username, plan, nets[0])
		return
	}

	rows := make([][]models.InlineKeyboardButton, 0, len(nets))
	for _, n := range nets {
		rows = append(rows, []models.InlineKeyboardButton{
			{
				Text:         n.DisplayName,
				CallbackData: fmt.Sprintf("buy:pn:%d:%d", plan.ID, n.ID),
			},
		})
	}
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        b.loc.T("buy.choose_network"),
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}); err != nil {
		slog.Error("send network picker", "err", err)
	}
}

// handleBuyPickNetwork handles "buy:pn:<plan_id>:<network_id>" and
// creates the order + invoice.
func (b *Bot) handleBuyPickNetwork(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	rest := strings.TrimPrefix(cb.Data, "buy:pn:")
	parts := strings.Split(rest, ":")
	if len(parts) != 2 {
		return
	}
	planID, perr := strconv.ParseInt(parts[0], 10, 64)
	netID, nerr := strconv.ParseInt(parts[1], 10, 64)
	if perr != nil || nerr != nil {
		return
	}

	plan, err := b.deps.Settings.GetPlan(ctx, planID)
	if err != nil {
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}
	net, err := b.deps.Settings.GetNetwork(ctx, netID)
	if err != nil || !net.Enabled {
		b.sendText(ctx, chatID, b.loc.T("buy.no_networks"))
		return
	}
	b.createOrderAndSendInvoice(ctx, chatID, cb.From.ID, cb.From.Username, plan, *net)
}

// createOrderAndSendInvoice persists the order and renders the
// payment-instructions message with a recheck button.
func (b *Bot) createOrderAndSendInvoice(
	ctx context.Context,
	chatID int64,
	tgID int64,
	tgUsername string,
	plan *settings.Plan,
	net settings.PaymentNetwork,
) {
	user, err := upsertUser(ctx, b.deps.DB, tgID, tgUsername, "fa")
	if err != nil {
		slog.Error("upsert user on buy", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	// Payment window comes from the live settings row so a dashboard
	// edit applies to the next order without a restart. Falls back to
	// 30 minutes if the row is unreadable or the value is nonsensical.
	window := 30 * time.Minute
	if st, err := b.deps.Settings.Get(ctx); err != nil {
		slog.Warn("read settings for payment window; using default", "err", err)
	} else if st.PaymentWindowMin > 0 {
		window = time.Duration(st.PaymentWindowMin) * time.Minute
	}

	order, err := b.deps.Orders.Create(ctx, orders.CreateInput{
		UserID:         user.ID,
		PlanID:         plan.ID,
		NetworkID:      net.ID,
		PriceMicroUSDT: plan.PriceMicroUSDT,
		PayToAddress:   net.WalletAddress,
		PaymentWindow:  window,
	})
	if err != nil {
		slog.Error("create order", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	rem := int(time.Until(order.ExpiresAt).Minutes())
	if rem < 1 {
		rem = 1
	}
	invoice := b.loc.T("buy.invoice",
		order.ID, plan.Name, net.DisplayName,
		formatMicroUSDT(order.ExpectedMicroUSDT),
		net.WalletAddress, net.DisplayName, rem,
	)
	kb := &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: b.loc.T("buy.paid_button"), CallbackData: "buy:r:" + strconv.FormatInt(order.ID, 10)},
		}},
	}
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        invoice,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: kb,
	}); err != nil {
		slog.Error("send invoice", "err", err)
	}
}

// handleBuyRecheck handles the "I've paid" button. Nudges the
// per-network watcher to poll immediately. The bot doesn't directly
// know if the payment landed — the watcher will notify the user via
// the Notifier when provisioning completes. We just acknowledge the
// state to the user from the order's current status.
func (b *Bot) handleBuyRecheck(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	orderID, ok := parseTrailingID(cb.Data, "buy:r:")
	if !ok {
		return
	}
	order, err := b.deps.Orders.Get(ctx, orderID)
	if err != nil {
		if errors.Is(err, orders.ErrNotFound) {
			b.sendText(ctx, chatID, b.loc.T("errors.generic"))
			return
		}
		slog.Error("get order on recheck", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	// Sanity: only the buyer can recheck their own order.
	owner, err := tgIDForUserID(ctx, b.deps.DB, order.UserID)
	if err == nil && owner != cb.From.ID {
		b.sendText(ctx, chatID, b.loc.T("buy.order_not_yours"))
		return
	}

	switch order.Status {
	case "pending":
		if b.deps.Trigger != nil {
			b.deps.Trigger(order.NetworkID)
		}
		b.sendText(ctx, chatID, b.loc.T("buy.recheck_running"))
		// One short delay then a state-summary so the user gets
		// feedback even if the chain hasn't confirmed yet.
		time.Sleep(800 * time.Millisecond)
		fresh, _ := b.deps.Orders.Get(ctx, orderID)
		if fresh != nil && fresh.Status == "pending" {
			b.sendText(ctx, chatID, b.loc.T("buy.recheck_not_yet"))
		}
	case "paid", "provisioned":
		b.sendText(ctx, chatID, b.loc.T("buy.order_already_paid"))
	case "expired":
		b.sendText(ctx, chatID, b.loc.T("buy.order_expired"))
	default:
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
	}
}

// planButtonLabel renders a one-line label for a plan button in the
// list (Telegram inline buttons render newlines as spaces, so we cram
// the essentials in).
func (b *Bot) planButtonLabel(p settings.Plan) string {
	dur := b.loc.T("unit.days", p.Days)
	if p.Days == 0 {
		dur = b.loc.T("unit.never_expires")
	}
	gb := b.loc.T("unit.gb", p.GB)
	if p.GB == 0 {
		gb = b.loc.T("unit.unlimited")
	}
	return fmt.Sprintf("%s — %s • %s • %s USDT", p.Name, dur, gb, formatMicroUSDT(p.PriceMicroUSDT))
}

// ackCallback answers a callback query so Telegram stops the spinner.
// Used at the top of every callback handler.
func (b *Bot) ackCallback(ctx context.Context, id string) {
	_, _ = b.tg.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: id,
	})
}

// parseTrailingID extracts the integer suffix from data of the form
// "<prefix><id>". Returns (0, false) on a malformed value.
func parseTrailingID(data, prefix string) (int64, bool) {
	if !strings.HasPrefix(data, prefix) {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimPrefix(data, prefix), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// tgIDForUserID maps users.id back to tg_id. Inverse of upsertUser
// for the recheck handler's owner check.
func tgIDForUserID(ctx context.Context, db *sql.DB, userID int64) (int64, error) {
	var tg int64
	err := db.QueryRowContext(ctx, `SELECT tg_id FROM users WHERE id = ?`, userID).Scan(&tg)
	return tg, err
}

// formatMicroUSDT renders an integer micro-USDT value as a human-readable
// 6-decimal string, e.g. 2500004 → "2.500004". No trailing-zero trim:
// the precision matters for matching.
func formatMicroUSDT(v int64) string {
	whole := v / 1_000_000
	frac := v % 1_000_000
	return fmt.Sprintf("%d.%06d", whole, frac)
}
