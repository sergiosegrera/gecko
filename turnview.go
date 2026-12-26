package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sahilm/fuzzy"
)

// TurnChanges is a turn with the files it changed.
type TurnChanges struct {
	Turn
	Changes []Change
	End     string // the snapshot compared to: now, while the agent works
	Live    bool
}

// turns reads the recorded turns, newest first. live also snapshots the working
// tree, to show what the unfinished ones have changed so far.
func (r *Repo) turns(live bool) []TurnChanges {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := openStore(r.Root)
	if err != nil {
		return nil
	}
	var res []TurnChanges
	now := ""
	all := s.Turns()
	for _, t := range slices.Backward(all) {
		tc := TurnChanges{Turn: t, End: t.End, Live: t.End == ""}
		if tc.Live {
			if !live {
				continue
			}
			if now == "" {
				if now, err = s.snapshot(fmt.Sprint("view ", os.Getpid())); err != nil {
					continue
				}
			}
			tc.End = now
		}
		key := t.Start + tc.End
		changes, ok := r.diffs[key]
		if !ok {
			if changes, err = s.diff(t.Start, tc.End); err != nil {
				continue
			}
			if r.diffs == nil || len(r.diffs) > 4*keepTurns {
				r.diffs = map[string][]Change{}
			}
			r.diffs[key] = changes
		}
		tc.Changes = changes
		// With no prompt and no edits there is nothing to show yet, and it may
		// not be a turn: an agent can report working while it waits.
		if tc.Live && t.Prompt == "" && len(changes) == 0 {
			continue
		}
		res = append(res, tc)
	}
	return res
}

// collect tidies the snapshot cache, if it is due.
func (r *Repo) collect() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, err := openStore(r.Root); err == nil {
		s.collect()
	}
}

type turnsMsg struct {
	root  string
	turns []TurnChanges
}

// loadTurns reads the turns at once, rather than at the next refresh.
func (m *Model) loadTurns() tea.Cmd {
	repo := m.repo
	return func() tea.Msg { return turnsMsg{repo.Root, repo.turns(true)} }
}

func (m *Model) gotTurns(msg turnsMsg) {
	if msg.root != m.repo.Root {
		return
	}
	current := m.currentPath()
	m.turns, m.turnsLoaded = msg.turns, true
	if m.view == TurnsView {
		m.rebuild()
		m.selectPath(current)
		m.load()
	}
}

// turnsLoading is whether the turns view still lacks what is in progress.
func (m *Model) turnsLoading() bool { return m.view == TurnsView && !m.turnsLoaded }

// turnOpen is whether a turn's files are listed: the newest is unless closed.
func (m *Model) turnOpen(i int) bool {
	if open, ok := m.open["turn:"+m.turns[i].ID]; ok {
		return open
	}
	return i == 0
}

// turnItems is a row for each turn, followed by its files.
func (m *Model) turnItems() []Item {
	var out []Item
	for i, t := range m.turns {
		changes := visible(t.Changes, func(c Change) string { return c.Path }, m.hidden)
		open := m.turnOpen(i)
		if m.filter != "" {
			var paths []string
			for _, c := range changes {
				paths = append(paths, c.Path)
			}
			var found []Change
			for _, match := range fuzzy.Find(m.filter, paths) {
				found = append(found, changes[match.Index])
			}
			if changes, open = found, true; len(changes) == 0 {
				continue
			}
		}
		out = append(out, Item{Path: "turn:" + t.ID, Name: t.title(), Turn: i + 1, Dir: true, Open: open, Live: t.Live})
		if !open {
			continue
		}
		for j := range changes {
			out = append(out, Item{Path: changes[j].Path, Name: changes[j].Path, Depth: 1, Turn: i + 1, Change: &changes[j]})
		}
	}
	return out
}

// followTurn selects the file the newest unfinished turn wrote last.
func (m *Model) followTurn(before []TurnChanges) {
	if len(m.turns) == 0 || !m.turns[0].Live || m.focusDoc { // not while reading
		return
	}
	t := m.turns[0]
	if len(before) > 0 && before[0].ID == t.ID && before[0].End == t.End {
		return
	}
	latest, at := "", int64(0)
	for _, c := range t.Changes {
		if st, err := os.Lstat(filepath.Join(m.repo.Root, c.Path)); err == nil && st.ModTime().UnixNano() > at {
			latest, at = c.Path, st.ModTime().UnixNano()
		}
	}
	if latest == "" {
		return
	}
	m.open["turn:"+t.ID] = true
	m.filter = ""
	m.rebuild()
	m.selectPath(t.ID + "\x00" + latest)
}

// key identifies a row, as the same file can be in several turns.
func (m *Model) rowKey(it Item) string {
	if it.Turn > 0 && !it.Dir {
		return m.turns[it.Turn-1].ID + "\x00" + it.Path
	}
	return it.Path
}

// filePath is the file a row key names, if any.
func filePath(key string) string {
	if strings.HasPrefix(key, "turn:") {
		return ""
	}
	if _, p, ok := strings.Cut(key, "\x00"); ok {
		return p
	}
	return key
}
