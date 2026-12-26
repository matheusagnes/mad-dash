#!/usr/bin/env bash
# Starts a Vertica on port 5433 of the machine of CI. The image is for Kubernetes, whose operator makes the
# database, so here it is made by the program that the operator uses. That one asks for certificates.
set -euo pipefail

docker run -d --name vertica --user root -p 5433:5433 --entrypoint sleep opentext/vertica-k8s:25.3.0-8 infinity

keys="$(mktemp -d)"
cd "$keys"
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=ca -keyout ca.key -out rootca.pem -addext basicConstraints=critical,CA:TRUE
openssl req -newkey rsa:2048 -nodes -subj /CN=dbadmin -keyout dbadmin.key -out dbadmin.csr
printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth,clientAuth\n' > extensions
openssl x509 -req -in dbadmin.csr -CA rootca.pem -CAkey ca.key -CAcreateserial -days 30 -extfile extensions -out dbadmin.pem
chmod 644 ./*
cp dbadmin.pem vertica_https.pem
cp dbadmin.key vertica_https.key
docker exec vertica mkdir -p /opt/vertica/config/https_certs
for file in rootca.pem dbadmin.pem dbadmin.key vertica_https.pem vertica_https.key; do
	docker cp "$file" vertica:/opt/vertica/config/https_certs/
done

docker exec -i vertica bash -s <<'SH'
groupadd -g 995 verticadba
useradd -u 997 -g 995 -d /home/dbadmin dbadmin
mkdir -p /data
chown -R dbadmin:verticadba /data /opt/vertica/config /opt/vertica/log /home/dbadmin
cat > /tmp/up.sh <<'UP'
export PATH=$PATH:/opt/vertica/bin HOME=/home/dbadmin USER=dbadmin
cd /tmp
(nohup node_management_agent > /tmp/agent.log 2>&1 &)
sleep 5
timeout 600 vcluster create_db --db-name test --hosts 127.0.0.1 --catalog-path /data --data-path /data --password secret \
	--license /opt/vertica/config/licensing/vertica_community_edition.license.key --config /tmp/v.yaml > /tmp/made.log 2>&1 ||
	tail -n 40 /tmp/made.log /tmp/agent.log
# What reads JSON, and lists of rows, is in packages.
timeout 300 vcluster install_packages --db-name test --hosts 127.0.0.1 --password secret 2>&1 | grep -v 'in progress' | tail -n 40
for package in flextable ComplexTypes VFunctions; do
	cd "/opt/vertica/packages/$package"
	if [ -z "$(vsql -h 127.0.0.1 -w secret -tAc "select lib_name from user_libraries where lib_name ilike '$package%'")" ]; then
		ls . ddl
		vsql -h 127.0.0.1 -w secret -f ddl/install.sql | tail -n 20
	fi
done
UP
setpriv --reuid=997 --regid=995 --clear-groups bash /tmp/up.sh
SH
docker exec vertica /opt/vertica/bin/vsql -h 127.0.0.1 -U dbadmin -w secret -c 'select version()' -c "select lib_name from user_libraries"
