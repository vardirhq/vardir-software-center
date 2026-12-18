package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func findApp(t *testing.T, id string) App {
	for _, a := range catalog {
		if a.ID == id {
			return a
		}
	}
	t.Fatal("no app", id)
	return App{}
}

func TestIntegrate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("desktop integration is Linux only")
	}
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("XDG_BIN_HOME", filepath.Join(home, "bin"))
	defer func(dir string) { systemDir = dir }(systemDir)
	systemDir = filepath.Join(home, "system") // never the real root-owned copies
	s := Store(filepath.Join(t.TempDir(), "it's a library"))
	for _, id := range []string{"kist", "lytt", "minimal-linux-disk-cloner"} {
		a := findApp(t, id)
		os.MkdirAll(filepath.Dir(s.entry(a)), 0700)
		os.WriteFile(s.entry(a), []byte("#!/bin/sh\necho ran \"$@\"\n"), 0700)
		if err := s.integrate(a); err != nil {
			t.Fatal(err)
		}
	}
	// A command runs the installed build, even from a path that needs quoting.
	lytt := findApp(t, "lytt")
	out, err := exec.Command(lytt.commandFile(), "a b").Output()
	if err != nil || string(out) != "ran a b\n" {
		t.Fatal(string(out), err)
	}
	kist := findApp(t, "kist")
	entry, err := os.ReadFile(kist.desktopFile())
	if err != nil || !strings.Contains(string(entry), "Name=Kist\n") || !strings.Contains(string(entry), "Icon="+filepath.Join(s.path("kist"), "icon.svg")) {
		t.Fatal(string(entry), err)
	}
	if out, err = exec.Command(s.launcher(kist)).Output(); err != nil || string(out) != "ran\n" {
		t.Fatal(string(out), err)
	}
	// Without the root-owned copy, MLDC opens unprivileged instead of failing.
	mldc := findApp(t, "minimal-linux-disk-cloner")
	if out, err = exec.Command(s.launcher(mldc)).Output(); err != nil || string(out) != "ran\n" {
		t.Fatal(string(out), err)
	}
	script, _ := os.ReadFile(s.launcher(mldc))
	if !strings.Contains(string(script), "pkexec env") || !strings.Contains(string(script), shellQuote(mldc.systemEntry())) {
		t.Fatal(string(script))
	}
	s.unintegrate(lytt)
	s.unintegrate(kist)
	if fileExists(lytt.commandFile()) || fileExists(kist.desktopFile()) {
		t.Fatal("not removed")
	}
	// A file the center did not write is never replaced or removed.
	os.WriteFile(lytt.commandFile(), []byte("mine"), 0755)
	if err = s.integrate(lytt); err == nil {
		t.Fatal("replaced a foreign command")
	}
	s.unintegrate(lytt)
	if data, _ := os.ReadFile(lytt.commandFile()); string(data) != "mine" {
		t.Fatal("removed a foreign command")
	}
}

func TestDesktopQuote(t *testing.T) {
	if got := desktopQuote(`/a b/"x"/$y/50%`); got != `"/a b/\\"x\\"/\\$y/50%%"` {
		t.Fatal(got)
	}
}

func TestInstallSelf(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("XDG_BIN_HOME", filepath.Join(home, "bin"))
	root := t.TempDir()
	if selfInstalled() {
		t.Fatal("test binary counted as installed")
	}
	for range 2 { // repeating refreshes the installation
		if err := installSelf(root); err != nil {
			t.Fatal(err)
		}
	}
	exe, _ := runningExe()
	want, _ := fileSum(exe)
	if got, err := fileSum(selfPath()); err != nil || got != want {
		t.Fatal("copy differs", err)
	}
	entry, err := os.ReadFile(selfDesktopFile())
	if err != nil || !strings.Contains(string(entry), "Exec="+desktopQuote(selfPath())+"\n") || !fileExists(filepath.Join(root, "icon.svg")) {
		t.Fatal(string(entry), err)
	}
}
