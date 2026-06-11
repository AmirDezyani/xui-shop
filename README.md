# xui-seller

Self-hosted Telegram bot + dashboard for selling 3x-ui VPN configs with USDT crypto. Single-tenant. Installed next to your own (untouched) 3x-ui panel.

Full spec: [Docs/BUILD_SPEC.md](Docs/BUILD_SPEC.md). Working notes for contributors: [CLAUDE.md](CLAUDE.md).

> The GitHub repo is `xui-shop`; the product and binary are `xui-seller`.

## Install (production)

One command on a Linux VPS (mirrors the 3x-ui install UX):

```bash
bash <(curl -Ls https://raw.githubusercontent.com/AmirDezyani/xui-shop/main/deploy/install.sh)
```

It installs Docker if needed, builds the image on your server, asks for a dashboard username/password/port, and prints the URL + credentials. Then: open the dashboard → sign in → configure the bot token, 3x-ui connection, TRC-20 wallet, and plans → press **Restart**.

Manage afterwards with `xui-seller status | logs | update | uninstall`.

**Full guide** (first-login walkthrough, Nginx + Let's Encrypt, backups, troubleshooting): [Docs/DEPLOY.md](Docs/DEPLOY.md)

## Quick start (development)

```bash
git clone https://github.com/AmirDezyani/xui-shop
cd xui-shop
cp .env.example .env       # set DATABASE_DSN + OPERATOR_USERNAME/PASSWORD at minimum
make release               # builds the React dashboard, then the Go binary with it embedded
./xui-seller --mode=all
```

Then open the dashboard at `http://127.0.0.1:8080` (or your `LISTEN_ADDR`) and sign in with the operator credentials from `.env`.

A fresh install boots with **nothing configured**: the dashboard comes up, the bot and watcher are skipped with a "not configured" status. Configure the bot token, 3x-ui connection (Test → pick an inbound), payment network wallet + TronGrid API key, and plans from the browser — then restart the process to start the bot and watcher.

> **Settings model:** env vars seed the database **once**, on the first boot. After that the dashboard is the source of truth; changing `.env` later has no effect on bot/xui/trial settings.

Modes: `all` (default — every subsystem in one process), `bot`, `api`, `watcher`.

Docker without the installer: `cp .env.example .env`, edit, then `make docker-build && make docker-up` (compose publishes `${DASHBOARD_PORT:-8080}` and sets `XUI_SUPERVISED=1`, which enables the dashboard's Restart button).

### Frontend dev loop (hot reload)

```bash
go run ./cmd/xui-seller --mode=api   # API on 127.0.0.1:8080
cd web && npm run dev                # Vite on :5173, /api proxied
```

See [web/README.md](web/README.md) for SPA conventions (RTL, i18n, money handling).

### Tests

```bash
make test       # Go: unit + integration against in-memory SQLite
make web-test   # vitest (money/digit math)
```

## Status

- [x] Phase 0 — Skeleton
- [x] Phase 1 — Bot engine + trial flow
- [x] Phase 2 — Payments + multi-chain foundation (TRC-20 first)
- [x] Phase 3 — Dashboard (REST API + embedded fa/en SPA)
- [x] Phase 4 — Docker, docker-compose, install.sh, deploy docs
- [x] Phase 5 — BEP-20 watcher, bot My-configs/Support, operator alerts, provision retry (promo codes / referral / broadcast deliberately not built)

See [Docs/BUILD_SPEC.md §11](Docs/BUILD_SPEC.md) for phase details.
