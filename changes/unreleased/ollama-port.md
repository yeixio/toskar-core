### Changed

- Toskar's Ollama port, 11434, answers other devices too while Local network
  access is on, with an API key. Until now it answered only its own computer,
  so Home Assistant on a Raspberry Pi couldn't use it (#1463).

### Fixed

- Apps that use Ollama's API show why Toskar turned a request away: every
  error there is in Ollama's own form. Asking for a model Toskar doesn't have
  says which ones to pick, and Home Assistant no longer reads it as a wrong
  key (#1463).
