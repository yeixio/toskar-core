// Package toskar holds files the whole module shares.
package toskar

import "embed"

// Catalog is the shared translation catalog (i18n/README.md):
// i18n/languages.json, i18n/locales/<language>/<namespace>.json, the words
// automation requests are read with, i18n/requests/<language>.json, the
// words of memory commands, i18n/memory/<language>.json, and the words that
// offer chat a lookup of what Toskar keeps, i18n/lookups/<language>.json, and
// the words that change a shared list, i18n/lists/<language>.json. Core
// reads it to write text that leaves the app in the App language, such as
// email and push notifications; internal/locale looks text up in it.
//
//go:embed i18n/languages.json i18n/locales i18n/requests i18n/memory i18n/lookups i18n/lists
var Catalog embed.FS
