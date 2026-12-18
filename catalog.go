package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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
	{"sky-linux", "Sky Linux", "Utilities", "Access Telia Sky and other supported cloud storage accounts on Linux.", "Project", "linux", ""},
	{"nuvibe-music-player", "Nuvibe", "Creative", "Play and organize your music library on the desktop.", "Electron", "", ""},
	{"borough", "Borough", "Games", "Build a little city at your own pace in this Sindri game.", "Project", "", ""},
	{"deploid", "Deploid", "Development", "Package a web app as a native Android application.", "Project", "", ""},
	{"friskr", "Friskr", "Mobile", "Track pantry supplies and expiry dates with barcode scanning.", "Project", "android", ""},
	{"varde", "Varde", "Mobile", "Follow pull requests, CI and AI agent handovers on Android.", "Project", "android", ""},
	{"spor", "Spor", "Mobile", "Keep an offline work journal for physical jobs.", "Project", "android", ""},
	{"fallback-manual", "Fallback Manual", "Mobile", "Look up emergency and survival guidance without a connection.", "Project", "android", ""},
	{"geyma-mobile", "Geyma Mobile", "Mobile", "Review a private memory journal and arrival history on Android.", "Project", "android", ""},
	{"skald-mobile", "Skald Mobile", "Mobile", "Work with Markdown notes on Android.", "Project", "android", ""},
	{"hodd-mobile", "HODD Mobile", "Mobile", "Manage personal collections on Android.", "Project", "android", ""},
	{"nuvibe-mobile", "Nuvibe Mobile", "Mobile", "Browse music on Android.", "Project", "android", ""},
	{"re-code", "RE:CODE", "Development", "Follow calls across JavaScript and TypeScript projects in a local browser workspace.", "Node web", "", ""},
	{"cleanroom", "Cleanroom", "Utilities", "Inspect Android devices and manage installed applications over ADB.", "Project", "", ""},
	{"LibreUpdate", "LibreUpdate", "Utilities", "Review system updates on Fedora and other supported Linux systems.", "Project", "linux", ""},
	{"lacquer", "Lacquer", "Creative", "Master audio in the browser using a WebAssembly audio engine.", "Project", "", ""},
	{"local-code", "Rist", "Development", "Work with a local AI coding agent in the terminal.", "Project", "", ""},
	{"stubshot", "Stubshot", "Development", "Generate repeatable placeholder images from the command line.", "Project", "", ""},
	{"barcode", "Barcode", "Utilities", "Scan barcodes with a phone and send the results to a computer.", "Project", "", ""},
	{"boss-fight", "Boss Kamp", "Games", "Turn household chores into cooperative boss battles.", "Node web", "", ""},
	{"mujaffa-remaster", "Mujaffa Remaster", "Games", "A Norwegian game remastered in Sindri.", "Project", "", ""},
	{"fighting", "Fighting", "Games", "A small combat sandbox for Sindri.", "Project", "", ""},
	{"low-tide-3d", "Low Tide", "Games", "Pilot the Wayfarer across a vanished sea in search of salvage.", "Project", "", ""},
	{"planet-game", "Tiny Worlds", "Games", "Guide Pip home through a series of rocket puzzles.", "Project", "", ""},
	{"stillwater", "Stillwater", "Games", "Explore three fishing spots in a WebGPU game.", "Project", "", ""},
	{"decay-knowledge", "Decay Knowledgebase", "Development", "Learn Sindri’s scripting language with guides and examples.", "Project", "", ""},
	{"sindri-hewn", "Sindri: Hewn", "Creative", "Prepare game assets for Sindri projects.", "Project", "", ""},
	{"skald", "Skald Classic", "Productivity", "Explore the earlier Markdown desktop workspace.", "Electron", "", ""},
	{"sindri-engine-old", "Sindri Engine Classic", "Development", "Explore the earlier version of the Rust game engine.", "Project", "", ""},
}

// compatible reports whether a runs on this OS at all, recipe or not.
func (a App) compatible() bool { return a.Platform == "" || a.Platform == runtime.GOOS }

func (a App) supported() bool {
	return a.Kind != "Project" && a.compatible()
}
func (a App) web() bool { return a.Kind == "Web" || strings.HasSuffix(a.Kind, " web") }
func (a App) cli() bool { return strings.HasSuffix(a.Kind, "CLI") }
func (a App) tools() []string {
	switch a.Kind {
	case "Electron", "Node CLI", "Node web":
		return []string{"node", "npm"}
	case "Tauri":
		return []string{"node", "npm", "cargo", "rustc"}
	case "Rust", "CLI":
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
	case "Node CLI":
		return filepath.FromSlash(a.Binary)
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
	switch a.Kind {
	case "Web": // Already static
	case "Bun web":
		add(".", "bun install --frozen-lockfile")
		add(".", "bun run build")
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
	switch a.Kind {
	case "Rust", "CLI", "Tauri":
		if err := os.Mkdir(out, 0700); err != nil {
			return err
		}
		return os.Rename(filepath.Join(src, "target", "release", a.entry()), filepath.Join(out, a.entry()))
	case "Bun web", "Node web":
		return os.Rename(filepath.Join(src, "dist"), out)
	case "Web", "Electron", "Node CLI":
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
