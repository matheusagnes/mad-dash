#!/usr/bin/env bash
#
# bootstrap.sh — turns docker/.env.prod.example into a runnable docker/.env.prod.
#
# It exists because the two secrets that matter cannot have defaults and are
# easy to get wrong:
#
#   APP_KEY           encrypts every stored data source credential. A blank
#                     one boots fine and then fails on the first connection.
#   MD_EMBED_SECRET   signs embed JWTs. A blank one boots fine and then fails
#                     the first time somebody embeds a dashboard.
#
# Generating them here means the failure cannot happen at all, and the script
# is idempotent: a value that is already set is never overwritten, so running
# it again after an upgrade is safe.
#
#   ./docker/bootstrap.sh                     # generate what is missing
#   ./docker/bootstrap.sh --show              # print the secrets it would use
#
# Then:
#   docker compose --env-file docker/.env.prod -f docker/compose.prod.yml up -d --build

set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="$DIR/.env.prod"
EXAMPLE="$DIR/.env.prod.example"

ok()   { printf '\033[32m✓\033[0m %s\n' "$*"; }
info() { printf '\033[36m▸\033[0m %s\n' "$*"; }
warn() { printf '\033[33m!\033[0m %s\n' "$*"; }
err()  { printf '\033[31m✗\033[0m %s\n' "$*" >&2; }

command -v openssl >/dev/null 2>&1 || { err "openssl is required"; exit 1; }

# base64 of 32 random bytes, in Laravel's `base64:` APP_KEY format.
gen_app_key()  { printf 'base64:%s' "$(openssl rand -base64 32)"; }
gen_hex32()    { openssl rand -hex 32; }
gen_password() { openssl rand -base64 24 | tr -d '\n/+=' | cut -c1-24; }

if [ "${1:-}" = "--show" ]; then
  printf 'APP_KEY=%s\nMD_EMBED_SECRET=%s\nPOSTGRES_PASSWORD=%s\n' \
    "$(gen_app_key)" "$(gen_hex32)" "$(gen_password)"
  exit 0
fi

if [ ! -f "$ENV_FILE" ]; then
  info "creating docker/.env.prod from the example…"
  cp "$EXAMPLE" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "docker/.env.prod created (mode 600)"
fi

# Fills KEY= when it is present-but-empty. Never touches a value that is
# already set — this script must be safe to re-run on a live install.
fill() {
  local key="$1" value="$2" label="$3"

  if grep -qE "^${key}=.+" "$ENV_FILE"; then
    ok "${key} already set — left alone"
    return
  fi

  # In-place edit without sed -i portability grief (BSD vs GNU).
  local tmp
  tmp="$(mktemp)"
  awk -v k="$key" -v v="$value" \
    '{ if ($0 ~ "^"k"=") { print k"="v } else { print } }' "$ENV_FILE" > "$tmp"
  mv "$tmp" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  ok "${key} generated — ${label}"
}

fill APP_KEY "$(gen_app_key)" "BACK THIS UP: it decrypts every saved connection"
fill MD_EMBED_SECRET "$(gen_hex32)" "signs embed tokens; rotate via MD_EMBED_PREVIOUS_SECRET"
fill POSTGRES_PASSWORD "$(gen_password)" "the bundled database's password"

printf '\n'
grep -qE '^APP_URL=https://' "$ENV_FILE" \
  || warn "APP_URL is not an https:// origin — bearer tokens ride in headers, so terminate TLS in front of the app."
grep -qE '^MAIL_MAILER=log[[:space:]]*$' "$ENV_FILE" \
  && warn "MAIL_MAILER is 'log': digests and alerts will be written to the log instead of delivered."

cat <<'NEXT'

Next:

  docker compose --env-file docker/.env.prod -f docker/compose.prod.yml up -d --build

That builds the image, runs migrations once (the `migrate` service), then
starts the web tier, a queue worker and the scheduler. Watch it come up with:

  docker compose --env-file docker/.env.prod -f docker/compose.prod.yml ps
  curl -fsS http://localhost:8080/api/v1/health
  curl -fsS http://localhost:8080/api/v1/ready

Create the first account by opening the studio and signing up, or load the
demo content with:

  docker compose --env-file docker/.env.prod -f docker/compose.prod.yml \
    run --rm app php artisan db:seed --class=DemoSeeder --force

NEXT
