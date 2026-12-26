#!/usr/bin/env python3
"""Offline-consistent backup and isolated restore rehearsal for docker/compose.prod.yml.

Python 3.10+, Docker CLI; no Python packages. Never prints Docker environments.
See docs/recovery.md for scope, downtime, custody and disaster recovery.
"""
import argparse
from datetime import datetime, timezone
import fcntl
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import signal
import subprocess
import sys
import tarfile
import tempfile
import time
import uuid


FILES = ("runtime.json", "database.dump", "data.tar.gz")
ROLES = {"app", "worker", "scheduler"}
DATA = "/data"
# The copies of the tables are in a volume of their own, that the engine of the lake has too.
LAKE = DATA + "/lake"
# The longest job takes ten minutes, and a worker finishes it before stopping.
GRACE = 660


class RecoveryError(Exception):
    pass


def docker(*args, stdin=None, stdout=None, timeout=600):
    try:
        result = subprocess.run(
            ["docker", *map(str, args)], stdin=stdin, stdout=stdout or subprocess.PIPE,
            stderr=subprocess.PIPE, timeout=timeout, check=False,
        )
    except subprocess.TimeoutExpired as error:
        raise RecoveryError(f"Docker {args[0]} timed out; inspect the named resources before retrying.") from error
    if result.returncode:
        # Docker errors can echo configuration, SQL, credentials or file contents.
        raise RecoveryError(f"Docker {args[0]} failed (exit {result.returncode}); no sensitive output displayed.")
    return result.stdout or b""


def inspect(ids):
    return json.loads(docker("inspect", *ids)) if ids else []


def environment(container):
    return dict(item.split("=", 1) for item in container["Config"]["Env"])


def volume(container, destination):
    mounts = [m for m in container["Mounts"] if m["Destination"] == destination]
    if len(mounts) != 1 or mounts[0]["Type"] != "volume":
        raise RecoveryError(f"Expected a named volume at {destination}; custom deployments need their own procedure.")
    return mounts[0]["Name"]


def lake_volume(container):
    return volume(container, LAKE) if any(m["Destination"] == LAKE for m in container["Mounts"]) else None


def save_json(path, value):
    with path.open("x", encoding="utf-8") as handle:
        json.dump(value, handle, indent=2)
        handle.write("\n")


def digest(path):
    sha = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            sha.update(chunk)
    return sha.hexdigest()


def validate_archive(path):
    # Extraction only occurs into new disposable volumes, nevertheless reject
    # links, devices and traversal rather than letting an archive escape its root.
    with tarfile.open(path, "r:gz") as archive:
        for member in archive:
            name = PurePosixPath(member.name)
            if name.is_absolute() or ".." in name.parts or not (member.isfile() or member.isdir()):
                raise RecoveryError("Archive contains a link, special file or unsafe path; use a reviewed custom restore.")


def verify(bundle):
    if bundle.is_symlink() or not bundle.is_dir():
        raise RecoveryError("Backup must be a real directory.")
    manifest = json.loads((bundle / "manifest.json").read_text())
    if manifest.get("format") != 1 or set(manifest.get("sha256", {})) != set(FILES):
        raise RecoveryError("Unsupported or incomplete backup manifest.")
    for name in FILES:
        path = bundle / name
        if path.is_symlink() or not path.is_file() or digest(path) != manifest["sha256"][name]:
            raise RecoveryError(f"Backup integrity failed: {name}.")
    validate_archive(bundle / "data.tar.gz")
    runtime = json.loads((bundle / "runtime.json").read_text())
    for key in ("image", "database_image", *(["lake_image"] if "lake_image" in runtime else [])):
        if not re.fullmatch(r"sha256:[0-9a-f]{64}", runtime[key]):
            raise RecoveryError("Backup image references must be immutable local image IDs.")
    return runtime


def backup(project, output):
    if not re.fullmatch(r"[a-z0-9][a-z0-9_-]*", project):
        raise RecoveryError("Invalid Compose project name.")
    ids = docker("ps", "-aq", "--filter", f"label=com.docker.compose.project={project}").decode().split()
    containers = inspect(ids)
    apps = [c for c in containers if c["Config"]["Labels"].get("com.docker.compose.service") == "app"]
    dbs = [c for c in containers if c["Config"]["Labels"].get("com.docker.compose.service") == "db"]
    if len(apps) != 1 or len(dbs) != 1 or not dbs[0]["State"]["Running"]:
        raise RecoveryError("Expected one app and one running bundled PostgreSQL service in the project.")
    app, db = apps[0], dbs[0]
    app_env, db_env = environment(app), environment(db)
    volume(db, "/var/lib/postgresql/data")
    if db_env.get("PG_MAJOR") != "17" or db_env.get("POSTGRES_INITDB_WALDIR"):
        raise RecoveryError("This procedure supports the bundled PostgreSQL 17 layout without external WAL storage.")
    if not app_env.get("APP_KEY") or app_env.get("MD_DEMO_MODE", "false").lower() == "true":
        raise RecoveryError("Only the normal bundled PostgreSQL production stack is supported.")
    if app_env.get("DATABASE_URL", "").split("?")[0] != "postgres://{POSTGRES_USER}:{POSTGRES_PASSWORD}@db:5432/{POSTGRES_DB}".format(**db_env):
        raise RecoveryError("The application does not use the bundled PostgreSQL service.")
    data, lake = volume(app, DATA), lake_volume(app)
    engines = [c for c in containers if c["Config"]["Labels"].get("com.docker.compose.service") == "lake"]
    if len(engines) > 1 or any(lake_volume(c) != lake for c in engines):
        raise RecoveryError("The engine of the lake must be one, with the folder of the application.")
    root = PurePosixPath(app_env.get("MD_SQLITE_ROOT", DATA))
    if not root.is_relative_to(PurePosixPath(DATA)) or ".." in root.parts:
        raise RecoveryError("The SQLite root must be inside the backed-up volume.")
    running = []
    for container in containers:
        service = container["Config"]["Labels"].get("com.docker.compose.service")
        if container["State"]["Running"] and service not in ROLES | {"db", "lake"}:
            raise RecoveryError("Stop migration/one-off/custom project containers before taking a backup.")
        if service in ROLES:
            env = environment(container)
            if (container["Image"] != app["Image"] or volume(container, DATA) != data or lake_volume(container) != lake
                    or any(env.get(k) != app_env.get(k) for k in ("APP_KEY", "DATABASE_URL", "MD_SQLITE_ROOT"))):
                raise RecoveryError("Application roles must share the same image, key and volume.")
        if container["State"]["Running"] and service in ROLES | {"lake"}:
            running.append(container["Id"])
    # Reject additional Docker writers, including containers outside the project.
    for container in inspect(docker("ps", "-q").decode().split()):
        if container["Id"] not in running and container["Id"] != db["Id"] and any(
            m.get("Name") in {data, lake} - {None} and m.get("RW") for m in container["Mounts"]
        ):
            raise RecoveryError("Another running container can write to the application volume.")
    output.mkdir(mode=0o700, parents=False, exist_ok=False)
    # What the image sets by itself stays out: another image has its own.
    defaults = environment(inspect([app["Image"]])[0])
    runtime = {"image": app["Image"], "database_image": db["Image"],
               "environment": {key: value for key, value in app_env.items() if defaults.get(key) != value},
               "database_environment": db_env, "source_project": project}
    if engines:
        runtime["lake_image"] = engines[0]["Image"]
        store = {key: value for key, value in environment(engines[0]).items() if key.startswith("MD_LAKE_S3_")}
        if store:
            runtime["lake_environment"], runtime["lake_network"] = store, engines[0]["HostConfig"]["NetworkMode"]
    with tempfile.TemporaryDirectory(prefix="mad-dash-backup-preflight-") as temporary:
        env_file(Path(temporary) / "environment", app_env)
    save_json(output / "runtime.json", runtime)
    print("Pausing application, workers and scheduler; PostgreSQL stays available.", flush=True)
    try:
        if running:
            docker("stop", "--time", str(GRACE), *running, timeout=GRACE + 60)
        if any(c["State"]["Running"] for c in inspect(running)):
            raise RecoveryError("A writer is still running; backup aborted.")
        with (output / "database.dump").open("xb") as handle:
            docker("exec", db["Id"], "pg_dump", "--format=custom", "--no-owner", "--no-acl",
                   "-U", db_env["POSTGRES_USER"], "-d", db_env["POSTGRES_DB"], stdout=handle)
        # The application image has no other program; the one of the database has tar.
        with (output / "data.tar.gz").open("xb") as handle:
            docker("run", "--rm", "--network", "none", "--read-only", "--user", "10001:10001",
                   "--security-opt", "no-new-privileges", "--cap-drop", "ALL", "--entrypoint", "tar",
                   "-v", f"{data}:/snapshot:ro", *(["-v", f"{lake}:/snapshot/lake:ro"] if lake else []),
                   # A socket is not data, and one is left behind by an engine that was killed. The name of
                   # the installation stays: what is restored is another one, for the bucket of its lake.
                   db["Image"], "czf", "-", "-C", "/snapshot", "--exclude", "./lake/engine.sock",
                   "--exclude", "./lake/installation", ".", stdout=handle)
        validate_archive(output / "data.tar.gz")
        save_json(output / "manifest.json", {"format": 1, "created_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                  "sha256": {name: digest(output / name) for name in FILES}})
    finally:
        if running:
            try:
                docker("start", *running)
            except RecoveryError as error:
                raise RecoveryError("Could not restart the paused application. Recover with: docker start " + " ".join(running)) from error
            print("Previously running application containers restarted.", flush=True)
    verify(output)
    print(f"Backup complete: {output}. Run a drill before calling it a verified restore.")


def env_file(path, values):
    if any("\n" in value or "\r" in value or "\x00" in value for value in values.values()):
        raise RecoveryError("Multiline environment values need a custom restore; Docker env files cannot preserve them.")
    with path.open("x") as handle:
        for key, value in values.items():
            if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key):
                raise RecoveryError("Invalid environment key in backup.")
            handle.write(f"{key}={value}\n")


def compare_candidate(before, after):
    for table, count in before["records"].items():
        if after["records"].get(table, -1) < count:
            raise RecoveryError("Candidate reduced preserved application records; review the migration before upgrading.")
    for key in ("encrypted_values_read", "sqlite_files_checked", "sqlite_tables", "sqlite_rows", "saved_local_connections_checked", "lake_tables_checked", "lake_rows"):
        if after.get(key, -1) < before.get(key, 0):
            raise RecoveryError("Candidate reduced preserved credentials or local data; review the migration before upgrading.")


def drill(bundle, candidate, report):
    runtime = verify(bundle)
    if report.exists():
        raise RecoveryError("Report already exists; select a new path.")
    images = [runtime["image"], runtime["database_image"], *([runtime["lake_image"]] if "lake_image" in runtime else [])]
    if candidate:
        candidate = json.loads(docker("image", "inspect", candidate))[0]["Id"]
        images.append(candidate)
    for image in images:
        docker("image", "inspect", image)  # No implicit pulling or mutable tag resolution.
    name = "mad-dash-drill-" + uuid.uuid4().hex[:12]
    network, database = name + "-net", name + "-db"
    created_volumes, created_containers = [], []
    network_created = False
    result = {"format": 1, "passed": False, "backup_manifest_sha256": digest(bundle / "manifest.json"),
              "started_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "source_image": runtime["image"],
              "candidate_image": candidate, "network": "internal, no published ports", "stage": "prepare", "checks": {}}
    print(f"Rehearsal: {name}. Source installation is not used or changed.", flush=True)
    try:
        with tempfile.TemporaryDirectory(prefix=name) as temporary:
            temp = Path(temporary)
            db_env = {k: runtime["database_environment"][k] for k in ("POSTGRES_USER", "POSTGRES_DB", "POSTGRES_PASSWORD")}
            if runtime["database_environment"].get("POSTGRES_INITDB_ARGS"):
                db_env["POSTGRES_INITDB_ARGS"] = runtime["database_environment"]["POSTGRES_INITDB_ARGS"]
            env_file(temp / "db.env", db_env)
            app_env = dict(runtime["environment"])
            app_env.update({"APP_DEBUG": "false", "MAIL_MAILER": "log", "OTEL_SDK_DISABLED": "true"})
            env_file(temp / "app.env", app_env)
            docker("network", "create", "--internal", network)
            network_created = True
            for suffix in ("data", "postgres"):
                target = name + "-" + suffix
                docker("volume", "create", target)
                created_volumes.append(target)
            with (bundle / "data.tar.gz").open("rb") as handle:
                docker("run", "--rm", "-i", "--network", "none", "--read-only", "--user", "0",
                       "--security-opt", "no-new-privileges", "--entrypoint", "tar",
                       "-v", f"{name}-data:/restore", runtime["database_image"], "xzf", "-", "-C", "/restore", stdin=handle)
            docker("create", "--name", database, "--network", network, "--network-alias", "db",
                   "--env-file", temp / "db.env", "-v", f"{name}-postgres:/var/lib/postgresql/data", runtime["database_image"])
            created_containers.append(database)
            docker("start", database)
            for attempt in range(60):
                try:
                    docker("exec", database, "pg_isready", "-h", "127.0.0.1", "-U", db_env["POSTGRES_USER"], "-d", db_env["POSTGRES_DB"], timeout=5)
                    break
                except RecoveryError:
                    if attempt == 59:
                        raise
                    time.sleep(1)
            result["stage"] = "restore_postgres"
            print("Restoring PostgreSQL and persistent files into the isolated copy.", flush=True)
            with (bundle / "database.dump").open("rb") as handle:
                docker("exec", "-i", database, "pg_restore", "--exit-on-error", "--no-owner", "--no-acl",
                       "-U", db_env["POSTGRES_USER"], "-d", db_env["POSTGRES_DB"], stdin=handle)
            result["checks"]["postgres_restore"] = True
            if "lake_image" in runtime:
                created_containers.append(name + "-lake")
                # The files in a bucket are the ones of the source installation: the copy may only read them.
                store = runtime.get("lake_environment", {})
                env_file(temp / "lake.env", store)
                docker("run", "-d", "--name", name + "-lake", "--network", runtime["lake_network"] if store else "none",
                       "--read-only", "--tmpfs", "/tmp", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                       "--env-file", temp / "lake.env", "--mount", f"type=volume,source={name}-data,target={DATA}",
                       runtime["lake_image"], "serve", "-only-read")
            for phase, image in [("restored", runtime["image"])] + ([("candidate", candidate)] if candidate else []):
                def command(step, *line):
                    container = f"{name}-{phase}-{step}"
                    created_containers.append(container)
                    return docker("run", "--name", container, "--network", network, "--read-only", "--tmpfs", "/tmp",
                                  "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--no-healthcheck",
                                  "--env-file", temp / "app.env", "-v", f"{name}-data:{DATA}", image, *line)

                if phase == "candidate":
                    result["stage"] = "candidate_migrations"
                    print("Applying candidate migrations to the disposable restored database.", flush=True)
                    command("migrate", "migrate", "--force")
                result["stage"] = phase + "_application_checks"
                print(f"Checking {phase} schema, encrypted values and saved SQLite files.", flush=True)
                result["checks"][phase] = json.loads(command("check", "mad-dash:check-recovery", DATA))
                if phase == "candidate":
                    compare_candidate(result["checks"]["restored"], result["checks"]["candidate"])
            result["passed"] = True
            result["stage"] = "complete"
    finally:
        cleanup_errors = []
        for kind, resources in (("container", created_containers), ("volume", created_volumes), ("network", [network] if network_created else [])):
            for resource in reversed(resources):
                try:
                    docker(kind, "rm", *(["-f", "-v"] if kind == "container" else []), resource)
                except RecoveryError:
                    cleanup_errors.append(resource)
        result["cleanup_remaining"] = cleanup_errors
        result["finished_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        if cleanup_errors:
            result["passed"] = False
            result["stage"] = "cleanup"
        save_json(report, result)
        if cleanup_errors:
            raise RecoveryError("Cleanup incomplete; see the exact owned resource names in the report.")
    print(f"Restore rehearsal passed. Report: {report}")


def interrupted(*_):
    raise KeyboardInterrupt


def status_timestamp(value):
    if not isinstance(value, str) or not re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", value):
        raise RecoveryError("Recovery status requires a valid UTC timestamp.")
    return datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)


def publish_status(bundle, report, output):
    """Verify a held bundle, then atomically replace a minimal operator snapshot.

    No Docker, networking, runtime environment, file paths or row data are emitted.
    Mount only the output directory into the web process, never the backup itself.
    """
    bundle, output = bundle.absolute(), output.absolute()
    if (output.resolve().is_relative_to(bundle.resolve()) or output.is_symlink()
            or (report and output.resolve() == report.resolve())):
        raise RecoveryError("Status output must be separate from the backup and rehearsal report, and not a symlink.")
    verify(bundle)
    manifest = json.loads((bundle / "manifest.json").read_text())
    created = status_timestamp(manifest.get("created_at"))
    now = datetime.now(timezone.utc).replace(microsecond=0)
    if created > now:
        raise RecoveryError("Backup creation time is in the future.")
    manifest_hash = digest(bundle / "manifest.json")
    result = {"format": 1, "checked_at": now.strftime("%Y-%m-%dT%H:%M:%SZ"),
              "backup_created_at": manifest["created_at"], "backup_manifest_sha256": manifest_hash, "drill": None}
    if report:
        if report.is_symlink() or not report.is_file() or report.stat().st_size > 1024 * 1024:
            raise RecoveryError("Expected a regular, bounded rehearsal report.")
        evidence = json.loads(report.read_text())
        if not isinstance(evidence, dict):
            raise RecoveryError("Expected a rehearsal report object.")
        finished = status_timestamp(evidence.get("finished_at"))
        if (evidence.get("format") != 1 or evidence.get("backup_manifest_sha256") != manifest_hash
                or type(evidence.get("passed")) is not bool or finished < created or finished > now):
            raise RecoveryError("Rehearsal report does not match this backup or has invalid completion evidence.")
        checks = evidence.get("checks")
        restored = checks.get("restored") if isinstance(checks, dict) else None
        if evidence["passed"] and (evidence.get("stage") != "complete" or evidence.get("cleanup_remaining") != []
                or not isinstance(restored, dict) or restored.get("application_boot") is not True
                or restored.get("pending_migrations") != 0):
            raise RecoveryError("Passing rehearsal report is incomplete.")
        result["drill"] = {"finished_at": evidence["finished_at"], "passed": evidence["passed"]}
    # A stable directory mount lets the web process observe atomic replacements.
    # Private by default; the operator grants its runtime user read access explicitly.
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", dir=output.parent, prefix=".recovery-status-", delete=False) as handle:
            temporary = Path(handle.name)
            json.dump(result, handle, indent=2)
            handle.write("\n")
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temporary, output)
    finally:
        if temporary:
            temporary.unlink(missing_ok=True)
    print("Recovery status published. This records a verification, not current remote backup availability.")


def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, interrupted)
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    take = commands.add_parser("backup", help="Briefly stop writers and back up a production Compose project")
    take.add_argument("--project", required=True)
    take.add_argument("--output", type=Path, required=True)
    check = commands.add_parser("verify", help="Verify checksums and archive safety without Docker")
    check.add_argument("bundle", type=Path)
    rehearse = commands.add_parser("drill", help="Restore into disposable isolated Docker resources")
    rehearse.add_argument("bundle", type=Path)
    rehearse.add_argument("--candidate-image", help="Optional local image to rehearse migrations after the original restore passes")
    rehearse.add_argument("--report", type=Path, required=True)
    status = commands.add_parser("status", help="Verify a held backup and publish a minimal status file for the operator screen")
    status.add_argument("bundle", type=Path)
    status.add_argument("--drill-report", type=Path)
    status.add_argument("--output", type=Path, required=True, help="Separate status file, atomically replaced; existing parent directory required")
    args = parser.parse_args()
    try:
        if args.command == "backup":
            # Host-local serialization. The maintenance window still requires
            # other operators / remote Docker clients not to deploy or write.
            lock_name = hashlib.sha256(args.project.encode()).hexdigest()[:24]
            with open(Path(tempfile.gettempdir()) / f"mad-dash-recovery-{os.getuid()}-{lock_name}.lock", "a") as lock:
                try:
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                except BlockingIOError as error:
                    raise RecoveryError("A backup for this project is already running on this host.") from error
                backup(args.project, args.output.absolute())
        elif args.command == "verify":
            verify(args.bundle)
            print("Backup checksums and archive entries verified; recovery has not been rehearsed.")
        elif args.command == "status":
            publish_status(args.bundle, args.drill_report, args.output)
        else:
            drill(args.bundle.absolute(), args.candidate_image, args.report.absolute())
    except KeyboardInterrupt:
        print("Interrupted. Check source service health or the rehearsal cleanup report before retrying.", file=sys.stderr)
        return 130
    except (RecoveryError, OSError, ValueError, KeyError, tarfile.TarError) as error:
        # Only our own messages are safe: arbitrary parser/OS errors may include secrets.
        print(str(error) if isinstance(error, RecoveryError) else f"Recovery failed ({type(error).__name__}); no sensitive details displayed.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
