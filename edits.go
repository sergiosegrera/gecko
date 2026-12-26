package main

import (
	"fmt"
	"os"
	"time"
)

// With neither Rex nor a hook to say when an agent starts and stops, gecko
// makes turns of its own: edits it watched happen, ended by a quiet spell.

const (
	editsKey   = "edits"
	editsQuiet = 30 * time.Second
	editsGrace = 5 * time.Second // for edits seen just after a reported turn
)

type edits struct {
	key, head string // the state last snapshotted, as Changes saw it
	tree      string
	changed   time.Time
	open      bool
	at        time.Time // of the last look
}

// recordEdits is called after Changes, from the same goroutine.
func (r *Repo) recordEdits(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := &r.edits
	// Only one gecko on a repository guesses at turns.
	if !lease("edits "+r.Root, os.Getpid()) {
		*e = edits{}
		return
	}
	changed := r.key != e.key
	if !changed && !(e.open && now.Sub(e.changed) >= editsQuiet) {
		return
	}
	s, err := openStore(r.Root)
	if err != nil {
		return
	}
	if !changed {
		if s.End(editsKey, "", e.tree) == nil {
			e.open = false
		}
		return
	}
	tree, err := s.snapshot(fmt.Sprint("edits ", os.Getpid()))
	if err != nil {
		return
	}
	head := r.base()
	switch {
	case e.tree == "": // the first look: close what an earlier gecko left open
		_ = s.abandonEdits(now)
		// One it was still watching is carried on.
		if turns := s.Turns(); openTurn(turns, editsKey) >= 0 {
			e.open, e.changed = true, turns[openTurn(turns, editsKey)].Touched
		}
	case head != e.head: // a commit or checkout, not an edit
		_ = s.End(editsKey, "", e.tree)
		e.open = false
	case tree != e.tree:
		turns := s.Turns()
		start := e.tree
		// What an agent's turn ended with since the last look is its own.
		for _, t := range turns {
			if t.Key != editsKey && t.End != "" && t.Ended.After(e.at) {
				start = t.End
			}
		}
		if tree == start || reported(turns, now) {
			break
		}
		if s.Begin(Turn{Key: editsKey, Agent: "edits", Start: start}, false, false) == nil {
			e.open, e.changed = true, now
			_ = s.touchEdits(tree, now)
		}
	}
	e.key, e.head, e.tree, e.at = r.key, head, tree, time.Now()
}

// touchEdits notes how far the open "edits" turn has got.
func (s store) touchEdits(tree string, now time.Time) error {
	return s.update(func(turns []Turn) []Turn {
		if i := openTurn(turns, editsKey); i >= 0 {
			turns[i].Last, turns[i].Touched = tree, now
		}
		return turns
	})
}

// abandonEdits ends an "edits" turn nobody is watching, where it was last seen:
// what happened since is not part of it.
func (s store) abandonEdits(now time.Time) error {
	return s.update(func(turns []Turn) []Turn {
		if i := openTurn(turns, editsKey); i >= 0 && now.Sub(turns[i].Touched) >= editsQuiet {
			end := turns[i].Last
			if end == "" {
				end = turns[i].Start
			}
			turns = finish(turns, i, end)
		}
		return turns
	})
}

// reported is whether an agent's own turn covers what is changing now.
func reported(turns []Turn, now time.Time) bool {
	for _, t := range turns {
		if t.Key == editsKey {
			continue
		}
		if t.End == "" && now.Sub(t.Started) < time.Hour || t.End != "" && now.Sub(t.Ended) < editsGrace {
			return true
		}
	}
	return false
}
