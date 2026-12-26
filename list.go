package main

import (
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/sahilm/fuzzy"
)

// Item is one row of the list.
type Item struct {
	Path, Name string
	Depth      int
	Dir, Open  bool
	Change     *Change
	Turn       int  // in the turns view, one more than the index of its turn
	Live       bool // a turn still running
}

// visible drops dotfiles and anything inside a dot directory.
func visible[T any](in []T, path func(T) string, hidden bool) []T {
	if hidden {
		return in
	}
	var out []T
	for _, v := range in {
		if p := path(v); !strings.HasPrefix(p, ".") && !strings.Contains(p, "/.") {
			out = append(out, v)
		}
	}
	return out
}

func (m *Model) toggleHidden() {
	m.hidden = !m.hidden
	follow := m.follow
	m.follow = false // newly shown files are not new edits
	m.apply(m.all)
	m.follow = follow
}

func (m *Model) reload() {
	current := m.currentPath()
	if m.repo.Plain { // a folder that was just opened has not been read yet
		m.apply(m.all)
	}
	m.rebuild()
	m.selectPath(current)
	m.load()
}

func (m *Model) changeFor(p string) *Change {
	i := sort.Search(len(m.changes), func(i int) bool { return m.changes[i].Path >= p })
	if i < len(m.changes) && m.changes[i].Path == p {
		return &m.changes[i]
	}
	return nil
}

// rebuild recreates the list rows for the current view and filter.
func (m *Model) rebuild() {
	var paths []string
	if m.view == ChangesView {
		for _, c := range m.changes {
			paths = append(paths, c.Path)
		}
	} else {
		paths = m.files
	}
	m.items = m.items[:0]
	switch {
	case m.view == TurnsView:
		m.items = m.turnItems()
	case m.filter != "":
		if m.repo.Plain { // only files can be picked
			paths = slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return strings.HasSuffix(p, "/") })
		}
		for _, match := range fuzzy.Find(m.filter, paths) {
			m.items = append(m.items, Item{Path: match.Str, Name: match.Str, Change: m.changeFor(match.Str)})
		}
	case m.view == ChangesView:
		for i := range m.changes {
			c := &m.changes[i]
			m.items = append(m.items, Item{Path: c.Path, Name: c.Path, Change: c})
		}
	default:
		m.items = tree(paths, m.open, m.changes)
		for i := range m.items {
			if !m.items[i].Dir {
				m.items[i].Change = m.changeFor(m.items[i].Path)
			}
		}
	}
	m.cursor = clamp(m.cursor, 0, len(m.items)-1)
}

// tree flattens paths into visible rows, directories first.
func tree(paths []string, open map[string]bool, changes []Change) []Item {
	changed := map[string]*Change{}
	for i := range changes {
		for d := path.Dir(changes[i].Path); d != "."; d = path.Dir(d) {
			changed[d] = &changes[i]
		}
	}
	dirs, files := map[string][]string{}, map[string][]string{}
	known := map[string]bool{}
	for _, p := range paths {
		parent := path.Dir(p) // of "a/b/", a directory, this is "a/b"
		if !strings.HasSuffix(p, "/") {
			files[parent] = append(files[parent], p)
		}
		for d := parent; d != "." && !known[d]; d = path.Dir(d) {
			known[d] = true
			dirs[path.Dir(d)] = append(dirs[path.Dir(d)], d)
		}
	}
	var out []Item
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		sort.Strings(dirs[dir])
		sort.Strings(files[dir])
		for _, d := range dirs[dir] {
			out = append(out, Item{Path: d, Name: path.Base(d), Depth: depth, Dir: true, Open: open[d], Change: changed[d]})
			if open[d] {
				walk(d, depth+1)
			}
		}
		for _, f := range files[dir] {
			out = append(out, Item{Path: f, Name: path.Base(f), Depth: depth})
		}
	}
	walk(".", 0)
	return out
}

func (m *Model) current() *Item {
	if m.cursor >= 0 && m.cursor < len(m.items) {
		return &m.items[m.cursor]
	}
	return nil
}

func (m *Model) currentPath() string {
	if it := m.current(); it != nil {
		return m.rowKey(*it)
	}
	return ""
}

func (m *Model) selectPath(p string) {
	for i, it := range m.items {
		if m.rowKey(it) == p {
			m.cursor = i
			return
		}
	}
}

// reveal expands the parents of p and selects it.
func (m *Model) reveal(p string) {
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		m.open[d] = true
	}
	m.filter = ""
	m.rebuild()
	m.selectPath(p)
}

func (m *Model) setView(v View) {
	if m.view == v {
		return
	}
	current := m.currentPath()
	m.view, m.filter, m.cursor, m.top, m.focusDoc = v, "", 0, 0, false
	m.docPath, m.docKey = "", ""
	m.doc = note("loading…") // not the other view's preview, while one is built
	m.layoutRows()
	if v == FilesView && filePath(current) != "" {
		m.reveal(filePath(current))
	} else {
		m.rebuild()
		m.selectPath(filePath(current))
	}
	m.load()
}
