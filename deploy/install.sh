#!/usr/bin/env bash
#
# Installs mad-dash in one Linux server, from a checkout. Running it again updates it.
#
#   sudo ./deploy/install.sh --domain bi.example.com   # https, with Caddy in front
#   sudo ./deploy/install.sh                           # http on port 8080
#   sudo ./deploy/install.sh --small                   # one container, without PostgreSQL
#
# Options: --domain NAME, --email ADDRESS (for Let's Encrypt), --dir PATH, --small, --lake (copies
# of whole tables, which need about 3 GB of memory more).
#
# It installs Docker when it is missing (it asks first), writes the settings and the secrets
# to /opt/mad-dash once, starts the containers, and a systemd unit brings them back after a
# restart of the server.

set -euo pipefail

INSTALL_DIR="${MD_INSTALL_DIR:-/opt/mad-dash}"
DOMAIN=""
EMAIL=""
SMALL=""
LAKE=""

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

bold() { printf '\033[1m%s\033[0m\n' "$*"; }
info() { printf '\033[36m▸\033[0m %s\n' "$*"; }
ok()   { printf '\033[32m✓\033[0m %s\n' "$*"; }
warn() { printf '\033[33m!\033[0m %s\n' "$*"; }
die()  { printf '\033[31m✗\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --domain) DOMAIN="${2:-}"; shift 2 ;;
    --email)  EMAIL="${2:-}";  shift 2 ;;
    --dir)    INSTALL_DIR="${2:-}"; shift 2 ;;
    --small)  SMALL=true; shift ;;
    --lake)   LAKE=true; shift ;;
    -h|--help)
      sed -n '2,15p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) die "unknown option: $1 (try --help)" ;;
  esac
done

[ "$(id -u)" -eq 0 ] || die "run as root (sudo ./deploy/install.sh)"
[ -f "$REPO_ROOT/Dockerfile" ] || die "run this from a mad-dash checkout — $REPO_ROOT/Dockerfile not found"

# ------------------------------------------------------------------ docker
if ! command -v docker >/dev/null 2>&1; then
  warn "Docker is not installed."
  printf 'Install it now with the official convenience script? [y/N] '
  read -r reply
  case "$reply" in
    [yY]*) curl -fsSL https://get.docker.com | sh ;;
    *) die "Docker is required. See https://docs.docker.com/engine/install/" ;;
  esac
fi

docker compose version >/dev/null 2>&1 \
  || die "the Docker Compose v2 plugin is required (docker compose version)"

ok "docker $(docker --version | awk '{print $3}' | tr -d ,)"

# ------------------------------------------------------------------- layout
mkdir -p "$INSTALL_DIR"
# An update keeps the kind of installation, or it would start with another, empty database.
STACK=prod
if [ -f "$INSTALL_DIR/compose.yml" ]; then
  grep -q 'image: postgres' "$INSTALL_DIR/compose.yml" || STACK=small
  [ -z "$SMALL" ] || [ "$STACK" = small ] || die "this installation has PostgreSQL; --small is only for a new one"
elif [ -n "$SMALL" ]; then
  STACK=small
fi
# The image is built from the checkout, so the update is the one of `git pull`.
sed "s|context: \.\.|context: $REPO_ROOT|" "$REPO_ROOT/docker/compose.$STACK.yml" > "$INSTALL_DIR/compose.yml"
ok "stack written to $INSTALL_DIR/compose.yml ($STACK)"

ENV_FILE="$INSTALL_DIR/.env.prod"

NEW=false
if [ ! -f "$ENV_FILE" ]; then
  NEW=true
  cp "$REPO_ROOT/docker/.env.prod.example" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "created $ENV_FILE"
fi

# Never overwrites a value that is already set: on an upgrade this must be a
# no-op, because regenerating APP_KEY orphans every stored credential.
fill() {
  grep -q "^$1=." "$ENV_FILE" || { set_value "$1" "$2"; ok "generated $1"; }
}

set_value() {
  value="$2" awk -v name="$1" '
    index($0, name "=") == 1 { print name "=" ENVIRON["value"]; done = 1; next }
    { print }
    END { if (!done) print name "=" ENVIRON["value"] }' "$ENV_FILE" > "$ENV_FILE.new"
  chmod 600 "$ENV_FILE.new"
  mv "$ENV_FILE.new" "$ENV_FILE"
}

fill APP_KEY "base64:$(openssl rand -base64 32)"
fill MD_EMBED_SECRET "$(openssl rand -hex 32)"
fill POSTGRES_PASSWORD "$(openssl rand -hex 24)"
if [ -n "$LAKE" ]; then
  set_value COMPOSE_PROFILES lake
  set_value MD_LAKE_SOCKET /data/lake/engine.sock
fi

# --------------------------------------------------------------------- TLS
if [ -n "$DOMAIN" ]; then
  set_value APP_URL "https://$DOMAIN"
  # Caddy owns 80/443 and proxies to the app on loopback; the app container
  # is no longer published to the world, so whoever calls it may say who the visitor is.
  set_value MD_HTTP_PORT "127.0.0.1:8080"
  set_value MD_TRUSTED_PROXIES "*"

  cat > "$INSTALL_DIR/Caddyfile" <<CADDY
# Automatic Let's Encrypt certificates. mad-dash serves the studio, the embed
# entry, the /p/{token} public page and the API from one origin, so this is a
# single reverse-proxy rule and nothing else.
$DOMAIN {
${EMAIL:+	tls $EMAIL
}	encode zstd gzip
	# A spreadsheet has up to 10 MB (MD_UPLOAD_MAX_KB).
	request_body {
		max_size 64MB
	}
	reverse_proxy 127.0.0.1:8080
}
CADDY

  cat > "$INSTALL_DIR/compose.tls.yml" <<'CADDYCOMPOSE'
# TLS front door. Separate file so the core stack stays identical whether or
# not a domain is configured.
services:
  caddy:
    image: caddy:2-alpine
    restart: unless-stopped
    network_mode: host
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy-data:/data
      - caddy-config:/config

volumes:
  caddy-data:
  caddy-config:
CADDYCOMPOSE

  COMPOSE_FILES="-f $INSTALL_DIR/compose.yml -f $INSTALL_DIR/compose.tls.yml"
  ok "TLS front door configured for $DOMAIN"
  warn "point an A/AAAA record at this host before the first request, or the certificate order fails"
elif [ -f "$INSTALL_DIR/compose.tls.yml" ]; then
  COMPOSE_FILES="-f $INSTALL_DIR/compose.yml -f $INSTALL_DIR/compose.tls.yml"
  ok "keeping the domain of this installation"
else
  address="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  [ "$NEW" = false ] || set_value APP_URL "http://${address:-localhost}:8080"
  COMPOSE_FILES="-f $INSTALL_DIR/compose.yml"
  warn "no --domain given: serving plain HTTP on :8080."
  warn "studio tokens and embed JWTs ride in headers — put TLS in front before real use."
fi

# ------------------------------------------------------------------ systemd
if command -v systemctl >/dev/null 2>&1; then
  cat > /etc/systemd/system/mad-dash.service <<UNIT
[Unit]
Description=mad-dash
Requires=docker.service
After=docker.service network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
WorkingDirectory=$INSTALL_DIR
# --env-file and -f are repeated here rather than relying on defaults, so the
# unit keeps working if someone renames the directory.
ExecStart=/usr/bin/docker compose --env-file $ENV_FILE $COMPOSE_FILES up -d --remove-orphans
ExecStop=/usr/bin/docker compose --env-file $ENV_FILE $COMPOSE_FILES down
TimeoutStartSec=0
# The jobs that are running end before the containers stop.
TimeoutStopSec=infinity

[Install]
WantedBy=multi-user.target
UNIT

  systemctl daemon-reload
  systemctl enable mad-dash.service >/dev/null 2>&1 || true
  ok "systemd unit installed (mad-dash.service)"
else
  warn "no systemd: start the stack yourself and arrange for it to survive a reboot"
fi

# --------------------------------------------------------------------- boot
bold ""
info "building the image (first run takes a few minutes)…"
MD_VERSION="$(git -c safe.directory="$REPO_ROOT" -C "$REPO_ROOT" describe --tags --always 2>/dev/null || true)"
export MD_VERSION
docker compose --env-file "$ENV_FILE" $COMPOSE_FILES build

info "starting the stack…"
docker compose --env-file "$ENV_FILE" $COMPOSE_FILES up -d --remove-orphans

info "waiting for readiness…"
READY="http://127.0.0.1:$(sed -n 's/^MD_HTTP_PORT=//p' "$ENV_FILE" | sed 's/.*://')/api/v1/ready"
for _ in $(seq 1 60); do
  if curl -fsS "$READY" >/dev/null 2>&1; then
    ok "mad-dash is ready"
    break
  fi
  sleep 2
done

curl -fsS "$READY" >/dev/null 2>&1 || {
  err_logs=$(docker compose --env-file "$ENV_FILE" $COMPOSE_FILES logs --tail=40 app 2>&1 || true)
  printf '%s\n' "$err_logs" >&2
  die "the app did not become ready — see the logs above"
}

bold ""
if [ "$NEW" = true ]; then
  bold "  mad-dash installed"
else
  bold "  mad-dash updated"
fi
printf '   url        %s\n' "$(grep '^APP_URL=' "$ENV_FILE" | cut -d= -f2-)"
printf '   config     %s   (mode 600 — it holds APP_KEY)\n' "$ENV_FILE"
printf '   control    systemctl {start,stop,restart} mad-dash\n'
printf '   logs       docker compose --env-file %s %s logs -f\n' "$ENV_FILE" "$COMPOSE_FILES"
printf '   upgrade    git pull && sudo %s\n' "$0"
printf '\n'
printf '   BACK UP %s AND THE DATABASE TOGETHER.\n' "$ENV_FILE"
printf '   APP_KEY decrypts every stored data source credential; a database\n'
printf '   restored without it has no usable connections.\n'
printf '   Backup and restore commands: docs/self-hosting.md § Backup and restore\n\n'
