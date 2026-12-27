"""The external backup service owns scheduling, encryption, off-site retention and the restore path.

Export only the running release. Never copy the checkout, the inactive database
or the live WAL into the shared backup tree.
"""

import json
import os
import shutil
import sqlite3
import tarfile
import tempfile
import time
from pathlib import Path

from vault import checksum

FILES = ("data.tar", "image.tar", "site.env")
MANIFEST = "manifest.json"
LOCAL = ("pre-update", "manual")


def private_dir(path):
    if not path.is_absolute() or path.resolve() != path:
        raise ValueError("Expected a real absolute directory without symlinks")
    path.mkdir(mode=0o700, exist_ok=True)
    st = path.stat()
    if not path.is_dir() or st.st_uid != os.geteuid() or st.st_mode & 0o077:
        raise ValueError(f"Expected a private directory owned by the deployment account: {path}")


def check_bind(mounts, expected):
    disks = [m for m in mounts if m["Type"] != "tmpfs"]
    if len(disks) == 1:
        mount = disks[0]
        if (
            mount["Type"] == "bind"
            and mount["Destination"] == "/data"
            and mount["Source"] == str(expected)
            and mount["RW"]
        ):
            return
    raise RuntimeError("Unexpected or uncovered Gentian mount, refusing to snapshot or switch")


def check_data(path):
    # The same integrity check is performed on a restored archive before an
    # active deployment can be paused. No archive-supplied paths are extracted.
    try:
        with tarfile.open(path, "r:") as archive, tempfile.TemporaryDirectory(dir=path.parent) as tmp:
            entries = {}
            for member in archive:
                if not member.isfile() or member.name in entries or ".complete" in entries:
                    raise ValueError("Unexpected file in Gentian snapshot")
                entries[member.name] = member
            for name in ("db/gentian.sqlite", "secrets/master-key", "secrets/vapid"):
                if name not in entries or entries[name].size < 1:
                    raise ValueError(f"Missing snapshot file {name}")
            if ".complete" not in entries or entries[".complete"].size:
                raise ValueError("Incomplete Gentian snapshot")
            db = Path(tmp) / "gentian.sqlite"
            with archive.extractfile(entries["db/gentian.sqlite"]) as src, db.open("xb") as dest:
                shutil.copyfileobj(src, dest)
            conn = sqlite3.connect(db.as_uri() + "?mode=ro&immutable=1", uri=True)
            try:
                if (
                    conn.execute("PRAGMA quick_check").fetchall() != [("ok",)]
                    or conn.execute("PRAGMA foreign_key_check").fetchone()
                    or not conn.execute("PRAGMA user_version").fetchone()[0]
                ):
                    raise ValueError("SQLite snapshot verification failed")
            finally:
                conn.close()
    except (tarfile.TarError, sqlite3.Error) as error:
        raise ValueError("Unreadable Gentian snapshot") from error


def check_files(path):
    if path.resolve() != path or not path.is_dir():
        raise ValueError("Use the absolute path of a restored Gentian directory")
    names = set()
    for f in path.iterdir():
        if f.is_symlink() or not f.is_file() or f.name not in (*FILES, MANIFEST, ".partial"):
            raise ValueError(f"Unexpected file in Gentian snapshot directory: {f.name}")
        names.add(f.name)
    return names


def verified(path):
    if check_files(path) != {*FILES, MANIFEST}:
        raise ValueError("Incomplete snapshot directory")
    manifest = json.loads((path / MANIFEST).read_text())
    if manifest.get("format") != 1 or manifest.get("files") != {
        name: checksum(path / name) for name in FILES
    }:
        raise ValueError("Gentian snapshot checksum mismatch")
    return manifest


class Handoff:
    def __init__(self, root):
        self.root = root / "backups"

    def ensure(self):
        private_dir(self.root)

    def backup(self, stage, release, kind, destination=None):
        if destination is None:
            if kind not in LOCAL:
                raise ValueError("Daily backups are managed by the external backup service")
            destination = self.root / kind
        elif kind != "stage" or destination.parts[-2:] != ("opt", "gentian"):
            raise ValueError("Expected the staging destination $STAGE/opt/gentian")
        private_dir(destination)
        check_files(destination)
        check_data(stage / "data.tar")
        manifest = {
            "format": 1,
            "release": release,
            "kind": kind,
            "time": int(time.time()),
            "files": {name: checksum(stage / name) for name in FILES},
        }
        (stage / MANIFEST).write_text(json.dumps(manifest))
        # Publish the manifest last, under both the deployment and caller's
        # backup lock. A failed run cannot mark the shared snapshot COMPLETE.
        partial = destination / ".partial"
        partial.unlink(missing_ok=True)
        for name in (*FILES, MANIFEST):
            with (stage / name).open("rb") as src, partial.open("xb") as dest:
                os.fchmod(dest.fileno(), 0o600)
                shutil.copyfileobj(src, dest)
                dest.flush()
                os.fsync(dest.fileno())
            partial.replace(destination / name)
        fd = os.open(destination, os.O_RDONLY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
        if verified(destination) != manifest:
            raise ValueError("Failed to verify published snapshot")
        return kind

    def snapshots(self, remote=False):
        if remote:
            raise ValueError("List remote backups with the external Restic service")
        entries = []
        for name in LOCAL:
            path = self.root / name
            if path.exists():
                record = verified(path)
                entries.append({"short_id": name, "time": record["time"], "tags": [name]})
        return sorted(entries, key=lambda item: item["time"])

    def restore(self, ident, stage, remote=False):
        if remote:
            raise ValueError("Restore with the external Restic service first, then provide the absolute path")
        if ident == "latest":
            entries = self.snapshots()
            if not entries:
                raise ValueError("No local recovery point")
            ident = entries[-1]["short_id"]
        path = self.root / ident if ident in LOCAL else Path(ident)
        if not path.is_absolute() or check_files(path) != {*FILES, MANIFEST}:
            raise ValueError("Expected a local recovery point or an absolute backup directory")
        # Freeze the input before writing our own pre-update recovery point.
        for name in (*FILES, MANIFEST):
            shutil.copyfile(path / name, stage / name)
        manifest = verified(stage)
        check_data(stage / "data.tar")
        return manifest["release"]
