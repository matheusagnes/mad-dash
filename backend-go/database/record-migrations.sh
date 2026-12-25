#!/usr/bin/env bash
# Records the SQL of the PHP migrations for the Go backend, then proves that both
# create the same database. Run it after adding a PHP migration.
#
#   database/record-migrations.sh          record and compare
#   database/record-migrations.sh --check  also fail if the recordings were out of date
#
# Needs PHP with the backend's dependencies, Go, Docker and sqlite3. PostgreSQL is a
# throwaway container.
set -euo pipefail
cd "$(dirname "$0")/.."
backend="$PWD/../backend"
work="$(mktemp -d)"
container=mad-dash-migrations

cleanup() { docker rm -fv "$container" >/dev/null 2>&1 || true; rm -rf "$work"; }
trap cleanup EXIT
docker rm -fv "$container" >/dev/null 2>&1 || true

export DB_HOST=127.0.0.1 DB_USERNAME=postgres DB_PASSWORD=secret DB_URL='' DATABASE_URL=''
export APP_ENV=testing APP_KEY="base64:$(openssl rand -base64 32)" APP_CONFIG_CACHE="$work/config.php"
export LOG_CHANNEL=stderr CACHE_STORE=array

docker run -d --name "$container" -e POSTGRES_PASSWORD=secret -p 127.0.0.1::5432 postgres:17-alpine >/dev/null
# Over TCP: during initialization the server only listens on its socket.
until docker exec "$container" pg_isready -q -h 127.0.0.1 -U postgres; do sleep 0.2; done
DB_PORT="$(docker port "$container" 5432 | head -1 | sed 's/.*://')"
export DB_PORT
for name in recorded php golang; do docker exec "$container" createdb -U postgres "$name"; done
touch "$work/recorded" "$work/php"

database() { if [ "$1" = sqlite ]; then echo "$work/$2"; else echo "$2"; fi; }
with() { DB_CONNECTION="$1" DB_DATABASE="$(database "$1" "$2")" "${@:3}"; }
query() { if [ "$1" = sqlite ]; then sqlite3 "$work/$2" "$3"; else docker exec "$container" psql -U postgres -d "$2" -tAc "$3"; fi; }
# Every table, index and constraint, and the names of the migrations that ran.
describe() {
  if [ "$1" = sqlite ]; then
    sqlite3 "$work/$2" 'select type, name, sql from sqlite_master order by type, name'
  else
    docker exec "$container" pg_dump -U postgres --schema-only "$2" | grep -vE '^(\\(un)?restrict|--)'
  fi
  query "$1" "$2" 'select migration from migrations order by migration'
}

for engine in sqlite pgsql; do
  with "$engine" recorded php database/record-migrations.php >"$work/recording.sql"
  cp "$work/recording.sql" "database/migrations/$engine.sql"
done
go build -o "$work/app" . # it embeds the recordings

for engine in sqlite pgsql; do
  (cd "$backend" && with "$engine" php php artisan migrate --force --quiet)
  with "$engine" golang "$work/app" migrate --force >/dev/null
  describe "$engine" php >"$work/$engine-php.txt"
  describe "$engine" golang | diff "$work/$engine-php.txt" -

  # Go finds nothing to do in a database PHP created.
  with "$engine" php "$work/app" migrate --force >/dev/null
  describe "$engine" php | diff "$work/$engine-php.txt" -
  echo "$engine: $(query "$engine" php 'select count(*) from migrations') migrations, same database"
done

if [ "${1:-}" = --check ]; then git diff --exit-code -- database/migrations; fi
