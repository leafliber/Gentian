#!/usr/bin/env python3
"""Single-service release manager. Runs on the Docker host, never in the site."""

import argparse
import fcntl
import json
import os
import re
import secrets
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from urllib.parse import urlsplit

import handoff
from vault import Vault

ROOT = Path(__file__).resolve().parents[1]
HOME = Path(os.environ.get("GENTIAN_HOME", ROOT / ".gentian")).resolve()
VERSION = re.compile(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")
BIN = "/app/gentian"


def run(*args, capture=False, **kwargs):
    output = subprocess.PIPE if capture else kwargs.pop("stdout", None)
    result = subprocess.run(
        list(map(str, args)),
        check=True,
        stdout=output,
        cwd=ROOT,
        timeout=kwargs.pop("timeout", 600),
        **kwargs,
    )
    if capture:
        return result.stdout.decode().strip()


def save(path, data):
    temp = path.with_suffix(".new")
    with temp.open("w") as f:
        json.dump(data, f)
        f.flush()
        os.fsync(f.fileno())
    temp.replace(path)
    fd = os.open(path.parent, os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def read(path, default=None):
    return json.loads(path.read_text()) if path.exists() else default


def setup(home, shared=False):
    templates = ROOT / "deploy"
    if shared:
        templates /= "shared"
        if (home / "password").exists() or (home / "repository").exists():
            raise ValueError("Cannot convert a standalone installation in place")
    for name in ["ops.env", "site.env"]:
        if not (home / name).exists():
            shutil.copyfile(templates / (name + ".example"), home / name)
    if shared != ("PROFILE=shared" in (home / "ops.env").read_text().splitlines()):
        raise ValueError("Deployment profile does not match the existing configuration")
    if shared:
        print(f"Private configuration: {home}. Backups are managed externally.")
        return
    password = home / "password"
    if not password.exists():
        if (home / "repository").exists() or (home / "current.json").exists():
            raise RuntimeError("Restore the original restic password before continuing")
        password.write_text(secrets.token_urlsafe(48) + "\n")
    print(f"Private configuration: {home}. Store the password file separately before deploying.")


def module_proxy_args(value):
    """Keep the Go toolchain defaults unless the deployment selects a mirror."""
    if not value:
        return []
    # Build arguments may appear in logs and image provenance. Never pass
    # credentials or the rest of the host configuration through to Docker.
    sources = re.split(r"[,|]", value)
    for i, source in enumerate(sources):
        if source == "direct" and i == len(sources) - 1:
            continue
        try:
            url = urlsplit(source)
            if (
                source.startswith("https://")
                and url.hostname
                and url.port != 0
                and not re.search(r"[\s@?#\\]", source)
            ):
                continue
        except ValueError:
            pass
        raise ValueError("GOPROXY requires HTTPS mirrors without credentials or query strings")
    return ["--build-arg", "GOPROXY=" + value]


def config(home):
    result = {}
    for line in (home / "ops.env").read_text().splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        key, sep, val = line.partition("=")
        if not sep or not re.fullmatch("[A-Z_0-9]+", key):
            raise ValueError("Invalid KEY=value in ops.env")
        result[key] = val.strip()
    if not re.fullmatch("[a-z0-9][a-z0-9_-]{0,38}", result["PROJECT"]):
        raise ValueError("Invalid PROJECT")
    for flag in ["AUTO_UPDATE", "REQUIRE_SIGNED_TAGS"]:
        if result[flag] not in ("true", "false"):
            raise ValueError("Expected true or false for " + flag)
    profile = result.get("PROFILE", "standalone")
    if profile not in ("standalone", "shared"):
        raise ValueError("Invalid deployment profile")
    required = ["ops.env", "site.env"]
    if profile == "standalone":
        required.append("password")
    elif any(k.startswith("R2_") and v for k, v in result.items()):
        raise ValueError("Only the external backup service should be configured with R2 credentials")
    for name in required:
        f = home / name
        if f.is_symlink() or f.stat().st_mode & 0o077 or f.stat().st_size == 0:
            raise ValueError(f"{name} must be private and non-empty")
    return result


def stable_tags(listing):
    result = []
    for line in listing.splitlines():
        oid, ref = line.split()
        tag = ref.removeprefix("refs/tags/")
        match = VERSION.fullmatch(tag)
        if match and re.fullmatch("[a-f0-9]{40,64}", oid):
            result.append((tuple(map(int, match.groups())), tag, oid))
    return sorted(result)


def valid_release(project, release):
    rid = release["id"]
    bind = release.get("storage") == "bind"
    return (
        re.fullmatch("[a-f0-9]{16}", rid)
        and release.get("storage", "volume") in ("bind", "volume")
        and release["volume"] == (f"data/{rid}" if bind else f"{project}-data-{rid}")
        and release["image"] == f"{project}:release-{rid}"
        and re.fullmatch("sha256:[a-f0-9]{64}", release["digest"])
        and re.fullmatch("[a-f0-9]{40,64}", release["commit"])
    )


class Manager:
    def __init__(self, home):
        self.home = home
        self.settings = config(home)
        self.project = self.settings["PROJECT"]
        self.shared = self.settings.get("PROFILE") == "shared"
        self.vault = handoff.Handoff(home.parent) if self.shared else Vault(home, self.settings)
        self.current = home / "current.json"
        self.journal = home / "transaction.json"
        self.failure = home / "failed.json"
        self.pending = home / "sync-pending"
        self.last = home / "last-backup"
        self.work = home / "work"
        self.releases = home / "releases"
        self.releases.mkdir(exist_ok=True)
        self.live = read(self.current)
        if self.live and not self.valid(self.live):
            raise ValueError("Inconsistent project or state, refusing to deploy")

    def valid(self, release):
        return valid_release(self.project, release) and (
            (release.get("storage") == "bind") == self.shared
        )

    def envfile(self, release):
        return self.releases / (release["id"] + ".env")

    def directory(self, release):
        if not self.shared or not self.valid(release):
            raise ValueError("Invalid bind mount")
        return self.home.parent / release["volume"]

    def check_storage(self, release):
        if self.shared:
            path = self.directory(release)
            owner = self.envfile(release).with_suffix(".bind")
            if (
                path.resolve() != path
                or not path.is_dir()
                or read(owner) != {"id": release["id"], "inode": path.stat().st_ino}
            ):
                raise RuntimeError("Missing or unexpected Gentian data directory")
        else:
            run("docker", "volume", "inspect", release["volume"], stdout=subprocess.DEVNULL)

    def create_storage(self, release):
        if self.shared:
            path = self.directory(release)
            handoff.private_dir(path.parent)
            path.mkdir(mode=0o700)
            if os.geteuid() == 0:
                os.chown(path, 10001, 10001)
            save(
                self.envfile(release).with_suffix(".bind"),
                {
                    "id": release["id"],
                    "inode": path.stat().st_ino,
                },
            )
        else:
            run(
                "docker",
                "volume",
                "create",
                "--label",
                "gentian.release=" + release["id"],
                release["volume"],
                stdout=subprocess.DEVNULL,
            )

    def compose(self, release, *args, **options):
        # Keep the previous release's exact configuration available for rollback.
        env = {
            k: v
            for k, v in os.environ.items()
            if k in ("PATH", "HOME", "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "SSH_AUTH_SOCK")
        }
        env.update(
            GENTIAN_IMAGE=release["image"],
            GENTIAN_VOLUME=release["volume"],
            GENTIAN_RELEASE=release["id"],
        )
        overlay = "deploy/managed.yaml"
        if self.shared:
            overlay = "deploy/shared/compose.yaml"
            env["GENTIAN_DATA"] = str(self.directory(release))
        return run(
            "docker",
            "compose",
            "--project-name",
            self.project,
            "--env-file",
            self.envfile(release),
            "-f",
            "compose.yaml",
            "-f",
            overlay,
            *args,
            env=env,
            **options,
        )

    def offline(self, release, command, **options):
        mount = "type=volume,src=" + release["volume"]
        if self.shared:
            self.check_storage(release)
            mount = "type=bind,src=" + str(self.directory(release))
        return run(
            "docker",
            "run",
            "--rm",
            "-i",
            "--network",
            "none",
            "--read-only",
            "--cap-drop",
            "ALL",
            "--security-opt",
            "no-new-privileges",
            "--env",
            "GENTIAN_RELEASE=" + release["id"],
            "--mount",
            mount + ",dst=/data",
            release["image"],
            command,
            **options,
        )

    def execute(self, release, command, **options):
        return self.compose(release, "exec", "-T", "gentian", BIN, command, **options)

    def check_image(self, release):
        image = run("docker", "image", "inspect", "-f", "{{.Id}}", release["image"], capture=True)
        if image != release["digest"]:
            raise RuntimeError("Image no longer matches the recorded release")

    def check_live(self):
        if not self.live:
            raise ValueError("Deploy the first version first")
        self.check_image(self.live)
        return self.check_running(self.live)

    def check_running(self, release):
        cid = self.compose(release, "ps", "-q", "gentian", capture=True)
        if not cid:
            raise RuntimeError("Managed instance is not running")
        actual = run("docker", "inspect", "-f", "{{.Image}} {{json .Mounts}}", cid, capture=True)
        digest, raw = actual.split(" ", 1)
        mounts = json.loads(raw)
        if self.shared:
            self.check_storage(release)
            handoff.check_bind(mounts, self.directory(release))
        elif not any(
            m["Destination"] == "/data" and m.get("Name") == release["volume"] for m in mounts
        ):
            raise RuntimeError("Unexpected running volume, refusing to switch")
        if digest != release["digest"]:
            raise RuntimeError("Unexpected running image or volume, refusing to switch")
        return cid

    def start(self, release):
        self.check_image(release)
        self.check_storage(release)
        self.compose(
            release,
            "up",
            "-d",
            "--no-build",
            "--pull",
            "never",
            "--wait",
            "--wait-timeout",
            "90",
            "gentian",
            timeout=210,
        )
        self.check_running(release)
        self.execute(release, "probe", timeout=65)

    def capture(self, stage, kind, destination=None):
        cid = self.check_live()
        self.vault.ensure()
        shutil.copyfile(self.envfile(self.live), stage / "site.env")
        run("docker", "image", "save", "--output", stage / "image.tar", self.live["image"])
        if kind == "pre-update":
            self.compose(self.live, "stop", "--timeout", "90", "gentian")
        with (stage / "data.tar").open("wb") as out:
            if kind == "pre-update":
                self.offline(self.live, "snapshot", stdout=out)
            else:
                self.execute(self.live, "snapshot", stdout=out)
        if self.shared:
            ident = self.vault.backup(stage, self.live, kind, destination)
            if kind == "stage":
                # Match the two inventory records in the external backup service.
                run("docker", "inspect", "-f", "{{.Name}} {{.Config.Image}} {{.Image}}", cid)
                run(
                    "docker",
                    "image",
                    "inspect",
                    "-f",
                    "{{.Id}} {{json .RepoDigests}}",
                    self.live["digest"],
                )
            else:
                print("Verified local recovery point:", ident)
        else:
            ident = self.vault.backup(stage, self.live, kind)
            self.pending.touch()
        save(self.last, {"id": ident, "time": int(time.time()), "release": self.live["id"]})
        return ident

    def backup(self, kind, destination=None):
        with tempfile.TemporaryDirectory(dir=self.work) as stage:
            self.capture(Path(stage), kind, destination)

    def sync(self):
        if self.shared:
            raise ValueError("Synchronization belongs to the external backup service")
        self.pending.touch()
        self.vault.sync_and_prune()
        (self.home / "last-sync").touch()
        self.pending.unlink(missing_ok=True)

    def build(self, commit, tag):
        proxy_args = module_proxy_args(self.settings.get("GOPROXY"))
        release = self.allocate(commit, tag)
        print(f"Building {tag} {commit[:12]} from committed files", flush=True)
        with tempfile.TemporaryFile(dir=self.work) as source:
            run("git", "archive", commit, "Dockerfile", ".dockerignore", "server", "web", stdout=source)
            source.seek(0)
            run(
                "docker",
                "build",
                "--build-arg",
                "GENTIAN_VERSION=" + tag + "-" + commit[:12],
                *proxy_args,
                "--tag",
                release["image"],
                "-",
                stdin=source,
                timeout=3600,
            )
        release["digest"] = run(
            "docker", "image", "inspect", "-f", "{{.Id}}", release["image"], capture=True
        )
        return release

    def allocate(self, commit, tag):
        rid = secrets.token_hex(8)
        release = {
            "version": tag,
            "commit": commit,
            "id": rid,
            "image": f"{self.project}:release-{rid}",
            "volume": f"{self.project}-data-{rid}",
        }
        if self.shared:
            release.update(storage="bind", volume="data/" + rid)
        return release

    def discard(self, release):
        if not release or not self.valid(release):
            return
        if self.live and release["id"] == self.live["id"]:
            raise RuntimeError("Refusing to remove active volume")
        # Retire only a volume created by this manager and only after activation.
        if self.shared:
            marker = self.envfile(release).with_suffix(".bind")
            if marker.exists():
                self.check_storage(release)
                path = self.directory(release)
                if run("docker", "ps", "-q", "--filter", "volume=" + str(path), capture=True):
                    raise RuntimeError("Retired bind mount is still in use")
                shutil.rmtree(path)
                marker.unlink()
        else:
            names = run(
                "docker",
                "volume",
                "ls",
                "-q",
                "--filter",
                "label=gentian.release=" + release["id"],
                capture=True,
            ).splitlines()
            if release["volume"] in names:
                run("docker", "volume", "rm", release["volume"])
        run("docker", "image", "rm", release["image"], stdout=subprocess.DEVNULL)
        self.envfile(release).unlink(missing_ok=True)

    def recover(self):
        txn = read(self.journal)
        if not txn:
            return
        candidate = txn["candidate"]
        if not self.valid(candidate):
            raise RuntimeError("Invalid transaction record")
        committed = self.live == candidate
        if not committed and txn.get("activating"):
            # The host may have lost power just after the container accepted
            # activation. The volume marker is authoritative at this boundary.
            self.check_storage(candidate)
            status = self.offline(candidate, "activation", capture=True)
            if status not in {"active", "waiting"}:
                raise RuntimeError("Cannot determine release activation, both copies retained")
            committed = status == "active"
        if committed:
            self.start(candidate)
            save(self.current, candidate)
            self.live = candidate
            self.finish(txn)
            return
        print("Rolling back uncommitted release", flush=True)
        if self.live:
            self.start(self.live)
        else:
            self.compose(candidate, "rm", "--stop", "--force", "gentian")
        if txn.get("testing", True):
            save(self.failure, {"commit": candidate["commit"], "time": int(time.time())})
        self.journal.unlink()
        self.discard(candidate)

    def finish(self, txn):
        previous = self.home / "previous.json"
        expired = read(previous)
        save(previous, txn["old"])
        if txn.get("restore"):
            # Carry a recovered deployment configuration into the next update.
            temp = self.home / "site.env.restore"
            shutil.copyfile(self.envfile(self.live), temp)
            temp.replace(self.home / "site.env")
            if txn["old"] and txn["old"]["commit"] != self.live["commit"]:
                save(self.failure, {"commit": txn["old"]["commit"], "time": int(time.time())})
        else:
            self.failure.unlink(missing_ok=True)
        self.journal.unlink()
        if expired and expired != txn["old"]:
            self.discard(expired)
        print("Active:", self.live["version"], self.live["commit"][:12], flush=True)

    def switch(self, candidate, restored=None):
        if not self.valid(candidate):
            raise ValueError("Invalid candidate")
        if self.live:
            self.check_live()
        else:
            existing = run(
                "docker",
                "ps",
                "-aq",
                "--filter",
                "label=com.docker.compose.project=" + self.project,
                capture=True,
            )
            if existing:
                raise RuntimeError("Existing Compose project without matching state")
        source = restored / "site.env" if restored else self.home / "site.env"
        shutil.copyfile(source, self.envfile(candidate))
        if self.shared:
            # Fail closed before stopping the previous release on a missing
            # Caddy network or a Compose implementation ignoring !reset.
            cfg = json.loads(self.compose(candidate, "config", "--format", "json", capture=True))
            service = cfg["services"]["gentian"]
            if service.get("ports"):
                raise ValueError("Shared deployments must not publish a host port")
            run(
                "docker",
                "network",
                "inspect",
                cfg["networks"]["proxy_gentian"]["name"],
                stdout=subprocess.DEVNULL,
            )
        else:
            self.compose(candidate, "config", "--quiet")
        txn = {
            "candidate": candidate,
            "old": self.live,
            "restore": restored is not None,
            "testing": False,
        }
        save(self.journal, txn)
        try:
            self.create_storage(candidate)
            with tempfile.TemporaryDirectory(dir=self.work) as temp:
                if self.live:
                    self.capture(Path(temp), "pre-update")
                data = restored or (Path(temp) if self.live else None)
                txn["testing"] = True
                save(self.journal, txn)
                if data:
                    with (data / "data.tar").open("rb") as stream:
                        self.offline(candidate, "restore", stdin=stream)
            # Startup runs all migrations and checks. Until activation only
            # container-local read probes are admitted and no jobs are running.
            self.start(candidate)
            time.sleep(2)
            self.execute(candidate, "probe", timeout=65)
            txn["activating"] = True
            save(self.journal, txn)
            self.execute(candidate, "activate")
        except BaseException:
            self.recover()
            raise
        save(self.current, candidate)
        self.live = candidate
        self.finish(txn)

    def deploy(self, ref="HEAD", tag=None):
        self.vault.ensure()
        commit = run("git", "rev-parse", "--verify", ref + "^{commit}", capture=True)
        if not tag and self.live:
            # deploy is explicit, but a stale host checkout must never undo
            # releases fetched by the timer. Use restore for downgrades.
            run("git", "merge-base", "--is-ancestor", self.live["commit"], commit)
        if not tag:
            tags = run("git", "tag", "--points-at", commit, capture=True).splitlines()
            versions = [t for t in tags if VERSION.fullmatch(t)]
            tag = max(versions, key=lambda t: tuple(map(int, t[1:].split("."))), default="local")
        self.switch(self.build(commit, tag))

    def apply(self):
        """Apply new settings to the running image even if HEAD is older."""
        self.check_live()
        candidate = self.allocate(self.live["commit"], self.live["version"])
        run("docker", "image", "tag", self.live["image"], candidate["image"])
        candidate["digest"] = self.live["digest"]
        self.switch(candidate)

    def update(self):
        if not self.live:
            raise ValueError("Run deploy once before enabling updates")
        tags = stable_tags(
            run(
                "git",
                "ls-remote",
                "--refs",
                "--tags",
                "origin",
                "refs/tags/v*",
                capture=True,
                timeout=90,
            )
        )
        if not tags:
            return
        number, tag, oid = tags[-1]
        active = VERSION.fullmatch(self.live["version"])
        if active and number <= tuple(map(int, active.groups())):
            return
        run("git", "fetch", "--no-tags", "origin", "refs/tags/" + tag, timeout=180)
        if run("git", "rev-parse", "FETCH_HEAD", capture=True) != oid:
            raise RuntimeError("Tag changed while being fetched")
        if self.settings["REQUIRE_SIGNED_TAGS"] == "true":
            run("git", "verify-tag", oid)
        commit = run("git", "rev-parse", oid + "^{commit}", capture=True)
        if commit == self.live["commit"]:
            return
        if read(self.failure, {}).get("commit") == commit:
            print("Skipping previously failed release", tag)
            return
        run("git", "merge-base", "--is-ancestor", self.live["commit"], commit)
        self.deploy(commit, tag)

    def restore(self, ident, remote):
        with tempfile.TemporaryDirectory(dir=self.work) as stage:
            stage = Path(stage)
            old = self.vault.restore(ident, stage, remote)
            if not self.valid(old):
                raise ValueError("Archive does not belong to this project")
            run("docker", "image", "load", "--input", stage / "image.tar")
            self.check_image(old)
            candidate = self.allocate(old["commit"], old["version"])
            run("docker", "image", "tag", old["image"], candidate["image"])
            candidate["digest"] = old["digest"]
            self.switch(candidate, restored=stage)

    def maintain(self):
        try:
            if self.settings["AUTO_UPDATE"] == "true":
                self.update()
        finally:
            if not self.shared and self.live and not self.journal.exists():
                last = read(self.last, {})
                if last.get("release") != self.live["id"] or time.time() - last.get("time", 0) >= 86400:
                    self.backup("daily")
                last_sync = self.home / "last-sync"
                if (
                    self.pending.exists()
                    or not last_sync.exists()
                    or (self.home / "ops.env").stat().st_mtime > last_sync.stat().st_mtime
                ):
                    self.sync()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "command",
        choices=[
            "setup",
            "deploy",
            "apply",
            "update",
            "maintain",
            "backup",
            "stage",
            "restore",
            "snapshots",
            "sync",
            "status",
            "admin-token",
        ],
    )
    parser.add_argument("snapshot", nargs="?")
    parser.add_argument("--remote", action="store_true")
    parser.add_argument(
        "--shared", action="store_true", help="use an existing Caddy proxy and external backup service"
    )
    args = parser.parse_args()
    if (args.command in ("restore", "stage")) != bool(args.snapshot):
        parser.error("restore requires a recovery point, stage requires $STAGE/opt/gentian")
    if args.shared and args.command != "setup":
        parser.error("--shared is only for setup")
    if args.remote and args.command not in ("snapshots", "restore"):
        parser.error("--remote applies to snapshots or restore")
    os.umask(0o077)
    os.environ["GIT_TERMINAL_PROMPT"] = "0"
    HOME.mkdir(mode=0o700, parents=True, exist_ok=True)
    if HOME.stat().st_mode & 0o077:
        raise ValueError("GENTIAN_HOME must be private (0700)")
    with (HOME / "lock").open("a") as lock:
        # The central backup owns an outer timeout. Wait out a concurrent
        # deployment instead of losing the daily backup for every service.
        flags = 0 if args.command in ("stage", "maintain") else fcntl.LOCK_NB
        fcntl.flock(lock, fcntl.LOCK_EX | flags)
        if args.command == "setup":
            setup(HOME, args.shared)
            return
        m = Manager(HOME)
        if args.command == "stage" and (not m.shared or HOME != ROOT / ".gentian"):
            parser.error("stage requires a shared installation under the project root")
        if m.shared and (args.command == "sync" or args.remote):
            parser.error("use the external Restic service for remote operations")
        if args.command == "status":
            print(
                json.dumps(
                    {
                        "current": m.live,
                        "profile": m.settings.get("PROFILE", "standalone"),
                        "previous": read(HOME / "previous.json"),
                        "backup": read(m.last),
                        "syncPending": None if m.shared else m.pending.exists(),
                        "failed": read(m.failure),
                        "inProgress": m.journal.exists(),
                    },
                    indent=2,
                )
            )
            if m.live:
                m.compose(m.live, "ps")
            return
        if args.command == "snapshots":
            for s in m.vault.snapshots(args.remote):
                print(s["short_id"], s["time"], ",".join(s.get("tags", [])))
            return
        if args.command == "admin-token":
            m.check_live()
            m.execute(m.live, "admin-token")
            return
        # Remove any private staging files left by a killed process.
        if m.work.exists():
            shutil.rmtree(m.work)
        m.work.mkdir()
        if args.command == "stage":
            if m.journal.exists():
                raise RuntimeError("Interrupted release, run maintain before taking a snapshot")
            m.backup("stage", Path(args.snapshot))
            return
        m.recover()
        if args.command == "maintain":
            m.maintain()
            return
        if args.command == "backup":
            m.backup("manual")
        elif args.command == "restore":
            m.restore(args.snapshot, args.remote)
        elif args.command == "deploy":
            m.deploy()
        elif args.command == "apply":
            m.apply()
        elif args.command == "update":
            m.update()
        if (
            args.command in ("deploy", "restore", "update", "apply")
            and not m.shared
            and m.live
            and read(m.last, {}).get("release") != m.live["id"]
        ):
            m.backup("daily")
        if not m.shared and (m.pending.exists() or args.command == "sync"):
            m.sync()


if __name__ == "__main__":
    try:
        main()
    except BlockingIOError:
        sys.exit("Another maintenance task holds the lock")
    except (ValueError, KeyError, OSError, RuntimeError, subprocess.SubprocessError) as error:
        sys.exit(f"Maintenance failed: {error}")
