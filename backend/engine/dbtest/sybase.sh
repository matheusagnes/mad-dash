#!/usr/bin/env bash
# Starts a SAP ASE on port 5000 of the machine of CI. It does not start where the addresses of the memory
# are at random.
set -euo pipefail

sudo sysctl -w kernel.randomize_va_space=0
docker run -d -t --privileged --shm-size 1g -h dksybase --name sybase -p 5000:5000 datagrip/sybase:16.0
printf 'select 1\ngo\n' | docker exec -i sybase tee /tmp/up.sql > /dev/null
for _ in $(seq 1 60); do
	if docker exec sybase bash -c '. /opt/sybase/SYBASE.sh; $SYBASE/$SYBASE_OCS/bin/isql -Utester -Pguest1234 -Dtestdb -S127.0.0.1:5000 -i /tmp/up.sql' 2>&1 | grep -q affected; then
		exit 0
	fi
	sleep 5
done
docker logs sybase | tail -40
exit 1
