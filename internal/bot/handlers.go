package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AmirDezyani/xui-seller/internal/settings"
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

	// Trial settings come from the live settings row so dashboard edits
	// apply to the next tap without a restart.
	st, err := b.deps.Settings.Get(ctx)
	if err != nil {
		slog.Error("read settings on trial", "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}
	if !st.TrialEnabled {
		b.sendText(ctx, chatID, b.loc.T("trial.disabled"))
		return
	}

	user, err := upsertUser(ctx, b.deps.DB, from.ID, from.Username, "fa")
	if err != nil {
		slog.Error("upsert user on trial", "tg_id", from.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	if st.TrialOncePerUser {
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

	if err := b.provisionTrialAndDeliver(ctx, chatID, user, st); err != nil {
		slog.Error("provision trial", "user_id", user.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("trial.failed"))
		return
	}
}

// provisionTrialAndDeliver runs the steps that can fail: 3x-ui call,
// VLESS link build, DB insert, message + photo. Each step is logged on
// failure with the user_id so the operator can correlate. Trial size,
// duration, and the target inbound come from the live settings row.
func (b *Bot) provisionTrialAndDeliver(ctx context.Context, chatID int64, user userRow, st *settings.Settings) error {
	if st.XUIInboundID == 0 {
		return fmt.Errorf("xui_inbound_id not set in settings")
	}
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

	totalBytes := uint64(st.TrialGB) * 1024 * 1024 * 1024
	var expiryMillis uint64
	if st.TrialDays > 0 {
		expiryMillis = uint64(nowUnixMillis()) + uint64(st.TrialDays)*86_400_000
	}

	result, err := b.deps.XUI.Provision(ctx, xui.ProvisionParams{
		InboundID:    uint(st.XUIInboundID),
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
	if b.deps.Config.SubPath != "" {
		link = b.deps.XUI.SubscriptionLink(b.deps.Config.SubPath, result.SubID)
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
		int64(expiryMillis), int64(st.TrialGB),
	); err != nil {
		return fmt.Errorf("insert config: %w", err)
	}

	// Send the summary, link as a code block, and the QR photo.
	dataLabel := b.loc.T("unit.gb", st.TrialGB)
	if st.TrialGB == 0 {
		dataLabel = b.loc.T("unit.unlimited")
	}
	expiryLabel := b.loc.T("unit.days", st.TrialDays)
	if st.TrialDays == 0 {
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

// handleMyConfigs lists the user's active configs with live usage from
// the panel's ClientStats. Panel problems degrade to a DB-only listing
// — this handler never hard-fails because of 3x-ui.
func (b *Bot) handleMyConfigs(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	user, err := upsertUser(ctx, b.deps.DB, cb.From.ID, cb.From.Username, "fa")
	if err != nil {
		slog.Error("upsert user on my-configs", "tg_id", cb.From.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}

	rows, err := listActiveConfigs(ctx, b.deps.DB, user.ID, myConfigsLimit+1)
	if err != nil {
		slog.Error("list configs", "user_id", user.ID, "err", err)
		b.sendText(ctx, chatID, b.loc.T("errors.generic"))
		return
	}
	if len(rows) == 0 {
		b.sendText(ctx, chatID, b.loc.T("my_configs.none"))
		return
	}

	// Live usage is best-effort: any failure leaves usage == nil and
	// the summary renders without usage lines plus an offline footer.
	var usage map[string]int64
	if st, err := b.deps.Settings.Get(ctx); err != nil {
		slog.Warn("my-configs: read settings", "err", err)
	} else if st.XUIInboundID != 0 {
		statsCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		inbound, err := b.deps.XUI.GetInbound(statsCtx, uint(st.XUIInboundID))
		cancel()
		if err != nil {
			slog.Warn("my-configs: panel unreachable; sending DB-only listing", "err", err)
		} else {
			usage = usageByEmail(inbound.ClientStats)
		}
	}

	body := buildConfigsSummary(rows, usage, nowUnixMillis(), b.loc, myConfigsLimit)
	if _, err := b.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:    chatID,
		Text:      body,
		ParseMode: models.ParseModeHTML,
	}); err != nil {
		slog.Error("send my-configs", "chat_id", chatID, "err", err)
	}
}

// handleSupport shows the operator-configured contact, falling back to
// the generic message when unset. Sent as PLAIN TEXT deliberately:
// support_contact is operator-entered free text — keeping it out of
// HTML parse mode makes injection a non-issue, and Telegram auto-links
// @handles and URLs in plain text anyway.
func (b *Bot) handleSupport(ctx context.Context, _ *tgbot.Bot, update *models.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}
	chatID := cb.Message.Message.Chat.ID
	b.ackCallback(ctx, cb.ID)

	st, err := b.deps.Settings.Get(ctx)
	if err != nil || st.SupportContact == "" {
		b.sendText(ctx, chatID, b.loc.T("support.placeholder"))
		return
	}
	b.sendText(ctx, chatID, b.loc.T("support.contact", st.SupportContact))
}

// sendMenu sends the welcome/menu text with the main inline keyboard.
// Buttons that depend on operator settings (trial enabled, etc.) are
// read live so dashboard edits show on the next /start.
func (b *Bot) sendMenu(ctx context.Context, chatID int64, text string) {
	trialEnabled := false
	if st, err := b.deps.Settings.Get(ctx); err != nil {
		slog.Error("read settings for menu", "err", err)
	} else {
		trialEnabled = st.TrialEnabled
	}
	rows := [][]models.InlineKeyboardButton{}
	if trialEnabled {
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
