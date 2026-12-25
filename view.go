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
	wideAt = 110 // columns at which the list moves beside the preview
	gutter = 7   // "1234 + "
)

// Row is one screen row of the preview: a slice of a line's columns.
type Row struct{ Line, From int }

func (m *Model) wide() bool { return m.width >= wideAt }

// bodyHeight excludes the header and footer.
func (m *Model) bodyHeight() int { return max(1, m.height-2) }

func (m *Model) listWidth() int {
	if m.wide() {
		return clamp(m.width*28/100, 30, 50)
	}
	return m.width
}

func (m *Model) listHeight() int {
	if m.wide() {
		return m.bodyHeight()
	}
	return clamp(len(m.items), min(3, m.bodyHeight()), max(3, m.bodyHeight()/3))
}

func (m *Model) docWidth() int {
	if m.wide() {
		return m.width - m.listWidth() - 1
	}
	return m.width
}

func (m *Model) docHeight() int {
	if m.wide() {
		return m.bodyHeight()
	}
	return max(1, m.bodyHeight()-m.listHeight()-1) // 1 for the file name bar
}

func (m *Model) layoutRows() {
	m.rows = m.rows[:0]
	w := max(1, m.docWidth()-gutter)
	for i, l := range m.doc.Lines {
		if !m.wrap || l.Kind == Hunk || l.Kind == Note {
			m.rows = append(m.rows, Row{i, m.hscroll})
			continue
		}
		total := ansi.StringWidth(l.Text)
		for from := 0; ; from += w {
			m.rows = append(m.rows, Row{i, from})
			if from+w >= total {
				break
			}
		}
	}
	m.clampOffset()
}

func (m *Model) rowOf(line int) int {
	for i, r := range m.rows {
		if r.Line >= line {
			return i
		}
	}
	return len(m.rows)
}

func paint(fg, bg string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(rgb(fg)).Background(rgb(bg))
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
		b.WriteString(paint(bg, bg).Render(strings.Repeat(" ", w-used)))
	}
	return b.String()
}

func (m *Model) header() string {
	t := m.theme
	tab := func(v View, name string) cell {
		if m.view == v {
			return cell{" " + name + " ", t.Blue, true}
		}
		return cell{" " + name + " ", t.Dim, false}
	}
	unread := 0
	for _, c := range m.changes {
		if m.seen.IsNew(c) {
			unread++
		}
	}
	cells := []cell{{" gecko", t.Green, true}, {"  " + m.branch + "  ", t.Muted, false},
		tab(ChangesView, fmt.Sprintf("changes %d", len(m.changes))), tab(FilesView, "files")}
	if unread > 0 {
		cells = append(cells, cell{fmt.Sprintf("  ● %d new", unread), t.Yellow, false})
	}
	if m.follow {
		cells = append(cells, cell{"  follow", t.Cyan, true})
	}
	return bar(m.width, t.BgAlt, cells...)
}

func (m *Model) footer() string {
	t := m.theme
	switch {
	case m.typing && m.focusDoc:
		return bar(m.width, t.BgAlt, cell{" /" + m.search + "▏", t.Fg, false})
	case m.typing:
		return bar(m.width, t.BgAlt, cell{" /" + m.filter + "▏", t.Fg, false})
	case m.status != "":
		return bar(m.width, t.BgAlt, cell{" " + m.status, t.Red, false})
	}
	return bar(m.width, t.BgAlt, cell{" ? help  j/k move  l/h in/out  e nvim  tab view  f follow", t.Muted, false})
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
	for i := m.top; i < len(m.items) && len(out) < h; i++ {
		it := m.items[i]
		bg := t.Bg
		if i == m.cursor {
			bg = t.BgSel
			if m.focusDoc {
				bg = t.BgAlt
			}
		}
		dot := cell{"  ", t.Yellow, false}
		if !it.Dir && it.Change != nil && m.seen.IsNew(*it.Change) {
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
		if c := it.Change; c != nil && !it.Dir {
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
		room := max(1, w-5-2*it.Depth-statsWidth)

		switch {
		case it.Dir:
			arrow := "▸ "
			if it.Open {
				arrow = "▾ "
			}
			cells = append(cells, cell{ansi.Truncate(arrow+clean(it.Name)+"/", room, "…"), t.Blue, false})
		default:
			// Keep the file name visible: trim long paths from the left.
			name := clean(it.Name)
			if over := ansi.StringWidth(name) - room; over > 0 {
				name = ansi.TruncateLeft(name, over+1, "…")
			}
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
		out = append(out, bar(w, t.Bg))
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

func (m *Model) docLines(w, h int) []string {
	t := m.theme
	out := make([]string, 0, h)
	for i := m.offset; i < len(m.rows) && len(out) < h; i++ {
		r := m.rows[i]
		l := m.doc.Lines[r.Line]
		bg, sign, signColor := t.Bg, " ", t.Dim
		switch l.Kind {
		case Added:
			bg, sign, signColor = t.DiffAdd, "+", t.Green
		case Deleted:
			bg, sign, signColor = t.DiffDel, "-", t.Red
		case Hunk:
			bg = t.BgAlt
		}
		current := m.focusDoc && r.Line == m.line
		if current {
			bg = t.BgSel
		}
		switch l.Kind {
		case Hunk:
			out = append(out, bar(w, bg, cell{" " + l.Text, t.Purple, false}))
			continue
		case Note:
			out = append(out, bar(w, bg, cell{"  " + clean(l.Text), t.Muted, false}))
			continue
		}
		num := ""
		if i == 0 || m.rows[i-1].Line != r.Line {
			num = fmt.Sprint(l.Num)
		} else {
			sign = " "
		}
		numColor := t.Dim
		if current {
			numColor = t.Yellow
		}
		cells := []cell{{fmt.Sprintf("%4s ", num), numColor, false}, {sign + " ", signColor, true}}
		for _, s := range slice(l.Spans, r.From, max(1, w-gutter)) {
			cells = append(cells, cell{s.Text, t.Syntax(s.Type), false})
		}
		out = append(out, bar(w, bg, cells...))
	}
	for len(out) < h {
		out = append(out, bar(w, t.Bg))
	}
	return out
}

var helpText = [][2]string{
	{"j / k", "move down / up"}, {"gg / G", "top / bottom"},
	{"ctrl-d / ctrl-u", "half page"}, {"J / K", "scroll preview"},
	{"l / enter", "into preview, open folder"}, {"h / esc", "back, close folder"},
	{"]c / [c  n / N", "next / previous change"}, {"/", "filter files, or search preview"},
	{"tab  1  2", "changes / files"}, {"e / E", "nvim here / in a Rex split"},
	{"m / M", "toggle seen / mark all seen"}, {"f", "follow the latest edit"},
	{"w  H / L", "wrap, scroll sideways"}, {"t", "light / dark"}, {"q", "quit"},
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
		body = append(body, bar(m.width, t.Bg))
		for _, kv := range helpText {
			body = append(body, bar(m.width, t.Bg, cell{fmt.Sprintf("  %-18s", kv[0]), t.Blue, false}, cell{kv[1], t.Fg, false}))
		}
		for len(body) < h {
			body = append(body, bar(m.width, t.Bg))
		}
		body = body[:h]
	case m.wide():
		list, doc := m.listLines(m.listWidth(), h), m.docLines(m.docWidth(), h)
		for i := range list {
			body = append(body, list[i]+paint(t.BgSel, t.Bg).Render("│")+doc[i])
		}
	default:
		body = m.listLines(m.width, m.listHeight())
		title := m.docPath
		body = append(body, bar(m.width, t.BgAlt, cell{" " + clean(title), t.Muted, false}))
		body = append(body, m.docLines(m.width, m.docHeight())...)
		body = body[:min(len(body), h)]
	}
	return strings.Join(append(append([]string{m.header()}, body...), m.footer()), "\n")
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "gecko"
	return v
}
