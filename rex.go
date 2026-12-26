package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Under Rex, agents report their status to the terminal they run in (OSC 7501).
// Watching it gives turn boundaries without any hooks, and says which
// repository the focused agent is working in.

// baselineEvery is how often the tree of a resting agent's repository is
// snapshotted, so that a turn starts from before its first edit.
const baselineEvery = 2 * time.Second

type proc struct {
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

type status struct {
	State string `json:"state"`
	App   string `json:"effective_app"`
	Msg   string `json:"msg"`
}

// busy is whether a turn is running. Claude Code stays "working" at its prompt
// while something it started runs in the background, and only its message,
// such as "1 shell still running", tells the two apart.
func (s status) busy() bool {
	if s.State == "working" && s.App == "claude-code" && strings.HasSuffix(s.Msg, "still running") {
		return false
	}
	return s.State == "working" || s.State == "blocked"
}

type agent struct {
	name, state string
	cwd, root   string // root of cwd's repository, "" if not in one
	baseline    string // tree while at rest
	baselineAt  time.Time
}

func (a *agent) busy() bool { return a.state == "working" || a.state == "blocked" }

type watcher struct {
	agents  map[string]*agent // by block
	cwds    map[string]string
	follow  func(root string)
	target  string
	session string // whose events are being read
	moved   bool   // the block is in another session now
}

type followMsg struct{ root string }

func rexJSON(v any, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rex", args...).Output()
	if err != nil {
		return err
	}
	return json.Unmarshal(out, v)
}

// agents are the programs whose status marks a turn. Others, such as package
// managers, report status too.
var agents = map[string]string{"claude-code": "claude", "pi": "pi", "codex": "codex", "opencode": "opencode", "amp": "amp"}

func (w *watcher) setCwd(block, cwd string) {
	w.cwds[block] = cwd
	a := w.agents[block]
	if a == nil || a.cwd == cwd {
		return
	}
	if a.busy() {
		return // a turn ends in the repository it started in
	}
	a.cwd, a.root, a.baselineAt = cwd, "", time.Time{}
	if repo, err := OpenRepo(cwd); err == nil && !repo.Plain {
		a.root = repo.Root
	}
}

// records is whether this gecko is the one recording its session's turns.
func (w *watcher) records() bool {
	return w.session == "" || lease("watch "+w.session, os.Getpid())
}

// readProcess asks for the block's directory, which events only give on change.
func (w *watcher) readProcess(block string) {
	var p struct {
		Foreground *proc `json:"foreground"`
	}
	if rexJSON(&p, "block", "call", "-b", block, "process") == nil && p.Foreground != nil {
		w.setCwd(block, p.Foreground.Cwd)
	}
}

// report applies a block's status, recording the turn boundary it implies.
func (w *watcher) report(block string, s status) {
	name := agents[s.App]
	if name == "" {
		return
	}
	a := w.agents[block]
	if a == nil {
		a = &agent{name: name}
		w.agents[block] = a
		w.setCwd(block, w.cwds[block])
	}
	// An agent not seen before may be far into a turn.
	was, fresh := a.busy(), a.state != ""
	busy := s.busy()
	if !was {
		w.readProcess(block)
	}
	a.state = "idle"
	if busy {
		a.state = "working"
	}
	switch {
	case !fresh && !busy: // at rest when first seen
		w.abandoned(block, a)
	case !was && busy:
		w.begin(block, a, fresh)
	case was && !busy:
		w.end(block, a)
	}
}

func (w *watcher) begin(block string, a *agent, fresh bool) {
	if a.root == "" || !w.records() {
		return
	}
	s, err := openStore(a.root)
	if err != nil {
		return
	}
	tree := a.baseline
	if time.Since(a.baselineAt) > 2*baselineEvery {
		if tree, err = s.snapshot("rex " + block); err != nil {
			return
		}
	}
	_ = s.Begin(Turn{Key: block, Agent: a.name, Start: tree}, false, fresh)
}

func (w *watcher) end(block string, a *agent) {
	if a.root == "" || !w.records() {
		return
	}
	s, err := openStore(a.root)
	if err != nil {
		return
	}
	if tree, err := s.snapshot("rex " + block); err == nil {
		_ = s.End(block, "", tree)
		a.baseline, a.baselineAt = tree, time.Now()
	}
}

// abandoned ends a turn a gecko that quit left open.
func (w *watcher) abandoned(block string, a *agent) {
	if a.root == "" || !w.records() {
		return
	}
	s, err := openStore(a.root)
	if err != nil || openTurn(s.Turns(), block) < 0 {
		return
	}
	if tree, err := s.snapshot("rex " + block); err == nil {
		_ = s.Abandoned(block, tree)
	}
}

func (w *watcher) refreshBaselines() {
	if !w.records() {
		return
	}
	for block, a := range w.agents {
		if a.busy() || a.root == "" {
			continue
		}
		if s, err := openStore(a.root); err == nil {
			if tree, err := s.snapshot("rex " + block); err == nil {
				a.baseline, a.baselineAt = tree, time.Now()
			}
		}
	}
}

// gone ends the turn of an agent whose block closed or whose program exited.
func (w *watcher) gone(block string) {
	if a := w.agents[block]; a != nil {
		if a.busy() {
			w.end(block, a)
		}
		delete(w.agents, block)
	}
}

type view struct {
	Session string `json:"session_id"`
	Active  string `json:"active_window_id"`
	Windows []struct {
		ID      string `json:"window_id"`
		Focused string `json:"focused_block_id"`
		Layers  []struct {
			Blocks []struct {
				ID string `json:"block_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

// pick is the agent to follow: the focused one, else one in the active window.
// With neither there is nothing to change to.
func (w *watcher) pick(v view) string {
	for _, win := range v.Windows {
		if win.ID != v.Active {
			continue
		}
		blocks := []string{win.Focused}
		for _, l := range win.Layers {
			for _, b := range l.Blocks {
				blocks = append(blocks, b.ID)
			}
		}
		for _, b := range blocks {
			if a := w.agents[b]; a != nil && a.root != "" {
				return a.root
			}
		}
	}
	return ""
}

// look reads the layout, learning of blocks not seen before and forgetting
// closed ones, and reports a change of the agent to follow.
func (w *watcher) look() {
	var v view
	if rexJSON(&v, "session", "inspect", "--json") != nil {
		return
	}
	if w.session != "" && v.Session != w.session {
		w.moved = true
		return
	}
	w.session = v.Session
	var blocks []string
	for _, win := range v.Windows {
		for _, l := range win.Layers {
			for _, b := range l.Blocks {
				blocks = append(blocks, b.ID)
			}
		}
	}
	for _, b := range blocks {
		if _, ok := w.cwds[b]; ok {
			continue
		}
		w.cwds[b] = ""
		var s struct {
			Records []struct {
				ID string `json:"id"`
				status
			} `json:"records"`
		}
		if rexJSON(&s, "block", "call", "-b", b, "program_status") != nil {
			continue
		}
		for _, r := range s.Records {
			if r.ID == "" {
				w.report(b, r.status)
			}
		}
	}
	for b := range w.agents {
		if !slices.Contains(blocks, b) {
			w.gone(b)
		}
	}
	w.retarget(v)
}

func (w *watcher) retarget(v view) {
	if root := w.pick(v); root != "" && root != w.target {
		w.target = root
		w.follow(root)
	}
}

type rexEvent struct {
	Payload struct {
		Event struct {
			Type    string `json:"type"`
			Payload struct {
				Block   string          `json:"block_id"`
				Name    string          `json:"name"`
				Payload json.RawMessage `json:"payload"`
			} `json:"payload"`
		} `json:"event"`
	} `json:"payload"`
}

func (w *watcher) handle(e rexEvent) {
	ev := e.Payload.Event
	if ev.Type == "session_view_changed" {
		w.look()
		return
	}
	if ev.Type != "block_event" {
		return // including the clients that our own rex calls connect
	}
	block, data := ev.Payload.Block, ev.Payload.Payload
	switch ev.Payload.Name {
	case "program_status_changed":
		var s struct {
			ID     string `json:"id"`
			Record status `json:"record"`
		}
		if json.Unmarshal(data, &s) == nil && s.ID == "" {
			_, known := w.agents[block]
			w.report(block, s.Record)
			if !known {
				w.look()
			}
		}
	case "program_status_removed":
		var p struct {
			IDs    []string `json:"ids"`
			Reason string   `json:"reason"`
		}
		// A "clear" is followed by a new report; other reasons mean it is gone.
		if json.Unmarshal(data, &p) == nil && p.Reason != "clear" && slices.Contains(p.IDs, "") {
			w.gone(block)
		}
	case "process_changed":
		var p struct {
			Foreground *proc `json:"foreground"`
		}
		if json.Unmarshal(data, &p) != nil || p.Foreground == nil {
			return
		}
		switch p.Foreground.Name {
		case "zsh", "bash", "fish", "sh", "nu", "dash", "ksh", "tcsh", "pwsh":
			w.gone(block) // the agent exited back to its shell
		}
		w.setCwd(block, p.Foreground.Cwd)
	}
}

// watchRex follows the block's session until ctx is done, starting over when
// its tab moves to another one. It does nothing outside Rex.
func watchRex(ctx context.Context, follow func(root string)) {
	block := os.Getenv("REX_BLOCK")
	if block == "" {
		return
	}
	for watchSession(ctx, block, follow) && ctx.Err() == nil {
	}
}

// watchSession reports whether there is another session to watch.
func watchSession(ctx context.Context, block string, follow func(root string)) bool {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "rex", "events", "-s", block, "--json")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		cancel()
		return false
	}
	events := make(chan rexEvent, 64)
	go func() {
		defer close(events)
		defer func() { _ = cmd.Wait() }()
		lines := bufio.NewScanner(out)
		lines.Buffer(nil, 16<<20) // some events carry a whole selection
		for lines.Scan() {
			var e rexEvent
			if json.Unmarshal(lines.Bytes(), &e) == nil {
				select {
				case events <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		for range events { // until "rex events" is gone
		}
	}()

	w := &watcher{agents: map[string]*agent{}, cwds: map[string]string{}, follow: follow}
	w.look()
	tick := time.NewTicker(baselineEvery)
	defer tick.Stop()
	for n := 1; !w.moved; n++ {
		select {
		case <-ctx.Done():
			return false
		case e, ok := <-events:
			if !ok {
				return false
			}
			w.handle(e)
		case <-tick.C:
			w.refreshBaselines()
			if n%5 == 0 {
				w.look()
			}
		}
	}
	return true
}
