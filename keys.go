package main

import (
	"path"

	tea "charm.land/bubbletea/v2"
)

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
	case "]f":
		m.nextFile(1)
		return m, nil
	case "[f":
		m.nextFile(-1)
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

	if m.repo.Plain {
		switch k {
		case "tab", "1", "f", "s", "o":
			m.status = "not a git repository"
			return m, nil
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
			m.whenShown(m.markSeen)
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
	case "s":
		m.split, m.hscroll = !m.split, 0
		m.layoutRows()
		m.jump(m.line)
		if m.view == FilesView {
			m.status = "side by side applies to the changes view"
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
	case ".":
		m.toggleHidden()
	case "r":
		m.cache, m.docKey = cache{}, ""
		m.reload()
	case "o":
		return m, m.openInBrowser()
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
