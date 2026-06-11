-- Phase 3 (dashboard) additions.
--
-- env_seeded_at: one-shot marker for the env -> DB settings seed. NULL
--   means the Phase-3 binary has never booted against this DB; the
--   first boot copies non-empty env values into the settings row and
--   stamps this column. From then on the dashboard is authoritative
--   and env changes are ignored (by design).
-- xui_sub_url: base URL of the panel's subscription service (e.g.
--   https://example.com:2096). When set, provisioning prefers the
--   subscription link over a raw vless:// link. Supersedes the unused
--   xui_sub_port column (kept; SQLite has no cheap DROP COLUMN).
-- revoked_at: soft-revoke marker for configs. The 3x-ui client is
--   deleted on revoke but the row is kept for history/stats.

ALTER TABLE settings ADD COLUMN env_seeded_at TIMESTAMP;
ALTER TABLE settings ADD COLUMN xui_sub_url TEXT;
ALTER TABLE configs  ADD COLUMN revoked_at TIMESTAMP;
