# xui-seller — Claude Code working notes

> **Full spec:** [Docs/BUILD_SPEC.md](Docs/BUILD_SPEC.md) (the blueprint — re-read the relevant section before any non-trivial change). This file is the short-form working reference.

---

## What this is
Single-tenant, self-hosted product an operator runs **next to** their own 3x-ui panel:
- **Telegram bot** (Persian default) — trial configs + paid plans, USDT crypto checkout, returns `vless://` + QR.
- **Web dashboard** — operator configures bot token, 3x-ui creds, plans, payment networks (wallets per chain), trial limits; views users/orders/revenue.
- **One-line Docker installer** — mirrors 3x-ui's UX.

**One Go binary** with modes: `--mode=all|bot|api|watcher`. Run as one process (goroutines) or split into supervisor units.

---

## Non-goals (do NOT build)
- ❌ No forking or UI-injection into 3x-ui — talk to it **only** via its HTTP API.
- ❌ No multi-tenant SaaS — single operator per install.
- ❌ No 3rd-party payment processors (Cryptomus etc.) — crypto direct to operator's own wallet, watched on-chain.

---

## Tech stack — decided, do not substitute
| Layer | Choice |
|---|---|
| Backend | **Go** |
| Telegram | **`github.com/go-telegram/bot`** |
| 3x-ui client | `github.com/dimasmir03/client3xui` (fork; what go.mod actually uses) |
| Payments | Pluggable `ChainWatcher` interface; first impl = **TronGrid** (TRC-20) |
| DB | **SQLite** via `modernc.org/sqlite` (pure-Go, no CGO); hand-written SQL on `*sql.DB` (sqlc dropped 2026-06-10). Postgres swappable later via the same `*sql.DB` abstraction. |
| HTTP router | **stdlib `net/http.ServeMux`** (Go 1.22+ method+path patterns) |
| Frontend | **React + Vite + TS**, Tailwind, TanStack Query |
| Auth | Single operator, **HttpOnly secure session cookie** + server-side session table; password set at install |
| QR | `github.com/skip2/go-qrcode` |
| Packaging | Docker + docker-compose + `install.sh` |

---

## Repo layout (target)
```
xui-seller/
├── cmd/xui-seller/main.go         # entrypoint; --mode flag
├── internal/
│   ├── config/                    # env + validation
│   ├── db/                        # *sql.DB open + embedded migrations
│   ├── settings/                  # DB-stored operator settings
│   ├── xui/                       # client3xui wrapper (provision/revoke)
│   ├── chains/                    # MULTI-CHAIN payment layer
│   │   ├── chain.go               # ChainWatcher interface + registry
│   │   ├── tron/                  # TRC-20 (TronGrid) — Phase 2
│   │   └── bsc/                   # BEP-20 — Phase 5
│   ├── bot/                       # Telegram (Persian), FSM for purchase
│   ├── api/                       # dashboard REST + serves SPA
│   ├── watcher/                   # supervises 1 ChainWatcher per enabled network
│   ├── orders/                    # chain-agnostic order lifecycle
│   └── notify/                    # user + operator alerts
├── web/                           # React SPA (embedded into binary via embed.FS)
├── deploy/                        # Dockerfile, docker-compose.yml, install.sh
├── Makefile
└── .env.example
```

---

## Critical correctness rules (read EVERY time before touching the relevant area)

### Money — multi-chain canonical unit
- **All prices/amounts stored as integer `micro-USDT`** (1 USDT = 1_000_000). Type: `int64`. Never use floats.
- Each `ChainWatcher` is responsible for **normalizing its chain's raw decimals → micro-USDT** before handing payments to the order layer.
  - TRC-20 USDT: **6 decimals** → divide raw by 10^0 (identity for micro).
  - BEP-20 USDT: **18 decimals** → divide raw by 10^12.
- The bot/orders/provisioning code is **chain-agnostic** and **never sees raw chain values**.

### 3x-ui `addClient` quirks (BUILD_SPEC §6, §12)
- `settings` is a **stringified JSON**, not a nested object. Verify `client3xui` handles this correctly.
- `totalGB`: field named "GB" but value is **bytes** in most versions (GB × 1024³). **Test empirically against the live panel** — don't assume.
- `expiryTime`: **milliseconds since epoch**; `0` = never.
- `email` must be unique per client → use `tg{tg_id}_{short_random}`.
- **Known bug:** addClient may return **empty body on success** (issues #3052, #3236). → Retry w/ backoff (3 attempts), then verify by `getClientByEmail` / inbound list — do not trust the response.
- VLESS link: prefer subscription URL (`{sub_port}{sub_path}{subId}`) when panel sub service is on; fall back to constructing raw `vless://` from inbound stream settings + UUID. Support both.

### Payment matching
- Per-order unique amount: `expected_micro_usdt = plan_price + unique_offset` (e.g., `order_id % 10000`).
- Uniqueness scoped **per network**: `CREATE UNIQUE INDEX ON orders(network_id, expected_micro_usdt) WHERE status='pending'`.
- Idempotency: `seen_tx` PK is `(network_id, tx_hash)`. Tx hashes are NOT globally unique across chains.
- Act **only on confirmed transactions** — enforce per-network `required_confs`.
- Underpayment → don't provision, notify. Overpayment → provision, log surplus. Late payment (after expiry) → flag for operator review, don't silently provision.

### Multi-chain abstraction (HARD rule)
- Chain-specific code lives **only** in `internal/chains/<name>/`. Bot, orders, provisioning, watcher supervisor must be 100% chain-agnostic.
- Adding a network = new package + one `Register("<CODE>", factory)` call. **Nothing else changes.** If a PR touches order/bot/provisioning to add a chain, it's wrong.
- **Never present one address as valid for multiple chains.** Bot/UI must show only the selected network's address and warn: "send only on <network>. Wrong-network sends are unrecoverable."

### Security & secrets
- Bot token, xui password, per-network API keys: stored server-side only. Never exposed to the SPA beyond what's needed. Serve over HTTPS.
- Never log full secrets (token, password, API key). Mask in logs.
- Bcrypt/argon2 for operator password hash.
- Rate-limit login endpoint.

### Operational
- Bot defaults to **long-polling** (no inbound port; works in censored regions). Webhook optional, requires public HTTPS.
- Operator may need a **SOCKS5 proxy** to reach `api.telegram.org` — make proxy configurable.
- Per-network rate limits → exponential backoff on HTTP 429.

---

## Data model anchors (full schema in BUILD_SPEC §5)
- `operator` — 1 row, single operator account.
- `settings` — 1 row, dashboard-edited config (bot token, xui creds, trial limits, payment window).
- `payment_networks` — 1 row per enabled chain. Holds wallet, contract, decimals, required_confs, rpc_url, api_key, poll_seconds. **TRC-20 is seeded by default.**
- `plans` — operator-defined products (name, days, gb, device_limit, price_micro_usdt).
- `users` — Telegram users (tg_id, language, trial_claimed).
- `orders` — purchase attempts; carries `network_id` + `expected_micro_usdt` + `pay_to_address` snapshot + `expires_at`.
- `configs` — issued configs (trial or paid); `xui_email`, `xui_uuid`, `vless_link`, `expiry_time`.
- `seen_tx` — idempotency, PK `(network_id, tx_hash)`.

---

## Build phases (don't start phase N+1 until N compiles + runs)

- **Phase 0** — Skeleton: repo layout, Go module, main.go w/ mode flags, config loader, Postgres + migration runner, .env.example, Makefile, empty Docker. `go build` passes.
- **Phase 1** — Bot engine: `internal/xui` (login + provision + vless + QR), `internal/bot` (`/start`, Persian menu, trial flow). Plans hardcoded. **Verify 3x-ui quirks against live panel here.**
- **Phase 2** — Payments + DB: full schema, `ChainWatcher` interface + registry + Tron impl, watcher supervisor (one goroutine per enabled network), chain-agnostic order matching + provisioning, buy flow in bot.
- **Phase 3** — Dashboard: REST API + auth, React SPA (login, overview, settings, networks page w/ per-row Test, plans, users, orders, configs). Embed SPA in binary.
- **Phase 4** — Packaging: Dockerfile, docker-compose, install.sh one-liner, README.
- **Phase 5** (optional) — BEP-20 watcher + polish (referral, promo codes, broadcast, etc.).

**Current phase:** _Phases 0–5 complete (2026-06-11). Phase 5 shipped BEP-20 + bot completeness + ops hardening; promo codes / referral / broadcast were deliberately NOT built._

---

## Conventions
- **Language:** Persian (fa) default for user-facing strings; English fallback. Strings in `locale/fa.json` + `locale/en.json`.
- **DB queries:** hand-written SQL on `*sql.DB`, package-local (small Repo/Store structs, sentinel errors, COALESCE for nullable strings — see `internal/orders`, `internal/settings`). sqlc was dropped.
- **Migrations:** plain `.sql` files, numbered. Run automatically on startup.
- **HTTP:** stdlib `net/http.ServeMux` with Go 1.22+ `"METHOD /path/{id}"` patterns. No router dependency.
- **Errors:** wrap with `fmt.Errorf("...: %w", err)`. Don't swallow.
- **Logging:** `log/slog` structured. Never log secrets.
- **Time:** UTC everywhere internally. Format for user display only.
- **Concurrency:** every long-running goroutine takes a `context.Context` and exits cleanly on cancel.

---

## How I (Claude) should work on this project

1. **Re-read BUILD_SPEC.md §<relevant>** before non-trivial changes. The spec is authoritative; this file is a quick index.
2. **Ask before scope-creep.** If a task touches the chain abstraction boundary, the 3x-ui quirks list, or the data model, confirm intent first.
3. **Verify 3x-ui behavior empirically** in Phase 1 — don't assume from docs. Especially: `totalGB` units, `expiryTime`, addClient empty-response.
4. **Phase discipline.** Don't build Phase 3 stuff while Phase 1 is incomplete. End every phase runnable.
5. **Chain-agnostic discipline.** If I'm tempted to add a `switch network` in `internal/bot` or `internal/orders`, stop — that logic belongs behind `ChainWatcher`.
6. **No backwards-compat shims** — this is greenfield. Delete unused code, don't comment it out.
7. **Tests:** prefer integration tests against a real Postgres (docker) for the order/payment flow. Unit tests for chain decoders + amount normalization (table-driven).
8. **Commits:** small, phase-aligned. Don't commit secrets or `.env`.
9. **Use `Edit` over `Write`** for existing files. Use `Glob`/`Grep` over Bash `find`/`grep`.
10. **Don't run destructive git commands** (force-push, reset --hard, branch -D) without asking.

---

## Quick reference — verified external bits
- 3x-ui Go client: `github.com/dimasmir03/client3xui` (fork of digilolnet/client3xui)
- 3x-ui addClient empty-response: issues #3052, #3236 — retry + verify pattern
- USDT TRC-20 contract: `TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t` (6 decimals)
- TronGrid endpoint: `GET https://api.trongrid.io/v1/accounts/{wallet}/transactions/trc20?only_confirmed=true&contract_address={contract}&limit=50` w/ header `TRON-PRO-API-KEY: {key}`
- USDT BEP-20: 18 decimals (Phase 5)
- QR: `github.com/skip2/go-qrcode`

---

## Resolved decisions (locked in 2026-06-07)
- [x] **DB:** SQLite (`modernc.org/sqlite`) default, Postgres swappable.
- [x] **HTTP router:** stdlib `net/http.ServeMux` (Go 1.22+).
- [x] **Auth:** HttpOnly session cookie + server-side session table.
- [x] **Telegram lib:** `github.com/go-telegram/bot`.

## Resolved decisions (locked in 2026-06-10, Phase 3)
- [x] **Settings are DB-authoritative.** Env vars seed the `settings` row ONCE per database (`settings.SeedFromEnv`, marked by `env_seeded_at`); afterwards dashboard edits win and env changes are ignored. Don't "fix" this by re-reading env.
- [x] **Settings apply semantics:** plans/networks/trial/payment-window/inbound-id are read live (watcher reconciles networks every 30s + on API nudge); bot token / 3x-ui connection / sub URL+path bind at boot — the API computes `restart_required` against a boot snapshot and the SPA shows a banner.
- [x] **Payment policy: strict.** Only exact `expected_micro_usdt` matches provision. Under/over/late/unknown payments → `seen_tx` + operator alert + dashboard Transactions tab. Never auto-attribute.
- [x] **Secrets are write-only over the API:** responses carry `*_set` + last-4 hints; empty on PUT = keep stored. Both sides MUST honor this or an untouched save wipes a secret.
- [x] **sqlc dropped** — hand-written SQL is the convention.
- [x] **SPA embed:** `web/dist/index.html` is a committed placeholder so `go build` works without Node; `make web-build` overwrites it locally — `git restore web/dist/index.html` before committing, never commit build output.
- [x] **Tron confirmations:** TronGrid's `only_confirmed=true` means solidified; the tron watcher reports `cfg.RequiredConfs` for solidified txs (no numeric count exists). Don't regress this — it's the bug that silently blocked all payments.

## Resolved decisions (locked in 2026-06-11, Phase 4)
- [x] **docker-compose.yml lives at the repo root** (not deploy/ — deviation from BUILD_SPEC §10): compose resolves `${...}` interpolation + the env file from the compose file's directory, so `git clone && docker compose up -d --build` and the installer need zero flags. `deploy/` holds the Dockerfile + install.sh.
- [x] **Runtime image is alpine** (not distroless): busybox wget powers the healthcheck, operators keep a debug shell; the binary is pure-Go static.
- [x] **Restart model:** `XUI_SUPERVISED=1` (set by compose; env-only, never in DB) + a wired shutdown hook make `POST /api/restart` exit the process with code 0; `restart: unless-stopped` revives it binding current DB settings. Unsupervised processes get 409 and the SPA shows the manual hint instead of the button. Restart ≠ upgrade — new code ships via `xui-seller update`.
- [x] **TELEGRAM_PROXY stays env-only** (read every boot, never seeded/stored) — documented in Docs/DEPLOY.md; don't move it into the settings table casually.
- [x] **install.sh contract:** /opt/xui-seller install dir; update = `fetch + reset --hard origin/main` (config lives in `.env` + the dashboard, never tracked files); `.env` is never overwritten; data volume `xui-seller_xui_data`.
- [x] **.gitattributes pins LF for `*.sh`/Makefile** — Windows dev box; CRLF would break the curl-pipe installer.

## Resolved decisions (locked in 2026-06-11, Phase 5)
- [x] **`chains.NormalizeToMicro` is the ONLY normalization path** (math/big). Never reintroduce a strconv.ParseInt version: 18-decimal raw values overflow int64 above ~9.22 tokens and would be silently dropped as "malformed" — verified against the old tron helper before it was deleted.
- [x] **BEP-20 source = Etherscan V2 multichain API** (chainid=56, account/tokentx). Status "0" is overloaded (empty inbox / rate limit / real error) — triaged by message text; `result` is polymorphic (array|string) — json.RawMessage two-phase decode; the API key rides the query string so request URLs must NEVER reach errors/logs. BSC reports REAL numeric confirmations (unlike Tron's solidified mapping) — the supervisor gate works numerically.
- [x] **Retry sweeper damping:** stuck-'paid' orders retry every 5th sweep tick (≈5 min), 2-min grace (the inline provision's 3-attempt backoff must finish first; avoids concurrent read-then-act Provision calls), batch 10. Don't "fix" the cadence to every tick — Provision alerts the operator per failure and would spam ~60 DMs/hour/order during a panel outage.
- [x] **`support_contact` is plain-text only in bot messages** (operator-entered free text; HTML parse mode = injection). `admin_tg_id` alerts require the admin to /start the bot first (Telegram 403 otherwise — logged, never returned). Both are live-read, dashboard-only fields: no env seed, never restart-gated.
- [x] **Test fixtures must not use real seeded network codes** (TRC20, BEP20 are both migration-seeded) — use `TESTNET` etc.

## Resolved decisions (locked in 2026-06-11, dashboard design system)
- [x] **The SPA's visual language comes from a Claude Design handoff** ("xui-seller Design System": dark console, tether-teal accent = success semantic, Vazirmatn + JetBrains Mono). The DS CSS lives verbatim-plus-adaptations in `web/src/styles/{tokens,base,components,kit}.css`; React ports of its primitives in `web/src/components/ds/`. Style via the `xs-*`/`kit-*` classes and CSS custom properties — do NOT reintroduce Tailwind color utilities (they are disabled via `@theme { --color-*: initial; }`).
- [x] **index.css import order is load-bearing** (Tailwind v4 cascade layers): `tailwindcss` first, fonts, DS tokens UNLAYERED (they must beat Tailwind's theme so `--font-mono` = JetBrains), base into `layer(base)`, components+kit into `layer(components)`. Reordering silently flips precedence.
- [x] **No CDN assets, ever** (censored-region operators): fonts are self-hosted `@fontsource-variable/{vazirmatn,jetbrains-mono}`; icons are the self-contained Lucide path set in `web/src/components/ds/Icon.tsx` (extend by transcribing path data, not by adding an icon package).
- [x] **Dialogs stay on native `<dialog>`** (built-in focus trap/ESC) styled via the `dialog.xs-dialog::backdrop` adaptation; StatusBadge keeps i18n labels (the DS's English status map was deliberately not adopted); CopyValue keeps the execCommand clipboard fallback for plain-HTTP installs.
- [x] **Design is authoritative on look, existing functionality on behavior**: pagination, dual Orders filters, Users expandable rows, secret keep-semantics, Settings test→inbound flow, and the restart poll-reload all survive any restyle. Settings pill state must live OUTSIDE the `key={dataUpdatedAt}` form.
