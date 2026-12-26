import importlib.util
import io
import json
import subprocess
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("recovery", Path(__file__).parents[1] / "recovery.py")
recovery = importlib.util.module_from_spec(spec)
spec.loader.exec_module(recovery)


class RecoveryGuardsTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def archive(self, name="safe/data.sqlite", kind=tarfile.REGTYPE):
        path = self.root / "data.tar.gz"
        with tarfile.open(path, "w:gz") as archive:
            info = tarfile.TarInfo(name)
            info.type = kind
            info.linkname = "../../outside"
            info.size = 0
            archive.addfile(info, io.BytesIO())
        return path

    def bundle(self):
        self.archive()
        (self.root / "database.dump").write_bytes(b"fixture dump")
        recovery.save_json(self.root / "runtime.json", {
            "image": "sha256:" + "a" * 64, "database_image": "sha256:" + "b" * 64,
        })
        recovery.save_json(self.root / "manifest.json", {
            "format": 1, "created_at": "2020-01-01T00:00:00Z", "sha256": {name: recovery.digest(self.root / name) for name in recovery.FILES},
        })

    def status_report(self, **overrides):
        value = {"format": 1, "backup_manifest_sha256": recovery.digest(self.root / "manifest.json"),
                 "passed": True, "finished_at": "2020-01-02T00:00:00Z", "stage": "complete", "cleanup_remaining": [],
                 "checks": {"restored": {"application_boot": True, "pending_migrations": 0}},
                 "private_details": "never publish this"}
        value.update(overrides)
        path = self.root / "drill.json"
        path.write_text(json.dumps(value))
        return path

    def test_status_verifies_offline_and_emits_only_minimal_evidence(self):
        self.bundle()
        report = self.status_report()
        with tempfile.TemporaryDirectory() as output, patch.object(recovery, "docker", side_effect=AssertionError("offline")):
            path = Path(output) / "status.json"
            recovery.publish_status(self.root, report, path)
            value = json.loads(path.read_text())
            self.assertEqual(set(value), {"format", "checked_at", "backup_created_at", "backup_manifest_sha256", "drill"})
            self.assertEqual(value["drill"], {"passed": True, "finished_at": "2020-01-02T00:00:00Z"})
            self.assertNotIn("never publish", path.read_text())
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            recovery.publish_status(self.root, None, path)
            self.assertIsNone(json.loads(path.read_text())["drill"])
            original = path.read_bytes()
            (self.root / "database.dump").write_bytes(b"corrupt")
            with self.assertRaises(recovery.RecoveryError):
                recovery.publish_status(self.root, None, path)
            self.assertEqual(original, path.read_bytes())

    def test_status_rejects_unrelated_incomplete_or_future_rehearsals(self):
        self.bundle()
        for change in ({"backup_manifest_sha256": "0" * 64}, {"cleanup_remaining": ["owned-container"]},
                       {"checks": {}}, {"checks": []}, {"passed": "true"}, {"finished_at": "2999-01-01T00:00:00Z"},
                       {"finished_at": "2019-12-31T23:59:59Z"}, {"finished_at": "2020-02-31T00:00:00Z"}):
            with self.subTest(change=change), tempfile.TemporaryDirectory() as output:
                with self.assertRaises((recovery.RecoveryError, ValueError)):
                    recovery.publish_status(self.root, self.status_report(**change), Path(output) / "status.json")

    def test_failed_rehearsal_is_preserved_as_failure_and_output_cannot_overwrite_evidence(self):
        self.bundle()
        report = self.status_report(passed=False, stage="candidate_migration", checks={})
        with tempfile.TemporaryDirectory() as output:
            path = Path(output) / "status.json"
            recovery.publish_status(self.root, report, path)
            self.assertFalse(json.loads(path.read_text())["drill"]["passed"])
            link = Path(output) / "link.json"
            link.symlink_to(path)
            with self.assertRaises(recovery.RecoveryError):
                recovery.publish_status(self.root, report, link)
            bundle_link = Path(output) / "backup-link"
            bundle_link.symlink_to(self.root, target_is_directory=True)
            with self.assertRaises(recovery.RecoveryError):
                recovery.publish_status(bundle_link, None, path)
        with self.assertRaises(recovery.RecoveryError):
            recovery.publish_status(self.root, report, self.root / "manifest.json")

    def test_normal_archive_and_bundle_verify_without_docker(self):
        self.bundle()
        with patch.object(recovery, "docker", side_effect=AssertionError("must be offline")):
            recovery.verify(self.root)

    def test_rejects_traversal_links_and_devices(self):
        for name, kind in (("../outside", tarfile.REGTYPE), ("/etc/passwd", tarfile.REGTYPE),
                           ("safe/link", tarfile.SYMTYPE), ("safe/hardlink", tarfile.LNKTYPE), ("device", tarfile.CHRTYPE)):
            with self.subTest(name=name), self.assertRaises(recovery.RecoveryError):
                recovery.validate_archive(self.archive(name, kind))

    def test_tampered_dump_never_starts_restore(self):
        self.bundle()
        (self.root / "database.dump").write_bytes(b"truncated")
        with patch.object(recovery, "docker", side_effect=AssertionError("must not touch Docker")):
            with self.assertRaises(recovery.RecoveryError):
                recovery.drill(self.root, None, self.root / "report.json")

    def test_manifest_cannot_choose_arbitrary_files(self):
        self.bundle()
        manifest = json.loads((self.root / "manifest.json").read_text())
        manifest["sha256"]["../outside"] = "abc"
        (self.root / "manifest.json").write_text(json.dumps(manifest))
        with self.assertRaises(recovery.RecoveryError):
            recovery.verify(self.root)

    def test_backup_symlink_is_not_followed(self):
        self.bundle()
        (self.root / "database.dump").unlink()
        (self.root / "database.dump").symlink_to(self.root / "runtime.json")
        with self.assertRaises(recovery.RecoveryError):
            recovery.verify(self.root)

    def test_environment_preserves_dollar_quotes_spaces_and_hashes(self):
        recovery.env_file(self.root / "env", {"APP_KEY": "literal$' #=value"})
        self.assertEqual((self.root / "env").read_text(), "APP_KEY=literal$' #=value\n")

    def test_environment_rejects_multiline_before_container_creation(self):
        with self.assertRaises(recovery.RecoveryError):
            recovery.env_file(self.root / "env", {"SECRET": "first\nINJECTED=true"})
        self.assertFalse((self.root / "env").exists())

    def test_backup_dump_failure_restarts_only_previously_running_roles(self):
        values = {"APP_KEY": "fixture-key", "PATH": "/app",
                  "DATABASE_URL": "postgres://fixture:fixture-password@db:5432/fixture?sslmode=disable"}
        def container(role, running=True):
            env = (values if role != "db" else {"PG_MAJOR": "17", "POSTGRES_DB": "fixture",
                   "POSTGRES_USER": "fixture", "POSTGRES_PASSWORD": "fixture-password"})
            return {"Id": role, "Image": "fixture-image", "State": {"Running": running},
                    "Config": {"Env": [f"{k}={v}" for k, v in env.items()],
                               "Labels": {"com.docker.compose.service": role}},
                    "Mounts": [{"Type": "volume", "Name": key, "Destination": dest, "RW": True}
                               for key, dest in (("data", "/data"), ("postgres", "/var/lib/postgresql/data"))]}
        containers = {role: container(role, role != "scheduler") for role in ("app", "worker", "scheduler", "db")}
        containers["fixture-image"] = {"Config": {"Env": ["PATH=/app"]}}
        calls = []
        def docker(*args, **kwargs):
            calls.append(args)
            if args[:2] == ("ps", "-aq"):
                return b"app worker scheduler db"
            if args[:2] == ("ps", "-q"):
                return b"app worker db"
            if args[0] == "stop":
                for role in args[3:]:
                    containers[role]["State"]["Running"] = False
            if args[0] == "exec":
                raise recovery.RecoveryError("simulated dump failure")
            return b""
        with patch.object(recovery, "docker", side_effect=docker), patch.object(recovery, "inspect", side_effect=lambda ids: [containers[i] for i in ids]):
            with self.assertRaisesRegex(recovery.RecoveryError, "simulated dump failure"):
                recovery.backup("fixture", self.root / "backup")
        self.assertIn(("start", "app", "worker"), calls)
        self.assertFalse((self.root / "backup/manifest.json").exists())
        kept = json.loads((self.root / "backup/runtime.json").read_text())["environment"]
        self.assertEqual(kept, {key: values[key] for key in ("APP_KEY", "DATABASE_URL")})

    def test_docker_failure_does_not_echo_secrets(self):
        failure = subprocess.CompletedProcess([], 1, stdout=b"sensitive-data", stderr=b"secret-password")
        with patch.object(recovery.subprocess, "run", return_value=failure):
            with self.assertRaises(recovery.RecoveryError) as raised:
                recovery.docker("exec", "fixture", "command")
        self.assertNotIn("secret-password", str(raised.exception))
        self.assertNotIn("sensitive-data", str(raised.exception))

    def test_successful_migration_cannot_silently_drop_business_records(self):
        before = {"records": {"dashboards": 3}}
        after = {"records": {"dashboards": 2}}
        with self.assertRaisesRegex(recovery.RecoveryError, "reduced preserved application records"):
            recovery.compare_candidate(before, after)


if __name__ == "__main__":
    unittest.main()
