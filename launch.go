package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

func browser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Run()
}

type site struct {
	url    string
	server *http.Server
	root   *os.Root
}

func (c *center) closeWeb(id string) {
	if s := c.sites[id]; s != nil {
		s.server.Close()
		s.root.Close()
		delete(c.sites, id)
	}
}

// Separate origin per installed web app. Reuse the port to preserve browser storage.
func (c *center) webURL(a App) (string, error) {
	if s := c.sites[a.ID]; s != nil {
		return s.url, nil
	}
	dir := filepath.Dir(c.store.entry(a))
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	portFile := c.store.path(".port-" + a.ID)
	raw, _ := os.ReadFile(portFile)
	port, _ := strconv.Atoi(string(raw))
	if port < 1024 || port > 65535 {
		port = 0
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		root.Close()
		return "", err
	}
	host := listener.Addr().String()
	if err = os.WriteFile(portFile, []byte(strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)), 0600); err != nil {
		root.Close()
		listener.Close()
		return "", err
	}
	files := http.FileServerFS(root.FS())
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Invalid host", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if recipes[a.ID].isolated {
			// What the app's own service worker would add on a static host.
			w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
			w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Service-Worker") != "" {
			http.Error(w, "Service workers disabled for managed apps", 403)
			return
		}
		files.ServeHTTP(w, r)
	})}
	// Use localhost for the center and numeric addresses for application content.
	url := "http://" + host + "/"
	c.sites[a.ID] = &site{url, srv, root}
	go srv.Serve(listener)
	return url, nil
}

func (c *center) launch(a App) (any, error) {
	r, err := c.store.installed(a.ID)
	if err != nil {
		return "", err
	}
	if r == nil {
		return "", fmt.Errorf("install this app first")
	}
	if a.web() {
		return c.webURL(a)
	}
	path := c.store.entry(a)
	if a.cli() {
		return path, nil
	}
	if a.admin() {
		return c.launchAdmin(a), nil
	}
	cmd := exec.Command(path, a.args(c.store.path(a.ID))...)
	if a.Kind == "Electron" {
		cmd.Dir = filepath.Join(c.store.path(a.ID), "app")
		if a.ID == "dream-pixel-editor" {
			cmd.Env = append(os.Environ(), "ELECTRON_IS_DEV=0")
		}
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	go cmd.Wait()
	return "", nil
}

// launchAdmin makes sure the root-owned copy is current, then opens it through
// pkexec. Both can wait on a password prompt, so this runs as a job.
func (c *center) launchAdmin(a App) job {
	if c.job.Running {
		return c.job
	}
	c.job = job{ID: a.ID, Name: a.Name, Running: true, Status: "Waiting for administrator approval", Started: time.Now().UnixMilli()}
	go func() {
		err := c.store.installSystem(a)
		if err == nil {
			if err = c.store.integrate(a); err == nil {
				cmd := exec.Command(c.store.launcher(a))
				if err = cmd.Start(); err == nil {
					go cmd.Wait()
				}
			}
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.job.Running = false
		if err != nil {
			c.job.Status, c.job.Error = "Could not open "+a.Name, err.Error()
			return
		}
		c.job.Status = "Opening " + a.Name + " as administrator"
	}()
	return c.job
}
