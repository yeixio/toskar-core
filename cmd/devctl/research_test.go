package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	toskar "github.com/yeixio/toskar-sdks/go"
)

// research asks with the Research effort, prints the report as it comes,
// and writes it to --out (#1583).
func TestResearchCommand(t *testing.T) {
	sent := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/chat" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, part := range []string{"## Ferries\\n\\n", "Two a day [1].\\n\\n1. https://example.com"} {
			fmt.Fprintf(w, "event: token\ndata: {\"content\":\"%s\"}\n\n", part)
		}
		fmt.Fprint(w, "event: done\ndata: {}\n\n")
	}))
	t.Cleanup(srv.Close)
	client := func(timeout time.Duration) (*toskar.Client, error) {
		return toskar.New(toskar.WithURL(srv.URL), toskar.WithTimeout(timeout))
	}
	file := filepath.Join(t.TempDir(), "report.md")
	var out, status bytes.Buffer
	if err := researchCommand([]string{"--out", file, "How", "often", "do", "ferries", "run?"}, researchIO{out: &out, status: &status}, client); err != nil {
		t.Fatal(err)
	}
	if sent["effort"] != "research" || sent["message"] != "How often do ferries run?" {
		t.Errorf("sent %v", sent)
	}
	if !strings.Contains(out.String(), "Two a day [1].") || !strings.Contains(status.String(), "Saved the report to "+file) {
		t.Errorf("out %q status %q", out.String(), status.String())
	}
	if raw, _ := os.ReadFile(file); string(raw) != "## Ferries\n\nTwo a day [1].\n\n1. https://example.com\n" {
		t.Errorf("file %q", raw)
	}
	if err := researchCommand(nil, researchIO{out: &out, status: &status}, client); err == nil || !strings.Contains(err.Error(), "usage: toskarctl research") {
		t.Errorf("no question: %v", err)
	}
}
