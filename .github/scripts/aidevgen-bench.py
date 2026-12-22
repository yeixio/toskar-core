#!/usr/bin/env python3
"""Measure aidevgen engine against stock llama.cpp with Qwen4 35B-A3B.

Runs inside the container aidevgen-bench.yml starts, which has no network.
Every case starts its own llama-server, answers the same prompts at
temperature 0, and stops it. The cases run in turn, forward and then
backward, so a computer that slows down or speeds up on the way touches them
all. Results go to stdout as JSON lines, and everything else to stderr.
"""
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request

PORT = int(os.environ.get("PORT", "8080"))
URL = f"http://127.0.0.1:{PORT}"
STOCK = os.environ.get("STOCK", "/opt/llamacpp/llama-server")
AIDEVGEN = os.environ.get("AIDEVGEN", "/opt/aidevgen/llama-server")
MODELS = os.environ.get("MODELS", "/models")
LOG = os.environ.get("SERVER_LOG", "/tmp/server.log")

TOSKAR = f"{MODELS}/toskar/Qwen4-35B-A3B-Q4_K_M.gguf"
MANGO = f"{MODELS}/mango/Mango-Qwen4-35B-A3B-00001-of-00002.gguf"
CHERRY = f"{MODELS}/cherry/Cherry-Qwen4-35B-A3B-00001-of-00002.gguf"
HEAD = "mtphead-Qwen4-35B-A3B-Q5_K.gguf"  # each model's repository has its own

PROMPTS = {
    "chat": "A customer's order arrived two weeks late and one item was broken. Write a reply that apologizes, explains the next steps, and offers a refund or a replacement.",
    "code": "Write a Python function that merges overlapping date ranges, with type hints and a docstring, then three unit tests for it.",
    "math": "A tank fills through one pipe in 6 hours and through another in 9, and a drain empties it in 12. With all three open, how long does it take to fill? Show each step.",
    "prose": "Explain to a small business owner what a data retention policy is, why they need one, and what the first version should cover.",
}
LONG = "".join(
    f"Item {i}: the invoice from supplier {i * 7 % 41} was approved on day {i * 13 % 28 + 1}, and the goods arrived {i % 6} days later. "
    for i in range(1, 121)
) + "\nWhich suppliers appear most often? Answer in one sentence."


def cases(device, threads, cache_mib):
    """The cases to run: a name, the server, and its arguments."""
    same = ["-c", "8192", "-np", "1", "--jinja", "-t", str(threads), "--cache-ram", "0"]
    # aidevgen's own settings, from its docs/usage.md.
    theirs = ["-ot", "per_layer_token_embd.weight=CPU", "-lm", "none", "--lazy-mode", "off", "-nr"]
    # What its launcher adds by itself since v1.2.2. The balanced profile runs
    # 5 of the model's 8 experts for each token, so answers differ.
    folder = os.path.dirname(MANGO if device == "cpu" else CHERRY)
    launcher = ["--dld-profile", "balanced", "--mtp-override", os.path.join(folder, HEAD)]
    if device == "cpu":
        cpu = [*same, "-dev", "none", "-ngl", "0"]
        mtp = ["--spec-type", "draft-mtp", "--spec-draft-n-min", "0", "--spec-draft-n-max", "1", "--spec-draft-p-min", "0"]
        vocab = ["--spec-draft-vocab", os.path.join(os.path.dirname(AIDEVGEN), "draft_vocab_65536.txt")]
        return [
            ("llama.cpp, Toskar's model as Toskar runs it", STOCK, ["-m", TOSKAR, *cpu]),
            ("llama.cpp, Mango, guessing ahead", STOCK, ["-m", MANGO, *cpu, *theirs, *mtp]),
            ("aidevgen, Mango, exact", AIDEVGEN, ["-m", MANGO, *cpu, *theirs, *mtp, *vocab]),
            ("aidevgen, Mango, its launcher's defaults", AIDEVGEN, ["-m", MANGO, *cpu, *theirs, *mtp, *vocab, *launcher]),
        ]
    card = [*same, "-dev", "Vulkan0"]
    cache = ["-ngl", "99", "-cmoe", "--moe-cache-mib", str(cache_mib), "--moe-cache-cpu-share", "0", "-fa", "on", "-ub", "1024"]
    mtp = ["--spec-type", "draft-mtp,ngram-mod", "--spec-draft-n-max", "2", "--spec-draft-p-min", "0", "--spec-draft-n-ubatch", "32"]
    return [
        ("llama.cpp, Toskar's model as Toskar runs it", STOCK, ["-m", TOSKAR, *card]),
        ("llama.cpp, Toskar's model, expert cache", STOCK, ["-m", TOSKAR, *card, *cache, "-lm", "none"]),
        ("llama.cpp, Cherry, expert cache, guessing ahead", STOCK, ["-m", CHERRY, *card, *cache, *theirs, *mtp]),
        ("aidevgen, Cherry, exact", AIDEVGEN, ["-m", CHERRY, *card, *cache, *theirs, *mtp]),
        ("aidevgen, Cherry, its launcher's defaults", AIDEVGEN, ["-m", CHERRY, *card, *cache, *theirs, *mtp, *launcher]),
    ]


def note(*words):
    print(*words, file=sys.stderr, flush=True)


def ask(prompt, tokens):
    body = {"messages": [{"role": "user", "content": prompt}], "max_tokens": tokens, "temperature": 0,
            "cache_prompt": False, "chat_template_kwargs": {"enable_thinking": False}}
    req = urllib.request.Request(f"{URL}/v1/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=1200) as r:
        answer = json.load(r)
    message = answer["choices"][0]["message"]
    return (message.get("reasoning_content") or "") + (message.get("content") or ""), answer["timings"]


def wait(server, seconds):
    """Wait until the model is loaded. False if the server stopped or is too slow."""
    end = time.time() + seconds
    while time.time() < end:
        if server.poll() is not None:
            return False
        try:
            with urllib.request.urlopen(f"{URL}/health", timeout=5) as r:
                if r.status == 200:
                    return True
        except (urllib.error.URLError, OSError):
            pass
        time.sleep(1)
    return False


def run(device, round_, name, server, args):
    note(f"== {device}, round {round_}: {name}")
    row = {"device": device, "round": round_, "case": name}
    with open(LOG, "w") as log:
        p = subprocess.Popen([server, *args, "--host", "127.0.0.1", "--port", str(PORT)], stdout=log, stderr=log)
        try:
            started = time.time()
            if not wait(p, 1200):
                raise RuntimeError("the server didn't start")
            row["load_seconds"] = round(time.time() - started, 1)
            ask("Say hello.", 32)  # warms up, and starts filling the expert cache
            for kind, prompt in PROMPTS.items():
                text, t = ask(prompt, 300)
                print(json.dumps({**row, "prompt": kind, "tokens": t["predicted_n"], "write": t["predicted_per_second"], "text": text}), flush=True)
            _, t = ask(LONG, 16)
            print(json.dumps({**row, "prompt": "long", "tokens": t["prompt_n"], "read": t["prompt_per_second"]}), flush=True)
        except Exception as e:  # one case failing leaves the others to run
            note(f"failed: {e}")
            with open(LOG) as f:
                note("".join(f.readlines()[-40:]))
            print(json.dumps({**row, "failed": str(e)}), flush=True)
        finally:
            p.terminate()
            try:
                p.wait(60)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()
    with open(LOG) as f:
        for line in f:
            if any(w in line for w in ("expert cache", "MoE cache", "buffer size", "offloaded", "AIDEV_", "acceptance")):
                note("  " + line.rstrip()[:200])


def summary(path):
    """The results as Markdown tables."""
    with open(path) as f:
        rows = [json.loads(line) for line in f if line.startswith("{")]
    mean = lambda xs: sum(xs) / len(xs)
    for device in dict.fromkeys(r["device"] for r in rows):
        mine = [r for r in rows if r["device"] == device]
        names = dict.fromkeys(r["case"] for r in mine)
        print(f"\n### {'Processor only' if device == 'cpu' else 'Graphics card (Vulkan)'}\n")
        print("| Setup | Writes, tokens/s | Each round | Reads, tokens/s | Loads, s | Same answers in both rounds |")
        print("| --- | --- | --- | --- | --- | --- |")
        for name in names:
            of = [r for r in mine if r["case"] == name]
            good = [r for r in of if "write" in r]
            if not good:
                print(f"| {name} | failed | | | | |")
                continue
            rounds = {}
            for r in good:
                rounds.setdefault(r["round"], []).append(r["write"])
            texts = {}
            for r in good:
                texts.setdefault(r["prompt"], []).append(r["text"])
            pairs = [t for t in texts.values() if len(t) > 1]
            same = f"{sum(len(set(t)) == 1 for t in pairs)} of {len(pairs)}" if pairs else "-"
            reads = [r["read"] for r in of if "read" in r]
            failed = " (a round failed)" if any("failed" in r for r in of) else ""
            print(f"| {name}{failed} | {mean([r['write'] for r in good]):.1f} | {', '.join(f'{mean(v):.1f}' for v in rounds.values())} "
                  f"| {f'{mean(reads):.0f}' if reads else '-'} | {mean([r['load_seconds'] for r in good]):.0f} | {same} |")


if __name__ == "__main__":
    if sys.argv[1] == "summary":
        summary(sys.argv[2])
    else:
        device, threads, cache_mib, rounds = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
        todo = cases(device, threads, cache_mib)
        for n in range(1, rounds + 1):
            for case in todo if n % 2 else reversed(todo):
                run(device, n, *case)
