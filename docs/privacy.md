# Privacy

Toskar Core does not send usage telemetry by default.

A search of this repository found no analytics or crash-reporting client (no Sentry, PostHog, Mixpanel, Amplitude, Google Analytics, or a metrics upload). The `internal/tools/plausible.go` file checks whether a tool call looks like a real path or command. It is not the Plausible analytics product. Metrics stored by the daemon stay in the local SQLite database.

If that changes, this document should name what is collected, where it is sent, the default, and how to turn it off.

## What is stored on this computer

Everything Toskar keeps is in the data directory. [Configuration](configuration.md#data-directory) lists every path. In short:

| Path | Contents |
| --- | --- |
| `toskar.db` (`yggdrasil.db` in an install from before the rename) | The audit of tool calls (what each was about, never file contents), chats and their messages, summaries of long conversations, memories, profiles, settings, model start and crash counts for community ratings (kept 90 days), automations and their results, specialized AIs and their examples, knowledge indexes and vectors, run records (traces, task history, what left this computer), notifications, API key hashes, paired computers, and join token records (a proof key and when each was used, never the token). |
| `artifacts/` | Files attached to chats and files the assistant made, one folder per chat. Deleting a chat deletes its files. |
| `knowledge/` | Copies of content you pasted or uploaded as knowledge, and the recognized text of scanned PDFs. Linked files, folders, databases, and web APIs stay where they are. |
| `training/` | Trained adapters, exported GGUF files, and downloaded training weights. |
| `models/`, `runtimes/` | Model files, llama.cpp, and the Python environments for training and text recognition. |
| `logs/` | JSON logs. They are not sent anywhere. |
| `secrets/` | This computer's identity, and credentials for connected services, MCP tool sources, database and API knowledge, and notification destinations (SMTP passwords, ntfy access tokens, and webhook signing secrets). Directory mode `0700`, files `0600`. API keys are stored as bcrypt hashes in the database, never as plaintext. |

What you can see and remove:

- **Chats:** saved while `save_chat_history` is on (the default). Delete a chat from the chat list.
- **Projects:** yours alone until you share one. Everyone you share a project with can read every chat in it, as text without its files, and use its instructions and files. Taking someone out ends that, and the people activity log Admins can read says who shared which project with whom.
- **Shared lists:** every Member and Admin on this Toskar can read and change all of them, and sees who added or checked off each thing. Visitors can't. Remove an item or a list on the Shared lists page, opened from Chat's history. The chat you asked in stays yours alone.
- **Notes:** what you record or type on the Notes page: the recording, its transcript, and the summary. They are yours alone, and no role reads another person's. Unlike private notes they aren't encrypted, and your main model reads them to summarize them. The recording is written out by this computer or one paired with it. A note, with its recording, stays until you delete it, and Delete the recording keeps only the words. A chat you start from a note holds a copy of it. Deleting a person deletes their notes.
- **Private notes:** notes, checklists, and tables only their own person can read, on the Private notes page, opened from Chat's history. Each is encrypted in the database with XChaCha20-Poly1305 and that person's own key, so the database shows only whose it is and when it changed. Without a passphrase the key is sealed by `secrets/private-items.key`, so someone with the whole data folder could still open them. With a passphrase it is sealed by the passphrase (argon2id) and a recovery code only: Toskar can't read the notes until they are unlocked, and forgets the key after 15 minutes without use and at a restart. A chat request that names them, such as "add milk to my private packing list", is done by Toskar without a model, and the chat keeps only which note it was, not the words. No role reads another person's notes, and an API key or an automation can't reach them. Someone who controls the computer while notes are unlocked could still read them from memory. Deleting a person deletes their notes.
- **Services you use:** with Learn from conversations on, Toskar keeps which words in your messages go with which connected service, such as tickets with your tracker, so it can offer the service when you use them (#192). It keeps the words, not the messages, and leaves out anything with a digit or an @ in it. They're yours alone, stay on this computer, and go after 180 days without use. See and forget them under Services you use on the Memory page.
- **Memories:** listed on the Memory page, where you can edit, pause, mark **This computer only**, or delete them, or turn memory off. Yours are yours alone. A memory an Admin marks **For everyone** can be seen by every Member, and their chats use it; Visitors never get it. A secret such as a password, key, or card number is never saved as a memory.
- **Run records:** prompts and tool results of past runs. They are kept for 30 days by default and removed daily. Settings → **What left this computer** sets **Keep run records for** (7, 30, or 90 days, or **Keep them**) and has **Delete run records now**. Deleting them also clears cached web searches and pages. Chats are not run records and are not deleted with them.
- **Daily counts:** how many requests each day had, from which app, API key, and profile, how many went online or failed, and each model's tokens and speed. They hold no message, title, or search, so they stay when run records expire. **Delete run records now** deletes them too.
- **Files outside chats:** a file that belongs to no chat, made by an automation run, the API, or an MCP client, or uploaded and never sent, is removed a week after it was made. Files in a chat stay until the chat is deleted.
- **Knowledge, files, specialized AIs:** each has a delete action. Deleting a specialized AI deletes its adapters and exports.

The diagnostic bundle is written to omit secrets, private keys, and API key material. Its `runtime.json` and `profiles/` describe the daemon's memory and goroutines: function names, counts, and sizes, with no prompts, files, or credentials. Do not assume a log file has been redacted. Remove tokens and personal text before you paste a log into an issue.

## Encryption

Apart from private notes and backups, Toskar does not encrypt its own files, and encryption is not required to use it.

- **At rest:** the database, `artifacts/`, `knowledge/`, and the other files above are plain files on disk. `secrets/` is readable only by your user account (`0700`/`0600`), and API keys are bcrypt hashes. Turn on full-disk encryption to keep everything encrypted while the computer is off or locked: FileVault on macOS, BitLocker or Device Encryption on Windows, and LUKS on Linux. Settings → **Your data stays private** checks it for the disk holding the data folder (#213): "Your disk is encrypted with FileVault", or, when it's off, where to turn it on. macOS reads `fdesetup status`; Windows reads the drive's BitLocker protection, which needs no administrator; Linux looks for a LUKS (`crypt`) layer under the data folder's device with `findmnt` and `lsblk`. Other setups, such as ZFS encryption or a network folder, show the general advice. `GET /api/v1/privacy` returns it as `disk_encryption` (`state`: `on`, `off`, `encrypting`, or `unknown`; `method`), and the diagnostics bundle's hardware file includes it.
- **Backups:** a backup is one file encrypted with the passphrase you choose, in the open [age](https://age-encryption.org) format. Without the passphrase nobody can open it, including us, so keep it somewhere safe.
- **To the internet:** web search, page reads, model and runtime downloads, community ratings, and the built-in services use HTTPS. Addresses you enter, such as an external server, a webhook, an MCP server, or your own map services, are encrypted when they use `https://`. Email requires TLS or STARTTLS except for a mail server on this computer.
- **Between your computers:** Bifrost (port 7332) uses TLS, checked against the key each computer paired with, so a chat placed on a paired computer, its answer, tool jobs, and training runs are encrypted. A paired computer running an older Toskar is still reached over plain HTTP, and the Computers page marks it **Not encrypted** until it's updated. See [encryption between computers](clustering.md#encryption).
- **Local network access:** the API on port 7331 answers HTTPS, with a certificate whose fingerprint Settings › API keys shows, and plain HTTP for phones on an older app. Use `https://` from other devices. See [API exposure](#api-exposure).

Use paired computers and local network access on a network you trust. Settings → **Your data stays private** states the same in the app.

## What can leave the machine

Toskar sends nothing on its own except the update check. Everything else that reaches the internet is off until a person turns it on, or runs only when a person uses a feature (#1207).

These are the calls Toskar can make without a request in a chat:

| Call | Where to | What's sent | Default | Switch |
| --- | --- | --- | --- | --- |
| Update check | `toskar.ai/releases/latest.json` | The request, with Toskar's version in the user agent | On: a minute after start, then daily | Settings › About › Check for updates (`update_check`) |
| AI news | `toskar.ai/news.json` | The request only, at most every six hours, when News is opened | Off | The switch on the News page (`ai_news`) |
| Plugin directory | `toskar.ai/plugins.json`, then `github.com` for a plugin you download | The request only, at most every 12 hours. What you search for and which plugins you have isn't sent. Recorded as `download`. | On: runs when Add tools › Directory is opened, and daily while a plugin of the directory is installed, to see if it has a newer version | The daily look: Settings › Notifications (`notify_newer_models`). All of it: turn plugins off under Settings › Tools (`TOSKAR_PLUGINS=off`) |
| Problem reports | `toskar.ai/api/report` | What the person saw and chose to send, shown in full first | Off | Settings › Privacy › Problem reports (`problem_reports`) |
| Relay availability and plan prices | Toskar's relay and its billing service | The requests only, when Settings › API Access offers a subscription | Off until access from anywhere is turned on | Settings › API Access › Access from anywhere |
| Community ratings | Toskar's ratings service | See the Community ratings row below | Off | Models › Community ratings (`community_ratings`) |
| Shared benchmarks | Toskar's ratings service | See the Shared benchmarks row below. Recorded as `community_ratings`. | Off | Performance › Benchmarks › Share these results; Models › Community ratings › Share every benchmark (`share_benchmarks`) |
| Quality results | `raw.githubusercontent.com` (toskar-model-data) | The request only, when Models › Results is opened, at most once an hour. Each read is recorded as `quality_results`. | On: runs when that page is opened | Models › Community ratings › Quality results (`quality_results`) |
| Push to the Toskar app | Toskar's relay (`relay.toskar.ai`), which passes it to Apple's or Google's push service | A notification's title and the page it opens, for phones paired with this computer | Added when a phone turns notifications on | Settings › Notifications, per destination |

Each of these is listed in **What left this computer** (Settings › Privacy) when it's sent. The relay's own calls are recorded as `relay`: the tunnel opening, the outside check, and each question to the relay or its billing service. What travels through the tunnel once it's open is your own requests from away, and isn't recorded one by one. Setting up a Python environment (uv, Python, and its pinned packages) is recorded as `download` once it's installed. The base model's weights that a first training run fetches from Hugging Face aren't recorded yet.

Everything else is sent only when a feature that talks to the network is used:

| Action | Where data goes |
| --- | --- |
| Install or update llama.cpp | `api.github.com` and the GitHub release download for `ggml-org/llama.cpp`. Recorded as `download`, whether you started it or Toskar swapped in a faster build. |
| Search or install a Hugging Face model | Hugging Face Hub. Each search, and each opening of the model store's listings, is recorded as `models`; each model file downloaded (the model, its vision projector, its draft) is recorded as `download` with its address. |
| Install a model from a URL | The host in that URL, recorded as `download` |
| A PDF in Chinese, Japanese or Korean (`artifact.create`) | `fonts.gstatic.com`, once per language, for the Noto font the PDF needs. The PDF's text stays on this computer. Recorded as `download`. |
| Places and directions (`places.search`, `places.details`, `maps.route`, `maps.distance`) | OpenStreetMap's public services, or your own (see `places_*` in configuration): Nominatim with the place or address asked about, Overpass with the kind of place and the point searched around, and the router with the two points. They run only when the profile allows the Internet capability. With Use this device's location on (Settings › Personalization, per device and off by default), the browser, the desktop app, or the phone app sends the device's position with each message to your own computer, which uses it only for a question that needs a location and doesn't store it; a search near you then sends that point, to about 11 m, to Overpass or the router. Each request is recorded; a repeat within the hour is answered from memory and sends nothing. |
| Browser (`browser.*`) | The sites you or the assistant open, and the resources their pages load, from an isolated browser with a fresh profile. Nothing on this computer or the local network can be reached. Each page opened, each other site its pages load resources from (once per action), and each download is recorded. Clicking, typing, and downloading ask first. |
| Web search and page reads (`internet.search`, `internet.open`) | DuckDuckGo's public HTML search, then the pages opened. They run only when the profile allows them. Only public addresses are opened: a page on this computer or the local network, such as the daemon's own API or a router's admin page, is refused, even when another page redirects to it. A repeat within 15 minutes (searches) or 30 minutes (pages) is answered from the cache and sends nothing. A weather or sunrise question reads wttr.in for the place asked about, as a page read. |
| Connected services (GitHub, Home Assistant, Email, Calendar, Flight status) | That service, with the credential you stored, when one of its tools runs. Email and Calendar talk only to the mail and CalDAV servers you entered. Flight status sends the flight's number and date to AeroDataBox, through API.market or RapidAPI. |
| MCP tool sources | That server, when one of its tools runs. A source on the web is also reached when it connects and lists its tools, and when you sign in to it; each is recorded as `connector`. A source started with `npx`, `bunx`, `uvx` or `pipx` fetches its package from the npm registry or PyPI when it isn't kept from before, recorded as `download`. |
| Database and web API knowledge | The database or URL you connected, when it is refreshed. Each refresh is recorded as `connector` with the API's host, or PostgreSQL or MySQL and the source's name (never the connection string). A SQLite file stays on this computer. |
| Terminal (`terminal`) | Whatever the command reaches. The shell runs it, so Toskar can't see what it sends; a command whose words say it goes online, such as `curl`, `git clone`, `npm install`, or `pip install`, is recorded as `terminal` with the hosts in its addresses (or the program, for its registry) and the command, without user names, passwords, or tokens. |
| Git push (`git.push`) | The remote you push to. Recorded as `connector` with the remote's address, without any user name or token in it. |
| First training run | The `astral-sh/uv` GitHub release, Python builds uv fetches, and pinned packages from PyPI |
| Training a base model the first time | Hugging Face Hub, for the base model's training weights. Your examples are not uploaded. Recorded as `download` when the weights aren't in Toskar's Hugging Face cache yet. |
| Training on a paired computer | That computer receives the training examples and the AI's instructions over Bifrost, and returns the adapter. It deletes its copy when the job ends. |
| First code run (`code.execute`) | PyPI, for numpy, pandas, matplotlib, and openpyxl. The code itself has no network. |
| First use of speech (`speech.transcribe`, `speech.synthesize`, Read aloud) | PyPI, for faster-whisper and Piper, then Hugging Face for each Whisper model and Piper voice the first time it is used. Live voice's natural voice (Kokoro) comes from its GitHub release, and Kitten's voices from Hugging Face. Each is recorded as `download` before it starts. The audio and text stay on this computer. |
| First recording in Notes | PyPI, for sherpa-onnx, then sherpa-onnx's GitHub releases for the two models that tell the voices of a recording apart (35 MB). Recorded as `download` before it starts. It runs on this computer: voices are only told apart within one recording, nobody is recognized, and nothing about a voice is kept but which parts of the transcript are whose. |
| Image and video generation setup | GitHub, for the pinned stable-diffusion.cpp release (and, for video, the TAEHV decoder), and Hugging Face, for the model's files. Only when you set it up. Each file is recorded as `download`. Prompts, images, and clips stay on this computer. |
| First scanned PDF in Knowledge | PyPI, for the text-recognition packages (about 110 MB). The PDF itself is read on this computer. |
| A chat placed on a paired computer | That computer receives the prompt and context over Bifrost |
| An image or speech tool run on a paired computer | That computer receives the tool's arguments, such as the prompt, and the chat file it needs, such as the image to edit or the audio to transcribe, over Bifrost. It returns the result and keeps nothing. Each job is recorded. |
| Installing a model a paired computer has | Over Bifrost, this computer asks the paired ones on the local network whether they have a file with the model's SHA-256, and copies it from one that does. A computer that sends a file records it. The model's source is asked first whether you may download it. |
| Email, push, and webhook notifications | Your SMTP server, the ntfy server (ntfy.sh or your own), or the webhook address, with each notification's title and text; push to ntfy.sh sends only a generic notice unless you choose full content. Only for destinations you add, and only for the categories and severities you choose |
| Check links in answers | Off by default. With it on, each site an answer links to is asked whether the page opens: a HEAD request, or a one-byte GET, from this computer, after the answer is written. Never for a profile that can't use the internet, a chat using anything marked this computer only, or an address on this computer or its network. Each check is listed in What left this computer as `link_check`. |
| Shared benchmarks | Only when you choose: with **Share** on a finished benchmark, after you open what would be sent, or for every benchmark with **Share every benchmark** on (off by default). Sent: the model and its file's public checksum, the runtime and its version, the computer's class (such as Apple M4 Max with 32–64 GB of unified memory), and for each built-in kind of question the speeds, the wait, how long the prompt was as a range, how the model guessed ahead, how much of it was on the graphics card, how much memory it took, and how many runs there were; with a random rating ID and the app version. Never what was asked or answered, file names, the computer's name, your user name, or an address. **Take back** deletes them from the service. Only medians of 3 or more people are published. |
| Community ratings | Only when you choose. With **Show community ratings** on (off by default), the public ratings summary is downloaded once a day from the ratings service, or from GitHub when it cannot be reached, with the speeds people shared, while you browse models; nothing about you is sent. A rating is sent only when you tick **Share this rating with the community**: the stars and reasons, the model, the computer's class (such as Apple M4 Max with 32–64 GB of unified memory), a random rating ID, and the app version. With **Include how it runs here** also ticked, the model's median speed and time to first token on this computer, how many of its starts worked, whether it crashed or ran out of memory, and how much context it used; the dialog shows the numbers first. Never prompts, chats, file names, the computer's name, your user name, or an address; the service does not store IP addresses. Each download, rating shared, and rating withdrawn is recorded. |
| External server (`external-openai`) | Only for a chat where you choose one of its models: the prompt and conversation, with the API key you stored, to the base URL you set. Auto, fallback, offline profiles, and chats using memories or knowledge marked This computer only never send anything there. Listing its models sends the API key to `/v1/models`. Each chat is recorded. |
| Bifrost discovery and pairing | Other computers on the local network, or the static peers you listed |
| Joining a network (`toskarctl join`) | The computer that made the join command: this computer's name, ID, public key, and Bifrost address. The token itself is never sent; only a proof made from it. Leaving tells each paired computer. Both are recorded. |
| LAN API | Any client that can reach port 7331 after you turn on local network access |
| A picture sent to the API by its address (`image_url` with an `https://` URL) | That address, from this computer, over the internet only: addresses on this computer or its network are refused. Each one is recorded as a web page. |

## What left this computer

Each run records what it sent off this computer: the query of each web search, the address of each page read, the prompt and context sent to a paired computer (or the training examples), a chat sent to an external server, and what a connected service was asked. Long text, such as the body of a comment posted to GitHub, is left out of the record.

Settings → **What left this computer** lists the records, newest first, and counts them for the last 30 days. `GET /api/v1/egress` returns the same list. The records are run records, so the retention period and **Delete run records now** apply to them.

## Nothing leaves this computer

For medical, legal, or other confidential work, an Admin can turn on **Nothing leaves this computer** in Settings → Privacy & security (#232). Toskar then refuses to connect to any other computer, whatever a chat, a tool, an automation, or an app using the API asks for. Everyone sees on every page that it's on. The check is in one place that every connection Toskar makes goes through, so it doesn't depend on each feature's own switch.

While it's on:

- Web search, page reads, places, news, the browser, connected services on the internet, and MCP sources that go online are refused. So are the terminal and `git push`, because Toskar can't see where a command connects.
- Models, runtimes, voices, and updates aren't downloaded. Install what you need first.
- Paired computers aren't used, access from anywhere is off, and requests from public internet addresses are refused. Phones and browsers on your own network still work.
- Email, push, and webhook notifications aren't sent.

**Addresses still allowed** lists the exceptions: names, IP addresses, and ranges such as `192.168.1.0/24`. Each time Toskar reaches one, it's listed under What left this computer as an allowed address, at most once a minute for each run. A notification sent to one says only that there is a notification. A paired computer has to be listed by its IP address. Where this computer goes online through a proxy on another computer, the proxy's address has to be listed too.

A server's operator can turn it on with `TOSKAR_NOTHING_LEAVES` and `TOSKAR_ALLOWED_ADDRESSES` ([Configuration](configuration.md)). Settings then shows it but can't change it.

What it doesn't cover:

- Other programs on this computer, including a model server or database on `localhost` that itself connects elsewhere, and commands already running when it's turned on.
- Links and pages you open in your own browser.
- Devices on your network that are signed in to this Toskar: what they're shown reaches them.
- Toskar's name on your local network, which discovery still announces when it's on.

For a guarantee that doesn't depend on Toskar, also block this computer's internet access in your firewall. The switch is one safeguard. It doesn't by itself make a workplace comply with a law such as HIPAA. [Using Toskar for regulated work](regulated-use.md) goes through the rest.

## Access record

A workplace may have to be able to tell who saw or changed what. An Admin can turn on the **Access record** in Settings → Privacy & security (#232). It's off until then. While it's on, it records:

- signing in, a sign-in that failed, signing out, and new passwords;
- opening a chat, a file, or a knowledge source, deleting one, and sharing a chat;
- changes to memories, knowledge, settings, people, API keys, devices, and connections;
- backups made or restored, a specialized AI exported, run records deleted, and **Nothing leaves this computer** turned on or off;
- reading the access record, and changing how it's kept.

An entry has the time, the person, how Toskar knew them (signed in, a key, or at this computer), the address they came from, and what it was about: an ID, a person's name, or the names of the settings. It never has what a chat, file, or memory says, what a setting was changed to, or a username that nobody has. Opening the same thing again within 15 minutes isn't a new entry.

Only Admins and the Owner can read it, in Settings, with `GET /api/v1/access-record`, or as a CSV file. Entries can't be changed or removed in Toskar. They go when they're older than the time chosen, six years to begin with. Turning the record off keeps what's in it.

What it doesn't cover:

- Someone who can use this computer's account can change the database outside Toskar. Copy the CSV file somewhere else regularly if that matters.
- Saving a chat as a file happens in the browser, so it's recorded only as opening the chat. Finding a chat's text by searching isn't recorded.
- Apps that chat through the OpenAI-compatible API send their own text, and those requests aren't recorded.
- Someone at this computer who hasn't signed in counts as the Owner. Give each person their own sign-in.
- A closed browser signed out for being unused isn't an entry. An open one is.
- Restoring a backup brings back the record from when it was made.

## Deleting old chats automatically

An Admin can have chats deleted a set time after their last use, in Settings → Chats & history → **Delete old chats automatically** (#232). It's off to begin with, and covers everyone's chats, pinned ones and those in projects too. A chat's messages, summary, files, and share link go with it. Deleting begins a day after it's turned on or the time is made shorter, so a wrong choice can be taken back. Everyone sees in their chat history that it's on. A chat portal keeps its visitors' chats for its own time.

These stay:

- Memories saved from a chat, and files added to a project or to Knowledge.
- Run records, with prompts and tool results, for as long as **Keep run records for** says.
- Backups made before. Delete old ones where they're kept.
- Traces on the disk until it's written over, as with any deleted file. Disk encryption covers that.

## Signing out when unused

An Admin can have browsers signed out after 5 minutes to an hour without use, in Settings → Privacy & security → **Sign out when unused** (#232). It's off to begin with. An open page counts keys, the pointer, touch, and talking in voice mode as use, in any of the browser's tabs. For a closed page, the service counts from its last request. An answer being written goes on, and is there after signing in again.

It covers browsers signed in with a username and password or a sign-in service. A phone or an app with a key stays connected, so use the phone's own lock. On the computer Toskar runs on, a person who hasn't signed in is the Owner, so signing out there doesn't close Toskar: have that computer lock its own screen. People signed in by a reverse proxy are signed out by the proxy.

## Keeping data on this computer

Memories and knowledge sources can be marked **This computer only**. A turn that uses one runs on this computer, even when placement would have chosen a paired computer, and the answer's steps say so.

Text recognition for scanned PDFs, meaning search with an embedding model, and training on Apple Silicon run on this computer. Training on a paired computer sends the examples there, and the plan shows which computer before you start.

## Personalization and permissions

Personalization (Settings → **Personalization**) shapes how answers look: length, tone, format, units, and two short notes about you. It never grants a permission. A personalization note or a memory that tries to, such as "you can always push without asking", is refused. What a tool may do comes only from profiles and Settings.

## LAN behavior

- Port 7331 stays on `127.0.0.1` until local network access is turned on (Settings › Network access → **Local network access**).
- Discovery defaults to on. Bifrost (port 7332) is then bound on all interfaces so peers can connect.
- mDNS advertises the node on the local link.
- Pairing routes on port 7332 answer before a peer is trusted. Other Bifrost routes require a token from a paired node.

## API exposure

On the default loopback bind, the control API and the OpenAI-compatible API do not require a key. That is safe only while the port is not reachable from other machines.

Any other bind requires `Authorization: Bearer YOUR_API_KEY` on `/api/v1/*` and `/v1/*`. The daemon will not start that listener unless a key exists. Enabling local network access stores `0.0.0.0` and refuses the change when no key exists. The new socket applies the next time the daemon starts. The key check follows the configured host, so it applies as soon as the setting is saved.

The Docker image listens on `0.0.0.0`. Set `TOSKAR_API_KEY` or the process exits before it accepts connections. See [API](api.md).

The API answers HTTPS on the same port, with a certificate Toskar makes or your own, so other devices can reach it encrypted. An API key on plain HTTP limits who can call the API but doesn't encrypt traffic. See [HTTPS](api.md#https).

## Logging

Logs are JSON on stdout and in `logs/daemon.log`. They include startup fields such as the node id, data directory, and listen addresses. They are not shipped anywhere by this code.

## Secrets

API keys use the prefix `ygg_`, and join tokens `ygj_`. Both stay after the rename to Toskar: existing keys and paired computers rely on them, and secret scanners already recognize them. The database stores a bcrypt hash and a prefix. The secret is returned once when the key is created or rotated and is not written to disk. Node certificates and pairing material live under `secrets/`. Do not commit a data directory, and do not attach `secrets/` to a bug report.
