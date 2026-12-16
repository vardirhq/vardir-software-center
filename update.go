package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/vardirhq/vardir-software-center/internal/release"
)

// Set at build time by tools/package.py: -ldflags "-X main.version=1.2.3".
var version = "dev"

const (
	selfRepo   = "vardirhq/vardir-software-center"
	bundleName = "Vardir Software Center.app"
	binaryName = "vardir-software-center"
)

var releaseAPI = "https://api.github.com/repos/" + selfRepo + "/releases/latest"

// Release is the newest published release of the center for this system.
type Release struct {
	Current, Version, URL, Notes string
	Available                    bool
	Size                         int64
	asset, archive, sums, sig    string
}

// assetName is the archive tools/package.py produces for this OS and CPU.
func assetName(goos, goarch string) string {
	platform, label, ext := goos, goarch, ".zip"
	if goos == "darwin" {
		platform = "macos"
	}
	if goarch == "amd64" {
		label = "x64"
	}
	if goos == "linux" {
		ext = ".tar.gz"
	}
	return binaryName + "-" + platform + "-" + label + ext
}

// Release assets redirect from github.com to a GitHub storage host. SHA256SUMS is
// signed and the archive is checked against it, so only HTTPS is required here.
func httpsURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS download %q", raw)
	}
	return nil
}

var updateClient = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 5 {
		return errors.New("too many redirects")
	}
	return httpsURL(r.URL.String())
}}

func get(ctx context.Context, raw string, limit int64, w io.Writer) (int64, error) {
	if err := httpsURL(raw); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Vardir-Software-Center/"+version)
	res, err := updateClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("GitHub connection failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 429 {
		return 0, errors.New("GitHub denied access or rate-limited this request. Try again later")
	}
	if res.StatusCode == 404 && raw == releaseAPI {
		return 0, errors.New("no Software Center release has been published yet")
	}
	if res.StatusCode != 200 {
		return 0, fmt.Errorf("GitHub returned %s for %s", res.Status, raw)
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("download from %s exceeds %d bytes", raw, limit)
	}
	return n, err
}

func checkSelf() (*Release, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var body bytes.Buffer
	if _, err := get(ctx, releaseAPI, 4<<20, &body); err != nil {
		return nil, err
	}
	var data struct {
		Tag    string `json:"tag_name"`
		URL    string `json:"html_url"`
		Body   string `json:"body"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body.Bytes(), &data); err != nil || !release.Valid(data.Tag) || data.Draft {
		return nil, errors.New("invalid release response from GitHub")
	}
	r := &Release{Current: version, Version: strings.TrimPrefix(data.Tag, "v"), URL: data.URL, asset: assetName(runtime.GOOS, runtime.GOARCH)}
	if len(data.Body) > 4000 {
		data.Body = data.Body[:4000] + "…"
	}
	r.Notes = data.Body
	for _, a := range data.Assets {
		switch a.Name {
		case r.asset:
			r.archive, r.Size = a.URL, a.Size
		case "SHA256SUMS":
			r.sums = a.URL
		case "SHA256SUMS.sig":
			r.sig = a.URL
		}
	}
	if len(release.PublicKeys) == 0 {
		return nil, errors.New("this build cannot verify updates. Download the latest release from GitHub instead")
	}
	// A release published before CI attaches its packages is offered once they are uploaded.
	r.Available = release.Newer(r.Version, version) && r.archive != "" && r.sums != "" && r.sig != ""
	return r, nil
}

// target is the file or macOS app bundle that an update replaces.
func target() (string, bool, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot locate the running executable: %w", err)
	}
	if runtime.GOOS == "darwin" {
		macos := filepath.Dir(exe)
		contents := filepath.Dir(macos)
		if filepath.Base(macos) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(filepath.Dir(contents), ".app") {
			return filepath.Dir(contents), true, nil
		}
	}
	return exe, false, nil
}

// cleanupUpdate removes the copy an earlier update replaced. Windows cannot
// delete a running executable, and a trial start keeps it for rollback.
func cleanupUpdate() {
	if path, _, err := target(); err == nil {
		os.RemoveAll(path + ".old")
		os.RemoveAll(path + ".failed")
	}
}

func checksum(sums []byte, name string) (string, error) {
	scan := bufio.NewScanner(bytes.NewReader(sums))
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name && len(fields[0]) == 64 {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS does not list %s", name)
}

// applySelf downloads, verifies and test-runs the release, then swaps it in for
// path. The replaced copy stays at path.old when keep is set, for rollback.
// The running process keeps using its own copy until it restarts.
func applySelf(r *Release, path string, bundle, keep bool, log func(string)) error {
	if !r.Available {
		return errors.New("no update available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var sums, sig bytes.Buffer
	if _, err := get(ctx, r.sums, 64<<10, &sums); err != nil {
		return err
	}
	if _, err := get(ctx, r.sig, 4<<10, &sig); err != nil {
		return err
	}
	if err := release.Verify(sums.Bytes(), sig.Bytes()); err != nil {
		return fmt.Errorf("%w. Nothing was replaced", err)
	}
	want, err := checksum(sums.Bytes(), r.asset)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	work, err := os.MkdirTemp(dir, ".vardir-update-")
	if err != nil {
		return fmt.Errorf("cannot write next to %s. Move the Software Center to a folder you own or update it manually: %w", path, err)
	}
	defer os.RemoveAll(work)
	file, err := os.Create(filepath.Join(work, r.asset))
	if err != nil {
		return err
	}
	defer file.Close()
	log("Downloading Software Center " + r.Version)
	hash := sha256.New()
	n, err := get(ctx, r.archive, 256<<20, io.MultiWriter(file, hash))
	if err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return fmt.Errorf("%s does not match SHA256SUMS. Nothing was replaced", r.asset)
	}
	log("Verifying and unpacking")
	next := filepath.Join(work, "next")
	switch {
	case strings.HasSuffix(r.asset, ".tar.gz"):
		err = untarBinary(file, next)
	case bundle:
		var z *zip.Reader
		if z, err = zip.NewReader(file, n); err == nil {
			err = extract(only(z.File, bundleName+"/"), bundleName+"/", next)
		}
		if err == nil {
			err = bundlePermissions(next)
		}
	default:
		name := binaryName + ".exe"
		if runtime.GOOS == "darwin" {
			name = bundleName + "/Contents/MacOS/" + binaryName
		}
		err = unzipBinary(file, n, name, next)
	}
	if err != nil {
		return err
	}
	check := next
	if bundle {
		check = filepath.Join(next, "Contents", "MacOS", binaryName)
	}
	if err = executable(check); err != nil {
		return err
	}
	if err = runsAs(check, r.Version); err != nil {
		return err
	}
	log("Replacing Software Center")
	if err = swap(next, path); err != nil {
		return err
	}
	if !keep && runtime.GOOS != "windows" {
		os.RemoveAll(path + ".old")
	}
	return nil
}

// runsAs starts the downloaded executable with -version before anything is replaced.
var runsAs = func(path, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-version").Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != want {
		return fmt.Errorf("the downloaded Software Center does not run on this system (reported %q, %v). Nothing was replaced", got, err)
	}
	return nil
}

// swap moves next into place and the current copy to path.old.
func swap(next, path string) error {
	old := path + ".old"
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(path, old); err != nil {
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	if err := os.Rename(next, path); err != nil {
		return errors.Join(err, os.Rename(old, path))
	}
	return nil
}

// rollback puts path.old back in place of a version that failed to start.
func rollback(path string) error {
	old, failed := path+".old", path+".failed"
	if _, err := os.Lstat(old); err != nil {
		return fmt.Errorf("no previous version to restore: %w", err)
	}
	if err := os.RemoveAll(failed); err != nil {
		return err
	}
	if err := os.Rename(path, failed); err != nil {
		return err
	}
	if err := os.Rename(old, path); err != nil {
		return errors.Join(err, os.Rename(failed, path))
	}
	os.RemoveAll(failed) // can fail on Windows until the process has exited; cleanupUpdate retries
	return nil
}

// sessionURL is what a running center writes to its .session file once it serves.
var sessionURL = regexp.MustCompile(`^http://localhost:[0-9]{1,5}/#[a-f0-9]{64}$`)

// handOff starts exe and waits until it is serving, or stops it and reports why.
func handOff(exe, session string, env []string, wait time.Duration) error {
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(wait)
	for {
		select {
		case err := <-exited:
			return fmt.Errorf("it exited during startup (%v)", err)
		case <-deadline:
			cmd.Process.Kill()
			<-exited
			return fmt.Errorf("it did not start within %s", wait)
		case <-time.After(100 * time.Millisecond):
			if data, err := os.ReadFile(session); err == nil && sessionURL.Match(data) {
				return nil
			}
		}
	}
}

func executable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 4)
	if _, err = io.ReadFull(f, head); err != nil {
		return err
	}
	magic := map[string][]byte{"linux": []byte("\x7fELF"), "windows": []byte("MZ"), "darwin": {0xcf, 0xfa, 0xed, 0xfe}}[runtime.GOOS]
	if magic != nil && !bytes.HasPrefix(head, magic) {
		return errors.New("downloaded executable is not built for this system")
	}
	return nil
}

func writeBinary(r io.Reader, dest string) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(r, 256<<20))
	return errors.Join(err, out.Close())
}

func untarBinary(file *os.File, dest string) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	archive := tar.NewReader(gz)
	for {
		h, err := archive.Next()
		if err == io.EOF {
			return fmt.Errorf("archive does not contain %s", binaryName)
		}
		if err != nil {
			return err
		}
		if strings.TrimPrefix(h.Name, "./") == binaryName && h.Typeflag == tar.TypeReg {
			return writeBinary(archive, dest)
		}
	}
}

func unzipBinary(file *os.File, size int64, name, dest string) error {
	z, err := zip.NewReader(file, size)
	if err != nil {
		return err
	}
	f, err := z.Open(name)
	if err != nil {
		return fmt.Errorf("archive does not contain %s", name)
	}
	defer f.Close()
	return writeBinary(f, dest)
}

// only keeps the entries under prefix; the package also has a README and licenses beside the bundle.
func only(files []*zip.File, prefix string) []*zip.File {
	var kept []*zip.File
	for _, f := range files {
		if strings.HasPrefix(f.Name, prefix) {
			kept = append(kept, f)
		}
	}
	return kept
}

// extract creates private files; an app bundle needs ordinary permissions.
func bundlePermissions(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if d.IsDir() || info.Mode()&0100 != 0 {
			mode = 0755
		}
		return os.Chmod(p, mode)
	})
}

// updateCommand runs a non-interactive update for -update.
func updateCommand(root string) error {
	guard, err := lock(filepath.Join(root, ".center.lock"))
	if err != nil {
		return errors.New("quit the running Software Center before updating it")
	}
	defer guard.Close()
	if version == "dev" {
		return errors.New("development builds do not update themselves. Pull and rebuild the source instead")
	}
	r, err := checkSelf()
	if err != nil {
		return err
	}
	if !r.Available {
		fmt.Printf("Vardir Software Center %s is up to date.\n", version)
		return nil
	}
	path, bundle, err := target()
	if err != nil {
		return err
	}
	if err = applySelf(r, path, bundle, false, func(s string) { fmt.Println(s) }); err != nil {
		return err
	}
	fmt.Printf("Updated Vardir Software Center %s → %s.\n", version, r.Version)
	return nil
}
