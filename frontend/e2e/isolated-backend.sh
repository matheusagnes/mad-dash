#!/usr/bin/env bash
# Boots the disposable backend behind playwright.isolated.config.ts: a fresh
# SQLite database, its own storage, and the fictional organizations of
# backend/tests/fixtures/operational-monitoring.php. Everything lives in one
# git-ignored directory that is recreated on every start, and every setting that
# could reach a real database, mailbox or cache is overridden here — so a
# developer's backend/.env is never used for anything but its unrelated defaults.
set -euo pipefail

port="${1:-18773}"
cd "$(dirname "$0")/../../backend"

state="$PWD/storage/framework/testing/mad-dash-monitoring-$port"
rm -rf "$state"
mkdir -p "$state"/storage/{app,logs,framework/{cache/data,sessions,views}}

export APP_ENV=testing
export APP_KEY="base64:$(php -r 'echo base64_encode(random_bytes(32));')"
export APP_CONFIG_CACHE="$state/config.php" # never read a cached production config
export LARAVEL_STORAGE_PATH="$state/storage"
export MD_SQLITE_ROOT=
export DB_CONNECTION=sqlite
export DB_URL=
export DB_DATABASE="$state/app.sqlite"
export CACHE_STORE=database
export SESSION_DRIVER=database
export QUEUE_CONNECTION=database
export MAIL_MAILER=log
export MD_EMBED_SECRET="$(php -r 'echo bin2hex(random_bytes(32));')"
export MD_AUTH_PER_MINUTE=60
export PHP_CLI_SERVER_WORKERS="${PHP_CLI_SERVER_WORKERS:-4}"

touch "$DB_DATABASE"
php artisan migrate --force
php tests/fixtures/operational-monitoring.php

# --no-reload: otherwise `serve` drops the variables exported above.
if [ -z "${MD_GO_FRONT:-}" ]; then
  exec php artisan serve --no-reload --host=127.0.0.1 --port="$port"
fi

# The Go server in front, PHP behind it on the next hundred.
php artisan serve --no-reload --host=127.0.0.1 --port="$((port + 100))" &
# `serve` leaves the web server it started, and its workers, behind when it is stopped.
stop() {
  local servers workers
  servers="$(pgrep -P "$(jobs -p | paste -sd, -)" || true)"
  workers="$([ -z "$servers" ] || pgrep -P "$(paste -sd, - <<<"$servers")" || true)"
  # shellcheck disable=SC2046,SC2086
  kill $(jobs -p) $servers $workers 2>/dev/null || true
  wait
}
trap stop EXIT
trap 'exit 0' INT TERM
../backend-go/front.sh "$port" "http://127.0.0.1:$((port + 100))" &
wait $!
