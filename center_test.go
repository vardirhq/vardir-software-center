package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCatalog(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range catalog {
		if ids[a.ID] || !regexp.MustCompile("^[a-zA-Z0-9-]+$").MatchString(a.ID) {
			t.Fatal(a.ID)
		}
		ids[a.ID] = true
		if a.Kind == "Project" {
			if a.supported() {
				t.Fatal(a.ID)
			}
			continue
		}
		if !filepath.IsLocal(a.entry()) || a.entry() == "." {
			t.Fatal(a.ID, a.entry())
		}
		if a.Kind != "Web" && a.Kind != "Python app" && len(a.steps()) == 0 {
			t.Fatal("missing recipe", a.ID)
		}
	}
}
func testCenter(t *testing.T) *center {
	return &center{store: Store(t.TempDir()), host: "localhost:12345", token: "secret", heads: map[string]string{}, sites: map[string]*site{}}
}
func TestLoopbackGuards(t *testing.T) {
	c := testCenter(t)
	for _, tc := range []struct {
		host, origin, method, token string
		status                      int
	}{
		{c.host, "http://" + c.host, "POST", c.token, 200},
		{"elsewhere", "http://" + c.host, "POST", c.token, 403},
		{c.host, "https://example.org", "POST", c.token, 403},
		{c.host, "http://" + c.host, "GET", c.token, 403},
		{c.host, "http://" + c.host, "POST", "", 403},
	} {
		req := httptest.NewRequest(tc.method, "http://"+tc.host+"/api", strings.NewReader(`{"Action":"state"}`))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Center-Token", tc.token)
		w := httptest.NewRecorder()
		c.handler().ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestRejectsUnknownOrStaleRequests(t *testing.T) {
	c := testCenter(t)
	for _, req := range []request{
		{"install", "../etc", ""}, {"install", "kyst", strings.Repeat("a", 40)},
		{"install", "kyst", ""}, {"install", "spor", ""}, {"remove", "kyst", ""}, {"launch", "kyst", ""},
	} {
		if _, err := c.action(req); err == nil {
			t.Fatal(req)
		}
	}
	c.job.Running = true
	for _, op := range []string{"remove", "launch", "install", "quit"} {
		if _, err := c.action(request{Action: op, ID: "kyst"}); err == nil {
			t.Fatal(op)
		}
	}
}
func sourceZip(t *testing.T, sha, name string, mode os.FileMode) []byte {
	t.Helper()
	b := new(bytes.Buffer)
	w := zip.NewWriter(b)
	w.SetComment(sha)
	header := &zip.FileHeader{Name: name}
	header.SetMode(mode)
	f, err := w.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, "app ", sha)
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestUnsafeArchives(t *testing.T) {
	for _, name := range []string{"other/index.html", "app/../escape", "app//absolute", "app/a/../../outside", "app/c:drive", "app/..\\escape", "app/pipe"} {
		mode := os.FileMode(0644)
		if name == "app/pipe" {
			mode |= os.ModeNamedPipe
		}
		data := sourceZip(t, "", name, mode)
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if err = extract(z.File, "app/", filepath.Join(t.TempDir(), "src")); err == nil {
			t.Fatal(name)
		}
	}
}

func TestArchiveLinksSkipped(t *testing.T) {
	data := sourceZip(t, "", "app/link", 0777|os.ModeSymlink)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "src")
	if err = extract(z.File, "app/", dir); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(dir, "link")); !os.IsNotExist(err) {
		t.Fatal("link was created", err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInstallUpdateFailureAndRemoval(t *testing.T) {
	c := testCenter(t)
	app := catalog[0]
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	install := func(rev string, broken bool) {
		sha := strings.Repeat(rev, 40)
		http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
			var data []byte
			switch req.URL.String() {
			case "https://api.github.com/repos/vardirhq/kyst/commits/HEAD":
				data = []byte(fmt.Sprintf(`{"sha":"%s"}`, sha))
			case "https://codeload.github.com/vardirhq/kyst/zip/" + sha:
				entry := "index.html"
				if broken {
					entry = "missing"
				}
				data = sourceZip(t, sha, "kyst-"+sha+"/"+entry, 0644)
			default:
				return nil, fmt.Errorf("unexpected URL %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
		})
		if head, err := c.action(request{"check", "kyst", ""}); err != nil || head != sha {
			t.Fatal(head, err)
		}
		if _, err := c.action(request{"install", "kyst", sha}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			v, _ := c.action(request{Action: "job"})
			j := v.(job)
			if !j.Running {
				if broken != (j.Error != "") || (!broken && (j.Total == 0 || j.Step != j.Total)) {
					t.Fatal(j)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
			time.Sleep(time.Millisecond)
		}
	}
	expect := func(rev string) {
		data, err := os.ReadFile(c.store.entry(app))
		if err != nil || string(data) != "app "+strings.Repeat(rev, 40) {
			t.Fatal(string(data), err)
		}
	}
	install("a", false)
	expect("a")
	install("b", true)
	expect("a")
	install("c", false)
	expect("c")
	if err := os.Rename(c.store.path("kyst"), c.store.path(".previous-kyst")); err != nil {
		t.Fatal(err)
	}
	if err := c.store.recover("kyst"); err != nil {
		t.Fatal(err)
	}
	expect("c")
	if err := c.store.remove("kyst", strings.Repeat("a", 40)); err == nil {
		t.Fatal("accepted stale receipt")
	}
	if err := c.store.remove("kyst", strings.Repeat("c", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c.store.path("kyst")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestUnmanagedDirectory(t *testing.T) {
	s := Store(t.TempDir())
	if err := os.Mkdir(s.path("kyst"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.remove("kyst", strings.Repeat("0", 40)); err == nil {
		t.Fatal("removed unrecognized installation")
	}
}
func TestLock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "lock")
	first, err := lock(file)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := lock(file); err == nil {
		t.Fatal("acquired duplicate lock")
	}
}

func TestIncompatibleHidden(t *testing.T) {
	c := testCenter(t)
	apps := c.state().(map[string]any)["apps"].([]item)
	shown := map[string]bool{}
	for _, i := range apps {
		shown[i.ID] = true
	}
	for _, a := range catalog {
		if shown[a.ID] != a.compatible() {
			t.Fatal(a.ID, a.Platform)
		}
	}
	if shown["varde"] {
		t.Fatal("Android app shown")
	}
}

func TestRecipes(t *testing.T) {
	ids := map[string]App{}
	for _, a := range catalog {
		ids[a.ID] = a
	}
	for id, r := range recipes {
		a, ok := ids[id]
		if !ok || a.Kind == "Project" {
			t.Fatal("recipe for an app without a managed kind:", id)
		}
		for _, s := range r.steps {
			if dir, cmd, ok := strings.Cut(s, ": "); !ok || dir == "" || cmd == "" || filepath.IsAbs(dir) {
				t.Fatal(id, s)
			}
		}
	}
	// Every build tool is one the center can download, or a system command.
	for _, a := range catalog {
		for _, tool := range a.tools() {
			provided := tool == "python3"
			for _, tc := range toolchains {
				provided = provided || slices.Contains(tc.provides, tool)
			}
			if !provided {
				t.Fatal(a.ID, "needs", tool)
			}
		}
	}
}

func TestCopyStep(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "daemon"), []byte("bin"), 0700)
	if err := copyStep(dir, "daemon", "bin/daemon-{triple}", tools{}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "bin"))
	if len(entries) != 1 || strings.Contains(entries[0].Name(), "{") || !strings.HasPrefix(entries[0].Name(), "daemon-") {
		t.Fatal(entries)
	}
}
