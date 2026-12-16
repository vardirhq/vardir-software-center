"""Create portable packages from a Linux or macOS build machine.

Set VERSION (for example 1.2.3) to stamp a release build. Without it the
executables report "dev" and do not update themselves.
"""
from pathlib import Path
import hashlib
import os
import plistlib
import re
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"
NAME = "Vardir Software Center"
SLUG = "vardir-software-center"
VERSION = os.environ.get("VERSION", "").removeprefix("v") or "dev"
if VERSION != "dev" and not re.fullmatch(r"\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?", VERSION):
    raise SystemExit(f"VERSION must look like 1.2.3 or 1.2.3-rc.1, not {VERSION!r}")
BUNDLE_VERSION = "0.0.0" if VERSION == "dev" else VERSION.split("-")[0]


def package(system, arch, temp):
    target = temp / SLUG
    flags = f"-s -w -X main.version={VERSION}"
    if system == "windows":
        target = target.with_suffix(".exe")
        flags += " -H=windowsgui"
    elif system == "darwin":
        contents = temp / (NAME + ".app") / "Contents"
        (contents / "MacOS").mkdir(parents=True)
        target = contents / "MacOS" / SLUG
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
    target.chmod(0o755)
    platform = "macos" if system == "darwin" else system
    label = "x64" if arch == "amd64" else arch
    filename = f"{SLUG}-{platform}-{label}"
    for path in (ROOT / "ui").glob("*-LICENSE.txt"):
        shutil.copyfile(path, temp / path.name)
    shutil.copyfile(ROOT / "README.md", temp / "README.md")
    if system == "linux":
        dest = DIST / (filename + ".tar.gz")
        with tarfile.open(dest, "w:gz") as archive:
            for path in sorted(temp.iterdir()):
                archive.add(path, path.name)
        with tarfile.open(dest) as archive:
            assert archive.extractfile(SLUG).read(4) == b"\x7fELF"
    else:
        dest = DIST / (filename + ".zip")
        with zipfile.ZipFile(dest, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
            for path in sorted(temp.rglob("*")):
                if path.is_file():
                    archive.write(path, path.relative_to(temp))
        with zipfile.ZipFile(dest) as archive:
            assert archive.testzip() is None
            head = archive.read(target.relative_to(temp).as_posix())[:2]
            assert head == (b"MZ" if system == "windows" else b"\xcf\xfa")
    print(f"{dest.name}  {dest.stat().st_size / 2**20:.2f} MiB", flush=True)
    return hashlib.sha256(dest.read_bytes()).hexdigest() + "  " + dest.name


if __name__ == "__main__":
    DIST.mkdir(exist_ok=True)
    hashes = []
    for system in ["linux", "darwin", "windows"]:
        for arch in ["amd64", "arm64"]:
            with tempfile.TemporaryDirectory(dir=DIST) as temp:
                hashes.append(package(system, arch, Path(temp)))
    (DIST / "SHA256SUMS").write_text("\n".join(hashes) + "\n")
