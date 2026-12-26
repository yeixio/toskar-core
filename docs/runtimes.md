# Runtimes

A runtime adapter starts and stops a model and reports whether it is installed. Adapters register in-process. The interface is `pkg/pluginapi.Runtime`.

## llamacpp

| | |
| --- | --- |
| Id | `llamacpp` |
| Display name | llama.cpp (llama-server) |
| Model format | GGUF |
| Install | `POST /api/v1/runtimes/llamacpp/install`, or the web UI |

Install looks up recent GitHub releases of `ggml-org/llama.cpp` and downloads one archive whose name matches this host:

| Host | Asset name contains |
| --- | --- |
| macOS arm64 | `bin-macos-arm64` |
| macOS amd64 | `bin-macos-x64` |
| Linux amd64 | `bin-ubuntu-vulkan-x64` with a usable GPU, `bin-ubuntu-x64` otherwise |
| Linux arm64 | `bin-ubuntu-arm64` |
| Windows amd64 | `bin-win-vulkan-x64` with a usable GPU, `bin-win-cpu-x64` otherwise |
| anything else | the GOOS-GOARCH pair, which usually fails the lookup |

The binary is stored under the data directory `runtimes/llamacpp/` unless a macOS build finds a `llama-server` placed beside the daemon. A usable GPU is a Vulkan loader that finds a graphics card (`vulkaninfo`, or the loader, a GPU driver, and a detected card). A CPU install on a computer where the Vulkan build would run is replaced at the next start with no model running. Capability reporting lists `cpu` and the GPU backends of the installed build (`metal` on macOS, `vulkan` when the Vulkan build is installed). ROCm is a name the hardware inventory can attach to a GPU it sees; it isn't a separate installer path. Whether a running model is actually on the GPU is read from llama-server's log; see [GPU acceleration](gpu.md).

### The CUDA build, for models bigger than an NVIDIA card

A model that fits an NVIDIA card runs about as fast on Vulkan as on CUDA. One split between the card and system memory doesn't: on a 16 GB laptop card, Qwen 3.6 35B-A3B read 1.7 times and wrote 1.5 times as fast on CUDA (#1200). So on 64-bit Intel and AMD computers running Linux or Windows, the first time a chat model starts whose files, plus 1 GB, are bigger than the NVIDIA cards' memory:

1. It starts on the Vulkan build as before, and Toskar downloads llama.cpp's CUDA build and NVIDIA's libraries for it in the background: about 700 MB, into `runtimes/llamacpp-cuda/<release>/`. It needs 5 GB of free disk space.
2. From its next start, that model, and any other that doesn't fit, runs on the CUDA build. Every other model stays on Vulkan.
3. When the CUDA build can't load a model, it starts on Vulkan instead, and stays there until there's another CUDA release here or Toskar restarts.

`nvidia-smi` says which CUDA build runs: CUDA 12 from driver 528, or CUDA 13 from driver 580 for cards CUDA 12's build doesn't cover, such as an RTX 50 card on Windows. With neither, everything stays on Vulkan. A CUDA build is replaced once it's 30 days old, or when a model needs a newer one, and the download is listed in What left this computer. Turning off automatic updates for llama.cpp in Settings › About › Dependencies stops the download; a CUDA build already here is still used. To remove it, delete the `llamacpp-cuda` folder.

### Which release

It takes the newest release with that build, unless a release is held back. Each night the [llama.cpp canary](../tests/canary/README.md) checks that the newest release computes what a known-good one does, on Metal, Vulkan and the CPU. When one doesn't, it names that release in [runtimes/llama-cpp.json](../runtimes/llama-cpp.json) on main, and installs take the newest release before it until a newer one passes (#833). Install reads that file first; when it can't, it installs the newest release, as before holds.

On a Mac App Store build, the sandbox cannot `fork` a binary downloaded into the container. Those builds are expected to ship a signed `llama-server` next to the daemon. That packaging is outside this repository.

### Installing llama-server by hand

When the install can't find a build for this computer, or can't reach GitHub, the error says which build it looked for, which releases it checked, and the HTTP status GitHub answered (#64). A `403` or `429` from GitHub is its rate limit for asking without signing in: try again in an hour. Otherwise, install llama-server yourself:

1. Get `llama-server` for this computer: build llama.cpp from source (`cmake -B build && cmake --build build --config Release -t llama-server`), or download the release archive for your system from github.com/ggml-org/llama.cpp/releases.
2. Put `llama-server` (`llama-server.exe` on Windows) and the libraries that came with it in the data directory's `runtimes/llamacpp/` folder. The error names the exact folder.
3. On macOS and Linux, make it runnable: `chmod +x runtimes/llamacpp/llama-server`.
4. Start a model. Toskar finds it there and doesn't download another.

## mlx

| | |
| --- | --- |
| Id | `mlx` |
| Display name | MLX |
| Model format | Apple's MLX: a folder with `config.json`, a tokenizer, and safetensors weights |
| Runs on | Macs with Apple silicon |
| Install | By itself, when the first MLX model starts |

llama.cpp runs GGUF files everywhere, and on a Mac this adapter runs models in Apple's MLX format, downloaded by Toskar (#1709) or already here from LM Studio and mlx-lm (#72). Toskar picks the runtime by the model's format, so chat, tools, Auto, always-running models, and Performance use either the same way.

- **Finding models:** Models › Add a model › From another app lists the MLX models in LM Studio's folder, in Hugging Face's cache (`~/.cache/huggingface/hub`, or where `HF_HOME` or `HF_HUB_CACHE` puts it), and in Toskar's own models folder. They're used where they are. A folder is listed once all its weights are there and each file is as long as its header says. A folder with weights in PyTorch's format isn't an MLX model.
- **Downloading models:** on a Mac that runs them, Models › Browse all models lists MLX models among the GGUF ones, and Add a model › From a link takes a model's Hugging Face page, such as `https://huggingface.co/mlx-community/Qwen3-8B-4bit`. Toskar reads the model's `config.json` first, and refuses one it can't run before downloading it. Its settings, tokenizer, chat template, and `model*.safetensors` files go into `<id>.mlx` in the models folder once all are here, the weights checked against their SHA-256. Programs in the repository are never downloaded. A download that stopped goes on without the files it finished.
- **What runs them:** `mlx-lm`'s own server, one process for each model, on 127.0.0.1. It's installed in its own Python environment, `runtimes/python/envs/mlx`, at a version that comes with each Toskar release. `internal/runtimes/mlx/serve.py` makes it answer as llama-server does: `/props`, `/tokenize`, thinking as `reasoning_content`, and timings. It fetches nothing, refuses requests from web pages and ones that name another model, never runs a program a model's folder brings, and ends when Toskar does.
- **The window** is the one Toskar picks for the model, as with llama.cpp. MLX's memory grows with the chat, up to that window, instead of being taken at the start.
- **Which models:** the architectures this mlx-lm runs, in `internal/mlxmodel/architectures.txt`, except gpt-oss: mlx-lm's server doesn't take its thinking apart from its answer. The list says so beside a model that can't run, and why.
- **Answers held to a JSON schema** work as with llama.cpp (#1709): `serve.py` rules out, before each token, those that can't go on such an answer, with [llguidance](https://github.com/guidance-ai/llguidance) (MIT). Thinking and tool calls come before the answer and aren't held. When a model's tokenizer can't be read for it, the answer isn't held, and Toskar checks it as it does any other.
- **What doesn't work with them yet:** pictures, a trained AI's adapters, and guessing ahead with a draft model. The store's front page lists GGUF models only. Embedding and reranking models stay GGUF.
- **On other computers,** and in the Mac App Store's copy, which can't install Python packages, an MLX model is listed with the reason and can't be added.

To test `serve.py` on any computer mlx-lm installs on, set `TOSKAR_TEST_MLX_PYTHON` to that Python and `TOSKAR_TEST_MLX_MODEL` to a model's folder, and run `go test ./internal/runtimes/mlx -run Serve`.

## Python environments in sandboxed builds

Training (MLX on Apple Silicon, PyTorch on NVIDIA GPUs) and text recognition for scanned PDFs run in Python environments. The daemon normally installs them under `runtimes/python` on first use: it downloads `uv`, a private Python, and pinned packages. A sandboxed app cannot run any of that.

The daemon knows it is sandboxed when macOS sets `APP_SANDBOX_CONTAINER_ID`, or when its home folder or data folder is inside an app container (`~/Library/Containers/<bundle id>/Data`). The app's daemon doesn't always see the variable, so the folder check covers it. `TOSKAR_SANDBOXED=1` simulates this for testing. When sandboxed:

- **No downloads:** it never downloads or installs a Python environment.
- **Bundled environments are used:** a current environment found in a `python` folder beside the daemon executable is used instead.
- **Training without a bundle:** the trainer is reported as unavailable on this computer, with the reason, in `GET /training/backends`, the training plan, and the capabilities a paired computer sees. Norn chooses an eligible paired computer running Toskar Core instead, and a paired computer that is sandboxed refuses runs it cannot do.
- **Read aloud without a bundle:** speech is reported as unavailable, and the app reads answers with the device's own voices instead.
- **MLX models without a bundle:** they're listed, but can't be added.
- **Scanned PDFs without a bundle:** a scanned PDF fails with "text recognition is not included in this copy of Toskar". PDFs with a text layer are read as usual.

To bundle an environment, run `toskar -python-envs`. It prints each environment as JSON: `name`, `python` version, `requirements`, `install_args`, `no_deps`, and `marker`. For each one you want to ship:

1. Create `python/<name>/` beside the daemon, with a virtual environment of that Python version, for example `uv venv --python 3.12 python/<name>`.
2. Install the `requirements` with the `install_args`, and with `--no-deps` when `no_deps` is true, for example `uv pip install --python python/<name>/bin/python …`.
3. Write `marker` exactly, byte for byte, to `python/<name>/.yggdrasil-requirements`. The daemon uses the environment only when the marker matches what this daemon version expects, so a bundle built for another version is ignored.
4. Sign every executable and native library in the folder with the app.

## external-openai

| | |
| --- | --- |
| Id | `external-openai` |
| Display name | External OpenAI-compatible |

This adapter does not download a runtime. It connects to an OpenAI-compatible server you set up: `external_openai_url` in the configuration, or Settings → External server (advanced mode), with an optional API key kept in `secrets/external-openai.key`.

- **Models:** the server's models (`GET /v1/models`) appear in the model list as `ext:<name>`, marked external, for a chat to choose. The Models page lists them separately; they can't be installed, started, or removed here.
- **Chats:** a chat that chooses one sends its messages to `POST /v1/chat/completions` with the model's name and the key, streams the reply, and records it in What left this computer.
- **Never automatic:** Auto, fallback, and the default model never pick an external model. A profile that turns web search off, and a chat using memories or knowledge marked This computer only, refuse it with `EXTERNAL_OFFLINE_PROFILE` or `EXTERNAL_LOCAL_ONLY`.
- **Errors:** a refused key or an unreachable server is `EXTERNAL_FAILED`, with the server's reason.

See [privacy.md](privacy.md).

## Adding an adapter

Implement the runtime interface, register it where the app constructs the runtime registry, and cover detection plus start/stop with tests. Open a runtime request or a pull request using the forms in `.github/`. Licensing of the upstream runtime should be compatible with shipping and downloading it. Code contributions are covered by the [Toskar Contributor License Agreement](../CLA.md).
