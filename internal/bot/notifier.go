package bot

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AmirDezyani/xui-seller/internal/notify"
)

// AsNotifier returns a notify.Notifier backed by this bot's outgoing
// API client. Lets orders/provisioning send the vless link + QR to the
// user without importing the bot package.
func (b *Bot) AsNotifier() notify.Notifier {
	return &botNotifier{bot: b}
}

type botNotifier struct{ bot *Bot }

// NotifyConfigReady sends the caption + vless link + a QR photo. For
// private DM bots, tg_id == chat_id, so we use it directly. If the
// user happens to have blocked the bot, the send fails — we return the
// error so callers can log it; the order stays provisioned.
func (n *botNotifier) NotifyConfigReady(ctx context.Context, tgID int64, caption, link string, qrPNG []byte) error {
	body := caption + "\n\n<code>" + escapeHTML(link) + "</code>"
	if _, err := n.bot.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:    tgID,
		Text:      body,
		ParseMode: models.ParseModeHTML,
	}); err != nil {
		return fmt.Errorf("send link: %w", err)
	}
	if len(qrPNG) > 0 {
		if _, err := n.bot.tg.SendPhoto(ctx, &tgbot.SendPhotoParams{
			ChatID: tgID,
			Photo: &models.InputFileUpload{
				Filename: "config-qr.png",
				Data:     bytes.NewReader(qrPNG),
			},
			Caption: n.bot.loc.T("trial.link_caption"),
		}); err != nil {
			return fmt.Errorf("send qr: %w", err)
		}
	}
	return nil
}

// NotifyOperator just logs at warn level for Phase 2. Routing operator
// alerts to a configurable Telegram chat is Phase 5 polish — when we
// add it, the operator's chat ID will live in the `settings` row.
func (n *botNotifier) NotifyOperator(_ context.Context, message string) error {
	slog.Warn("operator alert", "msg", message)
	return nil
}
