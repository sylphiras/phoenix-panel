#!/usr/bin/env bash
# Phoenix panel installer.
#
#   curl -sSL https://raw.githubusercontent.com/sylphiras/phoenix-panel/main/install.sh | sudo bash
#
# Fresh install: installs MariaDB (unless you use your own database), creates
# the database, the configuration, an admin user, a systemd service and
# optionally an nginx site with a Let's Encrypt certificate.
#
# Existing Pterodactyl panel: Phoenix reuses its .env and database. Nothing
# in Pterodactyl's database is changed or deleted, so you can switch back.
#
# When run in a terminal it asks what to do: install (or update), uninstall
# or repair. --install, --uninstall and --repair skip that question; without
# a terminal it installs.
#
# Every question has a flag, so the script also works unattended; run it with
# --help to see them.
set -euo pipefail

REPO="sylphiras/phoenix-panel"
PREFIX="/usr/local/bin"
CONF_DIR="/etc/phoenix"
ENV_FILE="$CONF_DIR/.env"
SERVICE="phoenix"
RUN_USER="phoenix"
PTERO_ENV="/var/www/pterodactyl/.env"

# Options (flags override questions).
VERSION="latest"
DOMAIN=""
ADMIN_EMAIL=""
ADMIN_USER=""
ADMIN_PASSWORD=""
LE_EMAIL=""
TIMEZONE=""
MODE=""          # fresh | pterodactyl
USE_NGINX=""     # yes | no
USE_SSL=""       # yes | no
INSTALL_DB=""    # yes | no
DB_HOST="127.0.0.1"
DB_PORT="3306"
DB_NAME="phoenix"
DB_USER="phoenix"
DB_PASS=""
PORT="8080"
FROM_SOURCE="no"
ASSUME_YES="no"
ACTION=""        # install | uninstall | repair

# ---- Output helpers ----

if [ -t 1 ]; then
  C_RESET=$'\033[0m' C_BOLD=$'\033[1m' C_DIM=$'\033[2m' C_RED=$'\033[31m' C_GREEN=$'\033[32m' C_ORANGE=$'\033[38;5;208m'
else
  C_RESET="" C_BOLD="" C_DIM="" C_RED="" C_GREEN="" C_ORANGE=""
fi

info() { printf '%s==>%s %s\n' "$C_ORANGE" "$C_RESET" "$*"; }
ok() { printf '%s✓%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn() { printf '%s!%s %s\n' "$C_ORANGE" "$C_RESET" "$*" >&2; }
die() { printf '%serror:%s %s\n' "$C_RED" "$C_RESET" "$*" >&2; exit 1; }

# Questions read from the terminal even when the script is piped into bash.
TTY=""
if [ -r /dev/tty ] && (: </dev/tty) 2>/dev/null; then TTY=/dev/tty; fi

ask() { # ask VAR "Question" "default"
  local __var=$1 __q=$2 __def=${3-} __reply=""
  if [ -n "${!__var}" ]; then return; fi
  if [ "$ASSUME_YES" = yes ] || [ -z "$TTY" ]; then
    [ -n "$__def" ] || die "$__q: no value given (pass the matching flag, see --help)"
    printf -v "$__var" '%s' "$__def"
    return
  fi
  while :; do
    if [ -n "$__def" ]; then
      printf '%s %s[%s]%s: ' "$__q" "$C_DIM" "$__def" "$C_RESET" >"$TTY"
    else
      printf '%s: ' "$__q" >"$TTY"
    fi
    IFS= read -r __reply <"$TTY" || true
    __reply=${__reply:-$__def}
    [ -n "$__reply" ] && break
  done
  printf -v "$__var" '%s' "$__reply"
}

ask_secret() { # ask_secret VAR "Question"
  local __var=$1 __q=$2 __ans=""
  if [ -n "${!__var}" ]; then return; fi
  [ -n "$TTY" ] && [ "$ASSUME_YES" != yes ] || return 0
  printf '%s: ' "$__q" >"$TTY"
  IFS= read -rs __ans <"$TTY" || true
  printf '\n' >"$TTY"
  printf -v "$__var" '%s' "$__ans"
}

yes_no() { # yes_no VAR "Question" default(yes|no)
  local __var=$1 __q=$2 __def=$3 __yn=""
  if [ -n "${!__var}" ]; then return; fi
  ask __yn "$__q (yes/no)" "$__def"
  case "${__yn,,}" in y | yes) printf -v "$__var" yes ;; *) printf -v "$__var" no ;; esac
}

usage() {
  cat <<EOF
Phoenix installer

Usage: install.sh [options]

  --version TAG            release to install (default: latest)
  --from-source            build from source instead (needs Go and Node.js)
  --mode fresh|pterodactyl install on a new database, or reuse an existing
                           Pterodactyl panel's .env and database
  --pterodactyl-env PATH   Pterodactyl .env to reuse (default $PTERO_ENV)
  --domain NAME            the panel's domain, e.g. panel.example.com
  --port N                 local port Phoenix listens on (default $PORT)
  --timezone ZONE          e.g. Europe/Berlin (default: the system's)
  --nginx / --no-nginx     set up nginx as a reverse proxy
  --ssl / --no-ssl         get a Let's Encrypt certificate with certbot
  --le-email ADDRESS       e-mail for Let's Encrypt
  --install-db / --no-install-db
                           install MariaDB locally (fresh installs)
  --db-host, --db-port, --db-name, --db-user, --db-password
                           database to use (fresh installs)
  --admin-email, --admin-username, --admin-password
                           the first administrator (fresh installs)
  -y, --yes                accept the defaults for every question
  --install                install Phoenix, or update it if it is installed
  --uninstall              remove the Phoenix service, binary and nginx site
                           (keeps the database)
  --repair                 reinstall the binary, rewrite the service, fix file
                           permissions, run migrations and restart Phoenix
  -h, --help               show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION=$2; shift ;;
    --from-source) FROM_SOURCE=yes ;;
    --mode) MODE=$2; shift ;;
    --pterodactyl-env) PTERO_ENV=$2; shift ;;
    --domain) DOMAIN=$2; shift ;;
    --port) PORT=$2; shift ;;
    --timezone) TIMEZONE=$2; shift ;;
    --nginx) USE_NGINX=yes ;;
    --no-nginx) USE_NGINX=no ;;
    --ssl) USE_SSL=yes ;;
    --no-ssl) USE_SSL=no ;;
    --le-email) LE_EMAIL=$2; shift ;;
    --install-db) INSTALL_DB=yes ;;
    --no-install-db) INSTALL_DB=no ;;
    --db-host) DB_HOST=$2; shift ;;
    --db-port) DB_PORT=$2; shift ;;
    --db-name) DB_NAME=$2; shift ;;
    --db-user) DB_USER=$2; shift ;;
    --db-password) DB_PASS=$2; shift ;;
    --admin-email) ADMIN_EMAIL=$2; shift ;;
    --admin-username) ADMIN_USER=$2; shift ;;
    --admin-password) ADMIN_PASSWORD=$2; shift ;;
    -y | --yes) ASSUME_YES=yes ;;
    --install) ACTION=install ;;
    --uninstall) ACTION=uninstall ;;
    --repair) ACTION=repair ;;
    -h | --help) usage; exit 0 ;;
    *) usage; die "unknown option $1" ;;
  esac
  shift
done

# ---- Checks ----

[ "$(id -u)" -eq 0 ] || die "run this script as root (for example with sudo)"
[ -r /etc/os-release ] || die "cannot detect the operating system (/etc/os-release is missing)"
# Read os-release in a subshell: it defines VERSION (e.g. "24.04.3 LTS (Noble
# Numbat)"), which would otherwise overwrite the release to download.
os_field() { (. /etc/os-release && eval "printf '%s' \"\${$1:-}\""); }
OS_ID=$(os_field ID)
OS_ID_LIKE=$(os_field ID_LIKE)
OS_NAME=$(os_field PRETTY_NAME)
case "$OS_ID:$OS_ID_LIKE" in
  ubuntu:* | debian:* | *:*debian*) PKG=apt ;;
  rhel:* | rocky:* | almalinux:* | centos:* | fedora:* | *:*rhel* | *:*fedora*) PKG=dnf ;;
  *) die "unsupported system ${OS_NAME:-unknown}; Phoenix supports Debian, Ubuntu and RHEL-compatible systems" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) die "unsupported CPU architecture $(uname -m) (amd64 and arm64 are supported)" ;;
esac
command -v systemctl >/dev/null || die "systemd is required"

pkg_install() {
  if [ "$PKG" = apt ]; then
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$@" >/dev/null
  else
    dnf install -y -q "$@" >/dev/null
  fi
}

pkg_update_once() {
  if [ "$PKG" = apt ] && [ -z "${APT_UPDATED:-}" ]; then
    apt-get update -qq >/dev/null
    APT_UPDATED=1
  fi
}

need() { # need command package
  command -v "$1" >/dev/null && return
  pkg_update_once
  pkg_install "$2"
}

random_password() { tr -dc 'A-Za-z0-9' </dev/urandom | head -c "${1:-32}" || true; }

printf '\n%s  Phoenix%s — a modern panel for Pterodactyl Wings\n\n' "$C_BOLD$C_ORANGE" "$C_RESET"

# ---- What to do ----

if [ -z "$ACTION" ]; then
  if [ -n "$TTY" ] && [ "$ASSUME_YES" != yes ]; then
    installed=""
    [ -x "$PREFIX/phoenix" ] && [ -f "$ENV_FILE" ] && installed=yes
    if [ -n "$installed" ]; then
      printf '  1) Update      %sdownload the latest release and restart%s\n' "$C_DIM" "$C_RESET" >"$TTY"
    else
      printf '  1) Install\n' >"$TTY"
    fi
    printf '  2) Uninstall   %sremove the service, binary and nginx site; keeps the database%s\n' "$C_DIM" "$C_RESET" >"$TTY"
    printf '  3) Repair      %sreinstall the binary and service, fix permissions, restart%s\n\n' "$C_DIM" "$C_RESET" >"$TTY"
    choice=""
    while :; do
      ask choice "Choose an option" 1
      case "${choice,,}" in
        1 | install | update) ACTION=install ;;
        2 | uninstall) ACTION=uninstall ;;
        3 | repair) ACTION=repair ;;
        *) warn "enter 1, 2 or 3"; choice=""; continue ;;
      esac
      break
    done
    printf '\n' >"$TTY"
  else
    ACTION=install
  fi
fi

# ---- Uninstall ----

if [ "$ACTION" = uninstall ]; then
  if [ ! -e "$PREFIX/phoenix" ] && [ ! -e "/etc/systemd/system/$SERVICE.service" ]; then
    warn "Phoenix does not look installed here; removing whatever is left"
  fi
  if [ -n "$TTY" ] && [ "$ASSUME_YES" != yes ]; then
    confirm=""
    yes_no confirm "Remove Phoenix from this server" no
    [ "$confirm" = yes ] || die "cancelled; nothing was changed"
  fi
  info "Removing Phoenix"
  systemctl disable --now "$SERVICE" >/dev/null 2>&1 || true
  rm -f "/etc/systemd/system/$SERVICE.service" "$PREFIX/phoenix"
  rm -f /etc/nginx/sites-enabled/phoenix.conf /etc/nginx/sites-available/phoenix.conf /etc/nginx/conf.d/phoenix.conf
  systemctl daemon-reload
  # Undo what an install on top of Pterodactyl switched off.
  for f in /etc/nginx/sites-enabled/pterodactyl.conf.disabled-by-phoenix /etc/nginx/conf.d/pterodactyl.conf.disabled-by-phoenix; do
    if [ -e "$f" ]; then mv "$f" "${f%.disabled-by-phoenix}"; ok "Re-enabled Pterodactyl's nginx site ${f%.disabled-by-phoenix}"; fi
  done
  if crontab -l 2>/dev/null | grep -q '^# disabled by phoenix: '; then
    crontab -l 2>/dev/null | sed 's/^# disabled by phoenix: //' | crontab -
    systemctl enable --now pteroq >/dev/null 2>&1 || true
    ok "Re-enabled Pterodactyl's queue worker (pteroq) and cron job"
  fi
  if command -v nginx >/dev/null && nginx -t >/dev/null 2>&1; then systemctl reload nginx || true; fi
  if [ -d "$CONF_DIR" ] && [ -n "$TTY" ] && [ "$ASSUME_YES" != yes ]; then
    remove_conf=""
    yes_no remove_conf "Also delete the configuration in $CONF_DIR (APP_KEY and database settings)" no
    if [ "$remove_conf" = yes ]; then
      rm -rf "$CONF_DIR"
      ok "Deleted $CONF_DIR"
    fi
  fi
  ok "Phoenix removed. The database was kept; drop it yourself if you no longer need it."
  exit 0
fi

# ---- Get the binary ----

install_binary() {
  local tmp
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' RETURN
  if [ "$FROM_SOURCE" = yes ]; then
    command -v go >/dev/null || die "--from-source needs Go (https://go.dev/dl/)"
    command -v npm >/dev/null || die "--from-source needs Node.js 22 or newer"
    need git git
    need make make
    info "Building Phoenix from source"
    local ref=main
    [ "$VERSION" != latest ] && ref=$VERSION
    git clone -q --depth 1 --branch "$ref" "https://github.com/$REPO.git" "$tmp/src"
    make -C "$tmp/src" build >/dev/null
    install -m 0755 "$tmp/src/bin/phoenix" "$PREFIX/phoenix"
  else
    need curl curl
    local base="https://github.com/$REPO/releases/latest/download"
    [ "$VERSION" != latest ] && base="https://github.com/$REPO/releases/download/$VERSION"
    info "Downloading Phoenix ($VERSION, linux-$ARCH)"
    curl -fsSL "$base/phoenix-linux-$ARCH" -o "$tmp/phoenix" ||
      die "download failed. If no release exists yet, run the installer with --from-source"
    if curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt" 2>/dev/null; then
      local want got
      want=$(awk -v f="phoenix-linux-$ARCH" '$2 == f {print $1}' "$tmp/checksums.txt")
      got=$(sha256sum "$tmp/phoenix" | awk '{print $1}')
      [ -z "$want" ] || [ "$want" = "$got" ] || die "checksum mismatch for the downloaded binary"
    fi
    install -m 0755 "$tmp/phoenix" "$PREFIX/phoenix"
  fi
  ok "Installed $("$PREFIX/phoenix" version)"
}

phx() { "$PREFIX/phoenix" -env "$ENV_FILE" "$@"; }

write_service() {
cat >"/etc/systemd/system/$SERVICE.service" <<EOF
[Unit]
Description=Phoenix panel
After=network-online.target mariadb.service mysql.service
Wants=network-online.target

[Service]
User=$RUN_USER
Group=$RUN_USER
ExecStart=$PREFIX/phoenix -env $ENV_FILE serve
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadOnlyPaths=$CONF_DIR

[Install]
WantedBy=multi-user.target
EOF
}

ensure_user() {
  if ! id "$RUN_USER" >/dev/null 2>&1; then
    useradd --system --home-dir /var/lib/phoenix --create-home --shell /usr/sbin/nologin "$RUN_USER"
  fi
}

env_value() { grep -E "^$1=" "$2" 2>/dev/null | tail -n1 | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//' || true; }

wait_healthy() { # wait_healthy port
  for _ in $(seq 1 20); do
    curl -fsS "http://127.0.0.1:$1/api/phoenix/health" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  return 1
}

# ---- Repair ----

if [ "$ACTION" = repair ]; then
  [ -f "$ENV_FILE" ] || die "Phoenix is not installed here ($ENV_FILE is missing); choose Install instead"
  info "Repairing Phoenix"
  ensure_user
  install_binary
  install -d -m 0750 -o root -g "$RUN_USER" "$CONF_DIR"
  chown root:"$RUN_USER" "$ENV_FILE"
  chmod 0640 "$ENV_FILE"
  ok "Fixed permissions on $CONF_DIR"
  write_service
  systemctl daemon-reload
  systemctl enable "$SERVICE" >/dev/null 2>&1
  ok "Rewrote the phoenix service"
  info "Running database migrations"
  phx migrate
  if command -v nginx >/dev/null && ls /etc/nginx/sites-enabled/phoenix.conf /etc/nginx/conf.d/phoenix.conf >/dev/null 2>&1; then
    if nginx -t >/dev/null 2>&1; then
      systemctl enable --now nginx >/dev/null 2>&1 || true
      systemctl reload nginx || true
      ok "nginx configuration is valid"
    else
      warn "nginx rejects its configuration; run 'nginx -t' to see why"
    fi
  fi
  systemctl restart "$SERVICE"
  listen=$(env_value PHOENIX_LISTEN "$ENV_FILE")
  port=${listen##*:}
  if wait_healthy "${port:-8080}"; then
    ok "Phoenix is repaired and running"
  else
    warn "Phoenix did not answer on port ${port:-8080}; see 'journalctl -u $SERVICE -n 50'"
    exit 1
  fi
  exit 0
fi

# ---- Update an existing install ----

if [ -x "$PREFIX/phoenix" ] && [ -f "$ENV_FILE" ] && [ -z "$MODE" ]; then
  info "Phoenix is already installed: updating it"
  install_binary
  chown root:"$RUN_USER" "$ENV_FILE" 2>/dev/null || true
  phx migrate
  systemctl restart "$SERVICE"
  ok "Phoenix updated and restarted"
  exit 0
fi

# ---- Questions ----

if [ -z "$MODE" ]; then
  if [ -f "$PTERO_ENV" ]; then
    info "Found a Pterodactyl panel at $(dirname "$PTERO_ENV")"
    ans=""
    yes_no ans "Use its database and settings? Servers, users and nodes keep working" yes
    if [ "$ans" = yes ]; then MODE=pterodactyl; else MODE=fresh; fi
  else
    MODE=fresh
  fi
fi
case "$MODE" in fresh | pterodactyl) ;; *) die "--mode must be fresh or pterodactyl" ;; esac

default_tz=$(timedatectl show -p Timezone --value 2>/dev/null || true)
default_domain=$(hostname -f 2>/dev/null || hostname)
if [ "$MODE" = pterodactyl ]; then
  old_url=$(env_value APP_URL "$PTERO_ENV")
  old_tz=$(env_value APP_TIMEZONE "$PTERO_ENV")
  [ -n "$old_tz" ] && default_tz=$old_tz
  if [ -n "$old_url" ]; then
    default_domain=${old_url#*://}
    default_domain=${default_domain%%/*}
    default_domain=${default_domain%%:*}
  fi
fi
# Turn what people commonly type into an IANA zone, and re-ask for anything
# unknown. "EST" alone is a fixed UTC-5 zone with no daylight saving time.
normalize_tz() {
  case "${1^^}" in
    EST | EDT | ET | EST5EDT) echo America/New_York ;;
    CST | CDT | CT | CST6CDT) echo America/Chicago ;;
    MST | MDT | MT | MST7MDT) echo America/Denver ;;
    PST | PDT | PT | PST8PDT) echo America/Los_Angeles ;;
    AKST | AKDT) echo America/Anchorage ;;
    HST) echo Pacific/Honolulu ;;
    BST) echo Europe/London ;;
    CET | CEST) echo Europe/Berlin ;;
    GMT | UTC | Z | ETC/UTC) echo UTC ;;
    *) echo "$1" ;;
  esac
}
valid_tz() { [ -f "/usr/share/zoneinfo/$1" ] || [ ! -d /usr/share/zoneinfo ]; }
while :; do
  ask TIMEZONE "Timezone" "${default_tz:-UTC}"
  tz=$(normalize_tz "$TIMEZONE")
  [ "$tz" != "$TIMEZONE" ] && info "Using timezone $tz for $TIMEZONE"
  TIMEZONE=$tz
  valid_tz "$TIMEZONE" && break
  if [ "$ASSUME_YES" = yes ] || [ -z "$TTY" ]; then die "unknown timezone $TIMEZONE (use a name like America/New_York or Europe/Berlin)"; fi
  warn "unknown timezone $TIMEZONE; use a name like America/New_York or Europe/Berlin"
  TIMEZONE=""
done
ask DOMAIN "Domain or IP address of the panel" "$default_domain"
yes_no USE_NGINX "Set up nginx as a reverse proxy" yes
if [ "$USE_NGINX" = yes ]; then
  if [[ "$DOMAIN" =~ ^[0-9.]+$ ]]; then USE_SSL=${USE_SSL:-no}; fi
  yes_no USE_SSL "Get a free HTTPS certificate from Let's Encrypt (the domain must point at this server)" yes
  if [ "$USE_SSL" = yes ]; then ask LE_EMAIL "E-mail address for Let's Encrypt" "${ADMIN_EMAIL:-}"; fi
else
  USE_SSL=no
fi
SCHEME=http
[ "$USE_SSL" = yes ] && SCHEME=https
if [ "$USE_NGINX" = yes ]; then
  URL="$SCHEME://$DOMAIN"
  LISTEN="127.0.0.1:$PORT"
else
  URL="http://$DOMAIN:$PORT"
  LISTEN=":$PORT"
fi

if [ "$MODE" = fresh ]; then
  yes_no INSTALL_DB "Install MariaDB on this server" yes
  ask ADMIN_EMAIL "Administrator e-mail" ""
  ask ADMIN_USER "Administrator username" "admin"
  ask_secret ADMIN_PASSWORD "Administrator password (8+ characters, upper and lower case, a number; empty to generate one)"
fi

# ---- System user and binary ----

ensure_user
install_binary
install -d -m 0750 -o root -g "$RUN_USER" "$CONF_DIR"

# ---- Configuration ----

if [ "$MODE" = pterodactyl ]; then
  [ -f "$PTERO_ENV" ] || die "$PTERO_ENV does not exist"
  info "Copying $PTERO_ENV to $ENV_FILE"
  install -m 0640 -o root -g "$RUN_USER" "$PTERO_ENV" "$ENV_FILE"
  grep -q '^APP_KEY=.\+' "$ENV_FILE" || die "$PTERO_ENV has no APP_KEY"
else
  touch "$ENV_FILE"
  chmod 0640 "$ENV_FILE"
  chown root:"$RUN_USER" "$ENV_FILE"
  if [ "$INSTALL_DB" = yes ]; then
    info "Installing MariaDB"
    pkg_update_once
    if [ "$PKG" = apt ]; then pkg_install mariadb-server; else pkg_install mariadb-server; fi
    systemctl enable --now mariadb >/dev/null 2>&1 || systemctl enable --now mysql >/dev/null 2>&1
    DB_HOST=127.0.0.1
    DB_PORT=3306
    [ -n "$DB_PASS" ] || DB_PASS=$(random_password 32)
    mysql -u root <<SQL
CREATE DATABASE IF NOT EXISTS \`$DB_NAME\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS '$DB_USER'@'127.0.0.1' IDENTIFIED BY '$DB_PASS';
ALTER USER '$DB_USER'@'127.0.0.1' IDENTIFIED BY '$DB_PASS';
GRANT ALL PRIVILEGES ON \`$DB_NAME\`.* TO '$DB_USER'@'127.0.0.1';
FLUSH PRIVILEGES;
SQL
    ok "Created database $DB_NAME and user $DB_USER"
  else
    ask DB_HOST "Database host" "$DB_HOST"
    ask DB_PORT "Database port" "$DB_PORT"
    ask DB_NAME "Database name" "$DB_NAME"
    ask DB_USER "Database user" "$DB_USER"
    ask_secret DB_PASS "Database password"
  fi
  phx key:generate
  phx environment:database --no-interaction --host "$DB_HOST" --port "$DB_PORT" --database "$DB_NAME" --username "$DB_USER" --password "$DB_PASS"
fi

author_flag=()
[ -n "$ADMIN_EMAIL" ] && author_flag=(--author "$ADMIN_EMAIL")
phx environment:setup --no-interaction --url "$URL" --timezone "$TIMEZONE" --listen "$LISTEN" "${author_flag[@]}"
chown root:"$RUN_USER" "$ENV_FILE"
chmod 0640 "$ENV_FILE"

info "Preparing the database"
phx migrate

if [ "$MODE" = fresh ]; then
  GENERATED=""
  if [ -z "$ADMIN_PASSWORD" ]; then
    ADMIN_PASSWORD="$(random_password 14)Aa1"
    GENERATED=yes
  fi
  phx user:make --no-interaction --admin yes --email "$ADMIN_EMAIL" --username "$ADMIN_USER" \
    --name-first Admin --name-last User --password "$ADMIN_PASSWORD" >/dev/null
  ok "Created administrator $ADMIN_USER"
fi

# Pterodactyl's queue worker and cron would run schedules a second time.
if [ "$MODE" = pterodactyl ]; then
  STOP_PTERO=""
  yes_no STOP_PTERO "Stop Pterodactyl's queue worker (pteroq) and cron job so schedules do not run twice" yes
  if [ "$STOP_PTERO" = yes ]; then
    systemctl disable --now pteroq >/dev/null 2>&1 || true
    if crontab -l 2>/dev/null | grep -q 'artisan schedule:run' ; then
      crontab -l 2>/dev/null | sed '/artisan schedule:run/ s/^#*/# disabled by phoenix: /' | crontab -
    fi
    ok "Stopped pteroq and commented out the artisan cron job (undo with 'systemctl enable --now pteroq' and 'crontab -e')"
  fi
fi

# ---- Service ----

write_service
systemctl daemon-reload
systemctl enable --now "$SERVICE" >/dev/null 2>&1
systemctl restart "$SERVICE"
ok "Started the phoenix service"

# ---- nginx ----

if [ "$USE_NGINX" = yes ]; then
  info "Configuring nginx"
  need nginx nginx
  if [ -d /etc/nginx/sites-available ]; then
    SITE=/etc/nginx/sites-available/phoenix.conf
    ln -sf "$SITE" /etc/nginx/sites-enabled/phoenix.conf
  else
    SITE=/etc/nginx/conf.d/phoenix.conf
  fi
  if [ "$MODE" = pterodactyl ]; then
    for f in /etc/nginx/sites-enabled/pterodactyl.conf /etc/nginx/conf.d/pterodactyl.conf; do
      if [ -e "$f" ]; then
        mv "$f" "$f.disabled-by-phoenix"
        warn "Disabled Pterodactyl's nginx site ($f). Rename it back and remove $SITE to switch back."
      fi
    done
  fi
  cat >"$SITE" <<EOF
server {
    listen 80;
    server_name $DOMAIN;
    client_max_body_size 100m;

    location / {
        proxy_pass http://127.0.0.1:$PORT;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
        proxy_read_timeout 300s;
    }
}
EOF
  nginx -t >/dev/null 2>&1 || die "nginx rejected the configuration; check $SITE"
  systemctl enable --now nginx >/dev/null 2>&1
  systemctl reload nginx
  if [ "$USE_SSL" = yes ]; then
    info "Requesting a Let's Encrypt certificate"
    pkg_update_once
    if [ "$PKG" = apt ]; then pkg_install certbot python3-certbot-nginx; else pkg_install certbot python3-certbot-nginx; fi
    if certbot --nginx --non-interactive --agree-tos --redirect -m "$LE_EMAIL" -d "$DOMAIN" >/dev/null 2>&1; then
      ok "HTTPS enabled for $DOMAIN"
    else
      warn "certbot failed. The panel works over http; run 'certbot --nginx -d $DOMAIN' once the domain points here."
      phx environment:setup --no-interaction --url "http://$DOMAIN" --timezone "$TIMEZONE" --listen "$LISTEN" >/dev/null
      sed -i 's/^SESSION_SECURE_COOKIE=.*/SESSION_SECURE_COOKIE=false/' "$ENV_FILE"
      systemctl restart "$SERVICE"
      URL="http://$DOMAIN"
    fi
  fi
fi

# ---- Done ----

wait_healthy "$PORT" || true

printf '\n%sPhoenix is ready.%s\n\n' "$C_BOLD$C_GREEN" "$C_RESET"
printf '  Panel:   %s\n' "$URL"
if [ "$MODE" = fresh ]; then
  printf '  Login:   %s\n' "$ADMIN_USER"
  [ -n "$GENERATED" ] && printf '  Password: %s  %s(shown once, change it after you sign in)%s\n' "$ADMIN_PASSWORD" "$C_DIM" "$C_RESET"
else
  printf '  Sign in with your Pterodactyl account. Wings needs no changes'
  [ "$USE_NGINX" = yes ] && printf ' as long as the panel keeps its address'
  printf '.\n'
fi
printf '  Config:  %s\n' "$ENV_FILE"
printf '  Logs:    journalctl -u %s -f\n' "$SERVICE"
printf '  Update, repair or uninstall: run this installer again\n\n'
