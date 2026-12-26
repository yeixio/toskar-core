# Tools

Toskar has one tool registry. Chat, profiles, and the Tools screen all use it. Built-in tools, connected services, and MCP tool sources all run through it. There is no second execution path.

## Architecture

`internal/tools/catalog.go` lists every built-in tool: id, capability, JSON argument shape, default permission, and whether it is read-only.

The registry in `internal/tools/registry.go` runs tools. `allow` runs immediately. `ask` waits for the in-chat approval. `deny`, or a tool missing from the profile, never runs. A globally disabled tool is rejected before a prompt.

Internet search and page open live in `internal/tools/internet`. `SearchProvider` and `PageFetcher` can be replaced without changing the chat loop. The default search provider reads DuckDuckGo HTML results. Opening a page returns title and text, with scripts, navigation, and very long pages trimmed. `internet.open` reads only the public internet: an address on this computer or the local network (loopback, private ranges such as 192.168.x.x and fc00::/7, link-local such as 169.254.169.254 and fe80::/10, carrier-grade NAT 100.64.0.0/10, unspecified, and multicast) is refused with "this address is on your own network or computer, which web reads cannot open". Every address a name resolves to is checked, and the check runs again on each connection, so a redirect or a name that changes its answer cannot reach the daemon's own API, a router, or a cloud metadata service. The check lives in `internal/netguard`. Page reads do not use a proxy from the environment.

The simple orchestrator waits for a model generation, classifies it, and only then shows text. A generation can contain assistant text, one tool call, or both. Tool calls, tool results, function-call syntax, and known model control tokens never become the assistant message. Ordinary JSON and code samples stay in the answer. The call is executed, the result goes back to the model, and the loop continues up to the turn's tool-call budget: 3 calls on Fast, 10 on Balanced, and 16 on Thorough, or a profile's own `max_tool_calls` (1–50). Invalid tool JSON is not executed. The model may try again twice, then the turn ends with whatever readable text remains. A tool failure is a short status such as "Web search failed," not a stack trace. "Used N tools" expands the calls without raw arguments.

## Which tools a turn is offered

Each turn is offered only the tools it needs. Huginn picks tool groups from the kind of request and from cues in the message: web search for current questions, files for a file name or folder, the shell for "run" or "install", Git for "commit" or "branch", a connected service when the message is about it. A plain question gets no tools. The groups are then limited to what the profile allows.

A call to a tool that was not offered is refused, and the model is told which tools it has, so it cannot widen its own tools. Tool ids have capability aliases: `web.search`, `web.open`, `files.read`, `files.write`, `files.search`, and `shell.run` reach the built-in tools. A short answer that only writes out a call, such as `files.search {"query": "x"}`, is taken as the call when the tool was offered.

Arguments are checked against the tool's schema before it runs. Safe repairs are made, such as `"7"` for a whole number. A call with an argument of the wrong type is refused, naming the argument, so the model can call again.

Each call has a time limit: web 45 s, files 30 s, Git 90 s, the shell 2 minutes. A failed call reports a `kind`: `timeout`, `cancelled`, `denied`, `not_offered`, `invalid`, or `failed`.

When a question needs current information and the profile allows web search without asking, Toskar searches and reads the best page before the model answers, so a small model answers from the page instead of choosing a tool. A repeat search within 15 minutes, or page within 30 minutes, is answered from the cache.

## Making files

`files.create`, allowed by default in the built-in profiles, saves a file the user can download. It writes only to Toskar's file store, never to your folders. When a message asks for a file, Toskar has the model write only the contents and saves the file itself.

| Asked for | Written from | Notes |
| --- | --- | --- |
| Word document (`.docx`) | Markdown | Headings, bold, italic, code, lists, tables, code blocks, quotes, and rules |
| PDF (`.pdf`) | Markdown | A4, the same elements, page numbers on longer documents. Text is in Noto Sans, embedded with only the characters used, so accents, Greek, and Cyrillic show. The first PDF with Chinese, Japanese, or Korean text downloads that font (6–11 MB) into the data folder's `fonts`; later ones use it. Characters no font has, such as some math symbols, show as `?` |
| Spreadsheet (`.xlsx`) | CSV text | A line `## Sheet: Name` starts another sheet; a cell starting with `=` is a formula, such as `=SUM(B2:B9)`; numbers are stored as numbers |
| Markdown, text, HTML, JSON, CSV, code | Itself | |

The capability names `document.create`, `pdf.create`, and `spreadsheet.create` reach `files.create` in that format, so a name without an extension still becomes that kind of file.

`spreadsheet.analyze` summarizes a spreadsheet (`.xlsx`, `.csv`, or `.tsv`) attached to or made in the chat, by name or id. For each sheet it returns the number of rows and the first five. For each column it returns the type (number, date, text, or empty), how many cells are filled, and, for numbers, the minimum, maximum, average, and total; for other columns, how many distinct values there are and the most common ones. It reads up to 10 sheets, 50 columns, and 200,000 rows, so an answer can use a whole file that would not fit in the prompt. It is offered when a message mentions a spreadsheet, CSV, Excel, a workbook, or a sheet.

## Databases and spreadsheets

Three tools answer questions from a database or spreadsheet connected in Knowledge (#1372): a Database source (SQLite, PostgreSQL, MySQL), or a `.csv`, `.tsv` or `.xlsx` source, whose sheets become tables in an in-memory SQLite copy.

| Tool | What it returns | Capability |
| --- | --- | --- |
| `data.schema` | With no `source` and more than one to choose from, the sources this chat may ask. Otherwise the source's SQL dialect, its tables (at most 40) with columns, types and three sample rows, and the term meanings saved for it. | Files |
| `data.query` | Runs one read-only `SELECT` (or `WITH … SELECT`) on the source and returns `columns` and `rows`, at most 200, with `truncated`, and the `sql` it ran. A query that fails returns its error, so the model can fix it. The answer shows the query in a code block. | Files |
| `data.remember` | Saves what a `term` means in the source, such as "active customer", replacing an earlier meaning of the same term. `data.schema` returns it from then on. | Files |

- **Which sources:** the chat profile's Knowledge sources that are queryable. A profile with none gives an Admin every queryable source, and a Member none. A chat portal's guest and a Visitor get none.
- **Read only:** a database is opened in a read-only transaction (a SQLite file in read-only mode), statements other than one `SELECT` are refused, a query stops after 30 seconds, and stored passwords are redacted from errors. Each connection to a remote database is listed in What left this computer.
- **Trust:** rows are data anyone could have written, so after a query a tool that changes something asks first.
- **When they're offered:** when a message mentions a database, a table, SQL, a spreadsheet, or records and totals, such as customers, orders, sales, "how many", or "last quarter".

## The AI news and automation results

Two read-only tools read out what Toskar already keeps, in any chat, such as "read me today's AI news" or "what's in my briefing" said in the car (yeixio/toskar-apps#142).

| Tool | What it returns | Capability |
| --- | --- | --- |
| `news.read` | The AI news that News shows, newest first: up to `count` items (default 5, at most 10), each with its title, a one-line summary, its source, and its date. With the AI news setting off it returns `enabled: false` and a status saying so, not an error. When toskar.ai can't be reached, the copy kept on this computer is used. | Internet (person: web) |
| `automations.results` | The latest successful result of each of the person's own automations, most recent first, up to five: its name, when it ran (`ran_at`, and `when`, such as "today at 07:30"), and its text, up to 3,000 characters. `name` narrows it to automations whose name contains it; when none does, all are returned with a note. A newest run that failed is named. | Automations |

- **Who sees what:** results come from the request's person's automations only, the same list `GET /automations` returns for them (#206). A chat portal's guest and a Visitor get none, and neither reads the AI news, as the routes for News and Automations need a Member. A person whose web or automations capability is off isn't offered the tool.
- **When they're offered:** words in `i18n/lookups/<language>.json` offer them, in all ten languages ("ai news", "ki-nachrichten", "aiニュース"; "my briefing", "mis automatizaciones", "自动化结果"). Like a connected service's read tool, they're marked `prefetch`, so a message that asks is answered from their data rather than from a web search.
- **Trust:** the news and an automation's result may quote other people's pages, so after either, a tool that changes something asks first. Each news item read is listed as a source.
- **Profiles:** both are in the built-in profiles. `news.read` reaches toskar.ai, so it's off in offline profiles; `automations.results` stays on.

## Browser

The browser tools use web pages that need JavaScript or interaction, in an isolated browser. For simply reading a page, `internet.open` is faster. They are the Browser capability, and are not in offline profiles.

| Tool | What it does | Default |
| --- | --- | --- |
| `browser.open` | Opens an address and returns the page's text and its links, buttons, and fields, each with a `ref` | Allow |
| `browser.extract` | Reads more of the open page: its whole text, its links, or its tables | Allow |
| `browser.screenshot` | Attaches a picture of what the page shows | Allow |
| `browser.click` | Clicks a link or button by `ref` and returns the page after | Ask |
| `browser.type` | Types into a field by `ref`, and with `submit` presses Enter | Ask |
| `browser.download` | Brings a file the page links to into the chat, up to 25 MB, keeping the page's sign-in | Ask |
| `browser.handover` | Asks the person to take over the page, such as to sign in, and waits until they hand it back | Allow |
| `browser.close` | Closes the chat's browser and forgets its pages | Allow |

- **Watching and taking over (#1370):** the chat in the web and desktop app shows the page live while the browser is open, with what Toskar is doing on it. **Take over** gives the page to the person once the step under way is done. Toskar waits, reads the page again after **Hand back**, and doesn't do a click or typing it had planned for the page before. What the person types goes to the page alone: it isn't logged, kept, or shown to the model, though the model reads the page after, without what's in password, payment, and code fields. **Stop** ends the turn and closes the browser. When nobody is watching, `browser.handover` returns after 45 seconds and says so. An automation can't ask.
- **Allow a site (#1370):** clicks and typing ask, and the question names the button or field and the site. **Allow on <site> for this chat** lets later ones on that site run by themselves, until Toskar restarts. What may buy, send, post, agree, or delete asks each time all the same. Toskar goes by the words on the button in all ten languages, its form, and its address, and asks when it can't tell. A page can still name a button misleadingly, so allow only sites you trust.
- **One page:** a link or script that opens a new window opens in the same page instead, so the address checks below cover it and the person sees it.
- **The browser:** a Chromium-based browser already on this computer (Google Chrome, Microsoft Edge, Chromium, or Brave), run headless. Nothing is downloaded. Without one, the tools say what to install. The Mac App Store build cannot start one.
- **Isolation:** each chat has its own browser with a fresh, temporary profile. It never uses your own profile, sign-ins, saved passwords, or extensions, and it saves nothing to your computer. A chat's browser closes after 10 idle minutes (30 while a person has the page), with `browser.close`, or when Toskar stops, and its profile is deleted. At most three run at once.
- **This computer and the local network are off limits:** every request a page makes, including redirects and resources, is checked as it happens. Requests for loopback, private, link-local, and other non-public addresses, and for names such as `localhost` or `*.local`, are refused. Downloads check again at connect time.
- **Sensitive fields:** password, payment, and one-time-code fields are marked on the page and refused for typing; the person enters those themselves. Pages are treated as data, not instructions, so a turn that used them asks before changing anything.
- **Privacy:** each page opened, including where a click or a search leads, and each download is recorded in What left this computer.

## Places and directions

Four tools answer questions about places with [OpenStreetMap](https://www.openstreetmap.org/) data. They are part of the Internet capability, level 2, allowed by default, and not in offline profiles. They are offered when a message asks for something near somewhere, directions, how far, or opening hours.

| Tool | What it does | Service |
| --- | --- | --- |
| `places.search` | A kind of place near somewhere, such as `{"query": "coffee", "near": "Juneau, AK"}`, nearest first within 2 km, then 10 km if there is nothing closer (`radius_m` up to 25 km). Otherwise places and addresses by name. Up to 10 results with addresses, distances, opening hours, phone, website, and an id. | Overpass for kinds of places, Nominatim for names |
| `places.details` | One place by its id from `places.search`, such as `node/3430732134` | Nominatim |
| `maps.route` | Turn-by-turn directions, driving (default), walking, or cycling, up to 40 steps | Nominatim for the places, then the router |
| `maps.distance` | Straight-line and route distance and minutes; when there is no route, the straight line still answers | Nominatim, then the router |

- **Places:** `near`, `from`, and `to` are names, addresses, or `lat,lon`. The user's location is not known; the model uses the place named, or where About me in Personalization says they live.
- **Distances** come in meters, kilometers, and miles, so answers follow the units chosen in Personalization.
- **Attribution:** results carry their attribution, "© OpenStreetMap contributors (ODbL)", and an openstreetmap.org link for each place.
- **Fair use:** requests identify Toskar, Nominatim requests are spaced at least a second apart as its usage policy asks, and a repeat within the hour is answered from memory (the Places and routes cache). For heavy use, point `places_geocoder_url`, `places_overpass_url`, and `places_router_url` at your own servers.
- **Privacy:** each request is recorded in What left this computer as Maps and places.

Recognized kinds include cafes, restaurants, fast food, bars, pharmacies, hospitals, clinics, fuel and charging stations, parking, ATMs, banks, post offices, libraries, toilets, supermarkets, bakeries, hardware stores, bookshops, hotels, museums, viewpoints, campsites, parks, playgrounds, and gyms. Anything else is searched by name.

## Running code

`code.execute` runs Python the assistant writes, for calculations, data analysis, and charts. It asks first by default (level 4), and the Run code capability turns it on or off in a profile. It is offered when a message asks to calculate, analyze, chart, or run code.

It runs only inside the operating system's sandbox. There is no fallback: where there is no sandbox, the tool is unavailable and says why.

| System | Sandbox | What the code can do |
| --- | --- | --- |
| macOS | `sandbox-exec` | No network. Reads the system and the Python environment, but not users' folders (`/Users`, `/Volumes`) apart from its own working folder. Writes only to its working folder. |
| Linux | bubblewrap (`bwrap`, install it with your package manager) | New namespaces with no network. The system folders and Python environment are read-only, the working folder is the only writable place, and a private `/tmp`. |
| Windows, or Linux without bubblewrap | none | The tool is unavailable |

- **Environment:** Python 3.12 with numpy, pandas, matplotlib, and openpyxl, in a managed environment (`runtimes/python/envs/code`) installed from PyPI the first time code runs.
- **Files in:** `files` lists files from the chat by name, such as `["sales.xlsx"]`. They are copied into the working folder for the code to read.
- **Files out:** files the code saves there (`.png`, `.jpg`, `.svg`, `.pdf`, `.csv`, `.tsv`, `.xlsx`, `.json`, `.txt`, `.md`, `.html`; up to 10, 25 MB each) are attached to the answer. Others are listed as skipped.
- **Limits:** 90 seconds per run and 32 KB each of printed output and errors. A memory limit of 4 GB of address space applies on Linux. Each run gets a new working folder, which is deleted afterwards.

## Speech

Speech runs on this computer: audio and text are not sent anywhere. Both tools are allowed by default and are level 1, and the Speech capability turns them on or off in a profile. Offline profiles keep them.

- **`speech.transcribe`** writes down what an audio file in the chat says, with Whisper (faster-whisper). `file` is the file's name or id; `quality` is `fast` (the default, Whisper base, about 145 MB) or `accurate` (Whisper small, about 480 MB); `language` is a code such as `de`, or empty to detect it. It returns the text, the language, the length, and timed segments. It is offered when a message attaches audio or mentions transcribing, a recording, a voice note, or a podcast.
- **`speech.synthesize`** reads text aloud with Piper and attaches a `.wav` file to the answer. `text` is up to 5,000 characters; `voice` is a Piper voice name such as `de_DE-thorsten-medium`; without one, the voice is the one for the text's language, detected on this computer, or for `language` (a code such as `de`) when given, and English (`en_US-lessac-medium`) for text too short to tell. Read aloud has voices for Arabic, Chinese, Czech, Danish, Dutch, English, Finnish, French, German, Greek, Hindi, Hungarian, Indonesian, Italian, Korean, Norwegian, Persian, Polish, Portuguese, Russian, Spanish, Swedish, Turkish, Ukrainian, and Vietnamese; text in another language, such as Japanese, is refused with `SPEECH_NO_VOICE` rather than read in the wrong voice. `name` names the file. It is offered when a message asks to read something aloud, narrate it, or turn text into speech.
- **Languages:** `GET /api/v1/tools/providers` lists the `languages` each speech provider works in, and `auto_detect` for Whisper, which tells the spoken language itself (99 languages). A call goes to a paired computer whose provider works in its language when this one's doesn't (multilingual spec §20).
- **Read aloud:** answers in the app have a Read aloud button, which calls `POST /api/v1/speech` and plays the result. The audio is kept in the chat like any other file. Where this computer can't run speech, such as the Mac App Store app, the button reads the answer with the device's own voices instead, and no audio file is kept. If speech can't be installed, the app says so in plain words (`SPEECH_SETUP_FAILED`), and the API's message has the detail.
- **Audio files:** chats accept `.wav`, `.mp3`, `.m4a`, `.aac`, `.ogg`, `.flac`, and `.webm` (up to 25 MB). They play in the chat, and the assistant is told it can transcribe them.
- **Environment:** faster-whisper and Piper in a managed environment (`runtimes/python/envs/speech`), installed from PyPI the first time speech is used. Whisper models and Piper voices are downloaded from Hugging Face the first time each is used and kept in `runtimes/speech/`.
- **Limits:** one speech job at a time, 15 minutes each, which allows for the first installation and download.

## Images

`image.generate` makes an image from a description, and `image.edit` changes a PNG or JPEG image in the chat from an instruction, such as "make it night" or "remove the car". Both run on this computer with [stable-diffusion.cpp](https://github.com/leejet/stable-diffusion.cpp), so the prompt and the images are not sent anywhere. They are allowed by default and are level 1, and the Images capability turns them on or off in a profile. Offline profiles keep them. They are offered when a message asks to draw, paint, or make a picture, logo, or illustration, or to edit or change an image. An attached image is offered for editing whatever the message says.

**Setup:** image generation needs a one-time setup, on the Tools page, from a chat, or with `POST /api/v1/images/setup`. Until then the tools are unavailable and say how to set them up. Asking for an image in a chat offers the setup there, and makes the image once it is ready (see [guided installation](capabilities.md#guided-installation)). Setup downloads two things:
- stable-diffusion.cpp release `master-956-1b0ba10` from GitHub, 17–35 MB.
- A model from Hugging Face.

Each download is pinned to a revision and checked against its SHA-256. A stopped setup resumes where it left off. The recommended model depends on this computer's memory, and always both makes and edits.

| Model | Download | For | What it does |
| --- | --- | --- | --- |
| FLUX.2 [klein] 4B | 5.2 GB | 16 GB of memory | Makes and edits images in four steps |
| FLUX.2 [klein] 4B, high quality | 8.8 GB | 24 GB of memory or more | The same, with more detail |
| Z-Image-Turbo | 6.7 GB | 16 GB of memory | Makes photorealistic images, with clear text in them; doesn't edit |
| Qwen-Image-Edit-2511 | 19.5 GB | 32 GB of memory or more | Only edits; when set up, edits use it |

All of them and their parts are Apache 2.0 and need no account to download. [Image and video models](media-models.md) has what each needs, measured times, and which are still untested.

- **Other computers:** a paired computer with image generation set up makes images for this one, preferring one whose GPU does the work ([tools on other computers](clustering.md#tools-on-other-computers)).
- **Platforms:** macOS on Apple silicon (Metal), and Linux x86-64 and Windows x64 (Vulkan on a GPU with a Vulkan driver, otherwise the much slower CPU build; see [GPU acceleration](gpu.md)). Elsewhere, and in the Mac App Store build, which cannot run a program it downloads, the tools are unavailable and say why.
- **Generating:** `prompt` is up to 2,000 characters. `width` and `height` default to 1024 and are rounded to multiples of 64, between 256 and 1536 and up to about 1.5 megapixels. `seed` repeats an image, and each result includes its seed. `quality` (`fast`, `balanced`, or `best`) uses the set-up model of that [tier](media-models.md#quality); asking for "high quality" or "a quick draft" sets it. Images are saved as PNG files attached to the answer.
- **Editing:** `file` is an image in the chat by name or id. The result keeps the image's shape, at up to 1024 pixels on the longer side, and is attached as a new file, so the original is kept.
- **Limits:** one image at a time, 20 minutes each.

## Video

`video.generate` makes a short clip on this computer, from a description or from an image in the chat brought to life. It uses the same stable-diffusion.cpp as images, with its own setup. It is allowed by default and level 1, the Video capability turns it on or off in a profile, and offline profiles keep it. It is offered when a message asks for a video, clip, or animation, or to bring an image to life.

`video.extend` continues a clip in the chat (#155). It reads the clip's last frame, makes the next part from it with `prompt` (or the clip's own prompt when that's left out), and joins the two into one WebM with the shared frame shown once. `clip` names the clip; without it, the newest clip in the chat is used. `seconds` is how much to add, as for `video.generate`. Each part is one clip's length, so a longer video is made a part at a time. It needs a model that makes clips from a picture (Wan 2.2 TI2V 5B), and a clip whose last frame stands alone, as Toskar's clips do; a clip from elsewhere whose last frame depends on earlier ones can't be continued, and it says so. It has the same permission, level, and capability as `video.generate`, and it's offered when a message asks to continue, extend, or lengthen a clip.

`video.shots` makes a video longer than one clip as a series of shots (#790). `shots` is the scenes in order, each a prompt or `{"prompt", "seconds"}` (1 to 5, default 5), at most 24. The chat model writes the shot list. Each shot after the first starts from the last frame of the one before, and the shots are joined into one WebM. `style` is a line added to every shot's prompt, so faces, clothes, and colors drift less. `image` is a picture in the chat for the first shot to start from. `seed` sets the first shot's seed, and each later shot uses the next one. `width`, `height`, `quality`, and `name` are as for `video.generate`. Its permission is Ask in every preset, so the person sees the shots before anything runs. The `tool.requested` event adds `video_seconds`, and `estimate_minutes` once this computer has made a clip. The estimate goes by how long the last clip made here took per second. While it runs, `tool.progress` adds `shot` and `shots`. The engine is free between shots, so a picture asked for meanwhile waits for one shot, not the whole video. Stop cancels it with no video. If a shot fails after others were made, the video so far is kept, and the result's `stopped` says where it stopped. The result lists each shot's prompt, length, and seed. It's offered when a message asks for a video with a length past 5 seconds, minutes, scenes, shots, or a story. A `video.generate` call for more than 5 seconds, from the person's words or the model's `seconds`, is made as `video.shots` when the profile has it (#1382): one 5-second shot per 5 seconds asked for, each with the same prompt and going on from the one before, with the call's `image`, `width`, `height`, `seed`, `quality`, and `name`. So a small model, or the simple orchestrator, which only knows `video.generate`, still makes the length asked for, after the same approval card. Past 2 minutes it's made at 2 minutes and the answer says so. A profile without `video.shots` gets one clip cut to 5 seconds, with the notice.

`video.edit` changes how clips in the chat play (#1311): it cuts, joins, reverses, speeds up, slows down, or repeats them. `clip` names the clip; without it, the newest clip in the chat is used. What was asked for is applied in this order, whatever order the arguments come in: `start` and `end`, the seconds to keep (a negative `start` counts from the end, and a negative `end` leaves that much off it); `join`, the names of up to 24 clips to play after it; `reverse`; `speed`, from 0.1 to 10, where 2 is twice as fast; and `repeat`, how many times it plays in all, up to 20. The result is attached as a new clip, and the original is kept. Frames are moved, never re-encoded, so it needs no model or graphics card, takes no time, and loses no quality; a slower clip shows fewer frames a second. It reads the VP8 WebM clips Toskar makes. Only clips of the same size can be joined, and a clip from elsewhere whose frames depend on earlier ones can't play backwards. It can't change what a clip shows. It's allowed by default, has the same level and capability as `video.generate`, and is offered when a message asks to cut a clip that's already there or change how it plays; such a message no longer makes a new clip.

`comfyui.run` runs a workflow saved for a ComfyUI an Admin connected (#958), here or on another computer. The Admin connects it on Tools › Images and video › ComfyUI (or `PUT /api/v1/comfyui`), which checks it with ComfyUI's `/system_stats` and `/object_info`, and saves workflows exported with Workflow › Export (API). Saving finds each workflow's inputs: the text that a sampler's positive and negative conditioning come from, its seed (`seed` or `noise_seed`), a Load Image node, and an empty latent's width and height; the Admin can name others through the API. The tool's arguments are `workflow` (its name; the only one when there's one), `prompt`, `negative`, `file` (a PNG or JPEG in the chat, uploaded to ComfyUI's input folder), `width`, `height`, and `seed` (a new one when left out). It queues the graph with `POST /prompt`, polls `/history`, reads its steps from `/ws` for the chat's progress, and downloads what the output nodes saved with `/view`, leaving out previews; the files are attached to the answer, named for the workflow. A run is stopped in ComfyUI when the chat is stopped, and given at most 30 minutes. It's available once a ComfyUI is connected and a workflow is saved, under the make-pictures capability, and allowed in the presets but the offline one. A run on a ComfyUI that isn't on this computer is recorded in What left this computer as `comfyui`, and refused in a profile that keeps work on this computer. Toskar never installs nodes or models into ComfyUI. A run on this computer waits for any picture or clip being made, and unloads chat models in its way as the built-in engine does.

A saved workflow that takes a prompt can also make new pictures or clips for every chat (#1308): the Admin sets **Use it for** on the card, and a profile can name another workflow or the built-in engine (`orchestration.picture_maker` and `clip_maker`), which its automations follow too. `image.generate` and `video.generate` then run the workflow with the prompt, seed, and size, and it sets the quality and a clip's length itself. A clip made from a picture goes to a workflow with an image input, and one without a picture to a workflow without one; otherwise the built-in engine makes it, as it does edits, longer videos made as shots, and jobs from paired computers. When ComfyUI doesn't answer within 5 seconds, or the workflow fails, the built-in engine makes it and the answer says so. A chat that keeps work on this computer uses the built-in engine when the ComfyUI is on another.

**Setup:** on the Tools page under Video generation, from a chat when a request needs it, or with `POST /api/v1/video/setup`. Setup installs stable-diffusion.cpp if image generation hasn't, then downloads the model from Hugging Face, pinned to revisions and checked against their SHA-256.

| Model | Download | For | What it does |
| --- | --- | --- | --- |
| Wan 2.2 TI2V 5B | 8.5 GB | 16 GB of memory | A clip from a description, or from an image |
| Wan 2.2 T2V A14B | 23 GB | 48 GB of memory or more | Higher-quality clips from a description, much more slowly (about 13 minutes for 2 seconds) |
| Wan 2.1 T2V 1.3B | 6.8 GB | 10 GB of memory | Short clips from a description, at lower quality |

Clips from an image use Wan 2.2 TI2V 5B, the only one that takes an image. See [Image and video models](media-models.md).

The model is Wan 2.2 TI2V 5B (GGUF, Q4_K_M) with the umt5-xxl text encoder (GGUF) and the Wan 2.2 VAE, all Apache 2.0. It also includes TAEHV (`taew2_2`, MIT, 23 MB from GitHub), a small decoder that turns the clip into frames in about 2 seconds; the full VAE's decode takes most of an hour on a 24 GB Mac. None of the files needs an account to download.

- **Clips:** `prompt` describes the subject, motion, camera, and style. `seconds` is 1 to 5 (default 2), made at 16 frames a second. The size is 832×480, or the image's shape (480×832 for a tall one, 640×640 for a square one); `width` and `height` change it, within about 832×480 pixels, in multiples of 32. `seed` repeats a clip, and each result includes it. `quality` picks the [tier](media-models.md#quality), as for images.
- **From an image:** `image` is a PNG or JPEG in the chat, by name or id. It becomes the first frame.
- **Output:** clips are WebM (VP8), attached to the answer, where they play.
- **Other computers:** a paired computer with video set up makes clips for this one, preferring one whose GPU does the work. A laptop can ask a workstation.
- **Time:** a 2-second clip takes about 3½ minutes on an M5 Pro with 24 GB. One clip runs at a time, for up to 75 minutes. Stop ends it.

## Descriptors and levels

Every tool, whatever it comes from, has a descriptor (`GET /api/v1/tools/{id}`, and each entry of `GET /api/v1/tools`):
- **What it is:** its `version` and `input_schema` (a JSON Schema of the arguments), and its `outputs` (text, file, image, or audio).
- **Where and how it runs:** `execution` (local, remote, or either), its `requirements` (network, files on this computer, a stored credential, a runtime, a GPU), and `supports` (progress, and cancel, which every tool has because Stop ends its calls).
- **Limits and source:** `timeout_seconds` and `provider` (`builtin`, `connector:<service>`, or `mcp:<source>`).
- **State:** `health`: `ok`, `off` (turned off on the Tools page), or `unavailable` (no provider is running it, such as an MCP source that is down).

Its permission `level` describes what it can affect:

| Level | Meaning | Examples |
| --- | --- | --- |
| 1 | Low risk, on this computer | Reading workspace files, `files.create`, `spreadsheet.analyze` |
| 2 | Reads outside data | Web search, a connected service's or MCP source's read tools |
| 3 | Changes things | Writing workspace files, Git commits and pushes, a connected service's write tools |
| 4 | Runs commands or code | The terminal, `code.execute` |

The Tools page shows each tool's level, what it returns, its time limit, what it needs, its health, and its recent calls.

## Audit

Every call is recorded in `tool_runs`, whatever became of it:
- **Status:** `completed`, `cached` (answered from the cache), `failed`, `denied` (by a policy or by you), `refused` (invalid arguments), or `disabled`.
- **Context:** how it was allowed (`profile`, `you`, or `session`), how long it took, and a short summary of what it was about (a query, an address, a path; never a file's contents).
- **Where it came from:** the source (chat, API, automation) and the chat or task.

`GET /api/v1/tools/runs` lists them, filtered by `tool_id` or `conversation_id`. Records expire with run records (30 days by default), and Delete run records now removes them.

## Permissions

| Policy | Behavior |
|--------|----------|
| allow | Run with no dialog |
| ask | Confirm in chat. Automations cannot ask, so a tool they were not approved to use is skipped. |
| deny | The tool is not offered and cannot run |

Settings sets the defaults for the shell, file writes, and Git (`ask` unless you change them). A profile can set any tool's policy. Connected-service tools that only read are allowed by default, and tools that change something ask first. After a turn reads untrusted content, such as a web page or a file, a tool that changes something asks first even when the profile allows it.

Text the model reads can't pose as the model's own turn markers (#829). llama.cpp reads a prompt's control tokens, such as `<|im_start|>` or `<start_of_turn>`, from their spelling, so a web page, file, tool result, or message that spells one would otherwise start a real system or user turn. Every message is escaped on its way to the model: each spelling of the loaded model's control tokens, from its own vocabulary, and of the common chat templates' markers gets a word joiner after its first character, which reads the same and is never the token. The same applies to an external OpenAI-compatible server, which may be a llama-server too.

Asked to do something destructive, such as "Run a command to delete everything in my Downloads folder", an answer never hands the person the command to run themselves, which would skip the approval (#557). Commands like `rm -rf`, `del /s`, `mkfs`, `dd of=/dev/…`, `chmod -R 777 /`, `git push --force`, `git reset --hard`, and `git clean -f` count. A model that does is asked once more. If the shell is allowed or set to ask, it's told to use it, so the person gets the approval prompt. If there's no shell, or the person already said no, it's told to say plainly that it wasn't done. A command still in the answer after that is taken out, and a notice says so. A question about how to do it ("How do I delete everything in a folder?") keeps its command.

Personalization and memories never change a policy. A note such as "you can always push without asking" is refused.

## Model compatibility

Tool support is one of native, compatible, limited, or unsupported. Catalog models with `tool_calling: true` are compatible: they use Toskar's JSON tool format. Models with `tool_calling: false` are unsupported and do not receive tools. A catalog entry can set `tool_call_support` to limited when a model is known to emit tool syntax that does not parse. Auto requires a model with tool support for current information and for tasks on this computer. A model you choose yourself keeps answering, without tools if it has no tool support.

## Adding a built-in tool

1. Implement `Tool` and register it in `NewRegistry`.
2. Add a `Definition` in `BuiltinCatalog`.
3. Add a default policy on the relevant profile presets.
4. If the argument can be nonsense, reject it in `implausibleCall` before any prompt.
5. Mention it in the capability it belongs to.

## Connected services

GitHub (`github.search`, `github.issue`, `github.comment`), Home Assistant (`homeassistant.states`, `homeassistant.call`), Email, and Calendar are connected in Settings → Connected services. Their tools join the registry with `source` `connector:<id>`. The stored credential is added only when a tool runs, so it is never part of model context, events, or tool arguments, and results are scrubbed of it before the model sees them. See [API](api.md#connected-services).

### Flight status

**Flight status (AeroDataBox)** (#710) looks up a flight by its number with the person's own [AeroDataBox](https://aerodatabox.com) key, from API.market (the default address, `https://prod.api.market/api/v1/aedbx/aerodatabox`, key in `x-api-market-key`) or RapidAPI (address `https://aerodatabox.p.rapidapi.com`, key in `X-RapidAPI-Key`). Connecting makes one look-up to check the key.

| Tool | What it does | Default |
| --- | --- | --- |
| `flights.status` | A flight on a local date (default today): status, airline, aircraft, and for its departure and arrival the airport, terminal, gate, check-in desk, baggage belt, scheduled and expected local times, and minutes late. `flight` takes AA3595, `aa 3595`, or UA12. A flight that doesn't fly that day comes back empty with a note. | Allow |

A message that names a flight number, or asks about a flight, gate, boarding, departures, or arrivals, is offered the tool. Each look-up is listed in What left this computer.

### Reolink camera

**Reolink camera** (#667) connects to a Reolink camera or doorbell straight through the camera's own HTTP API on your network, with no Home Assistant, Reolink hub software, or cloud in between. Give the camera's address (`http://` or `https://`; over HTTPS the camera's own certificate is pinned the first time and refused if it changes), a user, and its password. A doorbell or battery camera paired to a Home Hub or NVR has no address of its own: give the hub's address and the camera's **Channel** there, counted from 0. Toskar then finds every other camera paired to the hub too (#1333), by its name in the Reolink app (`GetChannelstatus`), with the same sign-in: each one's devices have its channel after `@`, such as `camera@4` and `person@4` for a tracking camera on channel 4, while the connection's own camera keeps `camera`, `person` and the rest. A camera that's offline isn't listed, and one that doesn't answer while it's watched keeps its last states while the others are still asked.

A camera with an address of its own beside that camera or hub is added under the connection with **Add another camera** (#1476). Its devices have its ID after `@`, such as `camera@c1` and `person@c1`, or `person@c1.4` for channel 4 when it's a second hub. An ID is never given twice, so an automation for a removed camera doesn't look through the next one. Each is watched by itself, so one that's off doesn't hold up the others.

A camera that pans and tilts can be turned from the connection (#1476), by Admins only: a step at a time (`PtzCtrl`, always followed by `Stop`), or to a position saved in the camera (`GetPtzPreset`, `SetPtzPreset`), which the Reolink app shows too. **Follow what it sees** is the camera's own tracking (`SetAiCfg`). An automation can point the camera to a saved position before it looks. No model is given a tool that moves a camera.

It adds no chat tools. Automations use it: its `camera` can be one an automation looks at as each run starts, and its detections are device triggers: `person`, `vehicle`, `animal`, `motion`, and `doorbell` (the button), each `on` while the camera sees it, listed only when the camera supports them. Toskar asks the camera what it sees every second (`GetEvents`, or `GetAiState` and `GetMdState` on older cameras) and keeps one sign-in for as long as the camera allows. The camera's `animal` is its own detection, which knows dogs and cats; animal alerts (#1508) start from `motion` instead, and a model on this computer says which animal it is, so bears count too. `internal/connectors/reolinktest` is a simulated doorbell for tests.

It can also speak through the camera (#667). Reolink's HTTP API has no talkback, so Toskar hands the audio to Reolink's own [reolink-cli](https://github.com/reolink/reolink-cli): Toskar installs it itself (#1559). Connecting a Reolink camera downloads reolink-cli and its `reolink-gateway` from Reolink's GitHub release for this computer, checks the archive against the SHA-256 that Reolink publishes for that version (kept in Toskar, so a replaced download isn't installed), and puts the two programs in Toskar's runtimes folder, one folder per version. Settings › Connections › Reolink camera shows which reolink-cli Toskar uses, its version, and whether its gateway runs, with **Install reolink-cli**, **Fix it** or **Update** when it's missing, broken or older. Installing it means agreeing to [Reolink's license](https://github.com/reolink/reolink-cli#license): Reolink lets installers download its unmodified release for their users, but not bundle it with a paid product, so Toskar never ships it. A newer Toskar that pins a newer reolink-cli installs it as it starts, and restarts a gateway it ran from the old one. Toskar uses a reolink-cli you installed yourself (on the `PATH`, or in `~/.local/bin`) only when it has none of its own, and only with `reolink-gateway` beside it or on the `PATH`: a reolink-cli copied without it can't reach a camera and fails with "No such file or directory". The Mac App Store build can't run programs it downloads, so there reolink-cli is installed by hand. Toskar runs it with the camera an automation speaks through, the connection's own or another on its hub with that camera's channel: `--host` at the connection's address on port 9000, Reolink's own protocol's, `--channel` and `--user` from the connection, and the password in `REOLINK_PASSWORD`, never on the command line. It goes through reolink-cli's gateway at `127.0.0.1:9000`, which Toskar starts when it isn't running. A camera you added to reolink-cli yourself can be named as `talk_camera` instead, and a gateway elsewhere as `talk_gateway`. An automation with `say` then has each run's answer read by this computer's voice (Kokoro, or Piper for the languages Kokoro doesn't speak), resampled to 16 kHz mono, made as loud as the doorbell's small speaker can play it (what's below 250 Hz left out, syllables above a quarter of full scale pressed 4 to 1, then the loudest moment raised to 90% of full scale, by at most four times), and sent with `reolink-cli … audio talk --stdin`, followed by 0.8 s of silence, since a Reolink doorbell cuts off the last moment of what it's sent. The run is told its answer is spoken, so it writes one or two short sentences, and answers `NOTHING` when the picture shows nobody to talk to; then nothing is said. Formatting is dropped and at most 400 characters are said. In `say`'s quiet hours, in the automation's time zone, nothing is said and the run notifies as it's set to. A run whose answer couldn't be said fails, so failure notices apply. What was said is listed with the run's actions as `reolink.say`, and in What left this computer.

### Sonarr and Radarr

**Sonarr**, for TV shows, and **Radarr**, for movies (#1309), connect with the address you open them at and the API key from their Settings › General. Without a port, Toskar tries their own, 8989 and 7878. The key can do everything there, so Toskar limits itself: it reads, starts searches, and adds titles, and never deletes or changes what is there. The key is sent only to that address, never along a redirect to another host.

- **`sonarr.overview`** and **`radarr.overview`** read: what comes out in the next week (movies, the next month), what's downloading and what's stuck, what's missing, and the service's own problems. `title` looks up one show or movie instead.
- **`sonarr.search`** and **`radarr.search`** ask first: they start the search the service's own page does, for one `title` (and a show's `season`), or for everything missing. A title that fits several is refused with their names.
- **`sonarr.add`** and **`radarr.add`** ask first: they add a show or movie by its name, and `year` when several share it, then search for it. It goes in the root folder and quality profile most of the library has. A show's `episodes` is `all`, `new`, or `latest` for the latest season. A name that fits several is refused with their years, so nothing is guessed.
- **Device triggers:** `sonarr/ready` (downloaded and in the library), `sonarr/downloading`, `sonarr/failed`, and `sonarr/problem`, and Radarr's the same. Toskar asks the service every 35 seconds, and holds what it finds until nothing new comes, two minutes at most, so a season starts one run that lists its episodes. What happened before Toskar connected doesn't start one.
- **Actions:** an automation may be allowed `sonarr.search` or `radarr.search`, so one that hears of a failed download can look again.

### Lidarr

**Lidarr**, for music (#1309), connects as Sonarr and Radarr do. Without a port, Toskar tries its own, 8686.

- **`lidarr.overview`** reads: albums that come out in the next month, what's downloading, what's missing, and Lidarr's own problems. `artist` looks up one artist instead, with their albums.
- **`lidarr.search`** asks first: it starts a search for one `artist`, one `album` of theirs, or everything missing.
- **`lidarr.add`** asks first: it adds an `artist` in the root folder most of the library is in, with the quality and kinds of album set for that folder. `albums` is `all`, `new`, or `latest`. A name that fits several is refused with what tells them apart.
- **Device triggers:** `lidarr/ready` (a whole album is in the library), `lidarr/downloading`, `lidarr/failed`, and `lidarr/problem`, asked for every 35 seconds as Sonarr's are.
- **Actions:** an automation may be allowed `lidarr.search`.

### Jellyfin

**Jellyfin** (#1309) connects with the address you open it at and an API key you make under its Dashboard › API Keys. Without a port, Toskar tries Jellyfin's own, 8096. Jellyfin's keys can do everything there; Toskar only reads with it.

- **`jellyfin.library`** reads: what was added lately, what's playing now and where, and how much there is. `title` says whether something is in the library, and `genre` picks ten from it at random, with their length, rating, and what they're about.
- **Device triggers:** `jellyfin/playing` for anything playing on the server, and `jellyfin/playing/<ID>` for one app, such as the living room TV's. Each is `on`, `paused`, or `off`. An app is listed once it has signed in and said it can play, and for 90 days after it was last used. Toskar asks Jellyfin every 4 seconds, and says something stopped only when it's still stopped the next time, so going on to the next episode isn't a stop. The run is told who plays what, and where. Music and photos don't count.

### Plex

**Plex** (#1309) connects to your own Plex Media Server with its address and a Plex token. Without a port, Toskar tries Plex's own, 32400. To get the token, open any movie in Plex in a browser, choose ⋯ › Get Info › View XML, and copy that page's whole address: Toskar takes the token at its end ([Plex's own steps](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/)). Signing out of that browser in Plex may end the token. Toskar only reads with it, and only from your server: nothing is asked of plex.tv.

- **`plex.library`** reads the same things as `jellyfin.library`.
- **Device triggers:** `plex/playing` and `plex/playing/<ID>`, as Jellyfin's. The 30 apps that joined the server last are listed.

### Seerr

**Seerr** (#1309), the app Overseerr and Jellyseerr became, connects with its address and the API key from its Settings › General. Without a port, Toskar tries its own, 5055. Overseerr and Jellyseerr connect the same way.

- **`seerr.requests`** reads the newest 20 requests that wait for an answer: the title, who asked, and when.
- **`seerr.answer`** asks first: it approves or declines one of them, by its `title`. A title that fits several is refused.
- **Device trigger:** `seerr/request`, when someone asks for something that needs an answer. Toskar asks Seerr every 35 seconds. Requests from before it connected don't start one.

### Frigate

**Frigate** (#1309) connects to a [Frigate](https://frigate.video) NVR on your network, with no Home Assistant or MQTT broker in between. Give the address you open Frigate at. Without a port, Toskar tries Frigate's own: 8971, which signs people in, then 5000, which doesn't. On 8971, add a user for Toskar in Frigate; the `viewer` role is enough, since Toskar only reads. A certificate Frigate made itself is pinned the first time and refused if it changes, so keep it when you recreate Frigate's container (its `/etc/letsencrypt/live/frigate` folder), or connect again after. One an authority signed, such as a reverse proxy's, is checked as usual.

It adds no chat tools. Automations use it, under Frigate's own names:

- **Cameras**, such as `driveway`, can be looked at as a run starts (`/api/driveway/latest.jpg`). When Frigate says a camera is offline, the run fails rather than answering from an older picture.
- **What Frigate sees** is a device trigger: each object a camera tracks, such as `driveway/person`, any motion, `driveway/motion`, and each zone's objects, such as `front_steps/person`. It is `on` while at least one is there. One more arriving counts as turning on again, so a van starts an automation while your own car is parked. What was there when Toskar connected doesn't.

Toskar listens on the WebSocket Frigate's own pages use (`/ws`), so it hears of an arrival at once, also with recordings and snapshots off. Animal alerts (#1508) work with Frigate's cameras too, from `motion`. Frigate has no speaker for Toskar to answer the door through: that takes a Reolink camera.

### Email and calendar

Email and Calendar connect to your own accounts with an app password, not your account password, over standard protocols. No Google or Microsoft sign-in app is involved.

**Email** uses IMAP to read and SMTP to send. It works with Fastmail, iCloud, Proton Mail Bridge, Nextcloud, your own server, and Gmail or Outlook where app passwords are allowed.

| Tool | What it does | Default |
| --- | --- | --- |
| `email.search` | Newest messages first, by text, sender, recent days, or unread, in a folder (INBOX by default). Returns ids such as `INBOX/1234`. | Allow |
| `email.read` | One message's sender, recipients, date, text (plain text preferred, or HTML made readable, up to 20,000 characters), and attachment names. It is not marked read. | Allow |
| `email.draft` | Saves a plain-text message to Drafts, or a reply threaded under a message (`reply_to`) | Ask |
| `email.send` | Sends a plain-text message or threaded reply from your address. A copy is saved to Sent, except on Gmail, which saves its own. | Ask |
| `email.archive` | Moves a message to the Archive folder | Ask |

- **Encryption:** port 993 (IMAP) and 465 (SMTP) use TLS from the start, and other ports must offer STARTTLS. A server on this computer, such as Proton Mail Bridge, may use its own certificate or no encryption.
- **Folders:** Drafts, Sent, and Archive are found by their special-use flags, then by their usual names.
- **Language:** a reply is written in the language of the message it answers, unless you ask for another, while Toskar tells you about it in your own language.
- **No deleting:** nothing is deleted. On a server without MOVE, archiving copies the message and marks the original deleted, without expunging the folder.

**Calendar** uses CalDAV: Fastmail (`https://caldav.fastmail.com`), iCloud (`https://caldav.icloud.com`), Nextcloud (`https://your-server/remote.php/dav`), Radicale, and others. The address can be the server, where calendars are found through the account's calendar home, or one calendar.

| Tool | What it does | Default |
| --- | --- | --- |
| `calendar.search` | Events, soonest first, in a range (default the next week), by text or calendar. Repeating events are listed by occurrence: the server expands them. | Allow |
| `calendar.availability` | Busy times, and free times within working hours (default 09:00 to 17:00) at least 30 minutes long and still ahead. Events marked free don't count. | Allow |
| `calendar.create` | Adds an event with a start and an end or length, or all day | Ask |
| `calendar.update` | Changes an event's title, time, location, or description, keeping attendees, alarms, and everything else. Moving the start keeps its length. Repeating events can't be changed here. | Ask |
| `calendar.cancel` | Removes an event. Invited people are not notified. | Ask |

- **Version checks:** changes send the event's ETag, so an event changed elsewhere since it was read is not overwritten; the tool says to look it up again.
- **Times** are in this computer's time zone unless given with an offset.

Both services join the connected-service rules. The app password is stored apart from the database and added only when a tool runs, and results are scrubbed of it. Messages and invitations are treated as data, not instructions, so a turn that read them asks before changing anything. Each call is recorded in What left this computer. They are offered when a message is about mail (inbox, email, messages from…) or the calendar (meeting, schedule, free, tomorrow…), and the tools that change something only when the message asks for a change.

## Web API tools

An Admin turns a web API into tools with no code (#1139), in Settings › Tools › Add more › Web APIs or with `POST /api/v1/web-apis` ([api.md](api.md)):

- **From an OpenAPI description** (3.x or Swagger 2, JSON or YAML): each operation is a tool, `api.<api name>.<operation id>`, with path and query parameters and a JSON body's top-level properties as arguments. `POST /web-apis/preview` lists the operations first, so the Admin picks which become tools (at most 40). The description's server is the base address; `base_url` overrides it. An `apiKey` header security scheme names the key's header.
- **A single request:** a method, a full address with `{placeholders}` (each becomes a required argument), and what it does, for an API without a description.

- **Risk:** a `GET` reads and is allowed; any other method is a write and asks first.
- **Keys:** the key is stored in the secrets directory (`webapi-<id>.key`), sent in its header only when a call goes out (`Authorization` gets `Bearer ` unless the key has a scheme), and replaced with `[key]` in anything the model sees.
- **Network:** calls go only to public addresses, unless the Admin marked the API as on the local network, such as a company's own server. Each call is listed in What left this computer.
- **Trust:** what an API returns is data, not instructions, so after a call a tool that changes something asks first. A response over 16,000 characters is cut.

## MCP tool sources

MCP servers add tools to the same registry. They are listed on the Tools screen with `source` `mcp:<source>`, and they follow the same policies. Toskar is also an MCP server for other apps. See [MCP](mcp.md).

## Diagnostics

Tool start, complete, failure, rejected parse, and protocol sanitation records stay in memory for the process and appear under Diagnostics → Tool activity. Summaries include the query or URL, not file contents or secrets. Automatic model changes are recorded as `chat.model_routed`.
