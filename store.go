package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Store string
type Receipt struct {
	ID, SHA, Date string
	Size          int64
}

func (s Store) path(id string) string { return filepath.Join(string(s), id) }
func (s Store) entry(a App) string    { return filepath.Join(s.path(a.ID), "app", a.entry()) }

func readReceipt(dir, id string) (*Receipt, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("unexpected installation path %s", dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, "receipt.json"))
	var r Receipt
	if err != nil || json.Unmarshal(data, &r) != nil || r.ID != id || !commit.MatchString(r.SHA) {
		return nil, fmt.Errorf("unrecognized installation at %s. Nothing was replaced", dir)
	}
	return &r, nil
}

func (s Store) installed(id string) (*Receipt, error) {
	r, err := readReceipt(s.path(id), id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return r, err
}

// A crash between the two renames leaves the previous version in .previous-ID.
func (s Store) recover(id string) error {
	old := s.path(".previous-" + id)
	if _, err := readReceipt(old, id); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	r, err := s.installed(id)
	if err != nil {
		return err
	}
	if r == nil {
		return os.Rename(old, s.path(id))
	}
	return os.RemoveAll(old)
}
func (s Store) publish(a App, sha, stage string) error {
	info, err := os.Lstat(filepath.Join(stage, "app", a.entry()))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("build did not produce %s", a.entry())
	}
	r := Receipt{ID: a.ID, SHA: sha, Date: time.Now().UTC().Format(time.RFC3339)}
	err = filepath.WalkDir(stage, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, e := d.Info()
			if e != nil {
				return e
			}
			r.Size += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	data, _ := json.Marshal(r)
	if err = os.WriteFile(filepath.Join(stage, "receipt.json"), data, 0600); err != nil {
		return err
	}
	if err = s.recover(a.ID); err != nil {
		return err
	}
	current, err := s.installed(a.ID)
	if err != nil {
		return err
	}
	dir, old := s.path(a.ID), s.path(".previous-"+a.ID)
	if current != nil {
		if err = os.Rename(dir, old); err != nil {
			return fmt.Errorf("close %s and try again: %w", a.Name, err)
		}
	}
	if err = os.Rename(stage, dir); err != nil {
		if current != nil {
			return errors.Join(err, os.Rename(old, dir))
		}
		return err
	}
	if current != nil {
		_ = os.RemoveAll(old)
	}
	return nil
}

// report tells the center what an install is doing. phase starts the next of
// phases(a) steps; detail is the latest progress within it.
type report struct {
	phase, detail func(string)
}

// phases counts the phase calls install makes for a.
func (s Store) phases(a App) int {
	setup, _ := s.plan(a)
	n := 3 + len(a.steps()) // download, unpack, steps, check and save
	if a.integrated() {
		n++ // menu entry or command
	}
	if a.admin() {
		n++ // root-owned copy
	}
	if a.Kind == "Sindri game" {
		n += 2 // download and unpack the engine
	}
	for _, tc := range setup {
		n += 2 // download, set up
		if tc.id == "rust" {
			n++ // rustup installs the toolchain
		}
	}
	return n
}

func (s Store) install(a App, sha string, r report) (warning string, err error) {
	work, err := os.MkdirTemp(string(s), ".build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	if err = s.provide(a, r); err != nil {
		return "", err
	}
	r.phase("Downloading " + a.Name + " source at " + sha[:8])
	if err = fetch(a.ID, sha, work, filepath.Join(work, "src"), r); err != nil {
		return "", err
	}
	if a.Kind == "Sindri game" {
		// A game builds against the engine commit it pins.
		data, err := os.ReadFile(filepath.Join(work, "src", ".sindri-engine"))
		pin := strings.TrimSpace(string(data))
		if err != nil || !commit.MatchString(pin) {
			return "", fmt.Errorf("%s does not pin a Sindri engine commit in .sindri-engine", a.Name)
		}
		r.phase("Downloading Sindri engine at " + pin[:8])
		if err = fetch("sindri-engine", pin, work, filepath.Join(work, "engine"), r); err != nil {
			return "", err
		}
	}
	stage := filepath.Join(work, "ready")
	if err = os.Mkdir(stage, 0700); err != nil {
		return "", err
	}
	src, out := filepath.Join(work, "src"), filepath.Join(stage, "app")
	if err = a.build(src, out, s.tools(), r); err != nil {
		return "", err
	}
	r.phase("Checking output and saving installation")
	if a.integrated() && !a.cli() {
		if err = saveIcon(a, []string{src, out}, stage); err != nil {
			return "", err
		}
	}
	if err = s.publish(a, sha, stage); err != nil {
		return "", err
	}
	// The app is installed; what follows only makes it easier to open.
	var warnings []string
	if a.integrated() {
		where := "your applications"
		if a.cli() {
			where = "your commands"
		}
		r.phase("Adding " + a.Name + " to " + where)
		if err = s.integrate(a); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	if a.admin() {
		r.phase("Waiting for administrator approval to install " + a.Name + " for administrator use")
		if err = s.installSystem(a); err != nil {
			warnings = append(warnings, "Administrator setup: "+err.Error()+". Opening "+a.Name+" asks again.")
		}
	}
	return strings.Join(warnings, " "), nil
}
func (s Store) remove(id, sha string) error {
	r, err := s.installed(id)
	if err != nil {
		return err
	}
	if r == nil || r.SHA != sha {
		return fmt.Errorf("installation changed. Refresh and try again")
	}
	if err = s.recover(id); err != nil {
		return err
	}
	trash, err := os.MkdirTemp(string(s), ".remove-")
	if err != nil {
		return err
	}
	if err = os.Rename(s.path(id), filepath.Join(trash, "app")); err != nil {
		os.Remove(trash)
		return err
	}
	return os.RemoveAll(trash)
}

// Settings are the center's own preferences, kept in the library root.
type Settings struct {
	AutoCheck bool   // check for a new center release when it has not been checked for a week
	LastCheck string // RFC 3339 time of the last successful check
}

func (s Store) settings() Settings {
	var v Settings
	data, err := os.ReadFile(filepath.Join(string(s), "settings.json"))
	if err == nil {
		json.Unmarshal(data, &v)
	}
	return v
}
func (s Store) saveSettings(v Settings) error {
	data, _ := json.Marshal(v)
	tmp := filepath.Join(string(s), ".settings.json.tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(string(s), "settings.json"))
}
func (s Store) setAutoCheck(on bool) error {
	v := s.settings()
	v.AutoCheck = on
	return s.saveSettings(v)
}
func (s Store) checked() {
	v := s.settings()
	v.LastCheck = time.Now().UTC().Format(time.RFC3339)
	s.saveSettings(v)
}
