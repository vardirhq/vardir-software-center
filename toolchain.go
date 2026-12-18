package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// A toolchain is build software the center can download into its own library
// when it is missing from PATH. Versions and SHA-256 hashes are compiled in, like
// the recipes, so a download is used only if it matches what was reviewed here.
type toolchain struct {
	id, name, site string
	provides       []string
	files          map[string]pinned // keyed by GOOS/GOARCH
}
type pinned struct{ url, sha256 string }

const (
	nodeVersion   = "24.24.0"
	bunVersion    = "1.4.5"
	rustupVersion = "1.29.4"
	rcloneVersion = "1.75.2"
	pnpmVersion   = "10.34.10"
	uvVersion     = "0.13.17"
	wasmPackVer   = "0.15.1"
)

func nodeFile(platform, ext, sum string) pinned {
	return pinned{fmt.Sprintf("https://nodejs.org/dist/v%[1]s/node-v%[1]s-%s.%s", nodeVersion, platform, ext), sum}
}
func bunFile(platform, sum string) pinned {
	return pinned{fmt.Sprintf("https://github.com/oven-sh/bun/releases/download/bun-v%s/bun-%s.zip", bunVersion, platform), sum}
}
func rcloneFile(platform, sum string) pinned {
	return pinned{fmt.Sprintf("https://downloads.rclone.org/v%[1]s/rclone-v%[1]s-%s.zip", rcloneVersion, platform), sum}
}
func uvFile(triple, ext, sum string) pinned {
	return pinned{fmt.Sprintf("https://github.com/astral-sh/uv/releases/download/%s/uv-%s.%s", uvVersion, triple, ext), sum}
}
func wasmPackFile(triple, sum string) pinned {
	return pinned{fmt.Sprintf("https://github.com/rustwasm/wasm-pack/releases/download/v%[1]s/wasm-pack-v%[1]s-%s.tar.gz", wasmPackVer, triple), sum}
}
func pnpmFile(platform, sum string) pinned {
	return pinned{fmt.Sprintf("https://github.com/pnpm/pnpm/releases/download/v%s/pnpm-%s", pnpmVersion, platform), sum}
}
func rustupFile(triple, sum string) pinned {
	name := "rustup-init"
	if strings.Contains(triple, "windows") {
		name += ".exe"
	}
	return pinned{fmt.Sprintf("https://static.rust-lang.org/rustup/archive/%s/%s/%s", rustupVersion, triple, name), sum}
}

var toolchains = []toolchain{
	{"node", "Node.js " + nodeVersion + " with npm", "nodejs.org", []string{"node", "npm"}, map[string]pinned{
		"linux/amd64":   nodeFile("linux-x64", "tar.gz", "dde10a3a9dc4b3a942ecd0aef322dd9ed3ad869eebe7988cfba8101efd6ea937"),
		"linux/arm64":   nodeFile("linux-arm64", "tar.gz", "b6f6681e3560e4d61ffbcd6686e25640624276f4b6b28015647bbeee0fb9a5a8"),
		"darwin/amd64":  nodeFile("darwin-x64", "tar.gz", "584e8ea7a28ae61bd74d550c23883026b6febf7c0def35588a0ff62128875272"),
		"darwin/arm64":  nodeFile("darwin-arm64", "tar.gz", "a729e07b7a04780eaf657544ab0a6d6c25a64a06f835cbc4caf50d9fe4126e14"),
		"windows/amd64": nodeFile("win-x64", "zip", "97cde0e6f2bfc44422cdb37ea507ca06f257b8bd70852ee532d44684e46561fc"),
		"windows/arm64": nodeFile("win-arm64", "zip", "e182bd1026a6811c5ef22d8380dcc0bbb78006f752ee911f830f9b418e0da22f"),
	}},
	// The x64 baseline builds run on CPUs without AVX2.
	{"bun", "Bun " + bunVersion, "github.com/oven-sh/bun", []string{"bun"}, map[string]pinned{
		"linux/amd64":   bunFile("linux-x64-baseline", "dcb23a18a1c2fff12d57bcef696dbbb42eb67fde29f43816ecb595459a24c463"),
		"linux/arm64":   bunFile("linux-aarch64", "18656a3bf0ea5641f5796ae4213b75255579a70a0fded2f337933785568cdf84"),
		"darwin/amd64":  bunFile("darwin-x64-baseline", "fb0121739a7e80e7511b6bfe4d2116422b48ba18a013acadef0c425348e95891"),
		"darwin/arm64":  bunFile("darwin-aarch64", "b5d6bc2e13caf14e57c89661e89efd073ff16165b41bfe43882616410609cd10"),
		"windows/amd64": bunFile("windows-x64-baseline", "3c081c73865e7a3453a9d514cc2ba3d699880621bcf67bb17241ff5194cb1d4b"),
		"windows/arm64": bunFile("windows-aarch64", "41f57d49c3c6811888d9633c569e40b4eb1f7e92b5e5336e3abd3af03187d77a"),
	}},
	// rustup then installs the stable toolchain, which it verifies itself.
	{"rust", "Rust stable (rustup " + rustupVersion + ")", "rust-lang.org", []string{"cargo", "rustc", "rustup"}, map[string]pinned{
		"linux/amd64":   rustupFile("x86_64-unknown-linux-gnu", "dd881cd289f588cae10e098b675fe77e2dc66cba7246a2ef2381f33a0f363c13"),
		"linux/arm64":   rustupFile("aarch64-unknown-linux-gnu", "62688ed6e38d7331725d3d7d6029811188350be85d74f07f6edf22929a8a9125"),
		"darwin/amd64":  rustupFile("x86_64-apple-darwin", "f97e49b1b02ec47930267463c8f1167971e1cef8b664ef98eabb891cdd420d40"),
		"darwin/arm64":  rustupFile("aarch64-apple-darwin", "217d1f3386b158fa54c14e234bf59b060abfb955d511e2603e94ace0467796f8"),
		"windows/amd64": rustupFile("x86_64-pc-windows-msvc", "0dc87b5146cae6cc2f7dd73ba0c44d5937cdbb50b3937d6a5bb3b9a8f303876b"),
		"windows/arm64": rustupFile("aarch64-pc-windows-msvc", "0d1c9c7694cc96d5d578fbc014b0dad3ee9672759a8647e2db36198ba9fa8297"),
	}},
	// pnpm publishes no checksums; these hashes were taken from the release files.
	// pnpm 10 reads the 9.0 lockfiles the catalog's pnpm workspaces use.
	{"pnpm", "pnpm " + pnpmVersion, "github.com/pnpm/pnpm", []string{"pnpm"}, map[string]pinned{
		"linux/amd64":   pnpmFile("linuxstatic-x64", "1601701c9ed9f90b5ed612ffc542cea364bf9ffa107b540abc132aac298bfcd4"),
		"linux/arm64":   pnpmFile("linuxstatic-arm64", "2ccbcace482a37b32fb02c4290788509e50473f8972233056d44c9dc8315a7a1"),
		"darwin/amd64":  pnpmFile("macos-x64", "8586f4390410bd1bc36046930978c5819832a33228fa78e027afd2b9c79ca74e"),
		"darwin/arm64":  pnpmFile("macos-arm64", "11534d174f4d5b5818ecebfd25b78018b8544388230d8acc367aa04bc083c737"),
		"windows/amd64": pnpmFile("win-x64.exe", "919d8c9c3bf43ab7c5a85989b7e05b856d6b56f08dcf45008cb807d2bfa9f9e6"),
		"windows/arm64": pnpmFile("win-arm64.exe", "2c15f2f6644e63d369d89c0938b49e05b3a4c74845d10934a0728d4f59e6cf1a"),
	}},
	// uv installs Python itself, into the library (see tools).
	{"uv", "uv " + uvVersion, "github.com/astral-sh/uv", []string{"uv"}, map[string]pinned{
		"linux/amd64":   uvFile("x86_64-unknown-linux-gnu", "tar.gz", "aed32e5d7f83da8d91dc5cd266791282eb2c4d0393ae825d26786d1cf72ac55c"),
		"linux/arm64":   uvFile("aarch64-unknown-linux-gnu", "tar.gz", "2eefc2d3869caf3d37b709ac7c06b5edf41fedae286a0c0d98f62ee20f8980b4"),
		"darwin/amd64":  uvFile("x86_64-apple-darwin", "tar.gz", "eb37547e938896bcaa35fb0d7e52b41cb5f62cf4e41f5ea5cc676216e8ef25ff"),
		"darwin/arm64":  uvFile("aarch64-apple-darwin", "tar.gz", "12d7e5283a4107716389940d8b7b9eff3e5e8152edf3cf51b26d3a7b6736b4ab"),
		"windows/amd64": uvFile("x86_64-pc-windows-msvc", "zip", "36f0b1614657755db8782842a627bc56f293a6275cfc5d14fa2d62b215646a55"),
		"windows/arm64": uvFile("aarch64-pc-windows-msvc", "zip", "7f95115162af9e345304e9b4e3c7a24e0d0e1601220103b4fbffb7c1dd6adfe9"),
	}},
	// wasm-pack publishes no checksums; these hashes were taken from the release files.
	{"wasm-pack", "wasm-pack " + wasmPackVer, "github.com/rustwasm/wasm-pack", []string{"wasm-pack"}, map[string]pinned{
		"linux/amd64":   wasmPackFile("x86_64-unknown-linux-musl", "410101009739b9d01c7d5affaaad6e9c9a24b4cba6791a4805db8e89b9bf7af2"),
		"linux/arm64":   wasmPackFile("aarch64-unknown-linux-musl", "7004853c7925ae1984033b5f25866ec604bbc921ef956d5e6c5595bc5af6d30c"),
		"darwin/amd64":  wasmPackFile("x86_64-apple-darwin", "9387715ad345a1fe58751d60c80f49d9139957540728bafd0668d005a37cef62"),
		"darwin/arm64":  wasmPackFile("aarch64-apple-darwin", "bcaf2a418ae39c874b072ea122fec58e11970862cbd8fd4eca2f00a17f76c536"),
		"windows/amd64": wasmPackFile("x86_64-pc-windows-msvc", "80afe1f95aaa3f7442917c4457c8316bd1a383c1f27eb0e40601ff3ee3217583"),
		"windows/arm64": wasmPackFile("aarch64-pc-windows-msvc", "ea0d7da57b84fe256885ae0ee9d29f510303c9abc0c8253aa2d7dfbad49dbec8"),
	}},
	// A run-time tool some apps keep beside their own binaries (Sky Linux).
	{"rclone", "rclone " + rcloneVersion, "rclone.org", []string{"rclone"}, map[string]pinned{
		"linux/amd64":   rcloneFile("linux-amd64", "349ac8fba6ff65d6247043f1750cdcb518ec5d500ef91463a10d37c0ccdf3702"),
		"linux/arm64":   rcloneFile("linux-arm64", "7e1e8d69654941b7b7df84ee74c5f7fb09cce7d5496947fb7bf16b55ff427d10"),
		"darwin/amd64":  rcloneFile("osx-amd64", "574e1f31cf1c464e5fb0325cb66fcbdeaf1efa1802bd9b17f13c256fd74b6561"),
		"darwin/arm64":  rcloneFile("osx-arm64", "610ab7d48615135dfc60b763858b11a426a0d3d1160c1bb76fb0ae6011b02edd"),
		"windows/amd64": rcloneFile("windows-amd64", "8a9db2bad1dc79a65b3348fd857069598e2aab7cf4d118b77b1df23055aff818"),
		"windows/arm64": rcloneFile("windows-arm64", "7eb9844c9e5b723b9ef28821891caa17f6d9d1a375c49365cbe04114cec8dcd9"),
	}},
}

func (t toolchain) file() (pinned, bool) {
	f, ok := t.files[runtime.GOOS+"/"+runtime.GOARCH]
	return f, ok
}

// stamp names the download a managed toolchain came from, so a newer pin replaces it.
const stamp = ".vardir-source"

// stale reports whether a managed copy of tc exists but came from another download.
func (s Store) stale(tc toolchain) bool {
	f, ok := tc.file()
	if !ok {
		return false
	}
	if _, err := os.Stat(s.toolchainDir(tc.id)); err != nil {
		return false
	}
	data, _ := os.ReadFile(filepath.Join(s.toolchainDir(tc.id), stamp))
	return string(data) != f.url
}

func (s Store) toolchainDir(id string) string {
	return filepath.Join(string(s), ".toolchains", id)
}

// bin is where a managed toolchain keeps its commands.
func (s Store) bin(id string) string {
	dir := s.toolchainDir(id)
	switch {
	case id == "rust":
		return filepath.Join(dir, "cargo", "bin")
	case id == "node" && runtime.GOOS != "windows":
		return filepath.Join(dir, "bin")
	}
	return dir
}

// tools resolves build commands, preferring toolchains the center installed.
// Those are only installed when PATH lacked something, and they keep matching
// pairs such as node and npm together.
type tools struct {
	dirs []string
	env  []string
	rust bool // the managed Rust is used, so its homes replace the user's
}

func (s Store) tools() tools {
	// uv keeps the Pythons it installs for apps in the library, so their
	// environments do not depend on the user's own uv data.
	t := tools{env: []string{"UV_PYTHON_INSTALL_DIR=" + filepath.Join(string(s), ".toolchains", "uv-python")}}
	for _, tc := range toolchains {
		if info, err := os.Stat(s.toolchainDir(tc.id)); err == nil && info.IsDir() {
			t.dirs = append(t.dirs, s.bin(tc.id))
			if tc.id == "rust" {
				t.rust = true
				dir := s.toolchainDir(tc.id)
				t.env = append(t.env, "RUSTUP_HOME="+filepath.Join(dir, "rustup"), "CARGO_HOME="+filepath.Join(dir, "cargo"))
			}
		}
	}
	return t
}

func (t tools) look(name string) (string, error) {
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd"}
	}
	for _, dir := range t.dirs {
		for _, ext := range exts {
			p := filepath.Join(dir, name+ext)
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				return p, nil
			}
		}
	}
	return exec.LookPath(name)
}

// environ is the build environment: managed toolchains come first on PATH.
func (t tools) environ() []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		return name == "PATH" || name == "UV_PYTHON_INSTALL_DIR" || (t.rust && (name == "RUSTUP_HOME" || name == "CARGO_HOME" || name == "RUSTUP_TOOLCHAIN"))
	})
	path := append(slices.Clone(t.dirs), os.Getenv("PATH"))
	return append(append(env, "PATH="+strings.Join(path, string(os.PathListSeparator))), t.env...)
}

func (t tools) missing(a App) []string {
	var missing []string
	for _, name := range a.tools() {
		if _, err := t.look(name); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// libraries are system development libraries a build links against, checked
// with pkg-config. The center cannot install these: they need the system's
// package manager and administrator rights.
func (a App) libraries() []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	libs := recipes[a.ID].libs
	switch a.Kind {
	case "Tauri":
		libs = append([]string{"webkit2gtk-4.1"}, libs...)
	case "Sindri game":
		libs = append([]string{"alsa", "libudev"}, libs...) // audio and gamepads
	}
	return libs
}

func missingLibraries(a App) []string {
	libs := a.libraries()
	if len(libs) == 0 {
		return nil
	}
	if _, err := exec.LookPath("pkg-config"); err != nil {
		return []string{"pkg-config"}
	}
	var missing []string
	for _, lib := range libs {
		if exec.Command("pkg-config", "--exists", lib).Run() != nil {
			missing = append(missing, lib)
		}
	}
	return missing
}

// packages maps what missingLibraries reports to package names per distribution family.
var packages = map[string]map[string]string{
	"arch":   {"webkit2gtk-4.1": "webkit2gtk-4.1", "pkg-config": "pkgconf", "alsa": "alsa-lib", "libudev": "systemd-libs"},
	"debian": {"webkit2gtk-4.1": "libwebkit2gtk-4.1-dev", "pkg-config": "pkg-config", "alsa": "libasound2-dev", "libudev": "libudev-dev"},
	"fedora": {"webkit2gtk-4.1": "webkit2gtk4.1-devel", "pkg-config": "pkgconf-pkg-config", "alsa": "alsa-lib-devel", "libudev": "systemd-devel"},
}
var installers = map[string]string{
	"arch":   "sudo pacman -S --needed ",
	"debian": "sudo apt install ",
	"fedora": "sudo dnf install ",
}

// installHint is the package manager command for the missing system
// libraries, or "" on systems it does not recognise.
func installHint(missing []string) string {
	data, _ := os.ReadFile("/etc/os-release")
	return hintFor(string(data), missing)
}

func hintFor(osRelease string, missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	var ids []string
	for _, line := range strings.Split(osRelease, "\n") {
		if v, ok := strings.CutPrefix(line, "ID="); ok {
			ids = append(ids, strings.Fields(strings.Trim(v, `"'`))...)
		} else if v, ok := strings.CutPrefix(line, "ID_LIKE="); ok {
			ids = append(ids, strings.Fields(strings.Trim(v, `"'`))...)
		}
	}
	for _, id := range ids {
		family := map[string]string{"arch": "arch", "debian": "debian", "ubuntu": "debian", "fedora": "fedora", "rhel": "fedora"}[id]
		if family == "" {
			continue
		}
		var names []string
		for _, m := range missing {
			if p, ok := packages[family][m]; ok {
				names = append(names, p)
			}
		}
		if len(names) == len(missing) {
			return installers[family] + strings.Join(names, " ")
		}
	}
	return ""
}

// plan lists the toolchains to download before building a, and the tools and
// system libraries that would still be missing afterwards.
func (s Store) plan(a App) (setup []toolchain, missing []string) {
	defer func() { missing = append(missing, missingLibraries(a)...) }()
	for _, tc := range toolchains {
		if s.stale(tc) && slices.ContainsFunc(tc.provides, func(t string) bool { return slices.Contains(a.tools(), t) }) {
			setup = append(setup, tc)
		}
	}
	for _, name := range s.tools().missing(a) {
		i := slices.IndexFunc(toolchains, func(tc toolchain) bool { return slices.Contains(tc.provides, name) })
		if i < 0 {
			missing = append(missing, name)
			continue
		}
		if _, ok := toolchains[i].file(); !ok {
			missing = append(missing, name)
		} else if !slices.ContainsFunc(setup, func(tc toolchain) bool { return tc.id == toolchains[i].id }) {
			setup = append(setup, toolchains[i])
		}
	}
	return setup, missing
}

func (s Store) provide(a App, r report) error {
	setup, missing := s.plan(a)
	if len(missing) > 0 {
		return fmt.Errorf("missing requirements: %s", strings.Join(missing, ", "))
	}
	for _, tc := range setup {
		if err := s.installToolchain(tc, r); err != nil {
			return fmt.Errorf("could not set up %s: %w", tc.name, err)
		}
	}
	return nil
}

func (s Store) installToolchain(tc toolchain, r report) error {
	f, ok := tc.file()
	if !ok {
		return fmt.Errorf("no download for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	parent := filepath.Join(string(s), ".toolchains")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	r.phase("Downloading " + tc.name + " from " + tc.site)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	archive, err := os.CreateTemp(work, "download-")
	if err != nil {
		return err
	}
	defer archive.Close()
	sum := sha256.New()
	n, err := get(ctx, f.url, 256<<20, io.MultiWriter(archive, sum, &counter{detail: r.detail}))
	if err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != f.sha256 {
		return fmt.Errorf("%s does not match its pinned SHA-256", f.url)
	}
	dest := filepath.Join(work, tc.id)
	r.phase("Setting up " + tc.name)
	switch {
	case strings.HasSuffix(f.url, ".tar.gz"):
		err = untarTree(archive, strings.TrimSuffix(filepath.Base(f.url), ".tar.gz")+"/", dest)
	case strings.HasSuffix(f.url, ".zip"):
		var z *zip.Reader
		if z, err = zip.NewReader(archive, n); err == nil {
			// Most archives hold one folder named after the file; some (uv on Windows) do not.
			prefix := strings.TrimSuffix(filepath.Base(f.url), ".zip") + "/"
			if !slices.ContainsFunc(z.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, prefix) }) {
				prefix = ""
			}
			err = extract(z.File, prefix, dest)
		}
		if err == nil && (tc.id == "bun" || tc.id == "rclone") {
			err = os.Chmod(filepath.Join(dest, exe(tc.id)), 0755)
		}
	case tc.id == "pnpm": // a single executable
		archive.Close()
		if err = os.Mkdir(dest, 0700); err == nil {
			err = copyFile(archive.Name(), filepath.Join(dest, exe("pnpm")), 0755)
		}
	default: // rustup-init
		archive.Close()
		err = rustup(archive.Name(), dest, r)
	}
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dest, stamp), []byte(f.url), 0600); err != nil {
		return err
	}
	final := s.toolchainDir(tc.id)
	if err = os.RemoveAll(final); err != nil {
		return err
	}
	if err = os.Rename(dest, final); err != nil {
		return err
	}
	// The official builds need a standard C library (glibc on Linux).
	t := s.tools()
	for _, name := range tc.provides {
		path, err := t.look(name)
		if err == nil {
			cmd := exec.Command(path, "--version")
			if runtime.GOOS == "windows" && strings.HasSuffix(path, ".cmd") {
				cmd = exec.Command("cmd.exe", "/d", "/c", path, "--version")
			}
			cmd.Env = t.environ()
			var out []byte
			if out, err = cmd.CombinedOutput(); err != nil {
				err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
			}
		}
		if err != nil {
			os.RemoveAll(final)
			return fmt.Errorf("%s does not run on this system: %w", name, err)
		}
	}
	return nil
}

func rustup(init, dest string, r report) error {
	// rustup picks its behaviour from the name it was started as.
	named := filepath.Join(filepath.Dir(init), exe("rustup-init"))
	if err := os.Rename(init, named); err != nil {
		return err
	}
	init = named
	if err := os.Chmod(init, 0700); err != nil {
		return err
	}
	r.phase("Installing the Rust stable toolchain")
	cmd := exec.Command(init, "-y", "--no-modify-path", "--profile", "minimal", "--default-toolchain", "stable")
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "RUSTUP_") || strings.HasPrefix(v, "CARGO_HOME=")
	}), "RUSTUP_HOME="+filepath.Join(dest, "rustup"), "CARGO_HOME="+filepath.Join(dest, "cargo"))
	tail := &buildLog{line: r.detail}
	cmd.Stdout, cmd.Stderr = tail, tail
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("rustup-init failed (%w)\n%s", err, tail.data)
	}
	return nil
}

// untarTree unpacks a toolchain archive below prefix into dest. Symbolic links
// are kept, since npm is one, but only when they stay inside dest.
func untarTree(file *os.File, prefix, dest string) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	if err = os.Mkdir(dest, 0700); err != nil {
		return err
	}
	var remaining int64 = 2 << 30
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(strings.TrimPrefix(h.Name, "./"), prefix)
		if !ok || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("unexpected archive path %q", h.Name)
		}
		if name == "" {
			continue
		}
		rel, err := filepath.Localize(strings.TrimSuffix(name, "/"))
		if err != nil {
			return fmt.Errorf("invalid archive path %q", name)
		}
		path := filepath.Join(dest, rel)
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(path, 0700)
		case tar.TypeSymlink:
			target := filepath.FromSlash(h.Linkname)
			if filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), target)) {
				return fmt.Errorf("link %q leaves the archive", name)
			}
			if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
				err = os.Symlink(target, path)
			}
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|os.FileMode(h.Mode)&0100)
			if e != nil {
				return e
			}
			n, e := io.Copy(out, io.LimitReader(r, remaining+1))
			err = errors.Join(e, out.Close())
			if remaining -= n; remaining < 0 {
				return fmt.Errorf("unpacked toolchain exceeds 2 GiB")
			}
		default:
			return fmt.Errorf("unsupported archive entry %q", name)
		}
		if err != nil {
			return err
		}
	}
}
