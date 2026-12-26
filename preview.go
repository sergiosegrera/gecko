package main

import "strings"

func (m *Model) markSeen() {
	if it := m.current(); m.turnAt(it) != nil && it.Path == m.docPath && m.previewing() {
		m.markTurn(*m.turnAt(it), true)
	}
	if it := m.current(); it != nil && !it.Dir && it.Change != nil && it.Turn == 0 && it.Path == m.docPath && m.previewing() {
		m.seen.Mark(*it.Change)
	}
}

func (m *Model) move(n int) {
	m.cursor = clamp(m.cursor+n, 0, len(m.items)-1)
	m.load()
	m.whenShown(m.markSeen)
}

// nextFile selects the next file in the list, without leaving the preview.
func (m *Model) nextFile(dir int) {
	for i := m.cursor + dir; i >= 0 && i < len(m.items); i += dir {
		if !m.items[i].Dir {
			m.move(i - m.cursor)
			return
		}
	}
}

// jump puts the preview cursor on line i, a little below the top.
func (m *Model) jump(i int) {
	m.line = clamp(i, 0, len(m.doc.Lines)-1)
	m.offset = m.rowOf(m.line) - m.docHeight()/4
	m.clampOffset()
}

func (m *Model) wheel(dir int) {
	if m.previewing() {
		m.scroll(3 * dir)
	} else {
		m.move(dir)
	}
}

// scroll moves the preview without moving focus, keeping the cursor visible.
func (m *Model) scroll(n int) {
	if len(m.rows) == 0 {
		return
	}
	m.offset += n
	m.clampOffset()
	end := max(m.offset, min(m.offset+m.docHeight(), len(m.rows))-1)
	if at := m.rowOf(m.line); at < m.offset {
		m.line = m.rows[m.offset].Line
	} else if at > end {
		m.line = m.rows[end].Line
	}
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
