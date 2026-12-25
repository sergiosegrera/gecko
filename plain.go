package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// openPlain opens a directory that is not in a git repository. If it is in one,
// git failed for another reason, which is worth reporting.
func openPlain(dir string, gitErr error) (*Repo, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// Reading it also fails for a path that is missing or not a directory.
	if _, err := os.ReadDir(root); err != nil {
		return nil, err
	}
	for d := root; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return nil, gitErr
		}
		if d == filepath.Dir(d) {
			return &Repo{Root: root, Plain: true, cache: map[string]fingerprint{}}, nil
		}
	}
}

// List reads the root and the open directories, and no further: the root may be
// a home directory, far too big to walk. Directories end in a slash.
func (r *Repo) List(open map[string]bool) ([]string, error) {
	var res []string
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := os.ReadDir(filepath.Join(r.Root, dir))
		for _, e := range entries {
			p := path.Join(dir, e.Name())
			if !e.IsDir() {
				res = append(res, p)
				continue
			}
			res = append(res, p+"/")
			if open[p] {
				_ = walk(p) // an unreadable folder just looks empty
			}
		}
		return err
	}
	err := walk("")
	return res, err
}

// label stands in for the branch name: the directory, with ~ for home.
func (r *Repo) label() string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(r.Root, home); ok && (rest == "" || rest[0] == filepath.Separator) {
			return "~" + rest
		}
	}
	return r.Root
}
