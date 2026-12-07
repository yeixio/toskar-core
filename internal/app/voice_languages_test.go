package app

import (
	"reflect"
	"testing"
)

// The household's languages, for voice to choose among (#1494).
func TestHearableLanguages(t *testing.T) {
	for list, want := range map[string][]string{
		"en,es":       {"en", "es"},
		" EN , es,en": {"en", "es"},
		"en":          nil,
		"en,xx":       nil,
		"":            nil,
		"de,fr,it":    {"de", "fr", "it"},
	} {
		if got := hearableLanguages(list); !reflect.DeepEqual(got, want) {
			t.Errorf("hearableLanguages(%q) = %v, want %v", list, got, want)
		}
	}
}
