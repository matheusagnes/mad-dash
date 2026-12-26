#!/usr/bin/env bash
# Builds the application and runs one of its commands, with the settings of .env, which is
# made the first time. Variables that are already exported win.
#
#   backend-go/app.sh db:seed demo
set -euo pipefail

cd "$(dirname "$0")"
if [ ! -e .env ]; then
  sed -e "s|^APP_KEY=$|APP_KEY=base64:$(openssl rand -base64 32)|" \
    -e "s|^MD_EMBED_SECRET=$|MD_EMBED_SECRET=$(openssl rand -hex 32)|" .env.example > .env
fi
go build -o app .
exec ./app "$@"
