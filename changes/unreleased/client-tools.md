### Added

- Apps can offer the model their own functions in a chat: `client_tools` on
  `POST /api/v1/chat` (with `stream`). When the model calls one, the stream
  sends a `tool_call` event, and the turn goes on once the app posts the
  result to `POST /api/v1/chat/tool-results`. The tools are that turn's
  alone, beside the profile's own tools and memory.
