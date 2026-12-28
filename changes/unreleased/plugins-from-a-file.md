### Added

- Add a plugin from a file: Settings › Tools › Add tools › From a file takes an
  MCP bundle (`.mcpb`), including ones made for other AI apps. Toskar shows what
  it is and the settings it asks for before any of it runs (#587).
- Find plugins under Settings › Tools › Add tools › Directory, which lists the
  Official MCP Registry's plugins for your computer. Toskar checks each download
  against the registry, and shows what it asks for before any of it runs (#587).
- When a plugin from the directory has a newer version, Admins get a notice, and its
  card updates it once you've seen what the new one asks for (#587).
- A newer file updates a plugin and keeps its settings. What it asks for that the
  old one didn't is marked, and the old one stays if the new one can't start
  (#587).
- The page for a plugin's file says who signed it, when an authority your computer
  trusts vouches for the name, and warns when an update is signed by someone
  else (#587).
- Organizations can turn plugins off, or allow only listed publishers and files,
  under Settings › Tools or with `TOSKAR_PLUGINS` (#587).
- The page for a plugin's file is in your language, when the plugin has a
  translation (#587).
- On Linux, plugins run in a sandbox: each sees only its own files, the folders
  you choose, and the addresses you see before adding it (#587).
- Plugins and other tool sources can start automations when they say something
  happened, with the MCP events extension (#587).
- A plugin's or tool source's own page, such as a map or a form, shows under the
  answer that used it. It's kept apart from Toskar, and its tools ask as they do
  in the chat (#587).
- Tool sources that speak MCP's newest version, 2026-07-28, work in it, and
  older ones as before (#587).

### Fixed

- A tool source that says its tools changed while it is still starting is heard:
  its new tools show, where they were missed until the next change (#587).
