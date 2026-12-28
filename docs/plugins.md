# Plugins

> **Status (#587).** Built, but for a sandbox on macOS and Windows and the points under [Left open](#left-open). This page says why plugins are the way they are. To make one, follow the [tutorial](plugin-tutorial.md). To use one, see [MCP](mcp.md#plugins-from-a-file).

A plugin adds tools, automation triggers, and pages to Toskar without changing Toskar. Someone installs one file, reads what it asks for, and turns it on.

## What we decided

**A plugin is an MCP bundle.** #587 was written with a package format of our own, `toskar-plugin.json`. Since then the Model Context Protocol has covered nearly all of it, so Toskar uses those formats and adds only what they lack:

| #587 asked for | Now in MCP | Toskar adds |
| --- | --- | --- |
| A package with a manifest, a settings form, and translations | [MCP bundles](https://github.com/modelcontextprotocol/mcpb): a `.mcpb` file is a ZIP with a `manifest.json` | The permissions it asks for, under `_meta` |
| Tools | MCP tools, which Toskar already runs | A sandbox around the server |
| Triggers | The [events extension](https://modelcontextprotocol.io/seps/3415-events-extension) (`events/list`, `events/poll`, `events/stream`) | Each event as a device an automation can wait for. The official SDKs offer them from protocol version 2026-07-28 on |
| A web panel | [MCP Apps](https://github.com/modelcontextprotocol/ext-apps): a `ui://` page in a sandboxed frame | Where it is shown |
| `init`, `pack`, `sign` | The `mcpb` command | Nothing |
| A directory | The [MCP Registry](https://modelcontextprotocol.io/registry/about), which lists bundles with a SHA-256 | A list made for Toskar once a day, and which ones we reviewed |

What this buys: a bundle written for another app installs in Toskar, one written for Toskar works elsewhere, and there is no SDK or packer for us to keep up in three languages.

**The integrations in Core stay there.** #587 wanted Home Assistant, Frigate, Sonarr, and the others moved onto the framework. They are built, tested, and small, and moving them would make people install something to keep what they have. New integrations with a narrow audience are plugins; ones many people have may still go in Core.

**No WebAssembly part, for now.** MCP bundles have no such server type, so it would be ours alone.

## The manifest

An ordinary `manifest.json`, version 0.3 or later, with Toskar's part under `_meta`:

```json
{
  "manifest_version": "0.3",
  "name": "weather-station",
  "display_name": "Weather station",
  "version": "1.0.0",
  "description": "Reads your own weather station.",
  "author": { "name": "Ana" },
  "server": {
    "type": "node",
    "entry_point": "server/index.js",
    "mcp_config": {
      "command": "node",
      "args": ["${__dirname}/server/index.js"],
      "env": { "STATION_URL": "${user_config.address}", "STATION_KEY": "${user_config.key}" }
    }
  },
  "user_config": {
    "address": { "type": "string", "title": "Station address", "required": true },
    "key": { "type": "string", "title": "Key", "sensitive": true },
    "reports": { "type": "directory", "title": "Where to save reports" }
  },
  "compatibility": { "toskar": ">=1.19.0" },
  "_meta": {
    "ai.toskar": {
      "network": ["${user_config.address}", "api.weather.example"],
      "folders": [{ "setting": "reports", "write": true }],
      "keywords": ["weather station", "rain gauge"]
    }
  }
}
```

- **`network`** lists the hosts it may reach. A setting may stand in for one, since the address of a person's own station isn't known in advance. `"*"` is any host, and the install page says so plainly.
- **`folders`** names the settings of the type `directory` or `file` it writes to, with `"write": true`. It can read the others.
- **`keywords`** are words that show a message is about the plugin, as for any [tool source](mcp.md#using-them).
- **`compatibility.toskar`** is the oldest Toskar it works with. Events and Apps are found the way MCP finds them, when the server starts, so no contract version of ours is needed.

`sensitive` values go in Core's secret store. Translations use the manifest's own `localization`: the page for a plugin's file shows its description, settings, and tools in the reader's language, or the nearest one it has. Its name stays the same everywhere.

A bundle without `_meta["ai.toskar"]` still installs. Toskar can't tell what it needs, so the page says "It doesn't say what it needs", and an Admin chooses: no network, chosen hosts, or any.

## Installing, updating, removing

1. **Get the file.** From a file, a web address, or the directory. A listing's SHA-256 must match.
2. **Read it, run nothing.** Toskar checks the ZIP's paths (none may leave the folder, no links), its size, and the manifest.
3. **Ask.** One page shows who made it, whether it's signed, the hosts and folders it wants, and the tools it lists. Only an Admin can install.
4. **Unpack** to a folder of its own for each version, `plugins/<name>/<version>`, that the plugin can only read. What it writes goes to `plugins/<name>/data`.
5. **Fill in its settings, then start it.** From here it is a tool source: it starts when first needed, stops when idle, and has a log.

**Updates** are looked for once a day, for plugins of the directory ([built](mcp.md#the-directory)): Admins hear of each newer version once, and the old one runs until one of them looks at the new one and chooses it. The old version is kept until the new one has started once. Later: one that asks for nothing new, signed by the same publisher, may install on its own if the Admin allows that. One that asks for more, or whose publisher changed, still waits.

**Turning one off** stops its server and takes away its tools and triggers; automations that use it say why they wait. **Removing it** also deletes its folders and secrets, after asking.

## Safety

**A sandbox, or no plugin.** Today's MCP servers run with the person's own access, because the person pasted the command. A plugin comes from a stranger with an Install button beside it, so its process gets less:

| | How | State |
| --- | --- | --- |
| Linux | bubblewrap, as for Python the AI writes (`internal/codeexec`): its folders and nothing else, no network of its own | Built (`internal/plugbox`) |
| macOS | `sandbox-exec`, likewise | Built, for Python |
| Windows | Nothing yet | Plugins with a program aren't offered. Ones that only reach a web address are |
| Mac App Store app | Can't run programs it downloads | The same |

**Network through Core.** The sandbox has no network but one way out: a proxy in Core, reached by a Unix socket on Linux and one local port on macOS. It lets through the hosts the plugin was granted, by name, and refuses the rest. This is what [sandbox-runtime](https://github.com/anthropic-experimental/sandbox-runtime) (Apache 2.0) does, so it is known to work. What passes is listed in What left this computer under the plugin's name. A program that ignores the proxy settings reaches nothing, rather than everything.

Two limits to be honest about. The proxy sees a host's name, not what is sent to it, so a plugin allowed to read a folder and reach a host can send the one to the other; the install page says that when a plugin asks for both. And on a home network, a host allowed by address is allowed for every service on that port.

**The rest is as for any tool source:**

- What a plugin returns, and what its events carry, is data, never instructions.
- A tool that changes something asks first, whatever its annotations say. An Admin can allow one afterwards.
- A plugin can't add to what an automation may do. Its tools go on an automation's allowed actions one by one, by a person.
- It gets no key to Toskar's own API. If one needs chats or knowledge later, that is a permission of its own, designed then.

**Signatures** say who made it, not that it's safe ([built](mcp.md#who-signed-a-plugin)). An `.mcpb` can carry a PKCS#7 signature. Toskar shows the name from a certificate it can trace to a known authority, and says for the rest that nothing proves who made it. It remembers the publisher so an update from another stands out.

**Organizations** can turn plugins off, or allow only the ones on a list ([built](mcp.md#which-plugins-may-run)).

## Triggers

Built, for any tool source and not only plugins. A server that offers the events extension lists its events, each with a name and the arguments it takes. An automation's trigger names one as it names a device: connector `plugin`, device `<name>/<event>`, with the arguments beside it. Toskar uses `events/stream` when the server has it and `events/poll` otherwise; `webhook` is for servers on the web and isn't used. It keeps the cursor each answer gives, so nothing is missed or told twice when Toskar restarts.

Each automation has a wait of its own, so each keeps its own place. Unlike a device's changes, events that come during a run or the wait after it aren't dropped: the next run is told of them together. The server stays running while an enabled automation waits on it.

## Pages

Built, for any tool source and not only plugins ([how to use them](mcp.md#pages)). A tool with a `ui://` page shows it under its answer, in a frame with no access to Toskar's own page, cookies, or storage. The page talks to its own server through Toskar, and any tool it calls follows the same permissions as in chat. The phone apps don't show pages until they can show frames as safely; the answer's text is there.

What keeps a page apart:

- Its frame has the sandbox `allow-scripts allow-forms`, never `allow-same-origin`, and the page's own Content-Security-Policy says the same, so it holds in a tab of its own too.
- The policy names the websites the page asked for and nothing else. Only `https` and `wss` names on the internet count: a page runs in the person's browser, which could otherwise reach the home network. A sandboxed plugin's page gets no further than the plugin. With **Nothing leaves this computer** on, it gets nowhere.
- Toskar's own pages may frame only Toskar, so a page can't take its frame to a website.
- The frame's address is random and lasts ten minutes. No key goes to the page.
- Links and messages wait for the person. A page that stands alone in the menu waits until someone needs one.

## Building it

One pull request each, in this order. The first two are useful alone.

1. **Install an `.mcpb`** (built): the ZIP checks, the manifest, the settings form, and the install page, listing it with the other tool sources. Until step 2 it runs with the person's own access, as every command added today does, and the install page says so.
2. **The sandbox for servers and the network proxy,** on Linux (built) and macOS. Then that warning goes away there.
3. **Events as triggers** (built).
4. **Updates** (from a file: built), **signatures** (built), **and the organization's list** (built).
5. **Pages** under an answer (built).
6. **The directory** (built): the MCP Registry's bundles in Add tools, with the ones we reviewed marked. The registry asks apps to read it through a list someone keeps, so toskar.ai makes one every day (`plugins.json`). It has the bundles that are on a GitHub release and have a SHA-256.
7. **A tutorial** (built): [the weather station](plugin-tutorial.md), with its code in `examples/weather-plugin`.

## Left open

- **Windows.** The choices are an AppContainer, or a separate account with a firewall rule, as sandbox-runtime's alpha does. The second needs an administrator once, at install.
- **Node.js and Python.** A bundle of the type `node` or `python` needs one. Toskar has a Python of its own and no Node.js, so either it says what to install, as Add tools does, or it brings one.
- **Reviewing.** Who reviews plugins for the directory, and what "reviewed" promises.
