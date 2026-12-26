package main

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// runHook records a turn boundary reported by an agent's hook or extension:
// "gecko hook start|end <agent>", with JSON on stdin. It says nothing, as Claude
// Code adds a prompt hook's output to the conversation.
func runHook(event, agent string, stdin io.Reader) error {
	var in struct {
		Session string `json:"session_id"`
		Cwd     string `json:"cwd"`
		Prompt  string `json:"prompt"`
	}
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return err
	}
	// The Rex block is what Rex reports turns by, so the two can be merged.
	key := cmp.Or(os.Getenv("REX_BLOCK"), agent+":"+in.Session)
	// The agent may change directory during a turn, so the end of one goes to
	// the repository that its start was recorded in.
	pointer, err := cacheDir("open", shortHash(agent+":"+in.Session))
	if err != nil {
		return err
	}
	root := ""
	if b, err := os.ReadFile(pointer); err == nil && event == "end" {
		root = string(b)
	}
	if root == "" {
		repo, err := OpenRepo(cmp.Or(in.Cwd, "."))
		if err != nil || repo.Plain {
			return err
		}
		root = repo.Root
	}
	s, err := openStore(root)
	if err != nil {
		return err
	}
	tree, err := s.snapshot("hook " + key)
	if err != nil {
		return err
	}
	switch event {
	case "start":
		if err := os.MkdirAll(filepath.Dir(pointer), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(pointer, []byte(root), 0o600); err != nil {
			return err
		}
		return s.Begin(Turn{Key: key, Agent: agent, Session: in.Session, Prompt: summary(in.Prompt), Start: tree}, true, false)
	case "end":
		os.Remove(pointer)
		err := s.End(key, in.Session, tree)
		s.collect()
		return err
	}
	return nil
}

// summary is the prompt as one line, cut if very long. Claude Code also sends
// its own messages to the agent as prompts, which are named for what they are.
func summary(prompt string) string {
	switch p := strings.TrimSpace(prompt); {
	case strings.HasPrefix(p, "<agent-message"):
		return "agent report"
	case strings.HasPrefix(p, "<task-notification>"), strings.HasPrefix(p, "[SYSTEM NOTIFICATION"):
		return "background task"
	}
	r := []rune(clean(strings.Join(strings.Fields(prompt), " ")))
	return string(r[:min(len(r), 2000)])
}
