package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Desktop integration on Linux. Desktop apps get an application menu entry,
// command-line tools a command in ~/.local/bin, and apps that need root a
// root-owned copy that opens through pkexec. Everything else stays in the library.

// adminApps must run as root: MLDC writes to block devices.
var adminApps = map[string]bool{"minimal-linux-disk-cloner": true}

// appIcons are the icons repositories ship, relative to their source.
var appIcons = map[string]string{
	"sindri-pixel":              "src-tauri/icons/128x128@2x.png",
	"minimal-linux-disk-cloner": "src-tauri/icons/128x128@2x.png",
	"searchy":                   "src-tauri/icons/128x128@2x.png",
	"fattern":                   "src/assets/icons/icon-256.png",
	"dream-pixel-editor":        "public/logo.png",
}

const marker = "# Written by Vardir Software Center"

// systemDir holds root-owned copies of admin apps. A variable for tests.
var systemDir = "/usr/local/lib/vardir"

func (a App) admin() bool      { return adminApps[a.ID] && runtime.GOOS == "linux" }
func (a App) integrated() bool { return runtime.GOOS == "linux" && a.supported() && !a.web() }

func xdgDir(env string, fallback ...string) string {
	if dir := os.Getenv(env); filepath.IsAbs(dir) {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(append([]string{home}, fallback...)...)
}

// command is the name a command-line tool gets in ~/.local/bin.
func (a App) command() string {
	if a.node() {
		return a.ID
	}
	return filepath.Base(a.Binary)
}
func (a App) commandFile() string {
	return filepath.Join(xdgDir("XDG_BIN_HOME", ".local", "bin"), a.command())
}
func (a App) desktopFile() string {
	return filepath.Join(xdgDir("XDG_DATA_HOME", ".local", "share"), "applications", "vardir-"+a.ID+".desktop")
}
func (a App) systemEntry() string { return filepath.Join(systemDir, a.ID, filepath.Base(a.entry())) }
func (s Store) launcher(a App) string {
	return filepath.Join(s.path(a.ID), "launch")
}

// onPath reports whether dir is on PATH, so a command there runs by name.
func onPath(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// launchScript starts the installed app the way the center does.
func (s Store) launchScript(a App, t tools) string {
	b := &strings.Builder{}
	fmt.Fprintf(b, "#!/bin/sh\n%s for %s\n", marker, a.ID)
	entry := s.entry(a)
	switch {
	case a.admin():
		// Without the root-owned copy, open normally; MLDC then only lists devices.
		fmt.Fprintf(b, "[ -x %[1]s ] || exec %[2]s \"$@\"\n", shellQuote(a.systemEntry()), shellQuote(entry))
		fmt.Fprintf(b, "exec pkexec env DISPLAY=\"$DISPLAY\" WAYLAND_DISPLAY=\"$WAYLAND_DISPLAY\" XAUTHORITY=\"$XAUTHORITY\" XDG_RUNTIME_DIR=\"$XDG_RUNTIME_DIR\" DBUS_SESSION_BUS_ADDRESS=\"$DBUS_SESSION_BUS_ADDRESS\" WEBKIT_DISABLE_DMABUF_RENDERER=1 %s \"$@\"\n", shellQuote(a.systemEntry()))
	case a.Kind == "Electron":
		fmt.Fprintf(b, "cd %s || exit 1\n", shellQuote(filepath.Join(s.path(a.ID), "app")))
		if a.ID == "dream-pixel-editor" {
			b.WriteString("export ELECTRON_IS_DEV=0\n")
		}
		fmt.Fprintf(b, "exec %s . \"$@\"\n", shellQuote(entry))
	case a.node():
		node, err := t.look("node")
		if err != nil {
			node = "node"
		}
		fmt.Fprintf(b, "exec %s %s \"$@\"\n", shellQuote(node), shellQuote(entry))
	default:
		b.WriteString("exec " + shellQuote(entry))
		for _, arg := range a.args(s.path(a.ID)) {
			b.WriteString(" " + shellQuote(arg))
		}
		b.WriteString(" \"$@\"\n")
	}
	return b.String()
}

// desktopQuote quotes an Exec argument. Desktop files unescape a value before
// splitting it, so the escapes inside quotes are doubled.
func desktopQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`, "%", "%%")
	return `"` + r.Replace(s) + `"`
}

func (s Store) desktopEntry(a App, icon string) string {
	category := map[string]string{"Productivity": "Office;", "Creative": "Graphics;", "Development": "Development;", "Utilities": "Utility;", "Games": "Game;"}[a.Category]
	b := &strings.Builder{}
	fmt.Fprintf(b, "[Desktop Entry]\n%s\nType=Application\nName=%s\nComment=%s\n", marker, a.Name, a.Summary)
	fmt.Fprintf(b, "Exec=%s\nIcon=%s\nTerminal=false\nCategories=%s\n", desktopQuote(s.launcher(a)), icon, category)
	if a.admin() {
		b.WriteString("Keywords=administrator;root;\n")
	}
	return b.String()
}

// writeOwned writes a file the center owns, and refuses to replace one it did not write.
func writeOwned(path, content string, mode os.FileMode) error {
	if data, err := os.ReadFile(path); err == nil && !strings.Contains(string(data), marker) {
		return fmt.Errorf("%s already exists and was not created by the Software Center", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".vardir-tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeOwned(path string) {
	if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), marker) {
		os.Remove(path)
	}
}

// saveIcon copies the app's icon from its build into the installation, or
// draws one from its initials.
func saveIcon(a App, dirs []string, dest string) error {
	if rel, ok := appIcons[a.ID]; ok {
		for _, dir := range dirs {
			in, err := os.Open(filepath.Join(dir, filepath.FromSlash(rel)))
			if err != nil {
				continue
			}
			defer in.Close()
			out, err := os.Create(filepath.Join(dest, "icon"+filepath.Ext(rel)))
			if err != nil {
				return err
			}
			_, err = io.Copy(out, io.LimitReader(in, 8<<20))
			return errors.Join(err, out.Close())
		}
	}
	initials := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(string([]rune(a.Name)[:min(2, len([]rune(a.Name)))]))
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#201d38"/><stop offset="1" stop-color="#5856e0"/></linearGradient></defs>` +
		`<rect width="128" height="128" rx="28" fill="url(#g)"/><text x="64" y="82" text-anchor="middle" font-family="sans-serif" font-size="52" font-weight="700" letter-spacing="-3" fill="#fff">` + initials + `</text></svg>`
	return os.WriteFile(filepath.Join(dest, "icon.svg"), []byte(svg), 0644)
}

func (s Store) icon(a App) string {
	for _, name := range []string{"icon.png", "icon.svg"} {
		if p := filepath.Join(s.path(a.ID), name); fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// integrate adds an installed app to the menu or command line. It is safe to repeat.
func (s Store) integrate(a App) error {
	if !a.integrated() {
		return nil
	}
	script := s.launchScript(a, s.tools())
	if a.cli() {
		return writeOwned(a.commandFile(), script, 0755)
	}
	if err := os.WriteFile(s.launcher(a), []byte(script), 0700); err != nil {
		return err
	}
	icon := s.icon(a)
	if icon == "" {
		if err := saveIcon(a, nil, s.path(a.ID)); err != nil {
			return err
		}
		icon = s.icon(a)
	}
	return writeOwned(a.desktopFile(), s.desktopEntry(a, icon), 0644)
}

func (s Store) unintegrate(a App) {
	if a.integrated() {
		removeOwned(a.commandFile())
		removeOwned(a.desktopFile())
	}
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// systemCurrent reports whether the root-owned copy matches the installed build.
func (s Store) systemCurrent(a App) bool {
	want, err := fileSum(s.entry(a))
	if err != nil {
		return false
	}
	got, err := fileSum(a.systemEntry())
	return err == nil && got == want
}

func pkexecError(err error, out []byte) error {
	if strings.Contains(strings.ToLower(string(out)), "authentication agent") {
		return errors.New("no polkit authentication agent is running, so nothing can ask for your password. Install and start one, such as hyprpolkitagent on Hyprland or polkit-gnome, then try again")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 126 || exit.ExitCode() == 127) {
		return errors.New("administrator approval was cancelled or refused")
	}
	if text := strings.TrimSpace(string(out)); text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// installSystem copies the build to a root-owned location, so that what runs
// as root cannot be replaced by programs running as the user. It asks for
// administrator approval through pkexec.
func (s Store) installSystem(a App) error {
	if s.systemCurrent(a) {
		return nil
	}
	want, err := fileSum(s.entry(a))
	if err != nil {
		return err
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return errors.New("pkexec (polkit) is needed to run this app as administrator")
	}
	install, err := exec.LookPath("install")
	if err != nil {
		return err
	}
	out, err := exec.Command(pkexec, install, "-D", "-m", "755", "-o", "root", "-g", "root", "--", s.entry(a), a.systemEntry()).CombinedOutput()
	if err != nil {
		return pkexecError(err, out)
	}
	// The build is in a folder the user can write, so check what was copied.
	if got, err := fileSum(a.systemEntry()); err != nil || got != want {
		exec.Command(pkexec, "rm", "-f", "--", a.systemEntry()).Run()
		return errors.New("the administrator copy does not match the build and was removed")
	}
	return nil
}

func (s Store) removeSystem(a App) error {
	dir := filepath.Join(systemDir, a.ID)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) || !a.admin() {
		return nil
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return errors.New("pkexec (polkit) is needed to remove the administrator copy in " + dir)
	}
	out, err := exec.Command(pkexec, "rm", "-rf", "--", dir).CombinedOutput()
	if err != nil {
		return pkexecError(err, out)
	}
	return nil
}

// The center installs itself for the user on Linux: a copy in ~/.local/bin and
// an app menu entry. Self-update replaces that copy in place.
func selfPath() string {
	return filepath.Join(xdgDir("XDG_BIN_HOME", ".local", "bin"), binaryName)
}
func selfDesktopFile() string {
	return filepath.Join(xdgDir("XDG_DATA_HOME", ".local", "share"), "applications", "vardir-software-center.desktop")
}

func runningExe() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	return exe, err
}

// selfInstalled reports whether this process runs from the installed copy.
func selfInstalled() bool {
	exe, err := runningExe()
	return err == nil && runtime.GOOS == "linux" && exe == selfPath()
}

// installSelf copies the running center to selfPath and adds it to the app
// menu. Repeating it refreshes the entry and icon.
func installSelf(root string) error {
	if runtime.GOOS != "linux" {
		return errors.New("adding the Software Center to the app menu is supported on Linux")
	}
	exe, err := runningExe()
	if err != nil {
		return err
	}
	dst := selfPath()
	if exe != dst {
		if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		in, err := os.Open(exe)
		if err != nil {
			return err
		}
		defer in.Close()
		tmp := dst + ".vardir-tmp"
		os.Remove(tmp)
		if err = writeBinary(in, tmp); err != nil {
			os.Remove(tmp)
			return err
		}
		if err = os.Rename(tmp, dst); err != nil {
			return err
		}
	}
	icon, err := assets.ReadFile("ui/icon.svg")
	if err != nil {
		return err
	}
	iconPath := filepath.Join(root, "icon.svg")
	if err = os.WriteFile(iconPath, icon, 0644); err != nil {
		return err
	}
	entry := fmt.Sprintf("[Desktop Entry]\n%s\nType=Application\nName=Vardir Software Center\nComment=Install and update Vardir apps\nExec=%s\nIcon=%s\nTerminal=false\nCategories=System;PackageManager;\nKeywords=vardir;apps;install;\n", marker, desktopQuote(dst), iconPath)
	return writeOwned(selfDesktopFile(), entry, 0644)
}
