package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxFileSize = 1 << 20 // larger files are not previewed
	emptyTree   = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

type Change struct {
	Path, Orig string
	Status     byte // M, A, D, R, U (conflict), ? (untracked)
	Added, Del int
	Hash       string // content fingerprint, for "new since I looked"
	ModTime    time.Time
}

type Repo struct {
	Root  string
	Plain bool // not in a git repository: files can be browsed, nothing more
	cache map[string]fingerprint

	// Line counts and the file list only change when HEAD, the status or a
	// file's content does, so idle refreshes reuse them.
	key    string
	counts map[string][2]int
	files  []string
}

type fingerprint struct {
	size  int64
	mod   time.Time
	hash  string
	lines int
}

func git(dir string, args ...string) ([]byte, error) {
	// --no-optional-locks: never take index.lock while an agent is using git.
	base := []string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.quotepath=false", "-C", dir}
	cmd := exec.Command("git", append(base, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func OpenRepo(dir string) (*Repo, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return openPlain(dir, err)
	}
	return &Repo{Root: strings.TrimSpace(string(out)), cache: map[string]fingerprint{}}, nil
}

// base is the commit that diffs compare against. It is the hash rather than
// "HEAD", so cached previews are dropped when HEAD moves.
func (r *Repo) base() string {
	out, err := git(r.Root, "rev-parse", "-q", "--verify", "HEAD")
	if err != nil {
		return emptyTree
	}
	return strings.TrimSpace(string(out))
}

func (r *Repo) Branch() string {
	out, err := git(r.Root, "branch", "--show-current")
	if s := strings.TrimSpace(string(out)); err == nil && s != "" {
		return s
	}
	return "detached"
}

// Changes lists uncommitted work, staged or not. Not safe for concurrent use.
func (r *Repo) Changes() ([]Change, error) {
	out, err := git(r.Root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	changes := parseStatus(out)
	head, _ := git(r.Root, "rev-parse", "-q", "--verify", "HEAD")
	key := string(head) + string(out)
	fps := make([]fingerprint, len(changes))
	for i := range changes {
		fps[i] = r.fingerprint(changes[i].Path)
		key += fps[i].hash
	}
	if key != r.key {
		r.key, r.files, r.counts = key, nil, map[string][2]int{}
		if num, err := git(r.Root, "diff", "--numstat", "-z", "-M", "--no-ext-diff", r.base()); err == nil {
			r.counts = parseNumstat(num)
		}
	}
	for i := range changes {
		c, fp := &changes[i], fps[i]
		c.Hash, c.ModTime = string(c.Status)+fp.hash, fp.mod
		n := r.counts[c.Path]
		c.Added, c.Del = n[0], n[1]
		if c.Status == '?' {
			c.Added = fp.lines
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func parseStatus(out []byte) []Change {
	var res []Change
	parts := strings.Split(string(out), "\x00")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if len(p) < 4 {
			continue
		}
		x, y := p[0], p[1]
		c := Change{Path: p[3:], Status: 'M'}
		switch {
		case x == '?':
			c.Status = '?'
		case x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D'):
			c.Status = 'U'
		case y == 'D' || x == 'D':
			c.Status = 'D'
		case x == 'R' || y == 'R':
			c.Status = 'R'
		case x == 'A' || x == 'C':
			c.Status = 'A'
		}
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++ // the original path is the next field
			if i < len(parts) {
				c.Orig = parts[i]
			}
		}
		res = append(res, c)
	}
	return res
}

func parseNumstat(out []byte) map[string][2]int {
	res := map[string][2]int{}
	parts := strings.Split(string(out), "\x00")
	for i := 0; i < len(parts); i++ {
		f := strings.SplitN(parts[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0])
		d, _ := strconv.Atoi(f[1])
		path := f[2]
		if path == "" && i+2 < len(parts) { // rename: old and new follow
			path = parts[i+2]
			i += 2
		}
		res[path] = [2]int{a, d}
	}
	return res
}

func (r *Repo) fingerprint(path string) fingerprint {
	full := filepath.Join(r.Root, path)
	st, err := os.Lstat(full)
	if err != nil || !st.Mode().IsRegular() {
		return fingerprint{hash: "-"}
	}
	if fp, ok := r.cache[path]; ok && fp.size == st.Size() && fp.mod.Equal(st.ModTime()) {
		return fp
	}
	fp := fingerprint{size: st.Size(), mod: st.ModTime()}
	if st.Size() > maxFileSize {
		fp.hash = fmt.Sprintf("big:%d:%d", st.Size(), st.ModTime().UnixNano())
	} else if f, err := os.Open(full); err == nil {
		defer f.Close()
		b, _ := io.ReadAll(f)
		sum := sha1.Sum(b)
		fp.hash = hex.EncodeToString(sum[:])
		if bytes.IndexByte(b, 0) < 0 {
			fp.lines = bytes.Count(b, []byte("\n"))
			if len(b) > 0 && b[len(b)-1] != '\n' {
				fp.lines++
			}
		}
	}
	r.cache[path] = fp
	return fp
}

// Files lists tracked and untracked, non-ignored files.
func (r *Repo) Files() ([]string, error) {
	if r.files != nil {
		return r.files, nil
	}
	out, err := git(r.Root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var res []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" && !seen[p] {
			seen[p] = true
			res = append(res, p)
		}
	}
	r.files = res
	return res, nil
}
