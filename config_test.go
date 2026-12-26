package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTogglesPersist(t *testing.T) {
	dir := testRepo(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := configPath()
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Model {
		m := NewModel(repo)
		c, err := readConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		m.config = path
		m.configure(c)
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
		refresh(m)
		return m
	}
	m := open()
	press(m, "w", "s", ".", "f", "t")
	again := open()
	if again.wrap || !again.split || !again.hidden || !again.follow || again.theme.Name != "light" || again.auto {
		t.Errorf("not kept: wrap=%v split=%v hidden=%v follow=%v theme=%s", again.wrap, again.split, again.hidden, again.follow, again.theme.Name)
	}
	if !again.icons {
		t.Error("an unset setting changed")
	}

	// Other settings stay, and a broken file is not written over.
	os.WriteFile(path, []byte(`{"icons": false, "mine": 1}`), 0o644)
	m = open()
	press(m, "w")
	b, _ := os.ReadFile(path)
	for _, want := range []string{`"icons": false`, `"mine": 1`, `"wrap": false`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
	os.WriteFile(path, []byte(`{oops`), 0o644)
	press(m, "w")
	if b, _ := os.ReadFile(path); string(b) != `{oops` || m.status == "" {
		t.Errorf("file = %s, status = %q", b, m.status)
	}
	if _, err := readConfig(filepath.Join(dir, "none.json")); err != nil {
		t.Errorf("a missing file: %v", err)
	}
}
