#!/usr/bin/env bash
# Runs the test suite once and records two references for another backend:
#   cases/   every API request, with the state needed to replay it (docs/api-contract.md)
#   engine/  every call to the engine's pure functions (docs/engine-reference.md)
# Then checks both are complete and reproduce.
#
#   tests/Contract/record.sh [directory]
set -euo pipefail

cd "$(dirname "$0")/../.."
directory="${1:-storage/framework/testing/contract}"
rm -rf "$directory/cases" "$directory/databases" "$directory/engine" "$directory"/replay-*.json
mkdir -p "$directory"
directory="$(cd "$directory" && pwd)"

# A fixed key, so another backend can decrypt what the cases carry. Test data only.
export APP_KEY="base64:$(php -r 'echo base64_encode(str_repeat("k", 32));')"

MD_CONTRACT_DIR="$directory" MD_ENGINE_DIR="$directory" \
  php vendor/bin/phpunit --bootstrap tests/Contract/engine-bootstrap.php
php tests/Support/contract-coverage.php "$directory"
php tests/Contract/validation.php "$directory"

shards=4
php tests/Contract/engine-check.php "$directory" &
pids=($!)
for shard in $(seq "$shards"); do
  MD_CONTRACT_REPLAY="$directory" MD_CONTRACT_SHARD="$shard/$shards" php vendor/bin/phpunit tests/Contract &
  pids+=($!)
done
for pid in "${pids[@]}"; do wait "$pid"; done
