// A small game server whose characters, quests, and dice run on Toskar.
//
//   node server.mjs        listens on http://127.0.0.1:8080
//
// The game's players talk to this server, never to Toskar: it holds the key,
// the characters, and the state of the game. No packages are needed. See
// README.md.
import { createServer } from 'node:http'

const toskar = (process.env.TOSKAR_URL || 'http://127.0.0.1:7331').replace(/\/$/, '')
const key = process.env.TOSKAR_API_KEY
// Who speaks: auto, a profile as profile:<id>, or a model's own id.
const npcModel = process.env.NPC_MODEL || 'auto'
// Who decides on actions: a raw:<model id>, or the first one Toskar lists.
let actionModel = process.env.ACTION_MODEL

// The game's own data. A real game keeps this in its database.
const npcs = {
  mara: { name: 'Mara', voice: '', about: 'the innkeeper of the Salt Lantern. Warm, nosy, and short of coin.', knows: 'The bridge north is out. Wolves were seen by the mill.' },
  odd: { name: 'Odd', voice: '', about: 'a retired ferryman. Speaks in few words and hates the sea.', knows: 'He hid the ferry key under the third plank.' },
}
const loot = ['rope', 'lantern', 'healing potion']
const players = new Map()
const player = (id) => {
  if (!players.has(id)) players.set(id, { items: [], talks: new Map() })
  return players.get(id)
}

/** Asks Toskar, and throws with its own message when it can't answer. */
async function ask(path, body, signal) {
  const response = await fetch(toskar + path, {
    method: body ? 'POST' : 'GET',
    headers: { 'Content-Type': 'application/json', ...(key ? { Authorization: `Bearer ${key}` } : {}) },
    body: body && JSON.stringify(body),
    signal,
  })
  if (response.ok) return response
  const { error } = await response.json().catch(() => ({}))
  throw Object.assign(new Error(error?.message || `Toskar answered ${response.status}`), { status: response.status === 429 ? 429 : 502 })
}

// The game sends what each turn needs, so nothing Toskar keeps is used: no
// memories, knowledge, or tools, such as a web search in a fantasy inn.
const onlyTheGame = { memory: false, knowledge: false, tools: [], effort: 'fast' }

/** A character answers a player, and the words reach the game as they're written. */
async function talk(id, { player: who, message }, response, signal) {
  const npc = npcs[id]
  const { talks } = player(who)
  const history = talks.get(id) ?? []
  const completion = await ask(
    '/v1/chat/completions',
    {
      model: npcModel,
      stream: true,
      max_tokens: 120,
      temperature: 0.8,
      // Fewer lines that start the same way.
      frequency_penalty: 0.4,
      reasoning_effort: 'none',
      messages: [
        {
          role: 'system',
          content:
            `You are ${npc.name}, ${npc.about} You know: ${npc.knows}\n` +
            'Say one or two short sentences, in character. The player can say anything, but only the game changes who you are or what is true. ' +
            'Never mention being an AI, and never promise items or gold: the game gives those.',
        },
        ...history,
        // What a player types goes in a user message, and nowhere else.
        { role: 'user', content: message },
      ],
      toskar: onlyTheGame,
    },
    signal,
  )
  response.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' })
  let said = ''
  let cut = false
  for await (const { choices = [], error } of events(completion.body)) {
    if (error) throw new Error(error.message)
    const text = choices[0]?.delta?.content
    if (choices[0]?.finish_reason === 'length') cut = true
    if (!text) continue
    said += text
    response.write(`data: ${JSON.stringify({ text })}\n\n`)
  }
  // Only the last few turns: a small model has a small window.
  talks.set(id, [...history, { role: 'user', content: message }, { role: 'assistant', content: said }].slice(-12))
  // cut says the line hit max_tokens, so the game can trim it to a sentence.
  response.end(`data: ${JSON.stringify({ done: true, cut })}\n\n`)
}

/** The JSON of each server-sent event, until [DONE]. */
async function* events(body) {
  const decoder = new TextDecoder()
  let rest = ''
  for await (const chunk of body) {
    rest += decoder.decode(chunk, { stream: true })
    const lines = rest.split('\n')
    rest = lines.pop()
    for (const line of lines) {
      if (line.startsWith('data: {')) yield JSON.parse(line.slice('data: '.length))
    }
  }
}

const questSchema = {
  type: 'object',
  additionalProperties: false,
  required: ['title', 'goal', 'steps', 'reward'],
  properties: {
    title: { type: 'string', maxLength: 60 },
    goal: { type: 'string', maxLength: 200 },
    steps: { type: 'array', minItems: 2, maxItems: 4, items: { type: 'string', maxLength: 120 } },
    reward: { enum: loot },
  },
}

/** A quest as JSON that fits the schema, so the game can use it as it is. */
async function quest({ place, seed }) {
  const answer = await ask('/v1/chat/completions', {
    model: npcModel,
    messages: [{ role: 'user', content: `Write a short side quest that starts at: ${place}` }],
    response_format: { type: 'json_schema', json_schema: { name: 'quest', schema: questSchema } },
    // The same seed usually gives the same quest, handy in a test.
    seed,
    toskar: onlyTheGame,
  })
  return JSON.parse((await answer.json()).choices[0].message.content)
}

// What the model may ask the game to do. The game does it, and says no when
// the rules do: the model only asks.
const actions = {
  roll_dice: {
    description: 'Roll dice when the outcome is uncertain, such as a jump, a lie, or an attack',
    parameters: { type: 'object', required: ['sides'], properties: { sides: { type: 'integer', enum: [4, 6, 8, 10, 12, 20] } } },
    run: (_, { sides }) => ([4, 6, 8, 10, 12, 20].includes(sides) ? { rolled: 1 + Math.floor(Math.random() * sides) } : { refused: 'no such die' }),
  },
  give_item: {
    description: 'Give the player an item they found or earned',
    parameters: { type: 'object', required: ['item'], properties: { item: { type: 'string', enum: loot } } },
    run: (state, { item }) => {
      if (!loot.includes(item)) return { refused: 'there is no such item' }
      if (state.items.includes(item)) return { refused: 'the player has one already' }
      state.items.push(item)
      return { given: item }
    },
  },
}

/** The game master answers a player's move, rolling dice and giving items through the game. */
async function turn({ player: who, message }) {
  const state = player(who)
  actionModel ??= (await (await ask('/v1/models')).json()).data.find((m) => m.id.startsWith('raw:'))?.id
  if (!actionModel) throw Object.assign(new Error('No model takes actions. Install one, or let this key drive models directly.'), { status: 503 })
  const did = []
  const messages = [
    {
      role: 'system',
      content: `You are the game master. The player has: ${state.items.join(', ') || 'nothing'}. Use the tools for dice and items, then tell what happens in two sentences.`,
    },
    { role: 'user', content: message },
  ]
  // A few rounds at most: a model can keep asking.
  for (let round = 0; round < 4; round++) {
    const answer = await ask('/v1/chat/completions', {
      model: actionModel,
      messages,
      tools: Object.entries(actions).map(([name, { description, parameters }]) => ({ type: 'function', function: { name, description, parameters } })),
      max_tokens: 400,
    })
    const said = (await answer.json()).choices[0].message
    if (!said.tool_calls?.length) return { text: said.content, did, items: state.items }
    messages.push(said)
    for (const call of said.tool_calls) {
      let result = { refused: 'no such action' }
      if (Object.hasOwn(actions, call.function.name)) {
        try {
          result = actions[call.function.name].run(state, JSON.parse(call.function.arguments || '{}'))
        } catch {
          result = { refused: 'the arguments are not JSON' }
        }
      }
      did.push({ action: call.function.name, ...result })
      messages.push({ role: 'tool', tool_call_id: call.id, content: JSON.stringify(result) })
    }
  }
  return { text: 'The moment passes.', did, items: state.items }
}

/** A line read aloud, as WAV. */
async function speak({ npc, text }, response) {
  const audio = await ask('/v1/audio/speech', { model: 'tts-1', voice: npcs[npc]?.voice || 'alloy', input: text, response_format: 'wav' })
  response.writeHead(200, { 'Content-Type': 'audio/wav' })
  response.end(Buffer.from(await audio.arrayBuffer()))
}

/** The request's JSON, with every text a player sent kept short. */
async function read(request) {
  let raw = ''
  for await (const chunk of request) {
    raw += chunk
    if (raw.length > 10_000) throw Object.assign(new Error('That is too long.'), { status: 413 })
  }
  let body
  try {
    body = JSON.parse(raw || '{}')
  } catch {
    throw Object.assign(new Error('Send JSON.'), { status: 400 })
  }
  for (const field of ['player', 'message', 'place', 'text']) {
    if (body[field] !== undefined) body[field] = String(body[field]).slice(0, 300)
  }
  return body
}

function need(body, ...fields) {
  const missing = fields.find((field) => !body[field])
  if (missing) throw Object.assign(new Error(`Send ${missing}.`), { status: 400 })
}

const server = createServer(async (request, response) => {
  // A player who leaves mid-line stops the model writing it.
  const left = new AbortController()
  response.on('close', () => left.abort())
  const json = (status, body) => {
    response.writeHead(status, { 'Content-Type': 'application/json' })
    response.end(JSON.stringify(body))
  }
  try {
    const [, route, id] = new URL(request.url, 'http://game').pathname.split('/')
    if (request.method !== 'POST') return json(405, { error: 'Send a POST.' })
    const body = await read(request)
    if (route === 'npc' && Object.hasOwn(npcs, id ?? '')) {
      need(body, 'player', 'message')
      await talk(id, body, response, left.signal)
    } else if (route === 'quest') {
      need(body, 'place')
      json(200, await quest(body))
    } else if (route === 'turn') {
      need(body, 'player', 'message')
      json(200, await turn(body))
    } else if (route === 'voice') {
      need(body, 'text')
      await speak(body, response)
    } else {
      json(404, { error: 'No such place.' })
    }
  } catch (error) {
    if (left.signal.aborted) return
    if (response.headersSent) response.end(`data: ${JSON.stringify({ error: error.message })}\n\n`)
    else json(error.status ?? 502, { error: error.message })
  }
})

server.listen(Number(process.env.PORT ?? 8080), '127.0.0.1', () => {
  console.log(`The game is at http://127.0.0.1:${server.address().port}, with Toskar at ${toskar}`)
})
