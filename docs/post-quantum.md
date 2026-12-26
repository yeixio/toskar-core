# Post-quantum cryptography

Large quantum computers could one day break the key exchanges most of the internet uses today. Traffic recorded now could then be read later ("harvest now, decrypt later"). This page lists what Toskar uses and what protects it (#1569, audited 2026-12-15).

## Key exchange: protected

Every TLS connection Toskar makes or serves agrees its keys with hybrid **X25519MLKEM768**: X25519 with ML-KEM-768 (NIST FIPS 203). This holds whenever the other side supports it too.

- **Between paired computers.** The internal API and the tool and model work between paired computers run over TLS 1.3, pinned by key. Both ends run Toskar, so they always use the hybrid exchange. The one-line join handshake sends signed messages that carry only public keys, names and addresses. The token's secret never travels: the joining computer proves it holds it with an HMAC.
- **The API, for phones, browsers and other apps.** Clients on TLS 1.3 that offer it get it. Current Chrome, Firefox and Safari do, and so do Go 1.24+ and OpenSSL 3.5+. Older clients still connect on TLS 1.2 with a classical exchange. Settings › Use Toskar in other AI apps shows which one your browser's connection used.
- **Outbound.** The relay, web lookups, model downloads, email and connected services use Go's defaults. They get the hybrid exchange wherever the server offers it, as toskar.ai, ratings.toskar.ai and relay.toskar.ai do.

Go's `crypto/tls` (Go 1.24+; Toskar builds with 1.26) offers it first unless a config sets `CurvePreferences`. None does. `internal/auth`'s tests check the handshake and fail if any code sets that field.

## Stored data: fine as is

Symmetric encryption with 256-bit keys isn't meaningfully weakened by quantum computers. That covers backups (age with scrypt), disk encryption, and rendezvous records (AES with keys from HKDF over a shared secret). No stored key is wrapped with RSA or ECDH.

## Signatures: classical for now

Node identities, pairing, join tokens and push requests are signed with **Ed25519**. Forging one needs a quantum computer at the moment of the attack, so recording traffic now doesn't help an attacker. That makes this less urgent than key exchange.

- **Blocked upstream.** Go 1.26's standard library has ML-KEM but no ML-DSA (FIPS 204). The phone platforms don't offer it either.
- **Plan.** Once they do, sign with Ed25519 and ML-DSA together and accept either during a changeover, starting with the long-lived node identity keys.
- **Release builds.** They aren't signed yet (see the release checklist), so there is nothing to move.

## Phones, editors and SDKs

Toskar offers the hybrid exchange, and each client has to ask for it (checked 2026-12-26):

| Client | Has it |
| --- | --- |
| iPhone, iPad, Mac | From iOS, iPadOS and macOS 26, by the [system](https://support.apple.com/en-us/122756) |
| Apple Watch, Apple TV | By the system. Apple's list doesn't name watchOS or tvOS |
| Android phones and tablets, Wear OS | Yes. The app brings Conscrypt, which offers it where Android's own TLS doesn't (checked on Android 9 and 15) |
| Desktop app and terminal | Yes, from Go |
| VS Code | Yes. The extension asks for it, since VS Code's TLS library doesn't by itself |
| Browsers | Current Chrome, Firefox and Safari |
| SDKs | Go and Rust, yes, and TypeScript on Node 24. The others depend on the system: see the [SDKs' table](https://github.com/yeixio/toskar-sdks#encryption-that-outlasts-quantum-computers) |

Windows 11's own TLS has it turned off by default, which matters only to .NET programs there. The Android and VS Code versions that have it are the ones after 1.17 and 0.4.2.
