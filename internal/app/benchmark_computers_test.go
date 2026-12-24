package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/nodes"
	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// A benchmark asks this computer and the paired ones that are on and have
// the model (#1337).
func TestBenchmarkComputers(t *testing.T) {
	a := slotsApp(t, 64<<30)
	ctx := context.Background()
	var asked nodes.RemoteChatRequest
	peer := func(models string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/internal/v1/health":
				_, _ = w.Write([]byte(`{"status":"ok","product":"Yggdrasil"}`))
			case "/internal/v1/models":
				_, _ = w.Write([]byte(models))
			case "/internal/v1/chat":
				_ = json.NewDecoder(r.Body).Decode(&asked)
				_, _ = w.Write([]byte(`{"content":"Hi"}` + "\n" + `{"done":true,"metrics":{"prompt_tokens":7,"completion_tokens":1}}` + "\n"))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(srv.Close)
		return strings.TrimPrefix(srv.URL, "http://")
	}
	for id, models := range map[string]string{
		"rig":   `[{"id":"small","installed":true}]`,
		"empty": `[{"id":"other","installed":true}]`,
		"tiny":  `[{"id":"small","installed":true,"fit":{"label":"too_large"}}]`,
	} {
		if _, err := a.DB.SQL.Exec(`INSERT INTO nodes (id, name, status, is_local, address) VALUES (?, ?, 'online', 0, ?)`, id, "The "+id, peer(models)); err != nil {
			t.Fatal(err)
		}
		if _, err := a.DB.SQL.Exec(`INSERT INTO node_trust (node_id, fingerprint) VALUES (?, 'fp')`, id); err != nil {
			t.Fatal(err)
		}
	}
	got := a.benchmarkComputers(ctx, "small")
	if len(got) != 2 || got[0].ID != a.Config.Get().NodeID || got[0].Chat != nil || got[1].ID != "rig" || got[1].Name != "The rig" {
		t.Fatalf("%+v", got)
	}
	ch, err := got[1].Chat(ctx, pluginapi.ChatRequest{Messages: []pluginapi.ChatMessage{{Role: "user", Content: "Hello"}}, MaxTokens: 128})
	if err != nil {
		t.Fatal(err)
	}
	text, tokens := "", 0
	for c := range ch {
		text += c.Content
		if c.Metrics != nil {
			tokens = c.Metrics.PromptTokens
		}
	}
	if text != "Hi" || tokens != 7 || asked.ModelID != "small" || asked.MaxTokens != 128 || len(asked.Messages) != 1 || asked.RequesterNodeID == "" {
		t.Errorf("%q, %d tokens, asked %+v", text, tokens, asked)
	}
}
