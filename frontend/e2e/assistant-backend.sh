#!/usr/bin/env bash
# Starts the Go server alone, with the demo content, for playwright.assistant.config.ts.
# The program, the database and every file it writes are in one directory that is deleted at
# the end, and no setting of the machine reaches it.
#
#   e2e/assistant-backend.sh <port> <url of the language model>
set -euo pipefail

port="${1:?usage: assistant-backend.sh <port> <model-url>}"
model="${2:?usage: assistant-backend.sh <port> <model-url>}"
state="$(mktemp -d "${TMPDIR:-/tmp}/mad-dash-assistant.XXXXXX")"
server=
stop() {
  [ -z "$server" ] || kill "$server" 2>/dev/null || true
  wait || true
  rm -rf "$state"
}
trap stop EXIT
trap 'exit 0' INT TERM

(cd "$(dirname "$0")/../../backend-go" && go build -o "$state/app" .)
cd "$state"
mkdir files

run() {
  env -i PATH="$PATH" HOME="$state" TMPDIR="$state" \
    APP_ENV=testing APP_KEY="base64:$(printf '%032d' 0 | base64)" APP_URL="http://127.0.0.1:$port" \
    DB_CONNECTION=sqlite DB_DATABASE="$state/app.sqlite" MD_SQLITE_ROOT="$state/files" \
    CACHE_STORE=database QUEUE_CONNECTION=database MAIL_MAILER=log \
    MD_AUTH_PER_MINUTE=60 OPENROUTER_URL="$model" MINIMAX_URL="$model" \
    "$state/app" "$@"
}

run migrate --force
run db:seed demo --force
run serve --host 127.0.0.1 --port "$port" &
server=$!
wait "$server"
