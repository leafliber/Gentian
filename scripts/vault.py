"""Encrypted local snapshots and optional replication into a private R2 prefix."""

import hashlib
import json
import os
import re
import subprocess
import time
from pathlib import Path


def checksum(path):
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def cloud(settings):
    keys = ("R2_ACCOUNT_ID", "R2_BUCKET", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY")
    account, bucket, access, secret = [settings.get(k, "") for k in keys]
    if not any((account, bucket, access, secret)):
        return None, {}
    prefix = settings.get("R2_PREFIX", "gentian")
    region = settings.get("R2_JURISDICTION", "")
    if (
        not re.fullmatch("[a-f0-9]{32}", account)
        or not access
        or not secret
        or not re.fullmatch("[a-z0-9][a-z0-9-]{1,61}[a-z0-9]", bucket)
        or region not in ("", "eu", "fedramp")
        or not all(re.fullmatch("[a-zA-Z0-9_-]+", item) for item in prefix.split("/"))
    ):
        raise ValueError("Incomplete or invalid R2 settings in ops.env")
    host = account + ("." + region if region else "") + ".r2.cloudflarestorage.com"
    return f"s3:https://{host}/{bucket}/{prefix}", {
        "AWS_ACCESS_KEY_ID": access,
        "AWS_SECRET_ACCESS_KEY": secret,
        "AWS_DEFAULT_REGION": "auto",
        "AWS_REGION": "auto",
    }


class Vault:
    def __init__(self, home, settings):
        self.home = home
        self.settings = settings
        self.host = settings["PROJECT"]
        self.repo = str(home / "repository")
        self.password = str(home / "password")

    def command(self, *args, remote=False, cwd=None, check=True):
        # R2 keys are never inherited by Compose, build processes or the site.
        env = {
            k: v
            for k, v in os.environ.items()
            if k in ("PATH", "HOME", "TMPDIR", "SSL_CERT_FILE", "HTTPS_PROXY", "NO_PROXY")
        }
        repo = self.repo
        if remote:
            repo, credentials = cloud(self.settings)
            if not repo:
                raise ValueError("R2 is not configured")
            env.update(credentials)
        cmd = [
            "restic",
            "--repo",
            repo,
            "--password-file",
            self.password,
            "--cache-dir",
            str(self.home / "restic-cache"),
            *args,
        ]
        result = subprocess.run(
            cmd,
            env=env,
            cwd=cwd,
            capture_output=True,
            check=False,
            text=True,
            timeout=3600,
        )
        if check and result.returncode:
            # Never include credentials, backup contents or S3 request details in logs.
            destination = "R2" if remote else "local"
            raise RuntimeError(f"restic {args[0]} failed ({destination}, exit {result.returncode})")
        return result

    def ensure(self, remote=False):
        check = self.command("cat", "config", remote=remote, check=False)
        if check.returncode == 0:
            return
        if (
            check.returncode != 10
            and "does not exist" not in check.stderr.lower()
            and (remote or Path(self.repo).exists())
        ):
            raise RuntimeError("Cannot access backup repository, check credentials and connectivity")
        opts = self.source() + ["--copy-chunker-params"] if remote else []
        self.command("init", *opts, remote=remote)

    def source(self):
        return ["--from-repo", self.repo, "--from-password-file", self.password]

    def snapshots(self, remote=False):
        data = self.command(
            "snapshots", "--host", self.host, "--tag", "gentian", "--json", remote=remote
        ).stdout
        return sorted(json.loads(data), key=lambda s: s["time"])

    def backup(self, stage, release, kind):
        files = ["data.tar", "image.tar", "site.env"]
        manifest = {"release": release, "files": {n: checksum(stage / n) for n in files}}
        (stage / "manifest.json").write_text(json.dumps(manifest))
        self.ensure()
        result = self.command(
            "backup",
            "--json",
            "--host",
            self.host,
            "--tag",
            "gentian",
            "--tag",
            kind,
            "manifest.json",
            *files,
            cwd=stage,
        )
        summaries = [json.loads(line) for line in result.stdout.splitlines()]
        ident = next(s["snapshot_id"] for s in summaries if s.get("message_type") == "summary")
        # Read back the actual stored bytes before authorizing any upgrade.
        restored = stage / "check"
        self.restore(ident, restored)
        print(f"Verified {kind} snapshot {ident}", flush=True)
        return ident

    def restore(self, ident, target, remote=False):
        if ident != "latest" and not re.fullmatch("[a-f0-9]{8,64}", ident):
            raise ValueError("Expected a restic snapshot ID or latest")
        self.command(
            "restore",
            ident,
            "--target",
            str(target),
            "--verify",
            "--host",
            self.host,
            "--tag",
            "gentian",
            remote=remote,
        )
        data = json.loads((target / "manifest.json").read_text())
        for name in ("data.tar", "image.tar", "site.env"):
            if checksum(target / name) != data["files"][name]:
                raise RuntimeError("Backup checksum mismatch")
        return data["release"]

    def sync_and_prune(self):
        remote, _ = cloud(self.settings)
        if remote:
            self.ensure(remote=True)
            self.command("copy", *self.source(), "--host", self.host, "--tag", "gentian", remote=True)
            local = self.snapshots()
            copied = self.snapshots(remote=True)
            if local and not any(
                s.get("original") == local[-1]["id"]
                or (s["time"] == local[-1]["time"] and s["tree"] == local[-1]["tree"])
                for s in copied
            ):
                raise RuntimeError("Latest snapshot not confirmed in R2")
            print("R2 copy verified", flush=True)
        # A network failure above must not expire any local recovery points.
        for destination in [True, False] if remote else [False]:
            self.command(
                "forget",
                "--host",
                self.host,
                "--tag",
                "gentian",
                "--group-by",
                "host",
                "--keep-last",
                "5",
                "--keep-daily",
                "7",
                "--keep-weekly",
                "4",
                "--keep-monthly",
                "6",
                remote=destination,
            )
        marker = self.home / "last-check"
        if not marker.exists() or marker.stat().st_mtime < time.time() - 7 * 86400:
            for destination in [True, False] if remote else [False]:
                self.command("check", remote=destination)
                self.command("prune", remote=destination)
            marker.touch()
