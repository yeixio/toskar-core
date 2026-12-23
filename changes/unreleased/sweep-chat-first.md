### Changed

- Measuring several people at once in Performance now includes prompts of
  about 16,000 tokens, and the estimated time counts how long the prompts are
  (#1707).

### Fixed

- A chat that starts while several people at once is being measured no longer
  spoils the results. The chat goes first, and the test then measures what's
  left (#1707).
