package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) edit(split bool) tea.Cmd {
	it := m.current()
	if it == nil {
		return nil
	}
	file, shown := it.Path, it.Path
	if m.turnAt(it) != nil && m.focusDoc && m.line < len(m.doc.Lines) {
		file, shown = m.doc.Lines[m.line].Path, m.docPath // the file under the cursor
		if file == "" {
			return nil
		}
	} else if it.Dir {
		return nil
	}
	full := filepath.Join(m.repo.Root, file)
	if _, err := os.Lstat(full); err != nil {
		m.status = "file was deleted"
		return nil
	}
	at := 1
	if m.docPath == shown && m.line < len(m.doc.Lines) {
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
