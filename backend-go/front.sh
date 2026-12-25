#!/usr/bin/env bash
# Starts the Go server in front of a running PHP backend. It answers the routes that
# are already ported and sends every other request to PHP. Both use the settings and
# the database of backend/.env; variables already exported win.
#
#   backend-go/front.sh <port> <php-url>
set -euo pipefail

port="${1:?usage: front.sh <port> <php-url>}"
export LEGACY_URL="${2:?usage: front.sh <port> <php-url>}"
cd "$(dirname "$0")"

./app.sh migrate --force # the tables only Go has; PHP already created the others
exec ./app.sh serve --host 127.0.0.1 --port "$port"
