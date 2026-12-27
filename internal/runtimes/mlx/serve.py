"""Runs one MLX model for Toskar: mlx_lm's own server, with what Toskar
needs besides. It answers /props with the window and /tokenize with a count,
as llama-server does, streams thinking as reasoning_content, refuses web
pages, and stops when Toskar does: its standard input closes.

usage: serve.py <model folder> <port> <window> <requests at once>
"""

import json
import os
import sys
import threading
import time
from types import SimpleNamespace

# The model is a folder on this computer: nothing is fetched, or asked for.
os.environ["HF_HUB_OFFLINE"] = "1"
os.environ["TRANSFORMERS_OFFLINE"] = "1"

import llguidance  # noqa: E402
import llguidance.hf  # noqa: E402
import mlx.core as mx  # noqa: E402
import numpy as np  # noqa: E402
from mlx_lm import server  # noqa: E402

model, port, window, slots = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4]


def stop_with_toskar():
    while sys.stdin.buffer.read(4096):
        pass
    os._exit(0)


threading.Thread(target=stop_with_toskar, daemon=True).start()

Handler = server.APIHandler


def reply(self, status, body):
    raw = json.dumps(body).encode()
    self.send_response(status)
    self.send_header("Content-Type", "application/json")
    self.send_header("Content-Length", str(len(raw)))
    self.end_headers()
    self.wfile.write(raw)


# A model that doesn't load ends the generation thread; without this the
# server would wait for ever.
run_generate = server.ResponseGenerator._run_generate


def run_generate_or_exit(self):
    run_generate(self)
    if self._generation_failed:
        os._exit(1)


server.ResponseGenerator._run_generate = run_generate_or_exit

do_GET, do_POST = Handler.do_GET, Handler.do_POST


def get(self):
    provider = self.response_generator.model_provider
    if self.headers.get("Origin"):
        return reply(self, 403, {"error": "not for web pages"})
    if self.path == "/health" and provider.model_key is None:
        return reply(self, 503, {"status": "loading"})
    if self.path == "/props":
        return reply(self, 200, {"n_ctx": window, "device": mx.default_device().type.name})
    return do_GET(self)


def post(self):
    if self.headers.get("Origin"):
        return reply(self, 403, {"error": "not for web pages"})
    if self.path != "/tokenize":
        return do_POST(self)
    body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)))
    tokenizer = self.response_generator.model_provider.tokenizer
    tokens = tokenizer.encode(body.get("content") or "", add_special_tokens=False)
    return reply(self, 200, {"tokens": tokens})


validate = Handler.validate_model_parameters


def only_this_model(self):
    # A request can't have it load another model, or anything else on disk.
    self.requested_model = self.requested_draft_model = "default_model"
    self.adapter = None
    if self.stream:
        self.stream_options = {"include_usage": True}
    answer.schema = None
    wanted = self.body.get("response_format")
    if isinstance(wanted, dict) and wanted.get("type") == "json_object":
        # As llama-server takes it: any JSON object, or one of a schema.
        answer.schema = wanted.get("schema") or {"type": "object"}
    validate(self)


generate_response = Handler.generate_response


def with_reasoning_content(self, *args, **kwargs):
    response = generate_response(self, *args, **kwargs)
    for choice in response.get("choices", []):
        for key in ("message", "delta"):
            part = choice.get(key)
            if part and "reasoning" in part:
                part["reasoning_content"] = part.pop("reasoning")
        if choice.get("finish_reason") and getattr(answer, "tokens", 0):
            response["timings"] = timings()
    return response


# A prompt longer than the window says so, instead of taking memory until
# the Mac has none left.
tokenize = server.ResponseGenerator._tokenize


def within_window(self, tokenizer, request, args):
    out = tokenize(self, tokenizer, request, args)
    n = len(out[0])
    if n >= window:
        raise ValueError(f"the prompt is {n} tokens, and this model runs with a window of {window}")
    args.max_tokens = min(args.max_tokens, window - n)
    args.hold = hold_to(getattr(args, "schema", None), tokenizer, request, out[0], out[3])
    return out


# An answer held to a JSON schema: before each token, those that can't go on
# such an answer are ruled out. Thinking comes first and isn't held, and
# neither is a tool call when the request has tools.
grammar_tokenizer = blank = None

# Blanks are allowed between any two parts of JSON, so a model could write
# them until the window is full. After this many tokens of them, it can't.
MOST_BLANKS = 16


def hold_to(schema, tokenizer, request, prompt, state):
    global grammar_tokenizer, blank
    if not schema:
        return None
    try:
        if grammar_tokenizer is None:
            t = llguidance.hf.from_tokenizer(
                tokenizer._tokenizer, eos_token=sorted(tokenizer.eos_token_ids)
            )
            if t.decode_bytes(t.tokenize_str('{"')) != b'{"':
                raise ValueError("its tokenizer changes the text")
            grammar_tokenizer = t
            blank = np.array(
                [t.decode_bytes([n]).isspace() for n in range(t.vocab_size)]
            )
        grammar = llguidance.LLMatcher.grammar_from_json_schema(
            schema,
            # What a schema asks for beyond what this reads, Toskar checks in
            # the answer.
            overrides={"lenient": True},
        )
        matcher = llguidance.LLMatcher(grammar_tokenizer, grammar, log_level=0)
        if matcher.is_error():
            raise ValueError(matcher.get_error())
    except Exception as e:
        # As before a schema could be held to: Toskar checks the answer.
        print("the answer isn't held to its JSON schema:", e, file=sys.stderr)
        return None
    # What may come before the answer, and what ends each.
    before = []
    if getattr(request, "tools", None) and tokenizer.has_tool_calling:
        before.append((tokenizer.tool_call_start_tokens, None))
    if tokenizer.has_thinking:
        end = tokenizer.think_end_tokens
        if state == "reasoning":
            return Held(matcher, before, end)
        # A prompt that ends in finished thinking has it turned off.
        if tokenizer.rfind_think_end(prompt, start=max(0, len(prompt) - 11)) < 0:
            before.append((tokenizer.think_start_tokens, end))
    return Held(matcher, before)


class Held:
    """Rules out, in one answer's logits, the tokens its schema can't take."""

    def __init__(self, matcher, before, until=None):
        self.matcher, self.before = matcher, before
        # Free until these tokens are written: thinking.
        self.free, self.until = until is not None, until
        # The rest of a marker that has begun, one token after another.
        self.marker = []
        self.written, self.seen = [], None

    def take(self, token):
        """One more token of the answer."""
        self.written.append(token)
        if self.marker:
            self.marker.pop(0)
        elif self.free:
            if self.until and tuple(self.written[-len(self.until):]) == tuple(self.until):
                self.free = False
        elif not self.matcher.is_stopped():
            for start, end in self.before:
                if token == start[0]:
                    self.marker, self.free, self.until = list(start[1:]), True, end
                    self.before = [b for b in self.before if b[0] != start]
                    return
            self.before = []
            self.matcher.consume_token(token)

    def __call__(self, tokens, logits):
        # The first call has the prompt, or the end of it, and no answer yet.
        if self.seen is not None:
            for token in np.array(tokens[self.seen:]).tolist():
                self.take(token)
        self.seen = len(tokens)
        size = logits.shape[-1]
        if self.marker:
            allowed = np.zeros(size, dtype=bool)
            allowed[self.marker[0]] = True
        elif self.free or self.matcher.is_error():
            return logits
        else:
            bits = np.frombuffer(self.matcher.compute_bitmask(), dtype=np.uint8)
            allowed = np.unpackbits(bits, bitorder="little")[:size].astype(bool)
            allowed = np.pad(allowed, (0, size - len(allowed)))
            if len(self.written) >= MOST_BLANKS and all(blank[t] for t in self.written[-MOST_BLANKS:]):
                others = allowed.copy()
                others[: len(blank)] &= ~blank[:size]
                allowed = others if others.any() else allowed
            for start, _ in self.before:
                allowed[start[0]] = True
            if not allowed.any():
                return logits
        return mx.where(mx.array(allowed), logits, mx.array(-mx.inf, dtype=logits.dtype))


processors = server._make_logits_processors


def with_schema(args):
    held = getattr(args, "hold", None)
    return processors(args) + ([held] if held else [])


server._make_logits_processors = with_schema


# Without tools in the request, what looks like a call stays in the text:
# Toskar's own tool calls are text, and the server would take them out.
generate = server.ResponseGenerator.generate


def calls_as_text(self, request, args, *more, **kwargs):
    answer.asked = time.monotonic()
    args.schema = answer.schema
    ctx, response = generate(self, request, args, *more, **kwargs)
    if not getattr(request, "tools", None):
        t = self.model_provider.tokenizer
        ctx.text_sm = server.make_text_state_machine(
            SimpleNamespace(
                has_thinking=t.has_thinking,
                think_start=t.think_start,
                think_end=t.think_end,
                has_tool_calling=False,
                structural_markers=t.structural_markers,
                response_transitions={
                    state: [e for e in edges if e[1] != "tool"]
                    for state, edges in t.response_transitions.items()
                    if state != "tool"
                },
            ),
            args.stop_words,
        )
    answer.ctx, answer.tokens = ctx, 0
    return ctx, counted(response)


# The answer the request's thread is writing: when it was asked for, and its
# tokens so far.
answer = threading.local()


def counted(response):
    for token in response:
        if answer.tokens == 0:
            answer.first = time.monotonic()
        answer.tokens += 1
        yield token


def timings():
    """What llama-server says of an answer in its last piece."""
    cached = max(answer.ctx.prompt_cache_count, 0)
    return {
        "prompt_n": len(answer.ctx.prompt) - cached,
        "cache_n": cached,
        "prompt_ms": (answer.first - answer.asked) * 1000,
        "predicted_n": answer.tokens,
        "predicted_ms": (time.monotonic() - answer.first) * 1000,
    }


server.ResponseGenerator.generate = calls_as_text
Handler.do_GET, Handler.do_POST = get, post
Handler.validate_model_parameters = only_this_model
Handler.generate_response = with_reasoning_content
server.ResponseGenerator._tokenize = within_window

sys.argv = [
    "mlx_lm.server",
    "--model", model,
    "--host", "127.0.0.1",
    "--port", port,
    "--max-tokens", str(window),
    "--decode-concurrency", slots,
    "--allowed-origins", "http://127.0.0.1",
    # Past chats kept ready, as llama-server keeps the last one.
    "--prompt-cache-size", "4",
]
server.main()
