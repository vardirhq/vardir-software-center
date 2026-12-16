package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed ui
var assets embed.FS

type job struct {
	ID, Status, Error string
	Running           bool
}
type center struct {
	mu          sync.Mutex
	store       Store
	host, token string
	heads       map[string]string
	sites       map[string]*site
	job         job
	exit        chan struct{}
	release     *Release // newest release from the last selfcheck
	restart     string   // executable to run after an update, set when exiting
}

type item struct {
	App
	Installed                *Receipt
	Supported                bool
	Tools, Missing, Steps    []string
	Latest, Error, Path, Art string
}
type request struct{ Action, ID, SHA string }

func (c *center) state() any {
	var list []item
	for _, a := range catalog {
		i := item{App: a, Supported: a.supported(), Tools: a.tools(), Missing: a.missing(), Latest: c.heads[a.ID]}
		for _, s := range a.steps() {
			i.Steps = append(i.Steps, strings.Join(s.args, " "))
		}
		if _, err := fs.Stat(assets, "ui/art/"+a.ID+".webp"); err == nil {
			i.Art = "art/" + a.ID + ".webp"
		}
		r, err := c.store.installed(a.ID)
		if err != nil {
			i.Error = err.Error()
		} else if r != nil {
			i.Installed = r
			i.Path = c.store.entry(a)
		}
		list = append(list, i)
	}
	return map[string]any{"apps": list, "platform": runtime.GOOS, "arch": runtime.GOARCH, "job": c.job, "root": c.store, "version": version}
}
func (c *center) run(a App, sha string) {
	err := c.store.install(a, sha, func(status string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.job.Status = status
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.job.Running = false
	if err != nil {
		c.job.Error = err.Error()
		c.job.Status = "Install failed"
		return
	}
	c.job.Status = a.Name + " installed"
}

const selfID = "software-center"

// quit stops the server. Call with c.mu held.
func (c *center) quit() {
	select {
	case c.exit <- struct{}{}:
	default:
	}
}

func (c *center) selfUpdate(r *Release, path string, bundle bool) {
	// Resolve before the swap: the running file is renamed aside and deleted.
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		err = applySelf(r, path, bundle, func(status string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.job.Status = status
		})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.job.Running = false
	if err != nil {
		c.job.Error = err.Error()
		c.job.Status = "Software Center update failed"
		return
	}
	c.job.Status = "Restarting Software Center " + r.Version
	c.restart = exe
	c.quit()
}

func (c *center) action(q request) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch q.Action {
	case "state":
		return c.state(), nil
	case "job":
		return c.job, nil
	case "quit":
		if c.job.Running {
			return nil, fmt.Errorf("wait for the current build to finish")
		}
		c.quit()
		return true, nil
	case "selfcheck":
		if version == "dev" {
			return nil, fmt.Errorf("this is a development build. Pull and rebuild the source to update it")
		}
		c.mu.Unlock()
		r, err := checkSelf()
		c.mu.Lock()
		if err == nil {
			c.release = r
		}
		return r, err
	case "selfupdate":
		if c.job.Running {
			return nil, fmt.Errorf("another operation is running")
		}
		r := c.release
		if r == nil || !r.Available || q.SHA != r.Version {
			return nil, fmt.Errorf("check for a Software Center update first")
		}
		path, bundle, err := target()
		if err != nil {
			return nil, err
		}
		c.job = job{ID: selfID, Running: true, Status: "Preparing update"}
		go c.selfUpdate(r, path, bundle)
		return c.job, nil
	}
	var a App
	for _, app := range catalog {
		if app.ID == q.ID {
			a = app
			break
		}
	}
	if a.ID == "" || !a.supported() {
		return nil, fmt.Errorf("no managed package for this system")
	}
	if q.Action == "check" {
		c.mu.Unlock()
		sha, err := latest(a.ID)
		c.mu.Lock()
		if err == nil {
			c.heads[a.ID] = sha
		}
		return sha, err
	}
	if c.job.Running {
		return nil, fmt.Errorf("another operation is running")
	}
	switch q.Action {
	case "install":
		if !commit.MatchString(q.SHA) || q.SHA != c.heads[a.ID] {
			return nil, fmt.Errorf("check the latest revision before installing")
		}
		if missing := a.missing(); len(missing) > 0 {
			return nil, fmt.Errorf("missing tools: %s", strings.Join(missing, ", "))
		}
		if _, err := c.store.installed(a.ID); err != nil {
			return nil, err
		}
		c.closeWeb(a.ID)
		c.job = job{ID: a.ID, Running: true, Status: "Preparing"}
		go c.run(a, q.SHA)
		return c.job, nil
	case "remove":
		c.closeWeb(a.ID)
		return true, c.store.remove(a.ID, q.SHA)
	case "launch":
		return c.launch(a)
	}
	return nil, fmt.Errorf("unknown action")
}

func (c *center) handler() http.Handler {
	files, _ := fs.Sub(assets, "ui")
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; worker-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != c.host {
			http.Error(w, "Invalid host", 403)
			return
		}
		if r.URL.Path != "/api" {
			static.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.Header.Get("Origin") != "http://"+c.host || r.Header.Get("X-Center-Token") != c.token {
			http.Error(w, "Open the original Software Center link to reconnect.", 403)
			return
		}
		var q request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&q); err != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		result, err := c.action(q)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
}

func openCenter(url string, printOnly bool) {
	if printOnly || browser(url) != nil {
		fmt.Println(url)
	}
}

func main() {
	noOpen := flag.Bool("no-open", false, "print the private local URL without launching a browser")
	data := flag.String("data", "", "managed installation directory")
	update := flag.Bool("update", false, "update the Software Center to the latest release and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	// An update hands over the port and token so the open tab reconnects.
	resume := os.Getenv(resumeEnv)
	os.Unsetenv(resumeEnv)
	cleanupUpdate()
	if *data == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		if runtime.GOOS == "linux" {
			root = os.Getenv("XDG_DATA_HOME")
			if !filepath.IsAbs(root) {
				home, err := os.UserHomeDir()
				if err != nil {
					log.Fatal(err)
				}
				root = filepath.Join(home, ".local", "share")
			}
		}
		*data = filepath.Join(root, "Vardir", "SoftwareCenter")
	}
	root, err := filepath.Abs(*data)
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		log.Fatal(err)
	}
	if *update {
		if err = updateCommand(root); err != nil {
			log.Fatal(err)
		}
		return
	}
	session := filepath.Join(root, ".session")
	guard, err := lock(filepath.Join(root, ".center.lock"))
	if err != nil {
		// A second launch should reopen the UI when the browser tab was closed.
		data, readErr := os.ReadFile(session)
		if readErr == nil && regexp.MustCompile(`^http://localhost:[0-9]{1,5}/#[a-f0-9]{64}$`).Match(data) {
			openCenter(string(data), *noOpen)
			return
		}
		log.Fatal("Cannot lock software center: ", err)
	}
	defer guard.Close()
	listen, token := resumed(resume)
	reconnect := listen != nil
	if !reconnect {
		if listen, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
			log.Fatal(err)
		}
		secret := make([]byte, 32)
		rand.Read(secret)
		token = hex.EncodeToString(secret)
	}
	c := center{store: Store(root), host: fmt.Sprintf("localhost:%d", listen.Addr().(*net.TCPAddr).Port), token: token, heads: map[string]string{}, sites: map[string]*site{}, exit: make(chan struct{}, 1)}
	for _, a := range catalog {
		if err = c.store.recover(a.ID); err != nil {
			log.Print(err)
		}
	}
	url := "http://" + c.host + "/#" + c.token
	srv := http.Server{Handler: c.handler(), ReadHeaderTimeout: 5 * time.Second}
	_ = os.Remove(session)
	if err = os.WriteFile(session, []byte(url), 0600); err != nil {
		log.Fatal(err)
	}
	defer os.Remove(session)
	if !reconnect {
		go openCenter(url, *noOpen)
	}
	go func() { <-c.exit; time.Sleep(200 * time.Millisecond); srv.Close() }()
	if err = srv.Serve(listen); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	c.mu.Lock()
	next := c.restart
	c.mu.Unlock()
	if next == "" {
		return
	}
	guard.Close()
	os.Remove(session)
	env := append(os.Environ(), fmt.Sprintf("%s=%d:%s", resumeEnv, listen.Addr().(*net.TCPAddr).Port, c.token))
	if err = restart(next, env); err != nil {
		log.Fatal("Updated, but could not restart. Start the Software Center again: ", err)
	}
	os.Exit(0) // skip deferred cleanup: the new instance owns the session file now
}

const resumeEnv = "VARDIR_CENTER_RESUME"

// resumed listens on the previous instance's port with its token, or returns nil.
func resumed(handoff string) (net.Listener, string) {
	port, token, ok := strings.Cut(handoff, ":")
	if n, err := strconv.Atoi(port); !ok || err != nil || n < 1024 || n > 65535 || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return nil, ""
	}
	for range 20 {
		if l, err := net.Listen("tcp4", "127.0.0.1:"+port); err == nil {
			return l, token
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, ""
}
