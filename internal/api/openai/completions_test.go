package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
)

// /v1/completions (#1119): a prompt goes to the model as it is, and with a
// suffix the model fills in the middle, answered in OpenAI's shape.
func TestCompletions(t *testing.T) {
	var path string
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, got = r.URL.Path, nil
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		stream := got["stream"] == true
		switch {
		case path == "/infill" && got["input_prefix"] == "chat model":
			w.WriteHeader(http.StatusNotImplemented)
			fmt.Fprint(w, `{"error":{"code":501,"message":"Infill is not supported by this model: prefix token is missing. ","type":"not_supported_error"}}`)
		case path == "/infill" && stream:
			fmt.Fprint(w, "data: {\"content\":\"a + \",\"stop\":false}\n\ndata: {\"content\":\"b\",\"stop\":false}\n\n")
			fmt.Fprint(w, "data: {\"content\":\"\",\"stop\":true,\"stop_type\":\"limit\",\"tokens_predicted\":3,\"tokens_evaluated\":9}\n\n")
		case path == "/infill":
			fmt.Fprint(w, `{"content":"a + b","stop":true,"stop_type":"eos","tokens_predicted":3,"tokens_evaluated":9,"prompt":"kept to itself"}`)
		case stream:
			fmt.Fprint(w, "data: {\"model\":\"gpt\",\"choices\":[{\"text\":\"x\"}]}\n\ndata: [DONE]\n\n")
		default:
			fmt.Fprint(w, `{"model":"gpt","object":"text_completion","choices":[{"text":"x"}]}`)
		}
	}))
	defer server.Close()
	h := testHandler(t)
	perms := auth.APIKeyPermissions{Raw: true}
	h.Permissions = func(r *http.Request) (auth.APIKeyPermissions, context.Context, error) { return perms, r.Context(), nil }
	done := 0
	h.Raw = func(_ context.Context, model string, _ int) (string, int, func(), error) {
		switch model {
		case "coder":
			return server.URL + "/", 32768, func() { done++ }, nil
		case "huge":
			return "", 0, nil, fmt.Errorf("%w: too much", ErrRawTooLong)
		}
		return "", 0, nil, ErrRawNotHere
	}
	call := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.HandleCompletions(rec, httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(body)))
		return rec
	}

	// Without a suffix, as sent, with a limit when there was none.
	rec := call(`{"model":"raw:coder","prompt":["<|fim_prefix|>a"],"suffix":"","stop":["\n"],"toskar":{}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"model":"raw:coder"`) || path != "/v1/completions" {
		t.Fatalf("plain: %d %s %s", rec.Code, path, rec.Body)
	}
	if got["max_tokens"] != float64(completionTokens) || got["stop"] == nil || got["toskar"] != nil || got["suffix"] != nil {
		t.Errorf("sent: %v", got)
	}
	rec = call(`{"model":"raw:coder","prompt":"a","stream":true}`)
	if body := rec.Body.String(); !strings.Contains(body, `"model":"raw:coder"`) || strings.Count(body, "[DONE]") != 1 {
		t.Errorf("plain stream: %s", body)
	}

	// With one, through the model's own tokens.
	rec = call(`{"model":"raw:coder","prompt":"return ","suffix":"\n}","max_tokens":20,"temperature":0,"stop":"\n\n","user":"me"}`)
	var answer completionAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("fill: %d %s", rec.Code, rec.Body)
	}
	if c := answer.Choices[0]; c.Text != "a + b" || *c.FinishReason != "stop" || answer.Object != "text_completion" || answer.Model != "raw:coder" || answer.Usage.TotalTokens != 12 {
		t.Errorf("fill: %s", rec.Body)
	}
	if got["input_prefix"] != "return " || got["input_suffix"] != "\n}" || got["n_predict"] != float64(20) || got["temperature"] != float64(0) || got["user"] != nil {
		t.Errorf("sent to fill: %v", got)
	}
	if stop, _ := got["stop"].([]any); len(stop) != 1 {
		t.Errorf("stop: %v", got["stop"])
	}

	rec = call(`{"model":"raw:coder","prompt":"return ","suffix":"\n}","stream":true,"stream_options":{"include_usage":true}}`)
	var text, reason string
	var usage *completionUsage
	events := strings.Split(strings.TrimSpace(rec.Body.String()), "\n\n")
	if events[len(events)-1] != "data: [DONE]" {
		t.Fatalf("no end: %s", rec.Body)
	}
	for _, e := range events[:len(events)-1] {
		var c completionAnswer
		if err := json.Unmarshal([]byte(strings.TrimPrefix(e, "data: ")), &c); err != nil {
			t.Fatalf("%q: %v", e, err)
		}
		if c.Usage != nil {
			usage = c.Usage
		}
		for _, choice := range c.Choices {
			text += choice.Text
			if choice.FinishReason != nil {
				reason = *choice.FinishReason
			}
		}
	}
	if text != "a + b" || reason != "length" || usage == nil || usage.TotalTokens != 12 {
		t.Errorf("fill stream: %q %q %v", text, reason, usage)
	}
	if done != 4 {
		t.Errorf("%d of 4 requests ended their share of the computer", done)
	}

	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"can't fill", `{"model":"raw:coder","prompt":"chat model","suffix":"b"}`, http.StatusBadRequest, "FIM_NOT_SUPPORTED"},
		{"the assistant", `{"model":"auto","prompt":"a"}`, http.StatusBadRequest, "INVALID_REQUEST"},
		{"not here", `{"model":"raw:elsewhere","prompt":"a"}`, http.StatusNotFound, "MODEL_NOT_FOUND"},
		{"too long", `{"model":"raw:huge","prompt":"a"}`, http.StatusBadRequest, `"param":"prompt"`},
		{"two prompts", `{"model":"raw:coder","prompt":["a","b"]}`, http.StatusBadRequest, "INVALID_REQUEST"},
		{"no prompt", `{"model":"raw:coder"}`, http.StatusBadRequest, "INVALID_REQUEST"},
		{"several answers", `{"model":"raw:coder","prompt":"a","n":3}`, http.StatusBadRequest, "INVALID_REQUEST"},
		{"no tokens", `{"model":"raw:coder","prompt":"a","max_tokens":0}`, http.StatusBadRequest, "INVALID_REQUEST"},
	} {
		if rec := call(c.body); rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	for _, p := range []auth.APIKeyPermissions{{}, {Raw: true, Profile: "general"}} {
		perms = p
		if rec := call(`{"model":"raw:coder","prompt":"a"}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "RAW_NOT_ALLOWED") {
			t.Errorf("%+v: %d %s", p, rec.Code, rec.Body)
		}
	}
}
