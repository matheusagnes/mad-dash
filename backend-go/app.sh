#!/usr/bin/env bash
# Runs a command of the Go application with the settings and the database of
# backend/.env; variables already exported win.
#
#   backend-go/app.sh db:seed demo
set -euo pipefail

cd "$(dirname "$0")"
go build -o app .
ln -sfn ../backend/.env .env
if [ -z "${DB_DATABASE:-}" ] && ! grep -q '^DB_DATABASE=.' .env; then
  export DB_DATABASE="$PWD/../backend/database/database.sqlite"
fi
exec ./app "$@"
