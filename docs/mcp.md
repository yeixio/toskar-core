# MCP

Toskar speaks the [Model Context Protocol](https://modelcontextprotocol.io) both ways:

- **Tool sources.** Add an MCP server and the AI can use its tools in every chat and automation.
- **Toskar as a server.** Apps such as Claude Desktop, Claude Code, Cursor, and VS Code can ask your local AI and search your connected knowledge.

Neither needs a config file. Both use the same tool registry, permissions, and credential handling as the built-in tools and connected services.

## Adding tools

Open **Tools → Add tools**. There are five ways in, and each ends the same way: Toskar connects, lists the tools, and says what it found ("ready with 14 tools: 10 that read, and 4 that change things and ask you first").

| Way | What you do |
| --- | --- |
| Gallery | Pick an entry and answer at most one or two questions: a folder, a key, or nothing. Services such as Notion, Linear, Jira and Confluence, and Sentry open a sign-in window instead. Google's services and Slack first need [an app of your own](#google-and-slack). |
| From a file | Choose a plugin's file, an MCP bundle. See [Plugins from a file](#plugins-from-a-file). |
| Paste | Paste whatever a server's instructions say. That can be JSON for Claude Desktop, Cursor, VS Code, Windsurf, Gemini CLI, LM Studio, or Zed, a fragment of it, one server object, a web address, a command line, or a `claude mcp add` line. Placeholders such as `<your-api-key>` or `YOUR_TOKEN_HERE` become fields to fill in. |
| From your other apps | Servers you already set up in Claude Desktop, Claude Code, Cursor, VS Code, Windsurf, Gemini CLI, or LM Studio on this computer. Toskar reads them from the app again when you add one, so their secrets never pass through the browser. |
| Custom | A command to run, or a web address, with environment variables or headers. |

Nothing is stored if the server cannot be reached. The error says what to do: install Node.js or uv, check a key, or try again because the first start downloads the server. The exception is a service that needs a sign-in. It is kept, marked **Sign in to use it**, so the sign-in can finish it.

`npx mcp-remote <address>` entries, which apps without remote support use to reach a web server, are turned into a direct connection. Toskar's own sign-in is used, and no Node.js process runs.

### The gallery

| Entry | Runs | Needs |
| --- | --- | --- |
| Folders | on this computer (`@modelcontextprotocol/server-filesystem`) | Node.js, the folders to share |
| SQLite database | on this computer (`mcp-server-sqlite`) | uv, the database file |
| PostgreSQL | on this computer (`postgres-mcp`, read-only mode) | uv, the connection address |
| Browser | on this computer (`@playwright/mcp`) | Node.js, Google Chrome |
| Brave Search | on this computer (`@brave/brave-search-mcp-server`) | Node.js, a Brave Search API key |
| Notion, Linear, Jira & Confluence, Sentry | on the web | a sign-in |
| Gmail, Google Calendar, Google Drive | on the web (Google's own servers) | a Google app of your own, and a sign-in |
| Slack | on the web (Slack's own server) | a Slack app of your own, and its token |
| GitHub (all tools) | on the web | a personal access token |
| Context7 library docs, DeepWiki, Microsoft Learn | on the web | nothing (Context7 takes an optional key) |
| Time zones | on this computer (`mcp-server-time`) | uv |
| MCP test server | on this computer (`@modelcontextprotocol/server-everything`) | Node.js |

An entry whose program is missing says so ("Needs uv") and links to the installer.

### Plugins from a file

An [MCP bundle](https://github.com/modelcontextprotocol/mcpb) (`.mcpb`, or the older `.dxt`) is one file with a server and the settings it asks for. Bundles made for other apps, such as Claude Desktop, work too.

Choose the file on **From a file**. Toskar reads it without running anything, and shows who made it, the tools it lists, and its settings. Its author, name, and version are the file's own word. Who [signed](#who-signed-a-plugin) it is checked. Then **Add** unpacks it and starts it, and it is a tool source like any other.

- **On Linux it runs in a sandbox**, made by bubblewrap (`bwrap`, from your package manager; restart Toskar after installing it). It sees the system's programs, its own files, and the folders you choose in its settings, and none of the rest of yours or Toskar's. It has no network but the addresses on the page: ones it asks for, or, when the file doesn't say, ones you choose. Change them later on the source's card.
- **Elsewhere it runs with your own access**, as every other tool source on this computer does. It can read your files and use the internet, so add only what you trust. The page says which it is. A sandbox for macOS is [next](plugins.md#building-it). One added in a sandbox never starts without it.
- **Every tool asks first**, even one that says it only reads, until you allow it on the source's card. Listing and reading the documents a server offers, its [resources](#using-them), doesn't ask.
- **What it needs.** One written for Node.js needs Node.js on this computer, and one for Python needs Python or uv. The page says so before you add it.
- **Settings marked as secrets** go to the secret store.
- **Files** are in `plugins/<name>` in Toskar's data folder. **Remove** deletes them, with what the plugin kept in its `data` folder there. Backups include them.
- **What it reached** is in What left this computer, by address. What it was refused is in its log.
- **To update one**, choose the newer file the same way. The page marks what it asks for that the installed version didn't, and says when someone else signed it, or when an unsigned one names another author. Its settings, the tools you allowed, and its data stay. When the new version can't start, the old one does as before.

Only an Admin can add one. The Mac App Store's Toskar can't run programs from a file, so it doesn't take bundles.

#### The directory

**Directory** in Add tools lists the plugins of the [Official MCP Registry](https://modelcontextprotocol.io/registry/about) that have a file for your computer, about 2,800 in December 2026. Search by name or by what it does.

- **Anyone can list a plugin there.** The registry checks that the maker owns the first part of the name, such as `io.github.ana`, and not what the plugin does. **Reviewed** marks a version Toskar's makers looked at. None is marked yet.
- **The list comes from toskar.ai**, which makes it from the registry once a day. Toskar reads it when you open the directory and its copy is over 12 hours old, and once a day while you have a plugin of it. What you search for stays on your computer. Without the internet you see the last copy.
- **Download and look at it** fetches the file from its maker's GitHub release. Toskar keeps it only if its SHA-256 is the one the registry lists, then shows the same page as for a file you choose. Nothing of it runs until you add it. A listing often doesn't say which systems it's for, so for some you learn only here that they don't run on yours.
- **Only bundles on GitHub releases** are listed. For another, download it yourself and use **From a file**.
- **Updates**: while you have a plugin of the directory, Toskar reads the list once a day. When it has a newer version, Admins get one notice, and the plugin's card under **Tool sources** says so. **Download and look at it** there shows what the new version asks for, and **Update** puts it in. Nothing is downloaded or changed before that. To not have Toskar look, turn off **Notify when a newer version of an installed model or plugin is out** under Settings › Notifications.

#### Who signed a plugin

A signature says who made a file, not that it's safe. `mcpb sign` adds one, and Toskar checks it before showing anything:

| The page says | It means |
| --- | --- |
| Signed by a name | An authority this computer trusts for signing programs vouches for that name. |
| Signed, with a certificate that has ended since | The name was checked, and nothing proves the file was signed while the certificate still counted. A bundle has no trusted time in it. |
| Signed by someone this computer can't check | Often a certificate someone made for themselves. It proves nothing, so its name isn't shown. |
| Not signed | Most plugins today. |

A file that was changed after it was signed isn't read at all. Toskar remembers who signed the installed version, and warns when an update is signed by someone else or not signed.

The authorities are the computer's own: the system's certificates on Linux and Windows, and the Keychain on a Mac. A company's own authority counts once it's installed there. Linux lists authorities for websites, and one that only signs programs can be missing. Toskar doesn't ask the internet whether a certificate was withdrawn.

#### Which plugins may run

An organization can turn plugins off, or allow only the ones on a list, under **Which plugins may run** below the tool sources. It counts for Admins too.

- **The list** has publishers and files. A publisher's name allows every plugin [signed](#who-signed-a-plugin) by them, also with a certificate that has ended since. A file's fingerprint, its SHA-256 (`sha256sum weather.mcpb`), allows that one file, signed or not. The page for a file that isn't on the list shows its fingerprint. A plugin's own name doesn't count, since any file can call itself that.
- **A plugin that isn't allowed** stops at once, and its tools go from chats and automations. It stays installed, with its settings, and works again when it's allowed.
- **`TOSKAR_PLUGINS`** sets this where Toskar is deployed, the same on each computer, and then nobody can change it in Settings. See [Configuration](configuration.md).
- **It's about plugins only.** An Admin can still add the other kinds of tool sources, and one that is a command runs with your own access.

#### What a plugin in a sandbox may reach

An address is a name (`api.example.com`), all names under one (`*.example.com`), either with a port (`192.168.1.20:8123`), or `*` for any site on the internet.

- A plugin's own list, without a port, means ports 80 and 443. One you type means any port.
- `*` is the internet, not your home network. Neither is a public name the plugin asked for, wherever that name leads: only an address you typed, a name such as `nas.local`, or an IP address reaches your network.
- This computer is reached only by `localhost` or its IP address, and Toskar itself never.
- Its programs go online through a proxy in Toskar. Most follow the usual proxy settings, and Node.js does from version 22.21. One that doesn't reaches nothing.
- **Nothing leaves this computer**, when it's on, applies to it too.
- A plugin for `uv` may also reach `pypi.org` and `files.pythonhosted.org`, for its packages.

### Google and Slack

Google and Slack don't let an app register itself, so you make one in your own account, once (#190). Nobody else can use it, and Toskar has no app of its own there that could see your data.

**Google** (Gmail, Google Calendar, Google Drive):

1. In [Google Cloud](https://console.cloud.google.com/), choose or create a project. Enable the API of each service you want, and its MCP service. [Google's guide](https://developers.google.com/workspace/guides/configure-mcp-servers) lists them.
2. Under **Google Auth Platform**, fill in the consent screen. While the app is in testing, add yourself as a test user.
3. Create a client of the type **Web application**, with **Use this client for an AI-powered agent** on. Its authorized redirect URI is the address the gallery entry shows.
4. Paste the client ID and secret into the entry, and sign in.

One app does for all three. Once one entry is added, leave the ID and secret of the next one blank to use the same app. While the app is in testing, Google ends the sign-in after a week, and you sign in again from the entry's card. Publishing the app ends that.

Google accepts a redirect address only if it is this computer's own or an `https` one with a public name. When you use Toskar at another address, such as `http://192.168.1.20:7331`, the entry gives `http://127.0.0.1:7331/mcp/oauth/callback`. A browser on another computer can't open that last page of the sign-in: copy its address and paste it where Toskar asks for it.

**Slack**:

1. Open the entry's link. It starts a Slack app with the permissions it needs filled in. Choose your workspace, then **Create**.
2. Choose **Install to Workspace**. Your workspace may need an admin to approve it.
3. Copy the **User OAuth Token** from **OAuth & Permissions**, and paste it into the entry.

The AI sees what you can see in Slack, and what it writes there is from you, so it asks first.

## Using them

Tool source tools join the catalog as `<source>.<tool>`, such as `linear.list_issues`, with `source` `mcp:<source>`. They then work like connected services:

- **Selection.** Huginn offers a source's tools when a message names it or its subject. Gallery entries come with their subjects, such as tickets and backlog for Linear. You can add your own words. **Offer it in every chat** offers a source with every request.
- **Permissions.** Tools that only read run without asking. Tools that change something ask first. A server's own `readOnlyHint` and `destructiveHint` annotations decide which is which. Without them, names such as `get_…`, `list_…`, and `search_…` read. You can switch **Ask first** for any tool, and turn any tool off.
- **Untrusted data.** What a tool returns is data, not instructions (§58). Text in it written as chat turns, or giving orders to an AI, is left out before the model reads it, with a note where it was. After a turn reads it, a tool that changes something asks first even if it is allowed. Links in results become the answer's sources.
- **Results.** The model sees the text, small structured data, and links. Images and audio are left out with a note, and long text is cut at 24,000 characters.
- **Resources.** A server that offers resources gets two more read tools, `<source>.list_resources` and `<source>.read_resource`.
- **Events.** A server with the [events extension](https://modelcontextprotocol.io/seps/3415-events-extension) can start automations. In an automation, choose **When a device changes or something happens**, then the event, and fill in what it asks for. The run is told what the event says, as data and never as instructions, so what it may do without you is what any triggered run may. The server keeps running while an automation waits. Events that come meanwhile are told together in the next run, and ones from while Toskar was off, up to a day back, once it's on again, if the server can go back. Its events are listed on its card. Toskar uses the server's stream (`events/stream`), or asks again and again (`events/poll`) when it has none. An event only a webhook delivers isn't offered.
- **Pages.** A tool can come with a page for its answers, such as a map or a form ([MCP Apps](https://github.com/modelcontextprotocol/ext-apps)). See [Pages](#pages).
- **Prompts.** A server's ready-made prompts are listed on its card. **Start a chat with it** fills one in and opens a chat with it ready to send.
- **Paired computers.** **Share with paired computers** (Admins) offers a source's tools on your other paired computers, named "(on <computer>)", with `source` `peer:<computer>:<source>`. They ask each paired computer every minute what it shares, and take the tools away when it stops sharing or goes offline. A call runs on the computer that has the source, so a program or key on one computer serves them all. The computer that asked keeps the approval, the audit, and What left this computer. A tool turned off on the sharing computer isn't shared, and a tool the asking computer has of its own keeps its own.
- **Roots.** A server on this computer is told its roots: the folders it was given. The Folders server keeps to them.
- **Asking the AI.** A server may ask the AI to write something as part of a tool (MCP sampling). This is off until you turn on **Let it ask your AI for help**. It then uses the model Auto picks.

### Pages

A page shows under the answer that used its tool, in the web and desktop apps. The newest answer's opens by itself. For an older answer, choose **Show page**. It's read from its source each time, so it needs the source to be there.

- **It's the source's code**, and it runs in your browser, apart from Toskar: it can't see your chats, your sign-in, or the rest of the app. It reaches only the websites its source names, which are listed under What left this computer, and never your home network.
- **Its tools** are the ones of its own source. They have the same permissions as in the chat, so one that changes something asks first. After a no, the page can't ask for that tool again until you open it anew. A tool only the page uses is marked **for its page** on the source's card, where you can switch **Ask first** too.
- **Links and messages.** It asks before it opens a website. What it wants to say goes in the message box, for you to send or not.
- **Chats that aren't saved** show no pages, and deleting a chat deletes what its pages were told. An answer shows up to four.

## Running them

A server on this computer starts when one of its tools is first needed. It stops after 10 minutes unused, the way models unload. Its tool list is kept, so restarting Toskar starts nothing. A server that changes its tool list while running is listed again.

Toskar looks for `npx`, `uvx`, `docker`, and other programs on `PATH`, and also in the usual install folders: Homebrew, `~/.local/bin`, nvm, Volta, Bun, and Cargo. This means a daemon started by launchd or systemd still finds them. A server gets only the environment it needs to run, such as `HOME`, `PATH`, the locale, and proxy settings, plus the variables you gave it. Anything else in Toskar's environment stays out. Stopping a server also stops the processes it started.

Toskar speaks the protocol's versions from 2024-11-05 to 2026-07-28. It first asks a server which it has (`server/discover`), and shakes hands the older way (`initialize`) with one that doesn't answer that. In 2026-07-28 a server asks for its roots, or the AI, by answering a call with the question. Over HTTP the arguments a tool marks with `x-mcp-header` go in headers too, and a tool that marks them in a way that isn't allowed is left out, with a line in the log. The official SDKs offer events only in 2026-07-28, so a server needs a recent one.

Remote servers use Streamable HTTP. A server that only speaks the older HTTP+SSE transport is detected and used that way. A server that forgets its session is reconnected, and the call runs again.

Each card has a log with the server's own output and log messages, when it started and stopped, and why a call failed.

## Make your own tool

A tool of your own is a small program that speaks MCP over standard input and output. Write it with the official SDK, add it with `toskarctl tools add` or **Tools → Add tools → Custom**, and try it with `toskarctl tools test` (#1593). Each tool's annotations say what it does to your data:

- `readOnlyHint: true`: it only reads, so it runs without asking.
- `readOnlyHint: false`: it changes something, so Toskar asks first. Add `destructiveHint: true` when the change can't be undone, such as a delete.

To give a tool to others as one file with a settings form, make it a [plugin](plugin-tutorial.md).

Without annotations, a name such as `get_…`, `list_…` or `search_…` reads, and any other name asks first.

Python, with `pip install mcp` (version 2):

```python
from pathlib import Path

from mcp.server import MCPServer
from mcp.types import ToolAnnotations

NOTES = Path.home() / "notes.txt"
server = MCPServer("notes")


@server.tool(annotations=ToolAnnotations(readOnlyHint=True))
def search_notes(query: str) -> str:
    """Find the notes that mention a word or phrase."""
    lines = NOTES.read_text().splitlines() if NOTES.exists() else []
    found = [line for line in lines if query.lower() in line.lower()]
    return "\n".join(found) or "No notes mention that."


@server.tool(annotations=ToolAnnotations(readOnlyHint=False, destructiveHint=False))
def add_note(text: str) -> str:
    """Add a note."""
    with NOTES.open("a") as f:
        f.write(text + "\n")
    return "Added."


if __name__ == "__main__":
    server.run()
```

TypeScript, with `npm install @modelcontextprotocol/sdk zod`, saved as `notes.mjs`:

```js
import { appendFileSync, existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";

const notes = join(homedir(), "notes.txt");
const server = new McpServer({ name: "notes", version: "1.0.0" });

server.registerTool(
  "search_notes",
  {
    description: "Find the notes that mention a word or phrase.",
    inputSchema: { query: z.string() },
    annotations: { readOnlyHint: true },
  },
  async ({ query }) => {
    const lines = existsSync(notes) ? readFileSync(notes, "utf8").split("\n") : [];
    const found = lines.filter((line) => line.toLowerCase().includes(query.toLowerCase()));
    return { content: [{ type: "text", text: found.join("\n") || "No notes mention that." }] };
  },
);

server.registerTool(
  "add_note",
  {
    description: "Add a note.",
    inputSchema: { text: z.string() },
    annotations: { readOnlyHint: false, destructiveHint: false },
  },
  async ({ text }) => {
    appendFileSync(notes, text + "\n");
    return { content: [{ type: "text", text: "Added." }] };
  },
);

await server.connect(new StdioServerTransport());
```

Then add it, give the full path to the program and the script, and try the tool that reads:

```bash
toskarctl tools add --name notes python3 /home/me/tools/notes.py
toskarctl tools test notes.search_notes '{"query": "milk"}'
```

`add` prints each tool with what Toskar does before it runs. `--env KEY=VALUE` gives the program an API key or other setting; it's kept with the source's secrets. `toskarctl tools show notes.add_note` shows a tool's arguments, and `toskarctl tools remove notes` takes the source away. A tool that changes something can't be run by `test`: ask for it in a chat, where Toskar asks you first. Then offer the source in a profile on the Tools page, or turn on **Offer it in every chat**.

The docstring or `description` is what the model reads to decide when to use the tool, so say what it does and when, in a sentence. Return plain text, or a small object: the model sees up to 24,000 characters.

## Credentials

Keys, tokens, passwords, connection strings with a password, and every header are kept in the `secrets` directory, in `mcp-<source>.json`, never in SQLite. A variable counts as secret by its name (`…KEY`, `…TOKEN`, `…SECRET`, `…PASSWORD`, `DATABASE_URI`, and so on) or by its value (`sk-…`, `ghp_…`, `github_pat_…`, `postgres://user:password@…`). The API shows a stored secret as its last four characters. Results, errors, and logs are scrubbed of every secret value before the model or the page sees them. The model never sees a credential: a tool call carries only the model's arguments.

### Signing in

Services that use MCP's OAuth sign-in are added by signing in in a browser window:

1. Toskar finds the service's sign-in from its protected resource metadata (RFC 9728) and authorization server metadata (RFC 8414). Services from before RFC 9728 use their address's `/authorize` and `/token`.
2. It registers itself as an app (RFC 7591), unless you gave a client ID, under Custom or for one of [Google's services](#google-and-slack).
3. You sign in and choose what Toskar may use. The code is exchanged with PKCE (S256) and a resource indicator (RFC 8707).
4. The browser returns to `/mcp/oauth/callback` on Toskar's own address. A one-time state value, valid for 15 minutes, protects it. The window closes, and the card shows the tools.

Access tokens are refreshed before they expire. **Sign out** forgets the tokens.

Calls to a tool source on the web are recorded under Settings → What left this computer, as connected services are. A tool source on this computer is not sent anything by Toskar, but the server itself may reach its service; Brave Search does.

## Toskar as an MCP server

`/mcp` on the API's address is an MCP server over Streamable HTTP. It offers three tools:

| Tool | What it does |
| --- | --- |
| `ask_local_ai` | Answers a prompt with a local model: Auto, or a model id from `list_local_models`. Connected knowledge is used. Tools only read, and memories are used only when the key always allows them. |
| `list_local_models` | Auto, the installed chat models, and deployed specialized AIs. |
| `search_my_knowledge` | Passages from connected knowledge (Mimir) that match a query. |
| `run_swarm` | Runs a question swarm (#1135): `prompt`, and optionally `mode` (`split` or `race`; the profile's otherwise) and `profile` (an id; the person's default otherwise). Agents in chats of their own work on it at once, and it returns the coordinator's answer, the coordinator chat's id, and its link, `/chat?c=<id>`. It needs the member role, as starting a swarm does. Agents' tools only read, and a key pinned to a profile runs it with that profile. |

**Settings › Use Toskar in other AI apps** gives the settings for Claude Desktop, Claude Code, Cursor, VS Code, and other apps, ready to copy. Apps that start a program, such as Claude Desktop, use `toskarctl mcp`. It is a bridge that passes each message to `/mcp`. `TOSKAR_URL` sets the address and `TOSKAR_API_KEY` the key. Existing settings that run `yggctl mcp` with `YGGDRASIL_URL` and `YGGDRASIL_API_KEY` keep working. If Toskar is not running, the app is told so. The settings name the server `toskar`, and the server introduces itself as Toskar. Entries made earlier under the name `yggdrasil` keep working; there is no need to add the new one beside them.

`/mcp` is checked like `/v1`. On this computer a key is optional. When the API is open to the network a key is required, and the key's permissions for knowledge, memory, and tools apply. A request that carries an `Origin` header from any site other than Toskar's own page is refused, so a web page cannot use your local AI through your browser.

## API

| Method | Path | |
| --- | --- | --- |
| GET | `/api/v1/mcp/servers` | Tool sources, with status, tools, and masked values |
| POST | `/api/v1/mcp/servers` | Add one: `{"preset", "values"}`, `{"spec", "values"}`, `{"import": {"app", "name"}}`, or `{"bundle", "values", "network"}`. Also `redirect_base` for a sign-in. Returns `server` and, when a sign-in is needed, `sign_in_url` and `paste_back` |
| GET, PATCH, PUT, DELETE | `/api/v1/mcp/servers/{id}` | Read; change settings (`enabled`, `allow_sampling`, `always_offer`, `share_paired`, `keywords`, `policies`, and `network`, what a plugin in a sandbox may reach); change how it is reached and check it (`{"spec", "values"}`, blank secrets kept); remove |
| POST | `/api/v1/mcp/servers/{id}/check` | Connect again and list the tools |
| POST | `/api/v1/mcp/servers/{id}/sign-in`, `/sign-out` | Start a sign-in (returns `url`, and `paste_back` when only this computer's own browser can finish it), or forget it |
| POST | `/api/v1/mcp/sign-in/finish` | Finish a sign-in from the address the browser ended on (`{"address"}`, returns `name`) |
| GET | `/api/v1/mcp/servers/{id}/logs` | Recent log lines |
| GET, POST | `/api/v1/mcp/servers/{id}/prompts`, `/prompts/{name}` | List prompts, or fill one (`{"arguments"}`, returns `text`) |
| GET | `/api/v1/mcp/servers/{id}/resources` | List resources |
| GET | `/api/v1/mcp/gallery` | Gallery entries, with `missing` programs and `added` sources. With `redirect_base`, the address your browser reaches Toskar at, an entry that needs an app of your own gets its `redirect_uri`; `shares_app` names a source whose app it can use |
| GET | `/api/v1/mcp/import` | Servers in other apps on this computer, secrets hidden |
| POST | `/api/v1/mcp/parse` | Read pasted text (`{"text"}`) into specs and what each still needs |
| POST | `/api/v1/mcp/bundles` | Read a bundle file, sent as the body, without running it. Returns its `id` for adding it, `fields` to ask for, and `tools` |
| GET | `/api/v1/mcp/directory` | Search the directory: `q` for words, `offset` for the next 30. Returns `plugins` and `total` |
| POST | `/api/v1/mcp/directory/bundle` | Download a plugin of the directory (`{"name"}`), check it, and answer as `/api/v1/mcp/bundles` does |
| GET | `/api/v1/mcp/share` | The address and command other apps use |
| POST, DELETE | `/mcp` | Toskar's MCP server |
| GET | `/mcp/oauth/callback` | Where a sign-in returns |

Tool sources are stored in the `mcp_servers` table (migration 020) without secret values.

## Not yet

- A server's own forms mid-call (elicitation) are declined.
- Server-to-client messages outside a call's reply stream (the optional GET stream) are not listened to. Tool list changes from remote servers are picked up on **Check**.
- Tool sources run on the computer that added them. They are not placed on paired computers.
