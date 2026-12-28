package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/language"
)

// bundleLanguages is where a manifest keeps its translations: a file for each
// language, holding only what differs from manifest.json.
type bundleLanguages struct {
	Resources string `json:"resources"`
	Default   string `json:"default_locale"`
}

const (
	localePlace      = "${locale}"
	defaultResources = "mcpb-resources/" + localePlace + ".json"
)

// in is the manifest as someone who reads lang sees it. Only words change,
// and not the name, which is what the plugin is called everywhere: what it
// asks for, and how it starts, are always manifest.json's own. A language it
// has no file for, or a file that isn't right, leaves its words as they are.
func (b *bundleManifest) in(files fs.FS, lang string) *bundleManifest {
	raw := b.translation(files, lang)
	if raw == nil {
		return b
	}
	var words struct {
		Description string                                         `json:"description"`
		Tools       []BundleTool                                   `json:"tools"`
		UserConfig  map[string]struct{ Title, Description string } `json:"user_config"`
	}
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), &words) != nil {
		return b
	}
	or := func(translated, own string) string {
		if strings.TrimSpace(translated) == "" {
			return own
		}
		return translated
	}
	out := *b
	out.Description = or(words.Description, b.Description)
	out.Tools, out.UserConfig = slices.Clone(b.Tools), slices.Clone(b.UserConfig)
	for i, t := range out.Tools {
		if j := slices.IndexFunc(words.Tools, func(w BundleTool) bool { return w.Name == t.Name }); j >= 0 {
			out.Tools[i].Description = or(words.Tools[j].Description, t.Description)
		}
	}
	for i, s := range out.UserConfig {
		w := words.UserConfig[s.key]
		out.UserConfig[i].Title, out.UserConfig[i].Description = or(w.Title, s.Title), or(w.Description, s.Description)
	}
	return &out
}

// translation is the file nearest to lang, such as es-MX.json for es-UY, or
// nil when the manifest's own language is as near.
func (b *bundleManifest) translation(files fs.FS, lang string) []byte {
	want, err := language.Parse(lang)
	if err != nil {
		return nil
	}
	resources, own := b.Localization.Resources, language.AmericanEnglish
	if resources == "" {
		resources = defaultResources
	}
	if tag, err := language.Parse(b.Localization.Default); err == nil {
		own = tag
	}
	before, after, ok := strings.Cut(path.Clean(resources), localePlace)
	if !ok || strings.Contains(after, "/") {
		return nil
	}
	dir, start := path.Split(before)
	entries, _ := fs.ReadDir(files, path.Clean(dir+"."))
	tags, names := []language.Tag{own}, []string{""}
	for _, e := range entries {
		locale, ok := strings.CutPrefix(e.Name(), start)
		if !ok || e.IsDir() {
			continue
		}
		if locale, ok = strings.CutSuffix(locale, after); !ok {
			continue
		}
		if tag, err := language.Parse(locale); err == nil {
			tags, names = append(tags, tag), append(names, dir+e.Name())
		}
	}
	_, i, sure := language.NewMatcher(tags).Match(want)
	if i == 0 || sure < language.High {
		// Such as Traditional Chinese for someone who reads Simplified.
		return nil
	}
	f, err := files.Open(names[i])
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil || len(raw) > maxManifest {
		return nil
	}
	return raw
}
