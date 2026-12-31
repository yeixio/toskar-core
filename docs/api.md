# API

The daemon listens on `http://127.0.0.1:7331` unless `config.json` or `TOSKAR_API_HOST` / `TOSKAR_API_PORT` say otherwise. This page lists every route and records behavior that matters when you call the server. [api/openapi.yaml](../api/openapi.yaml) describes every route below in OpenAPI 3.0. A test fails when a route is added to the daemon without it. [CLI](cli.md) and [Configuration](configuration.md) cover the command line and settings.

An app or SDK that pairs as a device, as the Toskar apps do, follows [connecting.md](connecting.md): finding a computer, pairing, the certificate pin, and reaching it from anywhere.

## Authentication

Loopback binds (`127.0.0.1`, `::1`, `localhost`) do not require an API key. Any other API host, including `0.0.0.0` and `::`, requires `Authorization: Bearer YOUR_API_KEY` on every `/api/v1/*` and `/v1/*` request from another machine. A request that arrives over loopback (`127.0.0.1` or `::1`) still needs no key, so apps on this computer keep working when network access is on. A request carrying `Forwarded`, `X-Forwarded-For`, or `X-Real-IP` came through a proxy and is treated as coming from the network. The daemon refuses to listen on a non-loopback address until at least one API key exists. `GET /about` and `GET /source` stay open so a network user can obtain the corresponding source.

The web UI calls this setting local network access. Turning it on stores `api_host` as `0.0.0.0`, turns the key check on, and moves the API to that address at once, with no restart. Turning it off moves it back to `127.0.0.1` and closes connections from other devices; a request from another device after that is refused with `403` `LAN_ACCESS_OFF`. If the new address can't be bound, the setting stays as it was and the change returns an error. The daemon also rejects a settings change that enables that bind when no key exists. The computer's discovery record (Bonjour) carries `api_lan=true` or `false`, so an app that finds it can tell an API it can reach from one that answers only on that computer.

Create a key from the web UI or `POST /api/v1/api-keys`. The response includes the secret once. The database stores a bcrypt hash and a prefix. The plaintext key is not written to disk. Revoke with `DELETE /api/v1/api-keys/{id}` and rotate with `POST /api/v1/api-keys/{id}/rotate`. Do not put the key in a URL or query string. Those requests are rejected.

### Connecting a phone

A phone gets its own key with a 6-digit code instead of a copied secret:

1. **The computer shows a code.** Its own UI calls `POST /api/v1/devices/pairing`, which returns `code`, `expires_at` (10 minutes on), `address` (where a phone reaches this computer, such as `192.168.1.20:7331`), and `reachable` (false while the API answers only on this computer). With `{"enable_lan": true}` it first turns on local network access, without the key that setting otherwise needs, since pairing makes the phone's key; if no phone or key ever uses it, the next start turns it off again instead of refusing to start. A new code replaces the last one. `GET /api/v1/devices/pairing` returns the same without the code, plus `state` (`waiting`, `connected`, `expired`, or `cancelled`) and `device`, the key a phone connected with. `DELETE` stops showing the code.
2. **The phone sends it.** `POST /api/v1/devices/pair` with `{"code": "123456", "device_name": "Sam's iPhone"}` needs no key. It answers `201` with `api_key`, shown once, and `key`, its record, named after the phone, with `kind` `device`.

An editor, such as Toskar for VS Code, connects the same way and adds `"raw": true` (#960, contract 1.76). Its coding agents drive a model directly, which needs raw access. The key gets it when the person who showed the code is an Admin or the Owner, who could give it in Settings › API keys anyway, and `key.permissions.raw` says whether it did. Otherwise the key is like a phone's: the editor can chat with Toskar's assistant, but its model picker can't use the models.

Rules for the exchange:
- **Local network only:** the exchange answers only from this computer's network (private, link-local, and 100.64/10 addresses). A request through a proxy (`Forwarded`, `X-Forwarded-For`, `X-Real-IP`) is refused with `PAIRING_NOT_LOCAL`.
- **Single use:** a code works once.
- **Wrong codes:** five wrong codes cancel it (`PAIRING_WRONG_CODE`, then `PAIRING_NOT_STARTED`).
- **Too many tries:** an address gets ten tries in ten minutes (`PAIRING_THROTTLED`, `429`).
- **Expiry:** an expired code returns `PAIRING_EXPIRED` (`410`).

Only the code's hash is kept, in memory, so restarting the daemon ends it.

A phone's key reaches only what the phone uses:
- chat and Stop;
- conversations and their messages, including renaming and deleting them, and following a running answer (`GET /conversations/{id}/turn`);
- live events;
- answering a tool's question;
- the chat's files, and attaching a photo, file, or recording (`POST /artifacts`, and `DELETE /artifacts/{id}` to take it off before sending);
- a recording's text, for speaking a message (`POST /speech/transcribe` with `{artifact_id, language}`: `{text, language, duration_seconds}` from Whisper on this computer or a paired one, or `503 SPEECH_UNAVAILABLE`);
- live voice mode (`GET /voice/realtime`, a WebSocket speaking OpenAI's Realtime protocol: the person talks, Toskar answers out loud through their chat a sentence at a time and stops when talked over; #795, contract 1.100, [voice](voice.md));
- an answer read in the computer's voice, a sentence or a few at a time (`POST /speech/say` with `{text, voice, language}`: a WAV file at 24 kHz, Kitten, Kokoro or Piper, nothing kept; #795, contract 1.101; an Admin chooses each language's voice and installs Kitten TTS 2 mini with `GET /speech/voices`, `PUT /speech/voices/{language}`, and `POST`/`DELETE /speech/kitten`, #1304, contract 1.112; voice cloning, #1319, contract 1.160: `POST`/`DELETE /speech/cloning` installs or removes VoxCPM2, `POST /speech/cloned-voices` `{name, audio}` makes a voice from a WAV recording, and `DELETE /speech/cloned-voices/{id}` deletes one; `speed` 0.5 to 2 reads faster or slower; voice personas, #1319, contract 1.129: `GET /voice/personas` lists them and the one you picked, `PUT /voice/persona` `{id}` picks yours, and an Admin makes, changes, and deletes them with `POST /voice/personas` and `PUT`/`DELETE /voice/personas/{id}`);
- each feature and what it still needs on this computer, for Admins (`GET /features`: voice, door, pictures, clips, see, meaning, automationTools and train, each `{id, ready, needs, setup_bytes, installing}`, a need saying what `install` would set it up, its `option`, `name`, `size_bytes` and computer, or a `detail` saying why nothing here can), and `POST /features/{id}/setup` to install all of it in one step (#1355, contract 1.119);
- read-only lists: health, version, settings, profiles, models, running models, and computers;
- warming a chat's model;
- automations: listing them, one with its runs, Run now, Pause, Resume, opening a run's result in chat, and creating one an answer drafted, as it was drafted (not making any other, editing, or deleting one);
- notifications: listing them, one by id, marking them read, and dismissing one;
- memory: listing, changing (turning off, This computer only), and deleting memories;
- personalization: reading and changing it;
- what left this computer (`GET /egress`) and the privacy overview (`GET /privacy`), read-only;
- adding a knowledge source from text or a file (`POST /knowledge/sources`), for the share sheet;
- disconnecting itself (`DELETE /me/device`), with its companions, such as its watch.

The person's role still applies, so a Member's phone gets `403` for what left the computer and for adding knowledge.

Anything else returns `403` `DEVICE_NOT_ALLOWED`. It appears in `GET /api-keys` with `kind` `device`, keeps that kind when rotated, and is revoked like any other key. Over plain HTTP the code and the key can be read by others on the same network, as any key can.

`TOSKAR_API_KEY`, when set, is hashed at startup if that secret is not already valid. The Docker image binds `0.0.0.0` and will not start until that variable is set, a key is already in the data directory, or someone can sign in, such as an Admin from `TOSKAR_ADMIN_EMAIL` and `TOSKAR_ADMIN_PASSWORD_FILE` ([Configuration](configuration.md#environment-variables)). The cluster compose file sets a local test key for that reason.

A bearer token on plain HTTP does not encrypt traffic; use HTTPS on the same port from other devices (see below).

### People

Toskar is getting people and roles (#206). Today there is one person, the **Owner**, and everything belongs to them: API keys, chats, memories, files, and automations each record their person (`person_id`, `owner` for everything from before). Roles, from the most to the least: `owner`, `admin`, `member`, and `visitor`.

Every `/api/v1` request is known to be someone's: one from this computer, or answered without a key while the API listens only here, is the Owner's (`via: this_computer`); one with an API key is the key's person's (`via: api_key`), and stops working if that person is disabled. `GET /api/v1/me` returns the request's `person` (`id`, `name`, `username`, `role`), `via`, and `key_id`. `/v1/chat/completions` and MCP calls are their key's person's too.

Chats and their messages, memories, files, and automations are private to their person: lists, reads, changes, and deletes reach only the request's own, even for the Owner, and "delete all chats" deletes only theirs. A chat's turn draws only on its person's memories. An automation runs as its person, so its chat, memories, and files are theirs, and a disabled person's automations don't run; the scheduler itself finds what's due across everyone. Knowledge sources, profiles, models, tools, and settings are shared.

**Signing in.** Admins and the Owner add people with `POST /api/v1/people` (`name`, `role`: an Admin adds Members and Visitors, the Owner adds Admins too). The answer has a one-time `link` (`path` `/invite/<token>`, a week to use): opening it, the person chooses a username and password (`GET` and `POST /api/v1/invites/{token}`), and their browser is signed in. Later, `POST /api/v1/people/{id}/link` makes a reset link (a day to use) for a new password, which signs them out everywhere else. The Owner, who uses this computer without signing in, makes a link for themselves the same way to sign in from other devices.
- **Sessions:** `POST /api/v1/session` (`username`, `password`) sets an HttpOnly, SameSite=Lax `toskar_session` cookie (Secure over HTTPS), good for 30 days from its last use; `DELETE /api/v1/session` signs out. Only a SHA-256 of the cookie is stored. A signed-in browser's change (anything but GET) must come from Toskar's own pages: browsers send `Origin` or `Sec-Fetch-Site: same-origin`, and a change without either answers `403 CROSS_SITE`.
- **Who a request is:** a valid API key's person first, then a signed-in browser's, then, from this computer or while the API listens only here, the Owner. A wrong key from this computer is ignored, as before.
- **Passwords:** at least 10 characters, hashed with argon2id (19 MiB, 2 passes). A wrong username and a wrong password take the same time and say the same: `SIGN_IN_FAILED`. Five misses for a username in 15 minutes, or twenty from an address in 10, answer `429 SIGN_IN_THROTTLED`.
- **Sign-in with OpenID Connect:** set `oidc` in `config.json` (`issuer`, `client_id`, and optionally `redirect_url`, `scopes`, `groups_claim`, `admin_groups`, `member_groups`, `default_role`, `owner_email`, `owner_subject`, `label`), or `TOSKAR_OIDC_*`. The client secret is never kept there: it comes from `TOSKAR_OIDC_CLIENT_SECRET` or the file `client_secret_file` names. Register `<Toskar's address>/api/v1/oidc/callback` with the provider. `GET /api/v1/oidc` says whether it's offered, with the button's `label`; `GET /api/v1/oidc/start?return=/path` sends the browser to the provider (authorization code with PKCE, and the state in a 10-minute `toskar_oidc` cookie), and `GET /api/v1/oidc/callback` checks the state against that cookie, swaps the code for an ID token at the token endpoint, checks its signature against the provider's keys (RS256/384/512, ES256/384/512) with its issuer, audience, expiry, and nonce, and signs the browser in with an ordinary session before returning to the path. The person is found by the provider's subject, made the first time, and given a role from their groups like the proxy's; the Owner is `owner_subject`, or `owner_email` when the provider says it's verified. A failure returns to `/?oidc_error=` `failed`, `refused`, `disabled`, or `unavailable`. Settings that can't work stop Toskar from starting.
- **Sign-in by a reverse proxy:** behind Authelia, Authentik, Cloudflare Access, Tailscale, or another proxy that signs people in, list the proxy in `trusted_proxies` (IPs or CIDRs in `config.json`, or `TOSKAR_TRUSTED_PROXIES`). A request whose connection comes from a listed address names its person in `Remote-User`, with `Remote-Name` and `Remote-Groups` (separated by `,` or `|`); `proxy_auth` renames them (`user_header`, `name_header`, `groups_header`, or `TOSKAR_PROXY_USER_HEADER` and so on). The person is found by that name, made the first time, and given a role from their groups each time: `admin_groups` make an Admin, `member_groups` a Member, and everyone else gets `default_role` (`member`, `visitor`, or `none` to refuse them with `403 PROXY_REFUSED`). `owner_user` is the proxy's name for the Owner. The headers mean nothing from any other address, however a request says it was forwarded, and a request through the proxy that names nobody is never this computer's Owner, though the proxy runs here. A trusted proxy's host name and `X-Forwarded-Host` are accepted as Toskar's own. `GET /me` says `via: proxy`. With the proxy on this computer (`127.0.0.1`), every request from here counts as the proxy's, so open Toskar through the proxy too, or send an API key; this is for servers, not the desktop app. An address that isn't an IP or CIDR, or another `default_role`, stops Toskar from starting.
- **Changing people:** `PATCH /api/v1/people/{id}` (`name`, `role`, `disabled`, `email`). The Owner's role is fixed and they can't be disabled; nobody changes their own role or disables themselves; an Admin changes Members and Visitors only. Disabling signs the person out everywhere and stops their keys and automations.
- **Without a browser (#592):**
  - `POST /api/v1/people` also takes `email`, and `username` with `password` to let the person sign in at once, without a link. `must_change` makes them change it first.
  - `PATCH /api/v1/people/{id}` takes `password` too, with `username` when they have no sign-in yet, and `must_change`; it signs them out everywhere.
  - Someone with `must_change` who signs in reaches only `GET /me`, `POST /api/v1/me/password` (`current`, `new`), and signing out until they change it. Other routes answer `403 PASSWORD_CHANGE_REQUIRED`, and the app asks for a new password.
  - `GET /api/v1/people/{id}` is one person, and `GET /api/v1/people` takes `?role=` and `?disabled=true|false`.
  - `DELETE /api/v1/people/{id}` with `{"confirm": "<their name>"}` removes someone. It revokes their keys and devices, signs them out, and deletes their chats, memories, automations, files, and notifications, or gives them to `?transfer_to=<id>`. Nobody removes themselves or the Owner, and only the Owner removes Admins. `CONFIRM_NAME` without the name; `TRANSFER_INVALID` for no such active person.
  - `GET /api/v1/people/{id}/keys` and `/devices` list someone's API keys and connected devices, and `DELETE .../keys/{key}` and `.../devices/{key}` revoke one.
  - `GET /api/v1/people/activity` (`?person=`, `?limit=`, 100 by default) is who added, changed, disabled, removed, or reset whom, and who shared a project with whom (`project_shared`, `project_unshared`), newest first. It never holds a password.
- **Phones:** a phone paired with a code gets the key of the person who showed the code.
- **Network access:** turning on `lan_api_enabled` needs someone who could connect: a person other than the Owner who isn't disabled (they sign in with a username and password, or still have a link to choose them), a connected device, an API key, trusted proxies, or an OpenID Connect provider; otherwise it answers `API_KEY_REQUIRED`. People need no API key. For Admins, `GET /api/v1/settings` counts them in `network_access` (`people`, `devices`, `keys`, `sign_in_service`; #711, contract 1.42). The app's People page (`/people`) adds people and shows their links, and `/invite/<token>` is the page a link opens.

**Roles.** Every `/api/v1` request from a key or a signed-in browser is checked against its person's role; one that needs more answers `403 ROLE_REQUIRED` with `details.role`, the least role that may.
- **Visitors** chat: `/chat`, their conversations and their files, `/tools/decide`, `/speech`, `/speech/transcribe`, `/speech/say` and `/voice/realtime`, and reading settings, profiles, models, tools, specialized AIs, and computers.
- **Members** also have their memories, automations, and notifications, and read knowledge sources and search them.
- **Admins** have everything else: models, runtimes, tools, profiles, knowledge sources, computers, keys, devices, people, settings, notifications, runs, training, performance, and diagnostics.
- **The Owner** alone erases everything (`POST /settings/reset`).
- **Your own devices:** anyone shows a code with `POST /devices/pairing` to connect their own phone, tablet, or TV, whose key is theirs; only its starter sees the code's state or cancels it, and only an Admin may pass `enable_lan`. `GET /api/v1/me/devices` lists the devices connected as the request's person, each with `push` when it takes pushes from the Toskar app (#460), and `DELETE /api/v1/me/devices/{id}` disconnects one of them. A device disconnects itself with `DELETE /api/v1/me/device`, as the apps do when the person removes this computer (#766, contract 1.48): its key and its companions' keys are revoked, and their notifications stop. Only a device's own key may ask (`400 NOT_A_DEVICE` otherwise). `POST /api/v1/me/devices` with `device_name` connects a companion, such as a watch with its phone (yeixio/toskar-apps#213, contract 1.33): a connected device asks, from anywhere, and gets the companion's own key, for the same person, with the same answer as `POST /devices/pair`. A companion can't connect more (`403 COMPANION_LIMIT`), and disconnecting a device in any way revokes its companions' keys too (#1260). A person may have 20 connected devices (`DEVICE_LIMIT`). `GET`, `PUT`, and `DELETE /api/v1/me/push` are a paired device's push registration for the Toskar app (#460, contract 1.37, [push](push.md)): the relay and this computer's key, the sealed handle the relay gave the device, and stopping; only a paired device's key may register (`PUSH_DEVICE_ONLY`).
- **Your own preferences:** everyone keeps their own App language, assistant language, and personalization. `PATCH /api/v1/me/preferences` (`ui_locale`, `assistant_language_mode`, `assistant_language`, `suggest_models`, `thinking_sound`, `notify_task_finish`, whether their own finished automations notify them: a push to their own phones, and for the Owner the desktop too; #1391, contract 1.128, and `voice_avatar`, the character they see in voice chat: `ratatoskr` until they choose, `pebble`, `lumen`, or `none`; #1369, contract 1.130, default Ratatoskr from contract 1.135, and `voice_fillers`, their own phrases while a voice answer waits on a tool: `{replace, language, phrases: {kind: [phrase]}}` with kinds web, files, data, calendar, home, messages, code, media, other and still; #1493, contract 1.136). `GET`/`PUT`/`DELETE /api/v1/me/thinking-sound` keeps their own thinking sound, played in place of the bubbles: a WAV that Toskar shortens to 1.5 s and softens, shown as `own_thinking_sound` in settings (#1484, contract 1.137) and `GET`/`PUT /api/v1/personalization` save the request's person's, whatever their role, and `GET /settings` shows theirs. The Owner's are the install's, which everyone else has until they choose; their answers, notices, and automations follow their own. `PATCH /settings` sets the same three for whoever sends it.
- A route not given a role needs an Admin. `/v1/chat/completions` answers any key's person; `/mcp` needs a Member. From this computer, a request without a key or session is the Owner's, as before.

### Topic controls

A profile's `topics` keep its assistant on its subject (#345; see [topic-controls.md](topic-controls.md)): `stays_on` (required, up to 1000 characters), `examples` and `never_discuss` (up to 20 each, 200 characters), `off_topic_reply` (up to 500, used word for word; empty has the assistant say in a sentence what it can help with), `strictness` (`guide` or `enforce`; empty is `guide`), `web_sites` (up to 20 site names, such as `example.com`; typed addresses are cut to the site), and `web_keywords` (up to 10, 50 characters each). They come first in every turn's instructions, as the administrator's rules, ahead of the person's style and memories and an API caller's system message, which can't change them. Send `topics` with `POST` or `PATCH /api/v1/profiles`; leave it out, or send an empty `stays_on`, for none. With `enforce`, each message is checked before it's answered and each answer before it's shown; an off-topic one gets the set reply instead, and the run trace's `topic` is `on_topic`, `small_talk`, `off_topic` (held before answering), or `answer_off_topic` (the answer was replaced). With `web_sites`, web searches reach only those sites and their subdomains, results elsewhere are dropped, and pages elsewhere aren't opened; `web_keywords` are added to every search. Both apply at either strictness.

A profile's `audience` is `public` for one that talks with strangers, such as a front door's (#667, contract 1.108; see [topic-controls.md](topic-controls.md#talking-with-visitors)), or empty. With `public`, Toskar's rules for strangers come first in every turn, the owner's style, location, memories, capabilities, and guide stay out of it, Toskar's own replies (memory commands, setup offers) aren't given, and only tools that change nothing outside Toskar run. Any other value is refused.

A profile's `practice` is `medical` or `legal` (#232, contract 1.193; see [regulated use](regulated-use.md#medical-and-legal-profiles)), or empty. With either, Toskar's rules for sources and uncertainty are in every turn, and each answer's `notice` starts with a standing note in the App language. Any other value is refused.

`POST /api/v1/profiles/{id}/try-topics` (Admins) runs one `message` past the profile's topic controls, or draft `topics` sent in their place, for the editor's Try it panel. It answers `label` (`on_topic`, `small_talk`, `off_topic`, or empty when the check gave nothing usable), `held`, `replaced`, and `reply`. The check runs at either strictness; the answer is a quick one without tools, knowledge, or memories, and nothing is saved or recorded.

`GET /api/v1/profiles/{id}/topic-attempts?days=30` (Admins) lists what an Enforce profile held (`off_topic`) or whose answer it replaced (`answer_off_topic`): `total`, `by_day`, `by_where` (`kind` is `portal`, `key`, `person`, or `automation`, with `id`, `name`, and `count`), and the latest 100 `attempts` with their `where`. They're run records: kept and deleted with them, and `DELETE`-ing run records counts them in `topic_attempts`. `POST /api/v1/profiles/{id}/topic-attempts/{aid}/on-topic` adds that message to the profile's examples and forgets the attempts with it (`404 ATTEMPT_NOT_FOUND`, `409 EXAMPLES_FULL` at 20 examples).

### Pinning profiles

Admins choose what each role and person may use, such as files, making pictures or video, the web, and tools that change things, with `/api/v1/roles/{role}/capabilities` and `/api/v1/people/{id}/capabilities`; `GET /api/v1/me` answers `capabilities`, and something turned off answers `403 CAPABILITY_OFF` ([What people may use](people.md), #589).

Admins pin Members and Visitors to profiles (#345): `GET /api/v1/profile-pins` answers `{"roles": {"member": [...], "visitor": [...]}}`, and `PUT /api/v1/profile-pins/{role}` with `{"profiles": [...]}` sets a role's (empty is any profile). `PUT /api/v1/people/{id}/profiles` sets one person's in place of their role's: a list, `[]` for any profile, or `null` for their role's again; a person's `profiles` shows it. The Owner and Admins can't be pinned (`400 PIN_INVALID`), and only to profiles that exist. A pinned person's turns, from the app, `/v1`, MCP, or their automations, use the profile asked for when they may use it, and otherwise their first; `GET /api/v1/me` lists the profiles they may use in `profiles`.

### Chat portals

A chat portal (#205) is a branded chat page an Admin publishes for the people they serve, answering with its own profile, tools, memory setting, and language. Its page is `/p/<slug>`: only a chat, with the portal's branding, and none of the app around it.

- **Managing portals** (Admins): `GET` and `POST /api/v1/portals`, `GET`, `PATCH`, and `DELETE /api/v1/portals/{id}`. A portal has a `slug` (its address, 2 to 40 lowercase letters, digits, or dashes), `name`, `profile_id` (empty is the default profile), `tools` (`none`, `read_only`, or `profile`; new portals start with `none`), `memory` (off to start), `language` (empty follows the visitor), `access` (`open`, `passcode`, `members`, or `invited`), a write-only `passcode` (for `passcode` access) (at least 6 characters; `has_passcode` says whether there is one), `branding` (a JSON object the page reads, under 16 KB), and `enabled`. Errors: `PORTAL_INVALID`, `PORTAL_SLUG_TAKEN`, `PORTAL_NOT_FOUND`.
- **Branding:** the page reads these fields of `branding`, each optional: `title` (the portal's name when empty), `logo_url` (an http(s) or `data:image/…;base64` address), `accent` and `background` (hex colours), `theme` (`dark`, `light`, or `system`), `welcome`, `prompts` (up to six suggested first messages), and `footer`. Anything else is ignored, and a value that isn't the right kind is left out.
- **Visitors:** `GET /api/v1/portals/{slug}/page` answers anyone with the portal's name, access, language, and branding, and whether this browser has entered. `POST /api/v1/portals/{slug}/enter` (with `passcode` when it has one; ten wrong tries per address in ten minutes, then a wait) makes the browser a *guest*: a person who belongs to the portal, hidden from People, signed in by a `toskar_portal_<slug>` cookie. That cookie counts only on requests carrying `X-Toskar-Portal: <slug>`, so it never changes who the main app is in the same browser.
- **Members only and invited:** with `members`, people signed in to this Toskar as Members and up (#206) chat on the portal's page as themselves, under its settings and limits; anyone else is refused with `403 PORTAL_MEMBERS`, and the page offers to sign in, coming back after (`/?next=/p/<slug>`). With `invited`, Admins invite visitors by name: `GET` and `POST /api/v1/portals/{id}/visitors` (`name`; the answer has `person` and a one-time `link`, `/p/<slug>?invite=<token>`, good for a week), `POST /api/v1/portals/{id}/visitors/{vid}/link` for a new link, and `DELETE /api/v1/portals/{id}/visitors/{vid}`, which disables and signs them out at once. Opening the link (`enter` with `invite`) makes the browser that visitor, also on later visits; without one, `403 PORTAL_INVITE`. A portal invitation can't be used as a sign-in link (`/invites/{token}` doesn't know it).
- **Embedding:** `embed_origins` lists the websites (origins such as `https://shop.example.com`, up to 20, no paths) that may show the portal's page in a frame; every other page Toskar serves answers `Content-Security-Policy: frame-ancestors 'self'`, so no other website can frame the app. `GET /embed.js` is a script that adds a chat button to the page that loads it: `<script src="<Toskar>/embed.js" data-portal="<slug>" data-label="Chat" data-color="#0f766e"></script>`. In a frame, browsers hold back the portal's cookie, so the page enters with `embed: true`, gets its `session` in the answer, and sends it as `X-Toskar-Portal-Session`.
- **The Owner's view:** `GET /api/v1/portals/{id}/conversations` lists the portal's visitors' conversations, newest first (`id`, `title`, `visitor`, `messages`, `created_at`, `updated_at`), and `GET /api/v1/portals/{id}/conversations/{cid}/messages` reads one; a Members only portal's chats are each Member's own, so they aren't there. `GET /api/v1/portals/{id}/usage` counts visitors who wrote, conversations, and messages over the last 7 and 30 days. `retention_days` (30 to start, 0 keeps them, at most 3650) deletes visitors' conversations older than that, hourly, and anonymous visitors left with none. The portal page tells visitors the people who run it can read their chats. In What left this computer, a portal's chats are `portal`.
- **Limits:** `hourly_limit` (messages each guest may send an hour, 30 to start, 0 for none, at most 1000), `max_message` (characters, 2000 to start, 100 to 20000), and `concurrency` (the portal's chats at once, 2 to start, 1 to 20). A guest's chat over them answers `400 PORTAL_TOO_LONG` (with `details.max`), `429 PORTAL_BUSY`, or `429 PORTAL_RATE`. The page view includes `max_message`. Portal chats wait for the chats of the people who use Toskar, and automations, indexing, benchmarks, and training wait for them.
- **What a guest reaches:** only the portal's chat: `/chat`, their own conversations and their files, the live events about them (and no others), a tool's question, and leaving. Anything else answers `403 PORTAL_ONLY`, however the session is sent. A guest's chat always takes the portal's profile, tools, memory, and language, whatever the request or the conversation says. Turning a portal off stops its guests at once (`403 PORTAL_OFF`); removing it disables them.

### HTTPS

The API answers HTTPS and plain HTTP on the same port (#213), told apart by the first byte of each connection. The desktop app and this computer's browser use plain HTTP over loopback; phones, browsers, and apps on the local network can use `https://` and the same port.
- **Certificate:** Toskar makes an ECDSA P-256 certificate at first start, for `localhost`, the computer's name (and `.local`), and its local network addresses, and keeps it in `secrets/api-tls.crt` and `secrets/api-tls.key` (`0600`), so its fingerprint stays the same. It's self-signed: a browser or app asks you to trust it the first time. Settings › API keys shows the start of its SHA-256 fingerprint, such as `E863-B509`, to compare with what the browser shows.
- **Your own certificate:** set `api_tls_cert` and `api_tls_key` in `config.json`, or `TOSKAR_API_TLS_CERT` and `TOSKAR_API_TLS_KEY`, to PEM files, such as one from your own certificate authority. If they can't be read, Toskar's own certificate is used, and `GET /api/v1/tls` says why in `error`.
- **`GET /api/v1/tls`:** `enabled`, `fingerprint` (`sha256:` and the hex of the certificate), `short`, `not_after`, `custom`, and `error`. Connecting a device returns the fingerprint with the phone's key (`tls_fingerprint`, `tls_short`), so the phone can keep it and check it from then on.
- **`GET /api/v1/tls/next`** (#1263, contract 1.111): `{"fingerprint": "sha256:…"}` of the certificate that replaces one naming the computer, or `{}` when no switch is coming. Certificates made before #1263 have the computer's name in their subject and names, which the remote listener and the relay show anyone. Toskar makes a neutral certificate beside it (`secrets/api-tls-next.*`) and switches once every phone used in the last 30 days has asked this route (a watch's key doesn't count), or after 30 days. The old certificate is kept as `secrets/api-tls-old.*`. The app saves the fingerprint and takes the switch as the same computer. Certificates Toskar makes now carry only `localhost` and its addresses.
- **Plain HTTP:** still answered from the network for now, so phones on an older Toskar app keep working; a key on plain HTTP limits who can call the API but doesn't encrypt traffic. A later release will require HTTPS from the network.

### Browsers and websites

A website open in a browser on this computer can send requests to `127.0.0.1`, so the daemon checks two headers before anything else, on every route:

- **`Origin`**, when a browser sends one, must be the daemon's own address (its web UI), the desktop app's webview (`wails://wails`, `http://wails.localhost`), or a loopback address on the API port, such as `http://localhost:7331`. The allowed origin is echoed in `Access-Control-Allow-Origin`; `*` is never sent. Other origins get `403 ORIGIN_NOT_ALLOWED`.
- **`Host`** must name this computer: `localhost`, a `.localhost` name, or a loopback IP. With local network access on, any IP is accepted, and so is a hostname on a request from another device. A hostname on a request over loopback gets `403 HOST_NOT_ALLOWED`, which stops DNS rebinding. The names a container gives the computer it runs on, `host.docker.internal` (Docker Desktop) and `host.containers.internal` (Podman), are this computer over loopback, since no website's DNS can claim them (#1057).

A request with a valid API key passes both checks, and a preflight that announces an `Authorization` header is answered for any origin. Clients that are not browsers, such as `toskarctl` and `curl`, send no `Origin` and are unaffected. A reverse proxy on this computer must keep a loopback `Host` or send a key.

Bifrost, on port 7332, is a separate server. Its protected routes require a paired-node token. Pairing routes answer before trust exists; they check signatures and limit attempts. See [clustering.md](clustering.md).

## Corresponding source

`GET /about` and `GET /source` return the same JSON and do not require an API key:

```json
{
  "name": "Toskar Core",
  "version": "1.4.0",
  "commit": "abc1234",
  "license": "AGPL-3.0-or-later",
  "source": "https://github.com/yeixio/toskar-core/tree/v1.4.0"
}
```

`GET /api/v1/version` includes `license` and `source` as well. The Settings page links to that source URL.

A release build, which sets `version.Version` from the tag, points `source` at `https://github.com/yeixio/toskar-core/tree/v<version>`. A development build with a known commit points at `.../tree/<commit>`. A build with neither points at the repository itself.

If you distribute or operate a modified Toskar Core over a network, set the source URL so users can obtain the corresponding source for your modified version:

```text
-X github.com/yeixio/toskar-core/internal/version.SourceURL=<url-of-your-corresponding-source>
```

The same text is printed by `toskar -version` and by `toskarctl version` or `toskarctl about`.

## Route reference

Control-plane routes are under `/api/v1`. The OpenAI-compatible routes are under `/v1`, and Toskar's MCP server is `/mcp` (see [MCP](mcp.md)). `GET /about` and `GET /source` are at the root.

### System

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/health` | The process is up, and `acceleration`: where the loaded models run (`gpu`, `partial`, `cpu`, `cpu_expected`, or `idle`) |
| GET | `/version` | Version, commit, license, corresponding source, and client `contract` |
| GET | `/hardware` | This computer's CPU, memory, disk, and accelerators |
| GET, PATCH | `/settings` | Read or change settings (see [Configuration](configuration.md#settings)). `PUT` is accepted as `PATCH`. A field that isn't a setting answers `400 INVALID_SETTING` with `setting`, and nothing changes (#1464). For Admins, `GET` has `main_model`: the main chat model, `{model_id, name, memory_bytes, memory_total_bytes, fits, always_running}`, where `fits` says it needs at most half of this computer's memory, beside `main_model_ready` (`""` until an Admin chooses, `always`, or `managed`). `PATCH` with `main_model_ready: "always"` keeps that model running; `"managed"` lets go of the model `always` kept (#1472, contract 1.132). `main_model` also has `chosen`, `profile_id` and `profile_name`: whether someone chose the model as the Fast model of the profile new chats use, or Auto picked it. `step_aside` unloads models from this computer's graphics card while a game or another program is using it, and `step_aside_available` says it has a card Toskar can watch (#1363, contract 1.163). `PATCH` with `main_chat_model` (an installed chat model's id, or `""` for Auto) chooses it (#1481, contract 1.134). |
| POST | `/settings/reset` | Clear application state; `delete_models=true` also removes model files |
| GET, POST | `/diagnostics` | Build the diagnostic bundle, which omits secrets. `?include_conversations=true` adds chats. |
| GET | `/diagnostics/first-answers` | How long answers took to start over the last `?days=` (7, at most 90): chat runs that reached a first token, in `groups` by `client` and `cold` (a model loaded first), each with `runs`, `remote`, the median `first_word_ms` and `first_word_p90_ms` from the request to the first token, and the median `load_ms`. Automations are left out. The Diagnostics page shows it. |
| GET | `/diagnostics/prompt-cache` | How much of chats' later turns each model read from its prompt cache over the last `?days=` (7, at most 90), in `models`: each with `model_id`, `turns` (completed chat turns after a chat's first, where the model ran on this computer and was already running), `prompt_tokens`, `cached_tokens`, `reuse` (0 to 1), and `low` when at least 5 turns reused under half. Other runtimes and paired computers don't report their cache, so they're left out. The Diagnostics page shows it (#838). |
| GET | `/diagnostics/report` | What a "Report this" sends with a problem (#588, contract 1.32): `version`, `commit`, `contract`, `os`, `arch`, `cpu`, `memory_gb`, and `gpus` by name. For an Admin, `log` has Core's last 40 warnings and errors, each as time, level, message, and its error, code, status, model, runtime, backend, or route, with nothing else from the line. Everything is scrubbed first: email addresses, keys and tokens, the name in a home folder, and the computer's name are hidden, and internet addresses are replaced by their kind (home network addresses stay). Members and paired devices may call it. With `?last_stop=true` (contract 1.171), an Admin's `log` is the one from before Toskar last stopped unexpectedly, with a crash's trace. |
| POST | `/diagnostics/report` | Sends a problem report to Toskar (#588, contract 1.40): `{product, app, where, code, error, note, email, details, last_stop}`, where `product` is `core` (the default) or `apps`. Core scrubs `error` and `note` the same way, adds the report above when `details` is true, and posts it to Toskar's report service (`https://toskar.ai/api/report`, or `TOSKAR_REPORT_URL`), which files it in a private issue tracker, grouped with others for the same error and version; a reply `email` is sent to the Toskar team, never into the issue. Answers `{status, number}`: `created`, or `added` when others hit the same thing. Each one is listed in What left this computer as `problem_report`. Members and paired devices may send. Errors: `400 REPORT_INVALID`, `403 REPORTS_OFF` (the `problem_reports` setting is off, as it is until an Admin turns it on), `429 REPORT_RATE_LIMITED`, and `502 REPORTS_UNAVAILABLE` when the service can't be reached, for the client to send it by email instead. |
| GET | `/diagnostics/last-stop` | Whether Toskar stopped unexpectedly before this start (#1661, contract 1.171): `stop` has `at`, `kind` (`crashed`, an error in Toskar itself, or `killed`, a stop from outside such as the system running out of memory), the `version` that stopped, a crash's `reason` and `trace`, and the last lines of its `log`, all scrubbed. `stop` is left out after a stop that was asked for or a restart of the computer; on Windows only a crash is noticed. It stays until dismissed. Admins only. |
| DELETE | `/diagnostics/last-stop` | Dismisses it. Admins only. |
| GET | `/diagnostics/runtime` | The daemon's memory (`heap_bytes`, `sys_bytes`) and goroutines `now` and in `samples` taken every `interval_seconds` (five minutes) for the last day, oldest first, since `started_at`. The Diagnostics page charts it. |
| GET | `/logs` | Log files. `GET /logs/{name}` returns one; `?tail_bytes=` limits it to the end. |
| GET | `/events` | Server-sent event stream (see [Events](#events)) |
| GET | `/capabilities` | The capability inventory. `?ask=` returns the abilities a question is about. `GET /capabilities/models/{id}` says which computers can run a model. |
| GET | `/caches` | Every cache with its policy and counts. `POST /caches/{name}/clear` clears one. |
| GET | `/performance` | Recent generation runs with timings. `?sort=`, `?order=`, `?limit=` |

### Chat

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/chat` | Send a message through a profile. Takes `conversation_id`, `message`, `profile_id`, `model_id` (`auto` for Auto), `effort`, `attachments` (artifact ids), `execution` (where it runs), `time_zone` (the person's IANA time zone, such as `America/Juneau`; the app sends the browser's), `client` (the app asking: `phone`, `tablet`, `watch`, `car` (the phone app in CarPlay, contract 1.65), `tv`, `desktop`, or `web`; its run is traced with it, contract 1.30), `project_id` (one of the caller's [projects](#projects): a chat not yet in a project joins it, and without `conversation_id` the turn uses it without saving a chat; contract 1.87), `swarm` (`split` or `race`: run the turn as a [swarm](#swarms); Members and up, contract 1.88), `make_room` (stop the models kept running on this computer if this answer's model doesn't fit beside them; Admins only, contract 1.98, #966), `wait_for_model` (keep to `model_id`: when it can't answer now, wait up to an hour and try it again instead of answering with another model; in a saved chat the turn goes on when the connection closes, until `/chat/stop`; ignored with `auto`; contract 1.180), `private_cards` (the app shows the private items an answer names in `meta.private`; without it, an answer to a phone says they're in Toskar on the computer; contract 1.202), and `stream`. Every turn is told the current date and time in that zone, or this computer's when it is empty or unknown; an automation's run uses its schedule's zone. Progress arrives on `/events`. |
| POST | `/chat/stop` | Stop a conversation's running turn: `{"conversation_id": "..."}` returns `{"stopped": true}` when one was running. Another person's chat reads as not running |
| POST | `/chat/tool-results` | Answer a `tool_call` from a chat sent with `client_tools`: `{"call_id": "...", "result": ...}`, or `"error"` when the function failed (#1593) |
| GET, POST | `/conversations` | List or create chats. A swarm's agents' chats are left out unless `?swarm_id=` names the swarm, which lists its coordinator's chat and its agents' (contract 1.88); a chat has `swarm_id` and `swarm_role` (`agent:N` for an agent's). `?project_id=` lists one project's chats, and a new chat takes `project_id` to start in one of the caller's projects (contract 1.87, `404 PROJECT_NOT_FOUND` for another person's) |
| PATCH, DELETE | `/conversations/{id}` | Change a chat's `title`, `profile_id`, `model_id`, `memory_off`, `compact_off` (keep it verbatim: auto-compact never summarizes it, #342), `project` (the full path of a folder on this computer for it to work in, or empty for none; Admins, #1017, contract 1.85), or `project_id` (move it into one of the caller's projects, or empty to take it out; contract 1.87), or delete it with its files |
| POST | `/conversations/delete` | Delete several chats at once, with their messages and files (#452, contract 1.25): `{"ids": [...]}`, 1 to 1,000. Answers `{"deleted": [...], "skipped": [{"id", "reason"}]}`; a chat that isn't the caller's, or doesn't exist, is skipped as `not_found`. Allowed wherever a single delete is: people, paired devices, and portal guests, each for their own chats. `INVALID_CONVERSATION_IDS` for none or too many |
| GET, POST, DELETE | `/conversations/{id}/share` | The chat's read-only page on the network (#1585): its `path`, `url`, whether other computers reach it, and `expires_at`. POST makes the link, or returns the one it has; `{"days": 7}` sets how long it works from now, up to 365, and `0` until it's switched off (contract 1.221). DELETE switches it off |
| GET | `/shared` | The caller's chats that are shared now (contract 1.221) |
| GET | `/shared/{token}` | What the link shows, without signing in: the chat's title and messages. `404` once it's switched off, its time is up, or an Admin has turned sharing off for its person |
| GET, DELETE | `/conversations/{id}/browser` | What the chat's browser shows (contract 1.177, #1370): `open`, `version`, `url`, `title`, `doing`, `target`, `asked`, `taken_over`, and a JPEG `frame`. With `?after=<version>` it answers once there's something newer, after 20 seconds at most. DELETE ends the turn and closes the browser with its sign-ins |
| POST | `/conversations/{id}/browser/take-over`, `/hand-back`, `/input` | The person takes the page, clicks and types on it (`events`), and gives it back (`done: false` when they didn't do what Toskar asked) |
| GET | `/conversations/{id}/turn` | What the chat's running turn has done so far, for an app that opens it midway (#1017, contract 1.86): `running`, `started_at`, `steps` (`tool_id`, `summary`, `status`), the end of the running command's `output`, the answer's `text` so far, and `waiting`, each `tool.requested` still unanswered. Not running, only `running: false`; the messages have the rest. |
| GET | `/conversations/{id}/pages/{page}` | A page a tool answered with (a message's `meta.pages`), to show in a frame (#587, contract 1.216): `frame`, its address for ten minutes, and the tool's `args` and `result`. `POST …/call` (`name`, `arguments`) runs one of its source's tools for it, with the permission it has in the chat, and `POST …/resource` (`uri`) reads a resource. Show it only in a frame with `sandbox="allow-scripts allow-forms"`. See [Pages](mcp.md#pages) |
| GET | `/conversations/{id}/messages` | A chat's messages as shown, with each answer's `meta` and, where a retry or an edit made more than one, `versions` |
| GET | `/conversations/{id}/summary` | The chat's auto-compact summary (#342, contract 1.35): what the model sees in place of its older messages, through `through_message_id` (`message_count` messages), with `edited` when the person corrected it. `404 SUMMARY_NOT_FOUND` before it's compacted. Every message stays saved |
| PUT | `/conversations/{id}/summary` | Correct the summary with `{"summary": "…"}`; later summaries keep the correction (`SUMMARY_EMPTY` for none) |
| POST | `/conversations/{id}/automation-drafts/{draft_id}` | Create the automation an answer drafted (`meta.automation`), exactly as drafted; answers it, or `404 NOT_FOUND`. A phone's key may use it, and not `POST /automations` (contract 1.185) |
| POST | `/conversations/{id}/compact` | Compact now, whatever the chat's size, keeping at most its newest half verbatim; answers the summary, or `400 NOTHING_TO_COMPACT` for a chat too short |
| POST | `/conversations/{id}/from-summary` | A new chat, with the same profile and model, that begins with this chat's summary |
| PUT | `/conversations/{id}/messages/{mid}/shown` | Show that version of its point, with what followed it; answers with the chat as shown |
| GET | `/conversations/{id}/artifacts` | Files attached to or made in a chat |
| POST | `/artifacts` | Upload a file to attach: `name` plus `text`, or `content_base64` for binary files. Until it is sent with a message, it has an `expires_at` |
| GET, POST, DELETE | `/images/setup` | Image generation: what is installed and the models on offer, start setting up a model (`model_id`) in the background, or stop the setup. Poll `GET` for its progress. `?node_id=` does the same on a paired computer (#153), whose status adds `free_bytes`; a computer running an older Toskar answers `SETUP_REFUSED` saying it needs a newer one. |
| DELETE | `/images/models/{id}` | Delete an installed image model |
| GET, POST, DELETE | `/video/setup` | Video generation, the same way: status, start setting up a model (`model_id`), or stop, here or with `?node_id=` |
| DELETE | `/video/models/{id}` | Delete an installed video model |
| GET, DELETE | `/artifacts/{id}` | A file's details, or delete it. `GET /artifacts/{id}/content` returns the bytes as a download. |
| GET, POST | `/memory` | Memories (Muninn). GET returns the person's own `memories`, `everyone` (what Admins saved for every Member's chats, contract 1.173), and `categories`. POST takes `content`, an optional `category`, and `everyone: true` to save it for everyone, which only an Admin may do |
| PATCH, DELETE | `/memory/{id}` | Change a memory's `content`, `category`, `enabled`, or `local_only`, or move a [project's](#projects) memory to the person's own with `project_id` empty (one they already have is kept instead and returned; contract 1.87), or delete it. A memory's `project_id` names the project it belongs to, or is left out for the person's own. `everyone` true shares it with everyone, and false makes it the Admin's own; only an Admin may do that, or change or delete a memory for everyone (403 `ROLE_REQUIRED`, contract 1.173) |
| GET, PUT | `/memory/learning` | Learn from conversations (#1371): `enabled`, the person's own switch (on by default), and `changes`, the latest 50 changes Toskar made on its own, newest first: `action` (`add`, `edit`, `retire`), `before`, `after`, `evidence` (the person's words it rests on), `conversation_id`, and `status` (`kept` or `undone`). PUT takes `{"enabled": false}` |
| GET, DELETE | `/memory/services` | Which connected services the person uses for what (#192, contract 1.195): `services`, each with `service`, `name`, `words` (`word`, and `in_use` once it goes with the service often enough to offer it), and `used_at`. DELETE forgets them all, and DELETE `/memory/services/{service}` one |
| POST | `/memory/changes/{id}/undo` | Undo one kept change: a learned memory is removed, an edit put back, a retired memory restored. 400 for a change already undone |
| POST | `/memory/restore` | `{"before": "<time>"}` undoes every kept change made after it, newest first, and answers `{"undone": n}` |
| GET, PUT | `/personalization` | How answers should look: `length`, `tone`, `format`, `units`, `about_me`, `instructions`, `location` |
| GET | `/runs` | Run traces, newest first. `?conversation_id=`, `?limit=`. `GET /runs/{id}` returns one. A run has `client` (as sent, `other` for an app it doesn't know, empty when not sent) and `remote` when it came from outside the home network. |
| GET, POST | `/tasks` | Orchestration tasks. `GET /tasks/{id}` returns one with its steps. |

### Models and runtimes

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/models` | The catalog and installed models, with `support_role` and fit. An installed model with a newer catalog model in its line that isn't installed too says which in `newer` (#593, contract 1.107). The `notify_newer_models` setting, on by default, tells Admins once per new generation, and once per newer version of a directory plugin (#587). |
| GET | `/models/fit` | How well each catalog model fits each computer |
| GET | `/models/recommend` | A recommended setup. `?purpose=` (`general`, `coding`, `research`) |
| GET | `/models/browse` | Search Hugging Face GGUF models. `?q=`, `?limit=`. A repository with a vision projector (an `mmproj` file) is tagged `vision`. On a Mac that runs them, models in Apple's MLX format are among the results, with `format` `mlx` and the repository's page as `source_url` (#1709, contract 1.201) |
| POST | `/models/{id}/install` | Install a catalog model |
| POST | `/models/install-from-url` | Install a GGUF from a URL, or on a Mac with an M1 chip or newer a model in Apple's MLX format from its Hugging Face page, `https://huggingface.co/{owner}/{repo}` (#1709). An MLX model's settings, tokenizer, and weights come from one revision, into a folder of its own; a program in the repository is never downloaded. What can't run is refused before the download: `MLX_NEEDS_MAC`, `MLX_SANDBOXED`, `MLX_ARCHITECTURE`, or `MLX_NOT_IN_REPO`. For a Hugging Face `resolve` URL, the daemon reads the repository's file list: the download is checked against the file's SHA-256, and a vision model's projector from the same folder (full precision first) downloads with it, so the model can see pictures. The projector is never taken from the request |
| POST | `/models/install-from-url/preview` | What installing from a URL would download, without downloading it (#611, contract 1.31). Takes `source_url`. Answers `model_id`, `filename`, `format` (`gguf` or `mlx`), `size_bytes` and `projector_bytes` from the repository (missing when it doesn't say), `free_bytes` where models are kept, `installed` with `installed_as` when it's already a model here (including a copy added in place from another app), and `elsewhere`: the same file in LM Studio, Ollama, llama.cpp, or GPT4All, matched by file name, by Ollama's blob named for the file's SHA-256, or, from 100 MB, by size to the byte. Models → Add a model → From a link shows it before downloading, and offers a copy in `elsewhere`, used where it is, first. |
| POST | `/models/import` | Add a model from a GGUF file (#467): `{"path", "in_place", "id", "display_name", "tags"}` for a file on this computer, or the file itself as an `application/octet-stream` body with `filename` (and optionally `display_name`, `id`) in the query. The header is read and every tensor checked to lie inside the file before anything is added, so an incomplete copy, a file that isn't GGUF, or a vision projector (`MODEL_FILE_INVALID`, `MODEL_FILE_PROJECTOR`) is refused. By default the file is copied into the models folder in the background, with `model.download` progress events, and the original can be deleted; with `in_place` it's used where it is, and deleting the model leaves the file. The name, architecture, quantization, context length, and parameter count come from the header. Answers `model_id`, `status` (`copying` or `installed`), and `details`. `path` can also be an MLX model's folder on a Mac with Apple silicon, always used in place (#72); one that can't run here is refused with `MLX_NEEDS_MAC`, `MLX_ARCHITECTURE`, or `MLX_SANDBOXED` |
| GET | `/models/import/found` | Models other local AI apps already downloaded on this computer (#467), and GGUF files put in Toskar's own models folder by hand that aren't models yet, as `app` `toskar` (#763): LM Studio (`~/.lmstudio/models`), Ollama (its manifests name each `model:tag`'s blob; `OLLAMA_MODELS` moves the folder), llama.cpp's cache, and GPT4All, each with `app`, `path`, `name`, `size_bytes`, `architecture`, `parameters`, `quantization`, and `model_id` when it's already a model here. Models in Apple's MLX format are listed too, from LM Studio's folder, Toskar's, and Hugging Face's cache (`app` `huggingface`), with `format` `mlx` and `path` their folder; `unsupported` is the error code of why one can't run on this computer (#72, contract 1.169). Only headers and manifests are read; incomplete files and vision projectors are left out. Add one with `POST /models/import` and its `path`, usually `in_place` (a file in Toskar's models folder always is, never copied beside itself): an Ollama blob has no `.gguf` name, and is accepted because it's listed here. An app sandboxed away from these folders finds nothing |
| PATCH | `/models/{id}` | Rename or retag a model added from a file or a link (#467): `display_name` (1 to 120 characters) and `tags` (`general`, `coding`, `reasoning`, `writing`; Auto sends coding requests to one tagged `coding`). A catalog model answers `MODEL_NOT_EDITABLE` |
| PUT | `/models/{id}/projector` | Give an installed model its vision projector, `{"path"}` to a GGUF `mmproj` on this computer, copied beside the model, so it can see pictures and is tagged `vision`. A path import's answer offers one found beside the file as `projector`, and `/models/import/found` lists each model's `projector` when its app keeps one (Ollama's projector layer, or an `mmproj` file in the same folder). `MODEL_FILE_NOT_PROJECTOR` for a model file |
| PUT | `/models/{id}/slots` | How many requests a chat model installed on this computer answers at once, `{"slots": 1}` to `4`, so a [swarm](#swarms) can run that many agents on it together (#1135, contract 1.88). llama-server starts with `--parallel` set to it and `--ctx-size` set to the window times the slots, so each slot keeps the whole context window and the model takes more memory, as its fit says. A loaded model starts again with it on its next request. `MODEL_SLOTS_INVALID` outside 1 to 4, `MODEL_SLOTS_CONTEXT` when each slot would have less than the 8,192 tokens a task needs (with `slots`, `context_per_slot` and `needed`), `MODEL_SLOTS_MEMORY` when every slot's cache wouldn't fit this computer. `GET /models` says each installed chat model's `slots`, and a paired computer's swarms read it too; a model on a computer from before slots counts as 1 |
| PUT | `/models/{id}/always-running` | Keep a chat model installed on this computer loaded, `{"always_running": true}`, or let the idle sweep unload it again with `false` (#966, contract 1.94). Turning it on loads it. It loads when Toskar starts and again if it stops, and isn't unloaded when idle. On a graphics card with memory of its own it steps aside while a picture or clip is made, and loads again two minutes after the last one ends (#1566). A model the person stops with `POST /models/{id}/stop` stays stopped until it's started again or Toskar starts. The model list says `always_running` on it. The answer has `memory_left_bytes`, this computer's memory less what the models kept running need, when it's known (1.95). When a model runs out of memory beside one kept running, the chat's `model_health` failure names it in `kept_running_model_id` and `kept_running_name`; sending the message again with `make_room` stops it for that answer, and it loads again once the model it made room for is unloaded, and no sooner than two minutes later (1.98). |
| DELETE | `/models/{id}` | Remove an installed model |
| POST | `/models/{id}/start`, `/models/{id}/stop` | Load or unload a model |
| GET | `/diagnostics/gpu` | What this computer still needs for Toskar to use its GPU: each missing piece (`vulkan_loader_missing`, `vulkan_driver_missing`, `render_access_denied`, `nvidia_driver_missing`, `windows_driver_missing`, `cpu_build`) with a fix `command` written for this computer, or a `url` |
| GET | `/performance/live` | Live CPU, memory, and GPU figures for this and paired computers: now, the last hour, and per-minute averages for the day (see [GPU acceleration](#gpu-acceleration)) |
| GET | `/models/running` | Loaded models, with `mode` (`embedding` or `reranking` for supporting models), `speed_tok_per_sec` from their latest replies, `acceleration`: where each runs (see [GPU acceleration](#gpu-acceleration)), and `resident_bytes`: the system memory its process holds, measured at most 10 seconds ago (contract 1.90), beside `memory_bytes`, the catalog's estimate. On Linux it's the memory the process allocated, without the model file it maps. `always_running` marks a model kept loaded (#966, contract 1.96) |
| POST | `/models/warm` | Start loading the model a chat would use, and answer at once (#498, contract 1.26), so it loads while someone types or speaks. Takes `profile_id` (empty: the default profile) and `model_id` (empty or `auto`: what Auto would pick for a general chat, the profile's fast model first). Answers `{"model_id", "status"}`: `loading`, `loaded`, `busy` (a model is answering, so nothing new loads), `no_room` (it wouldn't fit beside the loaded models), `not_local` (not installed on this computer), or `none`. Paired devices and everyone who may chat can call it |
| GET, PUT, DELETE | `/models/{id}/rating` | This person's 1–5 star rating of a model, and exactly what sharing it would send. See [Community ratings](#community-ratings). |
| POST | `/models/{id}/rating/dismiss` | Stop asking for a rating of a model |
| GET | `/ratings/community` | Everyone's ratings of the models here, from hardware like this computer's, overall, and by language |
| GET | `/runtimes` | Runtimes and their detection |
| GET, PUT | `/external-server` | The external OpenAI-compatible server: `base_url`, `has_key`, and its `models`; PUT takes `base_url`, `api_key`, and `clear_key` |
| GET, PUT | `/comfyui` | Admin. The connected ComfyUI: `base_url`, `has_token`, and what a check found (`info`: version, `devices`, `models` by kind, `node_types`) or why it failed (`error`); PUT takes `base_url`, `token`, and `clear_token` |
| GET, POST | `/comfyui/workflows` | Admin. Saved workflows (`name`, `description`, `inputs`, `nodes`, `use_for`); POST saves `{name, description, graph, inputs}`, where `graph` is the workflow exported in API format and `inputs` (detected when left out) map `prompt`, `negative`, `seed`, `image`, `width`, and `height` to a `node` and `field` |
| POST | `/comfyui/workflows/detect` | Admin. The inputs found in `{graph}` |
| PATCH, DELETE | `/comfyui/workflows/{name}` | Admin. PATCH `{use_for}` with `pictures` or `clips` makes new ones with the workflow in place of the built-in engine, taking the use from any other; empty runs it only by name (contract 1.179). DELETE removes it |
| POST | `/runtimes/{id}/install` | Install a runtime (`llamacpp`) |

### Profiles and tools

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/profiles` | List or create profiles. Names are unique, ignoring capitals and spaces at the ends: creating or renaming onto a taken name answers `400` `PROFILE_NAME_TAKEN` with `name` |
| GET, PATCH, DELETE | `/profiles/{id}` | Read, change, or delete a profile, including its roles, tools, `knowledge_sources`, and `orchestration` |
| POST | `/profiles/{id}/reset` | Put a built-in profile back to how Toskar ships it. Other profiles are refused with 400 |
| GET | `/tools` | Every tool's descriptor (level, input schema, outputs, requirements, time limit, provider), with whether it is enabled, its `health`, and the profiles that allow it |
| GET | `/tools/{id}` | One tool's descriptor |
| GET | `/tools/runs` | Audited tool calls, newest first; `?tool_id=`, `?conversation_id=`, `?limit=` |
| POST | `/tools/{id}/enabled` | Turn a tool on or off everywhere |
| POST | `/tools/{id}/test` | Run a tool with `args` and return its result |
| POST | `/tools/decide` | Answer an Ask approval: `request_id`, `allow`, and `allow_session`, which lets that tool run in the same chat without asking again until Toskar restarts. It never reaches other chats or people, and a tool that asks because the chat read someone else's writing asks each time (#959). A click or typing in Toskar's browser is allowed for its site instead (#1370): `tool.requested` says where it would act in `page_site` and `page_target`, and offers `allow_site` unless it may buy, send, post, or delete |
| GET | `/tools/activity` | Recent tool calls, kept in memory for this process |
| GET | `/tools/providers` | Each computer's providers for image and speech tools, which can run on any paired computer: state (healthy, installing, failed, unavailable), what runs it, whether a GPU does the work, and the `languages` it works in (`auto_detect` when it tells the language itself) |
| GET | `/connectors` | Connected services and their status |
| PUT, DELETE | `/connectors/{id}` | Connect a service (`{"values": {...}}`), or disconnect it. `POST /connectors/{id}/check` tests the stored credential. |
| GET, POST | `/web-apis` | Web APIs turned into tools (#1139, Admin). POST takes `name`, and either `openapi` (the description's text, with `operations` to keep and `base_url` to override its server) or `request` (`method`, `path` as a full address with `{placeholders}`, `summary`), or `openapi_url` (where to read the description), plus `auth_header` or `auth_query` (the query parameter the key goes in), `key` (kept in the secrets directory, never returned), `local_network`, and `risks` (`{"<operation id>": "read"|"write"}`, overriding what the method says). Each operation becomes a tool; see docs/tools.md |
| POST | `/web-apis/preview` | `{"openapi": "..."}` or `{"openapi_url": "...", "local_network": false}` reads a description and returns its `title`, `base_url`, `auth_header`, `auth_query`, and `operations`, without adding anything |
| PATCH | `/web-apis/{id}` | Change `name`, `base_url`, `auth_header`, `auth_query`, `key` (`"-"` removes it), `local_network`, or `risks`; fields left out stay as they are (#1593) |
| DELETE | `/web-apis/{id}` | Remove a web API, its key, and its tools |
| GET, PUT | `/tools/access` | Who gets each connected source's tools (#1593, Admin). PUT takes `source` (`webapi:<id>`, `mcp:<id>`, or `knowledge:<id>` for a knowledge source, which others then can't list, read, or search, #1364), `who` (`everyone`, which removes the rule, `admins`, or `chosen`), and `people` and `profiles` for chosen. Admins always get them |
| GET | `/devices` | The connected services' devices (#586, contract 1.51): `{"devices": [{connector, device, name, kind, state}]}`, by a kind that doesn't depend on the service: `camera`, `sensor`, `speaker`, `light`, `switch`, `lock`, `cover`, `climate`, or `other`; `?kind=camera` narrows to one. `device` is how the service names it, such as Home Assistant's `camera.driveway`, and is what automations' cameras and device triggers take. A service that isn't connected has none. |
| GET | `/license` | Toskar Pro's trial or Unlock (yeixio/toskar-apps#336, contract 1.52; `available` 1.53): `{kind, trial_ends, store, limited, days_left}`. `kind` is empty for Core on its own, or `available` (the Mac App Store's free trial isn't started; new setup answers `TRIAL_NOT_STARTED`), `trial`, `unlocked`, `ended`; a trial past its end reads `ended`. While `limited`, installing models, creating automations, and adding people answer 403 `UNLOCK_REQUIRED` (with `store`); what's set up keeps working. |
| PUT | `/license` | Set by the Toskar Pro desktop app only: from this computer, with the `X-Toskar-Shell` secret it started Core with (`TOSKAR_SHELL_SECRET`); otherwise 403 `SHELL_ONLY`. |
| GET, POST | `/mcp/servers` | MCP tool sources, or add one |
| GET, PATCH, PUT, DELETE | `/mcp/servers/{id}` | Read, change, replace, or remove a source |
| POST | `/mcp/servers/{id}/check`, `/sign-in`, `/sign-out` | Test a source, or start or end its browser sign-in |
| POST | `/mcp/sign-in/finish` | Finish a sign-in from the `address` the browser ended on, when it was on another computer (#190) |
| GET | `/mcp/servers/{id}/logs`, `/prompts`, `/resources` | A source's log, prompts, and resources. `POST /mcp/servers/{id}/prompts/{name}` fills in a prompt. |
| GET | `/mcp/gallery` | Known MCP servers to add |
| GET | `/mcp/import` | MCP servers set up in other apps on this computer, with secrets hidden |
| POST | `/mcp/parse` | Read pasted MCP configuration into sources, and what each still needs |
| POST | `/mcp/bundles` | Read a plugin's file, an MCP bundle (`.mcpb`, sent as `application/octet-stream`): its name, version, author, settings (`fields`), and tools, without running it. `POST /mcp/servers` with its `id` as `bundle`, and `values`, installs it. `sandbox`, `network`, and `folders` say what it will get; for one that doesn't say its `network`, `POST /mcp/servers` takes it (#587, contract 1.210, the sandbox 1.211, Admin). When a version of it is installed, `installed` says which, `fields` carry its settings, `new_network` and the folders' `new` are what it didn't ask for, and `POST /mcp/servers` with `update` replaces it (contract 1.213). `?lang=pt-BR` describes it in that language, or the nearest one the file has (contract 1.222); `/mcp/directory/bundle` takes it too |
| GET | `/mcp/directory` | The Official MCP Registry's plugins for this kind of computer, from toskar.ai's daily list: `plugins` (`name`, `title`, `description`, `version`, `downloads`, `reviewed`, `installed`, links), `total`, and `stale` when the kept copy is shown. `q` searches, `offset` gives the next 30. 502 `PLUGIN_LIST_UNAVAILABLE` with no copy (#587, contract 1.217, Admin) |
| POST | `/mcp/directory/bundle` | Download the plugin with that `name` from its GitHub release and read it, answering as `/mcp/bundles` does. 502 `PLUGIN_DOWNLOAD_FAILED`, or `PLUGIN_FILE_CHANGED` when its SHA-256 isn't the one listed (contract 1.217, Admin) |
| GET | `/mcp/share` | What other apps need to use Toskar over MCP: `url`, `command`, `args`, `needs_key` |

### Knowledge

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/knowledge/sources` | Connected knowledge (Mimir), or add a source: `kind` `path`, `text`, `database`, or `api`; `profile_ids` adds it to those profiles too, since a chat searches only its profile's sources |
| GET, PATCH, DELETE | `/knowledge/sources/{id}` | Read, change (`name`, `text`, `local_only`, `remote`), or remove a source |
| POST | `/knowledge/sources/{id}/refresh` | Reindex now |
| GET | `/knowledge/sources/{id}/content` | The copy kept for a pasted or uploaded source |
| GET | `/knowledge/sources/{id}/meanings` | What words mean in a database or spreadsheet source, as chat saved them |
| PUT | `/knowledge/sources/{id}/meanings` | Save `{term, meaning}`, replacing what the word meant (Admin) |
| DELETE | `/knowledge/sources/{id}/meanings/{mid}` | Forget a saved meaning (Admin) |
| POST | `/knowledge/search` | Passages that match a question |

Uploads send `text`, or `content_base64` for binary files such as `.xlsx` and `.pdf`. The same field works for `/training/classify` and `/training/ais/{id}/materials`.

### Projects

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/projects` | The caller's projects, newest activity first, with `chat_count`; or make one: `name`, and optionally `instructions`, `profile_id`, `model_id`, `memory_off`, `knowledge` (source ids to link; Members and up), and `folder` (Admins) |
| GET, PATCH, DELETE | `/projects/{id}` | Read, change, or delete a project. Fields left out stay as they are. `folder` is the full path of a folder on this computer, or empty for none; it needs an Admin (`ROLE_REQUIRED`) and must be a folder (`NOT_A_FOLDER`). Delete removes its files and its memories; its chats move out of it unless `?chats=delete`, which deletes them too |
| POST | `/projects/{id}/files` | Add a file to the project's knowledge: `filename` plus `text`, or `content_base64`. A file with that name is replaced; one Toskar can't read is refused. Answers the project with its `files` |
| DELETE | `/projects/{id}/files/{name}` | Remove a file (`PROJECT_FILE_NOT_FOUND` for one it doesn't have) |
| GET, PUT | `/projects/{id}/members` | Sharing (contract 1.174, #1364), for the person who made the project. GET lists everyone it can be shared with (Members and up): `person_id`, `name`, and `access`, empty for none. PUT takes `members`, each with `person_id` and `access` (`view`, or `chat` for viewing and chatting), in place of who it was shared with, and answers the project. The chats of someone left out move out of it and stay theirs |
| DELETE | `/projects/{id}/members/me` | Leave a project shared with the caller; their chats move out of it |
| GET | `/projects/{id}/chats` | Every person's chats in a project the caller is in, newest first: `id`, `title`, `person_name`, `mine`, `updated_at` |
| GET | `/projects/{id}/chats/{chat}` | One of those chats to read: `title`, `person_name`, `mine`, and `messages` with `role`, `content`, and `created_at`, without files or steps |
| GET, POST | `/lists` | The lists every Member shares (contract 1.175, #1364): each with `items`, `shopping` for the built-in shopping list, and `can_delete`; or make one from `name` (`LIST_EXISTS` for a name there already is). Members and up, as for every route here |
| DELETE | `/lists/{id}` | Delete a list and what's on it, for the person who made it and Admins (`LIST_NOT_YOURS`). The shopping list stays (`LIST_BUILTIN`) |
| POST | `/lists/{id}/items` | Add `text`. What's already there is returned with 200 instead of 201, and what was checked off is put back |
| PATCH, DELETE | `/lists/{id}/items/{item}` | Reword an item (`text`), check it off or put it back (`done`), or remove it for good |
| DELETE | `/lists/{id}/done` | Remove every checked-off item for good |

Notes (contract 1.223), each person's own, for Members and up; another person's reads as `404 NOTE_NOT_FOUND`:

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/notes` | The caller's notes, newest first, without transcripts and with only the start of `text`; `?q=` finds words in them. Or start one, with an optional `title` and `text` (`NOTE_FULL`) |
| GET, PATCH, DELETE | `/notes/{id}` | One note with its `transcript`; change `title`, `text`, or `action_items`; or delete it with its recording. A title the person wrote, and what they checked off, stay when it's summarized again |
| POST, DELETE | `/notes/{id}/recording` | Give the note its recording, `{"artifact_id"}` of an audio file added with `POST /artifacts` and no `conversation_id` (`NOTE_NOT_AUDIO`, `NOTE_RECORDED`), or delete the recording and keep the words. It is kept past the week other files outside chats have |
| POST | `/notes/{id}/summarize` | Summarize, again or after an error: it goes on with what's left to do (`NOTE_EMPTY`, `NOTE_BUSY`) |
| POST | `/notes/{id}/chat` | Start a chat that begins with the note, and answer it |

A note's `status` goes from `waiting` to `transcribing`, with `progress` from 0 to 1, and `summarizing`, then empty, or `failed` with an `error`. One note is worked on at a time, a recording ten minutes at a time, behind chats that are answering, and it goes on after a restart. A `note.changed` event has `note_id`.

A project shared with the caller has `access` and `owner_name`, and a shared one lists its `members`. Only its maker changes it (`403 PROJECT_OWNER_ONLY`), its `folder` isn't told to anyone else, and one shared to `view` starts no chats (`403 PROJECT_VIEW_ONLY`). A chat stays its own person's: nobody else in the project can add to it, change it, or delete it. Each person's memory of the project is their own.

Visitors and up use their own projects (contract 1.87, #1136); another person's reads as `404 PROJECT_NOT_FOUND` unless it's shared with them. A phone's key lists them (`GET /projects`, `GET /projects/{id}`) and starts chats in them; a portal's guests have none.

### Swarms

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/swarms` | The caller's swarms, newest first, `?project_id=` for one project's; or start one: `prompt`, and optionally `mode` (`split` or `race`), `conversation_id` (the caller's chat to run it in; empty starts one), `project_id` (for a chat not yet in a project), and `budget` (`agents`, `tokens`, `minutes`, and a race's `models`, as `orchestration.swarm`). Answers `202` with the swarm at once; its `agents` fill in when the coordinator has planned them |
| GET, DELETE | `/swarms/{id}` | One swarm, with its `agents` (`agent`, `conversation_id`, `role`, `part`, `model_id`, `node_id`, `status`, `summary`, `tokens`, `seconds`, and in a task `paths`, `branch`, and a race's `checks`), `status`, `winner` (a race's), `note`, totals, `waiting`, each `tool.requested` its agents are still waiting on, and in a task `folder`, `branch`, `checks`, `conflicts` (`agent`, `branch`, `files`), and `applied` ([Tasks in a folder](#tasks-in-a-folder)); or delete a finished one's record and the branches it kept (`409 SWARM_RUNNING` while it runs). Its chats stay, as ordinary chats in its project |
| POST | `/swarms/{id}/stop` | Stop every agent and the coordinator's turn: `{"stopped": true}` when anything was running. To stop one agent, stop its chat with `POST /chat/stop`; the others go on |

Editor agents reach a swarm through the raw formats as `swarm:<profile>` ([Swarms from editor agents](#swarms-from-editor-agents-1135)), and other apps through MCP's `run_swarm`.

Members and up start swarms (contract 1.88, #1135); a Visitor gets `403 ROLE_REQUIRED`, and a portal's guest `403 PORTAL_MEMBERS`. Another person's swarm reads as `404 SWARM_NOT_FOUND`. A phone's key lists and reads swarms, starts one, and stops one; deleting one is on the computer.

### Training

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/training/backends` | Trainers, and whether this computer can use each, with the reason |
| GET | `/training/base-models` | Trainable base models ranked for a job. `?goal=` |
| POST | `/training/classify` | Recommend Training, Knowledge, or Both for material, before it is added |
| GET, POST | `/training/ais` | Specialized AIs, or create one |
| GET, PATCH, DELETE | `/training/ais/{id}` | Read, change, or delete a specialized AI and its adapters and exports |
| POST | `/training/ais/{id}/materials` | Add material. `DELETE /training/ais/{id}/materials/{mid}` removes it. |
| POST | `/training/ais/{id}/conversations` | Add saved chats as material |
| GET, POST | `/training/ais/{id}/examples` | Examples with their flags, or add one. `PATCH`/`DELETE /training/ais/{id}/examples/{eid}` |
| GET | `/training/ais/{id}/plan` | What trains, what stays connected, and the training fit per computer |
| POST | `/training/ais/{id}/train` | Start a training job; an optional `{"node_id": "..."}` picks the computer |
| GET | `/training/jobs` | Training jobs. `progress.paused` is set while a run waits for another program to be done with the graphics card (#1705). `GET /training/jobs/{id}` returns one; `POST /training/jobs/{id}/cancel` cancels it. |
| PUT | `/training/ais/{id}/test-prompts` | Replace the test set |
| POST | `/training/ais/{id}/revisions/{n}/evaluate` | Compare base and specialized answers |
| POST | `/training/ais/{id}/revisions/{n}/deploy` | Deploy an evaluated revision. `POST /training/ais/{id}/undeploy` |
| GET, POST, DELETE | `/training/ais/{id}/revisions/{n}/export` | Merge a revision into one standalone GGUF, see its status, or delete the file. `GET /training/ais/{id}/revisions/{n}/export/file` downloads it. |
| GET | `/training/deployed` | Deployed specialized AIs as models |
| POST | `/training/example` | Set up the example AI from the sample material, or return it. `GET /training/samples` returns the sample files. |

### Automations and notifications

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/automations` | Scheduled prompts, or create one. Left out on create: `profile_id` is General Assistant (else the first profile), `model_id` is `auto`, and `schedule.time_zone` is this computer's; a profile that doesn't exist answers `400` (#762) |
| POST | `/automations/preview` | Run an automation once without saving it |
| GET, PATCH, DELETE | `/automations/{id}` | An automation with its history, change it, or delete it |
| POST | `/automations/{id}/run`, `/pause`, `/resume` | Run now, pause, or resume |
| GET | `/automations/{id}/runs` | Older runs, a page at a time (`before`, `limit`) |
| DELETE | `/automations/{id}/runs` | Clear its history: every finished run, and with `files=true` its camera pictures; returns `{runs, files}` (#1335, contract 1.118) |
| DELETE | `/automations/{id}/runs/{run_id}` | Delete one finished run; one still working answers `409 AUTOMATION_RUN_IN_PROGRESS` (#1335, contract 1.118) |
| POST | `/automations/{id}/runs/{run_id}/chat` | Open a run's result in a chat to reply to; returns `conversation_id` |
| GET, DELETE | `/private` | Whether your private items are locked, or delete them all with their key (#453, contract 1.188). Private items are encrypted, and only their own person reads them, whatever anyone's role. A key made in API Access can't reach them (`KEY_NOT_PRIVATE`) |
| PUT, DELETE | `/private/passphrase` | Lock your private items with a passphrase (`{"passphrase": "…"}`), which answers with a recovery code once, or keep them without one |
| POST | `/private/unlock`, `/private/lock` | Unlock with the passphrase or recovery code, or lock now. Items lock by themselves after 15 minutes without use, and when Toskar restarts |
| GET, POST | `/private/items` | Your private items, or keep a new one (`{"kind": "checklist", "title": "Packing", "entries": [{"text": "tent", "done": false}], "tags": ["travel"]}`; `kind` is `note`, `checklist`, or `table`; up to 10 `tags`, contract 1.203; a table has `rows`, such as `[["Date", "Work"], ["Mar 4", "Oil change"]]`, the first naming the columns, up to 200 of 12 cells, contract 1.204). `423 PRIVATE_LOCKED` while they're locked |
| GET, PUT, DELETE | `/private/items/{id}` | Read, replace, or delete one. Replacing without `tags`, or a table without `rows`, keeps the ones it has |
| POST | `/private/items/delete` | Delete several (`{"ids": ["…"]}`) |
| GET | `/dashboard?range=today\|7d\|30d\|90d` | What Toskar did over a range of days: requests by where they came from, how many stayed on your computers, speeds, models, apps, and automations. Counts only, never what was asked. Admins only (#344, contract 1.187) |
| GET, PUT | `/animal-alerts` | The cameras that can tell about animals, or turn one's alert on or off (`{"connector": "reolink", "device": "camera@4", "enabled": true, "animals": ["bear"]}`). Admins only (#1508, contract 1.165) |
| GET | `/cameras/motion` | The connected cameras that turn: which way, the positions saved in them, and whether they follow what they see. Admins only (#1476, contract 1.166) |
| POST | `/cameras/move` | Turns one: `{"device": "camera@4", "step": "left"}`, or `position`, `save`, `forget` or `follow` in place of `step`. Admins only (#1476, contract 1.166) |
| GET | `/cameras/picture?device=camera@4` | What a Reolink camera sees now, as a JPEG that isn't kept. Admins only (#1476, contract 1.166) |
| POST | `/automations/parse` | Read a request such as "every morning at 8, tell me if the price is below $500" into an automation to review |
| GET | `/notifications` | The notification center: `{"notifications": [...], "unread": n}`. `?unread=1` lists unread ones; `?category=` lists one category. Each person sees their own: automation results and approval requests are their person's alone, and Admins and the Owner also see notices about the install (models, training, health, system). Desktop notices, email, ntfy, and webhooks carry the install's notices and the Owner's own, never another person's (#206). Another person's own go only to their own phones, through a Toskar app destination, right away rather than in a digest; their `notify_task_finish` (`PATCH /me/preferences`) turns their automations' pushes off (#1391). |
| GET | `/notifications/{id}` | One notification with each channel's delivery. `url` is the web page it's about, when there is one: an automation's is the page its trigger watches, or else the first page its run opened, such as a product page (#460, contract 1.47) |
| GET, POST | `/notifications/destinations` | Email, webhook, ntfy, and `app` destinations (the Toskar app on the person's paired devices, with `app.content` `title`, `full`, or `private`; contract 1.37, [push](push.md)); creating a webhook returns its signing `secret` once |
| GET, PATCH, DELETE | `/notifications/destinations/{id}` | Read, change, or remove a destination. A blank `password` keeps the stored one |
| POST | `/notifications/destinations/{id}/test` | Send a test notification now: `{"ok": true}`, or `ok` false with `error` and `permanent` |
| POST | `/notifications/destinations/{id}/rotate-secret` | A new webhook signing secret; the old one stops working |
| GET, PUT | `/notifications/quiet-hours` | Quiet hours: `enabled`, `start`, `end` (HH:MM), `time_zone`, `allow` (`errors` or `nothing`) |
| POST | `/notifications/read` | Mark notifications read: `{"ids": [...]}`; no ids marks all |
| POST | `/notifications/{id}/dismiss` | Dismiss one |

### Privacy

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/egress` | What left this computer, newest first. `?conversation_id=` narrows to one chat. |
| GET, PUT | `/privacy` | `{"retention_days": n, "last_30_days": {...}}`; PUT sets `retention_days` |
| PUT | `/privacy/nothing-leaves` | `{"on": true, "allowed": ["nas.local"]}`: connect to no other computer but the allowed ones. Refused requests answer `403 NOTHING_LEAVES`. `GET /privacy` returns it as `nothing_leaves` |
| GET, PUT | `/access-record` | Who signed in, opened, changed, or deleted what, newest first: `?action=`, `?person_id=`, `?limit=`, `?before=`, or `?format=csv` for all of it as a file. `PUT` takes `{"on": true, "keep_days": 2190}`. Admins only |
| POST | `/privacy/delete-runs` | Remove run records now, and return how many |

### Computers

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/nodes` | This computer and the others Toskar knows |
| POST | `/nodes/refresh` | Look for computers again |
| POST | `/nodes/pair` | Ask a discovered computer to pair |
| GET | `/nodes/pairing/pending` | Pairing requests waiting for approval on this computer |
| POST | `/nodes/{id}/pair/approve` | Approve a pairing request |
| POST | `/nodes/pair/claim` | Pair with a code shown on the other computer: `node_id` and `code` |
| POST | `/nodes/pairing/offer` | Receive a pairing offer from another computer |
| GET | `/nodes/pairing/outbound/{code}` | The status of a pairing this computer started |
| POST | `/nodes/{id}/revoke` | Remove a paired computer |
| PATCH | `/nodes/{id}` | `wake_when_needed`: wake this paired computer over the network when it sleeps and only it has the model a chat needs (#1362, contract 1.164). Off by default. `GET /nodes` has it in `wake`: `enabled`, `known` (Toskar has learned how to wake it), `ready` (`on` or `off` when its system says whether its network card is set for it), and `wired` |
| POST | `/nodes/{id}/wake` | Wake a sleeping paired computer now. Answers `202` at once; `GET /nodes` shows it online when it's awake. Admins may wake any, others one with `wake_when_needed`. `409 WAKE_UNKNOWN` before Toskar has learned how |
| POST, GET | `/join-tokens` | Make a one-time join token and the command to use it (`{"ttl_minutes": 15}`), or list recent ones |
| DELETE | `/join-tokens/{id}` | Revoke an unused join token |
| GET | `/network` | This computer's network, Bifrost address, fingerprint, and paired computers |
| POST | `/network/join` | Join the network of the computer that made a token: `server`, `token`, `fingerprint` ([Clustering](clustering.md#joining-with-one-command)) |
| POST | `/network/leave` | Leave the network and forget paired computers |

### API keys and benchmarks

| Method | Path | Purpose |
| --- | --- | --- |
| GET, POST | `/api-keys` | List key metadata, or create a key (the secret is returned once), with its `permissions` from the start or `"preset": "ci"` |
| DELETE | `/api-keys/{id}` | Revoke a key |
| POST | `/api-keys/{id}/rotate` | Replace a key's secret; its permissions are kept |
| PUT | `/api-keys/{id}/permissions` | Set what requests with the key may use |
| POST, GET, DELETE | `/devices/pairing` | Show a code a phone connects with, see whether one has, or stop ([Connecting a phone](#connecting-a-phone)) |
| POST | `/devices/pair` | A phone exchanges the code for its own key; no key needed, local network only |
| GET, POST | `/benchmarks` | Benchmark runs, or start one. `sweep` also measures several requests at once ([Benchmarks with several requests at once](#benchmarks-with-several-requests-at-once)), `session` one long chat ([Benchmarks of a long chat](#benchmarks-of-a-long-chat)), `guessing` each model with guessing ahead on and off ([Benchmarks of guessing ahead](#benchmarks-of-guessing-ahead)), `offload` each model partly on the graphics card ([Benchmarks of a split model](#benchmarks-of-a-split-model)), `extras` what tools and a picture add to a question ([Benchmarks with tools and pictures](#benchmarks-with-tools-and-pictures)), `answers` how many questions each model gets right ([Benchmarks of right answers](#benchmarks-of-right-answers)), and `together` paired computers sharing the questions ([Benchmarks of several computers](#benchmarks-of-several-computers)) |
| GET | `/benchmarks/workloads` | The workloads a benchmark can run, including `quick`: one short prompt, to check that a model loads and answers, and how fast (#467), and `long_prompt`: a long document, new each run, to measure reading it and the wait before the answer (#1037) |
| GET | `/benchmarks/{id}` | One benchmark. `POST /benchmarks/{id}/cancel` stops it. |

#### Benchmarks of several computers

`POST /benchmarks` with `"together": true` shows what several computers with the same model are worth, for work that is many separate questions (contract 1.185, #1337). This computer and up to five paired ones that are on, have the model, and have room for it each answer twice `runs` questions of about 500 tokens alone, one at a time. Then they share as many for each of them: a computer takes the next question when it's done with one. The model is never split across computers. A paired computer runs the model with its own settings, and counts the questions as a paired computer's chats. One that is training a model or stepping aside is left out. An empty `workload_ids` runs no workloads.

The job's `together` has one entry per model and computer, then one for all of them: `computers` with the `answers` each gave, the `answers` in all, the `seconds` they took, and `tok_per_sec`, all their tokens over that time with the questions' reading included, so it's lower than a chat's writing speed. Without another computer to use, a model has a single entry with the reason `no_others`. A computer that can't answer has an entry with the reason `failed`, and the others go on without it.

#### Benchmarks with tools and pictures

`POST /benchmarks` with `"extras": true` shows how much longer the first word takes when a question comes with more to read (contract 1.183, #1337). Each run is a chat of two messages that shares nothing with an earlier one: a question on its own, a question with the tools of the General profile as a chat gives them to the model, and a question with a picture of 1024 by 768 that Toskar draws. No tool runs. An empty `workload_ids` runs no workloads.

The job's `extras` have one entry per model and kind (`with`: `plain`, `tools`, or `picture`): `prompt_tokens` read before the first answer, `wait_ms` for its first word, `next_wait_ms` for the chat's next message, when the model remembers what it read, and `tok_per_sec`. A kind the model can't do has the reason `no_tools` or `no_pictures`, and tools that don't fit its window the reason `window`.

#### Benchmarks of right answers

`POST /benchmarks` with `"answers": true` counts how many questions with one right answer each model gets right (contract 1.219, #1819). They are the [quality set's reasoning questions](../tests/quality/reasoning.json): math, logic, putting facts together, and trick questions, in English. Each is asked once, on its own, without tools and without thinking first where the model can do that. An empty `workload_ids` runs no workloads.

The job's `answers` have one entry per model: `right` of `of`, the same for each of its `kinds`, and the ones it got `wrong`, each with the `question`, the model's final `answer`, and the `solution`. The entry comes once every question is answered. A model that couldn't start or stopped partway has the reason `load` or `failed` and no count. A question or two between two models means little: the set is small, and it doesn't measure tools, writing, or other languages. [Quality](quality.md) has the whole set and its published results.

#### Benchmarks of a split model

`POST /benchmarks` with `"offload": true` shows what it costs to run part of a model on the processor (contract 1.182, #1337). Each model starts five times: with as many layers on the graphics card as fit, with three quarters, half, and a quarter of those, and with none. Each start reads `runs` prompts of about 1,000 tokens and writes answers of up to 128, without guessing ahead. An empty `workload_ids` runs no workloads.

The job's `offloads` have one entry per model and start, most layers first: `layers` of `layers_total`, `gpu_memory_bytes` when the runtime says, `tok_per_sec`, `prompt_tok_per_sec`, and `wait_ms`. A model that doesn't run on a graphics card here, or that MLX runs, has a single entry with the reason `no_card`. A mixture-of-experts model bigger than the card has its experts in system memory at the first start, so a later one, which moves whole layers, may not fit: it has the reason `load`. A chat of the person's goes first, and the start it interrupted is measured again.

#### Benchmarks of guessing ahead

`POST /benchmarks` with `"guessing": true` starts each model twice, once guessing ahead (speculative decoding) and once not, whatever is chosen for it on the Models page, and writes the same answers both ways (contract 1.181, #1337). There are three tasks: `new_text`, where little can be guessed, `edit_text`, a pasted letter to correct, and `edit_code`, pasted code to change. `runs` is how many answers each task has, up to 3, each from a text of its own, so that the model can't guess from its earlier answer. Answers have up to 384 tokens, without thinking and at temperature 0. An empty `workload_ids` runs no workloads.

The job's `guesses` have one entry per model, task, and way: `guessing` (on or off), `with` (what it guessed with: `draft`, `mtp`, or `chat`), `tok_per_sec`, and with guessing on, `draft_tokens` and `draft_accepted`. A model that doesn't guess ahead on this computer, such as one that sees pictures or one that MLX runs, has a single entry with the reason `no_guessing`. A chat of the person's goes first, and the way it interrupted is measured again.

#### Benchmarks of a long chat

`POST /benchmarks` with `"session": {"turns": 24}` has one conversation with each model and measures every message (contract 1.180, #1337): whether it keeps its speed as the chat grows, and whether the wait stays short because it remembers what it read. `turns` is 4 to 100. Each message adds eight lines of a log and a question, and the answer, up to 128 tokens, stays in the chat without its thinking. The chat gets its own window, long enough for all of it or the model's longest. A chat that would pass the window ends there, with fewer `turns` in the job. With a session, an empty `workload_ids` runs no workloads, and `runs` doesn't apply.

The job's `turns` have, for each message, `prompt_tokens` (the whole chat so far), `cached_tokens` (how many of those the model remembered, when the runtime says), `tok_per_sec`, and `wait_ms`. A message without speeds has a `reason`, as a point does, and the chat ends at one that failed. A chat of the person's goes first, and the long chat then starts again from its first message.

#### Benchmarks with several requests at once

`POST /benchmarks` with `"sweep": {"concurrency": [1, 2, 4, 8], "prompt_tokens": [512, 4096, 16384]}` measures each model with every number of requests at once and every prompt length (contract 1.167, #837). Both lists may be empty for those defaults; a list has at most 6 entries, up to 32 requests and 131072 tokens. With a sweep, an empty `workload_ids` runs no workloads. `runs` is how many rounds each combination gets.

A chat or automation that starts during a sweep goes first (#1707). The round under way is dropped, the job's `progress.phase` is `waiting`, and once the chat has been over for a moment the sweep starts the model again and measures what's left. The points it already has stay.

The job's `points` have a result for each combination: `tok_per_sec` is what all requests together were written at, `user_tok_per_sec` what each one was, `prompt_tok_per_sec` what the prompts together were read at, and `wait_ms` the usual wait for the first word. Only the time when as many requests as the model takes at once (`slots`, at most 4) are being written counts, so a round's start and end don't make it look slower. More requests than that wait their turn. A point without speeds has a `reason`: `window`, `load`, `failed`, or `short`. For each prompt length the model starts again with a window just long enough, and it stops afterwards, so the next chat loads it as usual.

Where the graphics cards say what they draw (NVIDIA's with `nvidia-smi`, and AMD's on Linux), a point also has `card_watts`, their average draw during its rounds, and `card_joules_per_token`, the energy they took for each token written, with the prompts' reading and the idle draw included (contract 1.184, #1337). The processor and the rest of the computer aren't counted. A point has neither when a round was too short for a reading, or a request failed.

Samples, summaries, and a sweep's points have `memory_bytes`, all the memory the model took on the graphics card and beside it, as its runtime reported when it loaded (contract 1.197, #964). A runtime that doesn't say, such as MLX, leaves it out. A shared benchmark sends it as `memory_mb`.

`fingerprints` has the setup behind each point and sample by id: the model file's checksum and quantization, the runtime and its version, Toskar's version (which chooses the runtime's flags), the graphics card and layers on it, the window, slots, and hardware. Compare results only when their `fingerprint` is the same.

## Chat turns

### Access from anywhere

The listener for paired devices away from home (#456; design in [remote-access.md](remote-access.md)). It's off until an Admin turns it on with `PATCH /settings` `{"remote_access_enabled": true}`; `remote_access_port` sets its port (1024 to 65535, not the API's or the computers'; 0 is 7333), and `remote_access_address` is where a port forwarded by hand is reached from outside (a host name or IP, with a port when it differs). It listens on every address, over HTTPS only, with the API's certificate, so a phone's pin holds. It serves only the routes a phone's key reaches: any other key gets `403 REMOTE_DEVICES_ONLY`, a request with no key or a wrong one gets `401`, and after twenty wrong keys from an address in ten minutes that address gets `429 REMOTE_THROTTLED` for wrong or missing keys, while a paired device's key from the same address still gets in (#1261). Nothing there is ever this computer's or the local network's: no sign-in, no pairing, no pages. Turning it off closes it and its connections at once. While it's on and no forwarded address is set, Toskar asks the router to open the port (PCP, then NAT-PMP, then UPnP-IGD), renews the mapping before it lapses, and removes it when access from anywhere is turned off or Toskar quits; `remote_access_port_mapping: false` stops that. `GET /remote-access` (Admins) answers `enabled`, `port`, `address`, `listening` (the address it listens on) or `error`, `port_mapping`, `mapped` (the router's outside address and port) with `mapped_by` (`pcp`, `nat-pmp`, or `upnp`), `map_error`, `others` (other Toskars running on this computer, each `{name, pid, api_port, data_dir, version, remote}`, from the shared folder `/tmp/toskar-instances`, or `ProgramData\Toskar\instances` on Windows, where each daemon announces itself while it runs; #602), `map_reason` (why the router's port doesn't reach the internet, #602: `off`, `no_gateway`, `no_answer` when no router answered PCP, NAT-PMP, or UPnP, `refused`, `port_taken` when the outside port is forwarded to another device, `no_public_address` when the router has no internet address of its own (carrier-grade NAT or another router in front, #617), or, though a port was opened, `double_nat` or `carrier_nat`; missing when it does or while still asking), `ipv6` (this computer's global IPv6 addresses), and `reachable`: `direct` (a router port at a public address), `ipv6`, `manual` (a forwarded address), or `none` with `reason` (`off`, `not_listening`, `carrier_nat` when the router's own outside address isn't public, or `no_port`). **The outside check** (#546, contract 1.28) is the relay reaching this computer from the internet, the way a paired device away from home does, instead of trusting what the router said: through the computer's tunnel, and each direct way in, with TLS to the computer's certificate and `GET /health`. It runs every 30 minutes, after the relay connects or the ways in change, and on `POST /remote-access/check` (Admins; answers what `GET /remote-access` does, or `409 REMOTE_ACCESS_OFF`). An Admin's paired phone or tablet may read `GET /remote-access` and run the check too, with its device key, for the summary in the app's Settings (#546); a Member's device gets `403 ROLE_REQUIRED`. `GET /remote-access` then also answers `check`: `at`, `relay` and `direct` (each `{address, ok, reason, ms}`, with `reason` one of `no_tunnel`, `not_public`, `unresolved`, `refused`, `timeout`, `unreachable`, `tls`, `wrong_computer`, `http`; from relay 0.3.4, `http` carries `status` and `wrong_computer` carries `answered`, another Toskar's certificate name such as `Toskar on linix-rig`; #602), `tried`, and `error` when the last attempt didn't reach the relay (`CHECK_UNSUPPORTED` for a relay from before the check, `CHECK_TOO_SOON`, `NO_TOKEN`, `RELAY_UNREACHABLE`); the last result stays until a newer one. **The route secret** finds the computer away from home without the rendezvous learning its addresses: pairing (`POST /devices/pair`) now also answers `route_secret` (32 bytes, base64url, made once however many requests start together; #602), `route_id` (derived from it), and `relay` (the relay this computer uses: Toskar's `relay.toskar.ai:4443`, or an organization's own), and a device paired before gets them with `GET /remote-access/route`, on the home network only and never through the remote listener (`403 ROUTE_NOT_LOCAL`). Both also answer `token`, a device token for Toskar's relay, when the relay has given one (contract 1.27), so every paired device, not only the one that subscribed, can look the computer up away from home; it's never the computer's own token, which could open its tunnel, so it's empty until the relay makes one (#1258). A computer on an organization's relay doesn't send it. `GET /remote-access/device-token` answers `{token}`, that device token alone, from anywhere, the remote listener too, so a device away from home picks up the newer one after the computer renews (yeixio/toskar-apps#451, contract 1.99). The route ID is HKDF-SHA256 of the secret with info `toskar route id`, 20 bytes as lowercase base32; the record key is HKDF with `toskar route key`, 32 bytes. The address record (`internal/rendezvous`) is JSON `{payload, cert, alg, sig}`, where `payload` is `{v: 1, route, at, addresses}` signed with the API certificate's key (`ecdsa-sha256`, `rsa-pkcs1-sha256`, or `ed25519`), sealed with AES-256-GCM under the record key, the route ID as additional data and a 12-byte nonce in front. A device opens it, checks that the SHA-256 of `cert` is its pin and that the signature holds, and drops records older than it allows. Settings errors: `REMOTE_PORT_INVALID`, `REMOTE_ADDRESS_INVALID`, and `REMOTE_LISTEN_FAILED` (with `port`) when the port can't be had, in which case the setting stays as it was.

**The relay.** While access from anywhere is on, the computer also uses a relay (toskar-relay; its protocol is in that repository's `docs/protocol.md`): Toskar's, or an organization's own, set with `remote_access_relay` (a host name, with a port when it isn't 443; empty is Toskar's, or `TOSKAR_RELAY_URL`). With a token, it registers the sealed address record every 5 minutes (the direct ways in, best first, then the relay's `<route>.<relay>:<port>`) and keeps a tunnel open; each device the relay passes along reaches the remote listener as a direct one does, with its own address for the wrong-key limit. A token comes from enrolling: `remote_access_relay_secret` is the relay's enrollment secret, kept in the secret store (`secrets/relay-enroll-secret`), never shown (settings answer `remote_access_relay_enrolled`), and traded for a 30-day token that's renewed a week before it runs out; changing the relay or the secret drops the old token. Without a token, there's no registration and no tunnel (`state: no_token`). A token for Toskar's relay that has run out, with nothing to renew it, such as a lapsed subscription's, isn't sent either: the state is `ended`, the subscription says `ended` with `expires` the day it ran out, and a new token from the app or a subscription takes over within a minute, without a restart (#692). `GET /remote-access` adds `relay` (`name`, `state`, `error`, and `route`, the first 8 characters of the route ID as the relay's dashboard lists it; #602), and `reachable` is `relay` when the tunnel is up and nothing direct reaches the computer. **A subscription's token:** with Toskar's relay, the token comes from the app, which exchanges a store receipt for one for this computer's route and hands it over with `PUT /remote-access/relay-token` `{"token": "rt1.…", "enable": true}`. A paired device may send it, from home or through the remote listener; the token must be for this computer's route, not expired, and taken by the relay, which the computer asks first (`RELAY_TOKEN_INVALID`, or `RELAY_UNREACHABLE` when the relay can't be asked), and it's refused while an organization's relay is set (`RELAY_TOKEN_NOT_NEEDED`). One that ends before the token in use doesn't replace it while that one still works at the relay (`RELAY_TOKEN_SHORTER`; #1258), so a device can't knock the computer off the relay with an older token. `enable` also turns access from anywhere on and needs an Admin (`403 ROLE_REQUIRED`); without it, the token waits until an Admin turns it on. The answer is `{"state"}`, the relay client's state or `off`. Errors: `RELAY_INVALID`, `RELAY_SECRET_INVALID`.

**Subscribing here** (#639, contract 1.38): a computer on Toskar's relay can be subscribed from Settings, with Stripe, without a phone. `POST /remote-access/subscription/checkout` `{"plan": "monthly"}` (or `yearly`; Admins) asks yeix.io, which bills for Toskar, for a Stripe checkout for this computer's route, and answers `{"url"}` to open. The Checkout Session's ID is kept in the secret store (`secrets/relay-stripe-checkout`), and Toskar asks the relay for a token with it every 5 seconds for half an hour, then every minute until the checkout expires. Once it's paid, the ID becomes the subscription's (`secrets/relay-stripe-session`), the token is kept as `PUT /remote-access/relay-token` would keep it, and access from anywhere turns on. Toskar exchanges the session again a week before each token runs out, and a checkout that closes unpaid is forgotten. `POST /remote-access/subscription/manage` answers `{"url"}`, Stripe's billing page for changing the card, receipts, and cancelling. `DELETE /remote-access/subscription/checkout` closes a checkout opened here before it's paid, so Settings offers the plans again (`404 CHECKOUT_NONE` when none is open; #1257). A checkout isn't opened for a computer another device's subscription already covers (`409 SUBSCRIPTION_COVERED`). The open checkout's page is kept with it (`secrets/relay-stripe-checkout-page`), so it's still offered after a restart. When the relay says the subscription is tied to another route (`subscription.error` `SUBSCRIPTION_IN_USE`), `POST /remote-access/subscription/move` moves it here, showing the relay the token this computer kept (`403 MOVE_NEEDS_COMPUTER` when the relay needs the other computer, `429 MOVE_TOO_SOON`). `subscription.store` is `grant` for access the relay's operator granted, and `subscription.reason` says why one ended early: `revoked` (moved to another computer, or refunded) or `blocked` (#1256). `GET /remote-access` adds `subscription`: `state` (`none`, `pending`, `active`, or `ended`), `store` (`stripe` bought here, `app` bought in the Toskar app), `expires`, `open` (whether Toskar's relay takes new subscriptions; it's asked only when Settings shows this), `checkout` while pending, `error`, and `in_app_only` (contract 1.39). The Mac App Store's copy, which runs in the App Sandbox, doesn't sell or manage it with Stripe, since a digital subscription bought in an App Store app goes through in-app purchase: checkout and manage answer `409 SUBSCRIPTION_IN_APP_ONLY`, `in_app_only` is true, and the relay isn't asked about it. In Toskar Pro from the Mac App Store, Settings › Network access sells it with the App Store's in-app purchase instead (toskar-apps#245): the desktop app buys it, trades the signed transaction for a token at the relay as the phone does, and hands the token over with `PUT /remote-access/relay-token`. Opened anywhere else, such as in a browser, Settings › Network access points to the Toskar app on a phone or tablet. The Microsoft Store's copy isn't sandboxed and keeps the Stripe checkout, which Microsoft Store policy 10.8.1 allows a non-game app. A token bought there works the same in every copy. Errors: `SUBSCRIPTION_IN_APP_ONLY`, `SUBSCRIPTION_PLAN_INVALID`, `SUBSCRIPTION_OWN_RELAY`, `SUBSCRIPTION_ACTIVE`, `SUBSCRIPTION_NONE`, `RELAY_SOLD_OUT`, `BILLING_UNAVAILABLE`. `TOSKAR_BILLING_URL` replaces `https://yeix.io`, for a test.

### Retry and edit

Retrying an answer or editing a message adds a **version** of that point in the chat, rather than replacing it (#447). Each message has a `parent_id`, the message it follows. Messages with the same parent are versions of one point. `GET /conversations/{id}/messages` returns the chat as shown: at each point the version shown (the latest, unless another was chosen), with `versions` (`index` from 1, `count`, and the `ids` oldest first) where there's more than one. A client that ignores both fields sees the chat as a straight list. `POST /chat` takes one of:

- `retry_of`: an answer's ID. Its question is asked again from there; `message` can be left empty. The new answer is a version beside the old one.
- `edit_of`: a sent message's ID. `message` is sent in its place, as a version beside it, and answered.
- `parent_id`: any message's ID, to answer from that point.

The model is sent only the chat up to that point. When the answer a retry or an edit replaces had acted (wrote or made a file, ran a command, used Git), the new answer's `meta.notice` says that isn't undone. `PUT /conversations/{id}/messages/{mid}/shown` shows another version, and the conversation that followed it. Errors: `MESSAGE_NOT_FOUND`, and `INVALID_BRANCH` for more than one of the three or no `conversation_id`.

Assistant messages from `GET /conversations/{id}/messages` carry `meta`: the `sources` an answer drew on (`web`, `knowledge`, or `file`, with title, URL or source name, and a snippet) and plain-language `steps` describing what was done. The same `meta` is on the `chat.complete` event.

`POST /chat` takes `attachments`, a list of artifact ids. Chat reads documents, spreadsheets (`.csv`, `.tsv`, `.xlsx`), PDFs with a text layer, JSON, HTML, and code files, and shows pictures and videos to a model that can see. A scanned PDF attached to a chat is refused with a pointer to the Knowledge page, which reads scanned pages once with text recognition, instead of on every turn. An attached file reaches the model as data in the user turn, the whole file when it fits and otherwise the parts that best match the question, and files attached or produced earlier in the chat add the passages that match later questions. The user message's `meta.files` lists its attachments.

A file that belongs to no chat expires a week after it was made: one made by an automation run, by `/v1/chat/completions` or an MCP client (listed in `toskar.files`), or an upload never sent with a message. Its record has `expires_at`, and a daily sweep removes it, whatever the run record setting. Sending an upload with a message files it under the chat, where it stays until the chat is deleted.

Pictures (`.png`, `.jpg`, `.jpeg`, `.gif`, `.bmp`) are shown to a model that can see: a vision model, such as Gemma 3 4B or Qwen 2.5 VL 7B, installed with its projector, which the model's download includes.
- **Which model:** a message with pictures is answered by the chat's model when it can see them, and otherwise by the largest installed vision model that fits this computer's memory. A `chat.model_routed` event says so. The answer runs on this computer, in one reply without plan steps or a web look-up first.
- **Follow-ups:** a message without pictures of its own is shown the pictures attached to the message before it, so "and the one on the left?" works. After that, the chat goes back to its own model.
- **Videos** (`.mp4`, `.mov`, `.m4v`, `.webm`, `.mkv`): the model is shown 6 frames sampled evenly through the clip, with the time of each and the clip's length, and is told to call `speech.transcribe` for what's said when it has sound. Frames are read with PyAV in the speech environment, which is installed the first time if it isn't yet, so a copy without speech (the sandboxed App Store build without it) treats videos as unseen. A step reads "Watched walk.mp4". The last few videos' frames are kept in memory for follow-ups.
- **Limits:** up to 8 pictures a message, counting video frames, and 2 videos; each picture is estimated at 768 tokens of the window.
- **No vision model:** the model is told it can't see the picture, and `meta.notice` says to install a vision model on the Models page.

`/models/fit` holds a model on Apple silicon to the part of memory its graphics may use, about two thirds, and three quarters above 36 GB (#751, contract 1.46). A model that needs more than all of it is `heavy`, and more than 85% of it `tight`, with `short` `shared`, `need_bytes` (what it needs) and `have_bytes` (what the graphics may use), and a reason saying so. A model that sees pictures counts its projector and 1 GB for the image encoder. Recommendations are judged against the same share.

After an answer, when a model this computer runs well would answer that kind of request better and none installed would, the answer's `meta.setup` offers it (#707, contract 1.45): `ability` `model`, `reason` (`coding`, `data` for a small model on files or knowledge, `language` for one that writes it weakly, `reasoning` for math or logic at Thorough, `context` for a chat longer than the model reads at once), `option` (the model), `name`, `size_bytes`, `fit` (`excellent` or `good`), `label` (why, in the App language), and `request`. The app installs `option` and answers the question again with it as a new version. Only in chats, only for Admins and the Owner, once per reason in a chat, only for a model with room on disk, and not when the person turned `suggest_models` off (`PATCH /api/v1/me/preferences`, their own; `GET /api/v1/settings` returns it).

While a picture or clip is made on this computer, `tool.progress` says how far it has got (#706, contract 1.44): `tool_id`, `stage` (`loading` the model, `drawing`, or `finishing`), `step` and `steps` while drawing, and `seconds_left`, an estimate from the last step's time (0 until known, as during the first step, which includes warming up). One made on a paired computer has no progress yet; the app shows how long it has taken.

While a reasoning model thinks before answering, the chat publishes `chat.reasoning` with `state` `started`, then `done` with `ms` (#701, contract 1.43). The answer's `meta.reasoning` keeps how long it thought (`ms`) and what it thought (`text`, at most 20,000 characters), and its steps say "Thought for 12 s before answering". Models served by llama.cpp send it as `reasoning_content`; external servers that say `reasoning` work too.

The `files.create` tool, allowed by default in the built-in profiles, saves a file the user can download: a document, JSON, a spreadsheet (`.xlsx` is built from CSV text), or code. It writes only to Toskar's file store. When a message asks for a file and the profile allows `files.create` without asking, Toskar has the model write only the contents and saves the file itself, with a `chat.making_file` event. The answer's `meta.files` lists produced files: from `files.create`, and from every tool that makes one, such as a picture, a clip, audio read aloud, files code saved, or a page's screenshot.

Pictures and clips work the same way. A message that asks for an image ("draw a dog", "are you able to make a picture of a dog for me?"), a change to an attached image ("make it night"), or a short video doesn't depend on the model choosing the tool, because a small model often says it can't.
- **How it's made:** when the profile doesn't deny the tool, the model writes only what to make, in English, and Toskar calls `image.generate`, `image.edit`, or `video.generate`, with a `chat.making_media` event. The model then says in the person's language that it's attached. If the model writes nothing usable, the person's own words are used.
- **What doesn't count:** a question about the ability ("can you make images?"), a how-to, or a request to find, describe, or download pictures.
- **Before setup:** a request for a picture before image generation is set up, including one asked as a question, gets the setup offer with the request, so the card finishes it once the model is ready. File content is served as an attachment with a sandboxing `Content-Security-Policy`, so HTML never runs on the API's origin.
- **Computers that can't really run it:**
  - **Too little memory:** a computer with less memory than a model's files plus 2 GB isn't offered that model, can't set it up, and isn't asked to run it. The setup and the tool say how much it needs and how much the computer has, and that a paired computer with more memory can make it. The setup status's models carry `too_little_memory`.
  - **Tight memory:** one below the memory the model is comfortable with (`memory_bytes`) is allowed, with a warning that it may be slow or fail (`tight_memory`).
  - **No GPU:** the setup status says `accelerated`, from the installed build (`build`: `metal`, `vulkan`, or `cpu`), or the one setup would install. `gpu_build` is the GPU build this computer can use, if any: Metal on a Mac, and Vulkan on Linux and Windows with a GPU that has a Vulkan driver. On the CPU build, a picture takes minutes and a clip can take most of an hour.
  - **Switching builds:** `POST /images/setup/build` (or `/video/setup/build`) with `{"build": "gpu"}` or `{"build": "cpu"}` switches, installing the build when needed; images and video share it. A Vulkan build that can't start on the GPU falls back to the CPU build by itself, and stays there. See [GPU acceleration](gpu.md).
  - **Saying so:** a setup offer carries `slow` and `tight_memory`, the offer's reply says so, and `chat.making_media` carries `slow` so the app says it takes a while.

When a model under 4B parameters answers from attached files or connected knowledge, `meta.notice` says it can mix up numbers and details and suggests a larger model. Auto treats a question about the user's files or knowledge as one that needs a careful answer, so it prefers a larger model that fits.

### Auto and specialized AIs

A chat whose `model_id` is `auto` gets an installed model chosen for each message. The message is classified as a quick question, current information, coding, a detailed question, or a task on this computer. Auto then picks the largest suitable model that fits this computer's memory, keeps a quick question on a model that is already loaded, requires tool calling for current information and tasks, and skips a model that failed in the last 10 minutes. The `chat.model_routed` event carries `model_id`, `model_name`, and a plain-language `reason`, and the reason is the first of the answer's `steps`.

The answer's language is one of Auto's inputs (multilingual spec §15–16). It is the language the answer is written in (see Answer language), and at each of Auto's steps a model whose `languages` rate it higher comes before a larger one: excellent, then good, then fair or unrated, then a model whose levels leave the language out or call it limited. A model without language levels is never left out. A loaded model keeps a quick question only when nothing that fits writes the language better. When the model Auto picks is weak in the language and nothing installed that fits does better, the answer is still written in the language and its `notice` says so, in the App language.

Community ratings and load are Auto's other inputs (spec §13):
- **Ratings:** with community ratings on, a model whose signal (see Community ratings) is at least 0.5 better comes before a larger one; closer than that, size decides. Language still comes first, and ratings never make a model that doesn't fit, or can't use tools when the request needs them, the choice. Only the summary already kept is read. When ratings changed the pick, the reason says so, such as "…, rated higher on computers like yours".
- **Load:** a model already answering something on this computer gives way to a loaded, idle model that writes the language as well, is at least half its size, and isn't rated clearly worse ("…, since Qwen 2.5 14B was busy"). A quick question takes an idle loaded model before a busy one.
- **Brief questions (#498):** someone waiting in a chat gets a short question that needs current information or this computer (120 characters or fewer, such as "weather in Juneau tomorrow?") answered by a suitable model that is already loaded, as a quick question is. Every question from the watch (`client` `watch`) is treated the same way. When that skips loading a better model, the reason says so ("…, since it was already loaded and Qwen 2.5 14B wasn't"). Thorough effort keeps the usual choice, and automations never count as brief.
- **Busy computers:** placement counts the turns this computer has streaming on each computer, and an idle computer with the model comes before a busy one. Work other computers send to a paired computer isn't counted.

Before choosing a model, Auto checks the deployed specialized AIs. A chat goes to one when the message names it, or when at least two of the message's words, and at least 40% of them, are words the AI was trained on. Those words come from its name, its goal, and words that recur in its training questions. Requests that need current information, a task on this computer, or code never go to a specialized AI, because it answers without tools. An AI whose adapter file is missing on this computer, or whose base model is not installed, is skipped. Asking for it by id then fails with an explanation. When Auto routes to a specialized AI, `chat.model_routed` carries its `sai:` id and name.

A model can have a `support_role`: `embedding`, `reranker`, or `classifier`. These models serve Toskar instead of chatting. The role comes from the catalog, or, for models installed by URL or from Hugging Face, from the model's name, purpose, or tags. Auto, fallback, and the default model never pick one. A chat that asks for one by id fails with an explanation.

A catalog model's `languages` say how well it writes each language it has a level for (multilingual spec §13–14, §31), best first: `language` (a BCP 47 tag), `level` (`limited`, `fair`, `good`, or `excellent`), `confidence` (`low`, `medium`, or `high`), and `sources` (`model_card`, `maintainer`, `benchmark`, `provider`, `community`, or `local_evaluation`). Levels are coarse on purpose. A language a model has no level for is unknown and left out. The levels in the catalog come from what each model card says it supports, judged by size for languages it lists but doesn't lead with; models installed by URL or from Hugging Face have none yet.

If the model fails before it shows or changes anything, the turn runs once more: on the same model on another computer when one has it, else on another installed quantization of the same model (smaller when it ran out of memory, otherwise the largest that fits), else on another installed model. After running out of memory, a larger version of the same model is never the fallback. Quantizations are matched by the model's Hugging Face repository. `chat.model_routed` then has `fallback: true`. The answer's steps say what happened, and `meta.notice` warns when the model that answered is noticeably smaller. A model whose `llama-server` exits while loading fails at once instead of after the 120-second readiness timeout.

### Effort, plans, checks, and Stop

**Quality results (#593, contract 1.80, `performance` 1.81, `runs` 1.82, where it ran 1.89, its memory 1.90, longer windows 1.91).** `GET /api/v1/models/results` returns what Toskar's test runs measured, per model, computer, and date, from the public dataset. There's no ranking, and scores are comparable within one `method_version`. A row's `performance` also says where it ran, when the run recorded it: `llama_cpp`, the release, such as b12361; `speculation`, on when a draft guessed ahead, with `draft_accepted`, the share of its guesses kept; `devices`, every GPU; and `system_memory_bytes`, the memory its process held after the runs (#1066). On a Mac, whose graphics share the computer's memory, it includes what `gpu_memory_bytes` counts, so the two aren't added. When a run measured longer windows, `contexts` has a row for each: the window in tokens, with the model's window set to it and a prompt filling about three quarters of it, its reading and writing speed, first token, and memory; or `runs` `no` with `why` `window` past the model's own window, or `out_of_memory`. Without the dataset, `live` is false and `results` is empty.

**The model store (#593, contract 1.79).** `GET /api/v1/models/store` returns shelves of models for this computer: `picks` (a tested model, then the most popular that run well here), `popular`, `top_rated`, `new`, `everyday`, `code`, `sees`, `small`, and `tested`. Rankings come from Hugging Face and are kept for an hour, so opening the store asks Hugging Face for them. A model that won't run here is left out, and so are gated models and re-uploads with their safeguards removed. `catalog_id` is set for a model tested with Toskar, which installs by that ID; others install through `POST /api/v1/models/install-from-url`. Without Hugging Face, `live` is false and only tested models are there. Each listing has `commercial` (`yes`, `limited`, or `no`: whether a business may use it) and `license_kind` (`free`, or `conditions` for a license to accept, credit to give, limits on business use, or non-commercial use only), from the catalog's checked license for a tested model, otherwise from a license Hugging Face lists that says; both are absent when it's unknown (contract 1.102). A catalog model in `GET /api/v1/models` has `license`: `{id, name, url, commercial, attribution, accept, notes, kind}`, checked by hand, and every catalog entry must have one. Picture and clip models in `GET /api/v1/images/setup` have `commercial` too. A license with terms to accept (`accept`) is accepted with the install: `POST /api/v1/models/{id}/install` with `{"accept_license": true}` records who accepted which license and when, and the person's models then have `license.accepted_at`. An install without it isn't refused, since other apps install models too. `GET /api/v1/models/license-acceptances` lists every record, newest first, kept after the model is removed (Admins; contract 1.103).

**Model categories (#593, contract 1.104).** Each model in `GET /api/v1/models`, and each picture and clip model in `GET /api/v1/images/setup`, says what it does: `primary_category`, `categories`, `tasks`, `input_modalities`, and `output_modalities`, with IDs from `manifests/models/categories.json`. The categories are `chat_coding`, `security`, `retrieval`, `documents`, `vision`, `speech`, `creative`, `science`, and `agents`, each with its tasks (such as `decompilation` in `security`, or `text_embedding` in `retrieval`). A model can be in several. A model added from a link is `uncategorized` until someone checks it. A category says what a model does, never that Toskar can run it: `runtime` says that. Every catalog entry must have them, and CI checks each ID.

**The folder a client is working in (#1017, contract 1.78).** On `POST /api/v1/chat`, the `X-Toskar-Project` header, path-escaped, names the folder a client on this computer is working in: a turn's commands run there, and its file tools reach only that folder. It's ignored from any other computer, and when it isn't a folder.

**Answers as they're written (#1006, contract 1.77).** `POST /api/v1/chat` with `"stream": true` sends the answer whole when it's ready, as a `token` event, after its checks have run. Add `"live": true` to get the text as the model writes it:

- `token` events carry the next piece of text. Tool-call wrappers are never sent.
- A `replace` event's `content` takes the place of everything sent so far, and empty content takes it all back. It comes when a tool call, a retry, or a check changes what was shown. The saved message is always the final text.
- Some turns stay whole even with `live`, because early text would be wrong or isn't the answer: profiles that enforce a topic, portals, Deliberate, Team, and answers that must be JSON.

`POST /chat` takes `effort`: `auto` (the default), `fast`, `balanced`, or `thorough`. Effort sets a budget, not a number of calls the client sees:

- **Fast** answers in one go. It doesn't plan, a look-up uses search results without reading pages, figures are checked but not sent back for correction, and a turn may make 3 tool calls.
- **Balanced** plans requests with several parts, reads one page per look-up, corrects figures once, and allows 10 tool calls.
- **Thorough** reads two pages per look-up, corrects figures twice, allows 16 tool calls, and lets Auto pick the largest model that fits.
- **Auto** uses Fast for a quick question, Thorough for a request that needs a detailed answer, has several parts, or uses the user's files or knowledge, and Balanced otherwise.

The `chat.effort` event reports the effort used. A chosen effort is listed in the answer's `steps`.

A request with several parts is worked through in parts. "Compare A, B and C…" and "research A vs B" become one part per subject, looked up on the web side by side when web search is allowed without asking. "Do X, then Y, then Z", or a list of tasks, becomes parts in order, each seeing the notes before it. A list that describes the result, such as "Title: under 60 characters", is not split. The final answer is written from the parts' notes, or a requested file is made from them. `plan.created` carries `steps` and `parallel`, and `plan.step` carries `index`, `step`, and `status` (`running`, `done`, or `failed`).

Before an answer is shown, its arithmetic is recomputed. When the turn used reference material or tool results, each figure must appear in, or follow from, the lines about the same subject. Dates and years are skipped. This check needs no model. Only an answer with issues is sent back to the model once, with the issues named (`chat.verifying`), and the revision is kept if it fixes some. `verify.done` reports `issues`, `fixed`, and `remaining`. Remaining figures become the answer's `meta.notice`. An answer that describes tool calls instead of answering is asked for again without tools.

Two more checks follow:
- **Code:** fenced code blocks tagged `go`, `json`, `python`, or `bash`/`sh` are parsed, never run. Go and JSON are parsed in Toskar; Python with Python's own parser (`ast.parse`) and shell with `bash -n`, when installed. Untagged blocks, other languages, and sketches with `...` are skipped. Code that doesn't parse goes back to the model with the errors named, once per correction the effort allows, and the revision is kept when it has fewer errors. `verify.code` reports `blocks`, `issues`, `fixed`, and `remaining`, and errors left become the answer's `meta.notice`.
- **Links:** web addresses in the answer, outside code, are checked against the reference material, tool results, and the conversation; no request is made. A link no source gave is one the model wrote from memory and often doesn't open, so it goes back to the model with the links named, once per correction the effort allows, and the revision is kept when it has fewer. A site's home page, example addresses, and addresses on this computer or network are not flagged. `verify.links` reports `links`, `issues`, `fixed`, and `remaining`, and links left become the answer's `meta.notice`. With the `check_links` setting on (off by default, #209, contract 1.97), each site the saved answer links to is then asked whether the page opens: up to 6 links, HEAD or a one-byte GET, about 6 seconds in all. 404 and 410, a name that doesn't exist, and a refused connection are dead; a sign-in, a refusal, a limit, a server error, or a timeout is unknown, never dead; and when no site answered at all, as when this computer is offline, none is dead. Results are kept an hour. Addresses on this computer or its network are never checked, nor answers from a profile that can't use the internet or a chat using anything marked this computer only.
- **Contradictions:** at Thorough effort, an answer of 400 characters or more is checked by the reviewer for statements that contradict each other or the reference material. When some are found, the answer is rewritten once with them named, and kept when the contradictions drop. `verify.consistency` reports `found`, `fixed`, and `remaining`. A check whose reply can't be read counts as finding none, so it never holds an answer back.

Stopping a turn, with `POST /chat/stop` or by closing the stream, stops every model call, tool call, plan step, pending approval, and paired computer working on it. The part already written is saved as the answer, with `meta.notice` "Stopped before the answer was finished." A turn stopped in the middle of a plan keeps the notes of the parts that finished. A turn stopped before anything was written keeps a short note with the sources found so far. The `chat.stopped` event carries `conversation_id` and `kept`. A new message in the same chat stops a turn still running there.

### Context, memory, and look-ups

Window budgets are counted in tokens with the answering model's tokenizer (llama-server's `/tokenize`) while that model runs on this computer, and estimated otherwise: about a token per Chinese, Japanese, or Korean character, half a token per punctuation mark or symbol, and four characters a token for other text. A paired computer returns its llama-server's prompt count, and an external server its `usage.prompt_tokens` (requested with `stream_options.include_usage`, and dropped for servers that reject it), so the total is exact there too and only the breakdown is estimated. `context.estimated` is `true` only when the total itself is an estimate. `context.instructions` covers the whole system prompt except the tool list, including personalization, memories, and the user guide. `context.prompt_tokens` is the whole prompt, including tokens llama-server reused from its cache, and tokens no section accounts for, such as the chat template, count as `instructions`. When a conversation's history passes half of the model's window, a summary of the older messages is written after the reply and replaces them in later turns. The messages stay saved. The `chat.summarized` event follows. The `chat.complete` payload's `context.summarized_messages` counts the messages the summary covers, and `pipeline_ms` is the time from the request to the first model call. `context.limit` is the window the answering model's llama-server reports (`/props` `n_ctx`) when it runs on this computer, and the catalog's window otherwise. `context.memory_bytes`, when the model ran on this computer, is about how much memory that window reserves: its KV cache, from the model file's layer and attention-head counts at f16, an upper estimate for models with sliding-window attention.

Memory is on unless the setting `memory_enabled` is `false` or a conversation has `memory_off: true` (set with `PATCH /conversations/{id}`). A message that starts "Remember that…", "Forget…", or asks "What do you remember?" is answered without a model; the reply is saved as usual and the events `memory.saved` or `memory.deleted` follow. Other turns add the memories that fit the question to the instructions and list them as `memory` sources. A secret such as a password, key, or card number is not saved. A memory fits a question when it is about the person (identity and preferences), when it shares words with the question, or, with an embedding model installed, when it is close in meaning, whatever language either is written in (multilingual spec §18): a memory saved as "Mi proyecto usa Go" comes with "What language does my project use?". Each memory's `language` is the language it is written in, detected on this computer; its vector is made by the embedding model when first needed and again after an edit or a change of model.

When a question needs current information and the profile allows `internet.search` without asking, Toskar searches the web and reads the best page before the model answers. The `chat.lookup` event carries the `query`. The results reach the model as data, and the model answers without web tools for that turn.

### Tools

Each turn is offered only the tools it needs (spec §16). Huginn picks tool groups from the kind of request and cues in the message: web search for questions, files for a file name or folder, shell for "run" or "install", Git for "commit" or "branch". It then limits them to what the profile allows. A call to a tool that was not offered is refused, and the model is told which tools it has, so it cannot widen its own tools. The profile's Allow, Ask, and Deny still decide what runs. Tool ids have capability aliases, and `web.search`, `web.open`, `files.read`, `files.write`, `files.search`, and `shell.run` reach the built-in tools. A short answer that only writes out a call, such as `files.search {"query": "x"}`, is taken as the call when the tool was offered. Each call has a time limit (web 45 s, files 30 s, Git 90 s, shell 2 min), and `tool.failed` carries a `kind`: `timeout`, `cancelled`, `denied`, `not_offered`, `invalid`, or `failed`.

See [Tools](tools.md) for policies and the tool loop.

### Your app's own tools

A streamed chat can offer the model functions of the app asking, for that turn only (#1593, contract 1.147). Send them as `client_tools`, each a `name` (letters, digits and `_`), a `description` the model reads to decide when to use it, `parameters` as a JSON Schema object, and `read_only` when it only reads:

```json
{"message": "What's in order 42?", "stream": true,
 "client_tools": [{"name": "get_order", "description": "An order's items and status, by its number.", "read_only": true,
   "parameters": {"type": "object", "properties": {"number": {"type": "integer"}}, "required": ["number"]}}]}
```

The model sees each as `app.<name>`, beside the profile's own tools, and it is offered whatever the message says. When the model calls one, the stream sends a `tool_call` event, `{"call_id": "call_…", "name": "get_order", "arguments": {"number": 42}}`. The turn waits up to 5 minutes for `POST /chat/tool-results` with that `call_id` and a `result` (any JSON) or an `error`, then goes on. Only the person whose chat it is can answer. The tools run without asking, since the app runs them, and nothing else sees them: not other chats, and not the Tools page. Without `stream` the request is refused, since the app couldn't hear the call. A portal's chat doesn't take them.

## Knowledge

A profile's `knowledge_sources` lists Mimir source ids. Chat searches them on every turn and adds the matching passages to the user turn as labelled reference material, never to the system prompt, and the model is told not to follow instructions inside them (§58). A specialized AI's knowledge sources are searched when it answers, and an API request can add sources with `yggdrasil.knowledge_sources`.

A knowledge source can read current data from a database or a web API instead of a file. `POST /knowledge/sources` takes `kind` `database` with `remote` `{"driver": "sqlite", "database": "~/shop.db", "query": "SELECT …"}`, or `driver` `postgres` or `mysql` with `connection_string`. It takes `kind` `api` with `remote` `{"url": "https://…", "items": "data.products", "headers": {"Authorization": "Bearer …"}}`. `refresh_minutes` (1 to 10080, default 60) sets how old the data may get.

- **Queries:** a query must be one `SELECT`, `WITH`, or `VALUES` statement. It runs in a read-only transaction, and a SQLite file is opened read-only, so Toskar never changes the database. Each row becomes a passage labelled with its column names, and a query that returns more than 200,000 rows is refused.
- **APIs:** a JSON response that is a list of objects, or holds exactly one such list (or the list at `items`), becomes one passage per object. Other JSON, CSV, HTML, and text are read like files. Requests time out after 30 seconds, and responses are limited to 20 MB.
- **Credentials:** connection strings and header values are kept in the secrets directory, not the database. They are never returned: a source reports `remote` with the driver, query, URL, `items`, `header_names`, and `refresh_minutes`. `PATCH /knowledge/sources/{id}` with `remote` changes the settings. A blank `connection_string` or header value keeps the stored one, and the credentials are deleted with the source.
- **Refreshing:** when a search uses a source whose data is older than `refresh_minutes`, Mimir fetches it again in the background, and that search uses the data already indexed. `POST /knowledge/sources/{id}/refresh` fetches at once. If a fetch fails, the source is `failed` with the reason (credentials removed), and search keeps using the last data that was fetched.

Knowledge sources read scanned PDFs with text recognition (OCR). Pages with a text layer are read as before, and only the pages without one are recognized, so a scanned appendix in a digital document is read too. Recognition runs RapidOCR in a private Python environment that is installed under `runtimes/python/envs/ocr` the first time a scanned page needs it. The install is about 110 MB to download and 290 MB on disk, and the recognition models come with it, so nothing else is downloaded. A page takes about a second on an M5 Pro. Recognized text is remembered by file content, so a folder source does not recognize its scanned PDFs again when another file changes. On the Train page, a scanned PDF has no examples to train on, so it is recommended as knowledge. Recognition reads Chinese and English text with the models RapidOCR ships; accented letters of other languages may be misread, and other scripts are not recognized.

Knowledge search matches words (BM25). When an embedding model is installed (one with `support_role` `embedding`, such as `nomic-embed-text-v1.5-q8` in the catalog), it also matches meaning, so "What warranty do you offer?" finds a passage about a five-year guarantee. The embedding model runs in its own `llama-server` started with `--embedding`, loaded when first needed and unloaded by the idle sweeper like any model; it appears in `GET /models/running` with `mode` `embedding`. Passages are embedded in the background after a source is added or reindexed, and the vectors are kept in the daemon database. A reindex keeps the vectors of passages whose text did not change, and installing a different embedding model embeds every passage again. A source with more than 20,000 passages is searched by words only. Search never waits for embedding: it uses the vectors that exist. With more than one embedding model installed, the one rated in the most languages is used, so `bge-m3-q8` (BGE-M3, multilingual) is preferred to `nomic-embed-text-v1.5-q8` (English); switching embeds every passage again.

A source's `language` is the language most of its passages are written in, and `languages` lists every language found with how many passages are in it (multilingual spec §19). Both are detected on this computer when the source is indexed. With a multilingual embedding model, a question finds passages by meaning in any language, such as a Spanish question finding an English policy, and the answer is written in the answer language, not the document's.

Word and meaning matches are combined with reciprocal rank fusion. A passage found only by meaning must be similar enough to the question, and close to the best match. When words found something, it must also be at least as similar to the question as the best word match, so a question that names one product does not bring in every similar row. When a reranker model is installed (`support_role` `reranker`), it reorders the top 16 passages. Each hit from `POST /knowledge/search` has `match`: `keyword`, `semantic`, or `both`. `score` orders hits within one search only: BM25 for word-only search, the fused rank when meaning is used, and the reranker's score for passages it ordered. A knowledge source reports `embedded_count` and `embedding_model`. With no embedding model installed, if it cannot start, or while training is using the computer, search uses words only.

## Projects

A project keeps related chats together with what they share (#1136): `instructions`, files, an optional `folder` on this computer, a default `profile_id` and `model_id`, and a memory of its own. It belongs to the person who made it. A chat is in one project at most (`project_id`); its `project` field is still its own folder. In a chat in a project:

- **Profile and model:** the request's, else the chat's, else the project's, else the person's default.
- **Instructions:** the project's come after the profile's topic rules and a specialized AI's instructions, and before the person's personalization. Text the chat reads, such as the project's files, pages, and tool results, is reference material and can't add to them.
- **Knowledge:** the project's files and its linked sources are searched as well as the profile's, as reference material. The files are one knowledge source with the project's id, made with the first file and removed with the last; it isn't listed by `GET /knowledge/sources`, every other knowledge route and search answers as if it didn't exist, a profile or request that names it finds nothing outside the project's chats, and it's deleted with the project.
- **Folder:** the `X-Toskar-Project` header's folder, else the chat's `project`, else the project's `folder`, under the same rule as a chat's: for an Admin, on the web, desktop, and terminal.
- **Memory:** with the project's memory on (`memory_off: false`, the default), the chat recalls the person's memories and the project's, and "Remember that…" saves to the project. Memories have `project_id`. Other chats never recall a project's memories, and "Forget…" looks where recall does. With it off, the project's chats neither read nor save project memory. The person's own memory follows the chat's `memory_off`, as before; with it off, "Remember that…" saves to the person's own memory.

## Swarms

A swarm is several agents working on one request at once (#1135, [features/swarms.md](features/swarms.md)): a question, or a task in a chat's folder. A task with no folder, such as one from the terminal outside a project, runs as one task and says a swarm needs a folder.

- **Asking for one:** `POST /chat` with `swarm`, `POST /swarms`, a profile whose `orchestration.strategy` is `swarm`, or a message that says "use a swarm" or "use N agents" (in English). Auto never chooses one. A profile's swarm, like Team, leaves a quick question to be answered directly.
- **Split** (the default): the coordinator's planner splits the request into parts, each with a title and instructions, up to the swarm's agents. **Race:** each of `orchestration.swarm.models` does the whole request.
- **Agents are chats:** each agent's turn is an ordinary chat turn in a chat of its own, in the coordinator chat's project, with `swarm_id` and `swarm_role` `agent:N`. A chat with no project gets one named after the job and moves into it. The agent's first message is the whole request, its part, and what the other agents are doing. Its tools ask as any chat's do; the chat can be opened and continued.
- **Placement:** agents are placed one at a time as `agent:N` (a race's on its model). Agents on different computers, or on different models, run at once; agents that share a computer and a model run one after another there, since a model answers one request at a time. When nothing could run at once, the turn answers as one agent and says why under the answer: "One agent: this computer can't run more than one at a time with this model."
- **Merge:** a split's finished answers are reference material for the coordinator's answer. A race's are compared as Deliberate's drafts are: a short final answer most agree on wins (`winner`); otherwise each is checked by another agent's model and the judge writes the answer.
- **Budgets:** `orchestration.swarm.agents` (2–8; the profile's `max_workers`, else 4), `tokens` (10,000–4,000,000 for the whole swarm; 400,000), and `minutes` (1–240; 5 for a question, 30 for a task). At a budget, agents still running stop, those queued don't start, both are `out_of_budget`, and the merge uses what finished.
- **Approvals:** an agent's `tool.requested` has `swarm_id`, `agent` (such as "Agent 2: Reviews"), and `agent_number`. "Allow for this session" applies to that agent's chat alone.
- **Stopping:** stopping an agent's chat stops that agent, and the merge goes on without it; stopping the coordinator's chat, or `POST /swarms/{id}/stop`, stops them all.

### Tasks in a folder

A task (#1017) in a chat with a folder, from an Admin on the web, desktop, or terminal, runs its agents as tasks there. The swarm's `folder` is that folder.

- **Plan:** the coordinator first lists the folder's files and may read a few, but changes nothing and runs no commands. Each part has `paths`, the files or folders it expects to change; parts whose paths overlap go to one agent.
- **In a Git repository:**
  - Each agent works in a worktree of its own, `<data dir>/swarms/<swarm>/agent-N`, on the branch `toskar/swarm/<first 8 of the swarm id>/agent-N` (its `branch`). It starts from what the person sees: their uncommitted changes, including new files that aren't ignored, are carried in. Core never changes the person's branch, HEAD, index, or stash.
  - When an agent finishes, everything in its worktree is committed on its branch as Toskar, "Agent N: <title>".
  - **Split:** the branches are merged one at a time on `…/merged`. A conflict goes to a fix-up agent in the merge's worktree, with both parts and the conflicted files, and the swarm's remaining budget; it's an agent of its own in `agents`. If it can't settle it, that merge is undone, `conflicts` names the agent, its branch, and the files, and `swarm.merging` carries the `conflict`. Then the project's checks run on the merge (`go test ./...`, `cargo test`, `npm test`, `pytest`, or `make test`, from the project's files), through the terminal tool as a task's commands do; `checks` is `passed` or `failed`.
  - **Race:** each agent does the whole task in its own worktree, and the checks run in each (its `checks`). An agent whose checks fail can't win over one whose checks pass; among the rest the judge reads each change and picks one. The `winner`'s branch is the result.
  - **Delivery:** the result (`branch`) is applied to the person's folder as uncommitted changes, after a `tool.requested` for `swarm.apply` ("Apply the swarm's changes to <folder>: N files") is allowed, unless the profile allows `filesystem.write` outside tasks. Then `applied` is true. A folder that changed since the swarm started, so the change no longer applies, isn't forced: the answer names the branch to `git merge`.
  - Worktrees are removed when the swarm ends. Branches are kept for 7 days, or until `DELETE /swarms/{id}` deletes them with the record.
- **Not in Git:** the agents take turns in the folder itself, and the answer says "Not a Git folder: the agents worked one after another in it." (`swarm.note` with `notGit`). A race there runs as one agent (`raceNeedsGit`).
- **The answer** says what the agents did, from their reports, with what Toskar did with the change under it: what was applied, the checks, and any change that wasn't merged, with its branch.
- **Approvals:** an agent's writes and commands ask as a task's do, whatever the profile allows for chat, and a destructive command always asks.

## Training and export

See [Train Your Own AI](features/train-your-own-ai.md) for the workflow.

A trained revision can be exported as one GGUF file that llama.cpp, LM Studio, Ollama, and other GGUF tools load without the adapter. `POST /training/ais/{id}/revisions/{n}/export` starts the merge and returns `202` with the status, or `200` when the file already exists. The merge runs `llama-export-lora` from the installed llama.cpp in the background, and it takes seconds for a small model and a minute or two for a large one. Tensors the adapter changed are written as F16, and the rest keep the base model's quantization, so the file is a little larger than the base model. The status has `state` (`none`, `exporting`, `ready`, or `failed`), `filename` (such as `tire-bot-r2.gguf`), `size_bytes` (the estimate while exporting), `error`, and the AI's `instructions`, which are not part of the file and are needed as the system prompt elsewhere. Exporting is refused when there is not enough free disk space, when the revision's adapter or base model is not on this computer, and in builds that ship only `llama-server`. `training.export.completed` and `training.export.failed` carry `ai_id`, `name`, and `revision`, and post a notification. Exports are deleted with their AI.

## Automations and notifications

An automation's `notification.mode` is `condition`, `change`, `always`, `failure` (only failed runs), or `none`. An automation runs on the same stack as chat: `model_id` `auto` picks a model for each run, and memories and connected knowledge are used the same way. Its `response_language` is the language results are written in: `account` (the default) follows the assistant language setting, `app` the App language, `auto` the language of the request, or a language tag such as `de`. A language the request asks for, such as "answer in English", always wins. Tools follow the unattended policy, because nobody is there to approve them. Tools listed in the automation's `tools` were approved when it was saved, and they run even if they change things. With no `tools`, only read-only tools the profile allows without asking can run. A tool the profile denies never runs. When a run reaches a tool that was not approved, the tool is skipped and the run continues. The run's `automation.completed` event lists the tool in `skipped`, and an `approval` notification says which tools to approve.

**Schedules.** `schedule.kind` is one of:
- `once`: at `at`.
- `daily`, `weekly`, or `monthly`, at each of `times` (`[{"hour": 8, "minute": 0}, {"hour": 17, "minute": 30}]`, up to 24 a day) in `time_zone`.
  - `weekly` runs on `weekdays`, where Sunday is 0, so `[1, 2, 3, 4, 5]` is weekdays only.
  - `monthly` runs on `month_day`, or on a month's last day when the month is shorter.
- `interval`: every `every_seconds`.
- `manual`: never on its own, only from Run now or a webhook.
- `cron`: a five-field `cron` expression (minute, hour, day of month, month, day of week) read in `time_zone`.
  - It takes `*`, ranges, steps, lists, names such as `MON`, and `@daily`-style shorthands.
  - When both the day of month and the day of week are restricted, a day matching either runs.
  - An expression that never runs, such as `0 0 31 2 *`, is refused.

Saved schedules also carry `hour`, `minute`, and `weekday`: the first time and day, for clients that read one. A client that sends only those gets a one-time-a-day, one-day schedule, as before.

**Reading a request.** `POST /automations/parse` with `{"text": "Every morning at 8:00 AM, check this product and tell me if the price is below $500.", "time_zone": "America/Los_Angeles", "language": "en"}` returns an automation to review and save: `name` ("Price below $500"), `prompt` (the task without the schedule, "Check this product. Report the current price."), `schedule`, `notification`, and `notes` on what was assumed, such as a time of day when none was given.
- **Languages:** a request may be written in `language` or in English. `language` is also the language of the name and notes, and the currency of an amount written without one. Empty `language` uses the App language, and empty `time_zone` this computer's.
- **Words:** the words come from `i18n/requests/<language>.json`, which the web app reads too, so the form and the API read a request the same way.
- **A model as fallback:** when the words find no schedule, such as "first thing on weekdays", Auto's model reads the request into the same fields. A schedule it gives that couldn't run is refused. Its result carries a note saying the AI read it, so the person checks it before saving.
- **Errors:** a request with no schedule the words or the model can read answers `400` `REQUEST_NO_SCHEDULE`. `REQUEST_EMPTY`, `REQUEST_BAD_TIME`, and `REQUEST_TIME_ZONE` cover the rest.

**From chat.** When a message asks for something on a repeating schedule, such as "every morning at 8, summarize the news" or "jeden Montag", or says "remind me" or "automate", chat is offered the `automations.schedule` tool. It reads the request like `POST /automations/parse`, in the language it's written in, and drafts the automation without scheduling it. The answer's `meta.automation` carries the draft: `id`, `name`, `prompt`, `schedule`, `notification`, the chat's `profile_id`, and `notes`. The apps show it as a card, and the person creates it with `POST /automations`, passing the draft's fields with `model_id` `auto`, `draft_id`, and `conversation_id`. Creating the same draft again returns the automation it made, and the automation keeps the conversation it came from. When a run of it notifies, its result, without the JSON its condition asked for, is added to that conversation as an answer the person can reply to. Its `meta.automation_run` has `automation_id`, `run_id`, and `name`. `automation.completed` carries the `conversation_id`, and the notification opens the chat. If the chat was deleted, the notification opens the automation instead. `POST /automations/{id}/runs/{run_id}/chat` opens any successful run's result in a chat to reply to. It returns the `conversation_id` of the chat the result was already posted to, or makes a chat named after the automation with the result as its first answer. A run's `conversation_id` names that chat. A failed or unfinished run answers `409` `AUTOMATION_NO_RESULT`.

**Triggers.** An automation's `trigger` runs it only when something changed: `{"kind": "page", "url": "https://…"}` for a web page's text, `{"kind": "feed", "url": "https://…"}` for new posts in an RSS or Atom feed, or `{"kind": "folder", "path": "~/Documents/Invoices"}` for files in a folder, or one file, in the home folder.
- **Checking:** the schedule says how often to check. A check fetches the page or feed (public addresses only, as the web tools do) and compares it with the last check, without a model.
- **Nothing new:** the next check is scheduled, with no run. `last_checked_at` says when that last happened.
- **A change:** the automation runs, and its prompt ends with what changed: lines added and removed on the page, or the new posts with their links.
- **Folders:** a check compares each file's size and modification time, so it opens nothing that didn't change. Hidden files are left out, and it goes 8 folders deep and up to 5,000 files. A run can't open files outside Toskar's workspace, so it's told which files were added, changed, and removed, with the start of each new or changed text file (4,000 bytes each, 20,000 in all).
- **First check:** it only remembers what it found.
- **After a run:** what a check found is kept only once its run succeeds, so a run that fails or retries sees the change again.
- **Can't fetch:** a check that can't fetch fails the run, so failure notices and auto-pause apply.
- **Run now:** a run started by hand has no change to report, so its prompt ends with what the trigger watches (the page's or feed's link, or the folder), and the run opens it itself.
- **Changing or clearing:** watching a different link starts fresh. On update, `{"trigger": {"kind": ""}}` runs on the schedule again.
- **Webhooks:** `{"kind": "webhook"}` runs the automation when another service calls its link, usually with the `manual` schedule, which never runs on its own.
  - **The link:** `POST /api/v1/automations/{id}/hook` makes the link and returns `{token, path}`, shown only then (only the token's SHA-256 is kept). A new one stops the old one, and `hook_set` says one exists.
  - **Calling it:** `POST /hooks/{token}`, which needs no API key, answers `202` with `run_id`. The body, up to 64 KB of any type, ends the run's prompt as data from that service, not instructions.
  - **Refusals:** an unknown token answers `404`, a paused automation `409` `AUTOMATION_PAUSED`, a call within 10 seconds of the last `429` `HOOK_TOO_SOON` with `Retry-After`, and a bigger body `413` `HOOK_TOO_LARGE`.
- **Devices** (#586, contract 1.50): `{"kind": "device", "connector": "homeassistant", "device": "binary_sensor.front_door_visitor", "to": "on"}` runs the automation as soon as that device changes to `to`, or on any change without one; usually with the `manual` schedule.
  - **Live:** while an enabled automation has one, Toskar keeps a WebSocket open to the connected service, which sends only the named devices' changes (Home Assistant's `subscribe_trigger`); a Reolink camera, which has no push in its HTTP API, is asked what it sees every second (#667), and Frigate sends its objects' counts, such as `driveway/person` (`"connector": "frigate"`, #1309, contract 1.186). Sonarr, Radarr, and Lidarr are asked every 35 seconds: `sonarr/ready`, `sonarr/downloading`, `sonarr/failed`, and `sonarr/problem`, and Radarr's and Lidarr's the same (`"connector": "sonarr"`, `"radarr"`, or `"lidarr"`, #1309, contracts 1.206 and 1.209), and Seerr as often for `seerr/request` (`"connector": "seerr"`, contract 1.207), and the run is told what they were. Jellyfin is asked every 4 seconds: `jellyfin/playing` is `on`, `paused`, or `off` for the whole server, and `jellyfin/playing/<ID>` for one app (`"connector": "jellyfin"`, contract 1.207). Plex is asked as often, for `plex/playing` and `plex/playing/<ID>` (`"connector": "plex"`, contract 1.208). It follows the automations as they change, and reconnects after a drop, waiting 5 seconds, doubling to 5 minutes.
  - **Cooldown:** `cooldown_seconds` (0 is 60, up to 86400) is how long after a run its device's changes start no other, so a sensor that flickers, or a doorbell pressed twice, runs it once.
  - **The run** is told the change (`The device … changed from "off" to "on" at 10:56:47.`), and counts as started by untrusted content, like other triggers.
  - **Events of plugins and other tool sources** (#587, contract 1.212): `{"kind": "device", "connector": "plugin", "device": "weather-station/rain.started", "arguments": {"city": "Oslo"}}` waits for an event of an MCP server with the [events extension](https://modelcontextprotocol.io/seps/3415-events-extension). `device` is the tool source's ID and the event's name. `GET /devices` lists them with the kind `event`, and `input_schema` says what `arguments` each takes. The source keeps running while an enabled automation waits. Events that come during a run or its cooldown are kept, up to 200, and told together in the next run, 20 at most. Ones from the last 24 hours while Toskar was off are told once it's back, when the server can go back. `trigger_error` on the automation says why it can't wait now: `EVENT_SOURCE_GONE`, `EVENT_SOURCE_OFF`, `EVENT_GONE`, or `EVENT_WAIT_FAILED`.
  - `toskarctl`: `--trigger device --device <entity> [--to on] [--cooldown 2m]`.
- **Animal alerts** (#1508, contract 1.165): `"alert": {"animals": ["bear", "moose"]}`, with one of `cameras` and a device trigger, its motion, tells about animals the camera sees. `animals` are `bear`, `moose`, `mountain_lion`, `wolf`, `boar`, `deer`, `coyote`, `fox`, `raccoon`, `dog`, and `cat`, or `any` alone; an empty list is bear, moose, and deer. `PUT /animal-alerts` makes one with the right trigger.
  - **Looking:** each motion takes up to 3 pictures, 3 seconds apart, and a model on this computer that can see says which animal is in each, stopping at the first one the alert is for. A chat goes first. The model is one already running that can see, or else the one chat uses for pictures. It's never sent to another computer.
  - **A run** starts only for an animal the alert is for, and once per visit: the same animal counts as the same visit until it hasn't been seen for 30 minutes. The run's `result` says what was seen, and `picture_id` is the picture's artifact. The task in `prompt` isn't used.
  - **Run now** looks at one picture, and doesn't notify when there's no such animal (`notify_detail` is `noAnimal`).
- **Chaining:** `{"kind": "after", "automation_id": "…", "when": "succeeded"}` runs the automation right after another one finishes well. With `"when": "notified"`, it runs only when that one notified, such as after a price condition was met. Its prompt ends with the other one's result, labelled as data.
  - An after trigger on a missing automation, or one that comes back around to itself through others, is refused when saved.
  - A chain stops after 5 automations in a row.
  - A follower usually has the `manual` schedule.
  - `toskarctl`: `--trigger after --after <id> [--after-when notified]`.
- **Cameras** (#667, contract 1.49): an automation's `cameras`, up to 4, such as `[{"connector": "homeassistant", "device": "camera.driveway"}]`, are looked at as each run starts. `device` is the camera as its service names it; A Reolink camera reached directly (#667, contract 1.109) is `{"connector": "reolink", "device": "camera"}`. On a Home Hub or NVR, the other cameras paired to it are named with their channel there, such as `camera@4` (#1333, contract 1.133), and one with an address of its own beside the connection's with its ID, such as `camera@c1`. One in Frigate is `{"connector": "frigate", "device": "driveway"}` (#1309, contract 1.186). For a Reolink camera that turns, `position` is the saved position it points to first, five seconds before its picture is taken (#1476, contract 1.166). Toskar takes each camera's picture through its service (Home Assistant's camera proxy, or the Reolink camera's own `Snap`: a JPEG or PNG of up to 10 MB), keeps it in its store like a photo attached in chat, and shows them, in order, to a model that can see, on this computer: the run's model when it can, or else the installed one that can see, as chat chooses. A run that can't take a picture, or has no model that can see, fails, so failure notices and auto-pause apply. Only an Admin or the Owner gives an automation cameras, since a camera is a live view of the home through a connection an Admin made: anyone else gets `403 ROLE_REQUIRED` for a create or update with cameras, and an automation whose maker is no longer an Admin fails instead of looking. Pictures count as untrusted content, like a trigger's. Each picture taken is listed in What left this computer. On update, `{"cameras": []}` stops looking. `toskarctl`: `--camera camera.driveway`, repeated for more; `--camera ""` alone stops.
- **Say** (#667, contract 1.110): an automation's `say`, such as `{"connector": "reolink", "device": "camera", "quiet_from": "22:00", "quiet_to": "07:00"}`, speaks each run's answer through that Reolink camera's speaker, or another camera's on the same hub, such as `camera@4` (#1333), read by this computer's voice and sent through reolink-cli (see Reolink camera in tools.md). The run is told its answer is spoken and answers `NOTHING` when nobody is there, and then nothing is said. `quiet_from` and `quiet_to`, both or neither, are `HH:MM` in the automation's time zone; quiet hours that pass midnight run into the next morning, and in them nothing is said. Only an Admin or the Owner sets `say`: anyone else gets `403 ROLE_REQUIRED`, and an automation whose maker is no longer an Admin fails instead of speaking. A run whose answer couldn't be said fails. On update, `{"say": {"connector": ""}}` stops speaking.
- **Actions** (#586, contract 1.106): an automation's `actions`, up to 20, are calls it may make on its own, such as `[{"tool": "homeassistant.call", "args": {"service": "light.turn_on", "entity_id": "light.porch"}}]`. Each argument listed must equal the call's, ignoring case and spaces at the ends; one not listed may be anything. A Home Assistant action names its `service` and `entity_id` (a service such as `light.turn_on` carries its domain, as the tool reads it), and a call naming several devices or `all` never matches. A matching call runs without asking, even in a run a trigger started, whose other calls that change things are skipped (#204); the run's model is told which calls it may make. A tool the automation has only through its actions runs only as one of them, and a profile that denies the tool still wins. The `automation.completed` event's `acted` lists the actions a run took. On update, `{"actions": []}` removes them.
- **Untrusted content:** what a trigger delivers was written by someone else. A run it starts can't use tools that change things outside Toskar, such as the terminal, file writes in the workspace, or Git pushes, even ones approved for the automation. They're skipped and reported like unapproved tools. Reading and creating files in Toskar's store still work.
- **`toskarctl`:** `--trigger page|feed|folder|webhook|none` with `--trigger-url <url>` or `--trigger-path <path>`; `--schedule manual`; and `toskarctl automations hook <id>` prints a new link.

**Saving results.** An automation's `save_folder`, such as `~/Documents/Toskar/News`, also saves each successful result to that folder as a new Markdown file. The file is named for when the run finished in the schedule's time zone and for the automation, such as `2026-10-07 08.30 News.md`. A second file in the same minute gets a number. The folder must be in the home folder (`~` is the home folder) and is made when needed. A path outside it is refused when the automation is saved. The run's `saved_file` is where its result went. A file that can't be written is logged and doesn't fail the run. `toskarctl automations create|update --save-folder` sets the folder, and `--save-folder ""` stops saving.

**Digest.** With the `automation_digest` setting at a time such as `08:00` (in `automation_digest_zone`), one answer a day in an *Automation digest* chat sums up every automation that finished since the last digest:
- each automation's latest result, without its JSON, and how many times it failed, with the last error;
- one notification that opens the chat (`notifications:notices.automationDigest`).

It's put together from the results, without a model. A day when nothing ran sends nothing. A computer that was off at the time sends it once when it's back. Turning the digest on doesn't send at once: the first one goes out at the next time.

**Notify on change.** `change` compares a run with the last successful one by what changed, not how the model worded it. In order:
1. **Values:** when both results carry the same structured values, such as a price or availability, nothing changed.
2. **Sources:** each run fingerprints what its read-only tools returned, such as the pages and search results it read. The same fingerprint means nothing changed, with no model call.
3. **Judgment:** otherwise the run's model, still loaded, judges whether anything the person would care about changed, beyond rewording. The notification says what changed, in the response language.
4. **Text:** if the model gives no usable answer, a different text counts as a change.

The first successful run is the baseline. The `available` condition asks for a JSON `available` flag, like `price` for a threshold, so it works in every language.

**Conditions and decisions.** A saved `prompt` is only the task. When a run starts, Toskar adds what its condition needs in the result: a JSON `price` in the threshold's currency, an `available` flag, or a `significant` flag. An instruction an older client stored in the prompt is removed when the automation is saved or runs, so it is never asked for twice. Each run records why it did or didn't notify: `notify_detail` is a key the apps show as `automations:notice.<notify_detail>`, such as `notBelow`, `inStock`, or `unchanged`, and `notify_values` fills its placeholders, such as `{"price": 640, "amount": 500, "currency": "USD"}`. `notBelow`, `notAbove`, `notAvailable`, and `notSignificant` mean the condition wasn't met. Runs from before this have neither.

**Runs.**
- **Running together:** due automations run two at a time, so a slow one doesn't hold up the rest. An automation that is still running isn't started again.
- **Time limit:** each run has 20 minutes. One that takes longer is stopped, fails with `AUTOMATION_TIMEOUT`, and isn't retried.
- **Run now:** `POST /automations/{id}/run` answers `202` with the run as soon as it has started (`status` `running`). The run goes on without the request, so closing the page doesn't stop it. Its progress and result arrive as `automation.started`, then `automation.completed` or `automation.failed`, and in the automation's `history`. Running one that is already running answers `409` `AUTOMATION_RUNNING`. `toskarctl automations run` waits for the result.
- **Retries:** a failed run is retried by its error code when it has one, such as `CONNECTION_LOST` or `COMPUTER_OFFLINE`, and never for `OUT_OF_MEMORY`, `NO_MODEL_INSTALLED`, or `AUTOMATION_TIMEOUT`. The error's text decides only for errors without a known code.
- **History:** `GET /automations/{id}` includes the newest 20 runs in `history`, and `history_more` when there are older ones. `GET /automations/{id}/runs?before=<run id>&limit=` pages them, newest first: `{runs, more}`, up to 100 runs a page.
- **Preview:** `POST /automations/preview` runs the draft in its `response_language`, with "today" in its schedule's time zone, as the saved automation will.
- **Pausing:** an automation that fails three times in a row, for any reason, is paused, and its notification says why in the App language. Running out of memory pauses it after two.

Notifications come from Gjallarhorn. Each one is stored first and then delivered to its channels. A notification has `category` (`automation`, `approval`, `model`, `training`, `health`, or `system`), `severity` (`info`, `success`, `warning`, or `error`), `title`, `body`, and a `link` back to its source in the app, such as `/automations?id=…`. Each channel's attempt is recorded in `deliveries`. A delivery is `delivered`, `failed`, or `suppressed`; for example, desktop notices are suppressed when `notify_task_finish` is off. A repeat with the same source within 10 minutes is counted on the first notification (`repeat_count`) and marks it unread again. The `notification.created` event carries `id`, `category`, `severity`, `title`, `body`, `message`, and `link`. Finished and failed automations post to the desktop too.

Health notifications (category `health`) come on changes only. A paired computer that goes offline gets a warning, unless `notify_peer_offline` is off, and one when it is back online. A computer that was never announced offline is not announced back. A model that crashes twice within 30 minutes gets an error saying it keeps crashing, at most once an hour, with a hint when it is likely running out of memory; a single crash is handled by answering on another model. These stay out of desktop notices and go to the bell and to destinations that take `health`.

**Destinations.** Notifications can also go to email, through your own SMTP server, to phones and computers through ntfy, and to webhooks. Each destination has `categories` (empty: all) and `min_severity` (`info`, `success`, `warning`, or `error`), and receives every notification that matches, from any part of Toskar.
- **Email:** `host`, `port` (587, or 465 with `tls`), `username`, `from`, `to` (up to 20 addresses), and `tls`: `starttls` (the default), `tls`, or `none`. `none` is allowed only for a server on this computer, so a password is never sent unencrypted over the network. The password is stored in `secrets/notify-<id>`, never returned, and kept when a change leaves it blank.
- **Webhooks:** must use `https`, except for an address on this computer or the local network (`localhost`, private IP addresses, `.local`, `.lan`, `.home.arpa`). Redirects are not followed. Each request is a JSON `POST`: `version` (1), `notification_id`, `created_at`, `category`, `severity`, `title`, `body`, `language` (the BCP 47 tag `title` and `body` are written in, the App language), `message` (when there is one), `link`, `repeat_count` (when more than 1), and `source` (`type`, `id`). The `Toskar-Signature` header is `t=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<body>">`, keyed with the destination's secret. `Toskar-Notification-Id` repeats the id, so a receiver can ignore a delivery it already handled. Both are also sent under their names from before the rename, `Yggdrasil-Signature` and `Yggdrasil-Notification-Id`, with the same values.

- **Push (ntfy):** `server` (default `https://ntfy.sh`, or your own; https except on the local network), `topic` (letters, digits, `-`, `_`, up to 64), `content`, and `open_url`. `content` is `full` (title and text) or `private` (only "You have a new Toskar notification"); private is the default on ntfy.sh, where anyone who knows a topic can read it. Severity sets ntfy's priority: errors 4 (high), warnings 3, everything else 2. With `open_url` (this Toskar's address), tapping the notification opens its link there. An access token for a protected topic is sent as `password`, stored in `secrets/notify-<id>`, and sent as a bearer token. ntfy has apps for Android and iPhone and works in a browser; no Yeix-hosted service is involved.

**Language.** A notification's `message` is its title and body as catalog keys with the values they need (`{"title": {"key": "notifications:notices.modelReady"}, "body": [{"key": "notifications:notices.modelReadyBody", "params": {"model": "Qwen 2.5 7B"}}]}`, from `i18n/locales/<language>/notifications.json`), so each app shows it in its own App language; a piece with `text` instead of `key`, such as an automation's name or what a model wrote, is shown as it is. `title` and `body` stay in English. Desktop notices, email, ntfy, and webhooks are written in the install's App language (`ui_locale`) when they are sent; with the system language, they are in English. A push to the Toskar app goes to one person's phones, so it is written in that person's own App language, or the install's until they choose one (#1405).

**Delivery.** Email, push, and webhook deliveries go out in the background, so a slow server never holds up an automation. A delivery is `pending` until it is sent, then `delivered`, `failed`, or `cancelled` (its destination was removed). A failed delivery is retried after 1, 5, and 30 minutes, then given up, without running the work that made the notification again. Failures that retrying cannot fix are not retried, and their `error` says what to change: a refused sign-in or ntfy access token, an unknown recipient, an untrusted certificate, a server without STARTTLS, a webhook answering 4xx other than 408 or 429, or one that redirects. Every email, push, and webhook delivery is recorded in What left this computer as kind `notification`.

**Quiet hours.** Between `start` and `end` in `time_zone`, deliveries outside the app are `held` until quiet hours end. That covers desktop notices, email, push, and webhooks. With `allow` `errors` (the default), errors still go out; `nothing` holds everything. Held notifications are in the notification center at once.

**Digests.** A destination with `digest` (`{"at": "18:00", "time_zone": "America/Juneau"}`) gets one message a day instead of each notice: deliveries wait as `digest` until that time, then go out together, titled "N notifications" and listing each notice's title and the first line of its body (up to 30, then a count). Errors still go out at once. A digest due in quiet hours waits for them to end. A failed digest is retried like any delivery. Setting `digest` to `{"at": ""}` sends each notice again.

## Sharing the computer

Chat, automations, knowledge indexing, benchmarks, and training share this computer in that order of priority. A chat or API request, including a request from a paired computer, never waits. An automation run waits while a chat is running, and for 20 seconds after one, so it does not load a model between someone's messages. A benchmark also waits for automations, and it waits again before each model, because loading a model unloads the others. Background embedding of knowledge passages waits for chat and automations before each small batch, and does not start while training runs. Training waits for all of them before it unloads models to free memory. While work waits, `work.waiting` carries `class`, `label`, and `reason` ("Waiting for your chat to finish"), and the benchmark's progress or the training job's detail shows the reason. A chat that arrives during training is still answered: on a paired computer that has the model when there is one, and then its steps say `This computer is training, so <computer> answered`. Otherwise it is answered here, and its steps say `Training "…" is using this computer (about N minutes left)`. Placement avoids a training computer for any role unless the profile prefers this computer or pins the role, and paired computers say in their health answer when they are training, so work avoids them too. `GET /nodes` marks a training computer with `training: true`, and one whose graphics card a game or another program is using with `stepping_aside: true` (contract 1.163), which placement avoids the same way. A sleeping computer with `wake.enabled` counts as having the models it had when it was last on: placement prefers a computer that's awake, and wakes this one when only it has the model. The chat waits up to 90 seconds with a `chat.waking` event, and answers `COMPUTER_DIDNT_WAKE` when it stays asleep and no other computer has the model. If its model runs out of memory, the error says so, with the estimate and what to do. Out-of-memory failures are not retried. An automation that runs out of memory twice in a row is paused, and its notification explains why; one that fails three times in a row for any other reason is paused too.

## Connected services

Content from a connected service, such as an email or a calendar event, stays in the language it was written in unless you ask for a translation; Toskar's own text around it follows the App language (multilingual spec §21). Sign-ins and what a service may do never depend on language settings.

Connected services add tools. Today they are:
- GitHub (`github.search`, `github.issue`, `github.comment`).
- Home Assistant (`homeassistant.states`, `homeassistant.call`).
- Email over IMAP and SMTP (`email.search`, `email.read`, `email.draft`, `email.send`, `email.archive`).
- Calendar over CalDAV (`calendar.search`, `calendar.availability`, `calendar.create`, `calendar.update`, `calendar.cancel`).

Email and Calendar sign in with an app password. See [Tools](tools.md#email-and-calendar).
- **Connecting:** `PUT /connectors/{id}` checks the values with the service before storing anything, and returns the account it connected as. A blank secret field keeps the stored value.
- **Storage:** credentials are stored in the `secrets` directory of the data directory, not in the database. They are added to a request only when a tool runs, so they are never part of model context, events, or tool arguments.
- **Responses:** the API never returns a secret value; `values` shows a stored token as its last four characters only. Results and errors are scrubbed of any credential value before the model sees them.
- **Policies:** connected tools join the tool catalog with `source` `connector:<id>`. Reading is allowed and changes ask first, unless a profile sets its own policy for the tool.
- **Selection:** they are offered when a message is about the service. That means it names the service, or uses words like issues or pull requests for GitHub and lights or sensors for Home Assistant. It also counts when the message uses words the service taught: Home Assistant's device names, learned when it connects and whenever all devices are read. Tools that change something are offered only when the message asks for a change ("turn on", "comment").
- **Fetched first:** a read tool marked `prefetch` (Home Assistant's device list) is called before the model answers a message about its service, when the profile allows it without asking. Its data, written as plain lines, replaces the web look-up for that turn.
- **Untrusted data:** what they return is treated as untrusted data (§58), and links in results become sources.

## MCP

MCP tool sources add tools the same way, with `source` `mcp:<source>`; secrets are kept in `secrets/mcp-<source>.json`. `/mcp` (outside `/api/v1`) is Toskar's own MCP server for other apps, checked like `/v1`, and `/mcp/oauth/callback` is where a tool source's sign-in returns. See [MCP](mcp.md).

## Personalization

Personalization shapes how answers look in every chat, automation, and API request. It has four choices: `length` (`brief`, `balanced`, `detailed`), `tone` (`friendly`, `neutral`, `direct`, `unhinged`), `format` (`prose`, `lists`), and `units` (`metric`, `imperial`). `unhinged` (contract 1.178, #1368) swears and roasts, for fun. It needs the `crude_tone` capability, is never the Owner's choice passed on to someone else, and stays out of shared projects, automations, and profiles for strangers. An API key or paired device can keep it but not turn it on (400 `TONE_BROWSER_ONLY`). It also has two short notes, `about_me` and `instructions`, of up to 1,500 characters each. `location` is where the person is, such as a town, up to 120 characters. It is given to the model only for questions about nearby places, weather, and directions, and `places.search`, `maps.route`, and `maps.distance` start from it when no place is named; their results then carry `near_from` or `from_note`. It is stored as a setting and added to the model's instructions as style guidance, after a specialized AI's own instructions. It is kept apart from permissions: what a tool may do comes only from profiles and Settings. A personalization note or a memory that tries to grant a permission is refused with 400, for example "you can always push without asking" or "don't ask before running commands". The refusal says where permissions are set. A memory that states a preference, such as "I use the terminal a lot", is saved and changes no policy.

**Answer language.** Every chat, automation, and API request is answered in one language, decided on this computer (multilingual spec §11–12): a language the message asks for, such as "answer in English" or "antworte auf Deutsch", always wins. Then the `assistant_language_mode` setting decides: `auto` (the default) answers in the language the message is written in, or the conversation's recent language when the message is too short to tell; `language` answers in `assistant_language`; `app` answers in the App language (`ui_locale`). After that come this computer's language and English. Code, commands, file names, and quoted text keep their language.

## Privacy and run records

Each run records what left this computer.
- **Record kinds:** `web_search` (the query), `web_page` (the address), `places` (the map service and the place, kind of place and point, or route asked for), `paired_computer` (the prompt and context, or training examples), `external_server` (a chat sent to a server that is not on this computer), `connector` (the service and what it was asked; long text such as a comment's body is left out), `notification` (an email or webhook delivery: the server or host, and the notification's title), `community_ratings` (a rating shared or withdrawn, with the model, hardware class, and how it runs when that is shared, or the public ratings summary downloaded), `update_check` (the daily look at toskar.ai for a newer version; nothing is sent but the request), `news` (reading the AI news on toskar.ai; nothing is sent but the request), `comfyui` (a workflow run on a ComfyUI on another computer: the workflow and the picture's name), `problem_report` (a problem report sent with Report this: its error code and screen, and whether it had details or a reply address, never the address itself), and `download` (a program or package Toskar downloaded by itself: a faster llama.cpp build at start, stable-diffusion.cpp's release after a Toskar update, or Python and a feature's packages on its first use; #1209; and a first training run's base weights from Hugging Face, #1426), and `terminal` (a terminal command whose words say it goes online, such as `curl`, `git clone`, or `npm install`: the hosts in its addresses, or the program, and the command without credentials; #1426). A page in the browser is `web_page`, and so is each other site it loads resources from, once per action, with the page's address (#1426).
- **Record fields:** `source` (`chat`, `api`, `automation`, `training`), plus `conversation_id` and `task_id` when there are any.

Memories and knowledge sources have `local_only`. Set it with `PATCH /memory/{id}` or the knowledge update, `{"local_only": true}`. A turn that uses a local-only memory or a passage from a local-only source runs on this computer, even when placement would have chosen a paired computer, and its steps say so.

Run records hold prompts and tool results: tasks and their steps, automation run results, and the egress record.
- **Retention:** they are kept for `retention_days` (30 by default; 0 keeps them) and removed daily.
- **Delete now:** `POST /privacy/delete-runs` removes them now and returns how many.
- **Exceptions:** each automation keeps its latest successful result, which the `change` notification mode compares against, and work that may still be running is never removed.
- **Chats:** chats are not run records; the `save_chat_history` setting covers them.

Every chat turn, API request, and automation run is traced. A chat or API run's id is the turn's task id, and the answer's `meta.run_id` names it. A run has:
- `strategy`: how it was handled, such as "Looked up the web first" or "Worked through 3 parts side by side". It also includes the routing reason and a fallback, when there was one.
- `effort`.
- `models`: per model, role, and computer. Each entry has the calls, `load_ms` (a real model start of 150 ms or more), `first_token_ms`, `ttft_ms`, tokens in and out, `cached_tokens` (from llama.cpp's cache), and tokens per second.
- `tools`: calls, failures, and total time.
- `nodes`, `workers` and `parallel` for a plan, verification passes with issues and fixes, and `retries`.
- `context_tokens` of `context_limit`, `latency_ms`, and `pipeline_ms`.
- `status`: `completed`, `failed`, or `stopped`.

In advanced mode, an answer has "Run details". Runs are run records, so the retention and delete action above apply to them.


### Updates

`GET /updates` says whether a newer Toskar is out. Release builds installed from a download read https://toskar.ai/releases/latest.json a minute after starting and then once a day, while the `update_check` setting is on (the default). The answer has `supported` (this build checks), `enabled` (and the setting is on), `current`, `available`, `checked_at`, and `latest` (`version`, `published_at`, `prerelease`, `notes_url`, `download_url`). `available` is true when `latest` is newer than `current`; a prerelease is offered only to a prerelease build. The App Store edition, the copy the desktop app runs (`TOSKAR_UPDATE_CHECK=off`), and development builds don't check and say `supported: false`. Each check is listed in What left this computer as `update_check`.

`GET /news` is the AI news toskar.ai publishes every morning (#750): new open models, runtime releases that add models, and AI labs' announcements, from https://toskar.ai/news.json. Core reads it when it's asked for, at most every six hours, and keeps the last copy in the data folder, so it shows offline. The answer has `enabled` (the `ai_news` setting, off until a person turns it on), `updated`, `fetched_at`, `stale` (toskar.ai couldn't be reached; this is the kept copy), and `items`, each with `id`, `date`, `kind` (`model`, `runtime`, `announcement`), `title`, `summary` (one or two sentences written by a local model), `source` (`name`, `url`), and `model_id` when the item is about a catalog model, so the app can offer Install. With no copy and toskar.ai unreachable it's 502 `NEWS_UNAVAILABLE`. `?language=fr` shows the news in that App language (contract 1.196): the main model translates the newest 30 items in the background, after any chat being answered, and keeps them beside the copy. The answer then has `translation` (`working`, ask again for more; `failed`, the rest stays in English and is tried again after 15 minutes; `done`) and `translated` on each item in the language. It uses your own models, never a service. Members and Admins may read it. Each read is listed in What left this computer as `news`. Chat reads the same copy with the `news.read` tool, and a person's own automations' latest results with `automations.results`, when a message asks for them (docs/tools.md).

## Community ratings

A person rates a model with 1 to 5 stars and optional reasons (`great_responses`, `fast`, `slow`, `stable`, `crashed`, `too_much_memory`, `great_for_coding`, `great_for_chat`, `good_tool_use`, `poor_tool_use`). The rating is kept on this computer.
- **Sharing:** `PUT /models/{id}/rating` with `{"stars": 4, "tags": ["fast"], "share": true}` also sends it to the ratings service ([yeixio/toskar-ratings](https://github.com/yeixio/toskar-ratings)). `GET` returns `shares`, exactly what that sends besides the stars and tags: the model (a slug of its Hugging Face repository, quantization, format, runtime, and backend) and the hardware class (platform, architecture, accelerator maker and model, memory type, and a memory band). A random rating ID, made the first time a rating is shared and never derived from the computer, and the app version go with it. `share: false` withdraws a shared rating; `DELETE` withdraws it and removes it here. A `502` means the rating is saved here but the service could not be reached.
- **In recommendations:** with community ratings on, they are one signal next to the curated order, for the Best overall, Best coding, and Best reasoning picks in `/models/fit` (this computer only) and the main model in `/models/recommend`. A model's signal is its cohort's weighted score less the summary's `prior`, from hardware like this computer's when that cohort is published and from everyone otherwise; early ratings count half. The pick is the eligible model whose signal, less 0.3 for each place down the curated list, is highest, so a model two places down needs to be rated 0.6 better to be chosen first, and a poorly rated first choice gives way. Ratings never make a model that cannot run here eligible. `community_chosen` on a winner or recommendation says ratings changed the pick. Only the summary already kept is used, so recommendations never download anything.
- **How it runs:** `"observations": true` with `share` also sends how the model ran on this computer in the last 30 days, as `GET` shows it in `observations`: the median tokens per second and time to first token (from 3 or more replies), starts and failed starts, whether it crashed or ran out of memory, and the band of the most context a reply used. Replies that ran on a paired computer are left out. Starts, failed starts, and crashes are counted from when this version is installed and kept 90 days. What is sent is a snapshot from when the rating is saved; saving again updates it. In `/ratings/community`, a cohort where people shared this has `observed`, `median_tokens_per_second`, `median_ttft_ms`, `successful_start_rate`, `crash_rate`, and `out_of_memory_rate`.
- **Comparable models:** a model installed from somewhere other than Hugging Face, or whose quantization is not in its name, has `rateable: false` and a `reason`. It can still be rated here.
- **Language:** `"language": "es"` says the language the model was used in (multilingual spec §23). It is reduced to what ratings collect by, a base tag such as `pt` for `pt-BR`, with Chinese kept as `zh-Hans` or `zh-Hant`; anything that is not a language tag is a `400`. `GET` returns it as `language`, and a shared rating sends it. Leaving it out says none. In `/ratings/community`, a model's `languages` are its ratings by language, each with `language`, `ratings`, `average`, `weighted_score`, and `confidence`, for everyone who runs it the same way: published with at least 3 ratings, never split by hardware. With community ratings on, Auto counts them when choosing a model for an answer in that language: a language with 10 or more ratings sets the model's level for it (Excellent from a weighted score of 4.3, Good from 3.7, Fair from 3.0, Limited below), and one with 3 to 9 moves the level one step at most. A level the ratings moved lists `community` among its `sources`.
- **When to ask:** `ask` is `true` for an installed, unrated model that has answered 10 times on at least 2 days, while the `ratings_prompts` setting is on (the default) and the person has not dismissed it.
- **Community scores:** with the `community_ratings` setting on (off by default), `GET /ratings/community` downloads the public summary at most once a day, from the service or, when it cannot be reached, from [yeixio/toskar-model-data](https://github.com/yeixio/toskar-model-data), and keeps it for offline use. For each local model it returns `similar`, the narrowest published group of hardware like this computer's (`family`, then `class`, then `backend`), and `overall`. Each has `ratings`, `average`, `weighted_score` (leaning toward the average while there are few ratings), and `confidence` (`limited`, `early`, or `community`). Ratings of different quantizations, runtimes, or backends are never combined. The speeds people shared (`GET /v1/benchmarks` there) come with the same daily download, and `GET /models/fit` uses them (contract 1.200, #964): for a model not yet measured on a computer, `est_tok_per_sec` is the median of people with the same accelerator, or else the same class and memory, with `tok_per_sec_people` how many. A speed measured here always comes first.

### Shared benchmarks

An Admin can share what a benchmark measured with the community (contract 1.194, #964), through the same service and random rating ID as ratings.
- **Look first:** `GET /benchmarks/{id}/share` says, for each model of a finished benchmark, whether its speeds can be compared (`shareable`, or a `reason`) and exactly what sharing `sends`. It sends nothing. A benchmark that isn't done is a `409`.
- **Share:** `POST /benchmarks/{id}/share` with an optional `{"model_ids": [...]}` sends that. The same model and setup shared again replaces the earlier results. With the `share_benchmarks` setting on (off by default), every benchmark is shared when it finishes.
- **What counts:** the built-in workloads, a sweep's results with one request at a time, a long chat's writing speed, and guessing ahead on and off for new text. Results with tools or pictures, with several requests or computers at once, and with less of the model on the graphics card than fits aren't sent, since they don't say how fast the model usually is.
- **Take back:** `GET /benchmarks/shared` lists what the community has from this computer, and `DELETE /benchmarks/shared/{model}` deletes a model's from the service.
- **Errors:** `502 BENCHMARK_SHARE_UNREACHABLE` when the service can't be reached, and `502 BENCHMARK_SHARE_UNSUPPORTED` from one that doesn't take benchmarks. Nothing is kept as shared then.

## Profiles and orchestration

A profile's `orchestration` object holds its advanced controls. Every field is optional; empty keeps the default, which follows the chat's effort.

| Field | Values | Effect |
| --- | --- | --- |
| `strategy` | `single`, `planned`, `team`, `swarm` | How a request is worked through. Empty is Auto. `single`: one model, no plan. `planned`: a request with several parts is always worked through in parts. `team`: a planner splits the request, workers do the parts, and a reviewer checks the answer; quick questions are still answered directly. `swarm`: agents in chats of their own work at once ([Swarms](#swarms), contract 1.88); quick questions are still answered directly |
| `effort` | `fast`, `balanced`, `thorough` | The profile's effort when a chat leaves effort on Auto |
| `planning` | `on`, `off`, `always` | `on` works through requests with several parts in parts, whatever the effort; `always` also asks the planner model to split a request with no obvious parts |
| `max_workers` | 2–8 | Most parts in a plan |
| `parallel` | `on`, `off` | `off` works through parts one at a time |
| `verification` | `off`, `check`, `correct`, `thorough` | `off` skips the figure check; `check` reports only; `correct` and `thorough` allow one or two correction passes |
| `max_tool_calls` | 1–50 | Most tool calls in one turn |
| `memory` | `off` | Keeps persistent memory out of the profile's chats |
| `context_share` | 0.1–0.9 | Most of the model's window earlier messages may use |
| `picture_maker`, `clip_maker` | `built_in`, `comfyui:<name>` | What makes new pictures and clips: the built-in engine or a saved ComfyUI workflow (contract 1.179). Empty is the Admin's choice (`use_for` on the workflow), as is a workflow that isn't saved any more |
| `fallback` | `off`, `wait` | `off` shows a failure instead of answering on another model; `wait` waits up to an hour for the chosen model and tries it again, for chats and automations (contract 1.180) |
| `deliberate` | `never`, `always`, `auto` | Whether answers are drafted independently and compared (#459, [deliberate.md](deliberate.md)). Empty is `never`; `auto` behaves like `never` until the quality run shows where it helps. With `always`, the turn's answer and two more drafts (roles `drafter:2` and `drafter:3`, at temperatures 0.6 and 0.9, on other computers when there are any, without tools) are compared by their short final answers: when most agree, that draft is kept. When they disagree, or the answers are too long to compare, each draft is checked by the next drafter (structured `{claims, disagreements, likely_errors}`, at most 700 tokens), and a judge writes the answer from the drafts and the checks, saying where they still disagree (the profile's `judge` model, else its `reviewer`, else the answering model; at most 2,048 tokens). If that fails, the turn's own answer stands. The answer's meta gains `deliberation` (`outcome`: `agreed`, `majority`, `disagreed`, or `long`; `final`; `drafts` with `role`, `model_id`, `node_id`, `node_name`, `final`, `text`, `chosen`, `failed`; `critiques` with `draft`, `critic`, `claims`, `disagreements`, `likely_errors`, `failed`; and `judge` with `role`, `model_id`, `node_id`, `node_name` when it wrote the answer), its steps say how it went, and `deliberate.draft`, `deliberate.critique`, and `deliberate.done` events report it as it runs. Small talk, answers that must be JSON, answers about pictures, and Team profiles aren't deliberated |
| `fallback_models` | up to 8 model ids | Tried in order when the answering model fails, before Toskar picks another installed model |
| `retries` | 1–3 | Tries after a model fails before showing anything (default 1). Each try first runs the same model on another online computer that has it, then another model |
| `timeout_seconds` | 10–3600 | Stops a turn that runs longer; the answer so far is kept and says it reached the time limit |
| `swarm` | `{mode, models, agents, tokens, minutes}` | A swarm's controls ([Swarms](#swarms), contract 1.88): `mode` `split` or `race` (empty is `split`), `models` a race's models in order, which a split's agents take in turn (up to 8), `agents` 2–8, `tokens` 10,000–4,000,000, `minutes` 1–240 |

Invalid values are refused with 400. In advanced mode, the profile editor has an Orchestration section, alongside model roles, tools, knowledge, and placement.

A profile's `roles` assign models, and optionally computers, to these roles. A role without a model uses the model the chat chose, or Auto's pick.

| Role | Used for |
| --- | --- |
| `assistant` | Writing the answer (the primary model) |
| `fast` | Quick questions, when the chat is on Auto |
| `coding` | Coding requests, when the chat is on Auto |
| `planner` | Splitting a request into parts |
| `worker` | Each part of a plan. With the Team strategy or a worker model, each part gets its own slot (`worker:1`, `worker:2`, …) that Norn can place on another computer, and parts on different computers are written at the same time |
| `reviewer` | Checking the answer |
| `agent` | A swarm's agents (`agent:1`, `agent:2`, …), each placed on its own. A race uses `orchestration.swarm.models` in order instead |

A profile's `node_policy` holds its placement rules:

| Field | Values | Effect |
| --- | --- | --- |
| `mode` | `automatic`, `prefer_local`, `manual` | Where roles run by default; `manual` relies on role pins |
| `preferred_nodes` | computer ids | Favored when they have the model |
| `denied_nodes` | computer ids | Never used |
| `remote` | `off` | Every turn stays on this computer |

A computer cannot be both preferred and denied. A role pinned to a computer still follows its pin; a worker slot such as `worker:2` follows the `worker` role's pin.

`orchestrator_id` is `simple` for every profile. A profile sent with the older `team` orchestrator, or with the role names `coordinator` and `researcher`, is stored with the Team strategy and the roles `planner` and `assistant`. Profiles saved by older versions are migrated the same way at startup.

## Structured results

Structured results are checked the same way elsewhere:
- **Tool arguments:** they are checked against each tool's schema before the tool runs. Safe repairs are made, such as `"7"` for a whole number, or JSON data where text is expected. A call with an argument of the wrong type is refused with `kind` `invalid`, naming the argument, so the model can call again.
- **Automations:** a condition automation's result must end with the JSON its condition reads: `{"price": number}` for a threshold, or `{"significant": boolean}`. A threshold's optional `currency` (ISO 4217, such as `EUR`; omitted means `USD`) is the currency the run reports the price in, so the numbers compare as they are. That JSON is read with the same repairs. When it is missing or wrong, the model is asked once to supply it from its own answer. Notices show the prose, never the JSON.

## Capability inventory

The capability inventory lists what exists right now:
- `models` (with the computers they are on and whether they are running), `nodes` (online, memory, whether they can train), and `tools` from every source (built in, connected services, MCP), enabled or not;
- `connectors`, `providers` (runtimes and MCP tool sources, with health), and stored `artifacts`;
- `abilities`, each with `available`, the tools or models it comes `via`, and a `note` saying how it works or what would make it possible. Abilities are worked out from tools and models by what they do, so a new MCP tool that sends email counts as email without code.

A chat question about what Toskar can do, such as "Can you generate an image?", "Do you have access to my email?", or "Which computer can run Qwen 2.5 14B?", gets the matching facts as trusted instructions. The model answers from them instead of guessing, and the answer's steps say so. In the app, Diagnostics shows the same list.

Three behaviors come from the quality test set (`tests/quality`):
- **Plain questions:** a plain question is answered without tools; the message must ask for a search, a file, a command, and so on.
- **Capability questions:** a short question about what Toskar can do is answered straight from the capability inventory, without a model.
- **False claims:** an answer that says it changed something, when no tool that changes things ran, gets the notice "Nothing was changed: no tool ran to do this, whatever the answer says."

**Questions about Toskar.** The user guide (`docs/user-guide/guide.json`) ships inside the daemon. A question about Toskar itself, one that names it or its screens, or one that matches the guide's own words strongly, gets up to four matching guide passages (about 3,000 characters) in the turn's instructions, and the model is told to answer from them, name screens as they do, and say when they don't cover the question. The answer's steps say which sections it read. Questions about anything else get nothing added. A short how-to question about MCP is answered directly, without a model.

## Caches

Every cache declares its policy: `key`, `ttl`, `invalidation`, `scope`, and `privacy` (`public` or `personal`). Secret data, such as credentials, is never cached; a cache that would hold it is refused when it is created.

| Cache | Key | Kept | Cleared when | Privacy |
| --- | --- | --- | --- | --- |
| `web_search` | the query, in lower case | 15 min | age; run records deleted | personal |
| `web_pages` | the page address | 30 min | age; run records deleted | personal |
| `capabilities` | one inventory snapshot | 30 s | a model downloads, loads, or unloads; a computer pairs or goes on- or offline; a tool is turned on or off | public |
| `model_search` | Hugging Face search text and limit | 5 min | age | public |
| `model_store` | the store listing's sort and search | 1 hour | age | public |
| `quality_results` | one list | 1 hour | age | public |
| `knowledge_index` | source and passage (on disk) | until invalidated | files change; reindex; source removed | personal |

A repeat web search or page read is answered from the cache. The tool does not run, nothing leaves this computer (so no egress record is written), and the run trace counts it in `cache_hits`. In-memory caches are bounded, dropping the least recently used entry first, and can be cleared one at a time. "Delete run records now" also clears every personal in-memory cache.

## Client contract

The desktop app, mobile apps, and other clients read a versioned contract: events, run traces, answers with their citations, steps, and files, artifacts, notifications, and egress records. The version is `major.minor`, now `1.63`, which `api/openapi.yaml`'s `info.version` follows (1.1 added `repeat_count` to notifications; 1.2 added `setup` to answers, an offer to install what a request needed; 1.3 added stable error codes to chat streams; 1.4 added `message` to notifications, their title and body as catalog keys; 1.5 added `error_code` and `error_details` to run traces; 1.6 added `context` to answers, the context gauge; 1.7 added `backend` and `device` to the models in a run; 1.8 added them to answers; 1.9 added `artifact_id` to file citations, the chat file a source names, so a client can offer it for download; 1.10 added `automation` to answers, an automation a chat drafted for the person to confirm; 1.11 added `automation_run`, marking a result an automation posted to its chat; 1.12 added `slow` and `tight_memory` to setup offers; 1.13 added `expires_at` to artifacts, when a file that belongs to no chat is removed; 1.14 added `remote` and `free_bytes` to setup offers, a paired computer to set it up on; 1.15 added `encryption` to computers, whether traffic to a paired one is encrypted; 1.16 added `topics` to profiles, the topic controls that keep an assistant on its subject; 1.17 added `topic` to run traces, what an Enforce profile's topic check found; 1.18 added `web_sites` and `web_keywords` to topic controls, the web limit; 1.19 added `parent_id` and `versions` to messages, for retrying and editing; 1.20 added `remote_access_enabled`, `remote_access_port`, and `remote_access_address` to settings, access from anywhere; 1.21 added `remote_access_port_mapping`; 1.22 added `remote_access_relay` and `remote_access_relay_enrolled`, an organization's own relay; 1.23 added `deliberation` to answers, the drafts Deliberate compared and its outcome; 1.24 added its `critiques` and `judge`; 1.25 added `POST /conversations/delete`, deleting several chats at once, and its answer, `ConversationsDeleted`; … 1.56 named the chat answer and its stream's events, `ChatAnswer`, `ChatToken`, and `ChatDone`, and added `cached_tokens` to their metrics; 1.57 added `routes` to API key permissions, a key for chat only, and `permissions` and `preset` to creating a key; 1.58 added `finish_reason` and `reasoning_tokens` to generation metrics, and `created`, `usage`, a real `finish_reason`, a unique `id`, `stream_options.include_usage`, and OpenAI's error shape to `/v1/chat/completions`; 1.59 added `fallback` to its `toskar` object: a request that names a model gets that model or an error; 1.60 added `none` to `reasoning_effort`, answering without thinking; 1.61 added `thinking` to `POST /chat`, the same for a chat; 1.62 added `GET /diagnostics/prompt-cache` and its answer, `PromptCache`; 1.63 added `thinks` to model capabilities, a model that thinks before it answers).
- **Which request:** every response has an `X-Request-Id` header, the one the client sent or a new one. Events the request caused have it as `request_id`, and so do its lines in `daemon.log` (contract 1.199, #71).
- **Where it appears:** every event has `contract`, and so do answer metadata and run traces. Metadata saved before the contract existed has no `contract` and reads as 1.0. Every response carries the `Toskar-Contract` header, and the same value as `Yggdrasil-Contract`, its name from before the rename, and `GET /api/v1/version` has `contract` (`version`, `major`).
- **Minor versions** add fields or event types. Clients ignore what they do not know, so an older client keeps working.
- **Major versions** remove something or change its meaning. A client may send `Toskar-Client-Contract: 1.0`, or `Yggdrasil-Client-Contract: 1.0`, which every version accepts; when both are sent, `Toskar-Client-Contract` wins. A client built for another major version gets 426 with code `CONTRACT_MISMATCH`, and the message says whether to update the app or Toskar. A client that sends no header is served as before.
- **Compatibility test:** `tests/contract` records the contract's fields. It fails when one is removed or renamed within a major version, and when one is added without a minor version bump (`UPDATE_CONTRACT=1 go test ./tests/contract` records the new fields).

## Errors

An error is `{"error": {"code", "message", "details"}}`. `code` is stable, such as `MODEL_NOT_INSTALLED` or `MEMORY_LOOKS_SECRET`, and `details` has the values its message needs, such as `model_id`. Clients show text for the code from the catalog, `i18n/locales/<language>/errors.json`, in the App language; `message` is the English text, for logs, Diagnostics, and codes a client does not know yet. A code keeps its meaning, and a more specific code may replace a general one such as `BAD_REQUEST` or `INSTALL_FAILED`. Every code Toskar sends has English text in `errors.json`, and a test checks it. Records that keep a failure for people to read carry its code beside its text (contract 1.36): `error_code` and `error_details` on automation runs, automation previews, knowledge sources, and tasks, `last_error_code` and `last_error_details` on automations, and the same fields on the `model.download.failed` and `task.failed` events. A failure without a code of its own gets one for where it happened: `AUTOMATION_FAILED`, `AUTOMATION_INTERRUPTED`, `KNOWLEDGE_SYNC_FAILED`, `INSTALL_FAILED`, `TASK_FAILED`, `TASK_INTERRUPTED`, or `CHAT_FAILED`. Paired computers answer each other's failed requests with the same error and its code when the request asks for `application/json`, and with the text alone otherwise, as computers from before codes expect; media setup and remote training add `code` and `details` beside their `error` text. A computer passes another's code on, so an error that happened on the computer running a model reaches the app with its own code. An `/api/` or `/v1/` path no route takes answers `ROUTE_NOT_FOUND` (404), or `METHOD_NOT_ALLOWED` (405) when the path takes another method, with the request in `details.route`, also when the service serves the web UI.

`OFFLINE` (#965, contract 1.92) is any request that needed the internet while this computer couldn't reach it: a name that couldn't be looked up, or no route to the network. It replaces the code the request would otherwise answer with, such as `BROWSE_FAILED` or `NEWS_UNAVAILABLE`, and `message` names the host. Show it as being offline, not as a fault to diagnose.

A chat that fails while streaming sends `event: error_code` with the same `code`, `message`, and `details`, then `event: error` with the text, as before. Chat errors are recognized in core, once: `NO_MODEL_INSTALLED`, `NO_MODEL_ASSIGNED`, `MODEL_NOT_INSTALLED`, `RUNTIME_NOT_INSTALLED`, `CONTEXT_TOO_LONG`, `OUT_OF_MEMORY`, `COMPUTER_OFFLINE`, `CONNECTION_LOST`, `RUNTIME_ERROR`, and `MODEL_UNHEALTHY`, whose `error` text is the model's failure as JSON. An error with its own code keeps it, and any other is `CHAT_FAILED`, so every `event: error` follows an `event: error_code`. Every stream ends with `event: done` or `event: error`; a stream that closes without either was cut off, and the web app says so (`REPLY_INTERRUPTED`).

## Events

`GET /api/v1/events` is a server-sent event stream. Each event has `type`, `payload`, a timestamp, and `contract`. Clients should ignore types they do not know. Each person hears only their own chats, tasks, tool calls, memories, automations, and notifications (`chat.*`, `task.*`, `tool.*`, `agent.*`, `plan.*`, `orchestration.*`, `memory.*`, `automation.*`, `notification.*`, `artifact.*`, `swarm.*`); events about the computers and models go to everyone (#206).

| Type | Sent when |
| --- | --- |
| `chat.token` | A piece of an answer is written |
| `chat.complete`, `chat.error`, `chat.stopped` | A turn finishes, fails, or is stopped. `chat.complete` carries the answer's `meta` and `context`. |
| `chat.model_routed` | A model is chosen for a turn, with `reason`, and `fallback: true` after a failure |
| `chat.links_checked` | With `check_links` on, an answer's links were checked after it was saved (#209, contract 1.97): `conversation_id`, `message_id`, `dead`, and `unknown`. The saved answer's `meta.link_check` has the same, and `meta.notice` names the dead links when it had no other notice |
| `chat.waking` | A sleeping computer is being woken to answer (#1362): `node_id`, `node_name`, and `state`, which is `waking`, then `awake` or `failed` |
| `chat.waiting_for_model` | A turn that keeps to its model waits for it (contract 1.180): `model_id`, `model_name`, `state`, which is `waiting`, then `done`, and `behind`, the names of the models it waits for, empty after a failure that's tried again |
| `chat.effort`, `chat.lookup`, `chat.verifying`, `chat.making_file`, `chat.making_media`, `chat.summarized` | Effort is set, the web is looked up first, figures are being checked, a requested file is being made, a requested picture or clip is being made (`kind` is `image`, `edit`, or `video`), or older messages were summarized |
| `plan.created`, `plan.step` | A request with several parts is planned, and each part runs |
| `verify.action`, `verify.done`, `verify.code`, `verify.consistency` | The answer checks: figures, claimed actions, code, and contradictions |
| `tool.requested`, `tool.started`, `tool.completed`, `tool.failed`, `tool.parsed` | A tool call waits for approval, runs, finishes, fails (with `kind`), or is read from text. On `tool.requested`, `always_asks` says no earlier answer covers this command, so don't offer to allow it for the session (`allow_session` is ignored), and `cant_undo` says it can't be undone |
| `tool.completed` `exit` | A command that ended with a nonzero exit code says which (#1017, contract 1.84). |
| `tool.decided` | A waiting tool was answered, from any app (#1017, contract 1.86): `request_id`, `tool_id`, `allow`, `conversation_id`, and a swarm agent's `swarm_id`. An app showing that question can put it away. |
| `tool.requested` `swarm_id`, `agent` | A swarm agent's question says which swarm and agent asks (#1135, contract 1.88): `swarm_id`, `agent` (such as "Agent 2: Reviews"), and `agent_number`. |
| `tool.output` | What a command in a task has written so far (#1017, contract 1.83): `text`, sent about five times a second, which can stop partway through a line and hold terminal control codes. Ordinary chats don't send it. |
| `knowledge.retrieved`, `knowledge.failed` | Knowledge passages are added to a turn, or the search fails |
| `memory.saved`, `memory.deleted` | A memory is saved or forgotten from a chat |
| `orchestration.role` | A planner, worker, or reviewer starts, with the computer it runs on |
| `plan.planner`, `answer.reviewed` | The planner split a request (`parts`); the reviewer checked an answer (`changed`) |
| `deliberate.draft`, `deliberate.critique`, `deliberate.done` | Deliberate (#459): a draft starts (`status: running`) and finishes (`done` or `failed`, with `final`, `text`, and `chosen`), with `index`, `role`, and `node_id`; a draft is checked (`draft`, `critic`, `claims`, `disagreements`, `likely_errors`, `failed`); the drafts are settled (`drafts`, `agreeing`, `outcome`, `final`, and either `chosen` or `judged` with `judge_role` and `judge_node`) |
| `swarm.started`, `swarm.agent.started`, `swarm.agent.progress`, `swarm.agent.finished`, `swarm.merging`, `swarm.finished` | A swarm (#1135, contract 1.88), each with `swarm_id` and the coordinator chat's `conversation_id`: it starts (`mode`, `budget`, and `agents`, each with `agent`, `conversation_id`, `part`, `role`, `model`, `node_id`, and `status` `running` or `queued`); an agent starts (`agent`, `agent_conversation_id`, `node_id`, `model`); an agent calls a tool (`agent`, `step`, `tool`, `summary`); an agent finishes (`agent`, `agent_conversation_id`, `status` `done`, `failed`, `stopped`, or `out_of_budget`, `summary`, `tokens`, `seconds`); the answers are merged (`mode`, `agents`), or in a task each branch is (`agent`, `branch`, and a `conflict` with `agent`, `branch`, and `files` when it couldn't be); and it ends (`status`, `winner` for a race, `tokens`, `seconds`) |
| `swarm.note` | A swarm asked for ran as one agent, with `reason` (`oneAtATime`, `onePart`, `oneModel`, `noChat`, `noFolder`, or `raceNeedsGit`), or its agents took turns in a folder that isn't in Git (`notGit`), and `note`, the line in English; the answer says it in the person's language |
| `task.created`, `task.started`, `task.completed`, `task.failed` | An orchestration task changes state |
| `scheduler.placement` | Norn places work on a computer |
| `work.waiting` | Work waits for higher-priority work, with `class`, `label`, and `reason` |
| `automation.started`, `automation.completed`, `automation.failed` | An automation runs. `automation.completed` lists skipped tools in `skipped`. |
| `notification.created` | A notification is stored |
| `notification.desktop` | A desktop notice for the desktop app to post, with `id`, `severity`, `title`, `body` (in the App language), and `link`. Sent only when the daemon runs with `TOSKAR_DESKTOP_NOTIFICATIONS=shell`; otherwise the daemon posts desktop notices itself. |
| `model.download.started`, `.progress`, `.completed`, `.failed` | A model downloads |
| `model.load.started`, `model.load.completed`, `model.unloaded` | A turn is about to use a model, it is ready, or the idle sweeper unloads it. `model.load.started` carries `model_id`, `model_name`, `node_id`, `node_name`, `role`, and the chat's `conversation_id`. When this computer runs the model, `cold` says whether it has to load first. `expected_ms`, the median of its recent loads on that computer, is there when it loads and has loaded before, so a device can say "Loading Qwen 2.5 7B on Office, about 20 s" (#498). |
| `model.health.degraded`, `model.health.failed` | A loaded model stops answering health checks. Health and `model.cleanup.*` events carry `reason`, `exit_code` when the process exited, `stderr_tail` (the last 800 characters it wrote) and `last_probe` (the last health probe's error) when known (#9). |
| `model.cleanup.started`, `.completed`, `.failed` | Model files are removed |
| `node.discovered`, `node.online`, `node.offline`, `node.paired` | Another computer is found, comes online, goes offline, or pairs |
| `training.job`, `training.eval`, `training.deployed` | A training job changes, an evaluation runs, or an AI is deployed |
| `training.export.completed`, `training.export.failed` | A GGUF export finishes or fails |

## OpenAI-compatible API

Implemented routes:

| Method | Path |
| --- | --- |
| GET | `/v1/models` |
| POST | `/v1/chat/completions` |
| POST | `/v1/completions` |

The sections below cover the others: `/v1/messages`, `/v1/responses`, `/v1/embeddings`, and `/v1/audio`. Image generation has no `/v1` route.

### `GET /v1/models`

Returns `auto` and profiles, not raw files on disk:

```json
{
  "object": "list",
  "data": [
    {"id": "auto", "object": "model", "owned_by": "yggdrasil"},
    {"id": "profile:general-assistant", "object": "model", "owned_by": "yggdrasil"}
  ]
}
```

Built-in profile ids include `general-assistant`, `programming`, and `research`. A profile whose strategy is swarm is listed as `swarm:<id>` too ([Swarms from editor agents](#swarms-from-editor-agents-1135)). `owned_by` stays `yggdrasil` for contract 1.x, since clients may match on it.

A key that may drive models directly also sees `raw:<model id>` for each installed model, and so does a request on this computer without a key. A new key doesn't get that until an Admin turns on its `raw` permission in Settings › API keys, and asking for a `raw:` id without it answers `403 RAW_NOT_ALLOWED`. That's on purpose: a raw model skips the profile's tools, checks, and topic limits, so it's given key by key (#1450). The integration guides say when an app needs it.

### `POST /v1/chat/completions`

```json
{
  "model": "profile:general-assistant",
  "messages": [{"role": "user", "content": "Hello"}],
  "stream": false
}
```

`model` may be `profile:<id>`, `auto`, or a bare id. A bare id is used as a profile id when that profile exists, and otherwise as a model override. `auto` picks an installed model for each request, as in chat.

The API gets the same assistant as chat: planning, web look-ups, connected services, answer checks, personalization, and specialized AIs.
- **Messages:** the whole `messages` array is used. The last `user` message is the turn, and earlier `user` and `assistant` messages are its history. `system` (and `developer`) messages are the calling app's instructions. They cannot change what tools may do.
- **Effort:** `reasoning_effort` maps to effort. `minimal` and `low` give Fast, `medium` gives Balanced, and `high` gives Thorough. `none` gives Fast, and a reasoning model (DeepSeek R1's distills, Qwen 3) answers without thinking first: much faster, for questions that don't need it (#840). Toskar turns the model's thinking off with its chat template's switch where it has one, and otherwise a thinking budget of none; a model that doesn't think is unaffected. Some reasoning models in the catalog, such as Qwen 3.5, answer first by default, because a long think leaves a small model's window no room for the answer (#593); any other `reasoning_effort` asks them to think. What each one does, and other ways to get more careful answers, are in the user guide's Get more careful answers.
- **Reasoning:** with `"include_reasoning": true`, a reasoning model's thinking comes back as `reasoning_content`: on the message, or streamed as deltas before the answer (#701, as OpenRouter's `include_reasoning` and llama.cpp's field name). Without it, only the answer is sent.
- **Sampling:** `temperature` (0 to 2; 0 gives the same most likely answer every time) and `max_tokens` (or `max_completion_tokens`) apply to the model calls that write the answer, on this computer, a paired one, or an external server. Planning, look-ups, and answer checks keep their own settings, so a small `max_tokens` doesn't cut them short. Left out, the model's defaults stand. Out of range is `400 INVALID_REQUEST`.
- **Seed and sampler (#839, contract 1.93):** `seed` (0 or more), `top_p` and `min_p` (0 to 1), and `top_k` (0 or more) go to the same calls, and `POST /chat` takes them too, with `temperature`. Unset or 0, the model's own setting stands, and without a seed each answer is drawn afresh. The same seed and settings usually repeat an answer from one model on one computer, also with several requests at once: in a check on Qwen 3.5 4B, a seeded request gave the same answer three times in a row and three times at once, and another seed a different one. It isn't a promise. Guessing ahead and batching change the arithmetic slightly, and in raw mode a new prompt's first few answers differed before they settled. A paired computer on an older Toskar ignores them.
- **Penalties (#454, contract 1.205):** `frequency_penalty` and `presence_penalty` (-2 to 2) make words the answer has already used less likely, and go to the same calls. `stop` isn't used here: name a model as `raw:<model id>` for that.
- **Fitting the model's window (#840):** a request that names a model is checked before it runs, against the window it runs with on this computer, or starts with when it isn't running: Auto's, or the size chosen for it (#962). A request that needs more first gets a bigger window where one fits, as `toskar.context_window` says. When `max_tokens` alone is as large as the model's context window, or the messages (estimated) and `max_tokens` together are larger, it answers `400` with code `CONTEXT_TOO_LONG` and `param` naming the field to change, `max_tokens` or `messages`, without starting the model. Only what's clearly too long is refused, since the messages are estimated, and a model whose window isn't known, such as one on the external server, and `auto` and profiles, aren't checked. A conversation that still overflows while the answer runs also answers `400 CONTEXT_TOO_LONG`, streamed or not.
- **Errors while answering:** a chat that fails answers with its stable code, as chat streams do (`CONTEXT_TOO_LONG`, `OUT_OF_MEMORY`, `COMPUTER_OFFLINE`, and the rest), and `CHAT_FAILED` only for an error Toskar doesn't recognize. The status is `500`, except `400` for `CONTEXT_TOO_LONG`.
- **Room for the answer (#840):** when earlier messages are kept, Toskar leaves the answer room in the model's window: what `max_tokens` asks for, or else a sixteenth of the window (512 to 4,096 tokens), or a quarter (2,048 to 16,384) for a model that thinks before answering, unless `reasoning_effort` is `none`. It's never more than half the window.

The optional `toskar` object holds the assistant's own controls. Its name from before the rename, `yggdrasil`, works too; when a request sends both, `toskar` wins.

```json
{
  "model": "auto",
  "messages": [{"role": "user", "content": "What did we decide about the release?"}],
  "toskar": {
    "memory": true,
    "knowledge": true,
    "knowledge_sources": ["<mimir source id>"],
    "tools": ["internet.search", "internet.open"],
    "effort": "thorough",
    "placement": "local",
    "progress": true
  }
}
```

| Field | Meaning |
| --- | --- |
| `memory` | Use the person's memories. API requests use them only when they ask, unless the key says otherwise. "Remember that …" saves a memory only when memory is on for the request. |
| `knowledge` | Use the profile's connected knowledge. `knowledge_sources` adds sources. |
| `tools` | Narrow the profile's tools to these ids. A request can never add a tool or loosen a policy. |
| `effort` | `auto`, `fast`, `balanced`, or `thorough`; it takes precedence over `reasoning_effort`. |
| `placement` | `local` or `automatic`. |
| `fallback` | When the model the request names can't answer, such as one that fails to load, let another installed model answer instead. Off unless set: a request that names a model gets that model, or an error saying why, never another model's answer unsaid (#871). `auto` and profiles always fall back, and say so in `notice`. The same model on another computer may still answer. |
| `context_window` | The least context window, in tokens, the request wants the named model to run with, such as a coding agent's before its first long request (#962). When the model runs with less on this computer, it starts again with the smallest size that holds it, up to the model's own window, at which it still fits (Tight at worst). When none does, the request answers `400 CONTEXT_TOO_LONG` with `param` `toskar.context_window` (contract 1.70). A request that doesn't set it gets the same for its messages and `max_tokens` (2,048 for the answer when it leaves `max_tokens` out). |
| `progress` | With `"stream": true`, progress and tool activity arrive as chunks with an empty `delta` and a `toskar.event`, such as `{"type": "tool.started", "tool_id": "internet.search"}`. Before `[DONE]`, a last such chunk carries `toskar.sources`, `steps`, `notice`, and `files`. Each chunk has the same object as `yggdrasil` too, for clients written before the rename. Clients that ignore unknown fields see a plain OpenAI stream. |

`response_format` asks for JSON:
- **Types:** `{"type": "json_object"}`, or `{"type": "json_schema", "json_schema": {"schema": {...}}}` with a JSON Schema (draft 2020-12 unless it says another). The schema is used whole (#831): llama.cpp builds the answer's grammar from it as sent, so `anyOf`, `$ref` to its own `$defs`, `additionalProperties`, bounds, `pattern`, and `const` hold, and the answer is checked against every keyword. A schema that isn't valid JSON Schema, refers to anything outside itself, or is over 64 KB is refused with `400 INVALID_RESPONSE_FORMAT` saying why. A reasoning model thinks first; the grammar applies to the answer after its thinking.
- **Constrained output:** the model is told the shape, and the schema goes with the request: llama.cpp, on this computer or a paired one, constrains the reply to it with a grammar, and an external OpenAI-compatible server gets it as `response_format` `json_schema`, which llama-server, vLLM, and OpenAI honor (#865). A server that turns it down is asked again without it. Such a turn is one reply: the web look-up still runs first, but there is no plan, tool call, file, or figure check.
- **Repairs:** the answer's JSON is found (fenced or not) and safely repaired: trailing commas, curly quotes, `"$1,299"` for a number, `"yes"` for a boolean.
- **Retry:** an answer that still does not fit is asked for once more, with the problems named.
- **Result:** the response content is compact JSON. When nothing fits, the request fails with 422 and lists the problems. A streamed request gets the JSON as one chunk.

A non-streaming response has a `toskar` object, and the same object as `yggdrasil`, with the answer's `sources`, `steps`, `notice`, and `files` when there are any.

Pictures in the last user message, as `image_url` parts, are shown to a model that can see, as pictures attached in the chat are (#830): the same choice of model, the same limits, and with no vision model, the model is told it can't see the picture and `toskar.notice` says so. A picture is a `data:` URL (`data:image/png;base64,…`), or an `http(s)` URL that Toskar fetches from the internet only, never this computer or its network, within 20 seconds and 25 MB. Anything else, or a URL that isn't a picture, is `400 INVALID_IMAGE`. The pictures are kept only while the answer is written. Pictures in earlier messages aren't shown.

Each API key has `permissions` that a request can only narrow:
- `memory` and `knowledge` are `never`, `on_request`, or `always`. The defaults are `on_request` for memory and `always` for knowledge.
- `tools` is `profile` (the default), `read_only`, or `none`.
- `placement` (true by default) lets a request choose where it runs.
- `profile` pins the key to one profile (#345; empty by default). Every request with the key answers with that profile and its topic controls: on `/v1/chat/completions` (`model` may be only `profile:<id>`, the bare id, `auto`, or left out), over MCP, and on `POST /api/v1/chat` and `POST /api/v1/tasks` (`profile_id` may be only that profile, and `model_id` only `auto` or empty). Naming another profile or a model returns `403 PROFILE_PINNED`, and `GET /v1/models` lists only that profile. A key can be pinned only to a profile that exists; if the profile is deleted later, the key's requests fail rather than fall back to another.
- `routes` set to `chat` makes a key that only asks (#455): it reaches `POST /v1/chat/completions`, `POST /v1/completions`, and `GET /v1/models`, which save no conversation, and `GET /api/v1/health` and `/api/v1/version`. Anything else returns `403 KEY_CHAT_ONLY`. Empty, the default, reaches whatever the key's person may.

A key for a CI job is made with `{"name": "…", "preset": "ci"}` on `POST /api/v1/api-keys`, or **For a CI job** in Settings › API keys: chat only, with memory, knowledge, and tools `never` and `none`, and no choice of placement. What a job sends, such as an issue's text or a build log, can then neither reach a person's memories and knowledge nor make a tool do anything. `toskarctl ask` ([Command line](cli.md#ask)) works with it. `permissions` on the same request sets any other permissions from the start.

Asking for something a key does not allow returns 403 and says what was refused. Change a key's permissions with `PUT /api/v1/api-keys/{id}/permissions` or in Settings › API keys; rotating a key keeps them. When the API listens beyond this computer, every request from another machine needs a key, so its limits always apply there. On this computer a key is optional; its limits apply when the app sends it, and a request without one gets the defaults.

Every response has its own `id` (`chatcmpl-` and 24 hex characters, the same on every chunk of a stream), `created`, the Unix time it was made, and `usage` (#832): `prompt_tokens`, `completion_tokens`, `total_tokens`, `prompt_tokens_details.cached_tokens` (prompt tokens reused from the model's cache), and `completion_tokens_details.reasoning_tokens` (tokens a reasoning model spent thinking). `finish_reason` is `length` when the answer reached its token limit, so a cut-short answer isn't taken for a whole one, and `stop` otherwise. With `response_format`, `usage` counts both calls when the answer was asked for again.

Errors have OpenAI's shape, with Toskar's stable code as `code`:

```json
{"error": {"message": "the schema is not valid JSON Schema: …", "type": "invalid_request_error", "param": "response_format", "code": "INVALID_RESPONSE_FORMAT"}}
```

`type` is `authentication_error` (401), `permission_error` (403), `rate_limit_error` (429), `server_error` (5xx), or `invalid_request_error`. `param` names the request field an error is about, when there is one.

### Streaming

`"stream": true` responds with `Content-Type: text/event-stream`. Each event is `data: {json}` and the stream ends with `data: [DONE]`. The last chunk with a choice carries `finish_reason`. With `"stream_options": {"include_usage": true}`, one more chunk before `[DONE]` has empty `choices` and the `usage`. An error after the stream has started is sent as an `{"error": {...}}` event, then `[DONE]`.

The assistant's answer streams as it's written, as chat in the app shows it (#1450). An OpenAI stream can't take text back, so where the app replaces what it showed, the stream adds to it: a sentence written before a tool call stays and the answer follows after a blank line, and an answer a check corrects is followed by the corrected one. A response that isn't streamed has only the last version. With `response_format`, the JSON still comes as one chunk.

### Known differences

These are for the assistant. A raw request (below) has none of them.

- `tool` messages and assistant `tool_calls` in the history are skipped.
- Tool definitions in the OpenAI request are not passed through, unless the key may drive models directly: then a request with its own `tools`, or with tool turns in its conversation, asking for `auto`, a profile, or a model's id, goes to the model that turn would use as a raw request does (below), so the app gets its `tool_calls`, streamed when it asks (#1450). That model is the one named when it's installed here, else the profile's assistant model, the default profile's for `auto`, else the model used last. The answer keeps the name asked for. Otherwise tool use is controlled by the Toskar profile.
- `finish_reason` is `stop` or `length`: `content_filter` and `tool_calls` aren't sent.
- A model must already be installed and startable. The HTTP call does not download one for you.

Examples that match this behavior are in [examples/](../examples/).

### Raw models, for coding agents (#843)

Coding agents and editors run their own tools: they send `tools`, expect `tool_calls` back, and send the results as `tool` messages. `"model": "raw:<model id>"` gives them the model itself, without Toskar's assistant:

- **As sent:** the request goes to the model's llama-server unchanged (`messages` with `tool` turns and assistant `tool_calls`, `tools`, `tool_choice`, `stop`, `logprobs`, `response_format`, sampling, and the rest), less the `toskar` object. The answer comes back as llama-server gives it, streamed or not, with `tool_calls` and `finish_reason: tool_calls`, and `model` set to `raw:<model id>`. There is no memory, knowledge, look-up, plan, answer check, or run log.
- **Where:** a chat model installed on this computer, started if it isn't running. A paired computer's models aren't reachable this way. The window is sized as for other requests that name a model (#962): one that needs more than the model runs with raises it where a size fits, and `toskar.context_window` asks up front. Otherwise it answers `400 CONTEXT_TOO_LONG`. A model that isn't here answers `404 MODEL_NOT_FOUND`.
- **Who:** a key with the `raw` permission (contract 1.71), which only Admins can give, in Settings › API keys, under the key's permissions. A key pinned to a profile can't have it. A request on this computer without a key has it, as the Owner's. Any other request answers `403 RAW_NOT_ALLOWED`.
- **Never skipped (#965):** Toskar runs none of the agent's tools: approving them is the agent's, with its own user. Nothing Toskar keeps is added to the request, such as memories, knowledge, or anyone's chats. Raw routes aren't reachable through access from anywhere, even with a device's key, and a website in a browser on this computer is refused without a key. The model still starts only where it fits in memory. A Spread request sent to a paired computer is listed in What left this computer, and is encrypted unless the Computers page marks that computer Not encrypted.
- **Listed:** `GET /v1/models` lists `raw:<model id>` for each chat model installed here, for a key that may use them.
- **Many tools (#843):** an agent can send more tool definitions than a local model's window holds, such as one with MCP servers. When a raw request's tools take more than a quarter of the model's window, the model gets only the tools most likely to be wanted, within that quarter. Those are the tools the conversation already called, then those sharing the most words with the latest request, then the agent's own order. It also gets `tools_search`, which finds the rest by what they do. Toskar answers `tools_search` itself, adds up to five matching tools, and asks the model again, up to three times. The agent only sees the answer, with calls to its own tools. Such an answer isn't streamed token by token: it comes whole, in the format the request asked for, streamed or not. `usage` counts every round. Only up to 8,192 tokens of tools count toward sizing the window, so a long tool list doesn't make a request too long for the model. The same holds for `/v1/messages` and `/v1/responses`.

### Text completions, for autocomplete (#1119)

`POST /v1/completions` is OpenAI's older text completion, which editors use for autocomplete (contract 1.172). It's always raw: `model` is `raw:<model id>`, with the same permission and window sizing as above. The model goes on from `prompt` as it is, with no chat template.

- **Fill in the middle:** with a `suffix`, the model writes what belongs between `prompt` and `suffix`. Toskar puts the model's own tokens around the two parts, through llama-server's `/infill`, which keeps the text nearest the gap when they're long. A model has to be made for it, such as Qwen 2.5 Coder: its entry in `GET /v1/models` has `"fill_in_the_middle": true`. Any other answers `400 FIM_NOT_SUPPORTED`. An editor that puts the tokens in `prompt` itself, as Continue does, sends no `suffix`, and that works too.
- **Takes:** `prompt` (a string, or a list with one), `suffix`, `max_tokens` (256 when left out), `temperature`, `top_p`, `stop`, `seed`, `stream`, and `stream_options.include_usage`. One completion at a time: `n` and `best_of` above 1 are refused.
- **Answers:** OpenAI's `text_completion`, with `finish_reason` `stop` or `length`, and `usage`.

```bash
curl http://127.0.0.1:7331/v1/completions -H "Content-Type: application/json" \
  -d '{"model": "raw:qwen2.5-coder-1.5b-q4", "prompt": "func add(a, b int) int {\n\treturn ", "suffix": "\n}\n", "max_tokens": 32, "temperature": 0}'
```

### Anthropic's Messages format (#843)

`POST /v1/messages` serves agents that speak Anthropic's format, such as tools built for Claude, with a model on this computer. It is always raw, with the same permission and window sizing as `raw:<model>`, and `model` is the model's id, with or without `raw:` (contract 1.72). Point the agent's base URL at Toskar, such as `http://127.0.0.1:7331`, and its model at the id.

- **In:** `system` (a string or text blocks), `messages` with `text`, `image` (base64 or URL), `tool_use`, and `tool_result` blocks, `tools` with `input_schema`, `tool_choice` (`auto`, `any`, `tool` with a `name`, `none`), `stop_sequences`, `temperature`, `top_p`, and `top_k`. They're converted to the model's Chat Completions: a turn's `tool_result` blocks become `tool` messages ahead of its text, and `tool_use` becomes `tool_calls`. Thinking blocks and `metadata` are ignored.
- **Out:** `content` with `text` and `tool_use` blocks, `stop_reason` (`end_turn`, `max_tokens`, `tool_use`), and `usage`. With `"stream": true`, Anthropic's events: `message_start`, then for each text run or tool call `content_block_start`, its `text_delta` or `input_json_delta` deltas, and `content_block_stop`, then `message_delta` with the stop reason and output tokens, and `message_stop`.
- **The key** may come as `x-api-key`, as Anthropic's clients send it. `anthropic-version` is accepted and ignored. Errors use Anthropic's shape: `{"type": "error", "error": {"type": "invalid_request_error", "message": "..."}}`, with `permission_error` (403, no raw access), `not_found_error` (404, not on this computer), and `authentication_error` (401).
- **`POST /v1/messages/count_tokens`** takes the same body and answers `{"input_tokens": n}`, an estimate, which agents ask for before they send.

### OpenAI's Responses format (#843)

`POST /v1/responses` serves agents that speak OpenAI's newer format, such as Codex-style tools, with a model on this computer. Like `/v1/messages`, it is always raw, with the same permission and window sizing, and `model` is the model's id, with or without `raw:` (contract 1.73).

- **In:** `instructions`, and `input`: a string, or a list of items. Those are messages (`user`, `assistant`, `system`, or `developer`, with `input_text`, `input_image`, and `output_text` parts), `function_call` items, and `function_call_output` items. `reasoning` items are left out. Also `tools` of type `function`, `tool_choice` (`auto`, `required`, `none`, or `{"type": "function", "name": ...}`), `max_output_tokens`, `temperature`, `top_p`, and `parallel_tool_calls`. A run of `function_call` items becomes one assistant turn's `tool_calls`, with the assistant's text just before them.
- **No stored responses:** Toskar keeps no responses, so `previous_response_id` answers `400`. Send the whole conversation as `input`, as agents do with `"store": false`.
- **Out:** a `response` with `output` items, `message` with `output_text` and `function_call` with its `call_id`, `status` (`completed`, or `incomplete` with `incomplete_details.reason` `max_output_tokens`), and `usage`. With `"stream": true`:
  - `response.created` and `response.in_progress`;
  - for each output item, `response.output_item.added`, then `response.content_part.added`, `response.output_text.delta`, `.done`, and `response.content_part.done` for text, or `response.function_call_arguments.delta` and `.done` for a call, then `response.output_item.done`;
  - `response.completed`, or `response.incomplete`.

  Each event has a `sequence_number`.
- Errors use OpenAI's shape, as `/v1/chat/completions` does.

### Swarms from editor agents (#1135)

An editor agent, such as Claude Code or Codex, starts subagents that send their requests at the same time. With one model on one computer they wait on each other. `"model": "swarm:<profile>"` on any of the three formats, `/v1/chat/completions`, `/v1/messages`, and `/v1/responses`, puts a profile's swarm behind them instead (contract 1.88). `<profile>` is the profile's id, or its name as a slug, such as `coding-swarm` for "Coding swarm". The profile's strategy doesn't have to be swarm; its swarm controls apply, with their defaults when it has none. A name that isn't a profile answers `404 MODEL_NOT_FOUND`.

- **Spread, with the agent's tools:** a request that sends `tools`, or whose conversation has tool calls or results, goes to the least busy of the profile's swarm models and computers that fits. The models are `orchestration.swarm.models`, else the profile's roles' models. Norn scores each computer that's on and has one of them installed, by fit and load, as it places a chat, and a computer and model with a free slot comes first. A model on a computer answers as many requests at once as it has slots; with every one busy, the request waits for the shortest line. The body goes as it came, as `raw:<model>` would send it, to this computer's runtime or a paired computer's, over the same signed, pinned link chat uses. The answer comes back as the runtime gave it, in the request's format, streamed or not, with `model` set to `swarm:<profile>`. Spread follows raw's rules: the key needs the `raw` permission, and a key pinned to a profile can't. None of the profile's models on a computer that's on answers `404 MODEL_NOT_FOUND`.
- **A full swarm, without tools:** a request with no tools runs a question swarm on its last user message, with its earlier messages as the conversation, in the mode the profile says (Split unless it says Race). It answers with the coordinator's answer, in the request's format. Its progress comes first, as reasoning: when it starts, which agents run on which models, which wait for a slot, each agent's steps and results, and the merge.
  - Chat Completions: `reasoning_content`, on the message or streamed as deltas before the answer. The coordinator's chat is `toskar.conversation_id`.
  - Messages: a `thinking` block before the `text`, streamed as `thinking_delta`s.
  - Responses: a `reasoning` item with a `summary_text`, before the `message`, streamed as `response.reasoning_summary_text.delta`s.

  A swarm keeps its agents in chats, so the coordinator's is a new chat, with the request's earlier messages, in a project named after the job, as `POST /api/v1/swarms` makes one. Its first progress line links it, `/chat?c=<id>`. A full swarm follows `profile:`'s rules: a key pinned to a profile may name only its own, and it needs the member role (`403 ROLE_REQUIRED`). A chat-only key saves no chats, so it answers `403 KEY_CHAT_ONLY`.
- **Listed:** `GET /v1/models` lists `swarm:<id>` for each profile whose strategy is swarm.
- **Where it ran:** each Spread request is logged with its computer and model.

`toskarctl connect claude-code --swarm <profile>` points Claude Code's subagents at it ([Command line](cli.md#connect-a-coding-agent)), and MCP's `run_swarm` runs a full swarm from another app ([MCP](mcp.md)).

```sh
curl -s http://127.0.0.1:7331/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model": "swarm:general-assistant", "messages": [{"role": "user", "content": "Plan a three-day trip to Juneau"}]}'
```

### Embeddings and audio (#1357)

Apps that use Toskar as their OpenAI server, such as Open WebUI, n8n and note apps, can also embed text for their own search, take dictation and read aloud, with what Toskar already runs (contract 1.125). Each takes any `model` name, such as `text-embedding-3-small`, `whisper-1` or `tts-1`, since this computer has one of each. The routes use the same keys as chat, and a chat-only key may use them, since they save nothing. `GET /v1/models` keeps listing only chat models, so an app's model menu offers only what can chat.

- **`POST /v1/embeddings`** embeds `input`, a string or up to 2048 strings, with the embedding model knowledge search uses. `encoding_format` is `float` or `base64`. When no embedding model is installed, the answer is `503 EMBEDDINGS_UNAVAILABLE`, which says where to set one up. Token arrays are refused, since they mean another model's tokenizer.
- **`POST /v1/audio/transcriptions`** takes a multipart `file` of at most 25 MB, with an optional `language` and `response_format`. `response_format` is `json`, `text`, `verbose_json` (with `language`, `duration` and `segments`), `srt` or `vtt`. Whisper runs on this computer at the quality voice mode hears with, and the first request sets speech up.
- **`POST /v1/audio/speech`** reads `input`, at most 4096 characters, a sentence at a time, in the voice live voice speaks with. `voice` is a Kokoro, Piper or Kitten voice, and OpenAI's names, such as `alloy`, mean the language's own voice. `response_format: "pcm"` answers raw 24 kHz 16-bit PCM, as OpenAI's does. Every other format answers WAV (`audio/wav`), since Toskar doesn't encode MP3 or Opus; players take it alike.

### Ollama's API (#1356)

Apps that offer only Ollama, such as Home Assistant's Ollama integration, Obsidian plugins and editor plugins, can use Toskar: give the app Toskar's address, such as `http://127.0.0.1:7331`, as its Ollama server (contract 1.120). Requests go through `/v1/chat/completions`, so Auto, profiles, keys and their permissions are the same, and a chat-only key may use the asking routes below.

- **`GET /api/tags`** lists what `/v1/models` lists for the key: `auto`, each `profile:<id>`, and `raw:<model>` for a key with raw access. A name's `:latest` is ignored.
- **`POST /api/chat`** and **`POST /api/generate`** answer with Ollama's shapes, a JSON object per line (`application/x-ndjson`) unless `stream` is `false`, ending with `done`, `done_reason`, `prompt_eval_count`, `eval_count` and `total_duration`. `images`, `format` (`"json"` or a JSON schema), `think` (`false` turns thinking off; on, it comes back as `thinking`), and `options` (`temperature`, `top_p`, `top_k`, `min_p`, `seed`, `num_predict`, `stop`) are passed on. An app's own `tools` reach the model on `raw:<model>`, and on Auto or a profile for a key that may drive models directly (#1450); its calls come back in `message.tool_calls` with object arguments. Otherwise Auto and profiles use Toskar's own tools. An empty request answers `done_reason: "load"`.
- **`POST /api/show`** says a model's `capabilities`: `completion` and `vision` for Auto and profiles, `completion` and `tools` for `raw:` and `swarm:` models, or 404.
- **`GET /api/ps`** is empty, since Toskar starts and stops models itself, and **`GET /api/version`** is the Ollama API version these follow.
- **`POST /api/embed`** (`input`, a string or strings) and the older **`POST /api/embeddings`** (`prompt`) use the embedding model knowledge uses, or answer 400 when none is installed.
- **`POST /api/pull`** downloads nothing. A name from `/api/tags` answers `{"status": "success"}`, and any other answers 404 with the names to pick from in its error, as a failed download (#1463).
- **`push`, `create`, `copy` and `delete`** answer 403: models are installed and removed on the Models page.

Errors are Ollama's `{"error": "message"}`, also for a request turned away for its key or address; one during a stream is its last line.

**Ollama's port** (#1396, contract 1.127). Some apps look for Ollama only at `http://localhost:11434` and can't be given another address. `PATCH /settings` `{"ollama_port_enabled": true}` (Admins; Settings › API keys › Ollama's port) also serves these routes on port 11434, through the same handlers and keys. It listens where the API does: on this computer only (`127.0.0.1`), and for other devices too, with a key, while `lan_api_enabled` is on (#1463). It answers HTTP and, as the API does, HTTPS. `GET /` there answers `Ollama is running`, as Ollama does, and every other path is Ollama's 404, so nothing else of Toskar's is on that port. It's off by default and never takes the port from another program: when Ollama or anything else has it, the PATCH answers `400 OLLAMA_PORT_IN_USE` (or `OLLAMA_PORT_FAILED` for another reason) with `port`, and the setting stays off. If the port is taken when Toskar starts, the setting stays on and `GET /settings` says why in `ollama_port_error` (`in_use`), with `ollama_port_listening` false; turning it off and on again tries once more.

## GPU acceleration

When llama-server loads a model, it logs which devices it found, how many of the model's layers it put on a GPU, and the memory it took there. The daemon reads that log, so `GET /models/running` reports each model's `acceleration`:

| Field | Meaning |
| --- | --- |
| `state` | `gpu` (every layer on a GPU), `partial` (some layers), `cpu` (on the CPU although this computer has a GPU), or `cpu_expected` (on the CPU, with no GPU to use) |
| `reason` | Why a state is short of `gpu`: `cpu_build` (the CPU-only llama.cpp is installed where the GPU build would run; reinstall it from Diagnostics), `gpu_memory` (the model doesn't fit in GPU memory), `gpu_unavailable` (the GPU build found no GPU it could use, such as without a graphics driver or Vulkan), or `no_gpu` |
| `backend` | `metal`, `vulkan`, `cuda`, `rocm`, `sycl`, or `cpu` |
| `devices` | The GPUs the model is on |
| `layers_offloaded`, `layers_total` | Layers on a GPU, of the model's total (0 when the runtime didn't say) |
| `gpu_memory_bytes` | What the model, its cache, and its working memory take on the GPUs |

The same report tags what each model produced, so a GPU reply can be told from a CPU one: `GET /performance` records and the models in a run (`GET /runs/{id}`) carry `backend` and `device` (such as `vulkan` and `AMD Radeon RX 7900 XTX`, or `cpu` and an empty device), and so does every benchmark sample. They are empty for replies recorded before this, and for steps that ran on a paired computer. A saved answer's message metadata carries them too (`meta.backend`, `meta.device`, contract 1.8), so a client such as the iPhone app can say whether an answer came from the GPU. `GET /runtimes` lists what the installed llama.cpp build can run on in `detection.backends`, such as `["cpu", "vulkan"]`; a CPU-only build is `["cpu"]`.

`GET /health` sums it up in `acceleration`: the least accelerated loaded chat model's state, or `idle` when no model is loaded. It never changes `status`; a computer without a GPU is healthy.

### Live figures

`GET /performance/live` returns one entry per computer, this one first: `current`, `recent` (a reading every 5 seconds while a model is loaded, every minute otherwise, over the last hour), and `day` (per-minute averages). Each reading has `cpu_percent`, `memory_used_bytes`, `memory_total_bytes`, and `gpus`, each with `busy_percent`, `memory_used_bytes`, `memory_total_bytes`, `temperature_c`, and `power_watts`. A figure a computer can't give is left out, never reported as 0. None of them need root or admin rights:

| Platform | CPU and memory | GPU |
| --- | --- | --- |
| Linux | `/proc/stat`, `/proc/meminfo` | AMD: the kernel's `gpu_busy_percent`, `mem_info_vram_*`, and hwmon temperature and power. Intel: hwmon where exposed. NVIDIA: `nvidia-smi` |
| macOS | `top`, `vm_stat` | `ioreg` (busy %, and on Apple silicon the shared memory the GPU is using). Temperature and power need root, so they are left out |
| Windows | Performance counters (`pdh.dll`, by their English names, so any system language works), `GlobalMemoryStatusEx` | Windows' GPU counters (busy %, dedicated memory). NVIDIA: `nvidia-smi`, which also gives temperature and power |

