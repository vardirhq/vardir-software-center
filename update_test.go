package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"1.2.4", "1.2.3", true}, {"v1.10.0", "1.9.9", true}, {"2.0.0", "10.0.0", false},
		{"1.2.3", "1.2.3", false}, {"1.2.3", "1.2.3-rc.1", true}, {"1.2.3-rc.1", "1.2.3", false},
		{"1.2.3-rc.2", "1.2.3-rc.1", true}, {"1.0.0", "dev", false}, {"latest", "1.0.0", false},
	} {
		if newer(tc.a, tc.b) != tc.want {
			t.Error(tc)
		}
	}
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

func linuxArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	b := new(bytes.Buffer)
	gz := gzip.NewWriter(b)
	w := tar.NewWriter(gz)
	for name, data := range map[string][]byte{"README.md": []byte("readme"), binaryName: binary} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	gz.Close()
	return b.Bytes()
}

func TestSelfUpdate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("archive fixture is the Linux layout")
	}
	defer func(v string, d http.RoundTripper) { version, http.DefaultTransport = v, d }(version, http.DefaultTransport)
	version = "1.0.0"
	binary := []byte("\x7fELF new build")
	archive := linuxArchive(t, binary)
	sum := sha256.Sum256(archive)
	name := assetName(runtime.GOOS, runtime.GOARCH)
	sums := hex.EncodeToString(sum[:]) + "  " + name + "\n"
	tag := "v1.1.0"
	http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
		var data []byte
		switch req.URL.String() {
		case releaseAPI:
			data = []byte(fmt.Sprintf(`{"tag_name":%q,"html_url":"https://github.com/r","body":"notes","assets":[
				{"name":%q,"browser_download_url":"https://github.com/dl/archive","size":%d},
				{"name":"SHA256SUMS","browser_download_url":"https://github.com/dl/sums","size":1}]}`, tag, name, len(archive)))
		case "https://github.com/dl/archive":
			data = archive
		case "https://github.com/dl/sums":
			data = []byte(sums)
		default:
			return nil, fmt.Errorf("unexpected URL %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	r, err := checkSelf()
	if err != nil || !r.Available || r.Version != "1.1.0" || r.Size != int64(len(archive)) {
		t.Fatal(r, err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, binaryName)
	os.WriteFile(exe, []byte("\x7fELF old build"), 0755)

	sums = strings.Repeat("0", 64) + "  " + name + "\n"
	if err = applySelf(r, exe, false, func(string) {}); err == nil {
		t.Fatal("accepted checksum mismatch")
	}
	if data, _ := os.ReadFile(exe); string(data) != "\x7fELF old build" {
		t.Fatal("replaced after failed verification")
	}

	sums = hex.EncodeToString(sum[:]) + "  " + name + "\n"
	if err = applySelf(r, exe, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(exe); !bytes.Equal(data, binary) {
		t.Fatal(string(data))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatal("left files behind", entries)
	}

	name = "not-yet-uploaded.zip"
	if r, err = checkSelf(); err != nil || r.Available {
		t.Fatal("offered a release without packages", r, err)
	}
	tag = "v1.0.0"
	if r, err = checkSelf(); err != nil || r.Available {
		t.Fatal(r, err)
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
