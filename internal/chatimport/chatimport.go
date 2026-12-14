// Package chatimport reads chats exported from other assistants (#1359):
// ChatGPT's export (a zip with conversations.json), Claude's export (a zip or
// its conversations.json), and Open WebUI's chat export (JSON). Everything is
// read on this computer.
package chatimport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"
)

// Sources an export can come from.
const (
	SourceChatGPT   = "chatgpt"
	SourceClaude    = "claude"
	SourceOpenWebUI = "openwebui"
)

// ErrUnknownFormat is a file that isn't an export this reads.
var ErrUnknownFormat = errors.New("this isn't a ChatGPT, Claude, or Open WebUI chat export")

// Chat is one chat from an export.
type Chat struct {
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
	Messages  []Message
	// Group is the ChatGPT project the chat was in (its gizmo id, g-p-…),
	// or "". ChatGPT's export doesn't name its projects (#1578).
	Group string
}

// Project is a project an export describes: Claude's projects.json names
// its projects and their instructions, but not which chats were in them.
type Project struct {
	Name         string
	Description  string
	Instructions string
}

// Message is one turn: role is user or assistant.
type Message struct {
	Role      string
	Content   string
	CreatedAt time.Time
}

// Export is what a file held.
type Export struct {
	Source   string
	Chats    []Chat
	Projects []Project
}

// maxJSON is the most conversations.json this reads: an export of years of
// chats is tens of megabytes, its pictures aside.
const maxJSON = 512 << 20

// Read reads an export: a zip, or the JSON inside one.
func Read(r io.ReaderAt, size int64) (Export, error) {
	head := make([]byte, 4)
	if _, err := r.ReadAt(head, 0); err != nil && size >= 4 {
		return Export{}, err
	}
	if bytes.Equal(head, []byte("PK\x03\x04")) {
		zr, err := zip.NewReader(r, size)
		if err != nil {
			return Export{}, err
		}
		var conversations, projects *zip.File
		for _, f := range zr.File {
			switch f.Name[strings.LastIndex(f.Name, "/")+1:] {
			case "conversations.json":
				conversations = f
			case "projects.json":
				projects = f
			}
		}
		if conversations == nil {
			return Export{}, fmt.Errorf("%w: the zip has no conversations.json", ErrUnknownFormat)
		}
		b, err := readZipFile(conversations)
		if err != nil {
			return Export{}, err
		}
		ex, err := Parse(b)
		if err != nil || projects == nil || ex.Source != SourceClaude {
			return ex, err
		}
		if b, err := readZipFile(projects); err == nil {
			ex.Projects = claudeProjects(b)
		}
		return ex, nil
	}
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(r, 0, size), maxJSON))
	if err != nil {
		return Export{}, err
	}
	return Parse(b)
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxJSON))
}

// claudeProjects reads Claude's projects.json, leaving out the starter
// project every account has. One that doesn't read gives none.
func claudeProjects(b []byte) []Project {
	var items []struct {
		Name           string `json:"name"`
		Description    string `json:"description"`
		PromptTemplate string `json:"prompt_template"`
		Starter        bool   `json:"is_starter_project"`
	}
	if json.Unmarshal(b, &items) != nil {
		return nil
	}
	var out []Project
	for _, p := range items {
		if p.Starter || strings.TrimSpace(p.Name) == "" {
			continue
		}
		out = append(out, Project{Name: strings.TrimSpace(p.Name), Description: strings.TrimSpace(p.Description), Instructions: strings.TrimSpace(p.PromptTemplate)})
	}
	return out
}

// Parse reads an export's JSON, whichever assistant it's from.
func Parse(b []byte) (Export, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return Export{}, ErrUnknownFormat
	}
	if len(items) == 0 {
		return Export{Chats: []Chat{}}, nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(items[0], &probe); err != nil {
		return Export{}, ErrUnknownFormat
	}
	switch {
	case probe["mapping"] != nil:
		return parseEach(items, SourceChatGPT, chatGPT)
	case probe["chat_messages"] != nil:
		return parseEach(items, SourceClaude, claude)
	case probe["chat"] != nil:
		return parseEach(items, SourceOpenWebUI, openWebUI)
	}
	return Export{}, ErrUnknownFormat
}

func parseEach(items []json.RawMessage, source string, one func(json.RawMessage) (Chat, error)) (Export, error) {
	out := Export{Source: source, Chats: []Chat{}}
	for _, raw := range items {
		c, err := one(raw)
		if err != nil {
			return Export{}, err
		}
		if len(c.Messages) == 0 {
			continue
		}
		if c.Title == "" {
			c.Title = firstLine(c.Messages[0].Content)
		}
		if c.CreatedAt.IsZero() {
			c.CreatedAt = c.Messages[0].CreatedAt
		}
		if c.UpdatedAt.IsZero() {
			c.UpdatedAt = c.Messages[len(c.Messages)-1].CreatedAt
		}
		out.Chats = append(out.Chats, c)
	}
	return out, nil
}

// unix is a time in seconds, as ChatGPT and Open WebUI write it; Open
// WebUI's messages are in seconds too, its chats sometimes in nanoseconds.
func unix(v float64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	for v > 1e11 {
		v /= 1000
	}
	sec, frac := math.Modf(v)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

func chatGPT(raw json.RawMessage) (Chat, error) {
	var c struct {
		Title       string  `json:"title"`
		CreateTime  float64 `json:"create_time"`
		UpdateTime  float64 `json:"update_time"`
		CurrentNode string  `json:"current_node"`
		GizmoID     string  `json:"gizmo_id"`
		Mapping     map[string]struct {
			Parent  string `json:"parent"`
			Message *struct {
				Author     struct{ Role string } `json:"author"`
				CreateTime float64               `json:"create_time"`
				Content    struct {
					ContentType string `json:"content_type"`
					Parts       []any  `json:"parts"`
				} `json:"content"`
				Metadata struct {
					IsVisuallyHidden bool `json:"is_visually_hidden_from_conversation"`
				} `json:"metadata"`
			} `json:"message"`
		} `json:"mapping"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return Chat{}, fmt.Errorf("read a chat from ChatGPT: %w", err)
	}
	// The chat as it was last shown: from the current node back to the root.
	var path []string
	for id, seen := c.CurrentNode, map[string]bool{}; id != "" && !seen[id]; id = c.Mapping[id].Parent {
		seen[id] = true
		path = append(path, id)
	}
	chat := Chat{Title: c.Title, CreatedAt: unix(c.CreateTime), UpdatedAt: unix(c.UpdateTime)}
	if strings.HasPrefix(c.GizmoID, "g-p-") {
		chat.Group = c.GizmoID
	}
	for i := len(path) - 1; i >= 0; i-- {
		m := c.Mapping[path[i]].Message
		if m == nil || m.Metadata.IsVisuallyHidden || (m.Author.Role != "user" && m.Author.Role != "assistant") {
			continue
		}
		if m.Content.ContentType != "" && m.Content.ContentType != "text" && m.Content.ContentType != "multimodal_text" {
			continue
		}
		var parts []string
		for _, p := range m.Content.Parts {
			if s, ok := p.(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			continue
		}
		chat.Messages = append(chat.Messages, Message{Role: m.Author.Role, Content: strings.Join(parts, "\n\n"), CreatedAt: unix(m.CreateTime)})
	}
	return chat, nil
}

func claude(raw json.RawMessage) (Chat, error) {
	var c struct {
		Name      string    `json:"name"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Messages  []struct {
			Sender    string    `json:"sender"`
			Text      string    `json:"text"`
			CreatedAt time.Time `json:"created_at"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"chat_messages"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return Chat{}, fmt.Errorf("read a chat from Claude: %w", err)
	}
	chat := Chat{Title: c.Name, CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC()}
	for _, m := range c.Messages {
		role := map[string]string{"human": "user", "assistant": "assistant"}[m.Sender]
		text := m.Text
		if strings.TrimSpace(text) == "" {
			var parts []string
			for _, p := range m.Content {
				if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
					parts = append(parts, p.Text)
				}
			}
			text = strings.Join(parts, "\n\n")
		}
		if role == "" || strings.TrimSpace(text) == "" {
			continue
		}
		chat.Messages = append(chat.Messages, Message{Role: role, Content: text, CreatedAt: m.CreatedAt.UTC()})
	}
	return chat, nil
}

func openWebUI(raw json.RawMessage) (Chat, error) {
	var c struct {
		Title     string  `json:"title"`
		CreatedAt float64 `json:"created_at"`
		UpdatedAt float64 `json:"updated_at"`
		Chat      struct {
			Title    string `json:"title"`
			Messages []struct {
				Role      string  `json:"role"`
				Content   any     `json:"content"`
				Timestamp float64 `json:"timestamp"`
			} `json:"messages"`
		} `json:"chat"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return Chat{}, fmt.Errorf("read a chat from Open WebUI: %w", err)
	}
	chat := Chat{Title: cmpOr(c.Title, c.Chat.Title), CreatedAt: unix(c.CreatedAt), UpdatedAt: unix(c.UpdatedAt)}
	for _, m := range c.Chat.Messages {
		text, _ := m.Content.(string)
		if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(text) == "" {
			continue
		}
		chat.Messages = append(chat.Messages, Message{Role: m.Role, Content: text, CreatedAt: unix(m.Timestamp)})
	}
	return chat, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// firstLine names a chat that has no title by how it starts.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	if s == "" {
		return "Imported chat"
	}
	return s
}

// Newest puts the newest chats first, as the chat list does.
func Newest(chats []Chat) {
	sort.SliceStable(chats, func(i, j int) bool { return chats[i].UpdatedAt.After(chats[j].UpdatedAt) })
}
