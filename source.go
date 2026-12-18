package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var commit = regexp.MustCompile("^[a-f0-9]{40}$")

func download(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Vardir-Software-Center/"+version)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub connection failed: %w", err)
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == 403 || res.StatusCode == 429 {
			return nil, fmt.Errorf("GitHub denied access or rate-limited this request. Try again later.")
		}
		return nil, fmt.Errorf("GitHub returned %s for %s", res.Status, url)
	}
	return res.Body, nil
}

// counter reports download progress about once per MiB.
type counter struct {
	n, shown int64
	detail   func(string)
}

func (c *counter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	if c.n-c.shown >= 1<<20 {
		c.shown = c.n
		c.detail(fmt.Sprintf("%.1f MiB downloaded", float64(c.n)/(1<<20)))
	}
	return len(p), nil
}

func latest(id string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := download(ctx, "https://api.github.com/repos/vardirhq/"+id+"/commits/HEAD")
	if err != nil {
		return "", err
	}
	defer stream.Close()
	d := json.NewDecoder(io.LimitReader(stream, 1<<20))
	if first, e := d.Token(); e == nil && first == json.Delim('{') {
		for d.More() {
			name, e := d.Token()
			if e != nil {
				break
			}
			if name == "sha" {
				var sha string
				if d.Decode(&sha) == nil && commit.MatchString(sha) {
					return sha, nil
				}
				break
			}
			var skip json.RawMessage
			if d.Decode(&skip) != nil {
				break
			}
		}
	}
	return "", fmt.Errorf("invalid commit response for %s", id)
}

// fetch downloads vardirhq/repo at sha and unpacks it into dest.
func fetch(repo, sha, work, dest string, r report) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	stream, err := download(ctx, "https://codeload.github.com/vardirhq/"+repo+"/zip/"+sha)
	if err != nil {
		return err
	}
	defer stream.Close()
	file, err := os.CreateTemp(work, "download-")
	if err != nil {
		return err
	}
	defer file.Close()
	const limit = 512 << 20
	n, err := io.Copy(io.MultiWriter(file, &counter{detail: r.detail}), io.LimitReader(stream, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("source exceeds 512 MiB")
	}
	r.phase(fmt.Sprintf("Unpacking %.1f MiB of source", float64(n)/(1<<20)))
	z, err := zip.NewReader(file, n)
	if err != nil {
		return err
	}
	if z.Comment != sha {
		return fmt.Errorf("archive revision does not match the confirmed commit")
	}
	return extract(z.File, repo+"-"+sha+"/", dest)
}

func extract(files []*zip.File, prefix, dir string) error {
	if len(files) > 80000 {
		return fmt.Errorf("too many source files")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	var remaining int64 = 2 << 30
	for _, f := range files {
		name, ok := strings.CutPrefix(f.Name, prefix)
		if !ok || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("unexpected archive path %q", f.Name)
		}
		if name == "" {
			continue
		}
		rel, err := filepath.Localize(strings.TrimSuffix(name, "/"))
		if err != nil || rel == "." {
			return fmt.Errorf("invalid archive path %q", name)
		}
		// Links are never created. Repositories sometimes commit leftovers that
		// point outside the tree, such as a packaging tool's downloaded sources.
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("unsupported archive entry %q", name)
		}
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|f.Mode().Perm()&0100)
		if err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(in, remaining+1))
		in.Close()
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		remaining -= n
		if remaining < 0 {
			return fmt.Errorf("unpacked source exceeds 2 GiB")
		}
	}
	return nil
}
