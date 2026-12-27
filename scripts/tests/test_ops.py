import logging
import shutil
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import gentian
import vault


class ManagerTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        with patch("builtins.print"):
            gentian.setup(self.home)
        for f in self.home.iterdir():
            f.chmod(0o600)
        self.manager = gentian.Manager(self.home)

    def test_only_stable_tags(self):
        sha = "b" * 40
        tags = ["v1.9.9", "v1.10.0", "v1.40.1-alpha", "v2", "other", "v12.3.4^{}"]
        listing = "\n".join(sha + " refs/tags/" + t for t in tags)
        self.assertEqual([t[1] for t in gentian.stable_tags(listing)], tags[:2])

    def test_module_proxy_build_argument(self):
        proxy = "https://mirror.example.org:443/go|https://proxy.golang.org,direct"
        self.assertEqual(gentian.module_proxy_args(None), [])
        self.assertEqual(gentian.module_proxy_args(""), [])
        with (self.home / "ops.env").open("a") as f:
            f.write(f"GOPROXY={proxy}\nR2_SECRET_ACCESS_KEY=unrelated-fixture\n")
        manager = gentian.Manager(self.home)
        manager.work.mkdir()
        with patch.object(gentian, "run") as run:
            manager.build("b" * 40, "v1.2.3")
        args = run.call_args_list[1].args
        self.assertEqual(args[:2], ("docker", "build"))
        self.assertIn(("--build-arg", "GOPROXY=" + proxy), list(zip(args, args[1:])))
        self.assertNotIn("unrelated-fixture", str(run.call_args_list))

    def test_invalid_module_proxy_stops_before_docker(self):
        for value in (
            "https://user:password@mirror.example",
            "https://mirror.example?token=secret",
            "https://example.org:invalid",
            "http://mirror.example",
            "https://mirror.example|",
            "https://mirror.example/ bad",
            "direct,https://mirror.example",
        ):
            with self.subTest(value=value), patch.object(gentian, "run") as run:
                self.manager.settings["GOPROXY"] = value
                with self.assertRaises(ValueError) as error:
                    self.manager.build("b" * 40, "v1.2.3")
                self.assertNotIn(value, str(error.exception))
                run.assert_not_called()

    def test_cloud_endpoint(self):
        settings = {
            "R2_ACCOUNT_ID": "a" * 32,
            "R2_ACCESS_KEY_ID": "test",
            "R2_SECRET_ACCESS_KEY": "fake",
            "R2_BUCKET": "my-bucket",
        }
        url, env = vault.cloud(settings)
        self.assertEqual(url, "s3:https://" + "a" * 32 + ".r2.cloudflarestorage.com/my-bucket/gentian")
        self.assertEqual(env["AWS_REGION"], "auto")
        for k, value in [
            ("R2_BUCKET", "my-bucket/other"),
            ("R2_PREFIX", "../site"),
            ("R2_SECRET_ACCESS_KEY", ""),
            ("R2_ACCOUNT_ID", "example.com"),
        ]:
            with self.assertRaises(ValueError):
                vault.cloud({**settings, k: value})

    def test_interrupted_transaction(self):
        m = self.manager
        old = m.allocate("a" * 40, "v1.0.0")
        candidate = m.allocate("b" * 40, "v1.1.0")
        for rel in (old, candidate):
            rel["digest"] = "sha256:" + "b" * 64
        m.live = old
        gentian.save(m.journal, {"candidate": candidate, "old": old})
        with patch.object(m, "start") as start, patch.object(m, "discard") as discard:
            m.recover()
            start.assert_called_once_with(old)
            discard.assert_called_once_with(candidate)
        self.assertFalse(m.journal.exists())
        self.assertEqual(gentian.read(m.failure)["commit"], candidate["commit"])
        m.live = candidate
        gentian.save(m.journal, {"candidate": candidate, "old": old})
        with patch.object(m, "start") as start, patch.object(m, "execute") as execute:
            m.recover()
            start.assert_called_once_with(candidate)
            execute.assert_not_called()
        self.assertEqual(gentian.read(self.home / "previous.json"), old)
        self.assertFalse(m.journal.exists())

    def test_interrupted_activation(self):
        m = self.manager
        candidate = m.allocate("c" * 40, "v1.0.2")
        candidate["digest"] = "sha256:" + "2" * 64
        old = m.allocate("b" * 40, "v1.0.1")
        old["digest"] = "sha256:" + "1" * 64
        for status, expected in [("waiting", old), ("active", candidate)]:
            m.live = old
            gentian.save(m.journal, {"candidate": candidate, "old": old, "activating": True})
            with (
                patch.object(gentian, "run"),
                patch.object(m, "offline", return_value=status),
                patch.object(m, "discard"),
                patch.object(m, "start") as start,
            ):
                m.recover()
                start.assert_called_once_with(expected)
                self.assertEqual(m.live, expected)

    def test_daily_runs_despite_git_outage(self):
        m = self.manager
        m.live = {"id": "a"}
        m.pending.touch()
        with (
            patch.object(m, "update", side_effect=RuntimeError),
            patch.object(m, "backup") as backup,
            patch.object(m, "sync") as sync,
        ):
            with self.assertRaises(RuntimeError):
                m.maintain()
            backup.assert_called_once_with("daily")
            sync.assert_called_once()

    def test_unverified_backup_blocks_switch(self):
        m = self.manager
        m.live = {"id": "a"}
        m.work.mkdir()
        candidate = m.allocate("b" * 40, "v1.1.0")
        candidate["digest"] = "sha256:" + "1" * 64
        with (
            patch.object(gentian, "run"),
            patch.object(m, "check_live"),
            patch.object(m, "capture", side_effect=RuntimeError),
            patch.object(m, "start") as start,
            patch.object(m, "discard"),
            patch.object(m, "execute") as activate,
        ):
            with self.assertRaises(RuntimeError):
                m.switch(candidate)
            start.assert_called_once_with(m.live)
            activate.assert_not_called()

    def make_backup(self):
        stage = self.home / "stage"
        stage.mkdir()
        for name in ("site.env", "data.tar", "image.tar"):
            (stage / name).write_bytes(b"private example")
        return self.manager.vault.backup(stage, {"version": "v1.2.0"}, "manual")

    @unittest.skipUnless(shutil.which("restic"), "install restic to test encrypted backups")
    def test_local_backup(self):
        vid = self.make_backup()
        v = self.manager.vault
        self.assertTrue(v.snapshots()[0]["id"].startswith(vid))
        (self.home / "password").write_text("wrong")
        with self.assertRaises(RuntimeError):
            v.restore(vid, self.home / "failed")

    @unittest.skipUnless(shutil.which("restic"), "install restic to test replication")
    def test_s3_round_trip(self):
        try:
            import boto3
            from moto.server import ThreadedMotoServer
        except ImportError:
            self.skipTest("install moto[server] for the S3 simulator")
        logging.getLogger("werkzeug").setLevel(logging.ERROR)
        server = ThreadedMotoServer(ip_address="127.0.0.1", port=0, verbose=False)
        server.start()
        self.addCleanup(server.stop)
        endpoint = f"http://127.0.0.1:{server.get_host_and_port()[1]}"
        bucket = "gentian-tests"
        client = boto3.client(
            "s3",
            endpoint_url=endpoint,
            region_name="us-east-1",
            aws_access_key_id="test",
            aws_secret_access_key="test",
        )
        client.create_bucket(Bucket=bucket)
        self.make_backup()
        v = self.manager.vault
        env = {
            "AWS_ACCESS_KEY_ID": "test",
            "AWS_SECRET_ACCESS_KEY": "test",
            "AWS_DEFAULT_REGION": "auto",
        }
        with patch.object(
            vault, "cloud", return_value=("s3:" + endpoint + "/" + bucket + "/gentian", env)
        ):
            v.sync_and_prune()
            v.sync_and_prune()
            self.assertEqual(len(v.snapshots(remote=True)), 1)
            release = v.restore("latest", self.home / "remote", True)
            self.assertEqual(release, {"version": "v1.2.0"})
            self.assertEqual((self.home / "remote" / "data.tar").read_bytes(), b"private example")
            for key in client.list_objects_v2(Bucket=bucket)["Contents"]:
                blob = client.get_object(Bucket=bucket, Key=key["Key"])["Body"].read()
                self.assertNotIn(b"private example", blob)


if __name__ == "__main__":
    unittest.main()
