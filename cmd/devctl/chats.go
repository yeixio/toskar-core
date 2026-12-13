package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Your chats in the terminal (#1585): toskarctl chats lists them, search
// finds the words in what was said, and export writes one as Markdown or
// JSON, the same as History's chat menu.

const chatsUsage = `usage: toskarctl chats [list] [--output json]
       toskarctl chats search <words> [--output json]
       toskarctl chats export <id|title> [--format markdown|json] [--out file]
  Lists your chats, finds words in what was said, or writes one chat out
  as Markdown (the default) or JSON, to standard output or --out.`

func chatsCommand(args []string, c daemonClient, out io.Writer) error {
	fs := flag.NewFlagSet("chats", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	output := outputFlag(fs)
	format := fs.String("format", "markdown", "")
	file := fs.String("out", "", "")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + chatsUsage}
	}
	if err := checkOutput(*output); err != nil {
		return err
	}
	action := "list"
	if len(positional) > 0 {
		action, positional = positional[0], positional[1:]
	}
	switch action {
	case "list":
		if len(positional) > 0 {
			return &exitError{code: 2, msg: chatsUsage}
		}
		var list []contracts.Conversation
		if err := c.request(http.MethodGet, "/conversations", nil, &list); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		if *output == "json" {
			return writeJSON(out, list)
		}
		if len(list) == 0 {
			fmt.Fprintln(out, "You have no chats yet. toskarctl chat starts one.")
			return nil
		}
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tUPDATED\tTITLE")
		for _, chat := range list {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", chat.ID, chat.UpdatedAt.Local().Format("2006-01-02"), chatTitle(chat))
		}
		return tw.Flush()
	case "search":
		words := strings.TrimSpace(strings.Join(positional, " "))
		if words == "" {
			return &exitError{code: 2, msg: chatsUsage}
		}
		var found []contracts.ChatMatch
		if err := c.request(http.MethodGet, "/conversations/search?q="+url.QueryEscape(words), nil, &found); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		if *output == "json" {
			return writeJSON(out, found)
		}
		if len(found) == 0 {
			fmt.Fprintf(out, "No chat says %q.\n", words)
			return nil
		}
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tTITLE\tSAID")
		for _, m := range found {
			title := m.Title
			if title == "" {
				title = "Untitled"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", m.ConversationID, title, strings.Join(strings.Fields(m.Snippet), " "))
		}
		return tw.Flush()
	case "export":
		if len(positional) == 0 || (*format != "markdown" && *format != "json") {
			return &exitError{code: 2, msg: chatsUsage}
		}
		var list []contracts.Conversation
		if err := c.request(http.MethodGet, "/conversations", nil, &list); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		chat, err := findChat(list, strings.Join(positional, " "))
		if err != nil {
			return err
		}
		var messages []contracts.Message
		if err := c.request(http.MethodGet, "/conversations/"+url.PathEscape(chat.ID)+"/messages", nil, &messages); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		var text string
		if *format == "json" {
			raw, err := json.MarshalIndent(map[string]any{"conversation": chat, "messages": messages}, "", "  ")
			if err != nil {
				return err
			}
			text = string(raw) + "\n"
		} else {
			text = chatMarkdown(chat, messages)
		}
		if *file == "" {
			_, err := io.WriteString(out, text)
			return err
		}
		if err := os.WriteFile(*file, []byte(text), 0o600); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		fmt.Fprintf(out, "Wrote %q to %s.\n", chatTitle(chat), *file)
		return nil
	}
	return &exitError{code: 2, msg: chatsUsage}
}

// findChat is the chat with this id, or the one titled so (any case).
func findChat(list []contracts.Conversation, ref string) (contracts.Conversation, error) {
	for _, chat := range list {
		if chat.ID == ref {
			return chat, nil
		}
	}
	var named []contracts.Conversation
	for _, chat := range list {
		if strings.EqualFold(strings.TrimSpace(chat.Title), strings.TrimSpace(ref)) {
			named = append(named, chat)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return contracts.Conversation{}, &exitError{code: 1, msg: fmt.Sprintf("You have no chat %q. toskarctl chats lists yours.", ref)}
	}
	ids := make([]string, len(named))
	for i, chat := range named {
		ids[i] = chat.ID
	}
	return contracts.Conversation{}, &exitError{code: 1, msg: fmt.Sprintf("%d chats are called %q; use its id: %s", len(named), ref, strings.Join(ids, ", "))}
}

func chatTitle(chat contracts.Conversation) string {
	if chat.Title == "" {
		return "Untitled"
	}
	return chat.Title
}

// chatMarkdown is the chat as History's Export as Markdown writes it.
func chatMarkdown(chat contracts.Conversation, messages []contracts.Message) string {
	title := chat.Title
	if title == "" {
		title = "Chat"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n_%s_\n\n", title, chat.CreatedAt.UTC().Format("2006-01-02"))
	for _, m := range messages {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		who := "Toskar"
		if m.Role == "user" {
			who = "You"
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", who, strings.TrimSpace(m.Content))
		if m.Meta != nil && len(m.Meta.Sources) > 0 {
			for i, s := range m.Meta.Sources {
				if s.URL != "" {
					title := s.Title
					if title == "" {
						title = s.URL
					}
					fmt.Fprintf(&b, "%d. [%s](%s)\n", i+1, title, s.URL)
				} else {
					fmt.Fprintf(&b, "%d. %s\n", i+1, s.Title)
				}
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}
