#!/usr/bin/env bash
#
# dev.sh — boots the entire mad-dash dev environment with one command.
#
#   ./dev.sh              studio at http://localhost:8300 (API proxied on :8301)
#   APP_PORT=9000 ./dev.sh    override ports via env if needed
#   MD_GO_FRONT=1 ./dev.sh    put the Go backend in front of PHP
#
# What it does, idempotently:
#   1. installs backend/frontend deps when missing
#   2. prepares backend/.env (APP_KEY + MD_EMBED_SECRET), migrates, seeds the demo
#      (the seeder is in backend-go, so it needs Go 1.27)
#   3. starts Laravel (API_PORT) + Vite (APP_PORT) and streams both logs
#   4. Ctrl+C stops everything
#
# Demo login: demo@mad-dash.dev / mad-dash-demo

set -euo pipefail

APP_PORT="${APP_PORT:-8300}"   # frontend (open this in the browser)
API_PORT="${API_PORT:-8301}"   # Laravel API (frontend proxies /api here)
PHP_PORT="$API_PORT"           # where PHP itself listens
[ -z "${MD_GO_FRONT:-}" ] || PHP_PORT="$((API_PORT + 1))"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND="$ROOT/backend"
FRONTEND="$ROOT/frontend"
LOG_DIR="$ROOT/.dev-logs"
mkdir -p "$LOG_DIR"

bold() { printf '\033[1m%s\033[0m\n' "$*"; }
info() { printf '\033[36m▸\033[0m %s\n' "$*"; }
ok()   { printf '\033[32m✓\033[0m %s\n' "$*"; }
err()  { printf '\033[31m✗\033[0m %s\n' "$*" >&2; }

require() {
  command -v "$1" >/dev/null 2>&1 || { err "'$1' not found — install it first."; exit 1; }
}
require php
require composer
require npm
require go

free_port() {
  local port="$1"
  local pids
  pids="$(lsof -ti tcp:"$port" 2>/dev/null || true)"
  if [ -n "$pids" ]; then
    info "port $port is busy — stopping old process(es) $pids"
    kill $pids 2>/dev/null || true
    sleep 1
  fi
}

# ---------------------------------------------------------------- backend setup
bold "mad-dash dev — studio :$APP_PORT · api :$API_PORT"

cd "$BACKEND"

if [ ! -d vendor ]; then
  info "installing backend dependencies (composer install)…"
  composer install --no-interaction --quiet
  ok "composer dependencies installed"
fi

if [ ! -f .env ]; then
  info "creating backend/.env…"
  cp .env.example .env
  php artisan key:generate --quiet
  ok "backend/.env created"
fi

# The embed channel refuses to boot without its signing secret.
if ! grep -q '^MD_EMBED_SECRET=.\+' .env; then
  info "generating MD_EMBED_SECRET…"
  printf 'MD_EMBED_SECRET=%s\n' "$(php -r 'echo bin2hex(random_bytes(32));')" >> .env
  ok "embed secret generated"
fi

[ -f database/database.sqlite ] || touch database/database.sqlite

info "running migrations…"
php artisan migrate --force --no-interaction >/dev/null
ok "database migrated"

# Safe to run on every boot: what is already there stays as it is.
info "seeding demo data…"
"$ROOT/backend-go/app.sh" migrate --force >/dev/null # the tables only Go has
"$ROOT/backend-go/app.sh" db:seed demo --force >/dev/null
ok "demo ready (demo@mad-dash.dev / mad-dash-demo)"

# --------------------------------------------------------------- frontend setup
cd "$FRONTEND"

if [ ! -d node_modules ]; then
  info "installing frontend dependencies (npm install)…"
  npm install --silent
  ok "npm dependencies installed"
fi

# ---------------------------------------------------------------------- servers
free_port "$API_PORT"
free_port "$PHP_PORT"
free_port "$APP_PORT"

PIDS=()
cleanup() {
  printf '\n'
  info "shutting down…"
  # ${PIDS[@]+…}: macOS ships bash 3.2, where expanding an empty array
  # under `set -u` is an "unbound variable" error.
  for pid in ${PIDS[@]+"${PIDS[@]}"}; do
    kill "$pid" 2>/dev/null || true
  done
  # php artisan serve forks workers; sweep anything left on our ports.
  lsof -ti tcp:"$API_PORT" 2>/dev/null | xargs kill 2>/dev/null || true
  lsof -ti tcp:"$PHP_PORT" 2>/dev/null | xargs kill 2>/dev/null || true
  lsof -ti tcp:"$APP_PORT" 2>/dev/null | xargs kill 2>/dev/null || true
  ok "stopped"
}
trap cleanup EXIT INT TERM

info "starting Laravel API on :${API_PORT}..."
# MD_STUDIO_URL is the base every shareable link is built from (public links,
# invitation and subscription emails). The browser talks to the STUDIO origin,
# not to this API port, so it has to be the Vite one — otherwise "copiar link"
# hands the user a URL nothing serves. Agents (MCP) go straight to the API. Real
# env vars win over .env (Dotenv is immutable), so this needs no file edit.
export MD_STUDIO_URL="http://localhost:$APP_PORT" MD_MCP_URL="http://localhost:$API_PORT"
(cd "$BACKEND" && \
  exec php artisan serve --host=127.0.0.1 --port="$PHP_PORT") \
  > "$LOG_DIR/backend.log" 2>&1 &
PIDS+=("$!")

if [ -n "${MD_GO_FRONT:-}" ]; then
  info "starting the Go backend on :${API_PORT}, in front of PHP on :${PHP_PORT}..."
  "$ROOT/backend-go/front.sh" "$API_PORT" "http://127.0.0.1:$PHP_PORT" \
    > "$LOG_DIR/backend-go.log" 2>&1 &
  PIDS+=("$!")
fi

for _ in $(seq 1 30); do
  if curl -sf "http://127.0.0.1:$API_PORT/api/v1/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done
curl -sf "http://127.0.0.1:$API_PORT/api/v1/health" >/dev/null 2>&1 \
  || { err "API did not come up — see $LOG_DIR/backend.log"; exit 1; }
ok "API healthy"

info "starting Vite on :${APP_PORT}..."
# ONE ORIGIN, like production. Vite proxies /api to the port we just started,
# so the studio, the embed iframe and the /p/{token} public page all talk to
# their own origin. VITE_API_URL stays UNSET on purpose: pointing the SPA at a
# cross-origin API breaks the public-link channel, whose router deliberately
# has no CORS layer (see bootstrap/app.php), and the embed channel unless
# MD_EMBED_ALLOWED_ORIGINS is configured.
(cd "$FRONTEND" && MD_API_PROXY_TARGET="http://127.0.0.1:$API_PORT" \
  exec npm run dev -- --port "$APP_PORT" --strictPort) \
  > "$LOG_DIR/frontend.log" 2>&1 &
PIDS+=("$!")

# `localhost`, not 127.0.0.1 — Vite may bind the IPv6 loopback (::1) only.
for _ in $(seq 1 30); do
  if curl -sf "http://localhost:$APP_PORT" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done
curl -sf "http://localhost:$APP_PORT" >/dev/null 2>&1 \
  || { err "frontend did not come up — see $LOG_DIR/frontend.log"; exit 1; }
ok "frontend up"

printf '\n'
bold  "  mad-dash is running"
printf '   studio   http://localhost:%s\n' "$APP_PORT"
printf '   api      http://localhost:%s/api/v1/health\n' "$API_PORT"
printf '   login    demo@mad-dash.dev / mad-dash-demo\n'
printf '   logs     %s/{backend,frontend}.log\n' "$LOG_DIR"
printf '\n   Ctrl+C stops everything.\n\n'

# Stream both logs until Ctrl+C.
tail -f "$LOG_DIR/backend.log" "$LOG_DIR/frontend.log"
