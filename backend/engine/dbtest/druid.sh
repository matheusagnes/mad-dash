#!/usr/bin/env bash
# Starts a Druid on port 8888 of the machine of CI. The image starts one of its services each time, and
# the files in it start them all.
set -euo pipefail

home="$RUNNER_TEMP/druid"
docker create --name druid apache/druid:39.0.0
docker cp druid:/opt/druid "$home"
docker rm druid
sudo chown -R "$USER" "$home"
rm -rf "$home/var" "$home/log"
mkdir -p "$home/log" "$home/var/tmp"
# The second one is how the tests write.
sed -i 's/^druid.extensions.loadList=.*/druid.extensions.loadList=["druid-datasketches", "druid-multi-stage-query"]/' \
	"$home/conf/druid/auto/_common/common.runtime.properties"
# One for each level of a query with groups inside of groups. There are only two in a small machine, of
# a size that leaves no memory for four.
printf 'druid.processing.numMergeBuffers=4\ndruid.processing.buffer.sizeBytes=32MiB\n' >> "$home/conf/druid/auto/_common/common.runtime.properties"

cd "$home"
JAVA_HOME="$JAVA_HOME_25_X64" DRUID_SKIP_JAVA_CHECK=1 DRUID_SKIP_PORT_CHECK=1 \
	nohup python3 bin/start-druid-main.py -m 10g > "$RUNNER_TEMP/druid.log" 2>&1 &

# The one that answers and the one that writes are ready at their own time.
for _ in $(seq 1 90); do
	if curl -sf -H 'Content-Type: application/json' -d '{"query":"SELECT 1"}' localhost:8888/druid/v2/sql > /dev/null &&
		curl -sf localhost:8888/druid/indexer/v1/workers | grep -q capacity; then
		exit 0
	fi
	sleep 2
done
tail -20 "$RUNNER_TEMP/druid.log" "$home"/log/*.log
exit 1
