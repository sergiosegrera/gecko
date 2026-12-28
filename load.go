package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
)

// Building a preview runs git and the highlighter, which takes tens of
// milliseconds: too slow to do between two key presses. It happens in the
// background, one at a time, and results are cached.
//
// Most of that time is highlighting, so a preview first has only its start
// colored, and can be shown almost at once. The rest is colored while it stays
// on screen, and given up on as soon as another is wanted.

const (
	maxCachedLines = 30000
	quickLines     = 200 // highlighted before a preview is first shown
)

type request struct {
	key, path, base string
	start, end      string // the snapshots to compare, in the turns view
	view            View
	change          *Change
	turn            *TurnChanges // to show whole
}

type docMsg struct {
	req request
	doc Doc
}

// filling is the second pass over the preview on screen.
type filling struct {
	key    string
	cancel context.CancelFunc
}

type fullMsg struct {
	req request
	doc Doc
}

type cache struct {
	docs  map[string]Doc
	lines int
}

// cost is a preview's share of the cache, in lines. A line weighs about as much
// as 200 pixels.
func cost(d Doc) int {
	n := len(d.Lines)
	if d.Image != nil {
		n += d.Image.Bounds().Dx() * d.Image.Bounds().Dy() / 200
	}
	return n
}

func (c *cache) put(key string, d Doc) {
	if c.docs == nil || c.lines+cost(d) > maxCachedLines {
		c.docs, c.lines = map[string]Doc{}, 0
	}
	if old, ok := c.docs[key]; ok {
		c.lines -= cost(old)
	}
	c.docs[key] = d
	c.lines += cost(d)
}

func (m *Model) request(it Item) request {
	r := request{path: it.Path, view: m.view, base: m.base}
	if it.Turn > 0 {
		t := m.turns[it.Turn-1]
		r.start, r.end = t.Start, t.End
	}
	version := ""
	if turn := m.turnAt(&it); turn != nil {
		t := *turn
		t.Changes = visible(t.Changes, func(c Change) string { return c.Path }, m.hidden)
		r.turn = &t
		version = fmt.Sprint(t.Start, t.End, t.Live, m.hidden, t.Prompt)
	} else if it.Change != nil {
		c := *it.Change
		r.change, version = &c, c.Hash+r.start+r.end
	} else if st, err := os.Lstat(filepath.Join(m.repo.Root, it.Path)); err == nil {
		version = fmt.Sprint(st.Size(), st.ModTime().UnixNano())
	}
	r.key = fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%s", m.repo.Root, r.view, r.path, version, r.base)
	return r
}

// build makes a preview, highlighted as far as p goes.
func build(repo *Repo, r request, p *painter) Doc {
	d := buildDoc(repo, r, p)
	d.Partial = p != nil && p.cut
	return d
}

func buildDoc(repo *Repo, r request, p *painter) Doc {
	if r.turn != nil {
		return repo.WholeTurnDoc(*r.turn, p)
	}
	if isImage(r.path) {
		return repo.ImageDoc(r.path)
	}
	if r.view == TurnsView {
		return repo.TurnDoc(*r.change, r.start, r.end, p)
	}
	if r.view == ChangesView {
		return repo.DiffDoc(*r.change, r.base, p)
	}
	var added map[int]bool
	if r.change != nil { // only its line numbers are used, so none are colored
		added = repo.DiffDoc(*r.change, r.base, &painter{}).AddedLines()
	}
	return repo.FileDoc(r.path, added, p)
}

// load points the preview at the selected row. Until a new preview is built,
// the previous one stays on screen.
func (m *Model) load() {
	it := m.current()
	switch {
	case it == nil && m.turnsLoading() && m.async:
		m.showNote("loading turns…")
		return
	case it == nil && m.view == TurnsView:
		m.showNote("no turns with changes yet")
		return
	case it == nil && m.view == ChangesView:
		if n := len(m.all.changes) - len(m.changes); n > 0 {
			m.showNote(fmt.Sprintf("hidden changes: %d, press . to show", n))
		} else {
			m.showNote("working tree clean")
		}
		return
	case it == nil:
		m.showNote("no files")
		return
	case it.Dir && it.Turn == 0:
		m.showNote(it.Path + "/")
		return
	}
	r := m.request(*it)
	if m.want != nil && m.want.key != r.key {
		m.want, m.after = nil, nil
	}
	if r.key == m.docKey {
		m.shown = r
		return
	}
	if d, ok := m.cache.docs[r.key]; ok {
		m.shown = r
		m.show(r.path, r.key, d)
	} else if m.async {
		m.want = &r
	} else {
		d = build(m.repo, r, nil)
		m.cache.put(r.key, d)
		m.shown = r
		m.show(r.path, r.key, d)
	}
}

func (m *Model) showNote(s string) {
	m.want, m.after = nil, nil
	m.show("", "", note(s))
}

// show replaces the preview, keeping the position if it is the same file.
func (m *Model) show(path, key string, d Doc) {
	if path != m.docPath {
		m.line, m.offset, m.hscroll = 0, 0, 0
	}
	m.doc, m.docPath, m.docKey, m.want = d, path, key, nil
	m.line = clamp(m.line, 0, len(d.Lines)-1)
	m.layoutRows()
	if after := m.after; after != nil {
		m.after = nil
		after()
	}
}

// whenShown runs f now, or once the preview being built is on screen.
func (m *Model) whenShown(f func()) {
	if m.want != nil {
		m.after = f
		return
	}
	f()
}

// fetch starts building the wanted preview if nothing else is being built.
// Rows passed over while holding j or k are never built.
func (m *Model) fetch() tea.Cmd {
	if m.want == nil || m.building || m.moving() {
		return nil
	}
	m.building = true
	repo, r := m.repo, *m.want
	return func() tea.Msg { return docMsg{r, build(repo, r, &painter{left: quickLines})} }
}

func (m *Model) built(msg docMsg) {
	m.building = false
	m.cache.put(msg.req.key, msg.doc)
	if m.want != nil && m.want.key == msg.req.key {
		m.shown = msg.req
		m.show(msg.req.path, msg.req.key, msg.doc)
	}
}

// fill highlights the rest of the preview on screen, once it is the one wanted.
// It runs beside fetch, so moving on never waits for it.
func (m *Model) fill() tea.Cmd {
	if f := m.filling; f != nil {
		if f.key == m.docKey && m.want == nil {
			return nil
		}
		f.cancel()
		m.filling = nil
	}
	if !m.doc.Partial || m.want != nil || m.shown.key != m.docKey {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.filling = &filling{m.docKey, cancel}
	repo, r := m.repo, m.shown
	return func() tea.Msg {
		d := build(repo, r, &painter{ctx: ctx})
		if ctx.Err() != nil {
			return nil
		}
		return fullMsg{r, d}
	}
}

func (m *Model) filled(msg fullMsg) {
	if m.filling == nil || m.filling.key != msg.req.key {
		return
	}
	m.filling.cancel()
	m.filling = nil
	m.cache.put(msg.req.key, msg.doc)
	if m.docKey == msg.req.key {
		m.show(msg.req.path, msg.req.key, msg.doc)
	}
}
