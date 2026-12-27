import io
import json
import os
import sqlite3
import subprocess
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import gentian
import handoff


class SharedTests(unittest.TestCase):
    def setUp(self):
        base = tempfile.TemporaryDirectory()
        self.addCleanup(base.cleanup)
        self.root = Path(base.name).resolve()
        self.home = self.root / ".gentian"
        self.home.mkdir(mode=0o700)
        with patch("builtins.print"):
            gentian.setup(self.home, shared=True)
        for f in self.home.iterdir():
            f.chmod(0o600)
        self.m = gentian.Manager(self.home)
        self.release = self.m.allocate("a" * 40, "v1.0.1")
        self.release["digest"] = "sha256:" + "b" * 64
        self.stage = self.root / "work"
        self.stage.mkdir()
        self.target = self.root / "staging" / "opt" / "gentian"
        self.target.parent.mkdir(parents=True)

    def fixture(self, complete=True, corrupt=False):
        db = self.root / "test.sqlite"
        with sqlite3.connect(db) as conn:
            conn.execute("PRAGMA user_version=2")
        conn.close()
        files = {
            "db/gentian.sqlite": b"not a database" if corrupt else db.read_bytes(),
            "secrets/master-key": b"master",
            "secrets/vapid": b"vapid",
        }
        if complete:
            files[".complete"] = b""
        with tarfile.open(self.stage / "data.tar", "w") as out:
            for name, data in files.items():
                entry = tarfile.TarInfo(name)
                entry.size = len(data)
                out.addfile(entry, io.BytesIO(data))
        (self.stage / "site.env").write_text("test")
        (self.stage / "image.tar").write_bytes(b"image")
        self.m.vault.ensure()

    def test_one_owner_of_remote_backups(self):
        self.assertFalse((self.home / "password").exists())
        self.assertFalse((self.home / "repository").exists())
        self.assertEqual(self.m.project, "gentian-shared")
        self.m.live = self.release
        with (
            patch.object(self.m, "update") as update,
            patch.object(self.m, "backup") as backup,
            patch.object(self.m, "sync") as sync,
        ):
            self.m.maintain()
            update.assert_called_once()
            backup.assert_not_called()
            sync.assert_not_called()
        with self.assertRaises(ValueError):
            gentian.setup(self.home)
        with (self.home / "ops.env").open("a") as f:
            f.write("R2_SECRET_ACCESS_KEY=example\n")
        with self.assertRaises(ValueError):
            gentian.Manager(self.home)

    def test_live_release_bind_and_no_uncovered_data(self):
        expected = self.m.directory(self.release)
        self.assertEqual(expected, self.root / "data" / self.release["id"])
        live = {"Type": "bind", "Destination": "/data", "Source": str(expected), "RW": True}
        handoff.check_bind([live, {"Type": "tmpfs"}], expected)
        for mounts in [
            [dict(live, Source="/tmp/unexpected")],
            [dict(live, Type="volume")],
            [live, dict(live, Destination="/other")],
            [],
        ]:
            with self.assertRaises(RuntimeError):
                handoff.check_bind(mounts, expected)
        with self.assertRaises(ValueError):
            self.m.directory(dict(self.release, volume="data/../../opt"))

    def test_replaced_bind_directory_never_removed(self):
        self.m.create_storage(self.release)
        p = self.m.directory(self.release)
        p.rename(p.with_name("moved"))
        p.mkdir()
        with self.assertRaises(RuntimeError):
            self.m.discard(self.release)
        self.assertTrue(p.is_dir())

    def test_export_restore_and_corruption(self):
        self.fixture()
        self.m.vault.backup(self.stage, self.release, "stage", self.target)
        self.assertEqual(self.target.stat().st_mode & 0o777, 0o700)
        for f in self.target.iterdir():
            self.assertEqual(f.stat().st_mode & 0o777, 0o600)
        self.assertEqual({f.name for f in self.target.iterdir()}, {*handoff.FILES, "manifest.json"})
        restored = self.root / "from-backup"
        restored.mkdir()
        self.assertEqual(self.m.vault.restore(str(self.target), restored), self.release)
        (self.target / "site.env").write_text("broken")
        with self.assertRaisesRegex(ValueError, "checksum"):
            self.m.vault.restore(str(self.target), restored)
        self.m.vault.backup(self.stage, self.release, "stage", self.target)
        self.assertEqual(self.m.vault.restore(str(self.target), restored), self.release)

    def test_sqlite_or_truncation_failure_does_not_publish(self):
        for complete, corrupt in [(False, False), (True, True)]:
            self.fixture(complete, corrupt)
            with self.assertRaises(ValueError):
                self.m.vault.backup(self.stage, self.release, "stage", self.target)
            self.assertFalse((self.target / "manifest.json").exists())

    def test_reject_wrong_stage_and_symlinks(self):
        self.fixture()
        for target in (self.root, self.target.parent / "memos"):
            with self.assertRaises(ValueError):
                self.m.vault.backup(self.stage, self.release, "stage", target)
        self.target.mkdir(mode=0o700)
        (self.target / "site.env").symlink_to(self.home / "ops.env")
        with self.assertRaises(ValueError):
            self.m.vault.backup(self.stage, self.release, "stage", self.target)
        self.assertIn("PROFILE=shared", (self.home / "ops.env").read_text())

    def test_local_recovery_points_are_bounded(self):
        self.fixture()
        for kind in ("pre-update", "manual", "pre-update"):
            self.m.vault.backup(self.stage, self.release, kind)
        self.assertEqual({s["short_id"] for s in self.m.vault.snapshots()}, {"pre-update", "manual"})
        restored = self.root / "saved"
        restored.mkdir()
        self.assertEqual(self.m.vault.restore("pre-update", restored), self.release)
        self.assertEqual(self.m.vault.restore("latest", restored), self.release)

    def test_live_snapshot_never_reads_the_controlling_terminal(self):
        with (self.root / "stream").open("wb") as stream, patch.object(gentian, "run") as run:
            self.m.execute(self.release, "snapshot", stdout=stream)
            args, options = run.call_args
            self.assertEqual(
                args[args.index("exec"):],
                ("exec", "-T", "--interactive=false", "gentian", "/app/gentian", "snapshot"),
            )
            self.assertEqual(options["stdin"], subprocess.DEVNULL)
            self.assertIs(options["stdout"], stream)

    def test_compose_effective_settings(self):
        if not os.environ.get("GENTIAN_TEST_COMPOSE"):
            self.skipTest("enable GENTIAN_TEST_COMPOSE to test the installed Compose plugin")
        self.m.envfile(self.release).write_bytes((self.home / "site.env").read_bytes())
        try:
            cfg = json.loads(self.m.compose(self.release, "config", "--format", "json", capture=True))
        except subprocess.CalledProcessError as error:
            self.fail(str(error))
        self.assertEqual(list(cfg["services"]), ["gentian"])
        svc = cfg["services"]["gentian"]
        self.assertFalse(svc.get("ports"))
        self.assertFalse(svc.get("build"))
        self.assertEqual(int(svc["mem_limit"]), 512 * 1024 * 1024)
        self.assertEqual(svc["mem_limit"], svc["memswap_limit"])
        self.assertEqual(svc["environment"]["GOMEMLIMIT"], "360MiB")
        self.assertEqual(svc["volumes"][0]["source"], str(self.m.directory(self.release)))
        self.assertEqual(svc["networks"]["proxy_gentian"]["aliases"], ["gentian-web"])
        self.assertTrue(cfg["networks"]["proxy_gentian"]["external"])
        self.assertEqual(svc["environment"]["TRUSTED_PROXIES"], "172.28.49.2/32")
        self.assertFalse(any(k.startswith(("R2_", "RESTIC_")) for k in svc["environment"]))
