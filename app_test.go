package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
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
	for _, s := range []string{"-     return 1", "+     return 2", "› src/a.go", "+1 -1   3/4", "\ue627 src/a.go"} {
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
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})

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
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	if !strings.Contains(ansi.Strip(m.render()), "+ hi") {
		t.Error("staged file in a repo with no commits should show")
	}
	run(t, dir, "commit", "-qm", "init")
	refresh(m)
	press(m, "j", "e", "G", "l")
	// Wide and narrow panes, with and without room for the drawing.
	for _, size := range [][2]int{{120, 30}, {60, 30}, {30, 8}, {10, 4}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		screen := m.render()
		lines := strings.Split(screen, "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d rows", size, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w != size[0] {
				t.Errorf("%v: row width %d", size, w)
			}
		}
		if size[0] >= 30 && !strings.Contains(ansi.Strip(screen), "working tree clean") {
			t.Errorf("%v: expected clean state:\n%s", size, ansi.Strip(screen))
		}
		if drawn := strings.Contains(screen, "::::"); drawn != (size[1] == 30) {
			t.Errorf("%v: gecko drawn = %v", size, drawn)
		}
	}
}

func TestPreviewLoadsInBackground(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, dir, n, n+"\n")
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	m.async = true
	m.prBusy = true // keep the GitHub lookup out of this test

	// Moving twice before the first preview arrives keeps the old one up, until
	// it has been a while.
	m.move(1)
	first := m.fetch()
	m.move(1)
	if m.docPath != "a.txt" || m.currentPath() != "c.txt" || m.fetch() != nil {
		t.Fatalf("shown %q, selected %q", m.docPath, m.currentPath())
	}
	m.rest()
	if strings.Contains(m.render(), "loading…") {
		t.Error("loading shown at once for a text file")
	}
	m.Update(restMsg{m.rests})
	if !strings.Contains(m.render(), "loading…") {
		t.Error("loading not shown for a slow preview")
	}
	// The stale result is cached, not shown; the wanted one is built next.
	_, next := m.Update(first())
	if m.docPath != "a.txt" || next == nil {
		t.Fatalf("stale preview %q was shown", m.docPath)
	}
	m.Update(next())
	if m.docPath != "c.txt" || m.seen.IsNew(*m.changeFor("c.txt")) {
		t.Errorf("shown %q, want c.txt marked seen", m.docPath)
	}
	// A visited file is immediate.
	m.move(-1)
	if m.docPath != "b.txt" || m.want != nil {
		t.Errorf("shown %q, want cached b.txt", m.docPath)
	}
}

func TestLongPreviewIsColoredAfterItShows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "a.go", "package a\n"+strings.Repeat("var x = 1\n", 3*quickLines))
	write(t, dir, "b.txt", "b\n")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m.async = true
	m.prBusy = true // keep the GitHub lookup out of this test
	refresh(m)
	colored := func() bool { return len(m.doc.Lines[len(m.doc.Lines)-1].Spans) > 1 }

	quick := m.fetch()()
	_, full := m.Update(quick)
	if !m.doc.Partial || colored() || full == nil {
		t.Fatalf("partial %v, colored %v", m.doc.Partial, colored())
	}
	press(m, "l", "G")
	line := m.line
	m.Update(full())
	if m.doc.Partial || !colored() || m.line != line || m.filling != nil {
		t.Errorf("partial %v, colored %v, line %d, want %d", m.doc.Partial, colored(), m.line, line)
	}

	// Moving on gives the second pass up.
	m.cache, m.docKey = cache{}, ""
	m.load()
	_, full = m.Update(m.fetch()())
	press(m, "h", "j")
	if m.filling != nil || full() != nil {
		t.Error("second pass should be canceled")
	}
}

func TestPicturesWaitForTheSelectionToRest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.png", "b.png", "c.png", "d.png"} {
		write(t, dir, n, b.String())
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m.async = true
	m.prBusy = true // keep the GitHub lookup out of this test
	refresh(m)
	pause := func() { m.movedAt = time.Time{} }
	read := func() {
		t.Helper()
		cmd := m.fetch()
		if cmd == nil {
			t.Fatal("nothing to read")
		}
		m.Update(cmd())
	}
	loading := func() bool {
		return len(m.pictures()) == 0 && strings.Contains(m.render(), "loading…")
	}

	// The first of a run of moves is read at once, those after it are not.
	_, cmd := m.Update(nil)
	if cmd == nil || !m.building || !loading() {
		t.Fatal("the first picture should be read at once")
	}
	m.building = false
	press(m, "j")
	first := m.rests
	press(m, "j")
	m.Update(restMsg{first})
	if m.building || !loading() {
		t.Fatal("read a picture while moving")
	}
	// The one rested on is read, and the last is not drawn in the meantime.
	m.Update(restMsg{m.rests})
	if !m.building || !loading() {
		t.Fatal("the picture rested on was not read")
	}
	m.building = false
	read()
	if m.docPath != "c.png" || len(m.pictures()) != 1 {
		t.Fatalf("shown %q with %d pictures", m.docPath, len(m.pictures()))
	}
	pause()
	press(m, "j")
	m.building = false
	if !loading() {
		t.Error("drew the last picture while reading the next")
	}
	read()

	// One already read is drawn at once, unless passed over.
	pause()
	press(m, "k")
	if len(m.pictures()) != 1 {
		t.Error("a picture read before should be drawn at once")
	}
	press(m, "j")
	if !loading() {
		t.Error("drew a picture while moving")
	}
	m.Update(restMsg{m.rests})
	if len(m.pictures()) != 1 {
		t.Error("picture should be drawn once rested on")
	}
}

func TestHiddenFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, ".gitignore", "secret.txt\n")
	write(t, dir, ".github/ci.yml", "a\n")
	write(t, dir, "secret.txt", "a\n")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	if len(m.changes) != 0 || len(m.files) != 0 || !strings.Contains(ansi.Strip(m.render()), "hidden changes: 2") {
		t.Errorf("dotfiles should be hidden: %v", m.files)
	}
	press(m, ".")
	if len(m.changes) != 2 || len(m.files) != 2 {
		t.Errorf("want the two dotfiles and no ignored file, got %v", m.files)
	}
	press(m, ".")
	if len(m.changes) != 0 {
		t.Error("toggle should hide them again")
	}
}

func TestSideBySide(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "a.txt", "keep\nold one\nold two\nold three\nend\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "init")
	write(t, dir, "a.txt", "keep\nnew one\nend\nextra\n")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	refresh(m)
	press(m, "s")

	screen := ansi.Strip(m.render())
	for _, want := range []string{`2 - old one +2 \+ new one`, `3 - old two *\n`, `5 +end +3 +end`, ` 4 \+ extra`} {
		if !regexp.MustCompile(want).MatchString(screen) {
			t.Errorf("missing %q in\n%s", want, screen)
		}
	}
	for _, w := range []int{120, 71, 40, 20} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
		for i, l := range strings.Split(m.render(), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("width %d row %d: %d", w, i, got)
			}
		}
	}

	// The cursor visits every row once, in screen order, and back.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	press(m, "l")
	var seen []string
	for range 6 {
		text := m.doc.Lines[m.line].Text
		if m.doc.Lines[m.line].Kind == Hunk {
			text = "@@"
		}
		seen = append(seen, text)
		press(m, "j")
	}
	want := "@@|keep|new one|old two|old three|end"
	if got := strings.Join(seen, "|"); got != want {
		t.Errorf("cursor order = %q, want %q", got, want)
	}
	press(m, "k", "k", "k", "k", "k", "k", "k", "k")
	if m.line != 0 {
		t.Errorf("k should return to the top, at %d", m.line)
	}
}

func TestNarrow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, dir, "a.txt", "first file\n")
	write(t, dir, "b.txt", "\tsecond := call(alpha, beta, gamma, delta, epsilon, zeta, eta)\n")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
	refresh(m)
	press(m, "j", "k")
	if s := ansi.Strip(m.render()); strings.Contains(s, "first file") || !m.seen.IsNew(*m.changeFor("a.txt")) {
		t.Errorf("list should be alone and nothing seen yet:\n%s", s)
	}
	press(m, "l")
	if s := ansi.Strip(m.render()); !strings.Contains(s, "first file") || strings.Contains(s, "b.txt") {
		t.Errorf("preview should be alone:\n%s", s)
	}
	press(m, "]", "f")
	if s := ansi.Strip(m.render()); !strings.Contains(s, "eta)") || !m.focusDoc {
		t.Errorf("]f should show the whole wrapped next file:\n%s", s)
	}
	press(m, "w")
	if s := ansi.Strip(m.render()); strings.Contains(s, "eta)") || !strings.Contains(s, "›") {
		t.Errorf("unwrapped line should be cut and marked:\n%s", s)
	}
	for _, l := range strings.Split(m.render(), "\n") {
		if w := ansi.StringWidth(l); w != 50 {
			t.Errorf("row width %d", w)
		}
	}
	press(m, "h")
	if m.focusDoc {
		t.Error("h should go back to the list")
	}
}

func TestWrapText(t *testing.T) {
	for _, text := range []string{"", "short", "    call(alpha, beta, gamma, delta, epsilon)", strings.Repeat("x", 40), "界界界界界界界界界界界界"} {
		for _, w := range []int{1, 2, 7, 20} {
			end := 0
			for _, s := range wrapText(text, w) {
				if s.From != end || (s.To <= s.From && text != "") {
					t.Fatalf("%q at %d: gap or empty segment %+v", text, w, s)
				}
				end = s.To
			}
			if end != ansi.StringWidth(text) {
				t.Fatalf("%q at %d: ends at %d", text, w, end)
			}
		}
	}
}

func TestFooterIndicators(t *testing.T) {
	m := &Model{theme: darker, width: 60, wrap: true}
	if got := ansi.Strip(m.footer()); !strings.HasSuffix(got, "wrap ") || strings.Contains(got, "split") {
		t.Errorf("default footer %q", got)
	}
	m.wrap, m.split, m.follow, m.hidden = false, true, true, true
	if got := ansi.Strip(m.footer()); !strings.HasSuffix(got, "nowrap  split  follow  hidden ") || ansi.StringWidth(got) != 60 {
		t.Errorf("footer %q", got)
	}
}

func TestFollowsBranchAndHead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "1")
	write(t, dir, "a.txt", "two\n")
	run(t, dir, "commit", "-qam", "2")
	write(t, dir, "a.txt", "three\n")

	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "main › a.txt") || !strings.Contains(s, "- two") {
		t.Fatalf("before:\n%s", s)
	}
	run(t, dir, "switch", "-qc", "other")
	refresh(m)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "other › a.txt") {
		t.Errorf("branch name did not update:\n%s", s)
	}
	// HEAD moves while the file and its status stay the same.
	run(t, dir, "reset", "-q", "HEAD~1")
	refresh(m)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "- one") || strings.Contains(s, "- two") {
		t.Errorf("diff is stale after HEAD moved:\n%s", s)
	}
}

func TestImagePreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	img := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "big.png", buf.String())
	write(t, dir, "broken.png", "not a picture")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	refresh(m)
	v := m.View()
	if len(v.Images) != 1 || v.Images[0].Image.Bounds().Dx() != maxImageSide {
		t.Fatalf("want one shrunk image, got %+v", v.Images)
	}
	if !strings.Contains(ansi.Strip(m.render()), "2000 × 1000 px") {
		t.Error("missing the image size")
	}
	press(m, "j")
	if len(m.View().Images) != 0 || !strings.Contains(ansi.Strip(m.render()), "could not read image") {
		t.Error("a broken image should show a note")
	}
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 30})
	press(m, "k")
	if len(m.View().Images) != 0 {
		t.Error("no image while the list is alone")
	}
	press(m, "l")
	if len(m.View().Images) != 1 {
		t.Error("the narrow preview should show the image")
	}
}

func TestPullRequestReplacesBranch(t *testing.T) {
	// A stand-in for gh, so the test needs no network.
	bin := t.TempDir()
	script := "#!/bin/sh\necho '{\"number\":42,\"state\":\"'$STATE'\",\"isDraft\":false}'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("STATE", "OPEN")

	m := &Model{repo: &Repo{Root: bin}, theme: darker, width: 60, height: 10, branch: "feature", async: true}
	cmd := m.lookupPR()
	if cmd == nil || m.lookupPR() != nil {
		t.Fatal("want exactly one lookup")
	}
	m.gotPR(cmd().(prMsg))
	if got := ansi.Strip(m.header()); !strings.HasPrefix(got, " feature #42") {
		t.Errorf("header %q", got)
	}
	// A long branch name is cut, never the number.
	m.branch, m.width = strings.Repeat("long-", 20), 40
	if got := ansi.Strip(m.header()); !strings.Contains(got, "… #42") || ansi.StringWidth(got) != 40 {
		t.Errorf("narrow header %q", got)
	}
	m.branch, m.width = "feature", 60
	// Switching branches drops the number straight away, and ignores late answers.
	old := prMsg{m.repo.Root, "feature", m.pr}
	m.branch = "main"
	next := m.lookupPR()
	m.gotPR(old)
	if m.pr != nil || next == nil || !strings.HasPrefix(ansi.Strip(m.header()), " main") {
		t.Errorf("stale pull request shown: %q", ansi.Strip(m.header()))
	}
	t.Setenv("STATE", "MERGED")
	if openPR(bin) != nil {
		t.Error("a merged pull request is not open")
	}
}

func TestWithoutGit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	write(t, dir, "docs/deep/note.txt", "a note\n")
	write(t, dir, "top.txt", "on top\n")
	write(t, dir, ".secret", "x\n")

	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	// Only the top level is read until a folder is opened.
	if got := strings.Join(m.files, " "); got != "docs/ top.txt" || len(m.items) != 2 {
		t.Fatalf("files = %q, %d rows", got, len(m.items))
	}
	press(m, "l", "j", "l", "j")
	if s := ansi.Strip(m.render()); m.currentPath() != "docs/deep/note.txt" || !strings.Contains(s, "a note") {
		t.Fatalf("selected %q:\n%s", m.currentPath(), s)
	}
	// New files appear on refresh, and the folders stay open.
	write(t, dir, "docs/deep/other.txt", "b\n")
	refresh(m)
	if len(m.items) != 5 || m.currentPath() != "docs/deep/note.txt" {
		t.Errorf("%d rows, selected %q", len(m.items), m.currentPath())
	}
	press(m, "/", "d", "e", "e", "p", "enter")
	for _, it := range m.items {
		if strings.HasSuffix(it.Path, "/") {
			t.Errorf("filter listed a folder: %q", it.Path)
		}
	}
	press(m, "esc", "tab")
	if m.view != FilesView || m.status != "not a git repository" {
		t.Errorf("view %d, status %q", m.view, m.status)
	}

	if _, err := OpenRepo(filepath.Join(dir, "top.txt")); err == nil {
		t.Error("a file is not a directory to browse")
	}
	// A repository git cannot open is an error, not a folder to browse.
	write(t, dir, ".git", "gitdir: /nowhere\n")
	if _, err := OpenRepo(dir); err == nil {
		t.Error("want the git error")
	}
}

func TestIdleGecko(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	refresh(m)
	m.async, m.prBusy = true, true

	if m.idle() == nil || m.idle() != nil {
		t.Error("expected exactly one timer at a time")
	}
	still := m.render()
	m.Update(idleMsg{})
	if blink := m.render(); blink == still || strings.Contains(blink, "@") {
		t.Error("expected the gecko to blink")
	}
	// The help screen covers the gecko, so its timer is not renewed.
	m.help = true
	m.Update(idleMsg{})
	if m.idling || m.beat != 0 {
		t.Error("animation should stop when the gecko is hidden")
	}
	// Walking moves the legs, within the space the drawing already takes.
	for i := range geckos {
		one, two := posed(i, pose{gait: 1}), posed(i, pose{gait: 2})
		if slices.Equal(one, two) || len(one) != len(geckos[i]) || len(two) != len(geckos[i]) {
			t.Errorf("gecko %d: legs don't move", i)
		}
		for _, legs := range strides[i] {
			if len(legs) > len(geckos[i])-4 { // the tail alone is below
				t.Errorf("gecko %d: stride covers the tail", i)
			}
		}
		width := 0
		for _, l := range geckos[i] {
			width = max(width, len(l))
		}
		for _, l := range append(one, two...) {
			if len(l) > margin+width {
				t.Errorf("gecko %d: stride too wide: %q", i, l)
			}
		}
	}
	// Every step of the loop keeps the pane its size, walk included.
	m.help = false
	for _, size := range [][2]int{{100, 30}, {48, 22}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i := range idleLoop {
			m.beat = i
			screen := m.render()
			lines := strings.Split(screen, "\n")
			if len(lines) != size[1] || !strings.Contains(ansi.Strip(screen), "working tree clean") {
				t.Fatalf("%v beat %d:\n%s", size, i, ansi.Strip(screen))
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w != size[0] {
					t.Fatalf("%v beat %d: row width %d", size, i, w)
				}
			}
		}
	}
}
