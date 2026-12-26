package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// The config file holds how gecko opens. It can be edited by hand, and the
// toggles write to it, so they are as you left them next time.

// Config is the file's settings. A nil one was left out.
type Config struct {
	Wrap   *bool  `json:"wrap"`
	Split  *bool  `json:"split"`
	Hidden *bool  `json:"hidden"`
	Follow *bool  `json:"follow"`
	Sync   *bool  `json:"sync"`
	Icons  *bool  `json:"icons"`
	Theme  string `json:"theme"` // auto, dark or light
}

func configPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "gecko", "config.json")
}

// readConfig returns the settings in path. A missing file has none.
func readConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err == nil && c.Theme != "" && c.Theme != "auto" && c.Theme != "dark" && c.Theme != "light" {
		err = errors.New("theme must be auto, dark or light")
	}
	return c, err
}

// set changes one setting in the file, leaving the rest as they are, so that
// flags given for one run are not kept, nor another gecko's toggles lost.
func setConfig(path, key string, value any) error {
	all := map[string]any{}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		// A file that can't be read is left for its owner to fix.
		if err := json.Unmarshal(b, &all); err != nil {
			return err
		}
		if all == nil { // the file says "null"
			all = map[string]any{}
		}
	}
	all[key] = value
	if b, err = json.MarshalIndent(all, "", "  "); err != nil {
		return err
	}
	// Write through a link, as a config kept with dotfiles often is.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// A name of its own, as two geckos may write at once.
	tmp, err := os.CreateTemp(filepath.Dir(path), "config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// remember keeps a toggle for next time.
func (m *Model) remember(key string, value any) {
	if m.config == "" {
		return
	}
	if err := setConfig(m.config, key, value); err != nil {
		m.status = "config not saved: " + err.Error()
	}
}

// configure applies the settings to a new model.
func (m *Model) configure(c Config) {
	for _, o := range []struct {
		to   *bool
		from *bool
	}{{&m.wrap, c.Wrap}, {&m.split, c.Split}, {&m.hidden, c.Hidden}, {&m.follow, c.Follow}, {&m.sync, c.Sync}, {&m.icons, c.Icons}} {
		if o.from != nil {
			*o.to = *o.from
		}
	}
	switch c.Theme {
	case "dark":
		m.theme, m.auto = darker, false
	case "light":
		m.theme, m.auto = light, false
	}
}
