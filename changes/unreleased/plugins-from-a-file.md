### Added

- Add a plugin from a file: Settings › Tools › Add tools › From a file takes an
  MCP bundle (`.mcpb`), including ones made for other AI apps. Toskar shows what
  it is and the settings it asks for before any of it runs (#587).
- A newer file updates a plugin and keeps its settings. What it asks for that the
  old one didn't is marked, and the old one stays if the new one can't start
  (#587).
- On Linux, plugins run in a sandbox: each sees only its own files, the folders
  you choose, and the addresses you see before adding it (#587).
- Plugins and other tool sources can start automations when they say something
  happened, with the MCP events extension (#587).
- Tool sources that speak MCP's newest version, 2026-07-28, work in it, and
  older ones as before (#587).
