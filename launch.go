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

func (c *center) launch(a App) (string, error) {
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
	cmd := exec.Command(path)
	if a.Kind == "Electron" {
		cmd.Dir = filepath.Join(c.store.path(a.ID), "app")
		cmd.Args = append(cmd.Args, ".")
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
