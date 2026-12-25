package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// Seen remembers the content of each file the last time you looked at it.
type Seen struct {
	path  string
	Files map[string]string
	dirty bool
}

// LoadSeen reads the state kept outside the repository, in the user cache dir.
func LoadSeen(root string) *Seen {
	s := &Seen{Files: map[string]string{}}
	dir, err := os.UserCacheDir()
	if err != nil {
		return s
	}
	sum := sha1.Sum([]byte(root))
	s.path = filepath.Join(dir, "gecko", hex.EncodeToString(sum[:8])+".json")
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.Files)
	}
	if s.Files == nil {
		s.Files = map[string]string{}
	}
	return s
}

func (s *Seen) IsNew(c Change) bool { return s.Files[c.Path] != c.Hash }

func (s *Seen) Mark(c Change) {
	if s.IsNew(c) {
		s.Files[c.Path], s.dirty = c.Hash, true
	}
}

func (s *Seen) Unmark(path string) {
	delete(s.Files, path)
	s.dirty = true
}

func (s *Seen) Save() {
	if !s.dirty || s.path == "" {
		return
	}
	b, err := json.Marshal(s.Files)
	if err == nil && os.MkdirAll(filepath.Dir(s.path), 0o700) == nil &&
		os.WriteFile(s.path, b, 0o600) == nil {
		s.dirty = false
	}
}
