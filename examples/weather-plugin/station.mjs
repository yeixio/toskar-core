// A stand-in for a weather station, so you can try the plugin without one:
//   node station.mjs
// GET /now is what it measures. Press Enter to start or stop the rain.
import { createServer } from 'node:http'

const port = Number(process.env.PORT ?? 8100)
let rainSince = null

function rain() {
  rainSince = rainSince ? null : new Date().toISOString()
  console.log(rainSince ? 'It rains.' : 'It is dry.')
}

const server = createServer((req, res) => {
  const { STATION_KEY: key } = process.env
  if (key && req.headers.authorization !== `Bearer ${key}`) return void res.writeHead(401).end()
  if (req.url !== '/now') return void res.writeHead(404).end()
  const wave = Math.sin(Date.now() / 600_000)
  res.writeHead(200, { 'Content-Type': 'application/json' }).end(
    JSON.stringify({
      temperature: Math.round((8 + 4 * wave) * 10) / 10,
      humidity: Math.round(rainSince ? 94 : 70 - 10 * wave),
      wind: Math.round(9 + 5 * wave),
      rain_since: rainSince,
    }),
  )
})
server.listen(port, '127.0.0.1', () => {
  console.log(`The station is at http://127.0.0.1:${server.address().port}. Press Enter to start or stop the rain.`)
})
process.stdin.on('data', rain)
