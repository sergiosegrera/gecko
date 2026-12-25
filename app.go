package main

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sahilm/fuzzy"
)

const refreshEvery = time.Second

type View int

const (
	ChangesView View = iota
	FilesView
)

// Item is one row of the list.
type Item struct {
	Path, Name string
	Depth      int
	Dir, Open  bool
	Change     *Change
}

type Model struct {
	repo   *Repo
	seen   *Seen
	theme  Theme
	auto   bool // pick the theme from the terminal background
	branch string

	changes []Change
	files   []string
	open    map[string]bool // expanded directories

	view   View
	items  []Item
	cursor int
	top    int

	doc     Doc
	docPath string
	rows    []Row
	line    int // cursor, as an index into doc.Lines
	offset  int // first visible row

	focusDoc bool
	follow   bool
	wrap     bool
	help     bool
	hscroll  int
	pending  string // first key of gg, ]c, [c
	typing   bool
	filter   string
	search   string
	status   string
	width    int
	height   int
	loaded   bool
}

type snapshotMsg struct {
	changes []Change
	files   []string
	branch  string
	err     error
}
type tickMsg struct{}
type editorDoneMsg struct{ err error }

func NewModel(repo *Repo) *Model {
	return &Model{repo: repo, seen: LoadSeen(repo.Root), theme: darker, auto: true,
		open: map[string]bool{}, wrap: true}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.snapshot(), tea.RequestBackgroundColor)
}

// snapshot reads the repository off the UI goroutine. Only one runs at a time:
// the next tick is scheduled when its result arrives.
func (m *Model) snapshot() tea.Cmd {
	repo := m.repo
	return func() tea.Msg {
		changes, err := repo.Changes()
		if err != nil {
			return snapshotMsg{err: err}
		}
		files, err := repo.Files()
		return snapshotMsg{changes, files, repo.Branch(), err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layoutRows()
	case tea.BackgroundColorMsg:
		if m.auto {
			m.theme = light
			if msg.IsDark() {
				m.theme = darker
			}
		}
	case tea.FocusMsg:
		if m.auto {
			return m, tea.RequestBackgroundColor
		}
	case tickMsg:
		return m, m.snapshot()
	case snapshotMsg:
		m.apply(msg)
		return m, tick()
	case editorDoneMsg:
		if msg.err != nil {
			m.status = "editor: " + msg.err.Error()
		}
		m.reload()
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelDown:
			m.scroll(3)
		case tea.MouseWheelUp:
			m.scroll(-3)
		}
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *Model) apply(s snapshotMsg) {
	if s.err != nil {
		m.status = s.err.Error()
		return
	}
	old := map[string]string{}
	for _, c := range m.changes {
		old[c.Path] = c.Hash
	}
	var latest *Change // most recently written file since the last refresh
	for i := range s.changes {
		c := &s.changes[i]
		if old[c.Path] != c.Hash && (latest == nil || c.ModTime.After(latest.ModTime)) {
			latest = c
		}
	}
	current := m.currentPath()
	m.changes, m.files, m.branch = s.changes, s.files, s.branch
	m.rebuild()
	m.selectPath(current)

	if m.follow && m.loaded && latest != nil && !m.typing {
		before := m.doc
		same := latest.Path == m.docPath
		m.reveal(latest.Path)
		m.load()
		i := 0
		if same {
			i = max(0, m.doc.FirstDifference(before))
		} else {
			for j, l := range m.doc.Lines {
				if l.Kind == Added || l.Kind == Deleted {
					i = j
					break
				}
			}
		}
		m.jump(i)
	} else {
		m.load()
	}
	m.loaded = true
}

func (m *Model) reload() {
	current := m.currentPath()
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
	case m.filter != "":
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
		parent := path.Dir(p)
		files[parent] = append(files[parent], p)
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
		return it.Path
	}
	return ""
}

func (m *Model) selectPath(p string) {
	for i, it := range m.items {
		if it.Path == p {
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

// load refreshes the preview for the selected row, keeping the position when
// it is still the same file.
func (m *Model) load() {
	it := m.current()
	var d Doc
	p := ""
	switch {
	case it == nil && m.view == ChangesView:
		d = note("working tree clean")
	case it == nil:
		d = note("no files")
	case it.Dir:
		d = note(it.Path + "/")
	case m.view == ChangesView:
		p, d = it.Path, m.repo.DiffDoc(*it.Change)
	default:
		p = it.Path
		var added map[int]bool
		if it.Change != nil {
			added = m.repo.DiffDoc(*it.Change).AddedLines()
		}
		d = m.repo.FileDoc(p, added)
	}
	if p != m.docPath {
		m.line, m.offset, m.hscroll = 0, 0, 0
	}
	m.doc, m.docPath = d, p
	m.line = clamp(m.line, 0, len(d.Lines)-1)
	m.layoutRows()
}

func (m *Model) markSeen() {
	if it := m.current(); it != nil && !it.Dir && it.Change != nil && it.Path == m.docPath {
		m.seen.Mark(*it.Change)
	}
}

func (m *Model) move(n int) {
	m.cursor = clamp(m.cursor+n, 0, len(m.items)-1)
	m.load()
	m.markSeen()
}

// jump puts the preview cursor on line i, a little below the top.
func (m *Model) jump(i int) {
	m.line = clamp(i, 0, len(m.doc.Lines)-1)
	m.offset = m.rowOf(m.line) - m.docHeight()/4
	m.clampOffset()
}

func (m *Model) moveLine(n int) {
	m.line = clamp(m.line+n, 0, len(m.doc.Lines)-1)
	first := m.rowOf(m.line)
	last := m.rowOf(m.line+1) - 1
	if first < m.offset {
		m.offset = first
	} else if h := m.docHeight(); last >= m.offset+h {
		m.offset = min(first, last-h+1)
	}
	m.clampOffset()
	m.markSeen()
}

// scroll moves the preview without moving focus, keeping the cursor visible.
func (m *Model) scroll(n int) {
	if len(m.rows) == 0 {
		return
	}
	m.offset += n
	m.clampOffset()
	end := min(m.offset+m.docHeight(), len(m.rows)) - 1
	m.line = clamp(m.line, m.rows[m.offset].Line, m.rows[max(end, m.offset)].Line)
	m.markSeen()
}

func (m *Model) clampOffset() {
	m.offset = clamp(m.offset, 0, len(m.rows)-m.docHeight())
}

func (m *Model) nextHunk(dir int) {
	changed := func(i int) bool {
		k := m.doc.Lines[i].Kind
		return k == Added || k == Deleted
	}
	for i := m.line + dir; i >= 0 && i < len(m.doc.Lines); i += dir {
		if changed(i) && (i == 0 || !changed(i-1)) {
			m.jump(i)
			m.markSeen()
			return
		}
	}
}

func (m *Model) find(dir int) {
	n := len(m.doc.Lines)
	q := strings.ToLower(m.search)
	for step := 1; step <= n && q != ""; step++ {
		i := ((m.line+dir*step)%n + n) % n
		if strings.Contains(strings.ToLower(m.doc.Lines[i].Text), q) {
			m.jump(i)
			return
		}
	}
	m.status = "not found: " + m.search
}

func (m *Model) setView(v View) {
	if m.view == v {
		return
	}
	current := m.currentPath()
	m.view, m.filter, m.cursor, m.top, m.focusDoc = v, "", 0, 0, false
	m.docPath = ""
	if v == FilesView && current != "" {
		m.reveal(current)
	} else {
		m.rebuild()
		m.selectPath(current)
	}
	m.load()
}

func (m *Model) edit(split bool) tea.Cmd {
	it := m.current()
	if it == nil || it.Dir {
		return nil
	}
	full := filepath.Join(m.repo.Root, it.Path)
	if _, err := os.Lstat(full); err != nil {
		m.status = "file was deleted"
		return nil
	}
	at := 1
	if m.line < len(m.doc.Lines) {
		at = m.doc.Lines[m.line].At
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	argv := strings.Fields(editor)
	if len(argv) == 0 {
		argv = []string{"nvim"}
	}
	argv = append(argv, "+"+strconv.Itoa(max(1, at)), "--", full)
	m.markSeen()
	if split {
		block := os.Getenv("REX_BLOCK")
		if block == "" {
			m.status = "E needs a Rex terminal"
			return nil
		}
		args := append([]string{"split", "-b", block, "--split=below", "--ratio", "65", "-c", m.repo.Root, "--"}, argv...)
		return func() tea.Msg { return editorDoneMsg{exec.Command("rex", args...).Run()} }
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = m.repo.Root
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorDoneMsg{err} })
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.typing {
		m.typeKey(k, msg.Text)
		return m, nil
	}
	m.status = ""
	if m.help {
		m.help = false
		return m, nil
	}

	pending := m.pending
	m.pending = ""
	switch pending + k {
	case "gg":
		if m.focusDoc {
			m.moveLine(-len(m.doc.Lines))
		} else {
			m.move(-len(m.items))
		}
		return m, nil
	case "]c":
		m.nextHunk(1)
		return m, nil
	case "[c":
		m.nextHunk(-1)
		return m, nil
	}

	half := max(1, m.docHeight()/2)
	step := func(n int) {
		if m.focusDoc {
			m.moveLine(n)
		} else {
			m.move(n)
		}
	}

	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.help = true
	case "g", "]", "[":
		m.pending = k
	case "j", "down":
		step(1)
	case "k", "up":
		step(-1)
	case "G":
		step(len(m.doc.Lines) + len(m.items))
	case "ctrl+d":
		step(half)
	case "ctrl+u":
		step(-half)
	case "ctrl+f", "pgdown", "space":
		step(2 * half)
	case "ctrl+b", "pgup":
		step(-2 * half)
	case "J", "ctrl+e":
		m.scroll(3)
	case "K", "ctrl+y":
		m.scroll(-3)
	case "l", "right", "enter":
		if it := m.current(); it != nil && it.Dir && !m.focusDoc {
			m.open[it.Path] = !it.Open || k != "enter"
			m.reload()
		} else if it != nil {
			m.focusDoc = true
			m.markSeen()
		}
	case "h", "left":
		it := m.current()
		switch {
		case m.focusDoc:
			m.focusDoc = false
		case m.view == FilesView && it != nil && it.Dir && it.Open:
			m.open[it.Path] = false
			m.reload()
		case m.view == FilesView && it != nil && it.Depth > 0:
			m.selectPath(path.Dir(it.Path))
			m.load()
		}
	case "esc":
		switch {
		case m.focusDoc:
			m.focusDoc = false
		case m.filter != "":
			current := m.currentPath()
			m.filter = ""
			if m.view == FilesView && current != "" {
				m.reveal(current)
			} else {
				m.rebuild()
				m.selectPath(current)
			}
			m.load()
		}
		m.search = ""
	case "tab":
		m.setView(1 - m.view)
	case "1":
		m.setView(ChangesView)
	case "2":
		m.setView(FilesView)
	case "/":
		m.typing = true
		if m.focusDoc {
			m.search = ""
		} else {
			m.filter = ""
			m.rebuild()
			m.load()
		}
	case "n":
		if m.search != "" {
			m.find(1)
		} else {
			m.nextHunk(1)
		}
	case "N":
		if m.search != "" {
			m.find(-1)
		} else {
			m.nextHunk(-1)
		}
	case "H":
		m.hscroll = max(0, m.hscroll-8)
		m.layoutRows()
	case "L":
		if !m.wrap {
			m.hscroll += 8
			m.layoutRows()
		}
	case "w":
		m.wrap, m.hscroll = !m.wrap, 0
		m.layoutRows()
		m.moveLine(0)
	case "f":
		m.follow = !m.follow
	case "m":
		if it := m.current(); it != nil && !it.Dir && it.Change != nil {
			if m.seen.IsNew(*it.Change) {
				m.seen.Mark(*it.Change)
			} else {
				m.seen.Unmark(it.Path)
			}
		}
	case "M":
		for _, c := range m.changes {
			m.seen.Mark(c)
		}
	case "t":
		m.auto = false
		if m.theme.Name == "dark" {
			m.theme = light
		} else {
			m.theme = darker
		}
	case "r":
		m.reload()
	case "e":
		return m, m.edit(false)
	case "E":
		return m, m.edit(true)
	}
	return m, nil
}

// typeKey edits the / prompt: a file filter in the list, a search in the preview.
func (m *Model) typeKey(k, text string) {
	target := &m.filter
	if m.focusDoc {
		target = &m.search
	}
	switch k {
	case "enter":
		m.typing = false
		if m.focusDoc && m.search != "" {
			m.find(1)
		} else {
			m.markSeen()
		}
		return
	case "esc":
		m.typing, *target = false, ""
	case "backspace":
		if r := []rune(*target); len(r) > 0 {
			*target = string(r[:len(r)-1])
		}
	case "down", "ctrl+n":
		if !m.focusDoc {
			m.cursor = clamp(m.cursor+1, 0, len(m.items)-1)
			m.load()
		}
		return
	case "up", "ctrl+p":
		if !m.focusDoc {
			m.cursor = clamp(m.cursor-1, 0, len(m.items)-1)
			m.load()
		}
		return
	default:
		if text == "" {
			return
		}
		*target += text
	}
	if !m.focusDoc {
		m.cursor = 0
		m.rebuild()
		m.load()
	}
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }
