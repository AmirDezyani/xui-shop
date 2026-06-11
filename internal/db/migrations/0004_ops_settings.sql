-- Phase 5 ops settings: live-read, dashboard-only (never env-seeded).
--
-- support_contact: free text shown by the bot's Support button
--   (@handle, t.me link, ...). Rendered as PLAIN TEXT by the bot —
--   operator-entered content must never reach an HTML-parse-mode
--   message unescaped.
-- admin_tg_id: numeric Telegram user id that receives operator alerts
--   as bot DMs; 0 = disabled. The account must /start the bot once or
--   Telegram rejects the DM with a 403.
ALTER TABLE settings ADD COLUMN support_contact TEXT    NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN admin_tg_id     INTEGER NOT NULL DEFAULT 0;
