#!/usr/bin/env bash
#
# The whole development environment with one command:
#
#   ./dev.sh                  the studio at http://localhost:8300, the API at :8301
#   APP_PORT=9000 API_PORT=9001 ./dev.sh
#
# It installs what is missing, makes backend/.env and its database the first time, puts
# the demo content there, and starts the server, the worker, the scheduler and Vite. Ctrl+C
# stops everything. It needs Go 1.27 and Node.js 22.
#
# Sign in with demo@mad-dash.dev / mad-dash-demo

set -euo pipefail

APP_PORT="${APP_PORT:-8300}" # the studio, for the browser
API_PORT="${API_PORT:-8301}" # the API, where the studio sends /api

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOG_DIR="$ROOT/.dev-logs"
mkdir -p "$LOG_DIR"

bold() { printf '\033[1m%s\033[0m\n' "$*"; }
info() { printf '\033[36m▸\033[0m %s\n' "$*"; }
ok()   { printf '\033[32m✓\033[0m %s\n' "$*"; }
err()  { printf '\033[31m✗\033[0m %s\n' "$*" >&2; }

for program in go npm openssl curl lsof; do
  command -v "$program" >/dev/null 2>&1 || { err "'$program' not found: install it first."; exit 1; }
done

for port in "$API_PORT" "$APP_PORT"; do
  pids="$(lsof -ti tcp:"$port" -sTCP:LISTEN 2>/dev/null || true)"
  if [ -n "$pids" ]; then
    err "port $port is in use by the process(es) $(echo $pids). Stop them, or choose others: APP_PORT=9000 API_PORT=9001 ./dev.sh"
    exit 1
  fi
done

bold "mad-dash dev — studio :$APP_PORT · api :$API_PORT"

# Links in emails and public links open in the studio, and agents (MCP) go to the API.
export APP_URL="http://localhost:$APP_PORT" MD_STUDIO_URL="http://localhost:$APP_PORT" MD_MCP_URL="http://localhost:$API_PORT"

info "building the backend and preparing its database…"
"$ROOT/backend/app.sh" migrate --force > "$LOG_DIR/backend.log" 2>&1
# What is already there stays as it is.
"$ROOT/backend/app.sh" db:seed demo --force >> "$LOG_DIR/backend.log" 2>&1
ok "demo ready (demo@mad-dash.dev / mad-dash-demo)"

if [ ! -d "$ROOT/frontend/node_modules" ]; then
  info "installing the dependencies of the frontend…"
  (cd "$ROOT/frontend" && npm ci --silent)
  ok "dependencies installed"
fi

# What makes the PDF files. Everything else works without it.
export MD_TYPST_PATH="${MD_TYPST_PATH:-$(command -v typst || echo "$ROOT/backend/.typst/typst")}"
export MD_CHARTS_PATH="$ROOT/frontend/dist/server/charts.js"
if [ ! -x "$MD_TYPST_PATH" ]; then
  info "bringing Typst, which makes the PDF files…"
  "$ROOT/backend/typst.sh" "$ROOT/backend/.typst" || err "there will be no PDF files"
fi
(cd "$ROOT/frontend" && npm run --silent build:charts) > "$LOG_DIR/charts.log" 2>&1 || err "there will be no dashboards in PDF: see $LOG_DIR/charts.log"

PIDS=()
cleanup() {
  trap - EXIT INT TERM
  printf '\n'
  info "shutting down…"
  kill "${PIDS[@]}" 2>/dev/null || true
  wait "${PIDS[@]}" 2>/dev/null || true
  ok "stopped"
}

# up waits for an address to answer, or says where the reason is.
up() {
  for _ in $(seq 1 60); do
    curl -sf "$1" >/dev/null 2>&1 && { ok "$2 is up"; return; }
    sleep 0.5
  done
  err "$2 did not come up: see $3"
  exit 1
}

# The server, the worker and the scheduler are one process.
SERVER_HOST=127.0.0.1 SERVER_PORT="$API_PORT" "$ROOT/backend/app.sh" mad-dash:start >> "$LOG_DIR/backend.log" 2>&1 &
PIDS+=("$!")
trap cleanup EXIT
trap 'exit 0' INT TERM
up "http://127.0.0.1:$API_PORT/api/v1/health" "the API" "$LOG_DIR/backend.log"

# One origin, as in production: Vite sends /api to the server. Public links do not work with
# another origin, so VITE_API_URL stays empty.
(cd "$ROOT/frontend" && MD_API_PROXY_TARGET="http://127.0.0.1:$API_PORT" \
  exec node node_modules/vite/bin/vite.js --port "$APP_PORT" --strictPort) > "$LOG_DIR/frontend.log" 2>&1 &
PIDS+=("$!")
up "http://localhost:$APP_PORT" "the studio" "$LOG_DIR/frontend.log"

printf '\n'
bold  "  mad-dash is running"
printf '   studio   http://localhost:%s\n' "$APP_PORT"
printf '   api      http://localhost:%s/api/v1/health\n' "$API_PORT"
printf '   login    demo@mad-dash.dev / mad-dash-demo\n'
printf '   logs     %s/{backend,frontend}.log\n' "$LOG_DIR"
printf '\n   Ctrl+C stops everything.\n\n'

tail -f "$LOG_DIR/backend.log" "$LOG_DIR/frontend.log" &
PIDS+=("$!")
wait "$!"
