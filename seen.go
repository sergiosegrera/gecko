package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// Seen remembers the content of each file the last time you looked at it. All
// geckos on a repository share it, so what you look at in one is seen in all.
type Seen struct {
	path    string
	Files   map[string]string
	changed map[string]bool // keys marked or unmarked here, not yet saved
	dirty   bool
	read    os.FileInfo // the file as last read
}

// LoadSeen reads the state kept outside the repository, in the user cache dir.
func LoadSeen(root string) *Seen {
	s := &Seen{Files: map[string]string{}, changed: map[string]bool{}}
	dir, err := os.UserCacheDir()
	if err != nil {
		return s
	}
	sum := sha1.Sum([]byte(root))
	s.path = filepath.Join(dir, "gecko", hex.EncodeToString(sum[:8])+".json")
	s.load()
	return s
}

// load takes in what is on disk, if that is new, keeping unsaved changes.
func (s *Seen) load() {
	st, err := os.Stat(s.path)
	if err != nil || s.read != nil && os.SameFile(st, s.read) && st.ModTime().Equal(s.read.ModTime()) {
		return
	}
	b, err := os.ReadFile(s.path)
	var files map[string]string
	if err != nil || json.Unmarshal(b, &files) != nil {
		return
	}
	if files == nil {
		files = map[string]string{}
	}
	for key := range s.changed {
		if v, ok := s.Files[key]; ok {
			files[key] = v
		} else {
			delete(files, key)
		}
	}
	s.Files, s.read = files, st
}

func (s *Seen) IsNew(c Change) bool { return s.Files[c.Path] != c.Hash }

func (s *Seen) Mark(c Change) {
	if s.IsNew(c) {
		s.set(c.Path, c.Hash)
	}
}

func (s *Seen) set(key, value string) {
	s.Files[key], s.changed[key], s.dirty = value, true, true
}

func (s *Seen) Unmark(key string) {
	delete(s.Files, key)
	s.changed[key], s.dirty = true, true
}

// Save writes what was marked here, and picks up what was marked elsewhere.
func (s *Seen) Save() {
	if s.path == "" {
		return
	}
	s.load()
	if !s.dirty || os.MkdirAll(filepath.Dir(s.path), 0o700) != nil {
		return
	}
	b, err := json.Marshal(s.Files)
	if err != nil {
		return
	}
	// Renamed into place, so another gecko never reads half of it.
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "seen-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil && cerr == nil && os.Rename(tmp.Name(), s.path) == nil {
		s.dirty, s.changed = false, map[string]bool{}
	}
}
