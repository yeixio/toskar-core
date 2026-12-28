# Build a plugin: a weather station

This makes a plugin that reads a weather station at home. The AI can ask it for the weather, an automation starts when it begins to rain, and a small page shows under the answer. The finished one is in [examples/weather-plugin](../examples/weather-plugin/), and each part below explains a piece of it.

A plugin is an [MCP bundle](https://github.com/modelcontextprotocol/mcpb): a ZIP whose name ends in `.mcpb`, with an MCP server and a `manifest.json`. Nothing in it is only for Toskar, so the same file works in other apps that take bundles. [plugins.md](plugins.md) has the reasons behind this.

You need Node.js 22 or newer, and Toskar 1.19 or newer. You don't need a weather station: `station.mjs` stands in for one.

## 1. Try the finished one

```bash
cd examples/weather-plugin
npm install
npx @anthropic-ai/mcpb pack . weather-station.mcpb
node station.mjs
```

The last command keeps running, and says where the station is. In Toskar:

1. Open Settings › Tools, then Add more, then Add tools, then From a file, and choose `weather-station.mcpb`.
2. Type `http://localhost:8100` as the station's address, and add it.
3. In a chat, ask "What does my weather station say?" and allow the tool.

If Toskar runs on another computer, run `station.mjs` there too: it answers only its own computer.

## 2. A tool

[server/index.js](../examples/weather-plugin/server/index.js) is an MCP server made with the official [TypeScript SDK](https://github.com/modelcontextprotocol/typescript-sdk). Toskar starts it when it's needed and talks to it over its input and output, so it opens no port. That also means `console.log` would get in the way: write notes for yourself with `console.error`, and find them in the plugin's log under Tool sources.

```js
server.registerTool(
  'current_weather',
  {
    title: 'Current weather',
    description: 'What the weather station in the garden measures now: temperature in °C, …',
    inputSchema: z.object({}),
    annotations: { readOnlyHint: true },
  },
  async () => {
    const now = await measure()
    return { content: [{ type: 'text', text: `${now.temperature} °C, …` }], structuredContent: now }
  },
)
```

- **The description is what the model goes by.** Say what the tool measures and in what units. Small models do better with one clear sentence than with a page.
- **`content` is for the model**, and `structuredContent` is the same as data, for the page.
- **`readOnlyHint` says it changes nothing.** Toskar still asks the first time, because it's the plugin's own word. A person can then allow it for good.
- **When something goes wrong, throw an error** that says what: "The weather station answered 401". The model reads it and can tell the person.

## 3. The manifest

[manifest.json](../examples/weather-plugin/manifest.json) says how to start the server and what to ask the person. Its `user_config` becomes the form, and `env` hands the answers to the program:

```json
"env": { "STATION_ADDRESS": "${user_config.address}", "STATION_KEY": "${user_config.key}" }
```

A setting marked `"sensitive": true` goes to Toskar's secret store and is never shown again.

Toskar's own part is under `_meta`, where other apps ignore it:

```json
"_meta": {
  "ai.toskar": {
    "network": ["${user_config.address}"],
    "keywords": ["weather station", "rain gauge"]
  }
}
```

- **`network`** is everything the plugin may reach. Here it's the address the person types and nothing else. In a sandbox, any other address is refused, and the plugin's log says so. Leave `network` out and the person has to choose for you.
- **`keywords`** are words that show a message is about the plugin, so its tools are offered then.
- To write files, ask for a folder with a setting of the type `directory`, and list it under `folders` with `"write": true`. Without that a sandboxed plugin can write only to its home folder, which is a `data` folder of its own.

**Other languages.** `localization` names a file for each language, which has only the words to change:

```json
"localization": { "resources": "mcpb-resources/${locale}.json", "default_locale": "en-US" }
```

[es.json](../examples/weather-plugin/mcpb-resources/es.json) has the plugin's description, its settings' titles and descriptions, and what its tools do, in Spanish. Someone in Mexico gets it too, since it's the nearest. What the file leaves out is shown as in `manifest.json`.

On Linux with bubblewrap the plugin runs in that sandbox. On a Mac or Windows it doesn't yet, and nothing there stops it from reaching more than it lists. So try it once on Linux before you share it.

## 4. Start an automation when it rains

With the [events extension](https://modelcontextprotocol.io/seps/3415-events-extension), a server can say that something happened:

```js
const events = new EventsExtension()
events.registerEvent('rain.started', {
  description: 'It started to rain at the weather station.',
  inputSchema: z.object({}),
  payloadSchema: z.object({ since: z.string(), temperature: z.number() }),
  async check(_ctx, _args, cursor) {
    const { rain_since: since, temperature } = await measure()
    const isNew = since && since !== cursor
    return {
      events: isNew ? [{ eventId: since, timestamp: since, data: { since, temperature } }] : [],
      cursor: since ?? cursor ?? 'dry',
    }
  },
})
```

`check` is called again and again while an automation waits. The **cursor** is your note to yourself about where you were: Toskar keeps the last one and gives it back, also after a restart. Here it's when the last shower began, so one shower is told once.

Pass `extensions: [events]` to `McpServer`, and it's there. In Toskar, make an automation, choose **When a device changes or something happens** under Runs, and pick the event. Then press Enter where `station.mjs` runs to start the rain.

Things to know:

- **What happened before the automation began isn't told.** If it rains already, stop the rain and start it again.
- **`inputSchema` can ask for something**, such as which of three stations. The person fills it in on the automation.
- **What the event says is data, not instructions.** The automation's own words decide what is done with it.

## 5. A page under the answer

A tool can name a page with `_meta: { ui: { resourceUri: 'ui://weather-station/now.html' } }`, and the server offers that page as a resource of the type `text/html;profile=mcp-app`. This is [MCP Apps](https://github.com/modelcontextprotocol/ext-apps), which other apps show too.

[page.html](../examples/weather-plugin/server/page.html) is one file with no library. It talks to Toskar in messages:

1. It asks `ui/initialize`, and learns whether Toskar looks light or dark.
2. It says `ui/notifications/initialized`, and gets the tool's result in `ui/notifications/tool-result`.
3. It says how tall it is with `ui/notifications/size-changed`.
4. **Measure again** asks `tools/call`. Toskar asks the person first if the tool isn't allowed yet.

For more than this, the [ext-apps](https://www.npmjs.com/package/@modelcontextprotocol/ext-apps) package does the messages for you. The page is kept apart: it can't see the chat or Toskar, it keeps nothing between visits, and it reaches only the websites its resource lists in `_meta.ui.csp`. The phone apps show the answer's text and not the page, so keep the text complete.

## 6. Pack, update, share

```bash
npx @anthropic-ai/mcpb pack . weather-station.mcpb
```

`.mcpbignore` lists what stays out, such as `station.mjs`. `node_modules` goes in, since nothing is downloaded when the plugin starts.

- **While you work on it**, raise `version`, pack, and choose the new file the same way. Toskar keeps the settings and what was allowed, and marks what the new version asks for that the old one didn't. If it can't start, the old one stays.
- **To try the server alone**, use the [MCP Inspector](https://github.com/modelcontextprotocol/inspector): `npx @modelcontextprotocol/inspector -e STATION_ADDRESS=http://localhost:8100 node server/index.js`.
- **To sign it**, `mcpb sign` takes a certificate. [Who signed a plugin](mcp.md#who-signed-a-plugin) says what people see.
- **To share it**, put the file on a GitHub release and list it in the [MCP Registry](https://modelcontextprotocol.io/registry/quickstart) with its SHA-256. A day or so later it's in Toskar's [directory](mcp.md#the-directory). Name the system in the file's name when it runs on only one, such as `weather-station-macos.mcpb`.
