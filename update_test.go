package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vardirhq/vardir-software-center/internal/release"
)

// The test binary doubles as a fake center for handOff.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_CENTER") {
	case "serve":
		os.WriteFile(os.Getenv("FAKE_SESSION"), []byte("http://localhost:1234/#"+strings.Repeat("a", 64)), 0600)
		time.Sleep(2 * time.Second) // keep running past handOff's next poll
		os.Exit(0)
	case "crash":
		os.Exit(3)
	case "hang":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAssetNames(t *testing.T) {
	for _, tc := range [][3]string{
		{"linux", "amd64", "vardir-software-center-linux-x64.tar.gz"},
		{"darwin", "arm64", "vardir-software-center-macos-arm64.zip"},
		{"windows", "amd64", "vardir-software-center-windows-x64.zip"},
	} {
		if got := assetName(tc[0], tc[1]); got != tc[2] {
			t.Error(got)
		}
	}
}

// magic is the start of a native executable for the test's OS.
func magic() string {
	return map[string]string{"linux": "\x7fELF", "windows": "MZ", "darwin": "\xcf\xfa\xed\xfe"}[runtime.GOOS]
}

// releaseArchive builds the package tools/package.py would make for this OS.
func releaseArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	b := new(bytes.Buffer)
	if runtime.GOOS == "linux" {
		gz := gzip.NewWriter(b)
		w := tar.NewWriter(gz)
		for name, data := range map[string][]byte{"README.md": []byte("readme"), binaryName: binary} {
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			w.Write(data)
		}
		w.Close()
		gz.Close()
		return b.Bytes()
	}
	files := map[string][]byte{"README.md": []byte("readme"), binaryName + ".exe": binary}
	if runtime.GOOS == "darwin" {
		files = map[string][]byte{
			bundleName + "/Contents/Info.plist":          []byte("plist"),
			bundleName + "/Contents/MacOS/" + binaryName: binary,
			"README.md": []byte("readme"),
		}
	}
	w := zip.NewWriter(b)
	for name, data := range files {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0755)
		f, _ := w.CreateHeader(h)
		f.Write(data)
	}
	w.Close()
	return b.Bytes()
}

// installed creates the current copy that an update replaces and returns its path.
func installed(t *testing.T, content string) (path string, bundle bool, read func() string) {
	dir := t.TempDir()
	if runtime.GOOS == "darwin" {
		path = filepath.Join(dir, bundleName)
		exe := filepath.Join(path, "Contents", "MacOS", binaryName)
		os.MkdirAll(filepath.Dir(exe), 0755)
		os.WriteFile(exe, []byte(content), 0755)
		return path, true, func() string { b, _ := os.ReadFile(exe); return string(b) }
	}
	path = filepath.Join(dir, binaryName)
	os.WriteFile(path, []byte(content), 0755)
	return path, false, func() string { b, _ := os.ReadFile(path); return string(b) }
}

type fakeRelease struct {
	tag, sums, sig string
	archive        []byte
	assets         []string
}

func (f *fakeRelease) serve(req *http.Request) (*http.Response, error) {
	var data []byte
	switch req.URL.String() {
	case releaseAPI:
		var list []string
		for _, a := range f.assets {
			list = append(list, fmt.Sprintf(`{"name":%q,"browser_download_url":"https://github.com/dl/%s","size":%d}`, a, a, len(f.archive)))
		}
		data = []byte(fmt.Sprintf(`{"tag_name":%q,"html_url":"https://github.com/r","body":"notes","assets":[%s]}`, f.tag, strings.Join(list, ",")))
	case "https://github.com/dl/SHA256SUMS":
		data = []byte(f.sums)
	case "https://github.com/dl/SHA256SUMS.sig":
		data = []byte(f.sig)
	case "https://github.com/dl/" + assetName(runtime.GOOS, runtime.GOARCH):
		data = f.archive
	default:
		return nil, fmt.Errorf("unexpected URL %s", req.URL)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func TestSelfUpdate(t *testing.T) {
	defer func(v string, d http.RoundTripper, k []string, run func(string, string) error) {
		version, http.DefaultTransport, release.PublicKeys, runsAs = v, d, k, run
	}(version, http.DefaultTransport, release.PublicKeys, runsAs)
	version = "1.0.0"
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	release.PublicKeys = []string{base64.StdEncoding.EncodeToString(pub)}
	var ran []string
	runsAs = func(path, want string) error {
		ran = append(ran, want)
		if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), magic()) {
			return errors.New("not the downloaded executable")
		}
		return nil
	}

	binary := []byte(magic() + " new build")
	name := assetName(runtime.GOOS, runtime.GOARCH)
	f := &fakeRelease{tag: "v1.1.0", archive: releaseArchive(t, binary), assets: []string{name, "SHA256SUMS", "SHA256SUMS.sig"}}
	sum := sha256.Sum256(f.archive)
	good := hex.EncodeToString(sum[:]) + "  " + name + "\n"
	sign := func(sums string, key ed25519.PrivateKey) {
		f.sums, f.sig = sums, string(release.Sign(key.Seed(), []byte(sums)))
	}
	http.DefaultTransport = transport(f.serve)

	r, err := checkSelf()
	if err != nil || !r.Available || r.Version != "1.1.0" || r.Size != int64(len(f.archive)) {
		t.Fatal(r, err)
	}
	path, bundle, read := installed(t, magic()+" old build")
	for label, setup := range map[string]func(){
		"checksum mismatch": func() { sign(strings.Repeat("0", 64)+"  "+name+"\n", priv) },
		"untrusted key":     func() { sign(good, other) },
		"altered sums":      func() { sign(good, priv); f.sums = strings.Repeat("1", 64) + "  " + name + "\n" },
	} {
		setup()
		if err = applySelf(r, path, bundle, true, func(string) {}); err == nil {
			t.Fatal("accepted", label)
		}
		if read() != magic()+" old build" {
			t.Fatal("replaced after", label)
		}
	}
	if len(ran) != 0 {
		t.Fatal("ran an unverified download")
	}

	sign(good, priv)
	if err = applySelf(r, path, bundle, true, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if read() != string(binary) || len(ran) != 1 || ran[0] != "1.1.0" {
		t.Fatal(read(), ran)
	}
	if err = rollback(path); err != nil {
		t.Fatal(err)
	}
	if read() != magic()+" old build" {
		t.Fatal("rollback did not restore the previous version")
	}
	if err = rollback(path); err == nil {
		t.Fatal("rolled back without a previous version")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatal("left files behind", entries)
	}

	if err = applySelf(r, path, bundle, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path + ".old"); runtime.GOOS != "windows" && err == nil {
		t.Fatal("kept the previous version without rollback")
	}

	f.assets = f.assets[:2]
	if r, err = checkSelf(); err != nil || r.Available {
		t.Fatal("offered a release without a signature", r, err)
	}
	f.assets = []string{"SHA256SUMS", "SHA256SUMS.sig"}
	if r, err = checkSelf(); err != nil || r.Available {
		t.Fatal("offered a release without packages", r, err)
	}
	f.tag = "v1.0.0"
	if r, err = checkSelf(); err != nil || r.Available {
		t.Fatal(r, err)
	}
	release.PublicKeys = nil
	if _, err = checkSelf(); err == nil {
		t.Fatal("checked for updates it could not verify")
	}
}

func TestHandOff(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	session := filepath.Join(t.TempDir(), ".session")
	env := func(mode string) []string {
		return append(os.Environ(), "FAKE_CENTER="+mode, "FAKE_SESSION="+session)
	}
	if err = handOff(exe, session, env("crash"), 10*time.Second); err == nil {
		t.Fatal("accepted a crash")
	}
	start := time.Now()
	if err = handOff(exe, session, env("hang"), time.Second); err == nil || time.Since(start) > 10*time.Second {
		t.Fatal("accepted a start that never served", err)
	}
	if err = handOff(exe, session, env("serve"), 10*time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestSettings(t *testing.T) {
	c := testCenter(t)
	if c.store.settings().AutoCheck {
		t.Fatal("automatic checks are opt-in")
	}
	if v, err := c.action(request{Action: "autocheck", ID: "on"}); err != nil || !v.(Settings).AutoCheck {
		t.Fatal(v, err)
	}
	c.store.checked()
	if s := c.store.settings(); !s.AutoCheck || s.LastCheck == "" {
		t.Fatal(s)
	}
}

func TestSelfUpdateRequiresCheck(t *testing.T) {
	defer func(v string) { version = v }(version)
	c := testCenter(t)
	if _, err := c.action(request{Action: "selfcheck"}); err == nil {
		t.Fatal("development build checked for updates")
	}
	version = "1.0.0"
	if _, err := c.action(request{Action: "selfupdate", SHA: "9.9.9"}); err == nil {
		t.Fatal("updated without a check")
	}
	c.release = &Release{Version: "1.1.0", Available: true}
	if _, err := c.action(request{Action: "selfupdate", SHA: "9.9.9"}); err == nil {
		t.Fatal("accepted a version that was not offered")
	}
}

func TestResumeHandoff(t *testing.T) {
	for _, bad := range []string{"", "1234", "1234:short", "x:" + strings.Repeat("a", 64)} {
		if l, _ := resumed(bad); l != nil {
			l.Close()
			t.Fatal(bad)
		}
	}
}
