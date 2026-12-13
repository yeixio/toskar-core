package clienttools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/tools"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

var weather = contracts.ClientTool{Name: "get_weather", Description: "The weather in a town.", ReadOnly: true,
	Parameters: map[string]any{"type": "object", "properties": map[string]any{"town": map[string]any{"type": "string"}}, "required": []any{"town"}}}

func TestCheck(t *testing.T) {
	if err := Check([]contracts.ClientTool{weather}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]contracts.ClientTool{
		{{Name: "1bad", Description: "x"}},
		{{Name: "has space", Description: "x"}},
		{{Name: "nodesc"}},
		{weather, weather},
		{{Name: "arr", Description: "x", Parameters: map[string]any{"type": "array"}}},
	} {
		if err := Check(bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}

// A call goes to the app on the turn's stream, and its result comes back
// to the tool; the tools are gone once the turn ends (#1593).
func TestCallAndAnswer(t *testing.T) {
	reg := tools.NewRegistry(t.TempDir(), nil)
	hub := NewHub(reg)
	turn := hub.Start("p1", []contracts.ClientTool{weather})
	if got := turn.IDs(); len(got) != 1 || got[0] != "app.get_weather" {
		t.Fatalf("ids %v", got)
	}
	def, ok := tools.Lookup("app.get_weather")
	if !ok || def.Risk != tools.RiskRead || def.Schema != `{"town":"string"}` || !strings.HasPrefix(def.Source, tools.SourceClientPrefix) {
		t.Fatalf("def %+v %v", def, ok)
	}
	// Another chat's profile doesn't get it.
	if p := tools.WithConnected(contracts.AIProfile{}); tools.PolicyForProfile(p, "app.get_weather") != tools.PolicyDeny {
		t.Error("another chat got the app's tool")
	}
	tool, err := reg.Get("app.get_weather")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(context.Background(), nil); err == nil {
		t.Error("ran outside its chat")
	}
	ctx := With(context.Background(), turn)
	got := make(chan map[string]any, 1)
	go func() {
		res, err := tool.Execute(ctx, map[string]any{"town": "Juneau"})
		if err != nil {
			t.Error(err)
		}
		got <- res
	}()
	call := <-turn.Calls()
	if call.Name != "get_weather" || call.Arguments["town"] != "Juneau" || call.CallID == "" {
		t.Fatalf("call %+v", call)
	}
	if err := hub.Answer("p2", contracts.ClientToolResult{CallID: call.CallID, Result: "x"}); err != ErrNotFound {
		t.Errorf("another person answered: %v", err)
	}
	if err := hub.Answer("p1", contracts.ClientToolResult{CallID: call.CallID, Result: "Rain, 4°C"}); err != nil {
		t.Fatal(err)
	}
	if res := <-got; res["text"] != "Rain, 4°C" {
		t.Errorf("result %v", res)
	}
	if err := hub.Answer("p1", contracts.ClientToolResult{CallID: call.CallID}); err != ErrNotFound {
		t.Errorf("answered twice: %v", err)
	}
	turn.End()
	if _, ok := tools.Lookup("app.get_weather"); ok {
		t.Error("tool still listed after the turn")
	}
	if _, err := reg.Get("app.get_weather"); err == nil {
		t.Error("tool still registered after the turn")
	}
}

// The same name with other arguments in a turn at the same time gets an id
// of its own; the same tool is shared until both turns end.
func TestSameNameTwoApps(t *testing.T) {
	hub := NewHub(tools.NewRegistry(t.TempDir(), nil))
	a := hub.Start("p1", []contracts.ClientTool{weather})
	b := hub.Start("p2", []contracts.ClientTool{weather})
	other := weather
	other.Description = "Weather, in Fahrenheit."
	c := hub.Start("p3", []contracts.ClientTool{other})
	if a.IDs()[0] != b.IDs()[0] || c.IDs()[0] == a.IDs()[0] || !strings.HasPrefix(c.IDs()[0], "app.get_weather_") {
		t.Fatalf("ids %v %v %v", a.IDs(), b.IDs(), c.IDs())
	}
	a.End()
	if _, ok := tools.Lookup("app.get_weather"); !ok {
		t.Error("b's tool went with a's turn")
	}
	b.End()
	c.End()
	if _, ok := tools.Lookup("app.get_weather"); ok {
		t.Error("still listed")
	}
}

// An error from the app, no answer in time, and the turn ending each end
// the call.
func TestCallFails(t *testing.T) {
	hub := NewHub(tools.NewRegistry(t.TempDir(), nil))
	turn := hub.Start("p1", []contracts.ClientTool{weather})
	defer turn.End()
	ctx := With(context.Background(), turn)
	go func() {
		call := <-turn.Calls()
		_ = hub.Answer("p1", contracts.ClientToolResult{CallID: call.CallID, Error: "no such town"})
	}()
	if _, err := turn.call(ctx, "app.get_weather", nil); err == nil || err.Error() != "no such town" {
		t.Errorf("error: %v", err)
	}
	old := Wait
	Wait = 20 * time.Millisecond
	defer func() { Wait = old }()
	go func() { <-turn.Calls() }()
	if _, err := turn.call(ctx, "app.get_weather", nil); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("timeout: %v", err)
	}
	Wait = old
	go func() { <-turn.Calls(); turn.End() }()
	if _, err := turn.call(ctx, "app.get_weather", nil); err == nil {
		t.Error("ended turn: no error")
	}
}
