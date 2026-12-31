# Settings and navigation inventory

The source of truth for where every setting lives, as section 10 of [Navigation and settings](navigation-and-settings.md) asks. Audit and structure: #1374. Settings reorganization: #1321.

A check keeps this file complete: `web/src/features/settings/inventory.test.ts` fails when a field of `SettingsPatch` (`web/src/types/api.ts`) has no row here. Add the row in the same pull request as the setting.

Columns:

- **Where today** is the page and card in the web UI before 1.15's reorganization.
- **Category** is the place in the proposed structure below (section 3.2 and 3.3 of the standard).
- **Scope**: Account (each person's own), Application (this computer, or the whole team of computers), Resource (one model, profile, chat, automation, portal).
- **Complexity**: Basic, Advanced, Developer, Administrative (section 4.2).
- **Impact**: Behavioral, Visual, Security, Data, Network.

## 1. Settings stored in settings (`SettingsPatch`)

| Name | Key | Where today | Category | Scope | Complexity | Default | Dependencies | Impact |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Language of the app | `ui_locale` | Settings › General › Language | General | Account | Basic | Device language | none | Visual |
| Language of answers | `assistant_language_mode` | Settings › General › Language | General | Account | Basic | Automatic (the language you write in) | none | Behavioral |
| Answer language (fixed) | `assistant_language` | Settings › General › Language | General | Account | Basic | none | `assistant_language_mode` = language | Behavioral |
| Suggest a better model | `suggest_models` | Settings › Privacy › History | Personalization | Account | Basic | On | none | Behavioral |
| Thinking sound | `thinking_sound` | Settings › Voice | Voice | Account | Basic | On | none | Behavioral |
| Members can add their own avatar | `avatar_uploads` | Settings › Voice | Voice | Application | Administrative | On | none | Behavioral |
| Voice phrases | `voice_fillers` | Settings › Voice | Voice | Account | Advanced | Toskar's own | none | Behavioral |
| Avatar | `voice_avatar` | Settings › Voice | Voice | Account | Basic | Ratatoskr | none | Behavioral |
| Memory | `memory_enabled` | Memory page | Personalization | Account | Basic | On | none | Data |
| Learn from conversations | `memory_learn:<person>` | Memory page | Personalization | Account | Basic | On, or the Admin default | none | Data |
| Learn from conversations: on for everyone at first | `memory_learn_default` | Memory page | Personalization | Application | Administrative | On | Admin | Data |
| Hugging Face token | `huggingface_token` | Models › a model behind a license | Models (contextual) | Account | Advanced | none | none | Security |
| Show community ratings | `community_ratings` | Settings › Privacy › Community ratings | Models (contextual) | Application | Basic | Off | none | Network |
| Quality results | `quality_results` | Settings › Privacy › Community ratings | Models › Results (contextual) | Application | Basic | On | none | Network |
| Share benchmark results | `share_benchmarks` | Settings › Privacy › Community ratings | Models (contextual) | Application | Basic | Off | none | Network |
| Ask me to rate models | `ratings_prompts` | Settings › Privacy › Community ratings | Models (contextual) | Application | Basic | On | none | Behavioral |
| Check for updates | `update_check` | Settings › About | About | Application | Basic | On | none | Network |
| Update dependencies automatically | `dependency_updates` | Settings › About | About | Application | Administrative | On | none | Network |
| Keep this version (per dependency) | `dependency_updates:<id>` | Settings › About › Dependencies | About | Application | Administrative | On (updates automatically) | none | Network |
| Kitten TTS version in use (after an update) | `kitten_version` | Settings › About › Dependencies (shown, set by updates) | About | Application | Administrative | Empty (the version Toskar was built with) | none | Network |
| stable-diffusion.cpp release in use (after an update) | `sdcpp_release` | Settings › About › Dependencies (shown, set by updates) | About | Application | Administrative | Empty (the release Toskar was built with) | none | Network |
| Newer Python packages in use (after an update) | `python_upgrades` | Settings › About › Dependencies (set by updates) | About | Application | Administrative | Empty (the versions Toskar was built with) | none | Network |
| AI news | `ai_news` | Settings › Privacy › AI news | News (contextual) | Application | Basic | Off | none | Network |
| Check links in answers | `check_links` | Settings › Privacy › Links in answers | Privacy & security | Application | Advanced | Off | none | Network |
| Problem reports | `problem_reports` | Settings › Privacy › Problem reports | Privacy & security | Application | Basic | Off | none | Data |
| Compact long chats | `compact_at` | Settings › Privacy › History | Chats & history | Application | Advanced | Normal | none | Behavioral |
| Save chat history | `save_chat_history` | Settings › Privacy › History | Chats & history | Application | Basic | On | none | Data |
| Delete old chats automatically (#232) | `chat_keep_days` | Settings › Privacy › History | Chats & history | Application | Basic | Never | none | Data, destructive |
| Sign out when unused (#232) | `sign_out_minutes` | Settings › Privacy | Privacy & security | Application | Basic | Never | none | Security |
| Save task history | `save_task_history` | Settings › Privacy › History | Chats & history | Application | Basic | On | none | Data |
| Computer name | `node_name` | Computers › this computer | Network & devices | Application | Basic | Host name | none | Visual |
| Local network access | `lan_api_enabled` | API Access › Local network access | Network & devices | Application | Administrative | Off | none | Security, Network |
| Access from anywhere | `remote_access_enabled` | API Access › Access from anywhere | Network & devices | Application | Administrative | Off | Local network access, subscription or relay | Security, Network |
| Port for access from anywhere | `remote_access_port` | API Access › Access from anywhere | Network & devices | Application | Advanced | 7333 | `remote_access_enabled` | Network |
| Public address | `remote_access_address` | API Access › Access from anywhere | Network & devices | Application | Advanced | Found automatically | `remote_access_enabled` | Network |
| Open the port on the router | `remote_access_port_mapping` | API Access › Access from anywhere | Network & devices | Application | Advanced | On | `remote_access_enabled` | Network |
| Your organization's relay | `remote_access_relay` | API Access › Access from anywhere | Network & devices | Application | Administrative | Toskar's relay | `remote_access_enabled` | Network |
| Relay enrollment secret | `remote_access_relay_secret` | API Access › Access from anywhere | Network & devices | Application | Administrative | none | `remote_access_relay` | Security |
| Find other computers | `discovery_enabled` | Computers › Available to add | Network & devices | Application | Basic | On | none | Network |
| Web UI on the network | `web_ui_enabled` | API Access › Service | Network & devices | Application | Advanced | On | `lan_api_enabled` | Network |
| Answer on Ollama's port | `ollama_port_enabled` | API keys › Ollama's port | Advanced › API keys | Application | Developer | Off | none | Network |
| Advanced mode | `advanced_mode` | Settings › AI behavior › Advanced mode | Advanced | Application | Basic | Off | none | Visual |
| Model lifecycle | `model_lifecycle` | Settings › AI behavior › Model lifecycle | Models & AI | Application | Advanced | Automatic | none | Behavioral |
| Keep models ready for | `idle_unload_minutes` | Settings › AI behavior › Model lifecycle | Models & AI | Application | Advanced | 15 minutes | `model_lifecycle` = automatic | Behavioral |
| Main chat model | `main_model_ready` | Settings › AI behavior › Model lifecycle, and a card at the top of chat until an Admin chooses | Models & AI | Application | Basic | Let Toskar manage (asked once) | `model_lifecycle` = automatic | Behavioral, Performance |
| Main chat model (which one) | `main_chat_model` | Settings › AI behavior › Model lifecycle, and Change on the chat card | Models & AI | Application | Basic | Auto | none | Behavioral, Performance |
| Step aside for games | `step_aside` | Settings › AI behavior › Model lifecycle, on a computer with its own graphics card (not a Mac) | Models & AI | Application | Basic | On | none | Behavioral, Performance |
| Copy models from your other computers | `nearby_downloads` | Settings › Models & AI › Download models | Models & AI | Application | Basic | On | Joined computers | Behavioral, Network |
| Animal alerts | `PUT /animal-alerts` | Automations, in Animal alerts, for each camera that notices motion | Automations | Per camera | Basic | Off; bear, moose and deer once on | A connected camera, a model that can see pictures (downloaded with it) | Behavioral |
| Wake when needed | `wake_when_needed` on `PATCH /nodes/{id}` | Settings › Computers, in a paired computer's Details | Computers | Per paired computer | Basic | Off | A network card set to wake that computer | Behavioral, Power |
| Keep running in background | `keep_running_in_background` | Settings › General | General | Application | Basic | Off (on while a schedule exists) | Automations with a schedule | Behavioral |
| Launch at login | `launch_at_login` | Settings › General (desktop app only) | General | Application | Basic | Off | Desktop app | Behavioral |
| Default profile | `default_profile_id` | Settings › AI behavior › Default profile | Models & AI | Application | Basic | General | Profiles | Behavioral |
| Run chats on | `default_execution` | Settings › AI behavior › Run chats on | Models & AI | Application | Advanced | Automatic | Paired computers | Behavioral |
| Download models | `download_behavior` | Settings › AI behavior › Download models | Models & AI | Application | Basic | Ask | none | Data, Network |
| How voice hears you | `voice_hearing` | Settings › Voice | Voice | Application | Basic | Fast | none | Behavioral, Data |
| Language voice hears | `voice_language` | Settings › Voice | Voice | Application | Basic | Detect each turn's language | none | Behavioral |
| Languages spoken here | `voice_languages` | Settings › Voice | Voice | Application | Basic | Any language | none | Behavioral |
| Wait when a pause sounds unfinished (Smart Turn) | `voice_smart_turn` | Settings › Voice | Voice | Application | Advanced | Off | none | Behavioral |
| Voice personas | `voice_personas` | Settings › Voice › Voice personas (Admins) | Voice | Application | Basic | None | Voices installed here | Behavioral |
| Your voice | `voice_persona` | Settings › Voice › Your voice | Voice | Account (#1319) | Basic | Each language's own voice | Voice personas | Behavioral |
| Storage limit for models | `model_storage_limit_gb` | Settings › Storage › Storage limit | Models & AI | Application | Advanced | Unlimited | none | Data |
| Notify when a task finishes | `notify_task_finish` | Settings › Notifications | Notifications | Account (#1391) | Basic | On | none | Behavioral |
| Notify when a computer goes offline | `notify_peer_offline` | Settings › Notifications | Notifications | Application | Basic | On | Paired computers | Behavioral |
| Notify about newer models and plugins | `notify_newer_models` | Settings › Notifications | Notifications | Application | Basic | On | none | Behavioral |
| Automation digest | `automation_digest` | Settings › Notifications | Notifications | Application | Basic | Off | Automations | Behavioral |
| Digest time zone | `automation_digest_zone` | Settings › Notifications (set from the browser) | Notifications | Application | Basic | Browser's zone | `automation_digest` | Behavioral |
| Terminal commands | `tool_terminal` | Settings › Privacy › Tool permissions | Privacy & security | Application | Advanced | Ask | Profiles can be stricter | Security |
| File changes | `tool_file_writes` | Settings › Privacy › Tool permissions | Privacy & security | Application | Advanced | Ask | Profiles can be stricter | Security |
| Git | `tool_git` | Settings › Privacy › Tool permissions | Privacy & security | Application | Advanced | Ask | Push always asks | Security |

## 2. Settings and controls stored elsewhere

| Name | Where today | Category | Scope | Complexity | Default | Impact |
| --- | --- | --- | --- | --- | --- | --- |
| Theme | Settings › General › Appearance (this browser) | Appearance | Account (per device) | Basic | Dark | Visual |
| New layout (experimental) | Settings › General › Appearance (this browser) | Appearance | Account (per device) | Advanced | Off | Visual |
| Personalization (tone, length, about you) | Settings › General › Personalization | Personalization | Account | Basic | none | Behavioral |
| Use this device's location (#1310) | Settings › General › Personalization (this browser), and Settings › Personalization in the phone app (that phone) | Personalization | Account (per device) | Basic | Off | Privacy |
| Your account (name, sign-in, PIN) | Settings, top | Account | Account | Basic | none | Security |
| Your devices (phones signed in as you) | Settings, top | Account | Account | Basic | none | Security |
| Microphone and auto gain for voice mode | Voice mode dialog (this browser) | Voice | Account (per device) | Basic | System default, auto gain on | Behavioral |
| Voice (voices, live voice, Kitten) | Settings › AI behavior › Voice | Voice | Application, with a per-person voice | Basic | Kokoro | Behavioral |
| Notification destinations | Settings › Notifications | Notifications | Application | Basic | none | Network |
| Your data stays private | Settings › Privacy | Privacy & security | Application | Basic | none | none (information) |
| Nothing leaves this computer (#232) | Settings › Privacy | Privacy & security | Application | Basic | Off | Network, Security |
| What left this computer | Settings › Privacy | Privacy & security | Application | Basic | none | none (record) |
| Access record (#232) | Settings › Privacy | Privacy & security | Application | Basic | Off, kept 6 years | Data, Security |
| Chat cleanup (delete old chats) | Settings › Privacy › History | Chats & history | Application | Basic | Keep | Data, destructive |
| Chats you're sharing (open links, each with Stop sharing; #1824) | Settings › History | Chats & history | Account | Basic | none | Data |
| Export all chats (JSON download) | Settings › History | Chats & history | Account | Basic | none | Data |
| Backup (folder, schedule, keep, passphrase; `backup_*` settings, passphrase in the secrets folder) | Settings › History › Backup | Chats & history | Application | Administrative | Off, keep 7, data folder's backups | Data, Security |
| Move Toskar to this computer (`/api/v1/move`) | Settings › Computers, once two computers are paired | Computers | Application | Administrative | None | A paired computer whose Admin allows it | Data, Security |
| Folders (data, models, runtimes, logs) | Settings › Storage › Folders | Models & AI (data and models), Advanced (runtimes, logs) | Application | Advanced | Platform default | none (information) |
| Version, build, source | Settings › About | About | Application | Basic | none | none |
| Reset application | Settings › Danger zone | Advanced › Danger zone | Application | Administrative | none | Data, destructive |
| API keys | API Access › API keys | Developer | Application | Developer | none | Security |
| Devices connected with a code | API Access › Devices | Network & devices | Application | Administrative | none | Security |
| Use Toskar in other AI apps (MCP) | API Access › Use Toskar in other AI apps | Connections | Application | Advanced | Off | Security, Network |
| External server | Models › External server | Connections | Application | Advanced | none | Network |
| Tools, sources, ComfyUI | Tools | Connections | Application | Advanced | Built-in tools | Behavioral, Security |
| Which plugins may run (`plugin_rules`, or `TOSKAR_PLUGINS`) | Settings › Tools › Tool sources | Connections | Application | Administrative | Any an Admin adds | Security |
| Turn a camera, its saved positions, and Follow what it sees (`/api/v1/cameras/move`, kept in the camera) | Settings › Tools › Connected services › Reolink camera | Connections | Per camera | Administrative | As set in the camera | Behavioral |
| People, roles, sign-in, PINs | People | People & portals | Application | Administrative | Owner only | Security |
| Portals | Portals | People & portals | Application | Administrative | none | Security, Network |
| Computers, deploy a model, join by command | Computers | Network & devices | Application | Administrative | This computer | Network |
| Performance, benchmarks | Performance | Advanced | Application | Developer | none | none |
| Diagnostics, logs, caches | Diagnostics | Advanced | Application | Developer | none | none |
| Per-profile model, tools, swarm | Profiles › a profile | Profile (contextual) | Resource | Basic to Advanced | none | Behavioral |
| Per-project knowledge and instructions | Chat › a project | Project (contextual) | Resource | Basic | none | Behavioral |
| Per-automation schedule, notify, history | Automations › an automation | Automation (contextual) | Resource | Basic | none | Behavioral |
| Per-model start, stop, remove, terms | Models › a model | Model (contextual) | Resource | Basic | none | Data |

## 3. Primary navigation today (web)

The sidebar has 15 destinations in three groups (`web/src/components/layout/Sidebar.tsx`):

- **Use:** Chat, Automations, Knowledge, Memory, News
- **Customize:** Models, Tools, Profiles
- **Administer** (folded): Train, Computers, People, Portals, API Access, Performance, Diagnostics

Settings is reached from the sidebar's footer.

## 4. Phone app today (`toskar-apps/mobile`)

Tabs: Chat, Activity, Models, Computers, Settings. Settings is one list: This iPhone (where chats run), Chat on the phone (web look-up, suggest models, memory), Language, Speed test, Computer (connected computer, encryption, version, forget), Computer settings (Memory, Personalization, Privacy), About, Danger zone. There is no Notifications section (toskar-apps #498).

### 4.1 Mac app today (`toskar-apps/desktop`)

The Mac app is the web UI in a window, so its Settings are the web UI's Settings, in the section 6 structure. **Settings…** (⌘,) in the app menu opens them. What the app adds itself (read from the code at toskar-apps `fe7e28d`, #1444):

| Control | Where | Scope | Notes |
| --- | --- | --- | --- |
| About Toskar Pro | App menu | Device | Version and credits |
| Settings… (⌘,) | App menu | Device | Opens Settings in the window; on Windows it's under File |
| Hide, Hide Others, Show All, Quit Toskar Pro (⌘Q) | App menu | Device | Quit also stops the local AI service |
| New chat (⌘N) | File | Device | |
| Undo, Cut, Copy, Paste, Select All | Edit | Device | The standard Edit menu, so text fields take ⌘C and ⌘V |
| Minimize (⌘M), Zoom, Close Window (⌘W) | Window | Device | Closing the window leaves Toskar running in the menu bar |
| Open Toskar Pro, Stop background service | Menu bar item | Device | Stop says it stops the local AI service and quits |
| Launch at login | Settings › General (`launch_at_login`) | Install | A web setting that the app applies as a login item |
| Menu and menu bar language | Follows the page's App language | Person | The page tells the app when it changes |
| Unlock (subscription) | Shown before the app opens, when not unlocked | Device | The Mac App Store paywall |

Against the section 11 checklist: it follows the web UI's results, and adds nothing that needs a place of its own. Two notes: there's no Help menu, which Mac apps usually have, and the menu bar item shows the text "Ygg" for a moment before its icon loads.

### 4.2 Apple TV app today (`toskar-apps/tv`)

The TV app has no Settings screen. Everything is in context:

| Control | Where | Scope | Notes |
| --- | --- | --- | --- |
| Who's watching? | The first screen, with more than one person | Device | Choose a person, or Add someone with a code from their own account |
| Not {name}? | Chat | Device | Back to Who's watching, keeping everyone |
| Disconnect | Chat | Device | Asks first, since connecting again needs a new code; tells the computer to forget the key |
| Projects | Chat | Person | Continue a chat in one of your projects |
| Report a problem | Chat | Device | Sends to the Toskar team, or a QR code to email it; an Admin can turn sending off |
| Try it without a computer, Leave the demo | Connect, Locked | Device | Sample answers only |
| Unlock, Restore | Locked | Device | Toskar Unlock, or unlock in the phone app |
| Language | The TV's own language | Device | No in-app choice |

Against the section 11 checklist, with no settings of its own, placement, grouping, labels and room to grow all hold; Disconnect is the one destructive action and asks first. Settings for the computer are changed on the computer or the phone, which fits a TV.

## 5. Audit against the section 11 checklist

| Checklist item | Web UI today | Phone app today |
| --- | --- | --- |
| Placement reflects how people understand it | No: Ratings, AI news and Links sit under Privacy; Voice and Advanced mode under AI behavior next to Model lifecycle; network settings split over Settings, Computers and API Access (#1244) | Mostly: but Memory appears twice (Chat on the phone and Computer settings) |
| Appropriate existing category | No: "AI behavior", "Storage" and "Danger zone" are groups the standard doesn't name; About holds the update switch and a Diagnostics link | Yes |
| Scope identified | No: per-person cards sit beside Admin-only ones with nothing saying which is which | Partly: "This iPhone" against "Computer" says it |
| Complexity classification | Partly: Advanced mode hides some controls, but Administer pages are all in primary navigation | Yes |
| Platform conventions | Yes for layout; no jump or search in a long page | Grouped list, yes |
| Navigation complexity | No: 15 primary destinations against about 5 to 7 | Yes: 5 tabs |
| Related settings grouped | No (see the first row) | Yes |
| Consistent, familiar labels | No: Norse names in the page kicker and tooltips (#1251); "Computers" in the sidebar, "nodes" in the URL | Yes |
| Advanced doesn't overwhelm basic | No: Run chats on, Model lifecycle, Tool permissions and Compact are on the default page | Yes |
| Accessibility | Yes (labels, focus, keyboard per design.md) | Yes |
| Destructive actions distinguished | Reset: yes, red and confirmed. Chat cleanup: confirmed, but sits among ordinary toggles in History | Reset: yes |
| Room to grow | No: every new feature adds a card to one page | Yes |
| Notifications findable | Yes | No (#498) |

## 6. Structure (signed off 2026-11-25, built in 1.15)

The web UI follows this since #1374's build: the sidebar in `web/src/components/layout/Sidebar.tsx`, Settings' pages in `web/src/features/settings/settingsNav.ts`, and old links in its `movedPages`. Community ratings are on the Models page and the AI news switch on the News page since #1391; Settings › Models & AI and Privacy & security link to them, so Settings' search still finds them. Notifications and Voice are open to Members since #1391: a Member sets their own task notices and thinking sound there, and the rest of each page stays an Admin's.

### 6.1 Primary navigation: 8 destinations

| Destination | Holds | Why |
| --- | --- | --- |
| Dashboard | What Toskar did over a range of days, the computers now, and what needs a look (#344). Admins only; Toskar still opens on Chat | An overview people come back to, or keep on a screen |
| Chat | Chats and projects | The main workflow, as in ChatGPT and Claude |
| Notes | Notes, recorded or typed, written out and summarized. Members and up | A workflow of its own that people start from cold, with a recording to begin at once; inside Chat's history it would take two steps to reach and be mistaken for Private notes, which no model reads |
| Automations | Automations and their runs | A workflow people return to |
| Knowledge | Knowledge sources | A workflow (add documents, ask about them) |
| Profiles | Profiles (assistants with their own instructions, model and tools) | ChatGPT's GPTs and Claude's projects are primary |
| Models | Installed models, the store, Train your own (as a tab) | "Browse models" is a primary destination in section 2.5 |
| News | AI news | A feed people read |

Settings stays at the foot of the sidebar with the account, as in ChatGPT and Claude. Memory moves into Settings › Personalization, where ChatGPT and Claude keep it. Tools, Computers, People, Portals, API Access, Performance and Diagnostics move into Settings (below). Train becomes a tab of Models.

### 6.2 Settings: a sub-navigation, one page per category

A left rail on wide screens and a grouped list at 390px, with a search over setting names, and the categories in two labelled groups so scope is always visible.

**You** (everyone, each person's own; section 3.3)

| Category | Contents |
| --- | --- |
| Account | Your account, sign-in and PIN, your devices |
| General | Language of the app and of answers |
| Appearance | Theme, New layout (experimental) |
| Personalization | Personalization, Memory, Suggest a better model |
| Notifications | Notification switches, digest, destinations, and on the phone the push switch |
| Voice | Voices, live voice, your voice |

**This computer and team** (Admins and the Owner; section 3.2)

| Category | Contents |
| --- | --- |
| Features | Each feature, Ready or Needs setup, and one Set up that installs what it still needs (#1355) |
| Models & AI | Default profile, Download models, Storage limit, model and data folders; Advanced: Run chats on, Model lifecycle |
| Chats & history | Save chats, save tasks, compact long chats, chat cleanup (destructive, set apart) |
| Network & devices | Computer name, Computers (pair, deploy, join), Find other computers, Local network access, Access from anywhere, Devices connected with a code. This settles #1244 |
| People & portals | People, roles, sign-in, PINs; Portals |
| Connections | Tools and sources, ComfyUI, External server, Use Toskar in other AI apps (MCP), Notification destinations link |
| Privacy & security | Your data stays private, What left this computer, Tool permissions, Links in answers, Problem reports |
| Advanced | Advanced mode, Performance, Diagnostics, runtime and log folders; Developer: API keys, Web UI on the network; Danger zone: Reset |
| About | Version, build, source, Check for updates |

Contextual moves (section 3.4), built: community ratings to the Models page and the AI news switch to the News page (#1391), per-automation history to the automation (#1335).

### 6.3 Names (#1251)

Plain names in every functional place: navigation, page titles, settings, buttons. Norse names stay only as decoration (the rune, the lore page, the About card), never as the label or the page kicker. "Computers" everywhere, and `/nodes` redirects to `/settings/computers`.

### 6.4 Links

Every moved page keeps its old path as a redirect: `/memory`, `/tools`, `/train`, `/nodes`, `/people`, `/portals`, `/api-access`, `/performance`, `/diagnostics`, and the `#` anchors into Settings used by notices, onboarding, the docs and the phone.

### 6.5 Phone app

Settings follows the same two groups as native grouped lists: **You** (Language, Notifications, Voice, Chat on the phone) and **Computer** (connected computer, Memory, Personalization, Privacy), then About and the Danger zone. Memory appears once.
