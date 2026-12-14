package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// toskarctl code is a chat as the Programming profile on the installed
// model measured on tasks, or, asked first, one that fits (#1367).
func TestCodeUsesACodingModel(t *testing.T) {
	good := &contracts.ModelFit{Label: contracts.FitGood}
	f := newFakeChat()
	f.offered = []contracts.Model{
		{ID: "small-chat", Installed: true, SizeBytes: 1, Fit: good},
		{ID: "coder-9b", Tags: []string{taskModelTag}, SizeBytes: 5 << 30, Fit: good},
	}
	chat := func(args []string) error {
		_, _, err := runChat(t, f, args, "y\n/exit\n", true)
		return err
	}
	if err := codeCommand(nil, nil, codeIO{}, chat); err != nil {
		t.Fatal(err)
	}
	if len(f.installed) != 1 || f.installed[0] != "coder-9b" {
		t.Fatalf("offers the coding model: %v", f.installed)
	}
	if len(f.created) != 1 || f.created[0] != "programming|coder-9b" {
		t.Fatalf("created %v", f.created)
	}
	// Once installed, it's used without asking.
	f.offered[1].Installed = true
	f.created, f.installed = nil, nil
	if err := codeCommand([]string{"--profile", "mine"}, nil, codeIO{}, chat); err != nil {
		t.Fatal(err)
	}
	if len(f.installed) != 0 || f.created[0] != "mine|coder-9b" {
		t.Fatalf("installed %v created %v", f.installed, f.created)
	}
}

// --with sets the agent up, as connect --write, and starts it here.
func TestCodeWithAnAgent(t *testing.T) {
	var connected []string
	var ran string
	var errOut bytes.Buffer
	io := codeIO{err: &errOut, run: func(name string, args []string) error { ran = name; return nil }}
	connect := func(args []string) error { connected = args; return nil }
	if err := codeCommand([]string{"--with", "codex", "--model", "qwen3-coder"}, connect, io, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(connected, " ") != "codex --write --model qwen3-coder" || ran != "codex" || !strings.Contains(errOut.String(), "Codex CLI") {
		t.Fatalf("connect %v ran %q: %s", connected, ran, errOut.String())
	}
	if err := codeCommand([]string{"--with=claude-code"}, connect, io, nil); err != nil || ran != "claude" {
		t.Fatalf("claude-code runs claude: %v %q", err, ran)
	}
	err := codeCommand([]string{"--with", "vim"}, connect, io, nil)
	var e *exitError
	if !errors.As(err, &e) || e.code != 2 {
		t.Fatalf("an unknown agent is a usage error: %v", err)
	}
	if err := codeCommand([]string{"--with", "codex"}, func([]string) error { return errors.New("no model") }, io, nil); err == nil {
		t.Fatal("a failed setup doesn't start the agent")
	}
}

// Once a model passes the coding set (code-agent), coding picks among those,
// not the long-task models (#1591).
func TestCodePrefersCodeAgentModels(t *testing.T) {
	list := []contracts.Model{
		{ID: "tasks-small", Installed: true, Tags: []string{taskModelTag}, SizeBytes: 1},
		{ID: "agent", Installed: true, Tags: []string{taskModelTag, codeAgentTag}, SizeBytes: 9},
	}
	if m := codeModel(list); m == nil || m.ID != "agent" {
		t.Fatalf("picked %v", m)
	}
	list[1].Tags = []string{taskModelTag}
	if m := codeModel(list); m == nil || m.ID != "tasks-small" {
		t.Fatalf("without code-agent: %v", m)
	}
}
