package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
)

// Tools in the terminal (#1593): see Toskar's tools, add your own MCP tool
// source from a command or a web address, try a tool, and take a source
// away again. The Tools page in the apps does the same.

const toolsUsage = `usage: toskarctl tools [list] [--output json]
       toskarctl tools show <tool> [--output json]
       toskarctl tools add [--name name] [--env KEY=VALUE]... [--header KEY=VALUE]... <command [args...] | web address>
       toskarctl tools test <tool> ['{"argument": "value"}']
       toskarctl tools remove <source>`

// toolInfo is what toskarctl shows of one tool from GET /tools.
type toolInfo struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Summary     string         `json:"summary,omitempty"`
	Source      string         `json:"source"`
	Risk        string         `json:"risk"`
	Health      string         `json:"health"`
	Enabled     bool           `json:"enabled"`
	Profiles    []string       `json:"profiles"`
	InputSchema map[string]any `json:"input_schema"`
}

// toolSource is a tool source from /mcp/servers.
type toolSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Where   string `json:"where"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
	Missing string `json:"missing,omitempty"`
	Tools   []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Risk   string `json:"risk"`
		Policy string `json:"policy"`
	} `json:"tools"`
}

func toolsCommand(args []string, c daemonClient, out io.Writer) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	var err error
	switch sub {
	case "list":
		err = toolsList(args, c, out)
	case "show":
		err = toolsShow(args, c, out)
	case "add":
		err = toolsAdd(args, c, out)
	case "test":
		err = toolsTest(args, c, out)
	case "remove":
		err = toolsRemove(args, c, out)
	default:
		return &exitError{code: 2, msg: "toskarctl tools has no command " + sub + "\n" + toolsUsage}
	}
	if err != nil {
		if _, ok := err.(*exitError); ok {
			return err
		}
		return &exitError{code: 1, msg: err.Error()}
	}
	return nil
}

func toolsList(args []string, c daemonClient, out io.Writer) error {
	fs := flag.NewFlagSet("tools list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	output := outputFlag(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil || len(positional) > 0 {
		return &exitError{code: 2, msg: toolsUsage}
	}
	if err := checkOutput(*output); err != nil {
		return err
	}
	var list []toolInfo
	if err := c.request(http.MethodGet, "/tools", nil, &list); err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	if *output == "json" {
		return writeJSON(out, list)
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tRISK\tSTATE\tFROM")
	for _, t := range list {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", t.ID, t.Risk, t.Health, toolFrom(t.Source))
	}
	return tw.Flush()
}

// toolFrom is a tool's source for people: built in, or the tool source's id.
func toolFrom(source string) string {
	if source == "" || source == "builtin" {
		return "built in"
	}
	if _, rest, ok := strings.Cut(source, ":"); ok {
		return rest
	}
	return source
}

func toolsShow(args []string, c daemonClient, out io.Writer) error {
	fs := flag.NewFlagSet("tools show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	output := outputFlag(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil || len(positional) != 1 {
		return &exitError{code: 2, msg: toolsUsage}
	}
	if err := checkOutput(*output); err != nil {
		return err
	}
	var list []toolInfo
	if err := c.request(http.MethodGet, "/tools", nil, &list); err != nil {
		return err
	}
	for _, t := range list {
		if t.ID != positional[0] {
			continue
		}
		if *output == "json" {
			return writeJSON(out, t)
		}
		fmt.Fprintf(out, "%s: %s\n", t.ID, t.Name)
		about := t.Summary
		if about == "" {
			about = t.Description
		}
		if about != "" {
			fmt.Fprintf(out, "%s\n", about)
		}
		fmt.Fprintf(out, "\nFrom: %s\nRisk: %s\nState: %s\n", toolFrom(t.Source), t.Risk, t.Health)
		if len(t.Profiles) > 0 {
			fmt.Fprintf(out, "Profiles: %s\n", strings.Join(t.Profiles, ", "))
		}
		if args := toolArgs(t.InputSchema); len(args) > 0 {
			fmt.Fprintf(out, "\nArguments:\n")
			for _, a := range args {
				fmt.Fprintf(out, "  %s\n", a)
			}
		}
		return nil
	}
	return &exitError{code: 1, msg: fmt.Sprintf("Toskar has no tool %s. See them all with toskarctl tools", positional[0])}
}

// toolArgs is one line per argument of a JSON Schema: its name, type, and
// whether it is needed.
func toolArgs(schema map[string]any) []string {
	props, _ := schema["properties"].(map[string]any)
	needed := map[string]bool{}
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			if s, ok := r.(string); ok {
				needed[s] = true
			}
		}
	}
	var names []string
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	var lines []string
	for _, name := range names {
		p, _ := props[name].(map[string]any)
		line := name
		if typ, ok := p["type"].(string); ok {
			line += " (" + typ + ")"
		}
		if needed[name] {
			line += ", needed"
		}
		if d, ok := p["description"].(string); ok && d != "" {
			line += ": " + d
		}
		lines = append(lines, line)
	}
	return lines
}

// keyValues is a repeatable KEY=VALUE flag.
type keyValues map[string]string

func (kv keyValues) String() string { return "" }

func (kv keyValues) Set(s string) error {
	k, v, ok := strings.Cut(s, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("%q isn't KEY=VALUE", s)
	}
	kv[strings.TrimSpace(k)] = v
	return nil
}

func toolsAdd(args []string, c daemonClient, out io.Writer) error {
	fs := flag.NewFlagSet("tools add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	name := fs.String("name", "", "")
	env, headers := keyValues{}, keyValues{}
	fs.Var(env, "env", "")
	fs.Var(headers, "header", "")
	// Flags come first: whatever follows the command is its own.
	if err := fs.Parse(args); err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + toolsUsage}
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return &exitError{code: 2, msg: "give the command that starts your tool, or its web address\n" + toolsUsage}
	}
	spec := map[string]any{}
	if u, err := url.Parse(rest[0]); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		if len(rest) > 1 {
			return &exitError{code: 2, msg: "a web address takes nothing after it\n" + toolsUsage}
		}
		if len(env) > 0 {
			return &exitError{code: 2, msg: "--env is for a command; a web address takes --header\n" + toolsUsage}
		}
		spec["url"] = rest[0]
		spec["headers"] = map[string]string(headers)
	} else {
		if len(headers) > 0 {
			return &exitError{code: 2, msg: "--header is for a web address; a command takes --env\n" + toolsUsage}
		}
		spec["command"] = rest[0]
		spec["args"] = rest[1:]
		spec["env"] = map[string]string(env)
	}
	if *name == "" {
		*name = sourceName(rest)
	}
	spec["name"] = *name
	var added struct {
		Server    toolSource `json:"server"`
		SignInURL string     `json:"sign_in_url"`
	}
	if err := c.request(http.MethodPost, "/mcp/servers", map[string]any{"spec": spec}, &added); err != nil {
		return err
	}
	s := added.Server
	if added.SignInURL != "" {
		fmt.Fprintf(out, "Added %s (%s). It needs you to sign in: open %s\n", s.Name, s.ID, added.SignInURL)
		return nil
	}
	fmt.Fprintf(out, "Added %s (%s) with %s.\n", s.Name, s.ID, plural(len(s.Tools), "tool", "tools"))
	if len(s.Tools) == 0 {
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\nID\tRISK\tTOSKAR")
	for _, t := range s.Tools {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", t.ID, t.Risk, policyWords(t.Policy))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nTry one with toskarctl tools test %s, and offer them in a profile on the Tools page.\n", s.Tools[0].ID)
	return nil
}

func policyWords(p string) string {
	if p == "allow" {
		return "uses it without asking"
	}
	return "asks you first"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// sourceName is a name for a tool source from how it starts: the web
// address's host, the script an interpreter runs, or the program.
func sourceName(rest []string) string {
	if u, err := url.Parse(rest[0]); err == nil && u.Host != "" {
		host := strings.TrimPrefix(u.Hostname(), "www.")
		host = strings.TrimPrefix(host, "mcp.")
		if i := strings.Index(host, "."); i > 0 {
			host = host[:i]
		}
		return host
	}
	prog := baseName(rest[0])
	switch prog {
	case "python", "python3", "node", "deno", "bun", "uv", "uvx", "npx", "pnpm", "go", "ruby", "php":
		for _, a := range rest[1:] {
			if a == "run" || a == "-y" || strings.HasPrefix(a, "-") {
				continue
			}
			return baseName(a)
		}
	}
	return prog
}

func baseName(p string) string {
	b := filepath.Base(strings.ReplaceAll(p, "\\", "/"))
	if i := strings.Index(b, "@"); i > 0 {
		b = b[:i]
	}
	return strings.TrimSuffix(b, filepath.Ext(b))
}

func toolsTest(args []string, c daemonClient, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return &exitError{code: 2, msg: toolsUsage}
	}
	input := map[string]any{}
	if len(args) == 2 {
		if err := json.Unmarshal([]byte(args[1]), &input); err != nil {
			return &exitError{code: 2, msg: "the arguments should be a JSON object, such as '{\"query\": \"weather\"}'"}
		}
	}
	var result map[string]any
	if err := c.request(http.MethodPost, "/tools/"+url.PathEscape(args[0])+"/test", map[string]any{"args": input}, &result); err != nil {
		if err.Error() == "unknown tool" {
			return &exitError{code: 1, msg: fmt.Sprintf("Toskar has no tool %s. See them all with toskarctl tools", args[0])}
		}
		return err
	}
	return writeJSON(out, result)
}

func toolsRemove(args []string, c daemonClient, out io.Writer) error {
	if len(args) != 1 {
		return &exitError{code: 2, msg: toolsUsage}
	}
	var sources []toolSource
	if err := c.request(http.MethodGet, "/mcp/servers", nil, &sources); err != nil {
		return err
	}
	for _, s := range sources {
		if s.ID == args[0] || strings.EqualFold(s.Name, args[0]) {
			if err := c.request(http.MethodDelete, "/mcp/servers/"+url.PathEscape(s.ID), nil, nil); err != nil {
				return err
			}
			fmt.Fprintf(out, "Removed %s and its %s.\n", s.Name, plural(len(s.Tools), "tool", "tools"))
			return nil
		}
	}
	return &exitError{code: 1, msg: fmt.Sprintf("You have no tool source %s. toskarctl tools shows where each tool is from", args[0])}
}
