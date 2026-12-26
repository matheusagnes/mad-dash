#!/usr/bin/env python3
"""Exercise real PostgreSQL/volumes and failure cases; creates only owned fixtures."""
import argparse
import base64
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("recovery", ROOT / "deploy/recovery.py")
r = importlib.util.module_from_spec(spec)
spec.loader.exec_module(r)


def cli(*args, success=True):
    process = subprocess.run([sys.executable, str(ROOT / "deploy/recovery.py"), *map(str, args)], capture_output=True)
    if (process.returncode == 0) != success:
        raise RuntimeError(process.stdout.decode() + process.stderr.decode())


def call(address, path, body, token=""):
    request = urllib.request.Request(address + path, json.dumps(body).encode(), {
        "Content-Type": "application/json", "Accept": "application/json", "Authorization": f"Bearer {token}"})
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.loads(response.read())["data"]


def address_of(app):
    return "http://" + r.docker("port", app, "8080").decode().split()[0]


def get(address, path, token):
    request = urllib.request.Request(address + path, headers={"Accept": "application/json", "Authorization": f"Bearer {token}"})
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.loads(response.read())["data"]


def eventually(what, ask):
    for _ in range(90):
        if found := ask():
            return found
        time.sleep(1)
    raise RuntimeError(what)


def copy_to_the_lake(address, token):
    """Copies the first table with a text that people can be found by, and with more than one row."""
    for source in get(address, "/api/v1/datasources", token):
        if source["engine"] != "sqlite":
            continue
        for table in get(address, f"/api/v1/datasources/{source['ulid']}/schema", token)["tables"]:
            offer = get(address, f"/api/v1/lake/datasources/{source['ulid']}/table?table={table['name']}", token)
            if not offer["key"] or (table.get("rowCount") or 2) < 2:
                continue
            made = call(address, "/api/v1/lake/tables", {
                "dataSourceUlid": source["ulid"], "sourceTable": table["name"], "label": "Drill", "mode": "whole",
                "columns": [{"name": c["name"], "treatment": "keep"} for c in offer["columns"]]}, token)
            path = "/api/v1/lake/tables/" + made["ulid"]
            return eventually("the table was not published", lambda: (now := get(address, path, token))["state"] == "ok" and now)
    raise RuntimeError("the demonstration has no table to copy")


def another_machine(temp, args, project, address, token, table, app):
    """The guide of docs/recovery.md, step by step, after somebody was erased from the source."""
    key = table["key"][0]
    call(address, "/api/v1/lake/erasures", {"values": ["1"], "places": [{"tableUlid": table["ulid"], "column": key}]}, token)
    done = eventually("nobody was erased", lambda: (now := get(address, "/api/v1/lake/erasures", token)[0])["status"] != "erasing" and now)
    assert done["status"] == "done" and done["columns"][0]["rows"] == 1, done
    listed = r.docker("exec", app, "mad-dash", "mad-dash:lake-erasures")
    assert b'"codes"' in listed

    fresh = project + "-restored"
    compose = ["compose", "-p", fresh, "--env-file", temp / ".env.prod", "-f", temp / "compose.yml"]
    try:
        r.docker(*compose, "up", "-d", "--no-build", "--wait", "db")
        with (temp / "backup/database.dump").open("rb") as dump:
            r.docker(*compose, "exec", "-T", "db", "sh", "-c",
                     'exec pg_restore --exit-on-error --no-owner --no-acl -U "$POSTGRES_USER" -d "$POSTGRES_DB"', stdin=dump)
        r.docker(*compose, "create", "--no-build", "app", "lake")
        with (temp / "backup/data.tar.gz").open("rb") as files:
            r.docker("run", "--rm", "-i", "-v", f"{fresh}_app-data:/data", "-v", f"{fresh}_lake-data:/data/lake",
                     "postgres:17-alpine", "tar", "xzf", "-", "-C", "/data", stdin=files)
        r.docker(*compose, "up", "-d", "--no-build", "lake")
        run = [*compose, "run", "--rm", "--no-deps", "-T"]
        before = json.loads(r.docker(*run, "app", "mad-dash:check-recovery", "/data"))
        assert before["lake_rows"] == table["rows"], "the backup is from before the person was erased"
        (temp / "erased").mkdir()
        (temp / "erased").chmod(0o755)
        (temp / "erased/list").write_bytes(listed)
        (temp / "erased/list").chmod(0o644)
        r.docker(*run, "-v", f"{temp / 'erased'}:/erased:ro", "app", "mad-dash:lake-erase-again", "--list", "/erased/list")
        after = json.loads(r.docker(*run, "app", "mad-dash:check-recovery", "/data"))
        assert after["lake_rows"] == table["rows"] - 1, "whoever was erased came back with the backup"
        r.docker(*compose, "up", "-d", "--no-build", "--wait", "app")
        return {"before": before["lake_rows"], "after": after["lake_rows"]}
    finally:
        r.docker(*compose, "down", "--volumes", "--remove-orphans")


def candidate(kind):
    """An image that stands for the next release: it does something more when it migrates."""
    more = {"good": '"CREATE TABLE recovery_drill_check (id integer)"', "bad": '"SELECT nothing"',
            "lossy": '"DELETE FROM dashboards"'}[kind]
    script = f"""#!/bin/sh
set -e
/app/mad-dash "$@"
if [ "$1" = migrate ]; then
  /usr/local/bin/psql -q -v ON_ERROR_STOP=1 "$DATABASE_URL" -c {more}
fi
"""
    dockerfile = """ARG SOURCE
FROM $SOURCE AS source
FROM postgres:17-alpine
COPY --from=source / /
COPY --chmod=755 next /next
USER 10001:10001
ENTRYPOINT ["/next"]
"""
    return script, dockerfile


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", required=True, help="Existing local production image built from this checkout")
    parser.add_argument("--lake-image", help="Also copy a table to the lake, and bring it back in another installation")
    parser.add_argument("--report", type=Path, required=True)
    args = parser.parse_args()
    if args.report.exists():
        raise RuntimeError("Choose a new report path")
    r.docker("image", "inspect", args.image)
    project = "mad-dash-recovery-test-" + uuid.uuid4().hex[:10]
    results = {"passed": False, "project": project, "checks": {}}
    candidate_images = []
    with tempfile.TemporaryDirectory(prefix=project) as temporary:
        temp = Path(temporary)
        shutil.copyfile(ROOT / "docker/compose.prod.yml", temp / "compose.yml")
        r.env_file(temp / ".env.prod", {
            "APP_KEY": "base64:" + base64.b64encode(secrets.token_bytes(32)).decode(),
            "POSTGRES_PASSWORD": secrets.token_hex(32), "POSTGRES_USER": "mad_dash", "POSTGRES_DB": "mad_dash",
            "MD_IMAGE": args.image, "MD_HTTP_PORT": "127.0.0.1:0", "APP_URL": "http://localhost",
            "MD_EMBED_SECRET": secrets.token_hex(32), "MAIL_MAILER": "log",
            **({"COMPOSE_PROFILES": "lake", "MD_LAKE_SOCKET": "/data/lake/engine.sock", "MD_LAKE_IMAGE": args.lake_image} if args.lake_image else {}),
        })
        compose = ["compose", "-p", project, "--env-file", temp / ".env.prod", "-f", temp / "compose.yml"]
        try:
            r.docker(*compose, "up", "-d", "--no-build", "--wait", "app", "worker", "scheduler", *(["lake"] if args.lake_image else []))
            app = r.docker(*compose, "ps", "-q", "app").decode().strip()
            source_ids = r.docker(*compose, "ps", "-q").decode().split()
            r.docker("exec", app, "mad-dash", "db:seed", "demo", "--force")
            address = address_of(app)
            token = call(address, "/api/v1/auth/login", {"email": "demo@mad-dash.dev", "password": "mad-dash-demo"})["token"]
            call(address, "/api/v1/notification-channels", {"name": "Recovery fixture", "type": "webhook",
                 "config": {"url": "https://example.com/fictional-recovery-secret"}}, token)
            table = copy_to_the_lake(address, token) if args.lake_image else None
            started = time.monotonic()
            cli("backup", "--project", project, "--output", temp / "backup")
            results["backup_seconds"] = round(time.monotonic() - started, 2)
            assert results["backup_seconds"] < 60, "Idle workers should stop gracefully, not hit the forced-stop deadline"
            assert all(c["State"]["Running"] for c in r.inspect(source_ids))
            results["checks"]["source_containers_resumed"] = True
            cli("drill", temp / "backup", "--report", temp / "restore.json")
            restored = json.loads((temp / "restore.json").read_text())
            check = restored["checks"]["restored"]
            assert restored["passed"] and check["records"]["dashboards"] >= 1
            assert check["encrypted_values_read"] >= 1 and check["sqlite_files_checked"] >= 1
            assert check["saved_local_connections_checked"] >= 1 and check["sqlite_rows"] >= 2
            results["checks"]["restore"] = restored
            if table:
                address = address_of(app)  # The backup stopped it, and Docker chose another port.
                assert check["lake_tables_checked"] == 1 and check["lake_rows"] == table["rows"] > 1
                results["checks"]["erased_people_stay_erased"] = another_machine(temp, args, project, address, token, table, app)
            cli("status", temp / "backup", "--drill-report", temp / "restore.json", "--output", temp / "operator-status.json")
            published = json.loads((temp / "operator-status.json").read_text())
            assert published["drill"]["passed"] is True
            assert published["backup_manifest_sha256"] == r.digest(temp / "backup/manifest.json")
            results["checks"]["operator_status"] = published
            # Correct archive checksums cannot make a wrong application key work.
            shutil.copytree(temp / "backup", temp / "wrong-key")
            runtime_path = temp / "wrong-key/runtime.json"
            runtime = json.loads(runtime_path.read_text())
            runtime["environment"]["APP_KEY"] = "base64:" + base64.b64encode(secrets.token_bytes(32)).decode()
            runtime_path.write_text(json.dumps(runtime))
            manifest_path = temp / "wrong-key/manifest.json"
            manifest = json.loads(manifest_path.read_text())
            manifest["sha256"]["runtime.json"] = r.digest(runtime_path)
            manifest_path.write_text(json.dumps(manifest))
            cli("drill", temp / "wrong-key", "--report", temp / "wrong-key.json", success=False)
            assert not json.loads((temp / "wrong-key.json").read_text())["passed"]
            results["checks"]["wrong_key_rejected"] = True
            # Exercise both a real candidate migration and a failing candidate.
            for kind in ("good", "bad", "lossy"):
                tag = project + ":" + kind
                candidate_images.append(tag)
                build = temp / kind
                build.mkdir()
                script, dockerfile = candidate(kind)
                (build / "next").write_text(script)
                (build / "Dockerfile").write_text(dockerfile)
                r.docker("build", "--build-arg", f"SOURCE={args.image}", "-t", tag, build)
                cli("drill", temp / "backup", "--candidate-image", tag, "--report", temp / f"{kind}.json", success=kind == "good")
                candidate_report = json.loads((temp / f"{kind}.json").read_text())
                assert candidate_report["passed"] == (kind == "good")
                assert candidate_report["cleanup_remaining"] == []
                if kind == "lossy":
                    assert candidate_report["stage"] == "candidate_application_checks"
                    assert candidate_report["checks"]["candidate"]["records"]["dashboards"] == 0
                results["checks"]["candidate_" + kind] = candidate_report
            # Candidate DDL must not have reached the source application database.
            database = r.docker(*compose, "ps", "-q", "db").decode().strip()
            found = r.docker("exec", database, "psql", "-U", "mad_dash", "-Atc", "SELECT to_regclass('recovery_drill_check')")
            assert found.strip() == b""
            results["checks"]["source_schema_unchanged"] = True
            results["passed"] = True
        finally:
            r.docker(*compose, "down", "--volumes", "--remove-orphans")
            for tag in candidate_images:
                existing = r.docker("image", "ls", "-q", tag).decode().strip()
                if existing:
                    r.docker("image", "rm", tag)
            r.save_json(args.report, results)
    print(f"Recovery integration passed: {args.report}")


if __name__ == "__main__":
    main()
