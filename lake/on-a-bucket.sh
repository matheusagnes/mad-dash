#!/usr/bin/env bash
# Runs the tests of the engine with the files of the lakes in a bucket of SeaweedFS, over TLS with a
# certificate that only the engine is told of. It needs the image mad-lake:test:
#
#   docker build --target test -t mad-lake:test lake
set -euo pipefail

name="mad-lake-bucket-$$"
folder="$(mktemp -d)"
trap 'docker rm -f "$name" >/dev/null 2>&1 || true; docker network rm "$name" >/dev/null 2>&1 || true; rm -rf "$folder"' EXIT
secret="$(openssl rand -hex 20)"

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout "$folder/key.pem" -out "$folder/ca.pem" -subj "/CN=store" -addext "subjectAltName=DNS:store,DNS:localhost" 2>/dev/null
cat > "$folder/s3.json" <<JSON
{"identities": [{"name": "lake", "credentials": [{"accessKey": "lake-key", "secretKey": "$secret"}],
  "actions": ["Read:lakes", "Write:lakes", "List:lakes"]}]}
JSON
chmod 755 "$folder" && chmod 644 "$folder"/*

# Without a way out: the tests may only reach the bucket.
docker network create --internal "$name" >/dev/null
docker run -d --name "$name" --network "$name" --network-alias store -v "$folder:/given:ro" chrislusf/seaweedfs:4.48 \
  server -dir=/data -ip.bind=0.0.0.0 -master.volumeSizeLimitMB=64 -s3 -s3.port=8333 -s3.config=/given/s3.json \
  -s3.cert.file=/given/ca.pem -s3.key.file=/given/key.pem >/dev/null
for try in $(seq 60); do
  docker exec "$name" sh -c 'echo "s3.bucket.create -name lakes" | weed shell >/dev/null 2>&1; echo s3.bucket.list | weed shell 2>/dev/null' | grep -q lakes && break
  [ "$try" = 60 ] && { docker logs "$name" | tail -50; exit 1; }
  sleep 1
done

failed=
for tests in ${1:-engine.test keeper.test}; do
  docker run --rm --network "$name" --read-only --cap-drop ALL --security-opt no-new-privileges \
    --memory 3g --cpus 2 --tmpfs /tmp:mode=1777,size=2g -v "$folder/ca.pem:/ca.pem:ro" \
    -e MD_LAKE_S3_BUCKET=lakes -e MD_LAKE_S3_PREFIX=tests -e MD_LAKE_S3_ENDPOINT=https://store:8333 -e MD_LAKE_S3_CA=/ca.pem \
    -e MD_LAKE_S3_KEY_ID=lake-key -e MD_LAKE_S3_SECRET="$secret" -e MD_LAKE_S3_OWNER=tests mad-lake:test "$tests" -test.v || failed="$failed $tests"
done
[ -z "$failed" ] || { docker logs "$name" 2>&1 | tail -80; echo "failed:$failed"; exit 1; }
