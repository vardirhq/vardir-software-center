"""Create portable packages from a Linux or macOS build machine.

    python3 tools/package.py           build and archive
    python3 tools/package.py build     build into dist/stage/<platform>-<cpu>/
    python3 tools/package.py archive   archive dist/stage and write SHA256SUMS

Run the steps separately to change the staged files, such as signing the
executables, before they are archived. Set VERSION (for example 1.2.3) to stamp a release build.
Without it the executables report "dev" and do not update themselves.
"""
from pathlib import Path
import hashlib
import os
import plistlib
import re
import shutil
import subprocess
import sys
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"
STAGE = DIST / "stage"
NAME = "Vardir Software Center"
SLUG = "vardir-software-center"
VERSION = os.environ.get("VERSION", "").removeprefix("v") or "dev"
if VERSION != "dev" and not re.fullmatch(r"\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?", VERSION):
    raise SystemExit(f"VERSION must look like 1.2.3 or 1.2.3-rc.1, not {VERSION!r}")
BUNDLE_VERSION = "0.0.0" if VERSION == "dev" else VERSION.split("-")[0]
TARGETS = [(system, arch) for system in ["linux", "darwin", "windows"] for arch in ["amd64", "arm64"]]


def label(system, arch):
    return ("macos" if system == "darwin" else system) + "-" + ("x64" if arch == "amd64" else arch)


def executable(system):
    """Path of the executable inside a staged package."""
    if system == "windows":
        return Path(SLUG + ".exe")
    if system == "darwin":
        return Path(NAME + ".app", "Contents", "MacOS", SLUG)
    return Path(SLUG)


def build(system, arch):
    temp = STAGE / label(system, arch)
    shutil.rmtree(temp, ignore_errors=True)
    temp.mkdir(parents=True)
    target = temp / executable(system)
    flags = f"-s -w -X main.version={VERSION}"
    if system == "windows":
        flags += " -H=windowsgui"
    elif system == "darwin":
        contents = target.parents[1]
        target.parent.mkdir(parents=True)
        (contents / "Info.plist").write_bytes(plistlib.dumps({
            "CFBundleName": NAME, "CFBundleDisplayName": NAME,
            "CFBundleIdentifier": "no.vardir.software-center",
            "CFBundleExecutable": SLUG, "CFBundlePackageType": "APPL",
            "CFBundleVersion": BUNDLE_VERSION, "CFBundleShortVersionString": BUNDLE_VERSION,
            "LSUIElement": True,
        }))
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags", flags,
                    "-o", target, "."], check=True, cwd=ROOT,
                   env=dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0"))
    for path in (ROOT / "ui").glob("*-LICENSE.txt"):
        shutil.copyfile(path, temp / path.name)
    shutil.copyfile(ROOT / "README.md", temp / "README.md")
    print(f"built {temp.relative_to(ROOT)}", flush=True)


def archive(system, arch):
    temp = STAGE / label(system, arch)
    target = temp / executable(system)
    # Artifact transfers between workflow jobs drop file modes.
    target.chmod(0o755)
    filename = SLUG + "-" + label(system, arch)
    if system == "linux":
        dest = DIST / (filename + ".tar.gz")
        with tarfile.open(dest, "w:gz") as tar:
            for path in sorted(temp.iterdir()):
                tar.add(path, path.name)
        with tarfile.open(dest) as tar:
            assert tar.extractfile(SLUG).read(4) == b"\x7fELF"
    else:
        dest = DIST / (filename + ".zip")
        with zipfile.ZipFile(dest, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
            for path in sorted(temp.rglob("*")):
                if path.is_symlink():
                    raise SystemExit(f"unexpected symlink {path}")
                if path.is_file():
                    z.write(path, path.relative_to(temp))
        with zipfile.ZipFile(dest) as z:
            assert z.testzip() is None
            head = z.read(executable(system).as_posix())[:2]
            assert head == (b"MZ" if system == "windows" else b"\xcf\xfa")
    print(f"{dest.name}  {dest.stat().st_size / 2**20:.2f} MiB", flush=True)
    return hashlib.sha256(dest.read_bytes()).hexdigest() + "  " + dest.name


if __name__ == "__main__":
    step = sys.argv[1] if len(sys.argv) > 1 else "all"
    if step not in ("all", "build", "archive"):
        raise SystemExit(__doc__)
    DIST.mkdir(exist_ok=True)
    if step in ("all", "build"):
        for target in TARGETS:
            build(*target)
    if step in ("all", "archive"):
        hashes = [archive(*target) for target in TARGETS]
        (DIST / "SHA256SUMS").write_text("\n".join(hashes) + "\n")
        shutil.rmtree(STAGE)
