package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		switch k {
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		m.Update(msg)
	}
}

func refresh(m *Model) { m.apply(m.snapshot()().(snapshotMsg)) }

func TestEndToEnd(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "src/a.go", "package a\n\nfunc A() int {\n\treturn 1\n}\n")
	write(t, dir, "old name.txt", "one\ntwo\nthree\n")
	write(t, dir, "gone.txt", "bye\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "init")
	write(t, dir, "src/a.go", "package a\n\nfunc A() int {\n\treturn 2\n}\n")
	run(t, dir, "mv", "old name.txt", "new name.txt")
	os.Remove(filepath.Join(dir, "gone.txt"))
	write(t, dir, "üntracked.txt", "x\x1b[31m\ny\n")

	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	refresh(m)

	got := map[string]byte{}
	for _, c := range m.changes {
		got[c.Path] = c.Status
	}
	want := map[string]byte{"src/a.go": 'M', "new name.txt": 'R', "gone.txt": 'D', "üntracked.txt": '?'}
	if len(got) != len(want) {
		t.Fatalf("changes = %v", got)
	}
	for p, s := range want {
		if got[p] != s {
			t.Errorf("%s = %c, want %c", p, got[p], s)
		}
	}

	m.selectPath("src/a.go")
	m.load()
	text := ansi.Strip(m.render())
	for _, s := range []string{"-     return 1", "+     return 2", "● 4 new"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q in\n%s", s, text)
		}
	}

	// Every screen row must be exactly the window width, in both layouts.
	for _, size := range [][2]int{{80, 24}, {160, 40}, {40, 12}, {20, 6}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(m.render(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d rows", size, len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w != size[0] {
				t.Errorf("%v row %d: width %d", size, i, w)
			}
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// Looking marks a file seen; editing it makes it new again.
	press(m, "l", "]", "c")
	c := m.changeFor("src/a.go")
	if m.seen.IsNew(*c) {
		t.Error("file should be seen")
	}
	if at := m.doc.Lines[m.line].At; at != 4 {
		t.Errorf("editor line = %d, want 4", at)
	}
	write(t, dir, "src/a.go", "package a\n\nfunc A() int {\n\treturn 3000\n}\n")
	refresh(m)
	if !m.seen.IsNew(*m.changeFor("src/a.go")) {
		t.Error("edited file should be new again")
	}

	// Follow jumps to the file written last.
	press(m, "h", "f")
	write(t, dir, "üntracked.txt", "changed\n")
	refresh(m)
	if m.currentPath() != "üntracked.txt" {
		t.Errorf("follow selected %q", m.currentPath())
	}
	if strings.Contains(m.render(), "\x1b[31m\n") {
		t.Error("escape from file content reached the screen")
	}

	// Filter, then the files tree.
	press(m, "/", "a", ".", "g", "o", "enter")
	if m.currentPath() != "src/a.go" {
		t.Errorf("filter selected %q", m.currentPath())
	}
	press(m, "esc", "tab")
	if m.view != FilesView || m.currentPath() != "src/a.go" || !m.open["src"] {
		t.Errorf("files view selected %q", m.currentPath())
	}
	press(m, "h", "h")
	if it := m.current(); it == nil || !it.Dir || it.Open {
		t.Errorf("h h should close the folder, got %+v", it)
	}
}

func TestCleanRepoAndNoCommits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "a.txt", "hi\n")
	run(t, dir, "add", "-A")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	refresh(m)
	if !strings.Contains(ansi.Strip(m.render()), "+ hi") {
		t.Error("staged file in a repo with no commits should show")
	}
	run(t, dir, "commit", "-qm", "init")
	refresh(m)
	press(m, "j", "e", "G", "l")
	if !strings.Contains(ansi.Strip(m.render()), "working tree clean") {
		t.Error("expected clean state")
	}
}
