package main

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const (
	maxTurnFiles = 100 // of one turn's diffs shown together
	maxTurnLines = 5000
)

// title names a turn by its prompt, or without one by the files it changed.
func (t TurnChanges) title() string {
	switch {
	case t.Prompt != "":
		return t.Prompt
	case len(t.Changes) == 0:
		return t.Agent
	case len(t.Changes) == 1:
		return path.Base(t.Changes[0].Path)
	}
	return fmt.Sprintf("%s +%d", path.Base(t.Changes[0].Path), len(t.Changes)-1)
}

// shortTitle is the title in w columns. A prompt is read from its start. A
// title made of files keeps both ends of the name, and the count of the others.
func (t TurnChanges) shortTitle(w int) string {
	title := clean(t.title())
	if t.Prompt != "" || len(t.Changes) == 0 {
		return ansi.Truncate(title, w, "…")
	}
	others := ""
	if n := len(t.Changes) - 1; n > 0 {
		others = fmt.Sprintf(" +%d", n)
		title = strings.TrimSuffix(title, others)
	}
	return middle(title, max(1, w-len(others))) + others
}

// when is the last thing known of a turn's timing.
func (t TurnChanges) when() time.Time {
	if t.Ended.IsZero() {
		return t.Started
	}
	return t.Ended
}

func (t TurnChanges) age(now time.Time) string {
	d := now.Sub(t.when())
	switch {
	case t.Live:
		return "live"
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func (t TurnChanges) stats() (added, del int) {
	for _, c := range t.Changes {
		added, del = added+c.Added, del+c.Del
	}
	return added, del
}

// summaryLine says who ran the turn, when and for how long.
func (t TurnChanges) summaryLine(now time.Time) string {
	day := t.Started.Format("Jan 2")
	if day == now.Format("Jan 2") {
		day = "today"
	}
	s := t.Agent + " · " + day + " " + t.Started.Format("15:04")
	switch {
	case t.Live:
		s += " · working"
	case !t.Ended.IsZero():
		s += " · took " + t.Ended.Sub(t.Started).Round(time.Second).String()
	}
	return s
}

func fileLine(c Change) string {
	s := fmt.Sprintf("%c  %s", c.Status, clean(c.Path))
	if c.Added > 0 {
		s += fmt.Sprintf("  +%d", c.Added)
	}
	if c.Del > 0 {
		s += fmt.Sprintf("  -%d", c.Del)
	}
	return s
}

// WholeTurnDoc is a turn's details followed by the diff of every file.
func (r *Repo) WholeTurnDoc(t TurnChanges, p *painter) Doc {
	var d Doc
	add := func(k Kind, text, file string) {
		d.Lines = append(d.Lines, Line{Kind: k, Text: text, At: 1, Path: file})
	}
	add(Title, clean(t.title()), "")
	add(Note, "", "")
	add(Note, t.summaryLine(time.Now()), "")
	add(Note, "", "")
	if len(t.Changes) == 0 {
		add(Note, "no changes yet", "")
	}
	for _, c := range t.Changes[:min(len(t.Changes), maxTurnFiles)] {
		add(Note, fileLine(c), c.Path)
	}
	docs, err := r.turnDocs(t.Changes[:min(len(t.Changes), maxTurnFiles)], t.Start, t.End, p)
	if err != nil {
		add(Note, "", "")
		add(Note, err.Error(), "")
		return d
	}
	for i, c := range t.Changes {
		if i >= maxTurnFiles || len(d.Lines) >= maxTurnLines {
			add(Note, "", "")
			add(Note, fmt.Sprintf("%d more files, open them from the list", len(t.Changes)-i), "")
			break
		}
		add(Note, "", "")
		add(File, fileLine(c), c.Path)
		if isImage(c.Path) {
			add(Note, "image, open it from the list", c.Path)
			continue
		}
		for _, l := range docs[c.Path].Lines {
			l.Path = c.Path
			l.Text = strings.TrimRight(l.Text, "\n")
			d.Lines = append(d.Lines, l)
			if len(d.Lines) >= maxTurnLines {
				add(Note, "cut here, open the file from the list for the rest", c.Path)
				break
			}
		}
	}
	return d
}

// turnAt is the turn whose own row is selected, or nil.
func (m *Model) turnAt(it *Item) *TurnChanges {
	if it == nil || it.Turn == 0 || !it.Dir {
		return nil
	}
	return &m.turns[it.Turn-1]
}

func turnSeenKey(t TurnChanges) string { return "turn:" + t.ID }

// unseen is whether a finished turn hasn't been looked at.
func (m *Model) unseen(t TurnChanges) bool { return !t.Live && m.seen.Files[turnSeenKey(t)] != t.End }

func (m *Model) markTurn(t TurnChanges, seen bool) {
	switch {
	case seen && m.unseen(t):
		m.seen.set(turnSeenKey(t), t.End)
	case !seen:
		m.seen.Unmark(turnSeenKey(t))
	}
}

// nextTurn selects the next turn's row, keeping the preview focused.
func (m *Model) nextTurn(dir int) {
	for i := m.cursor + dir; i >= 0 && i < len(m.items); i += dir {
		if m.turnAt(&m.items[i]) != nil {
			m.move(i - m.cursor)
			return
		}
	}
}

// nextFileHeading moves through the files of a whole turn.
func (m *Model) nextFileHeading(dir int) {
	for i := m.line + dir; i >= 0 && i < len(m.doc.Lines); i += dir {
		if m.doc.Lines[i].Kind == File {
			m.jump(i)
			return
		}
	}
}

// multiAgent is whether the turns need telling apart by agent.
func (m *Model) multiAgent() bool {
	first := ""
	for _, t := range m.turns {
		if t.Agent == editsKey {
			continue
		}
		if first != "" && t.Agent != first {
			return true
		}
		first = t.Agent
	}
	return false
}

// turnRow draws a turn's row: its title, then its size and age on the right.
func (m *Model) turnRow(it Item, w int, bg string, current bool) string {
	th := m.theme
	t := m.turns[it.Turn-1]
	mark := cell{"  ", th.Yellow, false}
	if t.Live {
		mark = cell{" ◌", th.Cyan, false} // unlike the dot, which means new
	} else if m.unseen(t) {
		mark.text = " ●"
	}
	arrow := " ▸ "
	if it.Open {
		arrow = " ▾ "
	}
	left := []cell{mark, {arrow, th.Blue, false}}
	used := 5
	if m.multiAgent() && t.Agent != editsKey {
		tag, color := t.Agent[:min(2, len(t.Agent))], th.Cyan
		switch t.Agent {
		case "claude":
			tag, color = "cc", th.Orange
		case "pi":
			color = th.Purple
		}
		left = append(left, cell{tag + " ", color, false})
		used += len(tag) + 1
	}
	var right []cell
	if added, del := t.stats(); w >= 36 {
		if added > 0 {
			right = append(right, cell{fmt.Sprintf(" +%d", added), th.Green, false})
		}
		if del > 0 {
			right = append(right, cell{fmt.Sprintf(" -%d", del), th.Red, false})
		}
	}
	right = append(right, cell{fmt.Sprintf(" %4s ", t.age(time.Now())), th.Muted, false})
	rightWidth := 0
	for _, c := range right {
		rightWidth += len(c.text)
	}
	room := max(1, w-used-rightWidth)
	// Padding keeps the right side in its column.
	left = append(left, cell{fit(t.shortTitle(room), room), th.Fg, current})
	return bar(w, bg, append(left, right...)...)
}
