# xui-seller

Self-hosted Telegram bot + dashboard for selling 3x-ui VPN configs with USDT crypto. Single-tenant. Installed next to your own (untouched) 3x-ui panel.

Full spec: [Docs/BUILD_SPEC.md](Docs/BUILD_SPEC.md). Working notes for contributors: [CLAUDE.md](CLAUDE.md).

## Quick start (development, Phase 0)

```bash
git clone https://github.com/AmirDezyani/xui-seller
cd xui-seller
cp .env.example .env       # edit DSN / credentials
make build
./xui-seller --mode=all
```

The binary will:
1. Load `.env`.
2. Open the database (SQLite by default).
3. Run pending migrations from `internal/db/migrations/`.
4. Log `ready: mode=all` and wait. Ctrl-C to stop.

Modes: `all` (default — runs every subsystem in one process), `bot`, `api`, `watcher`.

## Status

- [x] Phase 0 — Skeleton
- [ ] Phase 1 — Bot engine + trial flow
- [ ] Phase 2 — Payments + multi-chain foundation (TRC-20 first)
- [ ] Phase 3 — Dashboard
- [ ] Phase 4 — Docker + install.sh
- [ ] Phase 5 — Optional polish (BEP-20, referral, etc.)

See [Docs/BUILD_SPEC.md §11](Docs/BUILD_SPEC.md) for phase details.
