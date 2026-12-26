package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const refreshEvery = time.Second

type View int

const (
	ChangesView View = iota
	FilesView
)

type Model struct {
	repo   *Repo
	seen   *Seen
	theme  Theme
	auto   bool // pick the theme from the terminal background
	branch string

	changes []Change
	files   []string
	open    map[string]bool // expanded directories
	all     snapshotMsg     // the lists including hidden files
	hidden  bool            // show dotfiles

	view   View
	items  []Item
	cursor int
	top    int

	doc      Doc
	docPath  string
	docKey   string
	cache    cache
	want     *request // preview to build
	after    func()   // to run once it is shown
	building bool
	async    bool
	base     string // commit the diffs compare against
	rows     []Row
	line     int // cursor, as an index into doc.Lines
	offset   int // first visible row

	focusDoc bool
	follow   bool
	wrap     bool
	icons    bool
	pr       *PR
	prBranch string // branch pr was last looked up for
	prAt     time.Time
	prBusy   bool
	split    bool // before and after side by side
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
	beat     int  // step of the idle gecko's loop
	idling   bool // a step is waiting on its timer
}

type snapshotMsg struct {
	changes []Change
	files   []string
	branch  string
	base    string
	err     error
}
type tickMsg struct{}
type editorDoneMsg struct{ err error }

func NewModel(repo *Repo) *Model {
	m := &Model{repo: repo, seen: LoadSeen(repo.Root), theme: darker, auto: true,
		open: map[string]bool{}, wrap: true, icons: true}
	if repo.Plain {
		m.view = FilesView
	}
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.snapshot(), tea.RequestBackgroundColor)
}

// snapshot reads the repository off the UI goroutine. Only one runs at a time:
// the next tick is scheduled when its result arrives.
func (m *Model) snapshot() tea.Cmd {
	repo := m.repo
	return func() tea.Msg {
		if repo.Plain { // apply lists the files, as it knows which folders are open
			return snapshotMsg{branch: repo.label()}
		}
		changes, err := repo.Changes()
		if err != nil {
			return snapshotMsg{err: err}
		}
		files, err := repo.Files()
		return snapshotMsg{changes: changes, files: files, branch: repo.Branch(), base: repo.base(), err: err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	return m, tea.Batch(cmd, m.fetch(), m.lookupPR(), m.idle())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case prMsg:
		m.gotPR(msg)
	case browserMsg:
		if msg.err != nil {
			m.status = "gh: " + msg.err.Error()
		}
	case docMsg:
		m.built(msg)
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
			return tea.RequestBackgroundColor
		}
	case idleMsg:
		m.idling = false
		m.beat = (m.beat + 1) % len(idleLoop)
	case tickMsg:
		return m.snapshot()
	case snapshotMsg:
		m.apply(msg)
		return tick()
	case editorDoneMsg:
		if msg.err != nil {
			m.status = "editor: " + msg.err.Error()
		}
		m.reload()
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelDown:
			m.wheel(1)
		case tea.MouseWheelUp:
			m.wheel(-1)
		}
	case tea.KeyPressMsg:
		_, cmd := m.key(msg)
		return cmd
	}
	return nil
}

func (m *Model) apply(s snapshotMsg) {
	if m.repo.Plain {
		s.files, s.err = m.repo.List(m.open)
	}
	if s.err != nil {
		m.status = s.err.Error()
		return
	}
	m.all = s
	s.changes = visible(s.changes, func(c Change) string { return c.Path }, m.hidden)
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
	m.changes, m.branch, m.base = s.changes, s.branch, s.base
	m.files = visible(s.files, func(p string) string { return p }, m.hidden)
	m.rebuild()
	m.selectPath(current)

	if m.follow && m.loaded && latest != nil && !m.typing {
		before := m.doc
		same := latest.Path == m.docPath
		m.reveal(latest.Path)
		m.load()
		m.whenShown(func() {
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
		})
	} else {
		m.load()
	}
	m.loaded = true
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }
