#!/usr/bin/env bash
# The backend behind playwright.isolated.config.ts: an empty database with the fictional
# organizations of the seeder `monitoring`, in a directory that is made again every time.
# It runs from there, so the settings of whoever develops are never read.
set -euo pipefail

port="${1:-18773}"
source="$(cd "$(dirname "$0")/../../backend-go" && pwd)"
state="${TMPDIR:-/tmp}/mad-dash-monitoring-$port"
rm -rf "$state"
mkdir -p "$state/files"
(cd "$source" && go build -o "$state/app" .)

cd "$state"
export APP_BASE_PATH="$state" APP_ENV=testing SERVER_HOST=127.0.0.1 SERVER_PORT="$port"
export APP_KEY="base64:$(openssl rand -base64 32)" MD_EMBED_SECRET="$(openssl rand -hex 32)"
export DATABASE_URL="sqlite:$state/app.sqlite" MD_SQLITE_ROOT="$state/files"
export CACHE_STORE=database QUEUE_CONNECTION=database MAIL_MAILER=log
export MD_AUTH_PER_MINUTE=60 MD_BLOCK_PRIVATE_NETWORKS=false

./app migrate --force
./app db:seed monitoring --force
exec ./app serve
