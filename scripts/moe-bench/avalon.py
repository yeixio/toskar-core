"""Avalon's own cases on the rig (#1138), run by the MoE bench workflow inside
the image it built Avalon in. Each server is started, measured, and stopped:

  check    fails, with what the server said, when it's too slow to measure
  long     32k filled at a 32k window, and 131k and 250k filled at 256k
  memory   a short prompt, a 19k one, and a short one again; the workflow
           holds the container to 14 or 28 GB for it
  gsm8k    the first 200 problems of GSM8K's test set, as Avalon's README does
  serve    answers for Toskar's quality set on port 8080, and starts the
           server again when it dies, so one crash doesn't fail every case
           after it. What the server said goes to AVALON_OUT

Usage: avalon.py CASE LABEL PROBLEMS_DIR, and one JSON object a line comes out.
"""

import json
import os
import re
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

MODEL = "/models/avalon/Qwen3.8-Flash-Next-Avalon-IQ3KS-00001-of-00033.gguf"
DRAFT = "/models/avalon/MTP/mtp-Qwen3.8-Flash-Next-shared-IQ3K-IQ4NL-FR65k.gguf"
URL = "http://127.0.0.1:8080"
ASK = "\n\nExplain, step by step, how a hash map handles collisions, and when to choose one over a balanced tree.\n"


def post(path: str, body: dict, timeout: int = 900) -> dict:
    req = urllib.request.Request(URL + path, json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as res:
        return json.load(res)


def start(window: int, draft: bool, port: int = 8080, log_file: str = "/tmp/server.log") -> subprocess.Popen:
    args = ["/src/build/bin/llama-server", "--host", "127.0.0.1", "--port", str(port), "-m", MODEL, "-c", str(window)]
    args += ["-b", "9536", "-ub", "9536", "-fa", "on", "-ctk", "q8_0", "-ctv", "q4_0", "--jinja", "--parallel", "1"]
    if draft:
        args += ["-md", DRAFT, "--spec-type", "draft-mtp", "--spec-draft-n-max", "2", "-ubd", "256", "-ctkd", "q8_0", "-ctvd", "q8_0"]
    with open(log_file, "w") as log:
        server = subprocess.Popen(args, stdout=log, stderr=subprocess.STDOUT)
    for _ in range(900):
        if server.poll() is not None:
            break
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/health", timeout=5):
                return server
        except (urllib.error.URLError, OSError):
            time.sleep(2)
    server.kill()
    print(Path(log_file).read_text(errors="replace")[-4000:], file=sys.stderr)
    sys.exit("the server didn't start")


def stop(server: subprocess.Popen) -> None:
    server.terminate()
    try:
        server.wait(60)
    except subprocess.TimeoutExpired:
        server.kill()


# Its README has 49 with little memory, and the rig measured 72 and up. Below it, the server isn't using
# the card, or its expert cache.
TOO_SLOW = 20
TELLING = re.compile(r"rocm|hip|device|offload|expert|buffer size|error|fail|warn", re.IGNORECASE)


def check(label: str, _folder: str) -> None:
    server = start(32768, True)
    speeds = [answer(label, "check", ASK, 128) for _ in range(3)]
    stop(server)
    said = [line[:300] for line in Path("/tmp/server.log").read_text(errors="replace").splitlines() if TELLING.search(line) and "host avail" not in line]
    print("\n".join(said[:80]), file=sys.stderr)
    if max(speeds) < TOO_SLOW:
        sys.exit(f"{max(speeds)} tokens a second at best, and it takes {TOO_SLOW} to be worth measuring")


def problems(folder: str, name: str) -> list[dict]:
    return [json.loads(line) for line in (Path(folder) / name).read_text().splitlines() if line.strip()]


def filler(folder: str, tokens: int) -> list[int]:
    """Text that doesn't repeat itself, cut to a number of tokens: guessing
    ahead would look better than it is on a page said over and over."""
    text = "\n\n".join(p["question"] + "\n" + p["answer"] for p in problems(folder, "train.jsonl"))
    ids = post("/tokenize", {"content": text})["tokens"]
    if len(ids) < tokens:
        sys.exit(f"only {len(ids)} tokens of text, not {tokens}")
    return ids[:tokens] + post("/tokenize", {"content": ASK})["tokens"]


def answer(label: str, case: str, prompt, n: int = 512) -> float:
    row = {"engine": label, "case": case}
    try:
        t = post("/completion", {"prompt": prompt, "n_predict": n, "ignore_eos": True, "temperature": 0, "cache_prompt": False})["timings"]
        row |= {
            "prompt_tokens": t["prompt_n"],
            "prompt_per_second": round(t["prompt_per_second"], 1),
            "tokens_per_second": round(t["predicted_per_second"], 1),
        }
    except (urllib.error.URLError, OSError, KeyError) as err:
        row["error"] = str(err)
    print(json.dumps(row), flush=True)
    return row.get("tokens_per_second", 0.0)


def long(label: str, folder: str) -> None:
    for window, filled in ((32768, 32000), (262144, 131000), (262144, 250000)):
        for draft in (False, True):
            server = start(window, draft)
            name = label + (", MTP" if draft else "")
            answer(name, "warm-up", ASK)
            prompt = filler(folder, filled)
            for _ in range(2):
                answer(name, f"{filled // 1000}k filled", prompt)
            stop(server)


def memory(label: str, folder: str) -> None:
    server = start(32768, True)
    for _ in range(2):
        answer(label, "warm-up", ASK)
    for _ in range(3):
        answer(label, "short", ASK)
    answer(label, "19k filled", filler(folder, 19000))
    for _ in range(2):
        answer(label, "short, after 19k", ASK)
    stop(server)


NUMBER = re.compile(r"-?\d[\d,]*(?:\.\d+)?")


def last_number(text: str) -> float | None:
    found = NUMBER.findall(text)
    return float(found[-1].replace(",", "")) if found else None


def gsm8k(label: str, folder: str) -> None:
    server = start(32768, True)
    right, cut, asked, began = 0, 0, 0, time.time()
    for p in problems(folder, "test.jsonl")[:200]:
        want = last_number(p["answer"].split("####")[-1])
        prompt = p["question"] + "\n\nWork it out, then end with a line that has only the number."
        try:
            choice = post(
                "/v1/chat/completions",
                {"messages": [{"role": "user", "content": prompt}], "temperature": 0, "max_tokens": 4096},
            )["choices"][0]
        except (urllib.error.URLError, OSError, KeyError) as err:
            print(f"a problem failed: {err}", file=sys.stderr)
            continue
        asked += 1
        cut += choice.get("finish_reason") == "length"
        right += last_number(choice["message"].get("content") or "") == want
    stop(server)
    print(json.dumps({"engine": label, "case": "GSM8K", "right": right, "asked": asked, "cut_off": cut, "minutes": round((time.time() - began) / 60)}))


def serve(_label: str, _folder: str) -> None:
    lock = threading.Lock()
    runs = 0
    server = None

    def running() -> None:
        """The server, started for the first time or after it died."""
        nonlocal runs, server
        with lock:
            if server is not None:
                try:
                    code = server.wait(3)  # a dying one can take a moment
                except subprocess.TimeoutExpired:
                    return
                print(f"the server died with {code}, crash {runs}", flush=True)
            runs += 1
            server = start(32768, True, 8081, os.path.join(os.environ.get("AVALON_OUT", "/tmp"), f"server-{runs}.log"))

    class Relay(BaseHTTPRequestHandler):
        def relay(self) -> None:
            body = self.rfile.read(int(self.headers.get("Content-Length") or 0)) or None
            for attempt in (1, 2):
                req = urllib.request.Request(f"http://127.0.0.1:8081{self.path}", body, {"Content-Type": "application/json"}, method=self.command)
                try:
                    with urllib.request.urlopen(req, timeout=900) as res:
                        code, kind, answer = res.status, res.headers.get("Content-Type", ""), res.read()
                except urllib.error.HTTPError as err:
                    code, kind, answer = err.code, "application/json", err.read()
                except OSError as err:
                    code, kind, answer = 502, "text/plain", str(err).encode()
                    if attempt == 1:
                        running()
                        continue
                break
            self.send_response(code)
            self.send_header("Content-Type", kind)
            self.send_header("Content-Length", str(len(answer)))
            self.end_headers()
            self.wfile.write(answer)

        do_GET = do_POST = relay

        def log_message(self, *_args) -> None:
            pass

    running()
    ThreadingHTTPServer(("0.0.0.0", 8080), Relay).serve_forever()


if __name__ == "__main__":
    {"check": check, "long": long, "memory": memory, "gsm8k": gsm8k, "serve": serve}[sys.argv[1]](sys.argv[2], sys.argv[3])
