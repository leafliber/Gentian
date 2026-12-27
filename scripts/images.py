"""Fetch one untagged Docker archive from a GitHub release or an offline copy."""

import json
import os
import re
import tarfile
import tempfile
import time
from pathlib import Path
from urllib.parse import urlsplit
from urllib.request import Request, urlopen

from vault import checksum


def platform_arch(run):
    platform = run("docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}", capture=True)
    if platform not in ("linux/amd64", "linux/arm64"):
        raise ValueError(f"No Gentian release for Docker platform {platform}")
    return platform.split("/")[1]


def asset_name(tag, arch):
    return f"gentian-{tag}-linux-{arch}.tar.gz"


def github_base(remote, tag):
    match = re.fullmatch(
        r"(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)"
        r"([a-zA-Z0-9-]+/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)",
        remote,
    )
    if not match:
        raise ValueError("Set origin to a public GitHub repository or supply GENTIAN_RELEASE_DIR")
    repo = match[1].removesuffix(".git")
    return f"https://github.com/{repo}/releases/download/{tag}"


def download(base, name, directory, limit):
    target = directory / name
    if isinstance(base, Path):
        path = base / name
        if path.is_symlink() or not path.is_file():
            raise ValueError(f"Missing regular file {path}")
        source = path.open("rb")
    else:
        request = Request(f"{base}/{name}", headers={"User-Agent": "Gentian-release-manager"})
        source = urlopen(request, timeout=45)
    with source, target.open("xb") as out:
        if not isinstance(base, Path):
            url = urlsplit(source.geturl())
            if url.scheme != "https" or not (
                url.hostname == "github.com" or (url.hostname or "").endswith(".githubusercontent.com")
            ):
                raise ValueError("Unexpected GitHub release redirect")
        deadline = time.monotonic() + 300
        while chunk := source.read(256 * 1024):
            if out.tell() + len(chunk) > limit or time.monotonic() > deadline:
                raise ValueError(f"Download exceeded size or time limit for {name}")
            out.write(chunk)
    return target


def verify_archive(path, tag, commit, arch):
    """Check both image stores' manifests before Docker can import any tag."""
    try:
        with tarfile.open(path, "r:gz") as archive:
            members = {}
            size = 0
            for entry in archive:
                if entry.isdir() and entry.name in ("blobs", "blobs/sha256"):
                    continue
                size += entry.size
                if (
                    not entry.isfile()
                    or entry.name in members
                    or len(members) >= 64
                    or size > 256 * 1024 * 1024
                    or not re.fullmatch(
                        r"manifest\.json|index\.json|oci-layout|blobs/sha256/[0-9a-f]{64}", entry.name
                    )
                ):
                    raise ValueError("Unexpected Docker archive contents")
                members[entry.name] = entry

            def metadata(name):
                entry = members[name]
                if entry.size > 1024 * 1024:
                    raise ValueError("Oversized image metadata")
                with archive.extractfile(entry) as f:
                    return json.load(f)

            image, = metadata("manifest.json")
            descriptor, = metadata("index.json")["manifests"]
            if image.get("RepoTags") or any(
                key in descriptor.get("annotations", {})
                for key in ("org.opencontainers.image.ref.name", "io.containerd.image.name")
            ):
                raise ValueError("Refusing to import a tagged image")
            digest = descriptor["digest"]
            manifest = metadata("blobs/" + digest.replace(":", "/"))
            config = manifest["config"]["digest"]
            if image["Config"] != "blobs/" + config.replace(":", "/"):
                raise ValueError("Inconsistent Docker manifests")
            info = metadata(image["Config"])
            labels = info["config"]["Labels"]
            if (
                info["os"] != "linux"
                or info["architecture"] != arch
                or labels["org.opencontainers.image.revision"] != commit
                or labels["org.opencontainers.image.version"] != tag
                or info["config"]["Entrypoint"] != ["/app/gentian"]
            ):
                raise ValueError("Image does not match the requested version, commit or architecture")
            # Classic Docker identifies an image by config, containerd by manifest.
            return {config, digest}
    except (tarfile.TarError, EOFError, AttributeError, KeyError, TypeError) as exc:
        raise ValueError("Invalid Docker release archive") from exc


def install(run, work, release):
    tag, commit = release["version"], release["commit"]
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag) or not re.fullmatch("[a-f0-9]{40,64}", commit):
        raise ValueError("Release deployment requires a stable vX.Y.Z tag")
    arch = platform_arch(run)
    name = asset_name(tag, arch)
    offline = os.environ.get("GENTIAN_RELEASE_DIR")
    if offline:
        base = Path(offline).resolve() / tag
    else:
        base = github_base(run("git", "remote", "get-url", "origin", capture=True), tag)
    print(f"Fetching {name} for {commit[:12]}", flush=True)
    with tempfile.TemporaryDirectory(dir=work) as tmp:
        directory = Path(tmp)
        sums = download(base, "SHA256SUMS", directory, 8192).read_text().splitlines()
        matches = [
            line[:64] for line in sums if re.fullmatch(r"[a-f0-9]{64}  " + re.escape(name), line)
        ]
        if len(matches) != 1:
            raise ValueError(f"Expected one SHA256SUMS entry for {name}")
        archive = download(base, name, directory, 128 * 1024 * 1024)
        if checksum(archive) != matches[0]:
            raise ValueError("Release archive checksum mismatch")
        allowed = verify_archive(archive, tag, commit, arch)
        print(f"Verified SHA256, platform and revision for {tag}", flush=True)
        result = run("docker", "image", "load", "--input", archive, capture=True)
        loaded = re.fullmatch(r"Loaded image ID: (sha256:[0-9a-f]{64})", result)
        if not loaded or loaded[1] not in allowed:
            raise ValueError("Docker returned an unexpected image ID")
        run("docker", "image", "tag", loaded[1], release["image"])
        release["digest"] = loaded[1]
