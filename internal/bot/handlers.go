package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AmirDezyani/xui-seller/internal/xui"
)

// handleDefault catches updates that no specific handler matched. Useful
// during development; in production this stays quiet at debug level.
func (b *Bot) handleDefault(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	if update == nil || update.Message == nil {
		return
	}
	slog.Debug("unhandled message", "text", update.Message.Text, "chat_id", update.Message.Chat.ID)
}

// handleStart handles /start: ensures the user exists in our DB and
// shows the main menu.
func (b *Bot) handleStart(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	if update == nil || update.Message == nil {
		return
	}
	from := update.Message.From
	if from == nil {
		return
	}
	if _, err := upsertUser(ctx, b.deps.DB, from.ID, from.Username, "fa"); err != nil {
		slog.Error("upsert user on /start", "tg_id", from.ID, "err", err)
		b.sendText(ctx, update.Message.Chat.ID, b.loc.T("errors.generic"))
		return
	}
	b.sendMenu(ctx, update.Message.Chat.ID, b.loc.T("welcome"))
}

// handleTrial handles the "free trial" callback button. Race-safe: the
// atomic claim happens BEFORE provisioning, so double-taps can't yield
// two trial configs. If provisioning fails, we deliberately keep the
// claim in place (rather than release) — the operator can intervene
// manually; abuse via repeated failures is prevented.
func (b *Bot) handleTrial(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	from := cb.From

	// Always answer the callback so the spinner stops.
	defer func() {
		_, _ = b.tg.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
			CallbackQueryID: cb.ID,
		})
	}()

	if !b.deps.Config.TrialEnabled {
		b.sendText(ctx, chatID, b.loc.T("trial.disabled"))
		return
	}

	user, err := upsertUser(ctx, b.deps.DB, from.ID, from.Username, "fa")
	if err != nil {
		slog.Error("upsert user on trial", "tg_id", from.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	if b.deps.Config.TrialOncePerUser {
		if err := claimTrial(ctx, b.deps.DB, user.ID); err != nil {
			if errors.Is(err, ErrTrialAlreadyClaimed) {
				b.sendText(ctx, chatID, b.loc.T("trial.already_claimed"))
				return
			}
			slog.Error("claim trial", "user_id", user.ID, "err", err)
			b.sendText(ctx, chatID, b.loc.T("errors.generic"))
			return
		}
	}

	// Tell the user we're working on it before the panel call (which can
	// take a few seconds with retries).
	b.sendText(ctx, chatID, b.loc.T("trial.provisioning"))

	if err := b.provisionTrialAndDeliver(ctx, chatID, user); err != nil {
		slog.Error("provision trial", "user_id", user.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("trial.failed"))
		return
	}
}

// provisionTrialAndDeliver runs the steps that can fail: 3x-ui call,
// VLESS link build, DB insert, message + photo. Each step is logged on
// failure with the user_id so the operator can correlate.
func (b *Bot) provisionTrialAndDeliver(ctx context.Context, chatID int64, user userRow) error {
	cfg := b.deps.Config
	email, err := xui.NewEmail(user.TgID)
	if err != nil {
		return fmt.Errorf("new email: %w", err)
	}
	uuid, err := xui.NewUUID()
	if err != nil {
		return fmt.Errorf("new uuid: %w", err)
	}
	subID, err := xui.NewSubID()
	if err != nil {
		return fmt.Errorf("new subid: %w", err)
	}

	totalBytes := uint64(cfg.TrialGB) * 1024 * 1024 * 1024
	var expiryMillis uint64
	if cfg.TrialDays > 0 {
		expiryMillis = uint64(nowUnixMillis()) + uint64(cfg.TrialDays)*86_400_000
	}

	result, err := b.deps.XUI.Provision(ctx, xui.ProvisionParams{
		InboundID:    cfg.InboundID,
		UUID:         uuid,
		Email:        email,
		SubID:        subID,
		TotalBytes:   totalBytes,
		ExpiryMillis: expiryMillis,
		LimitIP:      1,
		Flow:         "", // Set this per-inbound if Reality + Vision is desired; left blank for compatibility
	})
	if err != nil {
		return fmt.Errorf("xui provision: %w", err)
	}

	// Prefer subscription URL when a sub path is configured; otherwise
	// build a raw vless link from the inbound.
	link := ""
	if cfg.SubPath != "" {
		link = b.deps.XUI.SubscriptionLink(cfg.SubPath, result.SubID)
	}
	if link == "" {
		raw, vlErr := b.deps.XUI.VLESSLink(result.Inbound, result.UUID, b.linkRemark("trial"))
		if vlErr != nil {
			return fmt.Errorf("build vless link: %w", vlErr)
		}
		link = raw
	}

	if err := insertConfig(
		ctx, b.deps.DB, user.ID, "trial",
		result.Email, result.UUID, result.SubID, link,
		int64(expiryMillis), int64(cfg.TrialGB),
	); err != nil {
		return fmt.Errorf("insert config: %w", err)
	}

	// Send the summary, link as a code block, and the QR photo.
	dataLabel := b.loc.T("unit.gb", cfg.TrialGB)
	if cfg.TrialGB == 0 {
		dataLabel = b.loc.T("unit.unlimited")
	}
	expiryLabel := b.loc.T("unit.days", cfg.TrialDays)
	if cfg.TrialDays == 0 {
		expiryLabel = b.loc.T("unit.never_expires")
	}
	body := b.loc.T("trial.success", dataLabel, expiryLabel) + "\n\n<code>" + escapeHTML(link) + "</code>"
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:    chatID,
		Text:      body,
		ParseMode: models.ParseModeHTML,
	}); err != nil {
		return fmt.Errorf("send link message: %w", err)
	}

	png, err := xui.QRPNG(link, 512)
	if err != nil {
		return fmt.Errorf("qr encode: %w", err)
	}
	if _, err := b.tg.SendPhoto(ctx, &tgbot.SendPhotoParams{
		ChatID: chatID,
		Photo: &models.InputFileUpload{
			Filename: "config-qr.png",
			Data:     bytes.NewReader(png),
		},
		Caption: b.loc.T("trial.link_caption"),
	}); err != nil {
		return fmt.Errorf("send qr photo: %w", err)
	}
	return nil
}

// handleBuy / handleMyConfigs / handleSupport are placeholders for
// Phase 2 / Phase 3 features. They acknowledge the callback (so the UI
// spinner stops) and send a "coming soon" line.
func (b *Bot) handleBuy(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	b.placeholderReply(ctx, update, "buy.coming_soon")
}

func (b *Bot) handleMyConfigs(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	b.placeholderReply(ctx, update, "my_configs.coming_soon")
}

func (b *Bot) handleSupport(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	b.placeholderReply(ctx, update, "support.placeholder")
}

func (b *Bot) placeholderReply(ctx context.Context, update *models.Update, key string) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	_, _ = b.tg.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: cb.ID,
	})
	b.sendText(ctx, cb.Message.Message.Chat.ID, b.loc.T(key))
}

// sendMenu sends the welcome/menu text with the main inline keyboard.
// Buttons that depend on operator config (trial enabled, etc.) are
// conditionally included.
func (b *Bot) sendMenu(ctx context.Context, chatID int64, text string) {
	rows := [][]models.InlineKeyboardButton{}
	if b.deps.Config.TrialEnabled {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: b.loc.T("menu.trial"), CallbackData: "menu:trial"},
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: b.loc.T("menu.buy"), CallbackData: "menu:buy"},
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: b.loc.T("menu.my_configs"), CallbackData: "menu:configs"},
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: b.loc.T("menu.support"), CallbackData: "menu:support"},
	})

	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}); err != nil {
		slog.Error("send menu", "chat_id", chatID, "err", err)
	}
}

func (b *Bot) sendText(ctx context.Context, chatID int64, text string) {
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID: chatID,
		Text:   text,
	}); err != nil {
		slog.Error("send text", "chat_id", chatID, "err", err)
	}
}

// linkRemark builds the # fragment for the VLESS link — what the user
// sees as the config name in their VPN client.
func (b *Bot) linkRemark(suffix string) string {
	name := b.deps.Config.DisplayName
	if name == "" {
		name = "xui-seller"
	}
	if suffix != "" {
		name = name + "-" + suffix
	}
	return name
}

// escapeHTML escapes <, >, & so links containing them don't break Telegram's
// HTML parser. Used only inside <code> blocks.
func escapeHTML(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			out = append(out, []byte("&lt;")...)
		case '>':
			out = append(out, []byte("&gt;")...)
		case '&':
			out = append(out, []byte("&amp;")...)
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}
