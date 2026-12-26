package main

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// narrowBelow is the width under which the list and the preview take turns
// using the whole screen.
const narrowBelow = 90

// Row is one screen row of the preview.
type Row struct {
	Line   int  // index into doc.Lines; the right-hand side when comparing
	Old    int  // line on the left-hand side when comparing, or -1
	Cont   bool // continues the row above
	Seg    Seg  // what to show of Line
	OldSeg Seg  // what to show of Old
}

// Seg is the columns [From, To) of a line, indented when it is a continuation.
// From is -1 on rows where this side has nothing left to show.
type Seg struct{ From, To, Indent int }

func (m *Model) narrow() bool { return m.width < narrowBelow }

// previewing reports whether the preview is on screen.
func (m *Model) previewing() bool { return !m.narrow() || m.focusDoc }

// gutter is the width of the line numbers and change sign.
func (m *Model) gutter() int {
	most := 10
	for _, l := range m.doc.Lines {
		most = max(most, l.Num, l.Old)
	}
	return len(strconv.Itoa(most)) + 3
}

// wrapText splits a line into the segments shown on each row, breaking after
// spaces and punctuation and indenting what carries over.
func wrapText(text string, w int) []Seg {
	var cols []rune // one entry per column; 0 pads wide characters
	for _, r := range text {
		cols = append(cols, r)
		for i := 1; i < ansi.StringWidth(string(r)); i++ {
			cols = append(cols, 0)
		}
	}
	indent := len(text) - len(strings.TrimLeft(text, " ")) + 2
	if indent > w/3 {
		indent = min(2, w/3)
	}
	var out []Seg
	for from, pad := 0, 0; ; pad = indent {
		limit := max(1, w-pad)
		if len(cols)-from <= limit {
			return append(out, Seg{from, len(cols), pad})
		}
		to := from + limit
		for i := to; i > from+limit/2; i-- {
			if strings.ContainsRune(" ,.([{", cols[i-1]) {
				to = i
				break
			}
		}
		for to > from+1 && cols[to] == 0 {
			to--
		}
		out = append(out, Seg{from, to, pad})
		from = to
	}
}

// comparing reports whether the preview is showing before and after side by
// side. Only a diff has two sides; whole files are always shown once.
func (m *Model) comparing() bool {
	if !m.split {
		return false
	}
	for _, l := range m.doc.Lines {
		if l.Kind == Hunk {
			return true
		}
	}
	return false
}

// pairs lines up the two sides: each run of deleted lines sits next to the run
// of added lines that replaced it.
func pairs(lines []Line) []Row {
	var out []Row
	for i := 0; i < len(lines); {
		switch lines[i].Kind {
		case Deleted, Added:
			var dels, adds []int
			for ; i < len(lines) && lines[i].Kind == Deleted; i++ {
				dels = append(dels, i)
			}
			for ; i < len(lines) && lines[i].Kind == Added; i++ {
				adds = append(adds, i)
			}
			for j := 0; j < max(len(dels), len(adds)); j++ {
				r := Row{Old: -1}
				if j < len(dels) {
					r.Old, r.Line = dels[j], dels[j]
				}
				if j < len(adds) {
					r.Line = adds[j]
				}
				out = append(out, r)
			}
		case Context:
			out = append(out, Row{Line: i, Old: i})
			i++
		default:
			out = append(out, Row{Line: i, Old: -1})
			i++
		}
	}
	return out
}

func (m *Model) layoutRows() {
	m.rows = m.rows[:0]
	var units []Row
	width := m.docWidth()
	if m.comparing() {
		units, width = pairs(m.doc.Lines), (width-gap)/2
	} else {
		for i := range m.doc.Lines {
			units = append(units, Row{Line: i, Old: -1})
		}
	}
	w := max(1, width-m.gutter())
	segments := func(i int) []Seg {
		if i < 0 {
			return nil
		}
		l := m.doc.Lines[i]
		if l.Kind == Title { // a prompt is prose: always wrapped, with no gutter
			return wrapText(l.Text, max(1, width-2))
		}
		if !m.wrap || l.Kind == Hunk || l.Kind == Note || l.Kind == File {
			return []Seg{{From: m.hscroll, To: m.hscroll + w}}
		}
		return wrapText(l.Text, w)
	}
	at := func(s []Seg, n int) Seg {
		if n < len(s) {
			return s[n]
		}
		return Seg{From: -1}
	}
	for _, u := range units {
		right, left := segments(u.Line), segments(u.Old)
		for n := 0; n < max(len(right), len(left)); n++ {
			u.Cont, u.Seg, u.OldSeg = n > 0, at(right, n), at(left, n)
			m.rows = append(m.rows, u)
		}
	}
	m.clampOffset()
}

// rowOf is the first screen row showing line.
func (m *Model) rowOf(line int) int {
	for i, r := range m.rows {
		if r.Line == line || r.Old == line {
			return i
		}
	}
	return 0
}

// moveLine moves the preview cursor by n lines as they appear on screen.
func (m *Model) moveLine(n int) {
	if len(m.rows) == 0 {
		return
	}
	starts := func(i int) bool { return !m.rows[i].Cont }
	at := m.rowOf(m.line)
	step := 1
	if n < 0 {
		step, n = -1, -n
	}
	for i := at + step; n > 0 && i >= 0 && i < len(m.rows); i += step {
		if starts(i) {
			at, n = i, n-1
		}
	}
	m.line = m.rows[at].Line
	last := at
	for last+1 < len(m.rows) && !starts(last+1) {
		last++
	}
	if h := m.docHeight(); at < m.offset {
		m.offset = at
	} else if last >= m.offset+h {
		m.offset = min(at, last-h+1)
	}
	m.clampOffset()
	m.markSeen()
}
