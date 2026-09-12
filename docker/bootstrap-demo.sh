#!/usr/bin/env bash
# Generate a dedicated demo key without printing it or replacing an existing key.
set -euo pipefail
umask 077
demo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
demo_env="$demo_dir/.env.demo"
command -v openssl >/dev/null || { echo 'openssl is required' >&2; exit 1; }
if [ ! -f "$demo_env" ]; then
  cp "$demo_dir/.env.demo.example" "$demo_env"
fi
chmod 600 "$demo_env"
if ! grep -qE '^APP_KEY=.+$' "$demo_env"; then
  demo_key="$(openssl rand -base64 32)"
  demo_tmp="$(mktemp "$demo_dir/.env.demo.XXXXXX")"
  trap 'rm -f "$demo_tmp"' EXIT
  sed "s|^APP_KEY=$|APP_KEY=base64:${demo_key}|" "$demo_env" > "$demo_tmp"
  mv "$demo_tmp" "$demo_env"
fi
echo 'docker/.env.demo is ready. Existing keys were preserved.'
