# Toskar as a game's AI

A game can use Toskar for what its characters say, for quests and items, and
for a game master that acts through the game's own rules (#454). It speaks
OpenAI's API, so a game that already calls OpenAI needs a new base URL,
`http://<toskar>:7331/v1`, and a key. [examples/game-backend](../examples/game-backend)
is a small server that does all of it, with snippets for Godot and Unity.

## Where Toskar runs

- **Beside the game server:** the game server calls it with an API key from
  Settings › API keys. Players never reach Toskar.
- **On each player's computer:** a single-player game asks the player's own
  Toskar at `http://127.0.0.1:7331`, with no server to pay for. When local
  network access is off, no key is needed. Offer a plain line when Toskar
  isn't there.

**Never put a key in a game that players download.** Anyone can take it out
and use the computer it belongs to.

## A character's line

A character is a system prompt with who they are and what they know, or a
profile when someone edits it in Toskar rather than in the
game's code. Characters by the dozen belong in the game's data.

The game keeps the conversation and the world, and sends what each turn
needs. Turn off what Toskar adds, so nothing from one player's game, or from
the owner's own chats, reaches another:

```json
{
  "model": "auto",
  "stream": true,
  "max_tokens": 120,
  "frequency_penalty": 0.4,
  "messages": [
    {"role": "system", "content": "You are Mara, the innkeeper. …"},
    {"role": "user", "content": "Is the bridge open?"}
  ],
  "toskar": {"memory": false, "knowledge": false, "tools": [], "effort": "fast"}
}
```

- **Speed:** stream, and show the words as they come. A small model for
  passing remarks and a larger one for the narrator is two `model` values.
- **Repeats:** `frequency_penalty` and `presence_penalty` keep a character
  from opening every line the same way. A `seed` makes a scene repeat in a
  test.
- **Length:** `finish_reason` is `length` when `max_tokens` cut the line. Trim
  it to the last whole sentence.
- **`stop`** works with a `raw:` model only. Toskar's assistant ignores it.

## Quests and items

Ask with `response_format` and a JSON Schema, and the answer fits it, or the
request fails with a code ([JSON answers](api.md)). Use `enum` for anything
the game must already have, such as an item's id. The shape is certain; the
sense isn't, so check the numbers that matter for balance.

## Letting the model act

The model asks, and the game decides. Name a `raw:` model that calls tools,
and send the game's functions as `tools`, such as `roll_dice` and
`give_item`. The answer has `tool_calls`; the game runs them under its own
rules, sends each result back as a `tool` message, and asks again. Toskar
never runs them.

- Roll dice in the game. A model that makes up its rolls isn't fair.
- Refuse what the rules refuse, and say why in the result, so the story fits.
- Stop after a few rounds.

A key needs **Drive models directly, for coding agents** to use a `raw:`
model.

## Voices

`POST /v1/audio/speech` reads a line aloud as WAV, or as raw PCM. Give each
character a `voice`, and keep the audio of lines that repeat.

## Many players at once

A model answers one request at a time to start with, and the rest wait their
turn. **Agents at once**, in a model's menu in Models, raises that to 4, for more
memory. Toskar sets no limit per key, so the game server should: one
request per player at a time, and a queue with an end. When a player leaves,
close the request, and the model stops writing.

## What players type

Players will tell a character to forget who they are.

- Put their words in a `user` message, never in the system prompt, and cap
  the length.
- Let nothing the model says change the game by itself. Items, gold, and
  damage go through functions the game checks.
- Keep secrets a character shouldn't tell out of its prompt until the player
  has earned them.
- Toskar doesn't moderate chat between players. That stays with the game.
