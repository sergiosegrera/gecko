package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// A turn is what one agent did between a prompt and its answer. Its changes are
// the difference between two snapshots of the working tree. Snapshots are git
// trees written through a private index into a private object directory, so
// nothing is staged and the repository's index, objects and refs are untouched.

const (
	keepTurns = 50
	keepFor   = 7 * 24 * time.Hour
	openFor   = 12 * time.Hour   // a turn still open after this lost its end
	nestedFor = 10 * time.Minute // how long another session counts as nested
	gitFor    = 30 * time.Second // for one snapshot
	bigFile   = 10 << 20         // larger untracked files are left out
)

// Turn is one recorded turn. End is empty while the agent is still working.
type Turn struct {
	ID      string    `json:"id"`
	Key     string    `json:"key"` // the Rex block, or the agent's session
	Agent   string    `json:"agent"`
	Session string    `json:"session,omitempty"` // only known to hooks
	Prompt  string    `json:"prompt,omitempty"`  // only known to hooks
	Start   string    `json:"start"`
	End     string    `json:"end,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended"`
	// The last tree an "edits" turn saw, and when, to end it by if gecko quits.
	Last    string    `json:"last,omitempty"`
	Touched time.Time `json:"touched"`
}

// store is the turns of one repository, kept in the user cache directory.
type store struct{ root, dir string }

func cacheDir(parts ...string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{dir, "gecko"}, parts...)...), nil
}

func shortHash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func openStore(root string) (store, error) {
	dir, err := cacheDir("turns", shortHash(root))
	if err != nil {
		return store{}, err
	}
	s := store{root, dir}
	// Once every turn has expired, drop the snapshots along with them.
	if st, err := os.Stat(s.file()); err == nil && time.Since(st.ModTime()) > keepFor {
		os.RemoveAll(dir)
	}
	if err := os.MkdirAll(filepath.Join(dir, "objects", "info"), 0o700); err != nil {
		return s, err
	}
	// Indexes of sessions and geckos long gone.
	old, _ := filepath.Glob(filepath.Join(dir, "index-*"))
	for _, f := range old {
		if st, err := os.Stat(f); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
			os.Remove(f)
		}
	}
	// Snapshots are read alongside the repository's own objects. A file, unlike
	// GIT_ALTERNATE_OBJECT_DIRECTORIES, can name a path holding a colon.
	objects, err := s.gitPath("objects")
	if err != nil {
		return s, err
	}
	return s, s.addAlternate(objects)
}

// addAlternate lets snapshots read another repository's objects.
func (s store) addAlternate(objects string) error {
	path := filepath.Join(s.dir, "objects", "info", "alternates")
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if slices.Contains(strings.Split(string(b), "\n"), objects) {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(objects + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// gitPath is where the repository keeps name, which in a worktree is not .git.
func (s store) gitPath(name string) (string, error) {
	out, err := git(s.root, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(out))
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.root, p)
	}
	return p, nil
}

// env points git at the private object directory.
func (s store) env() []string {
	return []string{"GIT_OBJECT_DIRECTORY=" + filepath.Join(s.dir, "objects")}
}

// snapshot writes the working tree, ignored files aside, and returns its tree.
// Each caller names its own index, so that they don't block each other.
func (s store) snapshot(name string) (string, error) {
	index := filepath.Join(s.dir, "index-"+shortHash(name))
	if st, err := os.Stat(index + ".lock"); err == nil && time.Since(st.ModTime()) > time.Minute {
		os.Remove(index + ".lock") // left behind by a killed process
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitFor)
	defer cancel()
	if _, err := os.Stat(index); err != nil {
		s.seed(ctx, index)
	}
	tree, err := s.writeTree(ctx, index)
	// An index can be damaged, or name objects since collected: start it over,
	// the second time without the repository's.
	for _, seed := range []bool{true, false} {
		if err == nil || ctx.Err() != nil || strings.Contains(err.Error(), "index.lock") {
			break
		}
		os.Remove(index)
		if seed {
			s.seed(ctx, index)
		}
		tree, err = s.writeTree(ctx, index)
	}
	if err != nil {
		return "", err
	}
	return s.withSubmodules(ctx, name, index, tree)
}

// withSubmodules replaces each submodule's commit in tree with its working
// tree, so that edits not yet committed there are part of the snapshot.
func (s store) withSubmodules(ctx context.Context, name, index, tree string) (string, error) {
	if _, err := os.Stat(filepath.Join(s.root, ".gitmodules")); err != nil {
		return tree, nil
	}
	out, err := s.snapshotGit(ctx, index, "ls-files", "-s", "-z")
	if err != nil {
		return "", err
	}
	subtrees := map[string]string{}
	for _, entry := range strings.Split(string(out), "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		if !ok || !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		inner := store{filepath.Join(s.root, p), s.dir}
		if _, err := os.Stat(filepath.Join(inner.root, ".git")); err != nil {
			continue // not checked out
		}
		objects, err := inner.gitPath("objects")
		if err == nil {
			err = s.addAlternate(objects)
		}
		if err != nil {
			return "", err
		}
		if subtrees[p], err = inner.snapshot(name + "\x00" + p); err != nil {
			return "", err
		}
	}
	if len(subtrees) == 0 {
		return tree, nil
	}
	// Put together in a copy: the private index keeps the submodules as such.
	b, err := os.ReadFile(index)
	if err != nil {
		return "", err
	}
	whole := index + "-whole"
	if err := os.WriteFile(whole, b, 0o600); err != nil {
		return "", err
	}
	defer os.Remove(whole)
	for p, subtree := range subtrees {
		if _, err := s.snapshotGit(ctx, whole, "update-index", "--force-remove", "--", p); err != nil {
			return "", err
		}
		if _, err := s.snapshotGit(ctx, whole, "read-tree", "--prefix="+p+"/", subtree); err != nil {
			return "", err
		}
	}
	out, err = s.snapshotGit(ctx, whole, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// snapshotGit runs git on a private index. The repository's hooks are not run,
// and its shared index is neither used nor expired.
func (s store) snapshotGit(ctx context.Context, index string, args ...string) ([]byte, error) {
	config := []string{"-c", "core.splitIndex=false", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
	return gitContext(ctx, s.root, append(s.env(), "GIT_INDEX_FILE="+index), append(config, args...)...)
}

func (s store) writeTree(ctx context.Context, index string) (string, error) {
	add := []string{"add", "-A", "--ignore-errors", "--", "."}
	others, err := gitContext(ctx, s.root, nil, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return "", err
	}
	for _, p := range strings.Split(string(others), "\x00") {
		if st, err := os.Lstat(filepath.Join(s.root, p)); p != "" && err == nil && st.Mode().IsRegular() && st.Size() > bigFile {
			add = append(add, ":(exclude,top,literal)"+p)
		}
	}
	// A file that can't be added must not lose the rest of the snapshot. The
	// pathspecs are magic here, so --literal-pathspecs is turned back off.
	_, addErr := s.snapshotGit(ctx, index, append([]string{"--no-literal-pathspecs"}, add...)...)
	if addErr != nil && strings.Contains(addErr.Error(), "index.lock") {
		return "", addErr
	}
	// Files tracked despite being ignored may be newer than the seed.
	forced, err := gitContext(ctx, s.root, nil, "ls-files", "-z", "--cached", "--ignored", "--exclude-standard")
	if err != nil {
		return "", err
	}
	if len(forced) > 0 {
		paths := strings.Split(strings.TrimSuffix(string(forced), "\x00"), "\x00")
		for chunk := range slices.Chunk(paths, 500) {
			if _, err := s.snapshotGit(ctx, index, append([]string{"add", "-A", "-f", "--ignore-errors", "--"}, chunk...)...); err != nil && ctx.Err() != nil {
				return "", err
			}
		}
	}
	out, err := s.snapshotGit(ctx, index, "write-tree")
	if err != nil {
		return "", fmt.Errorf("snapshot: %v %v", addErr, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// seed starts a private index from the repository's, so the first snapshot only
// reads the files that changed. The time is kept: git compares files against it.
func (s store) seed(ctx context.Context, index string) {
	from, err := s.gitPath("index")
	if err != nil {
		return
	}
	in, err := os.Open(from)
	if err != nil {
		return
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return
	}
	out, err := os.CreateTemp(s.dir, "seed-*")
	if err != nil {
		return
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err != nil || cerr != nil {
		return
	}
	// A split index needs its shared half, which lives in the repository: write
	// the private copy whole. It fails harmlessly on any other index.
	if shared, _ := filepath.Glob(filepath.Join(filepath.Dir(from), "sharedindex.*")); len(shared) > 0 {
		if _, err := s.snapshotGit(ctx, out.Name(), "update-index", "--no-split-index"); err != nil {
			return
		}
	}
	_ = os.Chtimes(out.Name(), st.ModTime(), st.ModTime())
	_ = os.Rename(out.Name(), index)
}

func (s store) file() string { return filepath.Join(s.dir, "turns.json") }

// Turns lists the recorded turns, oldest first.
func (s store) Turns() []Turn {
	var turns []Turn
	if b, err := os.ReadFile(s.file()); err == nil {
		_ = json.Unmarshal(b, &turns)
	}
	return turns
}

// update changes the list under a lock: hooks and any number of geckos write it.
func (s store) update(f func([]Turn) []Turn) error {
	lock, err := lockFile(filepath.Join(s.dir, "lock"))
	if err != nil {
		return err
	}
	defer lock.Close()
	b, err := json.Marshal(f(s.Turns()))
	if err != nil {
		return err
	}
	tmp := s.file() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file())
}

func openTurn(turns []Turn, key string) int {
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Key == key && turns[i].End == "" {
			return i
		}
	}
	return -1
}

// Begin records the start of a turn. A hook and Rex can both report the same
// one, in either order: they merge, and what the hook says wins, as it runs
// before the agent does. A hook's next prompt ends the turn before it, whether
// or not its end was reported. fresh says the watcher saw the agent at rest, so
// a turn still open from long ago lost its end.
func (s store) Begin(t Turn, hook, fresh bool) error {
	t.Started = time.Now()
	t.ID = fmt.Sprint(t.Started.UnixNano())
	return s.update(func(turns []Turn) []Turn {
		// An agent now reports what gecko was guessing at.
		if t.Key != editsKey {
			turns = finish(turns, openTurn(turns, editsKey), t.Start)
		}
		if i := openTurn(turns, t.Key); i >= 0 {
			old := &turns[i]
			age := time.Since(old.Started)
			switch {
			case hook && old.Prompt == "" && age <= 30*time.Second:
				old.Prompt, old.Start, old.Agent, old.Session = t.Prompt, t.Start, t.Agent, t.Session
				return turns
			// Another session in the same block is an agent run by this one.
			case hook && old.Session != "" && old.Session != t.Session && age < nestedFor:
				return turns
			case hook && old.Session == t.Session && old.Prompt == t.Prompt && age < 2*time.Second:
				return turns // reported twice
			case hook, fresh && age > 30*time.Second, age > openFor:
				turns = finish(turns, i, t.Start)
			default:
				return turns
			}
		}
		return prune(append(turns, t))
	})
}

// End closes the key's open turn. One that changed nothing is forgotten. Rex
// doesn't know sessions, and passes none.
func (s store) End(key, session, tree string) error {
	return s.update(func(turns []Turn) []Turn {
		i := openTurn(turns, key)
		if i >= 0 && session != "" && turns[i].Session != "" && turns[i].Session != session {
			return turns
		}
		return finish(turns, i, tree)
	})
}

// Abandoned ends a turn left open by an agent now seen at rest.
func (s store) Abandoned(key, tree string) error {
	return s.update(func(turns []Turn) []Turn {
		if i := openTurn(turns, key); i >= 0 && time.Since(turns[i].Started) > 30*time.Second {
			turns = finish(turns, i, tree)
		}
		return turns
	})
}

// finish ends turn i, if there is one, at tree.
func finish(turns []Turn, i int, tree string) []Turn {
	switch {
	case i < 0:
	case turns[i].Start == tree:
		return slices.Delete(turns, i, i+1)
	default:
		turns[i].End, turns[i].Ended = tree, time.Now()
	}
	return turns
}

func prune(turns []Turn) []Turn {
	turns = slices.DeleteFunc(turns, func(t Turn) bool {
		return time.Since(t.Started) > keepFor || (t.End == "" && time.Since(t.Started) > openFor)
	})
	return turns[max(0, len(turns)-keepTurns):]
}

// diff lists the files that differ between two snapshots.
func (s store) diff(start, end string) ([]Change, error) {
	env := s.env()
	out, err := gitEnv(s.root, env, "diff", "--name-status", "-z", "-M", "--no-ext-diff", start, end)
	if err != nil {
		return nil, err
	}
	changes := parseNameStatus(out)
	num, err := gitEnv(s.root, env, "diff", "--numstat", "-z", "-M", "--no-ext-diff", start, end)
	if err != nil {
		return nil, err
	}
	counts := parseNumstat(num)
	for i := range changes {
		c := &changes[i]
		n := counts[c.Path]
		c.Added, c.Del = n[0], n[1]
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func parseNameStatus(out []byte) []Change {
	var res []Change
	parts := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] == "" {
			break
		}
		c := Change{Status: parts[i][0], Path: parts[i+1]}
		if (c.Status == 'R' || c.Status == 'C') && i+2 < len(parts) {
			c.Orig, c.Path = parts[i+1], parts[i+2]
			i++
		}
		res = append(res, c)
	}
	return res
}

func gitEnv(dir string, env []string, args ...string) ([]byte, error) {
	return gitContext(context.Background(), dir, env, args...)
}

func gitContext(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.quotepath=false", "-C", dir}, args...)...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.WaitDelay = time.Second // a filter may outlive the git that ran it
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
