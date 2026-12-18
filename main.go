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
	ID, Name, Status, Error string
	Detail                  string // latest output or download progress
	Step, Total             int    // phases done; Total is 0 when unknown
	Started                 int64  // Unix milliseconds
	Running                 bool
}
type center struct {
	mu          sync.Mutex
	store       Store
	host, token string
	heads       map[string]string
	sites       map[string]*site
	job         job
	exit        chan struct{}
	release     *Release  // newest release from the last selfcheck
	updated     *handover // set when exiting to start an installed update
}

// handover is what the exiting center needs to start, and if necessary roll back, an update.
type handover struct{ exe, path, from, to string }

type item struct {
	App
	Installed                *Receipt
	Supported                bool
	Tools, Missing, Steps    []string
	Setup                    []string // toolchains downloaded before the build
	Hint                     string   // command that installs missing system libraries
	Admin                    bool     // opens as administrator through pkexec
	Menu, Command            string   // menu entry file and command name, once added
	CommandOnPath            bool
	Latest, Error, Path, Art string
}
type request struct{ Action, ID, SHA string }

func (c *center) state() any {
	var list []item
	for _, a := range catalog {
		if !a.compatible() {
			continue // Android apps, or Linux-only apps elsewhere
		}
		setup, missing := c.store.plan(a)
		i := item{App: a, Supported: a.supported(), Tools: a.tools(), Missing: missing, Latest: c.heads[a.ID]}
		if libs := missingLibraries(a); len(libs) > 0 {
			i.Hint = installHint(libs)
		}
		for _, tc := range setup {
			i.Setup = append(i.Setup, tc.name+" from "+tc.site)
		}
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
			if a.integrated() && a.cli() && fileExists(a.commandFile()) {
				i.Command = a.command()
				i.CommandOnPath = onPath(filepath.Dir(a.commandFile()))
			} else if a.integrated() && fileExists(a.desktopFile()) {
				i.Menu = a.desktopFile()
			}
		}
		i.Admin = a.admin()
		list = append(list, i)
	}
	return map[string]any{"apps": list, "platform": runtime.GOOS, "arch": runtime.GOARCH, "job": c.job, "root": c.store, "version": version, "settings": c.store.settings(), "selfInstalled": selfInstalled()}
}
func (c *center) run(a App, sha string) {
	warning, err := c.store.install(a, sha, report{
		phase: func(status string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.job.Step++
			c.job.Status, c.job.Detail = status, ""
		},
		detail: func(text string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.job.Detail = text
		},
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.job.Running = false
	c.job.Detail = ""
	if err != nil {
		c.job.Error = err.Error()
		c.job.Status = "Install failed"
		return
	}
	c.job.Step = c.job.Total
	c.job.Status = a.Name + " installed"
	c.job.Detail = warning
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
	// Resolve before the swap: the running file is renamed aside.
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		err = applySelf(r, path, bundle, true, func(status string) {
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
	c.updated = &handover{exe, path, version, r.Version}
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
			c.store.checked()
		}
		return r, err
	case "installself":
		return true, installSelf(string(c.store))
	case "autocheck":
		if err := c.store.setAutoCheck(q.ID == "on"); err != nil {
			return nil, err
		}
		return c.store.settings(), nil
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
		c.job = job{ID: selfID, Name: "Software Center " + r.Version, Running: true, Status: "Preparing update", Started: time.Now().UnixMilli()}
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
		if _, missing := c.store.plan(a); len(missing) > 0 {
			return nil, fmt.Errorf("missing requirements: %s", strings.Join(missing, ", "))
		}
		if _, err := c.store.installed(a.ID); err != nil {
			return nil, err
		}
		c.closeWeb(a.ID)
		c.job = job{ID: a.ID, Name: a.Name, Running: true, Status: "Preparing", Total: c.store.phases(a), Started: time.Now().UnixMilli()}
		go c.run(a, q.SHA)
		return c.job, nil
	case "remove":
		c.closeWeb(a.ID)
		if a.admin() {
			// Waits for the password prompt without blocking the center.
			c.job = job{ID: a.ID, Name: a.Name, Running: true, Status: "Waiting for administrator approval to remove " + a.Name}
			c.mu.Unlock()
			err := c.store.removeSystem(a)
			c.mu.Lock()
			c.job = job{}
			if err != nil {
				return nil, fmt.Errorf("could not remove the administrator copy: %w", err)
			}
		}
		if err := c.store.remove(a.ID, q.SHA); err != nil {
			return nil, err
		}
		c.store.unintegrate(a)
		return true, nil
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
	install := flag.Bool("install", false, "copy the Software Center to ~/.local/bin, add it to the app menu and exit (Linux)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	// An update hands over the port and token so the open tab reconnects.
	resume, trial, notice := os.Getenv(resumeEnv), os.Getenv(trialEnv), os.Getenv(noticeEnv)
	for _, name := range []string{resumeEnv, trialEnv, noticeEnv} {
		os.Unsetenv(name)
	}
	if trial == "" {
		cleanupUpdate() // a trial start leaves the previous version for rollback
	}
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
	if *install {
		if err = installSelf(root); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Installed %s. Open Vardir Software Center from your app menu.\n", selfPath())
		return
	}
	if selfInstalled() {
		// Keep the menu entry and icon current after an update.
		if err = installSelf(root); err != nil {
			log.Print(err)
		}
	}
	session := filepath.Join(root, ".session")
	guard, err := lock(filepath.Join(root, ".center.lock"))
	if err != nil {
		// A second launch should reopen the UI when the browser tab was closed.
		data, readErr := os.ReadFile(session)
		if readErr == nil && sessionURL.Match(data) {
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
	if notice != "" {
		c.job = job{ID: selfID, Status: "Software Center update rolled back", Error: notice}
	}
	for _, a := range catalog {
		if err = c.store.recover(a.ID); err != nil {
			log.Print(err)
		}
		// Apps installed by earlier versions get menu entries and commands too.
		if r, _ := c.store.installed(a.ID); r != nil {
			if err = c.store.integrate(a); err != nil {
				log.Print(err)
			}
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
	next := c.updated
	c.mu.Unlock()
	if next == nil {
		return
	}
	guard.Close()
	os.Remove(session)
	resumeVar := fmt.Sprintf("%s=%d:%s", resumeEnv, listen.Addr().(*net.TCPAddr).Port, c.token)
	err = handOff(next.exe, session, append(os.Environ(), resumeVar, trialEnv+"=1"), 30*time.Second)
	if err == nil {
		if runtime.GOOS != "windows" {
			os.RemoveAll(next.path + ".old")
		}
		os.Exit(0) // skip deferred cleanup: the new instance owns the session file now
	}
	msg := fmt.Sprintf("Software Center %s did not start: %v. Restored %s.", next.to, err, next.from)
	log.Print(msg)
	if err = rollback(next.path); err != nil {
		log.Fatal("Could not restore the previous version. Download the Software Center again: ", err)
	}
	if err = handOff(next.exe, session, append(os.Environ(), resumeVar, noticeEnv+"="+msg), 30*time.Second); err != nil {
		log.Fatal("Restored the previous version, but could not start it. Start the Software Center again: ", err)
	}
	os.Exit(0)
}

const (
	resumeEnv = "VARDIR_CENTER_RESUME" // port:token of the previous instance
	trialEnv  = "VARDIR_CENTER_TRIAL"  // set on the first start of an update
	noticeEnv = "VARDIR_CENTER_NOTICE" // shown in the interface after a rollback
)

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
