package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/contextusage"
)

// completionTokens is the most a completion writes when the request doesn't
// say: a few lines of code. Without a limit a model goes on to the end of
// its window.
const completionTokens = 256

// completionRequest is what Toskar reads of an OpenAI text completion.
type completionRequest struct {
	Model string `json:"model"`
	// Prompt is a string, or a list with one.
	Prompt    json.RawMessage `json:"prompt"`
	Suffix    string          `json:"suffix"`
	MaxTokens *int            `json:"max_tokens"`
	Stream    bool            `json:"stream"`
	Echo      bool            `json:"echo"`
	N         *int            `json:"n"`
	BestOf    *int            `json:"best_of"`
	Stop      json.RawMessage `json:"stop"`
	// StreamOptions asks for the token counts at a stream's end.
	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

func (r completionRequest) prompt() (string, error) {
	var one string
	if json.Unmarshal(r.Prompt, &one) == nil {
		return one, nil
	}
	var list []string
	if json.Unmarshal(r.Prompt, &list) == nil && len(list) == 1 {
		return list[0], nil
	}
	return "", errors.New("prompt must be a string, or a list with one string")
}

// HandleCompletions serves POST /v1/completions, OpenAI's older text
// completions (#1119), for an editor's autocomplete: raw:<model> goes on
// from the prompt as it is, with no chat template, and with a suffix writes
// what belongs between the two. It needs raw access, as every request that
// drives a model directly does.
func (h *Handler) HandleCompletions(w http.ResponseWriter, r *http.Request) {
	perms := auth.DefaultAPIKeyPermissions()
	switch {
	case h.Permissions != nil:
		p, ctx, err := h.Permissions(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		perms = p
		r = r.WithContext(ctx)
	case h.Auth != nil:
		if err := h.Auth(r); err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid request body")
		return
	}
	var req completionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid request body")
		return
	}
	model, raw := strings.CutPrefix(req.Model, RawPrefix)
	if !raw {
		writeErrorParam(w, http.StatusBadRequest, "INVALID_REQUEST", "/v1/completions drives a model directly: name one, such as raw:qwen2.5-coder-1.5b-q4. For Toskar's assistant, use /v1/chat/completions", "model")
		return
	}
	prompt, err := req.prompt()
	if err != nil {
		writeErrorParam(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), "prompt")
		return
	}
	if (req.N != nil && *req.N > 1) || (req.BestOf != nil && *req.BestOf > 1) {
		writeErrorParam(w, http.StatusBadRequest, "INVALID_REQUEST", "one completion at a time: leave n and best_of at 1", "n")
		return
	}
	if req.Echo && req.Suffix != "" {
		writeErrorParam(w, http.StatusBadRequest, "INVALID_REQUEST", "echo doesn't work with a suffix", "echo")
		return
	}
	most := completionTokens
	if req.MaxTokens != nil {
		if most = *req.MaxTokens; most < 1 {
			writeErrorParam(w, http.StatusBadRequest, "INVALID_REQUEST", "max_tokens must be at least 1", "max_tokens")
			return
		}
	}
	need := contextusage.Estimate(prompt) + contextusage.Estimate(req.Suffix) + min(most, rawAnswerRoom)
	route, fail := h.rawReady(r.Context(), perms, model, need)
	if fail != nil {
		if fail.param == "messages" {
			fail.param = "prompt"
		}
		if fail.param != "" {
			writeErrorParam(w, fail.status, fail.code, fail.message, fail.param)
		} else {
			writeError(w, fail.status, fail.code, fail.message)
		}
		return
	}
	defer route.Done()

	fill := req.Suffix != ""
	path, forward := "/v1/completions", []byte(nil)
	if fill {
		path = "/infill"
		forward, err = infillBody(body, req, prompt, most)
	} else {
		forward, err = completionBody(body, most)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid request body")
		return
	}
	resp, err := rawPostTo(r.Context(), route.Endpoint+path, forward)
	if err != nil {
		if r.Context().Err() == nil {
			writeError(w, http.StatusBadGateway, "RUNTIME_ERROR", "the model didn't answer: "+err.Error())
		}
		return
	}
	defer resp.Body.Close()
	// llama-server answers 501 for a model without the tokens, and another
	// runtime has no such route.
	if fill && (resp.StatusCode == http.StatusNotImplemented || resp.StatusCode == http.StatusNotFound) {
		writeErrorParam(w, http.StatusBadRequest, "FIM_NOT_SUPPORTED", req.Model+" can't fill in the middle. Use a model made for it, such as Qwen 2.5 Coder, or leave out suffix", "suffix")
		return
	}
	convert := func(chunk []byte) [][]byte { return [][]byte{renamed(chunk, req.Model)} }
	if fill {
		convert = newInfill(req).convert
	}
	if resp.StatusCode >= 300 || !req.Stream {
		answer, _ := io.ReadAll(resp.Body)
		if resp.StatusCode < 300 {
			if out := convert(answer); len(out) > 0 {
				answer = out[0]
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(answer)
		return
	}
	streamCompletion(w, resp.Body, convert)
}

// streamCompletion passes a model's stream on, each event converted, and
// ends it with [DONE], which llama-server's own /infill doesn't send.
func streamCompletion(w http.ResponseWriter, body io.Reader, convert func([]byte) [][]byte) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		data, ok := bytes.CutPrefix(sc.Bytes(), []byte("data: "))
		if !ok || bytes.Equal(data, []byte("[DONE]")) {
			continue
		}
		for _, out := range convert(data) {
			_, _ = w.Write(append(append([]byte("data: "), out...), "\n\n"...))
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	if sc.Err() == nil {
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}
	if flusher != nil {
		flusher.Flush()
	}
}

// completionBody is the request as llama-server's own /v1/completions takes
// it: as sent, less what's Toskar's.
func completionBody(body []byte, most int) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	for _, k := range []string{"toskar", "yggdrasil", "suffix"} {
		delete(m, k)
	}
	m["max_tokens"], _ = json.Marshal(most)
	return json.Marshal(m)
}

// infillSampling are the fields /infill takes under OpenAI's names.
var infillSampling = []string{"temperature", "top_p", "top_k", "min_p", "seed", "frequency_penalty", "presence_penalty", "stream"}

// infillBody is the request as llama-server's /infill takes it: the server
// puts the model's own fill-in-the-middle tokens around the two parts, and
// keeps what's nearest the gap when they're long.
func infillBody(body []byte, req completionRequest, prompt string, most int) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	out := map[string]any{"input_prefix": prompt, "input_suffix": req.Suffix, "n_predict": most, "cache_prompt": true}
	for _, k := range infillSampling {
		if v, ok := m[k]; ok && !bytes.Equal(v, []byte("null")) {
			out[k] = v
		}
	}
	var one string
	var stop []string
	if json.Unmarshal(req.Stop, &one) == nil && one != "" {
		stop = []string{one}
	} else {
		_ = json.Unmarshal(req.Stop, &stop)
	}
	if len(stop) > 0 {
		out["stop"] = stop
	}
	return json.Marshal(out)
}

// infill turns llama-server's /infill answers into OpenAI's.
type infill struct {
	id      string
	created int64
	model   string
	stream  bool
	usage   bool
}

func newInfill(req completionRequest) *infill {
	return &infill{id: "cmpl-" + uuid.NewString(), created: time.Now().Unix(), model: req.Model, stream: req.Stream, usage: req.StreamOptions.IncludeUsage}
}

type completionChoice struct {
	Text         string  `json:"text"`
	Index        int     `json:"index"`
	Logprobs     any     `json:"logprobs"`
	FinishReason *string `json:"finish_reason"`
}

type completionUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type completionAnswer struct {
	ID      string             `json:"id"`
	Object  string             `json:"object"`
	Created int64              `json:"created"`
	Model   string             `json:"model"`
	Choices []completionChoice `json:"choices"`
	Usage   *completionUsage   `json:"usage,omitempty"`
}

func (f *infill) convert(raw []byte) [][]byte {
	var got struct {
		Content  string `json:"content"`
		Stop     bool   `json:"stop"`
		StopType string `json:"stop_type"`
		Written  int    `json:"tokens_predicted"`
		Read     int    `json:"tokens_evaluated"`
		Error    any    `json:"error"`
	}
	if json.Unmarshal(raw, &got) != nil || got.Error != nil {
		return [][]byte{raw}
	}
	answer := completionAnswer{ID: f.id, Object: "text_completion", Created: f.created, Model: f.model, Choices: []completionChoice{{Text: got.Content}}}
	if got.Stop || !f.stream {
		reason := "stop"
		if got.StopType == "limit" {
			reason = "length"
		}
		answer.Choices[0].FinishReason = &reason
	}
	usage := &completionUsage{PromptTokens: got.Read, CompletionTokens: got.Written, TotalTokens: got.Read + got.Written}
	if !f.stream {
		answer.Usage = usage
	}
	out := [][]byte{marshalCompletion(answer)}
	if f.stream && f.usage && got.Stop {
		// As OpenAI does: a last chunk with no choices.
		answer.Choices, answer.Usage = []completionChoice{}, usage
		out = append(out, marshalCompletion(answer))
	}
	return out
}

func marshalCompletion(a completionAnswer) []byte {
	raw, _ := json.Marshal(a)
	return raw
}

func rawPostTo(ctx context.Context, url string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return rawClient.Do(req)
}
