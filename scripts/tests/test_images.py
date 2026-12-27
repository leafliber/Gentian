import hashlib
import io
import json
import os
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

import gentian
import images


class ImageTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.work = self.root / "work"
        self.work.mkdir()
        self.tag = "v0.1.4"
        self.commit = "a" * 40
        self.release = {"version": self.tag, "commit": self.commit, "image": "test:private"}
        self.folder = self.root / self.tag
        self.folder.mkdir()
        self.archive = self.folder / images.asset_name(self.tag, "amd64")
        self.sums = self.folder / "SHA256SUMS"
        offline = patch.dict(os.environ, GENTIAN_RELEASE_DIR=str(self.root))
        offline.start()
        self.addCleanup(offline.stop)

    def fixture(self, arch="amd64", tags=None, annotations=None):
        with tarfile.open(self.archive, "w:gz") as archive:
            def add(data, name=None):
                encoded = json.dumps(data).encode()
                sha = hashlib.sha256(encoded).hexdigest()
                info = tarfile.TarInfo(name or "blobs/sha256/" + sha)
                info.size = len(encoded)
                archive.addfile(info, io.BytesIO(encoded))
                return "sha256:" + sha

            self.config = add({
                "os": "linux", "architecture": arch,
                "config": {"Entrypoint": ["/app/gentian"], "Labels": {
                    "org.opencontainers.image.revision": self.commit,
                    "org.opencontainers.image.version": self.tag,
                }},
            })
            self.digest = add({"config": {"digest": self.config}})
            add([{"Config": "blobs/" + self.config.replace(":", "/"), "RepoTags": tags}], "manifest.json")
            add({"manifests": [{"digest": self.digest, "annotations": annotations or {}}]}, "index.json")
        self.sums.write_text(images.checksum(self.archive) + "  " + self.archive.name + "\n")

    def test_classic_and_containerd_ids(self):
        self.fixture()
        for digest in (self.config, self.digest):
            run = Mock(side_effect=["linux/amd64", "Loaded image ID: " + digest, None])
            images.install(run, self.work, self.release)
            self.assertEqual(self.release["digest"], digest)
            self.assertEqual(run.call_args.args, ("docker", "image", "tag", digest, "test:private"))
            self.assertEqual(list(self.work.iterdir()), [])

    def rejected(self):
        run = Mock(return_value="linux/amd64")
        with self.assertRaises((ValueError, OSError)):
            images.install(run, self.work, self.release)
        run.assert_called_once()
        self.assertEqual(list(self.work.iterdir()), [])

    def test_corruption_and_ambiguous_digest_before_load(self):
        self.fixture()
        self.sums.write_text(self.sums.read_text() * 2)
        self.rejected()
        self.fixture()
        self.archive.write_bytes(b"truncated")
        self.rejected()
        self.archive.unlink()
        self.rejected()

    def test_wrong_platform_revision_and_foreign_tags(self):
        for params in [
            {"arch": "arm64"}, {"tags": ["unrelated:latest"]},
            {"annotations": {"org.opencontainers.image.ref.name": "unrelated:latest"}},
            {"annotations": {"io.containerd.image.name": "unrelated:latest"}},
        ]:
            with self.subTest(params=params):
                self.fixture(**params)
                self.rejected()
        self.fixture()
        self.release["commit"] = "b" * 40
        self.rejected()

    def test_docker_id_mismatch_and_unsupported_architecture(self):
        self.fixture()
        run = Mock(side_effect=["linux/amd64", "Loaded image ID: sha256:" + "0" * 64])
        with self.assertRaises(ValueError):
            images.install(run, self.work, self.release)
        self.assertEqual(run.call_count, 2)
        with self.assertRaises(ValueError):
            images.platform_arch(Mock(return_value="linux/386"))

    def test_github_asset_location(self):
        for origin in ("https://github.com/demo/app.git", "git@github.com:demo/app"):
            self.assertEqual(images.github_base(origin, self.tag),
                             "https://github.com/demo/app/releases/download/" + self.tag)
        for bad in ("https://github.com.invalid/x/y", "http://github.com/x/y", "file:///tmp"):
            with self.assertRaises(ValueError):
                images.github_base(bad, self.tag)

    def test_http_download_and_redirects(self):
        os.environ.pop("GENTIAN_RELEASE_DIR")
        self.fixture()
        urls = []

        def fetch(request, timeout):
            urls.append(request.full_url)
            reply = io.BytesIO((self.folder / Path(request.full_url).name).read_bytes())
            reply.geturl = lambda: "https://release-assets.githubusercontent.com/example"
            return reply

        run = Mock(side_effect=["linux/amd64", "https://github.com/demo/app.git",
                                "Loaded image ID: " + self.digest, None])
        with patch.object(images, "urlopen", side_effect=fetch):
            images.install(run, self.work, self.release)
        base = "https://github.com/demo/app/releases/download/" + self.tag
        self.assertEqual(urls, [base + "/SHA256SUMS", base + "/" + self.archive.name])
        for i, url in enumerate(("http://github.com/example", "https://github.com.invalid/")):
            reply = io.BytesIO(b"unexpected")
            reply.geturl = lambda: url
            with patch.object(images, "urlopen", return_value=reply):
                with self.assertRaisesRegex(ValueError, "redirect"):
                    images.download(base, f"test{i}", self.work, 20)

    def test_network_failure_preserves_running_service_without_building(self):
        os.environ.pop("GENTIAN_RELEASE_DIR")
        m = gentian.Manager.__new__(gentian.Manager)
        m.live = {"commit": "b" * 40}
        m.shared = False
        m.vault = Mock()
        m.work = self.work
        m.project = "demo"
        with (
            patch.object(gentian, "run", side_effect=[
                self.commit, "linux/amd64", "https://github.com/demo/app.git",
            ]) as run,
            patch.object(images, "urlopen", side_effect=OSError("offline")),
            patch.object(m, "switch") as switch,
        ):
            with self.assertRaisesRegex(OSError, "offline"):
                m.deploy(self.commit, self.tag)
            switch.assert_not_called()
            self.assertNotIn("build", str(run.call_args_list))
            self.assertEqual(list(self.work.iterdir()), [])

    def test_no_untagged_checkout_fallback(self):
        m = gentian.Manager.__new__(gentian.Manager)
        m.live = None
        m.vault = Mock()
        with patch.object(gentian, "run", side_effect=[self.commit, "dev"]) as run:
            with self.assertRaisesRegex(ValueError, "stable"):
                m.deploy()
            self.assertEqual(run.call_count, 2)
