#!/usr/bin/env bash
#
# xui-seller installer — mirrors the 3x-ui install UX.
#
#   bash <(curl -Ls https://raw.githubusercontent.com/AmirDezyani/xui-shop/main/deploy/install.sh)
#
# Subcommands: install (default) | update | uninstall | status | logs
# After install, the same script is reachable as `xui-seller <cmd>`.
#
# Layout contract (matches the repo):
#   - docker-compose.yml at the repo root (zero-flag compose invocations)
#   - deploy/Dockerfile, build context = repo root
#   - .env at the repo root: OPERATOR_USERNAME / OPERATOR_PASSWORD /
#     DASHBOARD_PORT (+ optional TELEGRAM_PROXY); never overwritten here
#   - GET /api/health answers 200 unauthenticated once the app is up
#
# Non-interactive runs (no TTY) take defaults silently; the env presets
# XUI_SELLER_USERNAME / XUI_SELLER_PASSWORD / XUI_SELLER_PORT override
# the prompts either way.

set -euo pipefail
umask 077

readonly REPO_URL="https://github.com/AmirDezyani/xui-shop.git"
readonly BRANCH="main"
readonly APP_DIR="/opt/xui-seller"
readonly BIN_LINK="/usr/local/bin/xui-seller"

# ---------- output helpers ----------------------------------------------------

if [[ -t 1 ]] && command -v tput >/dev/null 2>&1 && [[ "$(tput colors 2>/dev/null || echo 0)" -ge 8 ]]; then
  C_RED="$(tput setaf 1)"
  C_GREEN="$(tput setaf 2)"
  C_YELLOW="$(tput setaf 3)"
  C_RESET="$(tput sgr0)"
else
  C_RED="" C_GREEN="" C_YELLOW="" C_RESET=""
fi
readonly C_RED C_GREEN C_YELLOW C_RESET

log_info() { echo "${C_GREEN}[ok]${C_RESET} $*"; }
log_warn() { echo "${C_YELLOW}[warn]${C_RESET} $*"; }
log_err()  { echo "${C_RED}[error]${C_RESET} $*" >&2; }
die()      { log_err "$*"; exit 1; }

# ---------- environment checks ------------------------------------------------

need_root() {
  [[ "${EUID:-$(id -u)}" -eq 0 ]] ||
    die "run as root, e.g.: sudo bash <(curl -Ls https://raw.githubusercontent.com/AmirDezyani/xui-shop/main/deploy/install.sh)"
}

PKG_MGR=""

check_os() {
  [[ "$(uname -s)" == "Linux" ]] || die "this installer targets Linux servers (got $(uname -s))"
  case "$(uname -m)" in
    x86_64 | aarch64 | arm64) ;;
    *) log_warn "untested architecture $(uname -m) — continuing (the image builds from source)" ;;
  esac
  local id=""
  # shellcheck disable=SC1091  # runtime-only source
  [[ -r /etc/os-release ]] && id="$(. /etc/os-release && echo "${ID:-}")"
  case "$id" in
    ubuntu | debian | raspbian) PKG_MGR="apt" ;;
    fedora | rhel | rocky | almalinux | ol) PKG_MGR="dnf" ;;
    centos) PKG_MGR="$(command -v dnf >/dev/null 2>&1 && echo dnf || echo yum)" ;;
    opensuse* | sles) PKG_MGR="zypper" ;;
    arch | manjaro) PKG_MGR="pacman" ;;
    *) log_warn "unrecognised distro '${id:-unknown}' — curl, git and docker must already be installed" ;;
  esac
}

pkg_install() {
  case "$PKG_MGR" in
    apt)    DEBIAN_FRONTEND=noninteractive apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$@" ;;
    dnf)    dnf install -y -q "$@" ;;
    yum)    yum install -y -q "$@" ;;
    zypper) zypper --non-interactive install "$@" ;;
    pacman) pacman -Sy --noconfirm "$@" ;;
    *)      die "cannot install '$*' automatically — install it manually and re-run" ;;
  esac
}

ensure_prereqs() {
  local missing=()
  command -v curl >/dev/null 2>&1 || missing+=(curl)
  command -v git >/dev/null 2>&1 || missing+=(git)
  if [[ ${#missing[@]} -gt 0 ]]; then
    log_info "installing prerequisites: ${missing[*]}"
    pkg_install "${missing[@]}" ca-certificates
  fi
}

ensure_docker() {
  # `docker info` covers both "CLI present" and "daemon reachable"
  # (incl. a mounted socket when rehearsing inside a container).
  if ! docker info >/dev/null 2>&1; then
    if ! command -v docker >/dev/null 2>&1; then
      log_info "installing Docker via get.docker.com ..."
      curl -fsSL https://get.docker.com -o /tmp/get-docker.sh ||
        die "could not download the Docker install script — install Docker manually: https://docs.docker.com/engine/install/"
      sh /tmp/get-docker.sh || die "Docker install failed — install manually: https://docs.docker.com/engine/install/"
      rm -f /tmp/get-docker.sh
    fi
    systemctl enable --now docker >/dev/null 2>&1 || service docker start >/dev/null 2>&1 || true
    docker info >/dev/null 2>&1 || die "the Docker daemon is not running and could not be started"
  fi
  if ! docker compose version >/dev/null 2>&1; then
    log_info "installing the docker compose plugin ..."
    case "$PKG_MGR" in
      apt | dnf | yum) pkg_install docker-compose-plugin ;;
      *) die "docker compose (v2 plugin) is missing — see https://docs.docker.com/compose/install/" ;;
    esac
    docker compose version >/dev/null 2>&1 || die "docker compose still unavailable after install"
  fi
}

# compose runs every docker compose command from the clone root — the
# compose file and .env both live there, so no flags are needed.
compose() { (cd "$APP_DIR" && docker compose "$@"); }

is_installed() { [[ -d "$APP_DIR/.git" ]]; }

# ---------- input helpers -----------------------------------------------------

prompt_default() { # <question> <default>
  local question="$1" default="$2" answer=""
  if [[ -t 0 ]]; then
    read -r -p "$question [$default]: " answer || true
  fi
  echo "${answer:-$default}"
}

gen_password() {
  # Finite first stage avoids the pipefail/SIGPIPE trap; alphanumeric
  # output survives the app's dotenv parser (it trims quotes/spaces).
  head -c 400 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9' | head -c 16
}

port_free() { # <port> — best effort; returns 0 (free) when undecidable
  local port="$1" listeners=""
  if command -v ss >/dev/null 2>&1; then
    listeners="$(ss -ltnH 2>/dev/null | awk '{print $4}')"
  elif command -v netstat >/dev/null 2>&1; then
    listeners="$(netstat -ltn 2>/dev/null | awk '{print $4}')"
  else
    return 0
  fi
  if grep -Eq "[:.]${port}\$" <<<"$listeners"; then
    return 1
  fi
  return 0
}

detect_ip() {
  local ip=""
  for url in "https://api.ipify.org" "https://ifconfig.me" "https://ipv4.icanhazip.com"; do
    ip="$(curl -4 -fsS --max-time 4 "$url" 2>/dev/null | tr -d '[:space:]')" && [[ -n "$ip" ]] && break
    ip=""
  done
  if [[ -z "$ip" ]] && command -v hostname >/dev/null 2>&1; then
    ip="$(hostname -I 2>/dev/null | awk '{print $1}')"
  fi
  echo "${ip:-<your-server-ip>}"
}

env_port() {
  # DASHBOARD_PORT from the live .env (default 8080).
  local port=""
  [[ -f "$APP_DIR/.env" ]] && port="$(grep -E '^DASHBOARD_PORT=' "$APP_DIR/.env" | tail -1 | cut -d= -f2 | tr -d '[:space:]')"
  echo "${port:-8080}"
}

# ---------- install steps -----------------------------------------------------

OPERATOR_USER=""
OPERATOR_PASS=""
DASH_PORT=""

write_env() {
  if [[ -f "$APP_DIR/.env" ]]; then
    log_info "existing .env found — keeping it untouched"
    return
  fi

  OPERATOR_USER="${XUI_SELLER_USERNAME:-$(prompt_default 'Dashboard username' 'admin')}"
  if [[ -n "${XUI_SELLER_PASSWORD:-}" ]]; then
    OPERATOR_PASS="$XUI_SELLER_PASSWORD"
  else
    local generated
    generated="$(gen_password)"
    OPERATOR_PASS="$(prompt_default 'Dashboard password' "$generated")"
  fi

  local attempt port
  port="${XUI_SELLER_PORT:-}"
  if [[ -z "$port" ]]; then
    for attempt in 1 2 3; do
      port="$(prompt_default 'Dashboard port' '8080')"
      if [[ "$port" =~ ^[0-9]+$ ]] && (( port >= 1 && port <= 65535 )) && port_free "$port"; then
        break
      fi
      log_warn "port '$port' is invalid or already in use"
      port=""
      [[ "$attempt" -eq 3 ]] && die "no usable dashboard port after 3 attempts"
      [[ -t 0 ]] || die "preset/default port unusable in non-interactive mode"
    done
  fi
  DASH_PORT="$port"

  cat > "$APP_DIR/.env" <<EOF
# Generated by deploy/install.sh on $(date -u +%Y-%m-%dT%H:%M:%SZ).
# Operator credentials are used ONCE to create the dashboard account;
# change the password from the dashboard afterwards.
OPERATOR_USERNAME=$OPERATOR_USER
OPERATOR_PASSWORD=$OPERATOR_PASS

# Host port the dashboard is published on.
DASHBOARD_PORT=$DASH_PORT
# Bind to 127.0.0.1 once a reverse proxy fronts the dashboard (Docs/DEPLOY.md).
# DASHBOARD_BIND=0.0.0.0

# Uncomment if this server cannot reach api.telegram.org directly, then
# run 'xui-seller update' to apply (env is read at every container start).
# TELEGRAM_PROXY=socks5://user:pass@host:port
EOF
  chmod 600 "$APP_DIR/.env"
  log_info ".env written to $APP_DIR/.env"
}

clone_or_update() {
  if is_installed; then
    if [[ -n "$(git -C "$APP_DIR" status --porcelain)" ]]; then
      log_warn "local changes in $APP_DIR will be discarded (configuration lives in .env and the dashboard, never in tracked files)"
    fi
    log_info "updating $APP_DIR from $BRANCH ..."
    git -C "$APP_DIR" fetch origin "$BRANCH"
    git -C "$APP_DIR" reset --hard "origin/$BRANCH"
  else
    log_info "cloning into $APP_DIR ..."
    git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$APP_DIR"
  fi
}

wait_healthy() { # <port>
  local port="$1" waited=0
  log_info "waiting for xui-seller to come up on port $port ..."
  while (( waited < 90 )); do
    if curl -fsS --max-time 3 "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1 ||
       curl -fsS --max-time 3 -o /dev/null "http://127.0.0.1:${port}/" >/dev/null 2>&1; then
      return 0
    fi
    sleep 3
    waited=$((waited + 3))
  done
  log_err "the app did not become healthy within 90s; recent logs:"
  compose logs --tail=50 app || true
  die "see the Troubleshooting section in Docs/DEPLOY.md"
}

install_cli() {
  cat > "$BIN_LINK" <<EOF
#!/usr/bin/env bash
exec bash "$APP_DIR/deploy/install.sh" "\$@"
EOF
  chmod 755 "$BIN_LINK"
}

print_summary() { # <fresh|update>
  local kind="$1" ip port
  ip="$(detect_ip)"
  port="$(env_port)"
  echo
  echo "${C_GREEN}==============================================================${C_RESET}"
  echo "  xui-seller is running"
  echo "${C_GREEN}==============================================================${C_RESET}"
  echo "  Dashboard:   http://${ip}:${port}"
  if [[ "$kind" == "fresh" ]]; then
    echo "  Username:    ${OPERATOR_USER}"
    echo "  Password:    ${OPERATOR_PASS}   (shown once — change it in the dashboard)"
  else
    echo "  Credentials: unchanged"
  fi
  echo "  Install dir: ${APP_DIR}"
  echo "  Data volume: xui-seller_xui_data (SQLite database)"
  echo "--------------------------------------------------------------"
  echo "  Manage:      xui-seller status | logs | update | uninstall"
  echo "--------------------------------------------------------------"
  echo "  Next steps:  open the dashboard, sign in, then in Settings"
  echo "  configure the bot token, the 3x-ui panel (Test -> pick an"
  echo "  inbound), your TRC-20 wallet + TronGrid API key, and your"
  echo "  plans — then press the Restart button in the banner."
  echo "  Full guide:  ${APP_DIR}/Docs/DEPLOY.md"
  echo "${C_GREEN}==============================================================${C_RESET}"
}

# ---------- subcommands ---------------------------------------------------------

cmd_install() {
  need_root
  check_os
  ensure_prereqs
  ensure_docker
  if is_installed; then
    log_info "existing installation detected — running update instead"
    cmd_update
    return
  fi
  clone_or_update
  write_env
  log_info "building and starting (first build takes a few minutes) ..."
  compose up -d --build
  wait_healthy "$(env_port)"
  install_cli
  print_summary fresh
}

cmd_update() {
  need_root
  check_os
  is_installed || die "no installation at $APP_DIR — run the installer first"
  docker info >/dev/null 2>&1 || die "the Docker daemon is not running"
  clone_or_update
  log_info "rebuilding and restarting ..."
  compose up -d --build
  wait_healthy "$(env_port)"
  install_cli
  print_summary update
}

cmd_uninstall() {
  need_root
  is_installed || die "no installation at $APP_DIR"
  [[ -t 0 ]] || die "uninstall is interactive only"

  local answer
  read -r -p "Stop and remove the xui-seller containers? [y/N]: " answer
  [[ "$answer" =~ ^[Yy]$ ]] || die "aborted"
  compose down

  read -r -p "Also DELETE the database volume (all users/orders/configs)? Type 'delete-data' to confirm, anything else keeps it: " answer
  if [[ "$answer" == "delete-data" ]]; then
    compose down --volumes
    log_info "data volume removed"
  else
    log_info "data volume kept (xui-seller_xui_data) — a reinstall will pick it up"
  fi

  local op_user=""
  [[ -f "$APP_DIR/.env" ]] && op_user="$(grep -E '^OPERATOR_USERNAME=' "$APP_DIR/.env" | tail -1 | cut -d= -f2)"
  read -r -p "Remove $APP_DIR (deletes .env — operator username is '${op_user:-?}') and $BIN_LINK? [y/N]: " answer
  if [[ "$answer" =~ ^[Yy]$ ]]; then
    rm -rf "$APP_DIR"
    rm -f "$BIN_LINK"
    log_info "removed $APP_DIR and $BIN_LINK"
  else
    log_info "kept $APP_DIR"
  fi
}

cmd_status() {
  is_installed || die "no installation at $APP_DIR"
  compose ps
  local port
  port="$(env_port)"
  if curl -fsS --max-time 3 "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1; then
    log_info "health: ok (http://127.0.0.1:${port}/api/health)"
  else
    log_warn "health: NOT responding on port ${port}"
  fi
  echo "raw equivalents: cd $APP_DIR && docker compose ps|logs|restart|down"
}

cmd_logs() {
  is_installed || die "no installation at $APP_DIR"
  compose logs -f --tail=100 "$@"
}

usage() {
  cat <<EOF
xui-seller installer/manager

Usage: $(basename "$0") [install|update|uninstall|status|logs]

  install     clone, configure (.env prompts), build, start (default)
  update      pull the latest code, rebuild, restart (keeps .env + data)
  uninstall   stop containers; optionally delete data and the install dir
  status      container state + health probe
  logs        follow application logs

Non-interactive presets: XUI_SELLER_USERNAME, XUI_SELLER_PASSWORD, XUI_SELLER_PORT
EOF
}

main() {
  case "${1:-install}" in
    install)   cmd_install ;;
    update)    cmd_update ;;
    uninstall) cmd_uninstall ;;
    status)    cmd_status ;;
    logs)      shift; cmd_logs "$@" ;;
    -h | --help | help) usage ;;
    *) usage; exit 1 ;;
  esac
}

# Guard lets tests `source` this file to unit-check the helpers.
if [[ "${BASH_SOURCE[0]:-}" == "$0" ]]; then
  main "$@"
fi
