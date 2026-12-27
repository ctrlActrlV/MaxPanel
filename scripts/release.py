"""Build the static binaries, an offline installer and GitHub release assets."""
import gzip
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tarfile
import zipfile

version = os.environ.get("VERSION", "v0.5.1")
repo = os.environ.get("GITHUB_REPOSITORY", "")
if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", version):
    raise SystemExit("Use a version like v0.3.3")
if repo and not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*", repo):
    raise SystemExit("Invalid GitHub repository")
out = Path("dist")
out.mkdir(exist_ok=True)
bundle = f"maxpanel-{version}"
assets = []


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def add_zip(z, name, data, mode=0o644):
    entry = zipfile.ZipInfo(name)
    entry.external_attr = (0o100000 | mode) << 16
    z.writestr(entry, data, compress_type=zipfile.ZIP_DEFLATED)


def script(name, source):
    path = out / name
    path.write_text(source, encoding="utf8", newline="\n")
    path.chmod(0o755)
    return path


def read(path):
    return Path(path).read_text(encoding="utf8").strip()


template = read("scripts/install.sh")
helper = read("scripts/maxpanel-ctl.sh").replace("@UNINSTALL@", read("scripts/uninstall.sh"))
template = template.replace("@UNIT@", read("deploy/maxpanel.service")).replace("@HELPER@", helper)
template = template.replace("@VERSION@", version).replace("@REPO@", repo)
for arch in ("amd64", "arm64", "armv7", "armv6"):
    target = out / ("maxpanel-linux-" + arch)
    env = dict(os.environ, GOOS="linux", CGO_ENABLED="0", GOARCH=arch)
    if arch.startswith("armv"):
        env.update(GOARCH="arm", GOARM=arch[-1])
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags",
                    f"-s -w -X main.Version={version}", "-o", str(target),
                    "./cmd/maxpanel"], env=env, check=True)
    assets.append(target)
    template = template.replace(f"@{arch}@", digest(target))

offline = script("offline.sh", template.replace("@SOURCE@", "local") + "\n")
web = script("install.sh", template.replace("@SOURCE@", "github" if repo else "local") + "\n")
for installer in (web, offline):
    subprocess.run(["bash", "-n", installer], check=True)

# Read the archive from this file only after the shell has parsed the whole launcher.
header = """#!/usr/bin/env bash
set -euo pipefail
extract_panel() {
  umask 077
  dir=$(mktemp -d)
  trap 'rm -rf -- "$dir"' EXIT
  tail -n +@START@ "$0" | tar -xz --no-same-owner -C "$dir"
  bash "$dir/install.sh"
}
extract_panel
exit 0
"""
run = script(bundle + ".run", header.replace("@START@", str(header.count("\n") + 1)))
# Keep worktree mtimes, build accounts and local paths out of the archives.
payload = [(p, p.name) for p in assets] + [(offline, "install.sh")]
with run.open("ab") as f, gzip.GzipFile(filename="", fileobj=f, mode="wb", mtime=0, compresslevel=6) as gz:
    with tarfile.open(fileobj=gz, mode="w") as archive:
        for path, name in payload:
            info = tarfile.TarInfo(name)
            info.mode = 0o755
            info.size = path.stat().st_size
            with path.open("rb") as source:
                archive.addfile(info, source)
package = out / (bundle + ".zip")
with zipfile.ZipFile(package, "w") as z:
    for path, name in payload:
        add_zip(z, name, path.read_bytes(), 0o755)
    for doc in ("LICENSE", "INSTALL.md", "HOSTING.md", "SECURITY.md"):
        add_zip(z, doc, Path(doc).read_bytes())
    add_zip(z, "SHA256SUMS.txt", "".join(f"{digest(p)}  {name}\n" for p, name in payload))
assets.extend([web, run, package])
(out / "SHA256SUMS.txt").write_text("".join(f"{digest(p)}  {p.name}\n" for p in assets))
if repo:
    subprocess.run(["bash", "scripts/install-command.sh", repo, version, str(web)], check=True)
print(f"Built {package} and {run}")
