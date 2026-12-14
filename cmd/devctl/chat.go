package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	toskar "github.com/yeixio/toskar-sdks/go"
	"github.com/yeixio/toskar-sdks/go/api"
	"golang.org/x/text/width"

	"github.com/yeixio/toskar-core/internal/askdata"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

const chatUsage = `usage: toskarctl chat [flags] [message]
  Chats with Toskar in the terminal (#959): the same chats as the apps, so
  one begun here continues on the phone and back. Answers stream as they're
  written. A tool that asks first, such as running code, shows what it
  would do and waits for y (yes), n (no), or a (always, in this chat).

  Piped in, it answers once, with what's piped as data to work on:
    make 2>&1 | toskarctl chat "Why did this fail?"

  If Toskar isn't running on this computer, it starts it, and says how to
  stop it. Toskar stays running after the chat.

flags:
  --resume [id]   continue a chat: its id, or pick from recent ones
  --model id      a model, or auto (the default)
  --profile id    answer as this profile
  --file path     data to work on with the first message
  --project name  start or continue in a project: its name or id
  --swarm [mode]  send each message to a swarm of agents: split (the
                  default) or race

while chatting:
  /new            start a new chat, in the same project
  /model id       answer with another model (auto to let Toskar pick)
  /profile id     answer as another profile
  /attach path    send a file as data with the next message
  /project name   move this chat into a project, or none to take it out;
                  alone, says which project it's in
  /swarm [mode]   send the next message to a swarm: split (the default) or
                  race; off stops the swarms --swarm asked for
  /agents         the last swarm's agents: part, how it went, and chat
  /open N         continue agent N's chat; /back returns
  /log            what ran in this chat, its result, and who allowed it
  /help           this help
  /exit           leave (or Ctrl-D)`

// chatAPI is what chat asks of Toskar; a test stands in for it.
type chatAPI interface {
	// createConversation starts a chat, in a project unless project is "".
	createConversation(profile, model, project string) (contracts.Conversation, error)
	conversations() ([]contracts.Conversation, error)
	// projects are the person's own projects (#1136).
	projects() ([]contracts.Project, error)
	// moveConversation puts a chat in a project, or "" takes it out.
	moveConversation(id, project string) error
	messages(id string) ([]contracts.Message, error)
	// models are the models Toskar offers, with what's installed.
	models() ([]contracts.Model, error)
	// runs are the tool calls in a chat, newest first.
	runs(id string) ([]toolRun, error)
	stream(ctx context.Context, req chatRequest) iter.Seq2[toskar.ChatStreamEvent, error]
	events(ctx context.Context) iter.Seq2[api.Event, error]
	decide(requestID string, allow, forChat bool) error
	// stop ends a chat's running turn and the commands in it.
	stop(id string) error
	// recommended is the model Toskar picks for code on this computer, or "".
	recommended() string
	// install sets up what answering needs, and a model, showing how it goes.
	install(id string, out io.Writer) error
	// fitsElsewhere is how the models fit on each paired computer, the
	// computer Toskar runs on left out.
	fitsElsewhere() []contracts.ModelsFitResponse
	// installOn installs a model on a paired computer, showing how it goes.
	installOn(id, node string, out io.Writer) error
	// computer is the Toskar computer's name when it isn't this one, where
	// a tool such as the terminal runs.
	computer() string
	// swarm is one of the person's swarms, with its agents (#1135).
	swarm(id string) (contracts.Swarm, error)
	// nodes are the computers Toskar knows, to name a swarm's.
	nodes() ([]contracts.Node, error)
}

// toolRun is one tool call on record.
type toolRun struct {
	At       time.Time `json:"at"`
	ToolID   string    `json:"tool_id"`
	Status   string    `json:"status"`
	Approval string    `json:"approval"`
	Summary  string    `json:"summary"`
	Error    string    `json:"error"`
}

// chatIO is where chat reads and writes. Piped input is data for one
// answer; output that isn't a terminal gets the answers' text only.
type chatIO struct {
	in          io.Reader
	inTerminal  bool
	out         io.Writer
	outTerminal bool
	errOut      io.Writer
	// size is the terminal's columns and rows, zero when it can't say.
	size func() (cols, rows int)
	// interrupts are Ctrl-C.
	interrupts <-chan os.Signal
}

// daemonChat is chatAPI on the daemon: its REST routes, and the SDK for
// the chat and event streams.
type daemonChat struct {
	rest daemonClient
	sdk  *toskar.Client
}

func newDaemonChat() (chatAPI, error) {
	d := newDaemon()
	// A chat's swarm goes in its request's body (swarmField).
	hc := &http.Client{Transport: swarmField{next: http.DefaultTransport.(*http.Transport).Clone()}}
	options := []toskar.Option{toskar.WithURL(d.base), toskar.WithKey(config.Env("API_KEY")), toskar.WithTimeout(0), toskar.WithHTTP(hc)}
	chat := daemonChat{rest: d}
	// On this computer, Toskar works in the folder you're in. On another,
	// this folder means nothing there.
	if dir, err := os.Getwd(); err == nil && chat.computer() == "" {
		options = append(options, toskar.WithHeader(contracts.ProjectHeader, url.PathEscape(dir)))
	}
	sdk, err := toskar.New(options...)
	if err != nil {
		return nil, err
	}
	chat.sdk = sdk
	return chat, nil
}

func (d daemonChat) computer() string {
	u, err := url.Parse(d.rest.base)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if host == "localhost" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return ""
	}
	return host
}

func (d daemonChat) createConversation(profile, model, project string) (contracts.Conversation, error) {
	var c contracts.Conversation
	body := map[string]string{"title": "Terminal chat"}
	if profile != "" {
		body["profile_id"] = profile
	}
	if project != "" {
		body["project_id"] = project
	}
	if model != "" && model != "auto" {
		body["model_id"] = model
	}
	err := d.rest.request(http.MethodPost, "/conversations", body, &c)
	return c, err
}

func (d daemonChat) conversations() ([]contracts.Conversation, error) {
	var list []contracts.Conversation
	err := d.rest.request(http.MethodGet, "/conversations", nil, &list)
	return list, err
}

func (d daemonChat) projects() ([]contracts.Project, error) {
	var list []contracts.Project
	err := d.rest.request(http.MethodGet, "/projects", nil, &list)
	return list, err
}

func (d daemonChat) moveConversation(id, project string) error {
	return d.rest.request(http.MethodPatch, "/conversations/"+url.PathEscape(id), map[string]string{"project_id": project}, nil)
}

func (d daemonChat) messages(id string) ([]contracts.Message, error) {
	var list []contracts.Message
	err := d.rest.request(http.MethodGet, "/conversations/"+id+"/messages", nil, &list)
	return list, err
}

func (d daemonChat) recommended() string {
	var r contracts.Recommendation
	if d.rest.request(http.MethodGet, "/models/recommend?purpose=coding", nil, &r) != nil || len(r.Models) == 0 {
		return ""
	}
	return r.Models[0].ID
}

func (d daemonChat) install(id string, out io.Writer) error {
	// Answers come when it's there, however long that takes.
	waiting := d.rest
	waiting.client = &http.Client{}
	if err := waiting.call(http.MethodPost, "/runtimes/llamacpp/install", nil, nil); err != nil {
		return err
	}
	return installModel(d.rest, id, "", out)
}

func (d daemonChat) fitsElsewhere() []contracts.ModelsFitResponse {
	var fits []contracts.ModelsFitResponse
	if d.rest.call(http.MethodGet, "/models/fit", nil, &fits) != nil || len(fits) < 2 {
		return nil
	}
	return fits[1:]
}

func (d daemonChat) installOn(id, node string, out io.Writer) error {
	return installModel(d.rest, id, node, out)
}

func (d daemonChat) stop(id string) error {
	return d.rest.request(http.MethodPost, "/chat/stop", map[string]string{"conversation_id": id}, nil)
}

func (d daemonChat) runs(id string) ([]toolRun, error) {
	var list []toolRun
	err := d.rest.request(http.MethodGet, "/tools/runs?limit=500&conversation_id="+url.QueryEscape(id), nil, &list)
	return list, err
}

func (d daemonChat) models() ([]contracts.Model, error) {
	return listModels(d.rest)
}

func (d daemonChat) stream(ctx context.Context, req chatRequest) iter.Seq2[toskar.ChatStreamEvent, error] {
	return d.sdk.ChatStream(withSwarm(ctx, req.Swarm), req.ChatJSONRequestBody)
}

func (d daemonChat) swarm(id string) (contracts.Swarm, error) {
	var s contracts.Swarm
	err := d.rest.request(http.MethodGet, "/swarms/"+url.PathEscape(id), nil, &s)
	return s, err
}

func (d daemonChat) nodes() ([]contracts.Node, error) {
	var list []contracts.Node
	err := d.rest.request(http.MethodGet, "/nodes", nil, &list)
	return list, err
}

func (d daemonChat) events(ctx context.Context) iter.Seq2[api.Event, error] {
	return d.sdk.Events(ctx)
}

func (d daemonChat) decide(requestID string, allow, forChat bool) error {
	return d.rest.request(http.MethodPost, "/tools/decide", map[string]any{"request_id": requestID, "allow": allow, "allow_session": forChat}, nil)
}

// chatSession is one terminal chat.
type chatSession struct {
	// code is a toskarctl code session (#1367).
	code    bool
	api     chatAPI
	io      chatIO
	lines   *bufio.Scanner
	conv    string
	model   string
	profile string
	// project is the project new chats start in, and projectName its name:
	// the one asked for, or the one of the chat continued (#1136).
	project, projectName string
	// pending is data from /attach for the next message.
	pending []string
	// asks are the tool approvals this chat's turns wait on.
	asks chan toolAsk
	// decided are the tool approvals answered, here or in another app.
	decided chan string
	// status is a tool's progress for the running turn.
	status chan string
	// commandOutput is what a running command writes, and outputLine what's
	// come of a line it hasn't finished.
	commandOutput chan string
	outputLine    string
	// typed are the lines typed, closed at the end of input.
	typed chan string
	// stopping says Ctrl-C has asked the running turn to stop.
	stopping bool
	// swarmMode is the swarm --swarm asked for on every message, and
	// nextSwarm the one /swarm asked for on the next (#1135).
	swarmMode, nextSwarm string
	// swarm is the latest swarm in this chat, and swarmChanged says it has
	// something new to show.
	swarm        swarmView
	swarmChanged chan struct{}
	// lanesShown is how many rows of the swarm's lines are at the bottom of
	// the screen, to redraw in place, and lanesDrawn what they say.
	lanesShown int
	lanesDrawn []string
	// names are the computers' names by id.
	names map[string]string
	// coordinator is the swarm's chat while /open continues an agent's.
	coordinator string
}

// toolAsk is a tool waiting for a yes or no (tool.requested).
type toolAsk struct {
	requestID, tool, reason string
	args                    map[string]any
	// alwaysAsks is a command no earlier yes covers, and cantUndo says it
	// can't be undone (#1017).
	alwaysAsks, cantUndo bool
	// afterOutside says it asks because the chat just read something from
	// outside, such as a web page.
	afterOutside bool
	// agent names a swarm's agent that asks, such as "Agent 2: tests".
	agent string
}

func chatCommand(args []string, streams chatIO, newAPI func() (chatAPI, error)) error {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(new(bytes.Buffer))
	model := fs.String("model", "", "")
	profile := fs.String("profile", "", "")
	file := fs.String("file", "", "")
	project := fs.String("project", "", "")
	resume := fs.Bool("resume", false, "")
	// code is toskarctl code (#1367): the Programming profile and a model
	// measured on coding tasks.
	code := fs.Bool("code", false, "")
	flagArgs, resumeID := resumeArg(args)
	flagArgs, swarmMode, err := swarmArg(flagArgs)
	if err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + chatUsage}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return &exitError{code: 2, msg: chatUsage}
	}
	rest := fs.Args()
	first := strings.TrimSpace(strings.Join(rest, " "))
	data := ""
	if *file != "" {
		raw, err := os.ReadFile(*file)
		if err != nil {
			return &exitError{code: 2, msg: err.Error()}
		}
		data = string(raw)
	}
	if !streams.inTerminal {
		raw, err := io.ReadAll(streams.in)
		if err != nil {
			return err
		}
		data = strings.TrimSpace(data + "\n" + string(raw))
		if first == "" {
			return &exitError{code: 2, msg: "Piped in, chat needs a message to go with it, such as: make 2>&1 | toskarctl chat \"Why did this fail?\""}
		}
	}

	client, err := newAPI()
	if err != nil {
		return err
	}
	if err := checkModelInstalled(client, *model); err != nil {
		return err
	}
	s := &chatSession{api: client, io: streams, lines: bufio.NewScanner(streams.in), model: *model, profile: *profile, code: *code, asks: make(chan toolAsk, 4), decided: make(chan string, 8), status: make(chan string, 8),
		swarmMode: swarmMode, swarmChanged: make(chan struct{}, 1)}
	if *project != "" {
		list, err := client.projects()
		if err != nil {
			return err
		}
		p, err := findProject(list, *project)
		if err != nil {
			return err
		}
		s.project, s.projectName = p.ID, p.Name
	}
	s.lines.Buffer(make([]byte, 0, 64<<10), 1<<20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.commandOutput = make(chan string, 64)
	s.typed = make(chan string)
	go s.readInput(ctx)
	go s.watch(ctx)
	switch {
	case *model == "" && *code:
		if err := s.ensureCodeModel(); err != nil {
			return err
		}
	case *model == "":
		if err := s.ensureModel(); err != nil {
			return err
		}
	}
	// The Programming profile answers once there's a model to answer with:
	// with none, Toskar's own reply says how to get one, as in chat.
	if *code && s.profile == "" && (s.model != "" || hasChatModel(client)) {
		s.profile = codeProfile
	}

	switch {
	case *resume:
		if err := s.resume(resumeID); err != nil {
			return err
		}
	default:
		if err := s.newChat(); err != nil {
			return err
		}
	}
	if data != "" {
		s.pending = append(s.pending, data)
	}
	if first != "" {
		if err := s.turn(ctx, first); err != nil {
			return err
		}
	}
	if !streams.inTerminal {
		fmt.Fprintf(streams.errOut, "Continue this chat: toskarctl chat --resume %s\n", s.conv)
		return nil
	}
	return s.loop(ctx)
}

// resumeArg takes the id after --resume out of args, since flag's
// booleans take no value: the args for flag, and the id or "".
func resumeArg(args []string) ([]string, string) {
	out := make([]string, 0, len(args))
	id := ""
	for i := 0; i < len(args); i++ {
		if (args[i] == "--resume" || args[i] == "-resume") && i+1 < len(args) && looksLikeID(args[i+1]) {
			out = append(out, "--resume")
			id = args[i+1]
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out, id
}

// looksLikeID reports a conversation id: hex with dashes, not a message.
func looksLikeID(s string) bool {
	if len(s) < 8 || strings.ContainsAny(s, " \t") {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && r != '-' {
			return false
		}
	}
	return true
}

func (s *chatSession) newChat() error {
	c, err := s.api.createConversation(s.profile, s.model, s.project)
	if err != nil {
		return err
	}
	s.conv, s.coordinator = c.ID, ""
	if s.project != "" {
		s.note("New chat in " + s.projectName + ". /help for commands.")
	} else {
		s.note("New chat. /help for commands.")
	}
	s.suggestTaskModel()
	return nil
}

// resume picks up a chat: id, or one picked from the recent ones. With a
// project, the recent ones are the project's, and a chat named by id moves
// into it.
func (s *chatSession) resume(id string) error {
	if id == "" {
		list, err := s.api.conversations()
		if err != nil {
			return err
		}
		if s.project != "" {
			list = slices.DeleteFunc(list, func(c contracts.Conversation) bool { return c.ProjectID != s.project })
			if len(list) == 0 {
				return fmt.Errorf("there are no chats in %s to continue yet: run toskarctl chat --project %q to start one", s.projectName, s.projectName)
			}
		}
		if len(list) == 0 {
			return fmt.Errorf("there are no chats to continue yet: run toskarctl chat to start one")
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].UpdatedAt.After(list[j].UpdatedAt) })
		list = list[:min(len(list), 10)]
		if !s.io.inTerminal {
			id = list[0].ID
		} else {
			for i, c := range list {
				fmt.Fprintf(s.io.out, "%2d. %s  %s\n", i+1, titleOf(c), s.dim(c.UpdatedAt.Local().Format("Jan 2 15:04")))
			}
			fmt.Fprint(s.io.out, "Continue which? ")
			line, ok, _ := s.readLine()
			if !ok {
				return io.EOF
			}
			n, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || n < 1 || n > len(list) {
				return fmt.Errorf("pick a number from 1 to %d", len(list))
			}
			id = list[n-1].ID
		}
	}
	s.conv, s.coordinator = id, ""
	if err := s.joinProject(); err != nil {
		return err
	}
	if err := s.showLast(id); err != nil {
		return err
	}
	if s.project != "" {
		s.note("Continuing in " + s.projectName + ". /help for commands.")
	} else {
		s.note("Continuing. /help for commands.")
	}
	return nil
}

// showLast shows a chat's last exchange, so it picks up where it was.
func (s *chatSession) showLast(id string) error {
	msgs, err := s.api.messages(id)
	if err != nil {
		return err
	}
	for _, m := range msgs[max(0, len(msgs)-2):] {
		who := "You"
		if m.Role == "assistant" {
			who = "Toskar"
		}
		text := m.Content
		if m.Role == "user" {
			if prompt, data := askdata.Prompt(text); data {
				text = prompt + " " + s.dim("(with data)")
			}
		}
		fmt.Fprintf(s.io.out, "%s %s\n", s.dim(who+":"), text)
	}
	return nil
}

// joinProject settles the project of a chat being continued: one asked for
// with --project, which the chat moves into, or else the chat's own, so /new
// starts there too.
func (s *chatSession) joinProject() error {
	in, err := s.chatProject()
	if err != nil {
		return err
	}
	if s.project == "" {
		if in == "" {
			return nil
		}
		list, err := s.api.projects()
		if err != nil {
			return err
		}
		for _, p := range list {
			if p.ID == in {
				s.project, s.projectName = p.ID, p.Name
			}
		}
		return nil
	}
	if in == s.project {
		return nil
	}
	if err := s.api.moveConversation(s.conv, s.project); err != nil {
		return err
	}
	s.note("Moved this chat to " + s.projectName + ".")
	return nil
}

// chatProject is the id of the project this chat is in, as Toskar has it now:
// another app may have moved it. "" is none.
func (s *chatSession) chatProject() (string, error) {
	list, err := s.api.conversations()
	if err != nil {
		return "", err
	}
	for _, c := range list {
		if c.ID == s.conv {
			return c.ProjectID, nil
		}
	}
	return "", nil
}

// findProject is the project ref names: its id, or its name in any case.
func findProject(list []contracts.Project, ref string) (contracts.Project, error) {
	var named []contracts.Project
	for _, p := range list {
		if p.ID == ref {
			return p, nil
		}
		if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(ref)) {
			named = append(named, p)
		}
	}
	switch len(named) {
	case 0:
		return contracts.Project{}, fmt.Errorf("you have no project called %q; toskarctl projects lists yours", ref)
	case 1:
		return named[0], nil
	}
	ids := make([]string, len(named))
	for i, p := range named {
		ids[i] = p.ID
	}
	return contracts.Project{}, fmt.Errorf("more than one of your projects is called %q; use its id: %s", ref, strings.Join(ids, ", "))
}

// projectCommand is /project: alone, it says which project this chat is in;
// with a name or id, it moves the chat there; with none, out of its project.
func (s *chatSession) projectCommand(arg string) error {
	in, err := s.chatProject()
	if err != nil {
		return err
	}
	list, err := s.api.projects()
	if err != nil {
		return err
	}
	var current *contracts.Project
	for i, p := range list {
		if p.ID == in {
			current = &list[i]
		}
	}
	switch {
	case arg == "":
		if current == nil {
			fmt.Fprintln(s.io.out, "This chat isn't in a project. /project name moves it into one; toskarctl projects lists yours.")
			return nil
		}
		fmt.Fprintf(s.io.out, "This chat is in %s.\n", current.Name)
		instructions := "none"
		if strings.TrimSpace(current.Instructions) != "" {
			instructions = "yes, every chat in it follows them"
		}
		fmt.Fprintln(s.io.out, "  Instructions: "+instructions)
		folder := "none"
		if current.Folder != "" {
			folder = current.Folder
			// Toskar works in the folder a terminal on its own computer is in,
			// before the project's.
			if s.api.computer() == "" {
				folder += ", though here the chat works in this terminal's folder"
			}
		}
		fmt.Fprintln(s.io.out, "  Folder: "+folder)
		return nil
	case strings.EqualFold(arg, "none"):
		if current == nil {
			s.note("This chat isn't in a project.")
			return nil
		}
		if err := s.api.moveConversation(s.conv, ""); err != nil {
			return err
		}
		s.project, s.projectName = "", ""
		s.note("Took this chat out of " + current.Name + ".")
		return nil
	}
	p, err := findProject(list, arg)
	if err != nil {
		return err
	}
	s.project, s.projectName = p.ID, p.Name
	if current != nil && current.ID == p.ID {
		s.note("This chat is already in " + p.Name + ".")
		return nil
	}
	if err := s.api.moveConversation(s.conv, p.ID); err != nil {
		return err
	}
	s.note("Moved this chat to " + p.Name + ".")
	return nil
}

func titleOf(c contracts.Conversation) string {
	if strings.TrimSpace(c.Title) == "" {
		return "Untitled chat"
	}
	return c.Title
}

// loop reads messages and commands until /exit or the end of input.
func (s *chatSession) loop(ctx context.Context) error {
	for {
		// A Ctrl-C that came as a turn ended isn't for the prompt.
		select {
		case <-s.io.interrupts:
		default:
		}
		fmt.Fprint(s.io.out, s.prompt())
		typed, ok, _ := s.readLine()
		if !ok {
			fmt.Fprintln(s.io.out)
			return s.lines.Err()
		}
		line := strings.TrimSpace(typed)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "/") {
			done, err := s.command(line)
			if err != nil {
				fmt.Fprintln(s.io.errOut, err)
			}
			if done {
				return nil
			}
			continue
		}
		if err := s.turn(ctx, line); err != nil {
			fmt.Fprintln(s.io.errOut, err)
		}
	}
}

// command runs a /command; done says the chat is over.
func (s *chatSession) command(line string) (done bool, err error) {
	name, arg, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
	arg = strings.TrimSpace(arg)
	switch name {
	case "exit", "quit":
		return true, nil
	case "help":
		fmt.Fprintln(s.io.out, chatUsage)
	case "new":
		return false, s.newChat()
	case "model":
		if arg == "" {
			return false, errors.New("/model needs a model id, or auto")
		}
		if err := checkModelInstalled(s.api, arg); err != nil {
			return false, err
		}
		s.model = arg
		s.note("Answering with " + arg + ".")
	case "profile":
		if arg == "" {
			return false, errors.New("/profile needs a profile id")
		}
		s.profile = arg
		s.note("Answering as " + arg + ".")
	case "attach":
		raw, err := os.ReadFile(arg)
		if err != nil {
			return false, err
		}
		s.pending = append(s.pending, string(raw))
		s.note(fmt.Sprintf("Attached %s; it goes with your next message.", arg))
	case "log":
		return false, s.log()
	case "project":
		return false, s.projectCommand(arg)
	case "swarm":
		return false, s.swarmCommand(arg)
	case "agents":
		return false, s.agents()
	case "open":
		return false, s.openAgent(arg)
	case "back":
		return false, s.back()
	default:
		return false, fmt.Errorf("there's no /%s; /help lists the commands", name)
	}
	return false, nil
}

// showNotice says what the answer's notice says, such as that another model
// answered because the one asked for couldn't. It goes to standard error, so a
// pipe still gets only the answer.
func (s *chatSession) showNotice() {
	msgs, err := s.api.messages(s.conv)
	if err != nil || len(msgs) == 0 {
		return
	}
	if last := msgs[len(msgs)-1]; last.Role == "assistant" && last.Meta != nil && last.Meta.Notice != "" {
		fmt.Fprintln(s.io.errOut, s.dim(last.Meta.Notice))
	}
}

// firstModel is the model to start with on this computer, nil when none would
// run: one measured to finish tasks if it fits well, or the one Toskar
// recommends, or the smallest that fits well, or the smallest that runs at all.
func firstModel(list []contracts.Model, recommended string) *contracts.Model {
	runs := func(m contracts.Model) bool {
		return contracts.SupportRoleOf(m) == "" && m.Fit != nil && m.Fit.Label != "" &&
			m.Fit.Label != contracts.FitTooLarge && m.Fit.Label != contracts.FitUnsupported
	}
	fitsWell := func(m contracts.Model) bool {
		return runs(m) && (m.Fit.Label == contracts.FitExcellent || m.Fit.Label == contracts.FitGood)
	}
	smallest := func(ok func(contracts.Model) bool) *contracts.Model {
		var best *contracts.Model
		for i, m := range list {
			if ok(m) && (best == nil || m.SizeBytes < best.SizeBytes) {
				best = &list[i]
			}
		}
		return best
	}
	if m := smallest(func(m contracts.Model) bool { return fitsWell(m) && slices.Contains(m.Tags, taskModelTag) }); m != nil {
		return m
	}
	if m := smallest(func(m contracts.Model) bool { return m.ID == recommended && runs(m) }); m != nil {
		return m
	}
	if m := smallest(fitsWell); m != nil {
		return m
	}
	return smallest(runs)
}

// ensureModel sets Toskar up to answer when it has no model yet: it says so in
// a sentence, and offers the one that suits this computer (#1017).
func (s *chatSession) ensureModel() error {
	list, err := s.api.models()
	if err != nil || len(list) == 0 {
		return nil
	}
	for _, m := range list {
		if m.Installed && contracts.SupportRoleOf(m) == "" {
			return nil
		}
	}
	pick := firstModel(list, s.api.recommended())
	if pick == nil {
		return &exitError{code: 2, msg: "Toskar has no model yet, and this computer can't run any of them well. toskarctl models list shows what each needs."}
	}
	name := pick.DisplayName
	if name == "" {
		name = pick.ID
	}
	if !s.io.inTerminal {
		return &exitError{code: 2, msg: fmt.Sprintf("Toskar has no model yet. Install one with: toskarctl models install %s", pick.ID)}
	}
	fmt.Fprintf(s.io.out, "Toskar has no model yet, and needs one to answer. %s (%s, %s here) suits this computer. Install it now? [y]es, [n]o: ", name, sizeText(pick.SizeBytes), pick.Fit.Label)
	line, ok, interrupted := s.readLine()
	if interrupted {
		fmt.Fprintln(s.io.out)
	}
	if answer := strings.ToLower(strings.TrimSpace(line)); !ok || (answer != "y" && answer != "yes") {
		return &exitError{code: 2, msg: fmt.Sprintf("Nothing was installed. toskarctl models list shows the models, and toskarctl models install %s installs this one.", pick.ID)}
	}
	done := make(chan error, 1)
	go func() { done <- s.api.install(pick.ID, s.io.out) }()
	select {
	case err := <-done:
		return err
	case <-s.io.interrupts:
		return &exitError{code: 130, msg: "Stopped waiting. The download goes on in Toskar: toskarctl models list shows when it's there."}
	}
}

// suggestTaskModel says when nothing installed does well at work such as fixing
// code, and which model would: the difference is large (#1017). A person who
// named a model has chosen.
func (s *chatSession) suggestTaskModel() {
	if s.model != "" || !s.io.outTerminal {
		return
	}
	list, err := s.api.models()
	if err != nil {
		return
	}
	var best *contracts.Model
	for i, m := range list {
		if !slices.Contains(m.Tags, taskModelTag) {
			continue
		}
		if m.Installed {
			return
		}
		// The first that runs here, as the web's hint picks (#1583): with
		// several measured, a smaller one may fit where the first doesn't.
		if best == nil || (!runsHere(best.Fit) && runsHere(m.Fit)) {
			best = &list[i]
		}
	}
	if best == nil {
		return
	}
	switch fit := best.Fit; {
	case fit == nil || fit.Label == "" || fit.Label == contracts.FitTooLarge || fit.Label == contracts.FitUnsupported:
		s.note(fmt.Sprintf("Work such as fixing code goes much better with %s, which needs more than this computer has. Smaller models often can't finish it. A connected computer may run it.", best.DisplayName))
	default:
		s.note(fmt.Sprintf("Work such as fixing code goes much better with %s (%s, %s here). Install it with: toskarctl models install %s", best.DisplayName, sizeText(best.SizeBytes), fit.Label, best.ID))
	}
}

// runsHere is whether a fit says the model runs on this computer.
func runsHere(fit *contracts.ModelFit) bool {
	return fit != nil && fit.Label != "" && fit.Label != contracts.FitTooLarge && fit.Label != contracts.FitUnsupported
}

// taskModelTag marks a catalog model measured to finish tasks (#1034).
const taskModelTag = "tasks"

// checkModelInstalled refuses a model Toskar has but hasn't installed: asked
// for one, you'd otherwise get an answer from another and not know it. Models
// it doesn't list, such as an external server's, are for it to find or refuse.
func checkModelInstalled(api chatAPI, id string) error {
	if id == "" || id == "auto" {
		return nil
	}
	list, err := api.models()
	if err != nil {
		return nil
	}
	for _, m := range list {
		if m.ID == id && !m.Installed {
			return &exitError{code: 2, msg: fmt.Sprintf("%s isn't installed. Install it with: toskarctl models install %s", id, id)}
		}
	}
	return nil
}

// log prints what ran in this chat, oldest first (#1017).
func (s *chatSession) log() error {
	runs, err := s.api.runs(s.conv)
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		s.note("Nothing has run in this chat yet.")
		return nil
	}
	for _, r := range slices.Backward(runs) {
		line := fmt.Sprintf("%s  %s", r.At.Local().Format("15:04:05"), r.ToolID)
		if r.Summary != "" {
			line += "  " + r.Summary
		}
		fmt.Fprintln(s.io.out, line)
		fmt.Fprintln(s.io.out, s.dim("  "+runOutcome(r)))
	}
	return nil
}

// runOutcome says how a call ended and who allowed it.
func runOutcome(r toolRun) string {
	result := r.Status
	switch {
	case r.Status == "denied" && r.Approval == "you":
		return "not run: you said no"
	case r.Status == "denied":
		return "not run: " + r.Error
	case r.Error != "":
		result = "failed: " + r.Error
	}
	who := map[string]string{"profile": "allowed by the profile", "you": "you said yes", "session": "you said always"}[r.Approval]
	if who == "" {
		return result
	}
	return result + ", " + who
}

// turn sends one message and streams its answer. A tool that asks first
// waits for a yes or no here, read in this goroutine with the rest of the
// input, so the question and the next message never share a line.
func (s *chatSession) turn(ctx context.Context, text string) error {
	s.stopping = false
	if len(s.pending) > 0 {
		text = askdata.Message(text, strings.Join(s.pending, "\n\n"))
		s.pending = nil
	}
	conv := s.conv
	req := api.ChatJSONRequestBody{Message: text, ConversationId: &conv, Client: ptrTo("terminal"), TimeZone: ptrTo(time.Local.String())}
	// Someone reading sees the answer as it's written (#1006). A pipe gets it
	// whole, since text can't be taken back from a file.
	if s.io.outTerminal {
		req.Live = ptrTo(true)
	}
	if s.model != "" {
		req.ModelId = ptrTo(s.model)
	}
	if s.profile != "" {
		req.ProfileId = ptrTo(s.profile)
	}
	// /swarm asks for the next message; --swarm for each, though not in an
	// agent's own chat, which is one agent's work.
	mode := s.nextSwarm
	if mode == "" && s.coordinator == "" {
		mode = s.swarmMode
	}
	s.nextSwarm = ""
	// A swarm started in this turn when the count passes startSeq; settled
	// says its lines are final, once the answer comes.
	startSeq, _, _ := s.swarm.current()
	settled := false
	s.lanesShown, s.lanesDrawn = 0, nil
	settle := func() {
		if seq, id, conv := s.swarm.current(); !settled && seq > startSeq && conv == s.conv {
			settled = true
			s.finishSwarm(id)
			s.lanesShown = 0
		}
	}
	type item struct {
		e   toskar.ChatStreamEvent
		err error
	}
	items := make(chan item)
	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer close(items)
		for e, err := range s.api.stream(turnCtx, chatRequest{ChatJSONRequestBody: req, Swarm: mode}) {
			select {
			case items <- item{e, err}:
			case <-turnCtx.Done():
				return
			}
		}
	}()
	wrote := false
	// shown is the answer so far that can still be erased from the screen.
	shown := ""
	for {
		select {
		case it, ok := <-items:
			if !ok {
				return nil
			}
			if it.err != nil {
				if wrote {
					fmt.Fprintln(s.io.out)
				}
				return it.err
			}
			s.endOutputLine()
			if it.e.Content != "" || it.e.Type == "done" {
				// The swarm's lines stand above its answer.
				settle()
			}
			s.lanesShown = 0
			switch it.e.Type {
			case "token":
				fmt.Fprint(s.io.out, it.e.Content)
				shown += it.e.Content
				wrote = true
			case "replace":
				if !s.erase(shown) && wrote {
					fmt.Fprintln(s.io.out)
				}
				fmt.Fprint(s.io.out, it.e.Content)
				shown = it.e.Content
				wrote = it.e.Content != ""
			case "done":
				if wrote {
					fmt.Fprintln(s.io.out)
				}
				s.showNotice()
				if m := it.e.Metrics; m != nil && s.io.outTerminal && m.EvalTokPerSec > 0 {
					fmt.Fprintln(s.io.out, s.dim(fmt.Sprintf("%.0f tokens/s", m.EvalTokPerSec)))
				}
				return nil
			}
		case <-s.swarmChanged:
			if settled && s.io.outTerminal {
				// Under the answer, the lines would only get in its way.
				s.swarm.take()
				continue
			}
			if s.io.outTerminal {
				if wrote {
					fmt.Fprintln(s.io.out)
					wrote = false
				}
				shown = ""
				s.endOutputLine()
			}
			s.showSwarm()
		case a := <-s.asks:
			s.lanesShown = 0
			if wrote {
				fmt.Fprintln(s.io.out)
				wrote = false
			}
			s.endOutputLine()
			// What's above the question stays, as the reason for it.
			shown = ""
			s.ask(a)
		case st := <-s.status:
			s.endOutputLine()
			if s.io.outTerminal {
				s.lanesShown = 0
				if wrote {
					fmt.Fprintln(s.io.out)
					wrote = false
				}
				shown = ""
				fmt.Fprintln(s.io.out, s.dim("· "+st))
			}
		case text := <-s.commandOutput:
			if !s.io.outTerminal {
				continue
			}
			if wrote {
				fmt.Fprintln(s.io.out)
				wrote = false
			}
			shown = ""
			s.lanesShown = 0
			s.showOutput(text)
		case <-s.io.interrupts:
			// A second Ctrl-C doesn't wait for the turn to end.
			if s.stopping {
				s.endOutputLine()
				return nil
			}
			if wrote {
				fmt.Fprintln(s.io.out)
				wrote = false
			}
			shown = ""
			s.lanesShown = 0
			s.stopTurn()
		}
	}
}

// stopTurn asks Toskar to stop this chat's running turn and its commands. The
// turn ends with what was written, and the chat stays open.
func (s *chatSession) stopTurn() {
	s.stopping = true
	s.endOutputLine()
	// Stopping the swarm's chat stops its agents too.
	if _, id, conv := s.swarm.current(); id != "" && conv == s.conv && s.swarm.running() {
		s.note("Stopping the swarm and its agents. Press Ctrl-C again not to wait.")
	} else {
		s.note("Stopping. Press Ctrl-C again not to wait.")
	}
	go func() {
		if err := s.api.stop(s.conv); err != nil {
			fmt.Fprintln(s.io.errOut, err)
		}
	}()
}

// controlCodes are a terminal's codes for color and moving around, which a
// command's output has no business sending to this screen.
var controlCodes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b.`)

// showOutput shows what a command wrote, faintly and a line at a time.
func (s *chatSession) showOutput(text string) {
	s.outputLine += text
	for {
		line, rest, found := strings.Cut(s.outputLine, "\n")
		if !found {
			return
		}
		s.outputLine = rest
		s.printOutputLine(line)
	}
}

// endOutputLine shows a line the command hasn't finished, before anything else
// goes on the screen.
func (s *chatSession) endOutputLine() {
	if s.outputLine != "" {
		s.printOutputLine(s.outputLine)
		s.outputLine = ""
	}
}

func (s *chatSession) printOutputLine(line string) {
	fmt.Fprintln(s.io.out, s.dim("  "+plainOutput(line)))
}

// plainOutput is a line of a command's output with its control codes taken
// out. A progress bar rewrites its line with returns, and only its last state
// is kept.
func plainOutput(line string) string {
	line = controlCodes.ReplaceAllString(line, "")
	line = strings.TrimRight(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	return strings.Map(func(r rune) rune {
		if r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, line)
}

// readInput passes on what's typed, so that waiting for it can be interrupted.
func (s *chatSession) readInput(ctx context.Context) {
	defer close(s.typed)
	for s.lines.Scan() {
		select {
		case s.typed <- s.lines.Text():
		case <-ctx.Done():
			return
		}
	}
}

// readLine waits for a line. ok is false at the end of input or on Ctrl-C,
// and interrupted says which.
func (s *chatSession) readLine() (line string, ok, interrupted bool) {
	select {
	case line, ok = <-s.typed:
		return line, ok, false
	case <-s.io.interrupts:
		return "", false, true
	}
}

// readAnswer waits for a line, or for another app to answer this question.
func (s *chatSession) readAnswer(requestID string) (line string, ok, interrupted, elsewhere bool) {
	for {
		select {
		case line, ok = <-s.typed:
			return line, ok, false, false
		case <-s.io.interrupts:
			return "", false, true, false
		case id := <-s.decided:
			if id == requestID {
				return "", false, false, true
			}
		}
	}
}

// erase clears text just written from the screen, and says whether it could:
// not when the terminal can't say its size, or some of it has scrolled away.
func (s *chatSession) erase(text string) bool {
	if text == "" || s.io.size == nil {
		return false
	}
	cols, rows := s.io.size()
	if cols <= 0 || rows <= 0 {
		return false
	}
	n := rowsOf(text, cols)
	if n >= rows {
		return false
	}
	fmt.Fprint(s.io.out, "\r")
	if n > 1 {
		fmt.Fprintf(s.io.out, "\x1b[%dA", n-1)
	}
	fmt.Fprint(s.io.out, "\x1b[J")
	return true
}

// rowsOf is how many rows text takes on a terminal this many columns wide.
func rowsOf(text string, cols int) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		n += max(1, (cellsOf(line)+cols-1)/cols)
	}
	return n
}

// cellsOf is how many columns a line takes: two for wide characters such as
// Japanese, and none for marks that combine with the one before.
func cellsOf(line string) int {
	n := 0
	for _, r := range line {
		switch {
		case r == '\t':
			n += 8 - n%8
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r):
		case isWide(r):
			n += 2
		default:
			n++
		}
	}
	return n
}

func isWide(r rune) bool {
	k := width.LookupRune(r).Kind()
	return k == width.EastAsianWide || k == width.EastAsianFullwidth
}

// ask shows a tool waiting for permission, and sends the answer.
func (s *chatSession) ask(a toolAsk) {
	who := "Toskar"
	if a.agent != "" {
		// Allowing always is for this agent's chat alone.
		who = a.agent
	}
	switch {
	case a.tool == swarmApply && a.reason != "":
		// A task swarm's change, for the person's folder: the reason says
		// where, and how many files. It asks each time.
		a.alwaysAsks = true
		fmt.Fprintln(s.io.out, a.reason+".")
	default:
		fmt.Fprintf(s.io.out, "%s wants to run %s", who, a.tool)
		if where := s.api.computer(); where != "" {
			fmt.Fprintf(s.io.out, " on %s", where)
		}
		// A chat's own tool calls all give the same reason, which says nothing.
		if a.reason != "" && a.reason != "chat requested tool" {
			fmt.Fprintf(s.io.out, ", %s", a.reason)
		}
		fmt.Fprintln(s.io.out, ":")
		if raw, err := json.MarshalIndent(a.args, "  ", "  "); err == nil && len(a.args) > 0 {
			fmt.Fprintf(s.io.out, "  %s\n", raw)
		}
	}
	if a.cantUndo {
		fmt.Fprintln(s.io.out, "This can't be undone.")
	}
	if a.afterOutside {
		fmt.Fprintln(s.io.out, "This chat just read something from outside, such as a web page. Check that this is what you asked for.")
	}
	allow, forChat := false, false
	if !s.io.inTerminal {
		fmt.Fprintln(s.io.out, "Not allowed: there's no one at the terminal to ask. Chat without a pipe to answer.")
	} else {
		if a.alwaysAsks {
			fmt.Fprint(s.io.out, "Allow? [y]es, [n]o (this one asks every time): ")
		} else {
			if a.tool == "terminal" {
				s.note("Always also lets known commands such as make and npm run keep going, and those run the project's own code. Choose it only for a project you trust.")
			}
			if a.agent != "" {
				fmt.Fprint(s.io.out, "Allow? [y]es, [n]o, [a]lways for this agent: ")
			} else {
				fmt.Fprint(s.io.out, "Allow? [y]es, [n]o, [a]lways in this chat: ")
			}
		}
		line, ok, interrupted, elsewhere := s.readAnswer(a.requestID)
		if elsewhere {
			fmt.Fprintln(s.io.out)
			s.note("Answered in another app.")
			return
		}
		if ok {
			switch strings.ToLower(strings.TrimSpace(line)) {
			case "y", "yes":
				allow = true
			case "a", "always":
				// An "a" where it isn't offered isn't a yes.
				allow, forChat = !a.alwaysAsks, !a.alwaysAsks
			}
		}
		if interrupted {
			fmt.Fprintln(s.io.out)
			s.stopTurn()
		}
	}
	if err := s.api.decide(a.requestID, allow, forChat); err != nil {
		fmt.Fprintln(s.io.errOut, err)
	}
}

// watch follows Toskar's events for this chat: tools waiting for a yes or
// no, and tools at work, for the turn to show.
func (s *chatSession) watch(ctx context.Context) {
	for e, err := range s.api.events(ctx) {
		if err != nil {
			return
		}
		var p map[string]any
		if e.Payload != nil {
			p = *e.Payload
		}
		if conv, _ := p["conversation_id"].(string); conv != "" && conv != s.conv {
			// A swarm's agents ask in chats of their own (#1135).
			if (e.Type != "tool.requested" && e.Type != "tool.decided") || !s.swarm.inSwarm(p) {
				continue
			}
		}
		switch e.Type {
		case "swarm.started", "swarm.agent.started", "swarm.agent.progress", "swarm.agent.finished",
			"swarm.merging", "swarm.finished", "swarm.note":
			s.noteSwarmEvent(e.Type, p)
		case "tool.requested":
			a := toolAsk{}
			a.requestID, _ = p["request_id"].(string)
			a.tool, _ = p["tool_id"].(string)
			a.reason, _ = p["reason"].(string)
			a.args, _ = p["args"].(map[string]any)
			a.alwaysAsks, _ = p["always_asks"].(bool)
			a.cantUndo, _ = p["cant_undo"].(bool)
			a.afterOutside, _ = p["after_outside"].(bool)
			if n := int(number(p, "agent_number")); n > 0 {
				a.agent, _ = p["agent"].(string)
				if a.agent == "" {
					a.agent = fmt.Sprintf("Agent %d", n)
				}
			}
			if a.requestID != "" {
				s.asks <- a
			}
		case "tool.decided":
			if id, _ := p["request_id"].(string); id != "" {
				select {
				case s.decided <- id:
				default:
					// Nobody has been asked for a while: older answers can go.
					select {
					case <-s.decided:
					default:
					}
					select {
					case s.decided <- id:
					default:
					}
				}
			}
		case "tool.started":
			summary, _ := p["summary"].(string)
			tool, _ := p["tool_id"].(string)
			select {
			case s.status <- stepLine(tool, summary):
			default:
			}
		case "tool.completed":
			if line := stepEnded(p); line != "" {
				select {
				case s.status <- line:
				default:
				}
			}
		case "tool.output":
			if text, _ := p["text"].(string); text != "" {
				select {
				case s.commandOutput <- text:
				default:
				}
			}
		}
	}
}

// stepLine says in plain words what a task is doing (#1017). /log has the rest.
func stepLine(tool, summary string) string {
	verbs := map[string]string{
		"terminal": "Running", "filesystem.read": "Reading", "filesystem.write": "Writing", "filesystem.search": "Looking for",
		"internet.search": "Searching the web for", "internet.open": "Opening", "git.status": "Checking what changed",
		"git.diff": "Reading the changes", "git.log": "Reading the history", "git.show": "Reading a commit",
		"git.add": "Staging", "git.commit": "Committing", "git.push": "Pushing", "files.create": "Making a file", "code.execute": "Running code",
	}
	verb, known := verbs[tool]
	switch {
	case !known && summary == "":
		return tool
	case !known:
		return summary
	case summary == "" || tool == "code.execute" || strings.HasPrefix(tool, "git.status"):
		return verb
	}
	return verb + " " + summary
}

// stepEnded says how a step ended, when there's something to say: a command
// that failed, or one that took a while.
func stepEnded(p map[string]any) string {
	exit, _ := p["exit"].(float64)
	took, _ := p["duration_ms"].(float64)
	seconds := int(took / 1000)
	switch {
	case exit != 0 && seconds >= 5:
		return fmt.Sprintf("That failed with exit code %d, after %ds", int(exit), seconds)
	case exit != 0:
		return fmt.Sprintf("That failed with exit code %d", int(exit))
	case seconds >= 5:
		return fmt.Sprintf("That took %ds", seconds)
	}
	return ""
}

func (s *chatSession) prompt() string {
	if !s.io.outTerminal {
		return ""
	}
	return "› "
}

func (s *chatSession) note(text string) {
	if s.io.outTerminal {
		fmt.Fprintln(s.io.out, s.dim(text))
	}
}

// dim is text a terminal shows faintly, and plain otherwise.
func (s *chatSession) dim(text string) string {
	if !s.io.outTerminal {
		return text
	}
	return "\x1b[2m" + text + "\x1b[0m"
}

func ptrTo[T any](v T) *T { return &v }
