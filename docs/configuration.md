# Configuration

Toskar Core is configured in three places:

- **`config.json`** in the data directory: where the daemon listens, where it keeps files, and how it finds other computers. It is read at startup.
- **Environment variables** (`TOSKAR_*`) override some `config.json` values. They are meant for containers and scripted nodes. Each also works under its name from before the rename, `YGGDRASIL_*`, such as `YGGDRASIL_API_PORT`; when both are set, `TOSKAR_*` wins.
- **Settings** are stored in the database and changed in the app or through `PATCH /api/v1/settings`. Most take effect at once.

## Data directory

| OS | Default |
| --- | --- |
| macOS | `~/Library/Application Support/Toskar` |
| Windows | `%LOCALAPPDATA%\Toskar` |
| Linux | `$XDG_DATA_HOME/toskar`, or `~/.local/share/toskar` |

An install from before the rename to Toskar keeps its `Yggdrasil` folder (`yggdrasil` on Linux) and its `yggdrasil.db`: when that folder exists and the Toskar one has no `config.json`, it is used as it is, and nothing is moved.

Start the daemon with `-data-dir <path>` to use another directory, such as a second daemon for testing. A `config.json` that does not set `data_dir` belongs to the directory it is in. `toskarctl paths` prints the default paths.

What lives there:

| Path | Contents |
| --- | --- |
| `config.json` | The values below. Written with mode `0600`. |
| `toskar.db` | SQLite: models, profiles, chats, memories, settings, automations, specialized AIs and their examples, knowledge indexes and vectors, run records, notifications, API key hashes, paired computers. |
| `models/` | Installed GGUF model files, and image and video models in `models/images/` and `models/video/`, one folder per model. |
| `runtimes/llamacpp/` | `llama-server` and the other llama.cpp programs. |
| `runtimes/python/` | `uv`, a private Python, and the environments for training (`envs/trainer-mlx`, `envs/trainer-peft`), text recognition (`envs/ocr`), running code (`envs/code`), and speech (`envs/speech`), each installed the first time it is needed. |
| `runtimes/sdcpp/` | stable-diffusion.cpp, one folder per release, installed by image generation setup. |
| `runtimes/speech/` | Downloaded Whisper models (`whisper/`) and Piper voices (`voices/`), Hugging Face's own logs and caches (`hf/`), and each speech job's files (`jobs/`, removed when the job ends). |
| `artifacts/` | Files attached to chats and files the assistant made, one folder per chat. |
| `knowledge/` | Copies of pasted and uploaded knowledge, and `ocr-cache/` (recognized text of scanned PDFs). |
| `training/` | Trained adapters (`adapters/`), exported GGUF files (`exports/`), job working files (`jobs/`, removed when a job ends), and downloaded training weights (`hf-cache/`). |
| `code-runs/` | Each code run's working folder, deleted when the run ends. |
| `browser/` | Each chat's temporary browser profile, deleted when its browser closes. |
| `image-jobs/`, `video-jobs/` | Each image's or clip's working files, deleted when it is made. |
| `logs/` | `daemon.log` (JSON) and llama-server logs. Also `running.json` (there while Toskar runs), `crash.trace` (where a crash happened), and `last-stop.json` (the last unexpected stop, until dismissed). |
| `secrets/` | This computer's identity (`node-<id>.key`, `.pub`), and credentials: `connector-<service>.json`, `mcp-<source>.json`, `knowledge-<source>`, `notify-<destination>`. Directory mode `0700`, files `0600`. |

## `config.json`

| Key | Default | Meaning |
| --- | --- | --- |
| `data_dir` | the directory the file is in | Root of the paths below |
| `db_path` | `<data_dir>/toskar.db` (or an existing `yggdrasil.db`) | SQLite database |
| `models_dir` | `<data_dir>/models` | Model files |
| `runtimes_dir` | `<data_dir>/runtimes` | Runtime binaries and Python environments |
| `logs_dir` | `<data_dir>/logs` | Log files |
| `web_ui_dir` | empty | A built web UI to serve instead of the bundled one, such as `web/dist` in a clone |
| `web_ui_enabled` | `true` | Serve the web UI at `/` |
| `ollama_port` | `false` | Also serve Ollama's API on port 11434 (#1396), for other devices too while local network access is on (#1463); set with `ollama_port_enabled` in settings |
| `api_host` | `127.0.0.1` | Address of the API and web UI. Any address other than loopback requires an API key (see [API](api.md#authentication)). |
| `api_port` | `7331` | Port of the API and web UI |
| `lan_api_enabled` | `false` | Set by **Local network access** in Settings › Network access. Turning it on sets `api_host` to `0.0.0.0` and needs an existing API key. |
| `internal_host` | `127.0.0.1` | Address of Bifrost, the computer-to-computer server. Discovery sets it to `0.0.0.0`. |
| `internal_port` | `7332` | Port of Bifrost |
| `discovery_enabled` | `true` | Advertise and find other computers on the local network over mDNS |
| `static_peers` | none | `host:7332` addresses to try when mDNS cannot see them, such as across Docker networks or a VPN |
| `advertise_host` | the first non-loopback IPv4 address | The address paired computers use to reach this one |
| `places_geocoder_url` | `https://nominatim.openstreetmap.org` | The Nominatim service places and routes use to find places and addresses |
| `places_overpass_url` | `https://overpass-api.de/api/interpreter` | The Overpass service for kinds of places near somewhere |
| `places_router_url` | `https://routing.openstreetmap.de` | The OSRM service for routes. Your own OSRM server is used as `/route/v1/{driving,foot,bike}/…`. |
| `external_openai_url` | none | An OpenAI-compatible server (OpenAI, vLLM, Ollama elsewhere…) whose models can be chosen for a chat. Its API key is `secrets/external-openai.key`. Set both on the Computers page, under Network & access → External server (advanced mode) or with `PUT /api/v1/external-server`. |
| `comfyui_url` | none | A ComfyUI (here or on another computer) whose saved workflows run as the `comfyui.run` tool. Its token, if it has one, is `secrets/comfyui.token`. Set both in Tools › Images and video › ComfyUI or with `PUT /api/v1/comfyui`. |
| `ratings_url` | `https://ratings.toskar.ai` | The community ratings service that shared ratings go to and the daily summary comes from |
| `ratings_summary_url` | the summary in `yeixio/toskar-model-data` | The public ratings summary used when the service cannot be reached |
| `node_name` | the host name | The name other computers see |
| `node_id` | generated | This computer's id. Do not copy it between computers. |

Restart the daemon after editing the file by hand. A changed `api_host` or `internal_host` also applies only after a restart, because the daemon keeps the socket it bound at startup.

## Environment variables

| Variable | Overrides | Notes |
| --- | --- | --- |
| `TOSKAR_API_HOST` | `api_host` | `0.0.0.0` makes the API reachable from other computers. The daemon will not start until a key exists or `TOSKAR_API_KEY` is set. |
| `TOSKAR_API_PORT` | `api_port` | |
| `TOSKAR_API_KEY` | | Stored, hashed, as an API key at startup if it is not already valid. |
| `TOSKAR_ADMIN_EMAIL`, `TOSKAR_ADMIN_PASSWORD_FILE` | | Together, add an Admin at startup when there is none yet (#592), so a fresh server can be set up without a browser. The password is read from the file, such as a mounted secret, not from the environment. `TOSKAR_ADMIN_USERNAME` is the name they sign in with (the address before `@` when it's unset) and `TOSKAR_ADMIN_NAME` their name (`Admin`). Once there's an Admin, these do nothing. A server reachable from other computers starts with them in place of `TOSKAR_API_KEY`. |
| `TOSKAR_INTERNAL_HOST` | `internal_host` | |
| `TOSKAR_INTERNAL_PORT` | `internal_port` | |
| `TOSKAR_NOTHING_LEAVES` | | `1`, `true`, `yes`, or `on` turns on **Nothing leaves this computer** (#232), and Settings can't turn it off: Toskar connects to no other computer but the allowed ones. See [Privacy](privacy.md#nothing-leaves-this-computer). |
| `TOSKAR_ALLOWED_ADDRESSES` | | Comma-separated names, IP addresses, and ranges Toskar may still connect to while `TOSKAR_NOTHING_LEAVES` is on, such as `nas.local,192.168.1.0/24`. |
| `TOSKAR_PLUGINS` | | `off` turns [plugins](mcp.md#which-plugins-may-run) off. Anything else is the list of the ones that may run, with semicolons between: publishers by name, and files by their SHA-256, such as `Acme, Inc.;sha256:9f86…`. Settings then shows it and can't change it. |
| `TOSKAR_KEEP_REASONING` | | Off when unset. Within one answer, a reasoning model's thinking before each tool call goes back with that step (#841): `field` sends it as the step's `reasoning_content`, for chat templates that render it; `inline` puts it before the step's call as text, for templates that drop it. Earlier answers never carry it. It's for comparing on the quality set before it's on by default. |
| `TOSKAR_DISCOVERY_ENABLED` | `discovery_enabled` | `1`, `true`, `yes`, or `on` turn it on; anything else turns it off. |
| `TOSKAR_STATIC_PEERS` | `static_peers` | Comma-separated `host:port` list |
| `TOSKAR_RELAY_URL` | | The relay access from anywhere uses when `remote_access.relay` is empty, instead of Toskar's, such as a developer's `relay.localhost:7472`. |
| `TOSKAR_RELAY_CA` | | A PEM file of certificates to trust for the relay, besides the system's, for a relay whose certificate an organization's own CA issued. |
| `TOSKAR_ADVERTISE_HOST` | `advertise_host` | |
| `TOSKAR_NODE_ID` | `node_id` | For containers with a fixed identity |
| `TOSKAR_NODE_NAME` | `node_name` | |
| `TOSKAR_WEB_UI_DIR` | `web_ui_dir` | |
| `TOSKAR_WEB_UI_ENABLED` | `web_ui_enabled` | |
| `TOSKAR_STUB_INFERENCE` | | Answers with a stub model instead of llama.cpp. For tests and the Docker cluster check only. |
| `TOSKAR_PPROF` | | Serves Go's live profiles at `http://<address>/debug/pprof/`, such as `127.0.0.1:6060`, for diagnosing memory or CPU use. Only a loopback address is accepted. Off when unset. |
| `TOSKAR_DESKTOP_NOTIFICATIONS` | | `shell` hands desktop notices to the desktop app as `notification.desktop` events instead of posting them from the daemon. The desktop app sets it on the daemon it starts, so its notices carry its name and icon and open the app when clicked. |
| `TOSKAR_KV_CACHE` | | A chat model's key/value cache is llama.cpp's default f16 for windows up to 32K, and q8_0 past it, which holds a window in about half the memory, with flash attention on (#962). `q8_0` or `q4_0` uses that type for every window, and `f16` keeps the default even past 32K. The Quality workflow's `kv_cache` input sets it. |
| `TOSKAR_SPECULATIVE` | | `off` starts chat models without speculative decoding. Otherwise a chat model that reads text only guesses ahead from text already in the chat (llama.cpp's `ngram-mod`), when the installed llama.cpp has it (#835). It needs no extra model or memory; answers that repeat or edit text from the chat come faster. |
| `TOSKAR_MTP` | | `on` lets a model with its own multi-token prediction head, such as Qwen 3.5 and 3.8's `-mtp` files, guess ahead with it (llama-server's `draft-mtp`) when it has no draft model and the installed llama-server has it (#956). Off by default: on Qwen 3.5 4B it was 38% faster on average, but changed 2 of 9 answers and cut one short. |
| `TOSKAR_UPDATE_CHECK` | | `off` stops the daily look for a newer version, whatever the setting says. The desktop app sets it on the service it starts, because it updates with the app. |
| `TOSKAR_SANDBOXED` | | `1` behaves as if the daemon ran in the macOS App Sandbox (see [Runtimes](runtimes.md#python-environments-in-sandboxed-builds)). For testing. |

`toskarctl` reads two more: `TOSKAR_URL` (the daemon address, default `http://127.0.0.1:7331`) and `TOSKAR_API_KEY` (sent as the bearer token). See [CLI](cli.md).

## Settings

Settings are stored in `toskar.db`. The app's Settings page shows them, and `GET /api/v1/settings` returns them together with the read-only paths, addresses, and node identity above.

| Setting | Default | Meaning |
| --- | --- | --- |
| `ui_locale` | empty | **App language**, as a BCP 47 tag such as `es` or `pt-BR`. Empty follows each device's system language. The web UI, the desktop app, and the iPhone app read it, so they agree. `en-XA` is the pseudo-locale for testing translations. |
| `assistant_language_mode` | `auto` | **Assistant language**: the language answers are written in. `auto` answers in the language you write in, or the conversation's for a short message; `app` answers in the App language; `language` answers in `assistant_language`. A language asked for in a message, such as "answer in English", always wins. Detection runs on this computer. |
| `assistant_language` | empty | The language answers are written in with `assistant_language_mode` `language`, as a BCP 47 tag such as `de`. |
| `advanced_mode` | `false` | Shows model IDs, API details, per-tool permissions, and run details |
| `model_lifecycle` | `automatic` | `automatic` unloads models that sit idle; `manual` leaves them loaded until you stop them |
| `idle_unload_minutes` | `15` | Minutes before an idle model is unloaded; `0` never unloads. Settings calls it **Keep models ready** (15 minutes, 1 hour, 4 hours, or Until I stop them). A model the phone, tablet, watch, car, or TV app used or warmed up in the last hour stays loaded regardless, so the next question from that device starts at once (#498). |
| `main_model_ready` | `""` | How the main chat model (the one a new chat on the default profile uses) stays ready (#1472). `always` keeps it running, as **Always running** on the Models page does. `managed` and `""` (nobody has chosen yet) keep it loaded and load it when Toskar starts while it needs at most half of this computer's memory; a bigger one is unloaded when idle like the rest. Until an Admin chooses, chat shows a card that asks. Settings calls it **Main chat model**. The web UI and the desktop app warm the model up when a chat opens and when someone starts typing. |
| `main_chat_model` | Auto | Which model is the main chat model (#1481): an installed chat model's id, or `""` for Auto. It's saved as the Fast model of the profile new chats use, so the Profiles page shows the same choice. Settings › Models & AI picks it without Advanced mode, and the card in chat has **Change**. With `main_model_ready` set to `always`, the new model is kept running instead of the old one. |
| `step_aside` | `true` | **Step aside for games**: unload models from this computer's graphics card while a game or another program is using it, and answer from another computer or the processor (#1363). See [Stepping aside](gpu.md#stepping-aside-for-games). Does nothing on a Mac or without a graphics card of its own. |
| `nearby_downloads` | `true` | **Copy models from your other computers**: copy a model from a joined computer on the local network that has it, checked against its published SHA-256, and let those computers copy this one's (#1084). See [copying models](clustering.md#copying-models-between-computers). |
| `keep_running_in_background` | `false` | Keep the daemon running when the desktop window closes. Saving a schedule turns it on. |
| `launch_at_login` | `false` | Start the desktop app at sign-in |
| `default_profile_id` | empty | Profile new chats start with, in the apps and for a chat the API starts without one. Empty, or a profile that's gone, is General Assistant. Setting one that doesn't exist answers `PROFILE_NOT_FOUND` |
| `default_execution` | `automatic` | **Run chats on**: `automatic` (Norn picks a computer), `local` (this computer), or `ask` (ask each time) |
| `download_behavior` | `ask` | `ask` before downloading a model, or `automatic` |
| `model_storage_limit_gb` | `0` | Most disk space models may use; `0` is unlimited |
| `save_chat_history` | `true` | Keep chats after they end |
| `save_task_history` | `true` | Keep task history |
| `chat_keep_days` | `0` | Delete everyone's chats, with their files, this many days after their last use, 7 to 3650; `0` keeps them. Deleting begins a day after it's turned on or shortened |
| `sign_out_minutes` | `0` | Sign a browser out after this many minutes without use, 5 to 720; `0` keeps people signed in for 30 days from their last use |
| `memory_enabled` | `true` | Persistent memory for chats. Each chat can still turn it off. |
| `notify_task_finish` | `true` | Desktop notices for finished automations and tasks |
| `notify_peer_offline` | `true` | A notice when a paired computer goes offline |
| `automation_digest`, `automation_digest_zone` | off | The time of day, such as `08:00`, in that IANA time zone, one digest of every automation's results goes out; `""` is off |
| `update_check` | `true` | Look at toskar.ai once a day for a newer version, and say so in Settings. Builds that update themselves (App Store, the desktop app) don't check. |
| `community_ratings` | `false` | Show community model ratings, downloading the public summary once a day while models are browsed |
| `share_benchmarks` | `false` | Share each benchmark's speeds with the community when it finishes |
| `ratings_prompts` | `true` | Ask for a rating after a model has been used a while |
| `notification_quiet_hours` | off, 22:00–07:00 | Quiet hours, as JSON; set them in Settings → Email, push, and webhooks or with `PUT /api/v1/notifications/quiet-hours` |
| `tool_terminal`, `tool_file_writes`, `tool_git` | `ask` | Default policy for the shell, file writes, and Git: `deny`, `ask`, `allow`, or `allow-for-session` |
| `node_name`, `lan_api_enabled`, `discovery_enabled`, `web_ui_enabled` | see `config.json` | Writable through settings; stored in `config.json` |

Personalization (`GET/PUT /api/v1/personalization`) and run-record retention (`GET/PUT /api/v1/privacy`) are stored as settings too. See [API](api.md).

`POST /api/v1/settings/reset` clears application state. With `delete_models=true` it also removes model files. It cannot be undone.

## Daemon flags

| Flag | Meaning |
| --- | --- |
| `-data-dir <path>` | Use another data directory |
| `-version` | Print the version, license, and corresponding source, then exit |
| `-python-envs` | Print, as JSON, the Python environments a sandboxed app bundles (see [Runtimes](runtimes.md#python-environments-in-sandboxed-builds)), then exit |
