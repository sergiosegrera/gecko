package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func testRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("REX_BLOCK", "")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run(t, dir, "init", "-q")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "init")
	return dir
}

func hook(t *testing.T, dir, event, prompt string) {
	t.Helper()
	in := `{"session_id":"s","cwd":"` + dir + `","prompt":"` + prompt + `"}`
	if err := runHook(event, "claude", strings.NewReader(in)); err != nil {
		t.Fatal(err)
	}
}

// dotGit is every file under .git, to show that nothing was written there.
func dotGit(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("sh", "-c", "cd "+dir+"/.git && find . -type f -exec shasum {} + | sort").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestTurns(t *testing.T) {
	dir := testRepo(t)
	write(t, dir, "mine.txt", "written before the turn\n")
	before := dotGit(t, dir)

	hook(t, dir, "start", `add\n a line`)
	write(t, dir, "a.txt", "one\ntwo\n")
	write(t, dir, "b.txt", "new\n")
	hook(t, dir, "end", "")
	hook(t, dir, "start", "just a question")
	hook(t, dir, "end", "") // changes nothing, so is forgotten

	if dotGit(t, dir) != before {
		t.Error("the repository was written to")
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	press(m, "3")
	if len(m.turns) != 1 || m.turns[0].Prompt != "add a line" {
		t.Fatalf("turns = %+v", m.turns)
	}
	var paths []string
	for _, it := range m.items[1:] {
		paths = append(paths, it.Path)
	}
	if got := strings.Join(paths, " "); got != "a.txt b.txt" {
		t.Fatalf("files = %q", got)
	}
	// Later work does not show in a finished turn.
	write(t, dir, "a.txt", "one\ntwo\nthree\n")
	refresh(m)
	press(m, "j")
	if added := m.doc.AddedLines(); len(added) != 1 || !added[2] {
		t.Errorf("added = %v", added)
	}
	if !strings.Contains(m.render(), "add a line") {
		t.Error("the prompt is not shown")
	}
	press(m, "h")
	if it := m.current(); it == nil || !it.Dir {
		t.Fatalf("h did not go to the turn: %+v", it)
	}
	press(m, "h")
	if len(m.items) != 1 {
		t.Errorf("turn not closed: %d rows", len(m.items))
	}
	for _, rows := range []int{3, 1} {
		m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		if len(m.items) != rows || m.turnAt(m.current()) == nil {
			t.Errorf("space: %d rows, want %d", len(m.items), rows)
		}
	}
}

// Rex and a hook report the same turn, in either order.
func TestTurnsFromRexAndHooks(t *testing.T) {
	for _, rexFirst := range []bool{true, false} {
		dir := testRepo(t)
		t.Setenv("REX_BLOCK", "block:x")
		w := &watcher{agents: map[string]*agent{"block:x": {name: "claude", state: "idle", root: dir, cwd: dir}},
			cwds: map[string]string{}, follow: func(string) {}}
		rex := func(state string) { w.report("block:x", status{State: state, App: "claude-code"}) }
		w.refreshBaselines()

		if rexFirst {
			rex("working")
		}
		hook(t, dir, "start", "go")
		if !rexFirst {
			rex("working")
		}
		write(t, dir, "a.txt", "changed\n")
		rex("blocked")
		rex("working")
		rex("done")
		hook(t, dir, "end", "")

		s, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		turns := s.Turns()
		if len(turns) != 1 || turns[0].Prompt != "go" || turns[0].End == "" {
			t.Errorf("rexFirst=%v: turns = %+v", rexFirst, turns)
		}
	}
}

// With no hooks, the baseline taken at rest catches an edit made before the
// status arrives.
func TestTurnFromRexAlone(t *testing.T) {
	dir := testRepo(t)
	w := &watcher{agents: map[string]*agent{"b": {name: "pi", state: "idle", root: dir, cwd: dir}},
		cwds: map[string]string{}, follow: func(string) {}}
	w.refreshBaselines()
	write(t, dir, "fast.txt", "quick\n")
	w.report("b", status{State: "working", App: "pi"})

	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.follow = true
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	refresh(m)
	press(m, "3")
	refresh(m) // the view is what asks for unfinished turns
	if it := m.current(); it == nil || it.Path != "fast.txt" {
		t.Errorf("follow selected %+v", it)
	}
	live := repo.turns(true)
	if len(live) != 1 || !live[0].Live || len(live[0].Changes) != 1 || live[0].Changes[0].Path != "fast.txt" {
		t.Fatalf("live turns = %+v", live)
	}
	w.report("b", status{State: "idle", App: "pi"})
	if done := repo.turns(false); len(done) != 1 || done[0].Live {
		t.Errorf("turns = %+v", done)
	}
}

func TestSyncSwitchesRepository(t *testing.T) {
	one := testRepo(t)
	two, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run(t, two, "init", "-q")
	write(t, two, "other.txt", "x\n")

	repo, err := OpenRepo(one)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	stale := m.snapshot()().(snapshotMsg)
	m.sync = true
	m.Update(followMsg{two})
	m.Update(stale) // of the repository we left
	if m.repo.Root != two || len(m.changes) != 0 {
		t.Fatalf("root = %s, changes = %v", m.repo.Root, m.changes)
	}
	refresh(m)
	if len(m.changes) != 1 || m.changes[0].Path != "other.txt" {
		t.Fatalf("changes = %v", m.changes)
	}
	press(m, "a")
	m.Update(followMsg{one})
	if m.repo.Root != two {
		t.Error("switched with sync off")
	}
	press(m, "a")
	if m.repo.Root != one {
		t.Error("turning sync on did not catch up")
	}
}

// An agent run from inside another's turn shares its terminal.
func TestNestedAgentDoesNotEndTurn(t *testing.T) {
	dir := testRepo(t)
	t.Setenv("REX_BLOCK", "block:x")
	say := func(event, session string) {
		in := `{"session_id":"` + session + `","cwd":"` + dir + `","prompt":"` + session + `"}`
		if err := runHook(event, "claude", strings.NewReader(in)); err != nil {
			t.Fatal(err)
		}
	}
	say("start", "outer")
	say("start", "inner")
	write(t, dir, "a.txt", "changed\n")
	say("end", "inner")
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if turns := st.Turns(); len(turns) != 1 || turns[0].Prompt != "outer" || turns[0].End != "" {
		t.Fatalf("turns = %+v", turns)
	}
	say("end", "outer")
	if turns := st.Turns(); len(turns) != 1 || turns[0].End == "" {
		t.Errorf("turns = %+v", turns)
	}
}

// With nothing reporting turns, edits seen by gecko make them.
func TestTurnsWithoutRexOrHooks(t *testing.T) {
	dir := testRepo(t)
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	look := func(after time.Duration) []TurnChanges {
		if _, err := repo.Changes(); err != nil {
			t.Fatal(err)
		}
		repo.recordEdits(now.Add(after))
		return repo.turns(true)
	}
	if got := look(0); len(got) != 0 {
		t.Fatalf("turns before any edit: %+v", got)
	}
	write(t, dir, "a.txt", "two\n")
	if got := look(time.Second); len(got) != 1 || !got[0].Live || got[0].Agent != "edits" {
		t.Fatalf("turns = %+v", got)
	}
	write(t, dir, "b.txt", "new\n")
	if got := look(2 * time.Second); len(got) != 1 || len(got[0].Changes) != 2 {
		t.Fatalf("turns = %+v", got)
	}
	if got := look(time.Minute); len(got) != 1 || got[0].Live {
		t.Fatalf("a quiet spell did not end the turn: %+v", got)
	}
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "two")
	if got := look(2 * time.Minute); len(got) != 1 {
		t.Errorf("a commit made a turn: %+v", got)
	}
	// An agent's own turn takes over.
	hook(t, dir, "start", "go")
	write(t, dir, "a.txt", "three\n")
	if got := look(3 * time.Minute); len(got) != 2 || got[0].Agent != "claude" {
		t.Errorf("turns = %+v", got)
	}
}

func TestWholeTurn(t *testing.T) {
	dir := testRepo(t)
	long := strings.Repeat("please make this change ", 8) + "ENDWORD"
	hook(t, dir, "start", "first")
	write(t, dir, "a.txt", "one\nfirst\n")
	hook(t, dir, "end", "")
	hook(t, dir, "start", long)
	write(t, dir, "a.txt", "one\nfirst\nsecond\n")
	write(t, dir, "b.txt", "bee\n")
	hook(t, dir, "end", "")

	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	refresh(m)
	press(m, "3")
	refresh(m)
	screen := ansi.Strip(m.render())
	for _, want := range []string{"ENDWORD", "claude · today", "M  a.txt  +1", "second", "bee", "now"} {
		if !strings.Contains(screen, want) {
			t.Errorf("missing %q in\n%s", want, screen)
		}
	}
	if m.unseen(m.turns[1]) == false {
		t.Error("the older turn was marked without being looked at")
	}
	press(m, "enter")
	if !m.focusDoc {
		t.Fatal("enter did not go into the diffs")
	}
	press(m, "]", "f", "]", "f")
	if l := m.doc.Lines[m.line]; l.Kind != File || l.Path != "b.txt" {
		t.Errorf("on %+v", l)
	}
	press(m, "]", "t")
	if turn := m.turnAt(m.current()); turn == nil || turn.Prompt != "first" || !m.focusDoc || m.unseen(*turn) {
		t.Errorf("next turn: %+v", turn)
	}
	press(m, "[", "t")
	if turn := m.turnAt(m.current()); turn == nil || turn.Prompt != long {
		t.Errorf("previous turn: %+v", turn)
	}
	// Narrow, side by side and unwrapped still draw.
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	press(m, "s", "w")
	m.render()
}

func TestMiddleTruncation(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{middle("turns_test.go", 11), "turns…st.go"},
		{middle("short.go", 11), "short.go"},
		{shortPath("internal/store/turns_test.go", 22), "interna…/turns_test.go"},
		{shortPath("internal/store/turns_test.go", 11), "…/turn…t.go"},
		{TurnChanges{Changes: []Change{{Path: "README.md"}, {Path: "a"}}}.shortTitle(10), "REA….md +1"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// Opening the turns view loads it at once, and says so meanwhile.
func TestTurnsLoading(t *testing.T) {
	dir := testRepo(t)
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(repo)
	m.async = true
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	before := m.snapshot()().(snapshotMsg) // a refresh already under way
	m.apply(before)
	hook(t, dir, "start", "working on it")
	write(t, dir, "a.txt", "changed\n")

	_, cmd := m.key(tea.KeyPressMsg{Text: "3", Code: '3'})
	if cmd == nil || !strings.Contains(ansi.Strip(m.render()), "loading turns…") {
		t.Fatalf("no loading state:\n%s", ansi.Strip(m.render()))
	}
	m.Update(cmd())
	// The preview is built after the list, so only the list is checked.
	list := ansi.Strip(strings.Join(m.listLines(40, 10), "\n"))
	if len(m.turns) != 1 || !m.turns[0].Live || m.turnsLoading() || !strings.Contains(list, "working on it") {
		t.Fatalf("turns = %+v", m.turns)
	}
	m.apply(before)
	if len(m.turns) != 1 {
		t.Error("a stale refresh took the running turn away")
	}
}

// Claude Code says it is still working when only a background task is.
func TestTurnEndsWhileBackgroundTaskRuns(t *testing.T) {
	dir := testRepo(t)
	w := &watcher{agents: map[string]*agent{"b": {name: "claude", state: "idle", root: dir, cwd: dir}},
		cwds: map[string]string{}, follow: func(string) {}}
	say := func(state, msg string) { w.report("b", status{state, "claude-code", msg}) }
	for _, file := range []string{"one.txt", "two.txt"} {
		say("working", "Writing")
		write(t, dir, file, "x\n")
		say("working", "1 shell still running")
	}
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if turns := s.Turns(); len(turns) != 2 || turns[0].End == "" || turns[1].End == "" {
		t.Errorf("turns = %+v", turns)
	}
}

func TestRunningTurnBeforeAnyEdit(t *testing.T) {
	dir := testRepo(t)
	w := &watcher{agents: map[string]*agent{"b": {name: "claude", state: "idle", root: dir, cwd: dir}},
		cwds: map[string]string{}, follow: func(string) {}}
	w.report("b", status{State: "working", App: "claude-code"})
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := repo.turns(true); len(got) != 0 {
		t.Errorf("a turn with nothing to show: %+v", got)
	}
	hook(t, dir, "start", "what does this do")
	got := repo.turns(true)
	if len(got) != 1 {
		t.Fatalf("turns = %+v", got)
	}
	var text []string
	for _, l := range repo.WholeTurnDoc(got[0], nil).Lines {
		text = append(text, l.Text)
	}
	if !strings.Contains(strings.Join(text, "\n"), "no changes yet") {
		t.Errorf("preview = %q", text)
	}
}
