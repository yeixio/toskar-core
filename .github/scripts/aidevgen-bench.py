#!/usr/bin/env python3
"""Measure aidevgen engine against stock llama.cpp with Qwen4 35B-A3B.

Runs inside the container aidevgen-bench.yml starts, which has no network, and
on Windows straight from aidevgen-bench-windows.yml.
Every case starts its own llama-server, answers the same prompts at
temperature 0, and stops it. The cases run in turn, forward and then
backward, so a computer that slows down or speeds up on the way touches them
all. A setup that other programs disturbed in every round gets up to two more.
In the first round each also answers the
reasoning set (tests/quality/reasoning.json), scored as reasoning_test.go
scores it. Results go to stdout as JSON lines, and everything else to stderr.

With "profiles" at the end, aidevgen's own launcher starts its engine, once
with each of its profiles, and its settings are the launcher's choice.
"""
import glob
import json
import os
import re
import signal
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

WINDOWS = sys.platform == "win32"
if WINDOWS:
    import aidevgen_bench_windows as windows

PORT = int(os.environ.get("PORT", "8080"))
URL = f"http://127.0.0.1:{PORT}"
STOCK = os.environ.get("STOCK", "/opt/llamacpp/llama-server")
AIDEVGEN = os.environ.get("AIDEVGEN", "/opt/aidevgen/llama-server")
MODELS = os.environ.get("MODELS", "/models")
LOG = os.environ.get("SERVER_LOG", "/tmp/server.log")
REASONING = os.environ.get("REASONING", "/reasoning.json")

TOSKAR = f"{MODELS}/toskar/Qwen4-35B-A3B-Q4_K_M.gguf"
MANGO = f"{MODELS}/mango/Mango-Qwen4-35B-A3B-00001-of-00002.gguf"
CHERRY = f"{MODELS}/cherry/Cherry-Qwen4-35B-A3B-00001-of-00002.gguf"
LAUNCHER = os.path.join(os.path.dirname(AIDEVGEN), "aidevgen")
LAUNCHER_LOG = os.path.join(os.path.dirname(AIDEVGEN), "aidevgen-log.txt")
HEAD = "mtphead-Qwen4-35B-A3B-Q5_K.gguf"  # each model's repository has its own

# From the one that changes nothing to the fastest. Its authors say the last
# four haven't passed their quality check.
PROFILES = ["exact", "exact_fast", "high", "balanced", "fast", "faster", "turbo", "turbo_plus"]
# Where the launcher looks for its models: their repository and commit there.
CACHE = "/tmp/hf"
PUBLISHED = {
    MANGO: ("Mango-Qwen4-35B-A3B-GGUF", "d91937e71a7a1b22b61b369fbfafbba5b58b2971"),
    CHERRY: ("Cherry-Qwen4-35B-A3B-GPU-GGUF", "1f2e38826999ea3422848b353dc5f936f99507f3"),
}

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
    # aidevgen's own settings, from its launcher and docs/usage.md. The new
    # head only guesses, and the model checks each guess, so exact keeps the
    # model's answers. Balanced, the launcher's default except on NVIDIA
    # cards, runs 5 of the model's 8 experts for each token, so answers differ.
    theirs = ["-ot", "per_layer_token_embd.weight=CPU", "-lm", "none", "--lazy-mode", "off", "-nr"]
    head = ["--mtp-override", os.path.join(os.path.dirname(MANGO if device == "cpu" else CHERRY), HEAD)]
    exact, lossy = [*head, "--dld-profile", "exact"], [*head, "--dld-profile", "balanced"]
    if device == "cpu":
        cpu = [*same, "-dev", "none", "-ngl", "0"]
        mtp = ["--spec-type", "draft-mtp", "--spec-draft-n-min", "0", "--spec-draft-n-max", "3", "--spec-draft-p-min", "0"]
        vocab = ["--spec-draft-vocab", os.path.join(os.path.dirname(AIDEVGEN), "draft_vocab_65536.txt")]
        return [
            ("llama.cpp, Toskar's model as Toskar runs it", STOCK, ["-m", TOSKAR, *cpu]),
            ("llama.cpp, Mango, guessing ahead", STOCK, ["-m", MANGO, *cpu, *theirs, *mtp]),
            ("aidevgen, Mango, exact", AIDEVGEN, ["-m", MANGO, *cpu, *theirs, *mtp, *vocab, *exact]),
            ("aidevgen, Mango, lossy (balanced)", AIDEVGEN, ["-m", MANGO, *cpu, *theirs, *mtp, *vocab, *lossy]),
        ]
    if device == "cuda":
        # What aidevgen's docs/usage.md gives for NVIDIA cards. Its launcher
        # uses exact there.
        card = [*same, "-dev", "CUDA0"]
        theirs += ["-ot", r"blk\.40\.ffn_.*_exps=CUDA0", "-t", "1", "-tb", "8", "--poll", "0"]
    else:
        card = [*same, "-dev", "Vulkan0"]
    # The -ot in theirs has to come before -cmoe.
    cache = ["-ngl", "99", "-cmoe", "--moe-cache-mib", str(cache_mib), "--moe-cache-cpu-share", "0", "-fa", "on", "-ub", "1024"]
    mtp = ["--spec-type", "draft-mtp,ngram-mod", "--spec-draft-n-max", "2", "--spec-draft-p-min", "0", "--spec-draft-n-ubatch", "32"]
    return [
        ("llama.cpp, Toskar's model as Toskar runs it", STOCK, ["-m", TOSKAR, *card]),
        ("llama.cpp, Toskar's model, expert cache", STOCK, ["-m", TOSKAR, *card, *cache, "-lm", "none"]),
        ("llama.cpp, Cherry, expert cache, guessing ahead", STOCK, ["-m", CHERRY, *card, *theirs, *cache, *mtp]),
        ("aidevgen, Cherry, exact", AIDEVGEN, ["-m", CHERRY, *card, *theirs, *cache, *mtp, *exact]),
        ("aidevgen, Cherry, lossy (balanced)", AIDEVGEN, ["-m", CHERRY, *card, *theirs, *cache, *mtp, *lossy]),
    ]


def profile_cases(device, threads, cache_mib):
    """Every profile through the launcher, after stock llama.cpp with the same
    file, except on ROCm, where only aidevgen has a build."""
    stock = [] if device == "rocm" else [c for c in cases(device, threads, cache_mib) if c[1] == STOCK and "expert cache" != c[0].split(", ")[-1]]
    model, where = ("mango", "cpu") if device == "cpu" else ("cherry", "gpu")
    library = ["--library", device] if device == "rocm" else []
    return stock + [
        (f"aidevgen, {model.title()}, {p}", LAUNCHER, ["--model", model, "--where", where, "--profile", p, *library, "--chat-store", "off"])
        for p in PROFILES
    ]


def link_models():
    """Lay the models out as Hugging Face's downloads are, without copying them."""
    for path, (name, commit) in PUBLISHED.items():
        repo = f"{CACHE}/hub/models--aidevgen--{name}"
        if os.path.isdir(repo) or not os.path.isfile(path):
            continue
        os.makedirs(f"{repo}/refs")
        os.makedirs(f"{repo}/snapshots/{commit}")
        with open(f"{repo}/refs/main", "w") as f:
            f.write(commit)
        for file in glob.glob(os.path.join(os.path.dirname(path), "*.gguf")):
            os.symlink(file, f"{repo}/snapshots/{commit}/{os.path.basename(file)}")
    os.environ["HF_HOME"] = CACHE


def engine_pid(pid):
    """The llama-server the launcher started."""
    for path in glob.glob("/proc/[0-9]*/stat"):
        try:
            with open(path) as f:
                name, rest = f.read().split("(", 1)[1].rsplit(")", 1)
        except OSError:
            continue
        if name == "llama-server" and int(rest.split()[1]) == pid:
            return int(path.split("/")[2])
    raise RuntimeError("the launcher's llama-server wasn't found")


def launched():
    """What the launcher says it started: where, and its settings."""
    for _ in range(30):  # its word comes just after the server's
        with open(LOG) as f:
            events = [json.loads(line) for line in f if line.startswith("{") and line.endswith("}\n")]
        ready = next((e for e in events if e["event"] == "ready"), None)
        if ready:
            break
        time.sleep(1)
    else:
        raise RuntimeError("the launcher didn't say it was ready")
    setup = [e["setup"] for e in events if "setup" in e][-1]
    return {k: ready.get(k) for k in ("model", "where", "profile", "context", "chat_bits")} | {
        "retries": sum(e["event"] == "retry" for e in events), "command": setup.get("command"), "gave_up": setup.get("gave_up"),
        "cards": next((e["pc"].get("cards") for e in events if "pc" in e), None)}


NOISY = 1.5  # busy cores of other programs, above which a round doesn't count


def note(*words):
    print(*words, file=sys.stderr, flush=True)


def available_kib():
    if WINDOWS:
        return windows.available_kib()
    with open("/proc/meminfo") as f:
        return next(int(line.split()[1]) for line in f if line.startswith("MemAvailable"))


def card_bytes():
    """Memory in use on the biggest AMD card, or the NVIDIA one on Windows. 0 without one."""
    if WINDOWS:
        return windows.card_bytes()
    cards = []
    for path in glob.glob("/sys/class/drm/card*/device/mem_info_vram_total"):
        with open(path) as total, open(path.replace("total", "used")) as used:
            cards.append((int(total.read()), int(used.read())))
    return max(cards)[1] if cards else 0


def resident_kib(pid):
    if WINDOWS:
        return windows.resident_kib(pid)
    with open(f"/proc/{pid}/status") as f:
        return next((int(line.split()[1]) for line in f if line.startswith("VmRSS")), 0)


def busy_seconds():
    """Processor seconds everything has used since the computer started."""
    if WINDOWS:
        return windows.busy_seconds()
    with open("/proc/stat") as f:
        user, nice, system, _, _, irq, softirq, steal = (int(x) for x in f.readline().split()[1:9])
    return (user + nice + system + irq + softirq + steal) / os.sysconf("SC_CLK_TCK")


def process_seconds(pid):
    if WINDOWS:
        return windows.process_seconds(pid)
    with open(f"/proc/{pid}/stat") as f:
        # The name, in parentheses, can hold spaces.
        own = f.read().rsplit(")", 1)[1].split()
    return (int(own[11]) + int(own[12])) / os.sysconf("SC_CLK_TCK")


class Memory(threading.Thread):
    """The most memory a server takes, in GiB, sampled twice a second,
    or every two seconds on Windows, where each look at the card starts a program.

    ram is the larger of the server's own resident memory, model file pages
    included, and what the computer had less of, which counts memory the
    graphics driver pins for the card.
    """

    def __init__(self):
        super().__init__(daemon=True)
        self.pid, self.done = None, threading.Event()
        self.before, self.card_before = available_kib(), card_bytes()
        self.ram = self.card = 0

    def run(self):
        while not self.done.wait(2 if WINDOWS else 0.5):
            resident = 0
            try:
                resident = resident_kib(self.pid)
            except OSError:
                pass
            self.ram = max(self.ram, resident, self.before - available_kib())
            self.card = max(self.card, card_bytes() - self.card_before)

    def result(self):
        self.done.set()
        self.join()
        return {"ram_gib": round(self.ram / 2**20, 1), "card_gib": round(self.card / 2**30, 1)}


class Others:
    """How many processor cores everything but the server keeps busy."""

    def __init__(self, pid):
        self.pid = pid
        self.start = self.read()

    def read(self):
        return time.time(), busy_seconds(), process_seconds(self.pid)

    def cores(self):
        seconds, busy, own = (b - a for a, b in zip(self.start, self.read()))
        return round(max(0.0, (busy - own) / seconds), 1)


def quiet(last_hour):
    """Wait on Windows for ten minutes in a row with under 1.5 cores and 10% of
    the card in use. False if they don't come in two hours, or before last_hour
    o'clock in Juneau."""
    windows.stay_awake()
    calm = 0
    for _ in range(120):
        if time.gmtime(time.time() - 9 * 3600).tm_hour >= last_hour:
            return False
        before, card = busy_seconds(), []
        for _ in range(6):
            time.sleep(10)
            card.append(windows.card_busy())
        cores = (busy_seconds() - before) / 60
        calm = calm + 1 if cores < 1.5 and sum(card) / 6 < 10 else 0
        if calm == 10:
            return True
    return False


def right(case, answer):
    """Whether an answer to a reasoning case is right, as reasoning_test.go has it."""
    marks = list(re.finditer(r"final answer\s*[:：]?", answer, re.I))
    final = answer[marks[-1].end():].strip(" *_:").strip() if marks else (answer.strip().split("\n") or [""])[-1].strip()
    at = re.search(case["answer"], final, re.I)
    wrong = case.get("wrong") and re.search(case["wrong"], final, re.I)
    return bool(at) and not (wrong and wrong.start() < at.start())


def reasoning():
    """How many of the reasoning set's questions come out right."""
    with open(REASONING) as f:
        questions = json.load(f)["cases"]
    missed = []
    for q in questions:
        text, _ = ask(q["message"] + "\n\nGive your final answer on the last line, as: Final answer: …", 1000)
        if not right(q, text):
            missed.append(q["id"])
    return {"right": len(questions) - len(missed), "of": len(questions), "missed": missed}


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
    """Measure one case once. True if it failed or other programs disturbed it."""
    noisy = True
    note(f"== {device}, round {round_}: {name}")
    row = {"device": device, "round": round_, "case": name}
    launcher = server == LAUNCHER
    where = ["--json", "--no-browser"] if launcher else ["--host", "127.0.0.1"]
    logs = [LOG, LAUNCHER_LOG] if launcher else [LOG]
    if launcher and os.path.exists(LAUNCHER_LOG):
        os.remove(LAUNCHER_LOG)
    memory = Memory()
    with open(LOG, "w") as log:
        p = subprocess.Popen([server, *args, *where, "--port", str(PORT)], stdin=subprocess.DEVNULL, stdout=log, stderr=log, start_new_session=not WINDOWS)
        memory.pid = p.pid
        memory.start()
        try:
            started = time.time()
            if not wait(p, 1200):
                raise RuntimeError("the server didn't start")
            row["load_seconds"] = round(time.time() - started, 1)
            pid = p.pid
            if launcher:
                pid = memory.pid = engine_pid(p.pid)
                print(json.dumps({**row, "prompt": "setup", **launched()}), flush=True)
            # Unmeasured answers first: a model bigger than the memory at hand
            # is still being read from disk for a while, and the expert cache
            # starts empty.
            for prompt in PROMPTS.values():
                ask(prompt, 300)
            if device != "cpu" and memory.card < 2**30:
                raise RuntimeError("the model isn't on the card")
            others = Others(pid)
            for kind, prompt in PROMPTS.items():
                text, t = ask(prompt, 300)
                print(json.dumps({**row, "prompt": kind, "tokens": t["predicted_n"], "write": t["predicted_per_second"], "text": text}), flush=True)
            _, t = ask(LONG, 16)
            print(json.dumps({**row, "prompt": "long", "tokens": t["prompt_n"], "read": t["prompt_per_second"]}), flush=True)
            busy = others.cores()
            noisy = busy > NOISY
            print(json.dumps({**row, "prompt": "memory", **memory.result(), "others": busy}), flush=True)
            if round_ == 1:
                print(json.dumps({**row, "prompt": "reasoning", **reasoning()}), flush=True)
        except Exception as e:  # one case failing leaves the others to run
            note(f"failed: {e}")
            for path in filter(os.path.exists, logs):
                with open(path, errors="replace") as f:
                    note("".join(f.readlines()[-40:]))
            print(json.dumps({**row, "failed": str(e)}), flush=True)
        finally:
            memory.done.set()
            p.terminate()
            try:
                p.wait(60)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()
            if launcher:
                try:  # an engine it may have left
                    os.killpg(p.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
    for path in filter(os.path.exists, logs):
        with open(path, errors="replace") as f:
            lines = f.readlines()
        for line in lines:
            if any(w in line for w in ("expert cache", "MoE cache", "buffer size", "offloaded", "AIDEV_", "acceptance")):
                note("  " + line.rstrip()[:200])
    return noisy


TITLES = {"cpu": "Processor only", "gpu": "Graphics card (Vulkan)", "cuda": "NVIDIA card (CUDA)", "rocm": "Graphics card (ROCm)"}


def summary(path):
    """The results as Markdown tables."""
    with open(path) as f:
        rows = [json.loads(line) for line in f if line.startswith("{")]
    mean = lambda xs: sum(xs) / len(xs)
    for device in dict.fromkeys(r["device"] for r in rows):
        mine = [r for r in rows if r["device"] == device]
        names = dict.fromkeys(r["case"] for r in mine)
        print(f"\n### {TITLES[device]}\n")
        print("| Setup | Writes, tokens/s | Each round | Reads, tokens/s | Memory, GiB | Card memory, GiB | Reasoning, right | Loads, s | Same text as llama.cpp | Other programs, busy cores |")
        print("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
        first = {}  # each setup's answers in its first round
        for r in mine:
            if "text" in r:
                first.setdefault(r["case"], {}).setdefault(r["prompt"], r["text"])
        for name in names:
            of = [r for r in mine if r["case"] == name]
            # Speeds come from the quiet rounds, if there are any.
            loud = {r["round"] for r in of if r.get("others", 0) > NOISY}
            if {r["round"] for r in of if "others" in r} - loud:
                of = [r for r in of if r["round"] not in loud or "right" in r]
            good = [r for r in of if "write" in r]
            if not good:
                print(f"| {name} | failed | | | | | | | | |")
                continue
            rounds = {}
            for r in good:
                rounds.setdefault(r["round"], []).append(r["write"])
            reads = [r["read"] for r in of if "read" in r]
            used = [r for r in of if "ram_gib" in r]
            score = next((f"{r['right']} of {r['of']}" for r in of if "right" in r), "-")
            # Stock llama.cpp with the same model file.
            stock = next((n for n in first if n.startswith("llama.cpp") and name.startswith("aidevgen") and name.split(", ")[1] in n), None)
            same = f"{sum(first[stock].get(k) == v for k, v in first[name].items())} of {len(first[name])}" if stock else "-"
            # Where the launcher ran it, when that isn't where it was told to.
            place = next((r["where"] for r in of if r.get("prompt") == "setup"), None)
            moved = f" (ran on: {place})" if place and place != ("cpu" if device == "cpu" else "gpu") else ""
            failed = moved + " (a round failed)" if any("failed" in r for r in of) else moved
            busy = max((r["others"] for r in used), default=0)
            noisy = " (noisy)" if busy > NOISY else ""
            print(f"| {name}{failed}{noisy} | {mean([r['write'] for r in good]):.1f} | {', '.join(f'{mean(v):.1f}' for v in rounds.values())} "
                  f"| {f'{mean(reads):.0f}' if reads else '-'} | {max((r['ram_gib'] for r in used), default=0):.1f} "
                  f"| {max((r['card_gib'] for r in used), default=0):.1f} | {score} | {mean([r['load_seconds'] for r in good]):.0f} | {same} "
                  f"| {busy:.1f} |")


if __name__ == "__main__":
    if sys.argv[1] == "summary":
        summary(sys.argv[2])
    elif sys.argv[1] == "quiet":
        sys.exit(0 if quiet(int(sys.argv[2])) else 3)
    elif sys.argv[1] == "choices":  # what the launcher says of this computer
        link_models()
        print(subprocess.run([LAUNCHER, "--dothemath", *sys.argv[2:]], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True).stdout)
    elif sys.argv[1] == "look":  # that this computer's readings work
        print(json.dumps({"available_gib": round(available_kib() / 2**20, 1), "card_used_gib": round(card_bytes() / 2**30, 1),
                          "own_mib": resident_kib(os.getpid()) // 1024, "own_seconds": process_seconds(os.getpid()),
                          "busy_seconds": round(busy_seconds())}))
    else:
        if WINDOWS:
            windows.stay_awake()
        device, threads, cache_mib, rounds = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
        profiles = sys.argv[5:] == ["profiles"]
        if profiles:
            link_models()
        todo = (profile_cases if profiles else cases)(device, threads, cache_mib)
        if device != "cpu":
            found = subprocess.run([AIDEVGEN if device == "rocm" else STOCK, "--list-devices"], capture_output=True, text=True)
            note(found.stdout + found.stderr)
        loud = {case[0]: True for case in todo}
        for n in range(1, rounds + 3):
            if n > rounds:
                todo = [case for case in todo if loud[case[0]]]
            for case in todo if n % 2 else todo[::-1]:
                noisy = run(device, n, *case)
                loud[case[0]] = loud[case[0]] and noisy
