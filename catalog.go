package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Only compiled-in recipes may install software. GitHub metadata is display-only.
type App struct {
	ID, Name, Category, Summary, Kind, Platform, Binary string
}

var catalog = []App{
	{"kyst", "Kyst", "Utilities", "Explore Norway’s coast with live wind, precipitation and northern lights forecasts.", "Web", "", ""},
	{"skald-v2", "Skald", "Productivity", "Connect Markdown notes, tasks and daily logs in a local workspace.", "Electron", "", ""},
	{"hodd", "HODD", "Productivity", "Organize collections of games, books, movies and more on your desktop.", "Electron", "", ""},
	{"sindri-pixel", "Sindri Pixel", "Creative", "Draw pixel art, animate sprites and export your work locally.", "Tauri", "", "sindri-pixel"},
	{"startpage", "Startpage", "Productivity", "A personal dashboard with a pixel sky, tasks, weather and a little attitude.", "Web", "", ""},
	{"vitni", "Vitni", "Productivity", "Map evidence, sources and timelines on an investigation canvas.", "Electron", "", ""},
	{"sindri-engine", "Sindri Engine", "Development", "Build 2D and 3D games with a native visual editor, scripting and physics.", "Rust", "", "sindri-editor"},
	{"fattern", "Fattern", "Productivity", "Create invoices and manage expenses without a cloud account.", "Electron", "", ""},
	{"minimal-linux-disk-cloner", "MLDC", "Utilities", "Clone Linux drives with a graphical interface for dd. Real writes require administrator privileges.", "Tauri", "linux", "mldc-tauri"},
	{"searchy", "Searchy", "Utilities", "Find files instantly with a keyboard-driven Linux launcher.", "Tauri", "linux", "searchy"},
	{"profile-port", "ProfilePort", "Utilities", "Move selected files and settings between computers using a portable transfer package.", "Rust", "", "ProfilePort"},
	{"smoothee", "Smoothee", "Development", "Explore Git history, explain changes and prepare commits from the terminal.", "CLI", "", "smoothee"},
	{"kist", "Kist", "Utilities", "Open and create archives with a focused desktop utility.", "Rust", "", "kist-app"},
	{"tunga", "Tunga", "Development", "Extract hardcoded interface strings into translation keys.", "Node CLI", "", "dist/cli.js"},
	{"lytt", "Lytt", "Development", "Find which local process and project are using a port on Linux.", "CLI", "linux", "lytt"},
	{"vefr", "Vefr", "Utilities", "Read web pages and browse interactively from a terminal.", "CLI", "", "vefr"},
	{"tessegrain", "Tessegrain", "Creative", "Render and inspect programmable pixel art from the command line.", "CLI", "", "tessegrain"},
	{"open-vectorizer", "Open Vectorizer", "Creative", "Convert raster graphics and logos into scalable SVG files from the terminal.", "CLI", "", "png2svg-cli"},
	{"dream-pixel-editor", "Dream Pixel Editor", "Creative", "Paint pixel art and animate frames in a desktop editor.", "Electron", "", ""},
	{"edda", "Edda", "Development", "Design terminal layouts visually and export text, Markdown or starter code.", "Bun web", "", ""},
	{"generic-encrypted-sync-hub", "GESH", "Development", "Host an encrypted synchronization relay from the command line.", "CLI", "", "gesh-server"},
	{"sky-linux", "Sky Linux", "Utilities", "Access Telia Sky and other supported cloud storage accounts on Linux.", "Tauri", "linux", "sky-linux"},
	{"nuvibe-music-player", "Nuvibe", "Creative", "Play and organize your music library on the desktop.", "Electron", "", ""},
	{"borough", "Borough", "Games", "Build a little city at your own pace in this Sindri game.", "Sindri game", "", ""},
	{"deploid", "Deploid", "Development", "Package a web app as a native Android application.", "pnpm CLI", "", "packages/cli/bin/deploid"},
	{"friskr", "Friskr", "Mobile", "Track pantry supplies and expiry dates with barcode scanning.", "Project", "android", ""},
	{"varde", "Varde", "Mobile", "Follow pull requests, CI and AI agent handovers on Android.", "Project", "android", ""},
	{"spor", "Spor", "Mobile", "Keep an offline work journal for physical jobs.", "Project", "android", ""},
	{"fallback-manual", "Fallback Manual", "Mobile", "Look up emergency and survival guidance without a connection.", "Project", "android", ""},
	{"geyma-mobile", "Geyma Mobile", "Mobile", "Review a private memory journal and arrival history on Android.", "Project", "android", ""},
	{"skald-mobile", "Skald Mobile", "Mobile", "Work with Markdown notes on Android.", "Project", "android", ""},
	{"hodd-mobile", "HODD Mobile", "Mobile", "Manage personal collections on Android.", "Project", "android", ""},
	{"nuvibe-mobile", "Nuvibe Mobile", "Mobile", "Browse music on Android.", "Project", "android", ""},
	{"re-code", "RE:CODE", "Development", "Follow calls across JavaScript and TypeScript projects in a local browser workspace.", "Node web", "", ""},
	{"cleanroom", "Cleanroom", "Utilities", "Inspect Android devices and manage installed applications over ADB.", "Electron", "", ""},
	{"LibreUpdate", "LibreUpdate", "Utilities", "Review system updates on Fedora and other supported Linux systems.", "Python app", "linux", "run-libreupdate"},
	{"lacquer", "Lacquer", "Creative", "Master audio in the browser using a WebAssembly audio engine.", "Node web", "", ""},
	{"local-code", "Rist", "Development", "Work with a local AI coding agent in the terminal.", "Python CLI", "", "rist"},
	{"stubshot", "Stubshot", "Development", "Generate repeatable placeholder images from the command line.", "pnpm CLI", "", "packages/cli/dist/bin.js"},
	{"barcode", "Barcode", "Utilities", "Scan barcodes with a phone and send the results to a computer.", "Project", "", ""},
	{"boss-fight", "Boss Kamp", "Games", "Turn household chores into cooperative boss battles.", "Node web", "", ""},
	{"mujaffa-remaster", "Mujaffa Remaster", "Games", "A Norwegian game remastered in Sindri.", "Sindri game", "", ""},
	{"fighting", "Fighting", "Games", "A small combat sandbox for Sindri.", "Sindri game", "", ""},
	{"low-tide-3d", "Low Tide", "Games", "Pilot the Wayfarer across a vanished sea in search of salvage.", "Sindri game", "", ""},
	{"planet-game", "Tiny Worlds", "Games", "Guide Pip home through a series of rocket puzzles.", "Sindri game", "", ""},
	{"stillwater", "Stillwater", "Games", "Explore three fishing spots in a WebGPU game.", "Sindri game", "", ""},
	{"decay-knowledge", "Decay Knowledgebase", "Development", "Learn Sindri’s scripting language with guides and examples.", "Project", "", ""},
	{"sindri-hewn", "Sindri: Hewn", "Creative", "Prepare game assets for Sindri projects.", "Node web", "", ""},
	{"skald", "Skald Classic", "Productivity", "Explore the earlier Markdown desktop workspace.", "Electron", "", ""},
	{"sindri-engine-old", "Sindri Engine Classic", "Development", "Explore the earlier version of the Rust game engine.", "Tauri", "", "sindri-editor"},
}

// compatible reports whether a runs on this system at all, recipe or not.
func (a App) compatible() bool {
	if a.Platform != "" && a.Platform != runtime.GOOS {
		return false
	}
	for _, cmd := range recipes[a.ID].needs {
		if _, err := exec.LookPath(cmd); err != nil {
			return false
		}
	}
	return true
}

func (a App) supported() bool {
	return a.Kind != "Project" && a.compatible()
}
func (a App) web() bool { return a.Kind == "Web" || strings.HasSuffix(a.Kind, " web") }
func (a App) cli() bool { return strings.HasSuffix(a.Kind, "CLI") }

// node reports whether the app is a JavaScript program started with node.
func (a App) node() bool { return a.Kind == "Node CLI" || a.Kind == "pnpm CLI" }

// recipe adjusts a kind's default build for one project.
type recipe struct {
	steps    []string          // "dir: command", replacing the kind's steps
	tools    []string          // build tools beyond the kind's
	outputs  []string          // more build outputs from target/release, kept beside the entry
	bundle   []string          // tools copied beside the entry for the app to use at run time
	libs     []string          // pkg-config libraries needed on Linux
	dist     string            // a web app's built folder, if not dist
	moves    map[string]string // files moved within the source after the build
	tree     bool              // keep the source tree, with only the outputs left in target/release
	needs    []string          // commands the app drives; without them it is hidden
	isolated bool              // a web app served with cross-origin isolation headers
}

var recipes = map[string]recipe{
	"sky-linux": {
		steps: []string{
			"apps/desktop: npm ci --include=dev --no-fund --no-audit",
			"apps/desktop: npm run build",
			".: cargo build --release --locked -p sky-daemon",
			// Tauri checks that its externalBin sidecar exists before compiling.
			".: copy target/release/sky-daemon apps/desktop/src-tauri/binaries/sky-daemon-{triple}",
			".: cargo build --release --locked -p sky-linux --features tauri/custom-protocol",
		},
		outputs: []string{"sky-daemon"},
		bundle:  []string{"rclone"}, // sky-daemon looks for rclone beside itself
	},
	// Unpackaged, Cleanroom's Electron main process starts its Rust sidecar from
	// src-tauri/target/debug.
	"cleanroom": {
		steps: []string{
			".: pnpm install --no-frozen-lockfile", // its lockfile is behind package.json
			".: pnpm run build",
			".: pnpm run build:electron:main",
			".: cargo build --manifest-path src-tauri/Cargo.toml --release --locked --bin cleanroom-sidecar",
		},
		tools: []string{"pnpm", "cargo", "rustc"},
		libs:  []string{"webkit2gtk-4.1"},
		moves: map[string]string{"target/release/cleanroom-sidecar": "src-tauri/target/debug/cleanroom-sidecar"},
	},
	"lacquer": {
		steps: []string{
			"web: npm ci --include=dev --no-fund --no-audit",
			"web: npm run build", // wasm-pack builds the engine first
		},
		tools:    []string{"cargo", "rustc", "wasm-pack"},
		dist:     "web/dist",
		isolated: true, // parallel stem separation needs SharedArrayBuffer
	},
	"sindri-hewn": {
		steps: []string{
			".: rustup target add wasm32-unknown-unknown",
			"apps/web: npm install --include=dev --no-fund --no-audit", // no lockfile
			"apps/web: npm run build",
		},
		tools: []string{"rustup", "cargo", "rustc", "wasm-pack"},
		dist:  "apps/web/dist",
	},
	"local-code": {
		steps: []string{
			".: uv venv --relocatable --managed-python --python 3.12 .venv",
			".: uv pip install --python .venv .[ui,tui]",
		},
	},
	// LibreUpdate runs on the system Python and drives DNF.
	"LibreUpdate": {
		libs:  []string{"gtk4", "libadwaita-1", "pygobject-3.0"},
		needs: []string{"dnf"},
	},
	// The classic editor finds its workspace from its own path and starts
	// target/release/sindri-server from there.
	"sindri-engine-old": {
		steps: []string{
			"editor: pnpm install --frozen-lockfile",
			"editor: pnpm run build",
			".: cargo build --release --locked -p sindri-server",
			"editor/src-tauri: cargo build --release --features tauri/custom-protocol",
		},
		tools:   []string{"pnpm"},
		outputs: []string{"sindri-server"},
		tree:    true,
	},
}

func (a App) tools() []string {
	tools := a.kindTools()
	r := recipes[a.ID]
	for _, t := range append(append([]string{}, r.tools...), r.bundle...) {
		if !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	return tools
}

func (a App) kindTools() []string {
	switch a.Kind {
	case "Electron", "Node CLI", "Node web":
		return []string{"node", "npm"}
	case "pnpm CLI":
		return []string{"node", "pnpm"}
	case "Python CLI":
		return []string{"uv"}
	case "Python app":
		return []string{"python3"}
	case "Tauri":
		return []string{"node", "npm", "cargo", "rustc"}
	case "Rust", "CLI", "Sindri game":
		return []string{"cargo", "rustc"}
	case "Bun web":
		return []string{"bun"}
	}
	return []string{}
}
func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
func (a App) entry() string {
	switch a.Kind {
	case "Electron":
		path := "electron"
		if runtime.GOOS == "darwin" {
			path = "Electron.app/Contents/MacOS/Electron"
		}
		return filepath.Join("node_modules", "electron", "dist", exe(path))
	case "Web", "Bun web", "Node web":
		return "index.html"
	case "Node CLI", "pnpm CLI", "Python app":
		return filepath.FromSlash(a.Binary)
	case "Python CLI":
		if runtime.GOOS == "windows" {
			return filepath.Join(".venv", "Scripts", exe(a.Binary))
		}
		return filepath.Join(".venv", "bin", a.Binary)
	case "Sindri game":
		return exe("sindri-player")
	}
	if recipes[a.ID].tree {
		return filepath.Join("target", "release", exe(a.Binary))
	}
	switch a.Kind {
	default:
		return exe(a.Binary)
	}
}

type step struct {
	dir  string
	args []string
}

func (a App) steps() []step {
	var steps []step
	add := func(dir, s string) { steps = append(steps, step{dir, strings.Fields(s)}) }
	if r := recipes[a.ID]; r.steps != nil {
		for _, s := range r.steps {
			dir, cmd, _ := strings.Cut(s, ": ")
			add(dir, cmd)
		}
		return steps
	}
	switch a.Kind {
	case "Sindri game":
		// Store.install downloads the engine at the game's pinned commit beside the source.
		add("../engine", "cargo build --release -p sindri-player --bin sindri-player")
	case "Web": // Already static
	case "Bun web":
		add(".", "bun install --frozen-lockfile")
		add(".", "bun run build")
	case "pnpm CLI":
		add(".", "pnpm install --frozen-lockfile")
		add(".", "pnpm run build")
	case "Rust", "CLI":
		pkg := a.Binary
		if a.ID == "profile-port" {
			pkg = "profileport-desktop"
		}
		lock := "--locked"
		if a.ID == "sindri-engine" {
			lock = ""
		} // workspace has no committed Cargo.lock
		add(".", fmt.Sprintf("cargo build --release %s -p %s --bin %s", lock, pkg, a.Binary))
	case "Electron", "Tauri", "Node CLI", "Node web":
		add(".", "npm ci --include=dev --no-fund --no-audit")
		if a.ID == "fattern" {
			add(".", "npm run ui:build")
		} else {
			add(".", "npm run build")
		}
		if a.Kind == "Electron" || a.Kind == "Node CLI" {
			add(".", "npm prune --omit=dev --ignore-scripts --no-audit --no-fund")
		}
		if a.Kind == "Tauri" {
			add("src-tauri", "cargo build --release --locked --features tauri/custom-protocol")
		}
	}
	return steps
}

func (a App) build(src, out string, t tools, r report) error {
	// Electron is a devDependency even though its runtime is required after pruning.
	runtimeDir := filepath.Join(src, "node_modules", "electron", "dist")
	saved := filepath.Join(filepath.Dir(src), "electron-runtime")
	for _, s := range a.steps() {
		prune := a.Kind == "Electron" && s.args[1] == "prune"
		if prune {
			if err := os.Rename(runtimeDir, saved); err != nil {
				return fmt.Errorf("missing Electron runtime: %w", err)
			}
		}
		r.phase("Running " + strings.Join(s.args, " "))
		if s.args[0] == "copy" {
			if err := copyStep(filepath.Join(src, s.dir), s.args[1], s.args[2], t); err != nil {
				return err
			}
			continue
		}
		path, err := t.look(s.args[0])
		if err != nil {
			return err
		}
		cmd := exec.Command(path, s.args[1:]...)
		if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(path), ".cmd") {
			// All arguments are constants in steps(), never repository or UI input.
			cmd = exec.Command("cmd.exe", append([]string{"/d", "/c", path}, s.args[1:]...)...)
		}
		cmd.Dir = filepath.Join(src, s.dir)
		cmd.Env = append(t.environ(), "CARGO_TARGET_DIR="+filepath.Join(src, "target"), "GIT_TERMINAL_PROMPT=0",
			// npm 11 skips dependency install scripts unless approved. Builds
			// have always run them (Electron downloads its runtime in one).
			"npm_config_dangerously_allow_all_scripts=true",
			// pnpm 10 likewise skips dependency build scripts by default.
			"npm_config_dangerously_allow_all_builds=true",
			// sharp otherwise compiles itself against a system libvips.
			"SHARP_IGNORE_GLOBAL_LIBVIPS=1")
		if a.Kind == "Electron" && os.Getenv("ELECTRON_GET_USE_PROXY") == "" && os.Getenv("HTTPS_PROXY") != "" {
			cmd.Env = append(cmd.Env, "ELECTRON_GET_USE_PROXY=1", "GLOBAL_AGENT_HTTPS_PROXY="+os.Getenv("HTTPS_PROXY"), "GLOBAL_AGENT_HTTP_PROXY="+os.Getenv("HTTP_PROXY"))
		}
		tail := &buildLog{line: r.detail}
		cmd.Stdout = tail
		cmd.Stderr = tail
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s failed (%w)\n%s", s.args[0], err, tail.data)
		}
		if prune {
			if err := os.MkdirAll(filepath.Dir(runtimeDir), 0700); err != nil {
				return err
			}
			if err := os.Rename(saved, runtimeDir); err != nil {
				return err
			}
		}
	}
	rec := recipes[a.ID]
	for from, to := range rec.moves {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, to)), 0700); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(src, filepath.FromSlash(from)), filepath.Join(src, filepath.FromSlash(to))); err != nil {
			return err
		}
	}
	if rec.tree {
		// Keep the source with only the listed outputs in target/release.
		release := filepath.Join(src, "target", "release")
		kept := filepath.Join(filepath.Dir(src), "kept")
		if err := os.Mkdir(kept, 0700); err != nil {
			return err
		}
		for _, name := range append([]string{a.Binary}, rec.outputs...) {
			if err := os.Rename(filepath.Join(release, exe(name)), filepath.Join(kept, exe(name))); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(filepath.Join(src, "target")); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(release), 0700); err != nil {
			return err
		}
		if err := os.Rename(kept, release); err != nil {
			return err
		}
		return os.Rename(src, out)
	}
	switch a.Kind {
	case "Rust", "CLI", "Tauri":
		if err := os.Mkdir(out, 0700); err != nil {
			return err
		}
		for _, name := range append([]string{a.entry()}, recipes[a.ID].outputs...) {
			if err := os.Rename(filepath.Join(src, "target", "release", exe(strings.TrimSuffix(name, ".exe"))), filepath.Join(out, exe(strings.TrimSuffix(name, ".exe")))); err != nil {
				return err
			}
		}
		for _, name := range recipes[a.ID].bundle {
			path, err := t.look(name)
			if err != nil {
				return err
			}
			if err = copyFile(path, filepath.Join(out, filepath.Base(path)), 0755); err != nil {
				return err
			}
		}
		return nil
	case "Sindri game":
		// The player beside the game's own folder: app/sindri-player and app/game.
		if err := os.Mkdir(out, 0700); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(src, "target", "release", a.entry()), filepath.Join(out, a.entry())); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(src, "target")); err != nil {
			return err
		}
		return os.Rename(src, filepath.Join(out, "game"))
	case "Bun web", "Node web":
		dist := "dist"
		if rec.dist != "" {
			dist = rec.dist
		}
		return os.Rename(filepath.Join(src, filepath.FromSlash(dist)), out)
	case "Electron":
		// Rust helpers were built into target; only what moves out of it stays.
		if err := os.RemoveAll(filepath.Join(src, "target")); err != nil {
			return err
		}
		return os.Rename(src, out)
	case "Web", "Node CLI", "pnpm CLI", "Python CLI", "Python app":
		return os.Rename(src, out)
	}
	return fmt.Errorf("no managed build for %s", a.Name)
}

// buildLog keeps the end of a command's output for error messages and shows
// its latest line while it runs.
type buildLog struct {
	data []byte
	line func(string)
}

var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func (l *buildLog) Write(p []byte) (int, error) {
	if l.line != nil {
		lines := strings.FieldsFunc(escapes.ReplaceAllString(string(p), ""), func(r rune) bool { return r == '\n' || r == '\r' })
		for i := len(lines) - 1; i >= 0; i-- {
			if text := strings.TrimSpace(lines[i]); text != "" {
				if len(text) > 240 {
					text = text[:240]
				}
				l.line(strings.ToValidUTF8(text, ""))
				break
			}
		}
	}
	l.data = append(l.data, p...)
	if len(l.data) > 4096 {
		l.data = l.data[len(l.data)-4096:]
	}
	return len(p), nil
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// args are the arguments an app starts with, given its installation folder.
func (a App) args(dir string) []string {
	if a.Kind == "Sindri game" {
		return []string{filepath.Join(dir, "app", "game")}
	}
	if a.Kind == "Electron" {
		return []string{"."}
	}
	return nil
}

// copyStep is a recipe step the center runs itself: copy FROM TO, where FROM
// may be tool:NAME and TO may contain {triple}, the Rust host target.
func copyStep(dir, from, to string, t tools) error {
	if name, ok := strings.CutPrefix(from, "tool:"); ok {
		path, err := t.look(name)
		if err != nil {
			return err
		}
		from = path
	} else {
		from = filepath.Join(dir, filepath.FromSlash(from))
	}
	triple := map[string]string{"linux/amd64": "x86_64-unknown-linux-gnu", "linux/arm64": "aarch64-unknown-linux-gnu",
		"darwin/amd64": "x86_64-apple-darwin", "darwin/arm64": "aarch64-apple-darwin",
		"windows/amd64": "x86_64-pc-windows-msvc", "windows/arm64": "aarch64-pc-windows-msvc"}[runtime.GOOS+"/"+runtime.GOARCH]
	to = filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(to, "{triple}", triple)))
	if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
		return err
	}
	os.Remove(to)
	return copyFile(from, to, 0755)
}
