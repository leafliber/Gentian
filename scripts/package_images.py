"""Build the GitHub Release assets in CI. Do not run on deployment hosts."""

import argparse
import gzip
import shutil
import tempfile
from pathlib import Path

import images
from gentian import VERSION, run
from vault import checksum


def package(tag, output, native):
    if not VERSION.fullmatch(tag):
        raise ValueError("Expected vX.Y.Z")
    commit = run("git", "rev-parse", "--verify", f"refs/tags/{tag}^{{commit}}", capture=True)
    if commit != run("git", "rev-parse", "HEAD", capture=True):
        raise ValueError("Tag does not point at the checked-out commit")
    directory = output.resolve() / tag
    directory.mkdir(parents=True)
    sums = []
    platforms = [images.platform_arch(run)] if native else ["amd64", "arm64"]
    with tempfile.TemporaryDirectory() as temp:
        source = Path(temp) / "source.tar"
        with source.open("wb") as out:
            run("git", "archive", commit, "Dockerfile", ".dockerignore", "server", "web", stdout=out)
        for arch in platforms:
            raw = Path(temp) / (arch + ".tar")
            name = images.asset_name(tag, arch)
            archive = directory / name
            with source.open("rb") as context:
                run(
                    "docker", "buildx", "build", "--platform", "linux/" + arch,
                    "--provenance=false",
                    "--build-arg", f"GENTIAN_VERSION={tag}-{commit[:12]}",
                    "--label", f"org.opencontainers.image.version={tag}",
                    "--label", f"org.opencontainers.image.revision={commit}",
                    "--output", f"type=docker,dest={raw}", "-", stdin=context, timeout=3600,
                )
            with raw.open("rb") as src, gzip.GzipFile(str(archive), "wb", mtime=0) as dest:
                shutil.copyfileobj(src, dest)
            images.verify_archive(archive, tag, commit, arch)
            sums.append(f"{checksum(archive)}  {name}\n")
    (directory / "SHA256SUMS").write_text("".join(sums))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("tag")
    parser.add_argument("output", type=Path)
    parser.add_argument("--native", action="store_true", help="only for isolated upgrade rehearsals")
    args = parser.parse_args()
    package(args.tag, args.output, args.native)
