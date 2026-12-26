### Changed

- Every API answer says its request ID (`X-Request-Id`), and the log lines and
  events that request caused carry the same one, so a failed chat can be
  followed through `daemon.log`. Failed chats and server errors are now in the
  log too.
