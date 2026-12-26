#!/usr/bin/env bash
# A server for one suite: a database of its own, with what a seeder makes, in a directory that
# is made again every time and deleted at the end. No setting of the machine reaches it.
#
#   e2e/backend.sh <port> <seeder, or - for an empty one> [NAME=value …]
set -euo pipefail

port="${1:?usage: backend.sh <port> <seeder> [NAME=value …]}"
seeder="${2:?usage: backend.sh <port> <seeder> [NAME=value …]}"
shift 2
state="${TMPDIR:-/tmp}"
state="${state%/}/mad-dash-e2e-$port"
server=
stop() {
  [ -z "$server" ] || kill "$server" 2>/dev/null || true
  wait || true
  rm -rf "$state"
}
trap stop EXIT
trap 'exit 0' INT TERM

rm -rf "$state"
mkdir -p "$state/files"
# With the built frontend, the server gives the pages too, as in the image.
[ -z "${STUDIO_FILES:-}" ] || ln -s "$STUDIO_FILES" "$state/frontend"
# The second program is what e2e/instance.ts runs.
(cd "$(dirname "$0")/../../backend" && go build -o "$state/app" . && go build -o "$state/browser" ./tests/browser)
cd "$state"
cat > .env <<EOF
APP_ENV=testing
APP_KEY=base64:$(openssl rand -base64 32)
APP_URL=http://127.0.0.1:$port
MD_EMBED_SECRET=$(openssl rand -hex 32)
DATABASE_URL=sqlite:$state/app.sqlite
MD_SQLITE_ROOT=$state/files
CACHE_STORE=database
QUEUE_CONNECTION=database
WORKFLOW_STORE=database
MAIL_MAILER=log
MD_AUTH_PER_MINUTE=60
MD_BLOCK_PRIVATE_NETWORKS=false
EOF
[ $# -eq 0 ] || printf '%s\n' "$@" >> .env

app=(env -i PATH="$PATH" HOME="$state" TMPDIR="$state" APP_BASE_PATH="$state" "$state/app")

"${app[@]}" migrate --force
[ "$seeder" = - ] || "${app[@]}" db:seed "$seeder" --force
"${app[@]}" serve --host 127.0.0.1 --port "$port" &
server=$!
wait "$server"
