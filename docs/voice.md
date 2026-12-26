# Live voice mode

You talk, Toskar answers out loud, and you can talk over it (#795). Everything
stays on the computer. This page is the protocol and how it works; the issue
has the research behind it.

## The connection

`GET /api/v1/voice/realtime` upgrades to a WebSocket (subprotocol `realtime`).
Each message is one JSON event, as in OpenAI's Realtime API, so a client
written for that API needs only the URL changed. Sign in as for the rest of
the API: a key in `Authorization`, the web app's session, or a paired
device's key. A browser can't set headers on a WebSocket, so it may send
the key as a second subprotocol, `openai-insecure-api-key.<key>`, as
OpenAI's browser clients do. The caller needs the voice capability.

The web app's Talk button, beside Send in a chat, opens voice mode
(`web/src/features/chat/VoiceMode.tsx`): the microphone through the
browser's echo cancellation, resampled to 24 kHz in an AudioWorklet, and
the answer played as it arrives and stopped when the person talks over it.

The desktop app shows the same page, from `wails://` (`wails.localhost` on
Windows), where a WebSocket can't go through the shell's proxy. So the
shell's `VoiceSocketURL` binding gives the daemon's own address, such as
`ws://127.0.0.1:7331/api/v1/voice/realtime`, and the page opens it there.
The desktop's origin is allowed, and a request from this computer needs no
key. On a Mac, the shell lets its own pages use the microphone and macOS
asks the person once.

A client that hears the person itself, as the phone, the car and the TV
do with the device's own speech recognition, can still answer in this
voice: `POST /api/v1/speech/say` with `{text, voice, language}` answers a
WAV file of a sentence or a few (at most 1000 characters), read by the same
worker, and keeps nothing. It's plain HTTPS, so it works through the relay.

## Voices

Empty `voice` is the language's voice from the Voice settings (#1304): the
one an Admin chose (`PUT /api/v1/speech/voices/{language}` with `{voice}`),
or automatic: Kokoro where it speaks the language, then Kitten TTS 2 mini
when it's installed, then Piper. A chosen voice that can't read falls back
to the automatic one. `GET /api/v1/speech/voices` lists each language's
voices and Kitten's install; `POST /api/v1/speech/kitten` installs Kitten in
the background and `DELETE` removes it. All three are Admin only.

Kitten TTS 2 mini (`KittenML/kitten-tts-2-mini`, Apache-2.0) runs in its own
Python environment, `speech-kitten`, because kittenml's English
pronunciation needs PyTorch (the CPU build), which the speech environment
doesn't carry; the speech worker starts a second process from it. Its voices
are named `kitten:<language>:<key>`, such as `kitten:en:eleanor`, and read at
24 kHz. Wherever a Kitten voice is used, show "Powered by KittenML". The
larger Kitten TTS 2, under the Stellon Labs Community License, isn't offered
(#1319).

### Voice personas

A persona (#1319) is a voice with a name: a language, one of that
language's voices, and a speed from 0.5 to 2. Admins make, change, and
delete them (`POST /api/v1/voice/personas`, `PUT` and `DELETE
/api/v1/voice/personas/{id}`); everyone lists them with `GET
/api/v1/voice/personas` and picks their own with `PUT /api/v1/voice/persona`
`{id}`, kept as the personal setting `voice_persona`. When a request leaves
`voice` empty, the person's persona reads its own language in its voice, and
every language at its speed: voice mode, `POST /api/v1/speech/say`, and the
door for an automation of theirs, which runs as them. A voice asked for by
name reads as asked. Speed reaches Kokoro and Kitten as their `speed`, and
Piper as a shorter or longer `length_scale`. `POST /api/v1/speech/say` takes
`speed` too, for a preview. A persona whose voice can't read here now, such
as a Kitten voice after Kitten was removed, answers `reads: false` with the
voice that reads instead in `reads_with`. Cloned voices and styles wait for
the larger Kitten model.

A persona can carry an `avatar` (#1369, contract 1.139): a built-in
character or `none`. Voice mode shows it to whoever picked the persona and
left their own `voice_avatar` unset; a character they chose themselves, or
their own picture, still wins. Empty leaves the default, Ratatoskr.

### Voices made from a recording

An Admin can make a voice of their own (#1319). Settings > Voice > Your own voices installs voice cloning, VoxCPM2 from openbmb (Apache-2.0, about 3 GB): its 8-bit MLX build on a Mac with Apple silicon, and the PyTorch build elsewhere, on the graphics card when there is one. On a graphics card it shares with a chat model, a chat model started while cloning is installed leaves 6 GB of the card free for it (llama.cpp's `--fit-target`), so both fit; without that the model took all but 1 GB and the voice could fail to load. On an AMD card, Python environments run with `MIOPEN_FIND_MODE=FAST` (unless set already): by default AMD's MIOpen times every way of running each new convolution shape, about 12 s each, and a cloned voice's decoder sees a new shape with every sentence length, so it read 3 to 7 times slower than it speaks; with FAST it read at 0.7 on a Radeon RX 7900 XTX. Toskar times each cloned sentence it makes (`pace` in `GET /speech/cloning`, seconds of work per second of speech, with `device` gpu, cpu or mlx); when the average passes 1.05, Your own voices says voice mode will pause between sentences and what to change for that device. Then they upload or record 3 to 60 seconds of one person speaking clearly; the first 20 seconds are kept, in mono at 24 kHz, in the speech folder's `cloned-voices`. The voice is then a choice like any other, for a language or a persona, in each of the 30 languages VoxCPM2 speaks. It reads without the recording's transcript, which in testing made words up. VoxCPM2 has no reading speed, so a cloned voice reads at its own pace, also in a persona with another speed.

A cloned voice that can't read, because cloning was removed or it failed, gives way to its language's automatic voice. Removing cloning keeps the voices made; deleting a voice deletes its recording. Whose voice is cloned is the Admin's responsibility. Kitten TTS 2's larger model also clones, but its license needs a sign-up with Stellon Labs, so it isn't offered.

### Saying it's looking

When an answer has to wait on a tool, such as a web search, places, the
person's files, or a connected service, voice mode says a short filler first
(#1487), such as "Hmm, let me look that up.", once a turn and only before the
answer has started. It's in the answer's language (English, German, Spanish,
French, Italian, Portuguese, Japanese, Korean, or Chinese; English for the
rest), and a different one each time (`internal/app/voice_filler.go`). The
chat calls `turnopts.WithToolStart` as each tool starts.

A slow answer that needs no tool has waiting fillers too, such as "Umm, just
a sec.": the first 3.2 s after the turn starts, then every 6 s, between the
thinking bubbles. A turn says at most three fillers in all, and none once the
answer has started.

### Avatars

Voice mode can show a character in place of its circle (#1369): the
personal setting `voice_avatar`: `ratatoskr`, Toskar's own mascot, until
the person chooses, or `pebble`, `lumen`, or `none` for the plain circle
(`PATCH /api/v1/me/preferences`; `""` from an older app means `none`). The
characters are vector drawings in the web app, so there is nothing to
download. The mouth takes the shapes of the answer's sounds (below), and
from a Toskar older than contract 1.198 follows its loudness instead. The character listens, leans in while it hears you,
thinks, talks, and sleeps when the conversation ends. With Reduce Motion, or
in screenshots, it is a still picture.

#### Mouth shapes

A client that shows an avatar asks for its mouth (#1551, contract 1.198)
with `mouth_shapes=1` in the WebSocket's address, or `"mouth_shapes": true`
in `session.update`. Each `response.audio.delta` then also has `mouth`, the
shapes through that piece of audio, the first always at 0:

```json
{"type": "response.audio.delta", "delta": "…",
 "mouth": [{"at_ms": 0, "shape": "closed"}, {"at_ms": 40, "shape": "round"}]}
```

A shape is `closed` (m, b, p, and pauses), `open` (father), `wide` (see),
`round` (too), or `teeth` (f, s, t). Where they come from depends on the
voice (`internal/voice/mouth.go`):

- **Piper and Kitten** say how long each sound lasts, so the shapes are in
  time with it. Piper's voice file is asked for that as it loads, which
  takes about half a second, once for each voice.
- **Kokoro** says its sounds but not their times. They're spread over the
  parts of the audio that aren't silent, which in a test sentence stayed
  within about a tenth of a second of the voice.
- **A cloned voice** says neither, so the sentence's letters stand in for
  the sounds.

A picture of the person's own may have the parts `mouth-closed`,
`mouth-open`, `mouth-wide`, `mouth-round` and `mouth-teeth`. One it doesn't
have gives way to `mouth-open` or `mouth`. CarPlay plays a short loop by
itself, so the mouth there takes the shapes talk does, but not in time with
the words.

Measured on an M5 Pro (#1304): the environment is 1.3 GB and the model
189 MB (140 MB without the 4-bit model, which isn't downloaded). A warm
sentence takes 0.36 s for about 3 s of English and 0.6 to 0.75 s in other
languages; the first English sentence after the worker starts takes 2 to
3 s while it loads spaCy and the pronunciation model, 20 s the very first
time, which the install does once. The worker peaks near 1 GB. Japanese
needs kittenml's `ja` extra, whose pyopenjtalk has no macOS wheel and builds
with a C++ compiler, so it's left out for now (#1319).

Audio both ways is `pcm16`: 16-bit little-endian PCM, mono, 24 kHz, base64.

CarPlay can't draw SVG, so `GET /api/v1/me/avatar/car` (apps #547,
contract 1.141) has the computer draw a person's own avatar as the car's
loops: 10 frames listening, 8 thinking, 6 answering, each a 240-pixel PNG
in base64, posed as the phone poses it (internal/app/avatar_car.go, with
oksvg).

## Events

From the client:

| Event | What it does |
| --- | --- |
| `session.update` | Sets `voice` (a Kitten voice such as `kitten:en:eleanor`, a Kokoro voice such as `af_heart`, or a Piper voice; empty is the language's own), `turn_detection` (`server_vad` with `threshold` 0 to 1, `prefix_padding_ms`, `silence_duration_ms`, `create_response`, `interrupt_response`; `null` turns it off), `input_audio_transcription.language` (a hint such as `de`), and `modalities` (`["text"]` for text only). Only `pcm16` audio is taken. |
| `input_audio_buffer.append` | `audio`: the next piece of the microphone's audio. Send about 100 ms at a time. |
| `input_audio_buffer.commit` | Ends a turn, when turn detection is off. |
| `input_audio_buffer.clear` | Drops the turn so far. |
| `response.create` | Answers the last turn, when turns don't answer themselves. |
| `response.cancel` | Stops the answer. |
| `conversation.item.truncate` | Says how much of an answer was heard, after the person cut it off. |

From the server, in order for one turn:

1. `input_audio_buffer.speech_started`, then `speech_stopped`, with `audio_start_ms` and `audio_end_ms`.
2. `input_audio_buffer.committed`, `conversation.item.created`, and `conversation.item.input_audio_transcription.completed` with `transcript`.
3. `response.created`, `response.output_item.added`, then for each sentence `response.audio_transcript.delta` followed by its `response.audio.delta` pieces (100 ms each).
4. `response.audio.done`, `response.audio_transcript.done` with the whole `transcript`, `response.output_item.done`, and `response.done`.

`response.done`'s `response.status` is `completed`, `cancelled` (the person
talked over it, or `response.cancel`), or `failed`, with `status_details`.
Its `metadata.toskar_latency` says how long each stage took, in milliseconds:
`stt_ms` (from the end of speech to the transcript), `llm_first_token_ms`,
`first_audio_ms` (both from the start of the answer), and `end_to_end_ms`,
from the end of speech to the first audio, which is what the person waits.

Errors are `error` events with `error.code`, such as `invalid_audio`,
`unsupported_audio_format`, `input_audio_buffer_commit_empty`, and
`speech_unavailable`.

## Tap-to-talk on a watch

A watch can't hold the WebSocket (watchOS revokes its audio session after
about 38 seconds), so it talks one turn at a time over plain HTTPS
(#1509, contract 1.140), which works through the relay too. `POST
/api/v1/voice/turn` takes the recording as a WAV file (16-bit PCM, mono,
any rate) and streams server-sent events: `heard` (`text`, `language`),
`token` (`content`) as the answer is written, and `done`
(`conversation_id`, `language`). The next turn sends that
`conversation_id` in the query to go on in the same chat, and the watch
reads the answer with `POST /api/v1/speech/say`, a sentence at a time,
asking for `"format": "small"`: G.711 µ-law at 16 kHz, about 16 KB a
second, a third of the 24 kHz WAV, for the phone's Bluetooth link.

## How a turn is answered

- **Turn detection** (`internal/voice/vad.go`) compares each 20 ms frame's
  loudness with the room's own noise. 160 ms of speech starts a turn, so a
  click, a cough, or a knock doesn't, and a dip between syllables doesn't
  start the count over. `silence_duration_ms` of quiet ends it: 900 ms by
  default, so a pause mid-sentence doesn't end a turn and get answered.
  With `voice_smart_turn` on (Settings › Voice, off by default since
  #1460: in the voice bench it saved 1 answer in 60 from starting
  mid-sentence, and cost about 1.8 s in a room with steady hiss),
  Smart Turn v3 (`internal/speech/turn.go`, BSD-2-Clause, 8.7 MB on
  the processor) hears the turn's last 8 s and says whether it sounds
  finished. It's asked 300 ms into each pause, while the pause goes on,
  so its verdict is ready when the pause ends (#1460): finished, or no
  answer in time, ends the turn with the pause, with no
  wait for the check after it; one still coming gets up to 1.5 s. It doesn't end a turn before the pause does: in the
  voice bench, ending at 300 ms answered twice as many turns
  mid-sentence, since "call the dentist?" sounds finished before "on
  Friday afternoon". Unfinished waits up to 2 s more, and words in that
  time are the same turn (#1403). Its model loads when voice mode opens, and each
  verdict and its time are in the log (`voice turn check`).
  `speech_stopped` is sent when the turn really ends. Until
  its file has downloaded, the pause alone ends a turn. The front door
  asks it the same way at the end of each pause a visitor makes
  (`internal/app/door_talk.go`).
  Once a turn started, words 40% softer than that keep it going, so a
  last word that trails off, from a microphone across the room, doesn't
  end it early. The noise level is learned from the first 300 ms, then
  follows the room: down quickly, and up over seconds, so a fan or traffic
  that starts becomes the room rather than a turn that never ends. During
  a turn it rises only to the quietest moment of the last 2.5 s, since
  speech pauses at least that often and a fan doesn't. A turn's audio
  keeps 300 ms before the speech and 500 ms after it. Whisper's segments
  it rates as noise (no-speech probability over 0.6 with a low log
  probability) are left out of the transcript.
  While Toskar answers, speech starts a new turn and stops the answer
  (barge-in).
- **Listening** is Whisper (faster-whisper), as dictation uses. A speech
  worker (`internal/speech/worker.go`) keeps Whisper and the voices loaded
  in one Python process between turns, and stops it after 10 minutes
  without a turn, which frees its memory.
  While an automation talks with visitors at a camera, the worker stays
  loaded if it needs at most a fifth of the computer's memory, except in
  the automation's quiet hours, and stops for a picture, a clip, a game, or
  training (`internal/app/door_ready.go`). Each answer at the door logs
  `answered a visitor`, with how long hearing, answering, and reading it
  aloud took.
- **Thinking** goes through the person's normal chat: their default profile,
  memory, and tools. A session is one chat, named Voice chat, in their
  chats. The answer is asked to be short and spoken, with no Markdown, and
  without the model's thinking first.
- **Which language** an answer is in, for words said aloud in voice mode,
  in a car, or on a watch with Assistant language on Auto (#1494): a short
  turn, under five words, never switches, so "ok" or "sí" keeps the
  conversation's language, or the App language. A longer turn in another
  language is answered in the usual one, which asks whether to switch,
  such as "Did you want to switch to Spanish?"; a yes, or another long
  turn in that language, switches. "Speak Spanish", "let's talk in
  German", or "hablemos en español" switches at once and holds for the
  rest of the conversation, until another such request. Right after an
  answer asks about switching, a short reply is heard in the language
  asked about, so "Sí" isn't heard as English "See." An Admin can pick
  the **Languages spoken here** under Settings › Voice (`voice_languages`,
  such as `en,es`): each turn is then heard as the likeliest of them only. Typed chat and
  visitors at the door follow the language as written or heard.
- **Speaking** reads one answer in one language's voice, chosen at its
  first sentence when that's long enough to tell, else from what the person
  said, so a short "Claro." doesn't switch the accent. It is a sentence at
  a time, so the first sentence plays while
  the rest is written. Markdown marks and links' addresses aren't read out.
  The voice is Kokoro (Kokoro-82M, Apache 2.0, through kokoro-onnx, MIT),
  which sounds much closer to a person than Piper and still runs quickly on
  a processor. Its model (120 MB, checked against pinned checksums)
  downloads in the background the first time; until then, and for the
  languages it doesn't speak well, Piper reads. Kokoro's voices by language:

  | Language | Voice |
  | --- | --- |
  | English | `af_heart` (`bf_emma` for en-GB) |
  | Spanish | `ef_dora` |
  | French | `ff_siwis` |
  | Italian | `if_sara` |
  | Portuguese | `pf_dora` |

  Every other language, such as German, Japanese, Korean, and Chinese,
  is Kitten's voice for it when Kitten TTS 2 mini is installed (except
  Japanese, below), and Piper's otherwise. When Kokoro fails, Piper reads for the next 10
  minutes. Like Piper, Kokoro turns text into sounds with espeak-ng
  (GPL-3.0, installed on the person's computer with the speech packages).

## Measuring it

`tests/voice` scores voice mode the way a person hears it: the same
conversations played with a headset, a webcam across a room, hiss, a fan,
and a TV, and a scene of noises with nobody talking. In CI it scores turn
detection (turns heard whole, answered mid-sentence, words cut off, turns
from noise) and fails when a condition gets worse; against a running test
copy it adds word errors, words from noise, the wait for the first audio,
and answers in the wrong language or voice. Its README explains the scores.

## Not yet

- The measurements on the Mac, the rig, and a CPU-only computer.
- Qwen3-TTS for computers with a strong graphics card.
- The chat keeps the whole answer even when it was cut off.
- `/v1/realtime`, for OpenAI's SDKs; the phone, the TV, and the doorbell
  (#667).
