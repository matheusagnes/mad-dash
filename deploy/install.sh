#!/usr/bin/env bash
#
# mad-dash — one-VM installer for a fresh Linux host.
#
# WHY THIS AND NOT A TERRAFORM MODULE
# -----------------------------------
# The people who self-host an open-source BI tool land in two groups. The ones
# with a Kubernetes cluster already have their own IaC and want a chart — that
# is deploy/helm/mad-dash. Everyone else has ONE virtual machine from a
# provider they picked for unrelated reasons, and what they need is "ssh in,
# run one thing, get a working install with TLS".
#
# A Terraform module cannot serve that second group without choosing a cloud:
# an AWS module is useless on Hetzner, a GCP module is useless on a bare VPS,
# and maintaining three of them means three ways to be subtly out of date.
# Worse, the part Terraform would automate (create a VM, open two ports) is
# the part every provider already makes trivial, while the part that actually
# goes wrong — key generation, TLS, migrations, backups, upgrades — is the
# part this script owns. Anyone who does want Terraform can wrap this file in
# a `remote-exec`, or wrap the Helm chart; the reverse is not true.
#
# WHAT IT DOES (idempotent — safe to re-run for an upgrade):
#   1. installs Docker if it is missing (official convenience script, prompted)
#   2. creates /opt/mad-dash with the compose stack and a generated .env
#   3. generates APP_KEY, MD_EMBED_SECRET and the database password ONCE
#   4. optionally puts Caddy in front for automatic Let's Encrypt TLS
#   5. installs a systemd unit so the stack survives a reboot
#   6. runs migrations and waits for /ready to answer 200
#
#   sudo ./deploy/install.sh                          # http on :8080
#   sudo ./deploy/install.sh --domain bi.example.com  # https via Caddy
#   sudo ./deploy/install.sh --upgrade                # rebuild + migrate

set -euo pipefail

INSTALL_DIR="${MD_INSTALL_DIR:-/opt/mad-dash}"
DOMAIN=""
EMAIL=""
UPGRADE=false
IMAGE="${MD_IMAGE:-mad-dash:latest}"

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
    --upgrade) UPGRADE=true; shift ;;
    -h|--help)
      sed -n '2,40p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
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
cp "$REPO_ROOT/docker/compose.prod.yml" "$INSTALL_DIR/compose.yml"
mkdir -p "$INSTALL_DIR/build"
# The stack builds from the checkout, so `--upgrade` after a `git pull` is a
# real upgrade rather than a pull of a tag someone else moved.
sed -i "s|context: \.\.|context: $REPO_ROOT|" "$INSTALL_DIR/compose.yml"
ok "stack written to $INSTALL_DIR/compose.yml"

ENV_FILE="$INSTALL_DIR/.env"

if [ ! -f "$ENV_FILE" ]; then
  cp "$REPO_ROOT/docker/.env.prod.example" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "created $ENV_FILE"
fi

# Never overwrites a value that is already set: on an upgrade this must be a
# no-op, because regenerating APP_KEY orphans every stored credential.
fill() {
  local key="$1" value="$2"
  if grep -qE "^${key}=.+" "$ENV_FILE"; then
    return
  fi
  local tmp; tmp="$(mktemp)"
  awk -v k="$key" -v v="$value" \
    '{ if ($0 ~ "^"k"=") { print k"="v } else { print } }' "$ENV_FILE" > "$tmp"
  mv "$tmp" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "generated $key"
}

fill APP_KEY "base64:$(openssl rand -base64 32)"
fill MD_EMBED_SECRET "$(openssl rand -hex 32)"
fill POSTGRES_PASSWORD "$(openssl rand -base64 24 | tr -d '\n/+=' | cut -c1-24)"

set_value() {
  local key="$1" value="$2"
  local tmp; tmp="$(mktemp)"
  awk -v k="$key" -v v="$value" \
    'BEGIN{done=0} { if ($0 ~ "^"k"=") { print k"="v; done=1 } else { print } } END{ if(!done) print k"="v }' \
    "$ENV_FILE" > "$tmp"
  mv "$tmp" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
}

# --------------------------------------------------------------------- TLS
if [ -n "$DOMAIN" ]; then
  set_value APP_URL "https://$DOMAIN"
  # Caddy owns 80/443 and proxies to the app on loopback; the app container
  # is no longer published to the world.
  set_value MD_HTTP_PORT "127.0.0.1:8080"

  cat > "$INSTALL_DIR/Caddyfile" <<CADDY
# Automatic Let's Encrypt certificates. mad-dash serves the studio, the embed
# entry, the /p/{token} public page and the API from one origin, so this is a
# single reverse-proxy rule and nothing else.
$DOMAIN {
${EMAIL:+	tls $EMAIL
}	encode zstd gzip
	# CSV uploads default to a 10 MB cap (MD_UPLOAD_MAX_KB); leave room.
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
else
  set_value APP_URL "http://$(hostname -I 2>/dev/null | awk '{print $1}' || echo localhost):8080"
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
docker compose --env-file "$ENV_FILE" $COMPOSE_FILES build

info "starting the stack…"
# The compose stack runs migrations as a one-shot `migrate` service that every
# other service waits on, so there is nothing to sequence here.
docker compose --env-file "$ENV_FILE" $COMPOSE_FILES up -d --remove-orphans

info "waiting for readiness…"
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:8080/api/v1/ready" >/dev/null 2>&1; then
    ok "mad-dash is ready"
    break
  fi
  sleep 2
done

curl -fsS "http://127.0.0.1:8080/api/v1/ready" >/dev/null 2>&1 || {
  err_logs=$(docker compose --env-file "$ENV_FILE" $COMPOSE_FILES logs --tail=40 app 2>&1 || true)
  printf '%s\n' "$err_logs" >&2
  die "the app did not become ready — see the logs above"
}

bold ""
if [ "$UPGRADE" = true ]; then
  bold "  mad-dash upgraded"
else
  bold "  mad-dash installed"
fi
printf '   url        %s\n' "$(grep '^APP_URL=' "$ENV_FILE" | cut -d= -f2-)"
printf '   config     %s   (mode 600 — it holds APP_KEY)\n' "$ENV_FILE"
printf '   control    systemctl {start,stop,restart} mad-dash\n'
printf '   logs       docker compose --env-file %s %s logs -f\n' "$ENV_FILE" "$COMPOSE_FILES"
printf '   upgrade    git pull && sudo %s --upgrade\n' "$0"
printf '\n'
printf '   BACK UP %s AND THE DATABASE TOGETHER.\n' "$ENV_FILE"
printf '   APP_KEY decrypts every stored data source credential; a database\n'
printf '   restored without it has no usable connections.\n'
printf '   Backup and restore commands: docs/self-hosting.md § Backup and restore\n\n'
