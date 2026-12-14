package main

import (
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// toskarctl code (#1367): a coding session in this folder on a model
// measured on coding tasks, with nothing to set up. --with runs one of the
// established coding agents on Toskar's models instead.

const codeUsage = `usage: toskarctl code [flags] [message]
  Codes with Toskar in this folder (#1367): a chat as the Programming
  profile, on a model measured to finish coding tasks. It reads the folder
  freely, asks before it changes a file or runs a command, and follows
  AGENTS.md, TOSKAR.md or CLAUDE.md. The first time, it offers to install
  a coding model that suits this computer.

flags:
  --with agent    run claude-code, codex or opencode on Toskar's models
                  instead: sets it up (as connect --write) and starts it
  --model id      a model, or auto
  --resume [id]   continue a chat
  --project name  start or continue in a project
  --swarm [mode]  send each message to a swarm of agents

All of toskarctl chat's commands work while coding.`

// codeProfile is the built-in Programming profile.
const codeProfile = "programming"

// codeAgents are the agents --with starts, and the command each runs as.
var codeAgents = map[string]string{"claude-code": "claude", "codex": "codex", "opencode": "opencode"}

// codeWith takes --with and its agent out of args.
func codeWith(args []string) (rest []string, agent string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--with" || a == "-with":
			if i+1 >= len(args) {
				return nil, "", fmt.Errorf("--with needs an agent: claude-code, codex or opencode")
			}
			agent = args[i+1]
			i++
		case strings.HasPrefix(a, "--with="):
			agent = strings.TrimPrefix(a, "--with=")
		default:
			rest = append(rest, a)
		}
	}
	if _, ok := codeAgents[agent]; agent != "" && !ok {
		return nil, "", fmt.Errorf("toskarctl code --with doesn't know %q: use claude-code, codex or opencode", agent)
	}
	return rest, agent, nil
}

// codeIO is what --with needs to start an agent.
type codeIO struct {
	in       io.Reader
	out, err io.Writer
	dir      string
	// run starts the agent and waits for it; nil runs it for real.
	run func(name string, args []string) error
}

func codeCommand(args []string, connect func(args []string) error, streams codeIO, chat func(args []string) error) error {
	rest, agent, err := codeWith(args)
	if err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + codeUsage}
	}
	if slices.Contains(rest, "-h") || slices.Contains(rest, "--help") {
		fmt.Fprintln(streams.out, codeUsage)
		return nil
	}
	if agent == "" {
		return chat(append([]string{"--code"}, rest...))
	}
	connectArgs := []string{agent, "--write"}
	for i := 0; i < len(rest); i++ {
		if rest[i] == "--model" && i+1 < len(rest) {
			connectArgs = append(connectArgs, "--model", rest[i+1])
			i++
		} else if strings.HasPrefix(rest[i], "--model=") {
			connectArgs = append(connectArgs, rest[i])
		}
	}
	if err := connect(connectArgs); err != nil {
		return err
	}
	bin := codeAgents[agent]
	run := streams.run
	if run == nil {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%s is set up to use Toskar, but %q isn't installed here. Install it, then run %s in this folder", connectAgents[agent].name, bin, bin)
		}
		run = func(name string, args []string) error {
			cmd := exec.Command(name, args...)
			cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = streams.dir, streams.in, streams.out, streams.err
			return cmd.Run()
		}
	}
	fmt.Fprintf(streams.err, "Starting %s on Toskar's models.\n", connectAgents[agent].name)
	return run(bin, nil)
}

// codeAgentTag marks a catalog model that passes the quality run's coding set
// (#1591). Until the catalog has one, coding falls back to the models
// measured on long tasks.
const codeAgentTag = "code-agent"

// codeTag is the tag coding picks by: code-agent once any model has it.
func codeTag(list []contracts.Model) string {
	for _, m := range list {
		if slices.Contains(m.Tags, codeAgentTag) {
			return codeAgentTag
		}
	}
	return taskModelTag
}

// codeModel is the model a coding session uses: the smallest installed one
// measured on coding, or "" when there is none.
func codeModel(list []contracts.Model) *contracts.Model {
	var best *contracts.Model
	tag := codeTag(list)
	for i, m := range list {
		if m.Installed && contracts.SupportRoleOf(m) == "" && slices.Contains(m.Tags, tag) && (best == nil || m.SizeBytes < best.SizeBytes) {
			best = &list[i]
		}
	}
	return best
}

// ensureCodeModel picks a model measured on coding tasks: an installed one,
// or, asked first, one that fits this computer. Without one, the chat goes
// on with the model Toskar picks, and says so.
func (s *chatSession) ensureCodeModel() error {
	list, err := s.api.models()
	if err != nil || len(list) == 0 {
		return nil
	}
	if m := codeModel(list); m != nil {
		s.model = m.ID
		return nil
	}
	var pick *contracts.Model
	tag := codeTag(list)
	for i, m := range list {
		if slices.Contains(m.Tags, tag) && m.Fit != nil && m.Fit.Label != "" && m.Fit.Label != contracts.FitTooLarge && m.Fit.Label != contracts.FitUnsupported &&
			(pick == nil || m.SizeBytes < pick.SizeBytes) {
			pick = &list[i]
		}
	}
	installed := slices.ContainsFunc(list, func(m contracts.Model) bool {
		return m.Installed && contracts.SupportRoleOf(m) == "" && !strings.HasPrefix(m.ID, "ext:")
	})
	if pick == nil {
		if !installed {
			return s.ensureModel()
		}
		return s.offerStrongerComputer(list)
	}
	name := pick.DisplayName
	if name == "" {
		name = pick.ID
	}
	if !s.io.inTerminal {
		if !installed {
			return s.ensureModel()
		}
		return nil
	}
	fmt.Fprintf(s.io.out, "Coding goes much better with a model measured on coding tasks. %s (%s, %s here) suits this computer. Install it now? [y]es, [n]o: ", name, sizeText(pick.SizeBytes), pick.Fit.Label)
	line, ok, interrupted := s.readLine()
	if interrupted {
		fmt.Fprintln(s.io.out)
	}
	if answer := strings.ToLower(strings.TrimSpace(line)); !ok || (answer != "y" && answer != "yes") {
		if !installed {
			return &exitError{code: 2, msg: fmt.Sprintf("Nothing was installed. toskarctl models install %s installs this one.", pick.ID)}
		}
		s.note("Using the model Toskar picks. toskarctl models install " + pick.ID + " installs the coding model later.")
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.api.install(pick.ID, s.io.out) }()
	select {
	case err := <-done:
		if err == nil {
			s.model = pick.ID
		}
		return err
	case <-s.io.interrupts:
		return &exitError{code: 130, msg: "Stopped waiting. The download goes on in Toskar: toskarctl models list shows when it's there."}
	}
}

// strongerComputer is a model measured on coding tasks that runs well on one
// of the paired computers: a good fit first, then the smallest. ok is false
// when no paired computer runs one.
func strongerComputer(list []contracts.Model, elsewhere []contracts.ModelsFitResponse) (model contracts.Model, computer contracts.ModelsFitResponse, ok bool) {
	tagged := map[string]contracts.Model{}
	tag := codeTag(list)
	for _, m := range list {
		if slices.Contains(m.Tags, tag) && contracts.SupportRoleOf(m) == "" {
			tagged[m.ID] = m
		}
	}
	better := func(f contracts.ModelFit, m contracts.Model) bool {
		if !ok {
			return true
		}
		runsWell := func(l contracts.FitLabel) bool { return l == contracts.FitGood || l == contracts.FitExcellent }
		if runsWell(f.Label) != runsWell(computer.Fits[0].Label) {
			return runsWell(f.Label)
		}
		return m.SizeBytes < model.SizeBytes
	}
	for _, c := range elsewhere {
		for _, f := range c.Fits {
			m, tag := tagged[f.ModelID]
			if !tag || f.Label == "" || f.Label == contracts.FitTooLarge || f.Label == contracts.FitUnsupported || !better(f, m) {
				continue
			}
			model, ok = m, true
			computer = c
			computer.Fits = []contracts.ModelFit{f}
		}
	}
	return model, computer, ok
}

// offerStrongerComputer is for a computer too small for any model measured
// on coding tasks: when a paired computer runs one, it offers to install it
// there, and the chat's turns run on that computer (#1591).
func (s *chatSession) offerStrongerComputer(list []contracts.Model) error {
	m, c, ok := strongerComputer(list, s.api.fitsElsewhere())
	if !ok {
		s.note("No model measured on coding tasks fits this computer, so this uses the model Toskar picks. Small models read, explain and fix small things well; for bigger changes, pair a stronger computer with Toskar.")
		return nil
	}
	name, where := m.DisplayName, c.NodeName
	if name == "" {
		name = m.ID
	}
	if where == "" {
		where = c.NodeID
	}
	command := "toskarctl models install " + m.ID + " --node " + c.NodeID
	if !s.io.inTerminal {
		s.note(fmt.Sprintf("No model measured on coding tasks fits this computer, but %s runs on %s: %s installs it there. Until then, this uses the model Toskar picks.", name, where, command))
		return nil
	}
	fmt.Fprintf(s.io.out, "No model measured on coding tasks fits this computer, but %s (%s) runs %s on %s. Install it there and code with it? [y]es, [n]o: ", name, sizeText(m.SizeBytes), c.Fits[0].Label, where)
	line, ok, interrupted := s.readLine()
	if interrupted {
		fmt.Fprintln(s.io.out)
	}
	if answer := strings.ToLower(strings.TrimSpace(line)); !ok || (answer != "y" && answer != "yes") {
		s.note("Using the model Toskar picks. " + command + " installs the coding model there later.")
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.api.installOn(m.ID, c.NodeID, s.io.out) }()
	select {
	case err := <-done:
		if err == nil {
			s.model = m.ID
		}
		return err
	case <-s.io.interrupts:
		return &exitError{code: 130, msg: "Stopped waiting. The download goes on in Toskar: toskarctl models list shows when it's there."}
	}
}

// hasChatModel reports a model installed here that can answer a chat. An
// external server's models (ext:) don't count: a profile's Auto picks from
// the installed ones.
func hasChatModel(api chatAPI) bool {
	list, err := api.models()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(list, func(m contracts.Model) bool {
		return m.Installed && contracts.SupportRoleOf(m) == "" && !strings.HasPrefix(m.ID, "ext:")
	})
}
