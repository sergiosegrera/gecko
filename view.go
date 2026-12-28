package main

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	gap = 2 // blank columns between the list and the preview
)

// bodyHeight excludes the header and footer.
func (m *Model) bodyHeight() int { return max(1, m.height-2) }

// The list sits left of the preview, at every width. It narrows when comparing,
// to leave room for both sides.
func (m *Model) listWidth() int {
	if m.narrow() {
		return m.width
	}
	w := clamp(m.width*30/100, 20, 46)
	if m.split && m.view != FilesView {
		w = clamp(m.width*20/100, 18, 36)
	}
	return min(w, m.width/2)
}

func (m *Model) docWidth() int {
	if m.narrow() {
		return m.width
	}
	return m.width - m.listWidth() - gap
}

func (m *Model) docHeight() int { return m.bodyHeight() }

// paint styles text. An empty bg keeps the terminal's own background, so
// transparency shows through.
func paint(fg, bg string) lipgloss.Style {
	s := lipgloss.NewStyle().Foreground(rgb(fg))
	if bg != "" {
		s = s.Background(rgb(bg))
	}
	return s
}

func rgb(s string) color.Color { return lipgloss.Color(s) }

// cell is a run of text in one color.
type cell struct {
	text, fg string
	bold     bool
}

// bar renders cells on one background, truncated and padded to exactly w.
func bar(w int, bg string, cells ...cell) string {
	var b strings.Builder
	used := 0
	for _, c := range cells {
		if used >= w {
			break
		}
		t := ansi.Truncate(c.text, w-used, "…")
		used += ansi.StringWidth(t)
		b.WriteString(paint(c.fg, bg).Bold(c.bold).Render(t))
	}
	if used < w {
		pad := strings.Repeat(" ", w-used)
		if bg != "" {
			pad = lipgloss.NewStyle().Background(rgb(bg)).Render(pad)
		}
		b.WriteString(pad)
	}
	return b.String()
}

// middle cuts s to w columns from its middle, so that both ends of a name, and
// with them its extension, can still be read.
func middle(s string, w int) string {
	total := ansi.StringWidth(s)
	if total <= w {
		return s
	}
	if w <= 1 {
		return ansi.Truncate(s, w, "…")
	}
	head := (w - 1) / 2
	tail := w - 1 - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, total-tail, "")
}

// shortPath cuts a path to w columns, giving up folders before the file name.
func shortPath(p string, w int) string {
	if ansi.StringWidth(p) <= w {
		return p
	}
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return middle(p, w)
	}
	name := p[i:] // with its slash
	if room := w - ansi.StringWidth(name); room >= 2 {
		return ansi.Truncate(p[:i], room, "…") + name
	}
	return "…/" + middle(p[i+1:], max(1, w-2))
}

// fit truncates or pads s to exactly w columns.
func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// header is a breadcrumb: the branch, then the selected file, its line counts
// and its place among the changes.
func (m *Model) header() string {
	t := m.theme
	var right []cell
	name := ""
	if it := m.current(); it != nil {
		name = clean(it.Path)
		if turn := m.turnAt(it); turn != nil {
			name = clean(turn.title())
			added, del := turn.stats()
			if added > 0 {
				right = append(right, cell{fmt.Sprintf(" +%d", added), t.Green, false})
			}
			if del > 0 {
				right = append(right, cell{fmt.Sprintf(" -%d", del), t.Red, false})
			}
		} else if it.Dir {
			name += "/"
		} else if c := it.Change; c != nil {
			if c.Added > 0 {
				right = append(right, cell{fmt.Sprintf(" +%d", c.Added), t.Green, false})
			}
			if c.Del > 0 {
				right = append(right, cell{fmt.Sprintf(" -%d", c.Del), t.Red, false})
			}
		}
		if m.view == ChangesView {
			right = append(right, cell{fmt.Sprintf("   %d/%d", m.cursor+1, len(m.items)), t.Dim, false})
		}
	}

	lead := " "
	if m.narrow() && m.focusDoc {
		lead = " ‹ "
	}
	// A long branch name gives way, so there is room for the file.
	branch := ansi.Truncate(m.branch, max(12, m.width/3), "…")
	left := []cell{{lead + branch, t.Dim, false}}
	used := ansi.StringWidth(lead+branch) + 1 // and the right margin
	if m.pr != nil {
		number := " " + m.pr.String()
		left = append(left, cell{number, t.Blue, false})
		used += ansi.StringWidth(number)
	}
	for _, c := range right {
		used += ansi.StringWidth(c.text)
	}
	if name != "" {
		left = append(left, cell{" › ", t.Dim, false})
		room := max(1, m.width-used-3)
		if turn := m.turnAt(m.current()); turn != nil {
			name = turn.shortTitle(room)
		} else {
			name = shortPath(name, room)
		}
		left = append(left, cell{name, t.Fg, true})
		used += 3 + ansi.StringWidth(name)
	}
	space := cell{strings.Repeat(" ", max(0, m.width-used)), t.Dim, false}
	return bar(m.width, "", append(append(left, space), right...)...)
}

func (m *Model) footer() string {
	t := m.theme
	switch {
	case m.typing && m.focusDoc:
		return bar(m.width, "", cell{" /" + m.search + "▏", t.Fg, false})
	case m.typing:
		return bar(m.width, "", cell{" /" + m.filter + "▏", t.Fg, false})
	case m.status != "":
		return bar(m.width, "", cell{" " + m.status, t.Red, false})
	}
	// Keys live behind ?. The right side shows which toggles are in effect.
	on := []cell{{"nowrap", t.Muted, false}}
	if m.wrap {
		on[0].text = "wrap"
	}
	if m.split {
		on = append(on, cell{"split", t.Purple, false})
	}
	if m.turnsLoading() && m.async {
		on = append(on, cell{"loading", t.Muted, false})
	}
	if m.sync {
		on = append(on, cell{"sync", t.Blue, false})
	}
	if m.follow {
		on = append(on, cell{"follow", t.Cyan, false})
	}
	if m.hidden {
		on = append(on, cell{"hidden", t.Yellow, false})
	}
	left := cell{" ? help", t.Dim, false}
	used := len(left.text) + 1 // and the right margin
	for i := range on {
		if i > 0 {
			on[i].text = "  " + on[i].text
		}
		used += len(on[i].text)
	}
	space := cell{strings.Repeat(" ", max(1, m.width-used)), t.Dim, false}
	return bar(m.width, "", append([]cell{left, space}, on...)...)
}

func (m *Model) statusColor(s byte) string {
	t := m.theme
	switch s {
	case 'A', '?':
		return t.Green
	case 'D', 'U':
		return t.Red
	case 'R':
		return t.Cyan
	}
	return t.Yellow
}

func (m *Model) listLines(w, h int) []string {
	t := m.theme
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+h {
		m.top = m.cursor - h + 1
	}
	m.top = clamp(m.top, 0, len(m.items)-h)

	out := make([]string, 0, h)
	if len(m.items) == 0 && m.turnsLoading() && m.async {
		out = append(out, bar(w, "", cell{"  loading turns…", t.Muted, false}))
	}
	for i := m.top; i < len(m.items) && len(out) < h; i++ {
		it := m.items[i]
		bg := ""
		if i == m.cursor {
			bg = t.BgSel
			if m.focusDoc {
				bg = t.BgAlt
			}
		}
		if m.turnAt(&it) != nil {
			out = append(out, m.turnRow(it, w, bg, i == m.cursor))
			continue
		}
		dot := cell{"  ", t.Yellow, false}
		if !it.Dir && it.Change != nil && it.Turn == 0 && m.seen.IsNew(*it.Change) {
			dot.text = " ●"
		}
		cells := []cell{dot}
		status := cell{"   ", t.Fg, false}
		if it.Change != nil {
			s := string(it.Change.Status)
			if it.Dir {
				s = "·"
			}
			status = cell{" " + s + " ", m.statusColor(it.Change.Status), true}
		}
		cells = append(cells, status, cell{strings.Repeat("  ", it.Depth), t.Fg, false})

		var stats []cell
		if c := it.Change; c != nil && !it.Dir && w >= 30 { // narrow lists keep the name
			if c.Added > 0 {
				stats = append(stats, cell{fmt.Sprintf(" +%d", c.Added), t.Green, false})
			}
			if c.Del > 0 {
				stats = append(stats, cell{fmt.Sprintf(" -%d", c.Del), t.Red, false})
			}
		}
		statsWidth := 1
		for _, s := range stats {
			statsWidth += len(s.text)
		}
		var glyph []cell
		iconWidth := 0
		if m.icons {
			i := iconFor(it.Path)
			g, color := i.glyph, i.color(t)
			if it.Dir {
				g, color = iconFolder, t.Blue
				if it.Open {
					g = iconFolderOpen
				}
			}
			glyph, iconWidth = []cell{{g + " ", color, false}}, 2
		}
		room := max(1, w-5-2*it.Depth-iconWidth-statsWidth)

		cells = append(cells, glyph...)
		switch {
		case it.Dir:
			arrow := ""
			if !m.icons { // the folder icon shows open or closed
				arrow = "▸ "
				if it.Open {
					arrow = "▾ "
				}
			}
			cells = append(cells, cell{ansi.Truncate(arrow+clean(it.Name)+"/", room, "…"), t.Blue, false})
		default:
			name := shortPath(clean(it.Name), room)
			dir, base := "", name
			if j := strings.LastIndex(name, "/"); j >= 0 {
				dir, base = name[:j+1], name[j+1:]
			}
			cells = append(cells, cell{dir, t.Muted, false}, cell{base, t.Fg, i == m.cursor})
		}
		used := 0
		for _, c := range cells {
			used += ansi.StringWidth(c.text)
		}
		cells = append(cells, cell{strings.Repeat(" ", max(0, w-used-statsWidth)), t.Fg, false})
		cells = append(cells, stats...)
		out = append(out, bar(w, bg, cells...))
	}
	for len(out) < h {
		out = append(out, bar(w, ""))
	}
	return out
}

// slice returns the spans covering columns [from, from+w).
func slice(spans []Span, from, w int) []Span {
	var out []Span
	col := 0
	for _, s := range spans {
		sw := ansi.StringWidth(s.Text)
		if col+sw > from && col < from+w {
			text := s.Text
			if col+sw > from+w {
				text = ansi.Truncate(text, from+w-col, "")
			}
			if col < from {
				text = ansi.TruncateLeft(text, from-col, "")
			}
			out = append(out, Span{s.Type, text})
		}
		col += sw
	}
	return out
}

// half renders one line, or one side of a comparison, w columns wide. num is
// zero on rows that continue a wrapped line.
func (m *Model) half(l Line, num int, seg Seg, w int, current bool) string {
	t := m.theme
	bg, sign, signColor := "", " ", t.Dim
	switch l.Kind {
	case Added:
		bg, sign, signColor = t.DiffAdd, "+", t.Green
	case Deleted:
		bg, sign, signColor = t.DiffDel, "-", t.Red
	}
	numColor := t.Dim
	if current {
		bg, numColor = t.BgSel, t.Yellow
	}
	label := ""
	if num > 0 {
		label = fmt.Sprint(num)
	} else {
		sign = " "
	}
	g := m.gutter()
	cells := []cell{{fmt.Sprintf("%*s ", g-3, label), numColor, false}, {sign + " ", signColor, true}}
	if seg.From >= 0 {
		cells = append(cells, cell{strings.Repeat(" ", seg.Indent), t.Fg, false})
		cut := !m.wrap && ansi.StringWidth(l.Text) > seg.To
		n := seg.To - seg.From
		if cut {
			n--
		}
		used := 0
		for _, s := range slice(l.Spans, seg.From, n) {
			used += ansi.StringWidth(s.Text)
			cells = append(cells, cell{s.Text, t.Syntax(s.Type), false})
		}
		if cut {
			cells = append(cells, cell{strings.Repeat(" ", max(0, n-used)) + "›", t.Muted, false})
		}
	}
	return bar(w, bg, cells...)
}

func (m *Model) docLines(w, h int) []string {
	t := m.theme
	split := m.comparing()
	out := make([]string, 0, h)
	first := m.offset
	if m.loading() { // the preview still held is of another row
		out = append(out, bar(w, "", cell{"  loading…", t.Muted, false}))
		first = len(m.rows)
	}
	for i := first; i < len(m.rows) && len(out) < h; i++ {
		r := m.rows[i]
		l := m.doc.Lines[r.Line]
		current := m.focusDoc && (r.Line == m.line || r.Old == m.line)
		number := func(n int) int {
			if !r.Cont {
				return n
			}
			return 0
		}
		switch {
		case l.Kind == Hunk:
			bg := ""
			if current {
				bg = t.BgSel
			}
			out = append(out, bar(w, bg, cell{" " + l.Text, t.Purple, false}))
		case l.Kind == Title, l.Kind == File:
			bg, color := "", t.Fg
			if l.Kind == File {
				bg, color = t.BgAlt, t.Blue
			}
			if current {
				bg = t.BgSel
			}
			text := l.Text
			if l.Kind == Title {
				text = ""
				for _, s := range slice([]Span{{Text: l.Text}}, r.Seg.From, r.Seg.To-r.Seg.From) {
					text += s.Text
				}
			}
			out = append(out, bar(w, bg, cell{" " + text, color, true}))
		case l.Kind == Note:
			out = append(out, bar(w, "", cell{"  " + clean(l.Text), t.Muted, false}))
		case split:
			side := (w - gap) / 2
			left, right := bar(side, ""), bar(w-gap-side, "")
			if r.Old >= 0 {
				old := m.doc.Lines[r.Old]
				n := old.Num
				if old.Kind == Context {
					n = old.Old
				}
				left = m.half(old, number(n), r.OldSeg, side, current)
			}
			if l.Kind != Deleted {
				right = m.half(l, number(l.Num), r.Seg, w-gap-side, current)
			}
			out = append(out, left+strings.Repeat(" ", gap)+right)
		default:
			out = append(out, m.half(l, number(l.Num), r.Seg, w, current))
		}
	}
	for len(out) < h {
		out = append(out, bar(w, ""))
	}
	return out
}

var helpText = [][2]string{
	{"j / k", "move down / up"}, {"gg / G", "top / bottom"},
	{"space", "open / close folder or turn, else page down"}, {"ctrl-d / ctrl-u", "half page"}, {"J / K", "scroll preview"},
	{"l / enter", "into preview, open folder"}, {"h / esc", "back, close folder"},
	{"]c / [c  n / N", "next / previous change"}, {"]f / [f", "next / previous file"}, {"/", "filter files, or search preview"},
	{"tab  1  2  3", "changes / files / turns"}, {"a", "sync with the focused Rex agent"}, {"e / E", "editor here / in a Rex split"}, {"o", "open the pull request"},
	{"m / M", "toggle seen / mark all seen"}, {"]t / [t", "next / previous turn"}, {"f", "follow the latest edit"},
	{"w  H / L", "wrap, scroll sideways"}, {".", "show / hide dotfiles"}, {"s", "before / after side by side"}, {"t", "light / dark"}, {"q", "quit"},
}

func (m *Model) render() string {
	t := m.theme
	if m.width == 0 || m.height == 0 {
		return ""
	}
	h := m.bodyHeight()
	var body []string
	switch {
	case m.help:
		body = append(body, bar(m.width, ""))
		for _, kv := range helpText {
			body = append(body, bar(m.width, "", cell{fmt.Sprintf("  %-18s", kv[0]), t.Blue, false}, cell{kv[1], t.Fg, false}))
		}
		for len(body) < h {
			body = append(body, bar(m.width, ""))
		}
		body = body[:h]
	case m.showingEmpty():
		body = m.emptyScreen(m.width, h)
	case !m.previewing():
		body = m.listLines(m.width, h)
	default:
		doc := m.docLines(m.docWidth(), h)
		if m.narrow() {
			body = doc
			break
		}
		list := m.listLines(m.listWidth(), h)
		for i := range list {
			body = append(body, list[i]+strings.Repeat(" ", gap)+doc[i])
		}
	}
	return strings.Join(append(append([]string{m.header()}, body...), m.footer()), "\n")
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.Images = m.pictures()
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "gecko"
	return v
}
