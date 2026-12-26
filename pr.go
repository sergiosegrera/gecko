package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"
)

// prEvery is how often GitHub is asked again about the same branch.
const prEvery = time.Minute

// PR is the pull request of the current branch.
type PR struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  bool   `json:"isDraft"`
}

func (p PR) String() string {
	if p.Draft {
		return fmt.Sprintf("#%d draft", p.Number)
	}
	return fmt.Sprintf("#%d", p.Number)
}

type prMsg struct {
	dir    string
	branch string
	pr     *PR // nil when there is no open pull request
}

func gh(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	return cmd.Output()
}

// openPR returns the branch's open pull request. Anything that stops gh from
// answering (not installed, signed out, offline, no PR) means there is none.
func openPR(dir string) *PR {
	out, err := gh(dir, "pr", "view", "--json", "number,state,isDraft")
	var p PR
	if err != nil || json.Unmarshal(out, &p) != nil || p.State != "OPEN" {
		return nil
	}
	return &p
}

// lookupPR asks about the pull request when the branch changes, and now and
// then after that.
func (m *Model) lookupPR() tea.Cmd {
	if m.branch != m.prBranch {
		m.pr, m.prAt = nil, time.Time{}
		m.prBranch = m.branch
	}
	if !m.async || m.repo.Plain || m.prBusy || m.branch == "" || m.branch == "detached" || time.Since(m.prAt) < prEvery {
		return nil
	}
	m.prBusy, m.prAt = true, time.Now()
	dir, branch := m.repo.Root, m.branch
	return func() tea.Msg { return prMsg{dir, branch, openPR(dir)} }
}

func (m *Model) gotPR(msg prMsg) {
	m.prBusy = false
	if msg.dir == m.repo.Root && msg.branch == m.branch {
		m.pr = msg.pr
	} else {
		m.prAt = time.Time{} // the branch moved on; ask again
	}
}

func (m *Model) openInBrowser() tea.Cmd {
	if m.pr == nil {
		m.status = "no open pull request for this branch"
		return nil
	}
	dir := m.repo.Root
	return func() tea.Msg {
		_, err := gh(dir, "pr", "view", "--web")
		return browserMsg{err}
	}
}

type browserMsg struct{ err error }
