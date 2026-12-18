# Vardir Software Center

Browse the Vardir projects that run on your system and manage supported software in your own user account. The center is a small Go executable with an embedded catalog, fonts and interface. It opens a private local page in your default browser. It needs no account, background system service, Node runtime or Git installation of its own.

![Discover view captured from the running Software Center](docs/discover.png)

## Run a portable build

Download the archive for your OS and CPU from the [latest release](https://github.com/vardirhq/vardir-software-center/releases/latest). Use x64 for Intel or AMD, and arm64 for Apple Silicon or Windows/Linux on ARM. Verify the download against SHA256SUMS and extract the archive.

- **Linux** — run `./vardir-software-center`. To open it without a terminal afterwards, select **Add to app menu** in the gear menu, or run `./vardir-software-center -install`. Either copies it to `~/.local/bin` and adds Vardir Software Center to your app menu. Updates replace that copy. The executable is built with CGO disabled for distributions using either glibc or musl. A current kernel, CA certificates, a browser and normally `xdg-open` are needed. Use `-no-open` to print the private URL on a minimal system.
- **macOS** — open Vardir Software Center.app. The Go executable is in Contents/MacOS.
- **Windows** — open vardir-software-center.exe.

The builds are not signed with an Apple or Microsoft publisher certificate. This is a free, open-source app for installing other free, open-source apps, and those certificates cost money every year. So macOS and Windows warn about it the first time you open it:

- **macOS** — the first open is blocked. Open System Settings → Privacy & Security, select **Open Anyway** next to Vardir Software Center, and confirm.
- **Windows** — SmartScreen shows "Windows protected your PC". Select **More info**, then **Run anyway**.

This happens once. Updates the center installs itself do not trigger it again. You can build the center locally from reviewed source. Only Linux x64 was exercised during development. Individual applications have their own platform and library requirements.

Run the center as your ordinary user. Relaunching it reopens the running session. Closing the browser tab leaves the local process running for web apps and builds. Use the gear menu → **Quit Software Center** to stop it. The session URL gives access to local management actions. Keep it private.

## Update the center

Open the gear menu → **Check for updates**. Checking for app updates on the **Updates** tab also checks for a new center release. If a newer release exists, the center downloads the archive for your system and verifies it. It then runs the new version once to check that it starts, replaces its own executable (or the whole app bundle on macOS) and restarts. The open tab reconnects on its own. If the new version does not start within 30 seconds, the center puts the previous version back, starts it and says what happened. Installed apps and your library are not changed.

To be told about new releases without checking, turn on **Check for Software Center updates weekly** in the gear menu. It is off by default. When it is on, the center checks GitHub when the interface opens and a week has passed since the last check.

Every release's SHA256SUMS is signed with a Vardir key built into the center. An update is refused unless the signature matches that key and the archive matches SHA256SUMS. A release published without them, or still waiting for its packages, is not offered.

From a terminal, quit the center and run `vardir-software-center -update`. `-version` prints the running version.

The update replaces the copy you launched, so its folder must be writable by your account. Builds made from source report version `dev` and do not update themselves. Prereleases are not offered as updates. Each release also carries GitHub build provenance, which you can check with `gh attestation verify <archive> --repo vardirhq/vardir-software-center`.

## Manage apps

- **Discover** works offline. Press `/` to search. Select **Supported here** for managed apps on the current OS, or **Ready to install** to also check for build tools on PATH or ones the center can download. This check cannot verify compiler versions or every native development library.
- **Install** resolves the current default-branch commit from the project's public GitHub repository. Review the linked revision and commands, then confirm. GitHub releases are optional. 40 projects have install recipes and use source archives. The rest have descriptions and repository links: the Android apps, Barcode (a hosted phone-to-browser service) and Decay Knowledgebase (published documentation). Apps that cannot run on your system are hidden: Android apps, Linux-only apps elsewhere, and LibreUpdate without DNF.
- **Installed** opens desktop and web apps. For command-line tools, **Usage** shows the command and the executable path.
- **On Linux, apps feel installed.** Desktop apps get an app menu entry (`~/.local/share/applications/vardir-<id>.desktop`) with the project's icon, or its initials. Command-line tools get a command in `~/.local/bin`. That folder must be on your PATH to run them by name; the center does not change shell profiles or PATH. Existing installations get these when the center starts. The center never replaces or removes a file it did not write.
- **MLDC runs as administrator.** It writes to drives, so installing or updating it also copies the build, owned by root, to `/usr/local/lib/vardir/minimal-linux-disk-cloner`. The center then checks the copy's SHA-256 against the build. The root-owned copy means programs running as you cannot swap what runs as root. Opening MLDC, from the center or the app menu, asks for your password through pkexec and keeps your display session. Removing it asks again. This needs polkit and a polkit authentication agent. If approval is cancelled, MLDC opens without root and can only list devices.
- **Updates** compares managed revisions with GitHub on demand. A different revision is offered for review, including after a branch rewrite. A default-branch commit can be unstable. Close the app before updating or removing it.
- **Remove** deletes the managed installation, its menu entry or command, and MLDC's administrator copy, after confirmation. Data saved inside the installation directory is deleted. External settings, browser storage, documents and package-manager caches remain.

The catalog is bundled with the center. To add an app, define its repository ID, platform and recipe in `catalog.go`, verify the output and test it on the intended systems. Repository descriptions cannot register new build commands.

## Build requirements and trust

| App type | Local prerequisites |
| --- | --- |
| Kyst, Startpage | Browser only |
| Rust desktop and CLI | Rustup, Cargo, compiler/linker and the project's native libraries |
| Tauri | Rust, Node.js and npm, plus [Tauri prerequisites](https://v2.tauri.app/start/prerequisites/) including WebKitGTK on Linux |
| Electron and npm projects | Recent Node.js and npm. Native modules can require Python and C++ tools |
| Edda | Bun |
| Deploid, Stubshot, Cleanroom, Sindri Engine Classic | Node.js and pnpm |
| Lacquer, Sindri: Hewn | Rust with the WebAssembly target, wasm-pack, Node.js and npm |
| Rist | uv, which installs Python 3.12 into the library |
| LibreUpdate | Fedora with DNF, Python 3, GTK 4, libadwaita and PyGObject |
| Sindri games | Rust, plus ALSA and libudev on Linux. Each game builds the Sindri player at the engine commit it pins in `.sindri-engine` |
| Sky Linux | Tauri prerequisites. rclone is kept beside the app |

If a build tool is not on PATH, the center downloads it into its own library before the first build that needs it: Node.js 24 LTS with npm from nodejs.org, Bun, pnpm 10, uv and wasm-pack from their GitHub releases, rclone from rclone.org, or the Rust stable toolchain via rustup from rust-lang.org. A project's `rust-toolchain.toml` can make rustup add the version it pins. Install confirms first. Versions and SHA-256 hashes are built into the center, and a download that does not match is refused. These copies are used only for builds, come first on the build's PATH, and are never added to your shell or system. A partial install, such as Node.js without npm, gets a complete managed copy. Compilers, linkers, the system Python, WebKitGTK and other system libraries are not installed. On Linux, required libraries, such as WebKitGTK 4.1 for Tauri apps, are checked with pkg-config before building, and the details show the package manager command for Arch, Debian/Ubuntu and Fedora-based systems. The official Node.js and Bun builds need glibc on Linux. When a newer version is pinned, the managed copy is replaced at the next build that needs it. Delete the `.toolchains` folder in the library to remove them.

**Build scripts and their dependencies run with your account's permissions, without a sandbox.** That includes dependencies' install scripts, which npm 11 and pnpm 10 would otherwise skip. Review source before installing. The downloader uses HTTPS, validates the archive's declared commit against the approved SHA, rejects unsafe paths, skips symbolic links, and caps source archives at 512 MiB compressed and 2 GiB extracted. These checks do not authenticate a publisher signature. Builds can use substantially more disk space and bandwidth than the center. GitHub's unauthenticated API limits apply.

The service listens on IPv4 loopback, checks Host, Origin and a random session token for API requests, and serves installed web apps on separate local origins. Local web apps keep their ports across launches for browser storage. A busy port prevents launching that app until it becomes available. No service workers are installed. Online features of individual apps may still contact their providers.

Files are staged on the same filesystem as the destination. A validated build replaces the previous folder by renaming it aside, then moving the new version into place. Startup restores a pending backup after an interrupted switch. A failed build leaves the installed version intact. A forced shutdown can leave temporary build directories.

The default root is `Vardir/SoftwareCenter` under XDG_DATA_HOME (normally ~/.local/share), macOS Application Support or Windows AppData/Roaming. Settings shows the exact path. Use `-data /absolute/path` to choose a separate private library. Only installations with center receipts are managed.

## Development

Use a current Go toolchain (1.24.4 or newer). The Go module uses only the standard library.

```sh
go run .
go test ./...
go vet ./...
go test -race ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" .
python3 tools/package.py
```

The packaging script runs on Linux or macOS and creates six archives and SHA256SUMS in `dist/`. Set `VERSION=1.2.3` to stamp a release version into the executables and macOS bundle. The GitHub Actions build tests on Linux, macOS and Windows and uploads the packages as an artifact. The test suite uses simulated GitHub responses and temporary directories. It covers access checks, archive validation, stale requests, updating, recovery, removal and locking.

Linux x64 live checks covered installing Kyst, Lytt, RE:CODE, Tunga and Skald, opening the local Kyst site, executing CLI help/version, checking updates, replacing a simulated older Kyst receipt and removing managed copies. The other recipes need individual target-system validation.

## Design and assets

The palette, Vardir mark and project mockups come from [Vardir](https://github.com/vardirhq/vardir/tree/649d2fd) and are used here for the Vardir catalog. The website project illustrations are marked **Mockup**. Kyst was captured from a running local install in snapshot mode. Other project previews come from the corresponding repositories' documentation, application artwork or store listings. The MLDC preview uses simulation mode. Previews may differ from the current source revision. Space Grotesk and Space Mono are embedded as Latin WOFF2 subsets with their license files in `ui/`.

## Releases

The Release workflow tests and packages the center, then attaches the six archives, SHA256SUMS and build provenance to a GitHub release. Start it any of these ways:

- publish a release with a tag such as `v1.2.3` on GitHub or in another client. The packages are added to it a few minutes later, and its title and notes are kept. The center does not offer the release until they are uploaded.
- push a version tag: `git tag v1.2.3 && git push origin v1.2.3`. The workflow creates the release with generated notes.
- run **Actions → Release → Run workflow** with a version such as `1.2.3`. The workflow creates the tag at the selected commit.

Versions follow `MAJOR.MINOR.PATCH`. A suffix such as `1.2.3-rc.1` publishes a prerelease, which the built-in updater ignores. Before building, the workflow checks that the commit is on `main` and that the version is newer than every published release. Anything else would never be offered as an update.

### Update signing key (required)

Releases fail until the signing key is set up. Do this once, from the repository root on a computer you trust:

```sh
go run ./tools/release keygen > update-signing-key.txt
gh secret set UPDATE_SIGNING_KEY --repo vardirhq/vardir-software-center < update-signing-key.txt
git add internal/release/key.go && git commit -m "Add update signing key"
```

`keygen` writes the public key to `internal/release/key.go` and the private key to the file. Merge the commit before the first release. Move the private key into a password manager or similar, then delete the file (it is ignored by Git). If the secret is lost without a backup, a new key has to be released that existing copies do not trust, and their users must download that update by hand.

To replace the key, run the same steps with `ROTATE=1 go run ./tools/release keygen`. That adds the new public key next to the old one. Release at least one version that lists both before removing the old one.
