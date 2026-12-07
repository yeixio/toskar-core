package app

import (
	"context"
	"errors"
	"strings"

	"github.com/yeixio/toskar-core/internal/huginn"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/turnopts"
)

// translateNotice writes a model-written notice in lang for a destination
// the household shares, such as email or ntfy (#1470), with the main model
// on Auto and nothing else: no memories, knowledge or tools.
func (a *App) translateNotice(ctx context.Context, text, lang string) (string, error) {
	name := locale.LanguageName(lang, "en")
	if name == "" {
		name = lang
	}
	ctx = turnopts.With(ctx, &turnopts.Options{
		System:   "Translate the user's message into " + name + ". Keep its meaning, tone, names, numbers and links. Answer with the translation alone, with no notes.",
		Language: lang,
		Tools:    []string{},
	})
	stream, err := a.RunChat(ctx, "", "", text, false, huginn.AutoModelID, "")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for chunk := range stream {
		if chunk.Error != "" {
			return "", errors.New(chunk.Error)
		}
		b.WriteString(chunk.Content)
	}
	return strings.TrimSpace(b.String()), nil
}
