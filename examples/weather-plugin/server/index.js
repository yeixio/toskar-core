import { readFile } from 'node:fs/promises'
import { McpServer } from '@modelcontextprotocol/server'
import { EventsExtension } from '@modelcontextprotocol/server/ext/events'
import { serveStdio } from '@modelcontextprotocol/server/stdio'
import { z } from 'zod'

// The settings, as manifest.json passes them.
const address = process.env.STATION_ADDRESS
const key = process.env.STATION_KEY

async function measure() {
  const res = await fetch(new URL('/now', address), {
    headers: key ? { Authorization: `Bearer ${key}` } : {},
    signal: AbortSignal.timeout(10_000),
  })
  if (!res.ok) throw new Error(`The weather station answered ${res.status}`)
  return res.json()
}

// An automation can wait for this. Toskar asks again and again, and gives
// back the cursor of the last answer, so one shower is told once, even when
// this program was stopped in between.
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

const PAGE = 'ui://weather-station/now.html'

serveStdio(() => {
  const server = new McpServer({ name: 'weather-station', version: '1.0.0' }, { extensions: [events] })

  server.registerTool(
    'current_weather',
    {
      title: 'Current weather',
      description: 'What the weather station in the garden measures now: temperature in °C, humidity in %, wind in km/h, and whether it rains.',
      inputSchema: z.object({}),
      annotations: { readOnlyHint: true },
      _meta: { ui: { resourceUri: PAGE } },
    },
    async () => {
      const now = await measure()
      return {
        // For the model, and for apps that show no pages.
        content: [
          {
            type: 'text',
            text: `${now.temperature} °C, humidity ${now.humidity} %, wind ${now.wind} km/h, ${now.rain_since ? `raining since ${now.rain_since}` : 'dry'}`,
          },
        ],
        // For the page.
        structuredContent: now,
      }
    },
  )

  server.registerResource('now', PAGE, { mimeType: 'text/html;profile=mcp-app' }, async () => ({
    contents: [{ uri: PAGE, mimeType: 'text/html;profile=mcp-app', text: await readFile(new URL('page.html', import.meta.url), 'utf8') }],
  }))

  return server
})
