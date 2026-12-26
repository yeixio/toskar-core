package app

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/chatimport"
	"github.com/yeixio/toskar-core/internal/projects"
	"github.com/yeixio/toskar-core/internal/store/repositories"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// readChatExport reads another assistant's export (#1359), newest chat
// first.
func readChatExport(r io.ReaderAt, size int64) (chatimport.Export, error) {
	ex, err := chatimport.Read(r, size)
	if err != nil {
		return chatimport.Export{}, contracts.Errorf("IMPORT_UNKNOWN_FORMAT", map[string]any{"detail": err.Error()}, "%s", err.Error())
	}
	chatimport.Newest(ex.Chats)
	return ex, nil
}

// previewChatImport says what an export holds, saving nothing.
func (a *App) previewChatImport(_ context.Context, r io.ReaderAt, size int64) (contracts.ChatImportPreview, error) {
	ex, err := readChatExport(r, size)
	if err != nil {
		return contracts.ChatImportPreview{}, err
	}
	out := contracts.ChatImportPreview{Source: ex.Source, Chats: []contracts.ChatImportItem{}}
	names, order := exportProjects(ex)
	counts := map[string]int{}
	for i, c := range ex.Chats {
		out.Chats = append(out.Chats, contracts.ChatImportItem{Index: i, Title: c.Title, Messages: len(c.Messages), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Project: names[c.Group]})
		out.Messages += len(c.Messages)
		if c.Group != "" {
			counts[names[c.Group]]++
		}
	}
	for _, name := range order {
		out.Projects = append(out.Projects, contracts.ChatImportProject{Name: name, Chats: counts[name]})
	}
	return out, nil
}

// exportProjects names an export's projects: Claude's by their own names,
// and ChatGPT's, which its export leaves unnamed, as ChatGPT project 1, 2…
// newest first. names maps a chat's Group to its project's name.
func exportProjects(ex chatimport.Export) (names map[string]string, order []string) {
	names = map[string]string{}
	for _, p := range ex.Projects {
		order = append(order, p.Name)
	}
	for _, c := range ex.Chats {
		if c.Group == "" || names[c.Group] != "" {
			continue
		}
		names[c.Group] = fmt.Sprintf("ChatGPT project %d", len(names)+1)
		order = append(order, names[c.Group])
	}
	return names, order
}

// importChats saves an export's chats for the request's person: those at
// indices (as the preview numbered them), or all of them when indices is
// empty, in projectID when one is given. With makeProjects, the export's
// projects become the person's projects (#1578), one with the same name
// reused, and chats the export puts in a project go in it unless projectID
// names another.
func (a *App) importChats(ctx context.Context, r io.ReaderAt, size int64, indices []int, projectID string, makeProjects bool) (contracts.ChatImportResult, error) {
	ex, err := readChatExport(r, size)
	if err != nil {
		return contracts.ChatImportResult{}, err
	}
	out := contracts.ChatImportResult{Source: ex.Source}
	groupProject := map[string]string{}
	if makeProjects && a.Projects != nil {
		made, err := a.importProjects(ctx, ex, indices)
		if err != nil {
			return out, err
		}
		groupProject, out.Projects = made.groups, made.created
	}
	for i, c := range ex.Chats {
		if len(indices) > 0 && !slices.Contains(indices, i) {
			continue
		}
		msgs := make([]repositories.ImportedMessage, 0, len(c.Messages))
		for _, m := range c.Messages {
			msgs = append(msgs, repositories.ImportedMessage{Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt})
		}
		into := projectID
		if into == "" {
			into = groupProject[c.Group]
		}
		if _, err := a.Conversations.ImportChat(ctx, ex.Source, c.Title, into, c.CreatedAt, c.UpdatedAt, msgs); err != nil {
			return out, err
		}
		out.Imported++
		out.Messages += len(msgs)
	}
	if a.Logger != nil {
		a.Logger.InfoContext(ctx, "chats imported", "source", ex.Source, "chats", out.Imported, "messages", out.Messages)
	}
	return out, nil
}

type madeProjects struct {
	groups  map[string]string
	created int
}

// importProjects makes the export's projects the person's: Claude's with
// their instructions, and ChatGPT's for the chats being imported. A
// project the person already has by that name is used as it is.
func (a *App) importProjects(ctx context.Context, ex chatimport.Export, indices []int) (madeProjects, error) {
	out := madeProjects{groups: map[string]string{}}
	have, err := a.Projects.List(ctx)
	if err != nil {
		return out, err
	}
	byName := map[string]string{}
	for _, p := range have {
		if p.Access != "" {
			continue // someone else's, shared with them
		}
		byName[strings.ToLower(p.Name)] = p.ID
	}
	ensure := func(name, instructions string) (string, error) {
		if id := byName[strings.ToLower(name)]; id != "" {
			return id, nil
		}
		f := projects.Fields{Name: &name}
		if instructions != "" {
			f.Instructions = &instructions
		}
		p, err := a.Projects.Create(ctx, f)
		if err != nil {
			return "", err
		}
		byName[strings.ToLower(name)] = p.ID
		out.created++
		return p.ID, nil
	}
	for _, p := range ex.Projects {
		instructions := p.Instructions
		if p.Description != "" {
			instructions = strings.TrimSpace(p.Description + "\n\n" + instructions)
		}
		if _, err := ensure(p.Name, instructions); err != nil {
			return out, err
		}
	}
	names, _ := exportProjects(ex)
	for i, c := range ex.Chats {
		if c.Group == "" || (len(indices) > 0 && !slices.Contains(indices, i)) || out.groups[c.Group] != "" {
			continue
		}
		id, err := ensure(names[c.Group], "")
		if err != nil {
			return out, err
		}
		out.groups[c.Group] = id
	}
	return out, nil
}

// chatImports is how many of the person's chats were imported.
func (a *App) chatImports(ctx context.Context) (contracts.ChatImports, error) {
	n, err := a.Conversations.ImportedCount(ctx)
	return contracts.ChatImports{Imported: n}, err
}

// removeImportedChats deletes the person's imported chats, from source or
// from anywhere.
func (a *App) removeImportedChats(ctx context.Context, source string) (contracts.ChatImports, error) {
	n, err := a.Conversations.DeleteImported(ctx, source)
	return contracts.ChatImports{Removed: n}, err
}
