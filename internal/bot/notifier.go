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

// NotifyOperator logs the alert and, when the operator configured an
// admin Telegram id (settings.admin_tg_id, read live so dashboard
// edits apply immediately), DMs it through the bot. Sent as PLAIN TEXT
// — alerts carry tx hashes and addresses that would trip an HTML/
// Markdown entity parser. Send failures (typically 403: the admin
// account never /start-ed the bot) are logged and swallowed: an alert
// must never break provisioning or the poll loop.
func (n *botNotifier) NotifyOperator(ctx context.Context, message string) error {
	slog.Warn("operator alert", "msg", message)
	st, err := n.bot.deps.Settings.Get(ctx)
	if err != nil {
		slog.Error("operator alert: read settings", "err", err)
		return nil
	}
	if st.AdminTgID <= 0 {
		return nil
	}
	if _, err := n.bot.tg.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID: st.AdminTgID,
		Text:   "⚠️ " + message,
	}); err != nil {
		slog.Error("operator alert: telegram send", "admin_tg_id", st.AdminTgID, "err", err)
	}
	return nil
}
