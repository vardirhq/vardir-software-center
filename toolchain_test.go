package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarball(t *testing.T, entries []tar.Header) *os.File {
	f, err := os.CreateTemp(t.TempDir(), "*.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	for _, h := range entries {
		body := ""
		if h.Typeflag == tar.TypeReg {
			body = "data"
			h.Size = int64(len(body))
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	w.Close()
	gz.Close()
	t.Cleanup(func() { f.Close() })
	return f
}

func TestUntarTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("tarballs are only used on Unix")
	}
	dest := filepath.Join(t.TempDir(), "node")
	f := tarball(t, []tar.Header{
		{Name: "node-v1/bin/", Typeflag: tar.TypeDir, Mode: 0755},
		{Name: "node-v1/bin/node", Typeflag: tar.TypeReg, Mode: 0755},
		{Name: "node-v1/lib/node_modules/npm/bin/npm-cli.js", Typeflag: tar.TypeReg, Mode: 0644},
		{Name: "node-v1/bin/npm", Typeflag: tar.TypeSymlink, Linkname: "../lib/node_modules/npm/bin/npm-cli.js"},
	})
	if err := untarTree(f, "node-v1/", dest); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dest, "bin", "npm")); err != nil || !info.Mode().IsRegular() {
		t.Fatal("npm link not kept", err)
	}
	if info, _ := os.Stat(filepath.Join(dest, "bin", "node")); info.Mode()&0100 == 0 {
		t.Fatal("node is not executable")
	}
	for _, bad := range []tar.Header{
		{Name: "node-v1/bin/x", Typeflag: tar.TypeSymlink, Linkname: "../../outside"},
		{Name: "node-v1/bin/x", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: "node-v1/../x", Typeflag: tar.TypeReg},
		{Name: "other/x", Typeflag: tar.TypeReg},
		{Name: "node-v1/x", Typeflag: tar.TypeLink, Linkname: "node-v1/bin/node"},
	} {
		err := untarTree(tarball(t, []tar.Header{bad}), "node-v1/", filepath.Join(t.TempDir(), "n"))
		if err == nil {
			t.Fatal("accepted", bad.Name, bad.Linkname)
		}
	}
}

func TestManagedToolsFirst(t *testing.T) {
	s := Store(t.TempDir())
	app := App{Kind: "Node CLI"}
	t.Setenv("PATH", "")
	setup, missing := s.plan(app)
	if len(missing) != 0 || len(setup) != 1 || setup[0].id != "node" {
		if _, ok := toolchains[0].file(); ok {
			t.Fatal(setup, missing)
		}
	}
	bin := s.bin("node")
	os.MkdirAll(bin, 0700)
	names := []string{"node", "npm"}
	if runtime.GOOS == "windows" {
		names = []string{"node.exe", "npm.cmd"}
	}
	for _, n := range names {
		os.WriteFile(filepath.Join(bin, n), []byte("x"), 0700)
	}
	// Without a stamp naming the pinned download, the copy is replaced.
	if setup, _ := s.plan(app); len(setup) != 1 || !s.stale(setup[0]) {
		t.Fatal("unstamped copy not replaced", setup)
	}
	f, _ := toolchains[0].file()
	os.WriteFile(filepath.Join(s.toolchainDir("node"), stamp), []byte(f.url), 0600)
	tl := s.tools()
	if got, err := tl.look("npm"); err != nil || filepath.Dir(got) != bin {
		t.Fatal(got, err)
	}
	if setup, missing = s.plan(app); len(setup)+len(missing) != 0 {
		t.Fatal(setup, missing)
	}
	for _, v := range tl.environ() {
		if name, value, _ := strings.Cut(v, "="); strings.EqualFold(name, "PATH") && !strings.HasPrefix(value, bin) {
			t.Fatal(v)
		}
	}
}

func TestToolchainPins(t *testing.T) {
	for _, tc := range toolchains {
		for platform, f := range tc.files {
			if !strings.HasPrefix(f.url, "https://") || len(f.sha256) != 64 || httpsURL(f.url) != nil {
				t.Fatal(tc.id, platform, f)
			}
		}
	}
}

func TestInstallHint(t *testing.T) {
	for release, want := range map[string]string{
		"ID=cachyos\nID_LIKE=arch\n":                     "sudo pacman -S --needed webkit2gtk-4.1",
		"ID=ubuntu\nID_LIKE=debian\n":                    "sudo apt install libwebkit2gtk-4.1-dev",
		"ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n": "sudo dnf install webkit2gtk4.1-devel",
		"ID=nixos\n": "",
	} {
		if got := hintFor(release, []string{"webkit2gtk-4.1"}); got != want {
			t.Errorf("%q: got %q, want %q", release, got, want)
		}
	}
	if got := hintFor("ID=arch\n", []string{"pkg-config"}); got != "sudo pacman -S --needed pkgconf" {
		t.Error(got)
	}
}
