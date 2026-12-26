#!/usr/bin/env bash
# Makes docker/.env.prod, with the secrets that cannot have a default. What is there already
# stays, so it may run again at any time.
#
#   ./docker/bootstrap.sh          # --lake also turns on the copies of whole tables
set -euo pipefail

directory="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
file="$directory/.env.prod"

case "${1:-}" in
  '' | --lake) ;;
  *) echo 'usage: ./docker/bootstrap.sh [--lake]' >&2; exit 2 ;;
esac
command -v openssl >/dev/null || { echo 'openssl is required' >&2; exit 1; }
umask 077
[ -f "$file" ] || { cp "$directory/.env.prod.example" "$file"; echo 'docker/.env.prod was created'; }
chmod 600 "$file"

# fill NAME VALUE: gives a value to a name that has none.
fill() {
  if grep -q "^$1=." "$file"; then
    echo "$1 is already set"
    return
  fi
  value="$2" awk -v name="$1" 'index($0, name "=") == 1 { print name "=" ENVIRON["value"]; next } { print }' "$file" > "$file.new"
  mv "$file.new" "$file"
  echo "$1 was made"
}

fill APP_KEY "base64:$(openssl rand -base64 32)"
fill MD_EMBED_SECRET "$(openssl rand -hex 32)"
fill POSTGRES_PASSWORD "$(openssl rand -hex 24)"
if [ "${1:-}" = --lake ]; then
  for setting in COMPOSE_PROFILES=lake MD_LAKE_SOCKET=/data/lake/engine.sock; do
    grep -q "^${setting%%=*}=" "$file" || echo "$setting" >> "$file"
  done
  echo 'the lake is on'
fi

grep -q '^APP_URL=https://analytics.example.com' "$file" && echo '! Set APP_URL to the address where people will open mad-dash.'
grep -q '^MAIL_MAILER=log' "$file" && echo '! MAIL_MAILER is `log`: nobody gets the emails yet.'

cat <<'NEXT'

Keep a copy of docker/.env.prod with the backups: without APP_KEY, the passwords of the
connections cannot be read. Then start one of these:

  docker compose --env-file docker/.env.prod -f docker/compose.small.yml up -d --build
  docker compose --env-file docker/.env.prod -f docker/compose.prod.yml up -d --build
NEXT
