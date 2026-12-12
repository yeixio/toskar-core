package app

import (
	"context"
	"io"
	"slices"

	"github.com/yeixio/toskar-core/internal/chatimport"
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
	for i, c := range ex.Chats {
		out.Chats = append(out.Chats, contracts.ChatImportItem{Index: i, Title: c.Title, Messages: len(c.Messages), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
		out.Messages += len(c.Messages)
	}
	return out, nil
}

// importChats saves an export's chats for the request's person: those at
// indices (as the preview numbered them), or all of them when indices is
// empty, in projectID when one is given.
func (a *App) importChats(ctx context.Context, r io.ReaderAt, size int64, indices []int, projectID string) (contracts.ChatImportResult, error) {
	ex, err := readChatExport(r, size)
	if err != nil {
		return contracts.ChatImportResult{}, err
	}
	out := contracts.ChatImportResult{Source: ex.Source}
	for i, c := range ex.Chats {
		if len(indices) > 0 && !slices.Contains(indices, i) {
			continue
		}
		msgs := make([]repositories.ImportedMessage, 0, len(c.Messages))
		for _, m := range c.Messages {
			msgs = append(msgs, repositories.ImportedMessage{Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt})
		}
		if _, err := a.Conversations.ImportChat(ctx, ex.Source, c.Title, projectID, c.CreatedAt, c.UpdatedAt, msgs); err != nil {
			return out, err
		}
		out.Imported++
		out.Messages += len(msgs)
	}
	if a.Logger != nil {
		a.Logger.Info("chats imported", "source", ex.Source, "chats", out.Imported, "messages", out.Messages)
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
