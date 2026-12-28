package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func snap(t *testing.T, root, name string) (store, string) {
	t.Helper()
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := s.snapshot(name)
	if err != nil {
		t.Fatal(err)
	}
	return s, tree
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func paths(t *testing.T, s store, a, b string) string {
	t.Helper()
	changes, err := s.diff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	var res []string
	for _, c := range changes {
		res = append(res, c.Path)
	}
	return strings.Join(res, " ")
}

// Snapshots leave a split index and the repository's hooks alone.
func TestSnapshotLeavesRepoAlone(t *testing.T) {
	dir := testRepo(t)
	runGit(t, dir, "config", "core.splitIndex", "true")
	runGit(t, dir, "config", "splitIndex.sharedIndexExpire", "now")
	runGit(t, dir, "update-index", "--split-index")
	ran := filepath.Join(t.TempDir(), "ran")
	put(t, filepath.Join(dir, ".git", "hooks"), "post-index-change", "#!/bin/sh\ntouch "+ran+"\n")
	before, _ := filepath.Glob(filepath.Join(dir, ".git", "sharedindex.*"))
	put(t, dir, "new.txt", "x\n")
	s, a := snap(t, dir, "one")
	put(t, dir, "new.txt", "y\n")
	_, b := snap(t, dir, "one")
	after, _ := filepath.Glob(filepath.Join(dir, ".git", "sharedindex.*"))
	if len(before) == 0 || strings.Join(before, " ") != strings.Join(after, " ") {
		t.Errorf("shared indexes %v became %v", before, after)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a repository hook ran")
	}
	if got := paths(t, s, a, b); got != "new.txt" {
		t.Errorf("diff = %q", got)
	}
	runGit(t, dir, "status")
}

func TestSnapshotAwkwardRepos(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a:b")
	if err := os.Rename(testRepo(t), dir); err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".gitignore", "secret\n")
	put(t, dir, "secret", "1\n")
	s, a := snap(t, dir, "one")
	// Tracked despite being ignored, after the private index was seeded.
	runGit(t, dir, "add", "-f", "secret")
	put(t, dir, "secret", "2\n")
	put(t, dir, "big", strings.Repeat("x", bigFile+1))
	put(t, dir, "small", "x\n")
	_, b := snap(t, dir, "one")
	if got := paths(t, s, a, b); got != "secret small" {
		t.Errorf("diff = %q", got)
	}
	// A damaged private index is started over.
	index := filepath.Join(s.dir, "index-"+shortHash("one"))
	if err := os.WriteFile(index, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, c := snap(t, dir, "one"); c != b {
		t.Errorf("tree after damage = %s, want %s", c, b)
	}
}

// A turn that never heard its end is closed by the next prompt.
func TestNextPromptClosesTurn(t *testing.T) {
	dir := testRepo(t)
	hook(t, dir, "start", "first")
	put(t, dir, "one.txt", "1\n")
	s, tree := snap(t, dir, "t")
	if err := s.Begin(Turn{Key: s.Turns()[0].Key, Agent: "claude", Session: s.Turns()[0].Session, Prompt: "second", Start: tree}, true, false); err != nil {
		t.Fatal(err)
	}
	// Too soon to be another prompt's: the first had no time to be merged into.
	turns := s.Turns()
	if len(turns) != 2 || turns[0].End != tree || turns[1].Prompt != "second" {
		t.Errorf("turns = %+v", turns)
	}
}

func TestNullConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setConfig(path, "wrap", true); err != nil {
		t.Fatal(err)
	}
	if c, err := readConfig(path); err != nil || c.Wrap == nil || !*c.Wrap {
		t.Errorf("config = %+v, %v", c, err)
	}
}

func TestSummaryOfClaudeMessages(t *testing.T) {
	for in, want := range map[string]string{
		"<agent-message from=\"a\">\nhi": "agent report",
		"<task-notification>\n<task-id>": "background task",
		"fix  the\nfooter":               "fix the footer",
	} {
		if got := summary(in); got != want {
			t.Errorf("summary(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSubmoduleEdits(t *testing.T) {
	inner, dir := testRepo(t), testRepo(t)
	runGit(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", inner, "lib")
	sub := filepath.Join(dir, "lib")
	put(t, sub, "f.txt", "1\n")
	s, a := snap(t, dir, "one")
	put(t, sub, "f.txt", "2\n")
	_, b := snap(t, dir, "one")
	if got := paths(t, s, a, b); got != "lib/f.txt" {
		t.Fatalf("diff = %q", got)
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	changes, _ := s.diff(a, b)
	docs, err := repo.turnDocs(changes, a, b, nil)
	if err != nil || len(docs["lib/f.txt"].AddedLines()) != 1 {
		t.Errorf("docs = %+v, %v", docs, err)
	}
	if got := runGit(t, sub, "status", "--porcelain"); got != "?? f.txt\n" {
		t.Errorf("submodule status = %q", got)
	}
}

func TestCollect(t *testing.T) {
	dir := testRepo(t)
	put(t, dir, "f", "kept\n")
	s, a := snap(t, dir, "one")
	put(t, dir, "f", "dropped\n")
	snap(t, dir, "one")
	put(t, dir, "f", "end\n")
	_, b := snap(t, dir, "one")
	if err := s.update(func([]Turn) []Turn { return []Turn{{Start: a, End: b, Started: time.Now()}} }); err != nil {
		t.Fatal(err)
	}
	objects := func() []string {
		found, _ := filepath.Glob(filepath.Join(s.dir, "objects", "??", "*"))
		return found
	}
	old := time.Now().Add(-2 * collectEvery)
	for _, f := range objects() {
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	before := len(objects())
	s.collect()
	if after := len(objects()); after >= before {
		t.Errorf("objects %d, then %d", before, after)
	}
	if got := paths(t, s, a, b); got != "f" {
		t.Errorf("diff = %q", got)
	}
	// The dropped content comes back if it is needed again.
	put(t, dir, "f", "dropped\n")
	_, c := snap(t, dir, "one")
	if got := paths(t, s, b, c); got != "f" {
		t.Errorf("diff = %q", got)
	}
}

func TestLease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	me, other := os.Getpid(), os.Getppid()
	if !lease("x", me) || !lease("x", me) || lease("x", other) {
		t.Error("lease not held by the first")
	}
	if !lease("y", 1<<30) || !lease("y", me) {
		t.Error("lease of a process that is gone not taken over")
	}
}

func TestSeenIsShared(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a, b := LoadSeen("/r"), LoadSeen("/r")
	a.Mark(Change{Path: "one", Hash: "1"})
	b.Mark(Change{Path: "two", Hash: "2"})
	a.Save()
	b.Save()
	a.Save()
	for _, s := range []*Seen{a, b} {
		if s.Files["one"] != "1" || s.Files["two"] != "2" {
			t.Errorf("files = %v", s.Files)
		}
	}
	a.Unmark("one")
	a.Save()
	b.Save()
	if _, ok := b.Files["one"]; ok {
		t.Errorf("unmarked elsewhere, still %v", b.Files)
	}
}
