# xui-seller — Deployment guide

Self-hosted, single-tenant. You run this **next to your own 3x-ui panel** (the panel stays untouched — xui-seller only talks to its HTTP API).

## Requirements

- A Linux VPS (Ubuntu 22.04/24.04 and Debian 12 are the tested targets; other distros best-effort), root access.
- ~1 GB free disk for the on-server Docker build.
- Your existing 3x-ui panel reachable from this server (same box or remote).
- A Telegram bot token (from [@BotFather](https://t.me/BotFather)) and a TronGrid API key (free, [trongrid.io](https://www.trongrid.io)) — both entered later in the dashboard, not during install.
- **No inbound port is needed for Telegram**: the bot uses long-polling (outbound-only), which also makes it resilient in censored regions. Only the dashboard port is exposed.

## Install

```bash
bash <(curl -Ls https://raw.githubusercontent.com/AmirDezyani/xui-shop/main/deploy/install.sh)
```

What the script does, in order:

1. Verifies root + a supported OS; installs `curl`/`git` if missing.
2. Installs Docker via get.docker.com when absent (plus the compose plugin) and starts the daemon.
3. Clones the repo to `/opt/xui-seller` (re-running later = update).
4. Asks three questions (Enter accepts the default): dashboard **username** (`admin`), **password** (random 16 chars, printed once at the end), **port** (`8080`, checked for conflicts). Writes them to `/opt/xui-seller/.env` (mode 600).
5. `docker compose up -d --build` — the image builds on your server (a few minutes the first time).
6. Waits for the health endpoint, then prints the dashboard URL and credentials.

Non-interactive runs (`curl … | bash`, CI) take all defaults silently; preset via env instead: `XUI_SELLER_USERNAME`, `XUI_SELLER_PASSWORD`, `XUI_SELLER_PORT`.

Where things live:

| What | Where |
|---|---|
| Code | `/opt/xui-seller` |
| Bootstrap config | `/opt/xui-seller/.env` |
| Database (SQLite) | Docker volume `xui-seller_xui_data` |
| Manager command | `xui-seller install\|update\|uninstall\|status\|logs` |

## First login — configure everything from the browser

Open `http://YOUR_SERVER_IP:8080`, sign in with the printed credentials, then in **Settings**:

1. **Telegram bot** — paste the token from @BotFather (+ the bot's username).
2. **3x-ui panel** — base URL (including any base path, e.g. `https://1.2.3.4:54321/abcDEF`), panel username/password → press **Test** → pick the inbound to provision clients into from the dropdown.
3. **Payment Networks** page — open the seeded TRC-20 row: your **USDT (TRC-20) wallet address** + **TronGrid API key**, enable it, press the row's **Test**.
4. **Plans** page — create your products (name, days, GB, device limit, price in USDT).
5. Optional but recommended, back in **Settings → Telegram bot**: a **support contact** (shown by the bot's Support button) and your **admin Telegram user ID** (get it from @userinfobot) so operator alerts — sales, unmatched payments, provisioning failures — arrive as bot DMs. **/start the bot from that account first**, or Telegram rejects the DMs. Both apply live, no restart.
6. A yellow banner appears because the bot token / panel connection bind at boot — press **Restart now**. The container restarts in a few seconds and the bot + payment watcher come up.

### Accepting USDT on BSC (BEP-20) too

A disabled **USDT (BSC / BEP-20)** row is pre-seeded on the Payment Networks page. To enable it: get a free API key from [etherscan.io](https://etherscan.io/apis) (one key covers BSC via the Etherscan V2 multichain API), open the row, paste your **BSC wallet address** and the **API key**, press **Test**, then enable. The watcher picks it up within ~30 seconds — no restart needed. Each network shows its own address to customers with a wrong-network warning; never reuse one address across chains.

> **Settings model:** values in `.env` (bot token, panel creds, trial limits) seed the database **once**, on the very first boot. From then on the dashboard is the source of truth — editing `.env` later has no effect on those fields. The exceptions that stay env-only are listed below.

### Env-only settings (require a container restart)

- `TELEGRAM_PROXY` — SOCKS5 proxy for reaching `api.telegram.org` (e.g. `socks5://user:pass@host:port`). This is read from the environment **at every boot**, is never stored in the database, and is not dashboard-editable. Edit `/opt/xui-seller/.env`, then `xui-seller update` (or `cd /opt/xui-seller && docker compose up -d`).
- `DASHBOARD_PORT` / `DASHBOARD_BIND` — where the dashboard is published on the host.
- `LOG_LEVEL` / `LOG_FORMAT`.

## HTTPS with Nginx + Let's Encrypt (recommended)

The dashboard speaks plain HTTP; put Nginx in front for TLS.

```bash
apt install -y nginx certbot python3-certbot-nginx
```

`/etc/nginx/sites-available/xui-seller`:

```nginx
server {
    listen 80;
    server_name panel.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;   # REQUIRED — see below
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Real-IP $remote_addr;
    }
}
```

```bash
ln -s /etc/nginx/sites-available/xui-seller /etc/nginx/sites-enabled/
nginx -t && systemctl reload nginx
certbot --nginx -d panel.example.com
```

> ⚠️ **`X-Forwarded-Proto` is mandatory.** The app marks its session cookie `Secure` only when this header says `https`. Omit it and HTTPS logins get a non-Secure cookie.

Then stop exposing the port publicly — in `/opt/xui-seller/.env` set:

```
DASHBOARD_BIND=127.0.0.1
```

and run `xui-seller update`. (Alternatively firewall the port: `ufw allow 80,443/tcp && ufw deny 8080/tcp`.)

## Telegram connectivity

- **Long-polling (default).** Outbound HTTPS only; nothing to open or configure; works behind NAT and in censored networks. There is no webhook mode — by design.
- If the server itself cannot reach `api.telegram.org`, set `TELEGRAM_PROXY` (see env-only settings above).

## Backup & restore

The database is the Docker volume `xui-seller_xui_data` (SQLite in WAL mode — the `.db`, `-wal`, and `-shm` files belong together). Cleanest backup is with the app stopped:

```bash
cd /opt/xui-seller
docker compose stop
docker run --rm -v xui-seller_xui_data:/data -v "$PWD":/backup alpine \
  tar czf /backup/xui-seller-backup.tar.gz -C /data .
docker compose start
```

Also keep a copy of `/opt/xui-seller/.env`.

Restore onto a fresh install:

```bash
cd /opt/xui-seller
docker compose down
docker run --rm -v xui-seller_xui_data:/data -v "$PWD":/backup alpine \
  sh -c "rm -rf /data/* && tar xzf /backup/xui-seller-backup.tar.gz -C /data"
docker compose up -d
```

> If you replace the named volume with a bind mount (`./data:/data`), note the container runs as a non-root user — `chown` the directory to that uid or it cannot write the database.

## Update / uninstall

```bash
xui-seller update      # git fetch + reset to origin/main, rebuild, restart
xui-seller uninstall   # interactive; deleting the data volume requires typing 'delete-data'
```

Update **keeps** `.env` and the data volume, and **discards** any local edits to tracked files (configuration lives in `.env` and the dashboard, never in tracked files). The dashboard's **Restart** button only re-runs the current image — applying new code always goes through `xui-seller update`.

## Troubleshooting

| Symptom | What to do |
|---|---|
| Install stalls at "waiting for xui-seller" | `xui-seller logs` — usual causes: port conflict (change `DASHBOARD_PORT` in `.env`, re-run), or very slow first build. |
| Dashboard unreachable from outside | Cloud-provider firewall/security group blocking the port; or `DASHBOARD_BIND=127.0.0.1` is set (that's intended once Nginx fronts it). |
| Boot log warns "3x-ui panel not reachable" | **Not fatal** — the app keeps running; fix the panel URL/credentials in Settings and press Restart. |
| Status shows bot/watcher "not configured" | Expected before first configuration — finish the Settings walkthrough and Restart. |
| Bot silent though configured | `xui-seller logs` — look for Telegram connectivity errors; consider `TELEGRAM_PROXY`. |
| Payments not detected | Payment Networks row enabled? Wallet + TronGrid key tested? The Transactions tab (Orders page) shows every transfer the watcher saw, matched or not. |

Raw compose equivalents (everything the manager script does):

```bash
cd /opt/xui-seller
docker compose ps | logs -f | restart | down | up -d --build
```
