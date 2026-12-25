#!/usr/bin/env bash
# Records the API contract from the feature suite, checks that every route has a
# success and a failure, and proves the cases replay. See docs/api-contract.md.
#
#   tests/Contract/record.sh [directory]
set -euo pipefail

cd "$(dirname "$0")/../.."
directory="${1:-storage/framework/testing/contract}"
rm -rf "$directory/cases" "$directory/databases" "$directory"/replay-*.json
mkdir -p "$directory"
directory="$(cd "$directory" && pwd)"

# A fixed key, so another backend can decrypt what the cases carry. Test data only.
export APP_KEY="base64:$(php -r 'echo base64_encode(str_repeat("k", 32));')"

MD_CONTRACT_DIR="$directory" php vendor/bin/phpunit --testsuite Feature
php tests/Support/contract-coverage.php "$directory"

shards=4
pids=()
for shard in $(seq "$shards"); do
  MD_CONTRACT_REPLAY="$directory" MD_CONTRACT_SHARD="$shard/$shards" php vendor/bin/phpunit tests/Contract &
  pids+=($!)
done
for pid in "${pids[@]}"; do wait "$pid"; done
