# A weather station plugin

A plugin for Toskar, and for other apps that take [MCP bundles](https://github.com/modelcontextprotocol/mcpb): a tool that reads a weather station, an event that starts an automation when it rains, and a page under the answer. [docs/plugin-tutorial.md](../../docs/plugin-tutorial.md) explains it piece by piece.

```bash
npm install
npx @anthropic-ai/mcpb pack . weather-station.mcpb
node station.mjs
```

| File | |
| --- | --- |
| [manifest.json](manifest.json) | How to start it, its settings, and what it may reach |
| [server/index.js](server/index.js) | The tool and the event |
| [server/page.html](server/page.html) | The page |
| [station.mjs](station.mjs) | A stand-in for a weather station; Enter starts and stops the rain |
