#!/usr/bin/env bash
# Measures one image: startup, memory, dashboard opens, customer
# connections and behavior under 20 simultaneous viewers.
#
#   bench/run.sh <image> [result.json]
#
# Each role of docker/compose.prod.yml runs in a throwaway container.
set -euo pipefail

image="${1:?usage: bench/run.sh <image> [result.json]}"
output="${2:-/dev/stdout}"
here="$(cd "$(dirname "$0")" && pwd)"
port="${BENCH_PORT:-18090}"
prefix=mad-dash-bench

cleanup() { docker rm -fv $prefix-{app,worker,scheduler,db,customer} >/dev/null 2>&1 || true; docker network rm $prefix >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup
docker network create $prefix >/dev/null

postgres() { docker run -d --name "$prefix-$1" --network $prefix -e POSTGRES_PASSWORD=bench -e POSTGRES_DB="$2" --shm-size 256m postgres:17-alpine -c max_connections=300 >/dev/null; }
postgres db mad_dash
postgres customer customer
for name in db customer; do
  # Over TCP: during initialization the server only listens on its socket.
  until docker exec $prefix-$name pg_isready -q -h 127.0.0.1 -U postgres; do sleep 0.2; done
done

docker exec -i $prefix-customer psql -q -v ON_ERROR_STOP=1 -U postgres -d customer <<'SQL'
CREATE TABLE orders AS
SELECT i AS id,
       (ARRAY['paid', 'pending', 'canceled', 'refunded'])[1 + i % 4] AS status,
       (ARRAY['BR', 'AR', 'CL', 'MX', 'US', 'PT'])[1 + i % 6] AS country,
       (ARRAY['web', 'store', 'app'])[1 + i % 3] AS channel,
       date '2025-01-01' + (i % 700) AS ordered_at,
       round((i::bigint * 7919 % 100000) / 100.0, 2) AS total
FROM generate_series(1, 1000000) AS i;
ALTER TABLE orders ADD PRIMARY KEY (id);
CREATE TABLE orders_small AS SELECT * FROM orders WHERE id <= 1000;
CREATE ROLE reader LOGIN PASSWORD 'reader';
GRANT SELECT ON ALL TABLES IN SCHEMA public TO reader;
VACUUM ANALYZE;
SQL

environment=(
  -e APP_KEY="base64:$(openssl rand -base64 32)" -e MD_EMBED_SECRET="$(openssl rand -hex 32)"
  -e APP_URL="http://127.0.0.1:$port" -e DATABASE_URL="postgres://postgres:bench@$prefix-db:5432/mad_dash?sslmode=disable"
  -e MD_AUTH_PER_MINUTE=1000
)
role() { docker run -d --name "$prefix-$1" --network $prefix --read-only --tmpfs /tmp "${environment[@]}" "${options[@]}" "$image" "${@:2}" >/dev/null; }

docker run --rm --network $prefix --read-only --tmpfs /tmp "${environment[@]}" "$image" migrate --force >/dev/null 2>&1

now() { node -e 'process.stdout.write(String(Date.now()))'; }
started="$(now)"
# Four cores: a common small server, and it leaves the databases and the client their own on
# the machine that measures.
options=(--cpus 4 --memory 2g -p "127.0.0.1:$port:8080")
role app serve
until curl -sf -o /dev/null "http://127.0.0.1:$port/api/v1/health"; do sleep 0.05; done
startup=$(($(now) - started))
options=(--no-healthcheck)
role worker queue:work --concurrency=4
role scheduler schedule:work
sleep 5

memory() { docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' $prefix-app $prefix-worker $prefix-scheduler | awk '{sub("mad-dash-bench-","",$1); printf "%s\"%s\":\"%s\"", (NR>1?",":""), $1, $2}'; }
idle="{$(memory)}"
result="$(BENCH_URL="http://127.0.0.1:$port" node "$here/dashboard.mjs")"
loaded="{$(memory)}"

IMAGE="$image" SIZE="$(docker image inspect -f '{{.Size}}' "$image")" STARTUP="$startup" IDLE="$idle" LOADED="$loaded" RESULT="$result" \
  node -e '
    const e = process.env;
    console.log(JSON.stringify({
      image: e.IMAGE, measuredAt: new Date().toISOString(),
      host: { cpu: require("os").cpus()[0].model, webCpuLimit: 4 },
      imageMB: Math.round(e.SIZE / 1e6), startupMs: Number(e.STARTUP),
      memory: { idle: JSON.parse(e.IDLE), afterLoad: JSON.parse(e.LOADED) },
      ...JSON.parse(e.RESULT),
    }, null, 2));' > "$output"
