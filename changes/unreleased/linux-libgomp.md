### Fixed

- Models start on Ubuntu Server and other small Linux installs: Toskar's packages
  now install `libgomp`, which llama.cpp needs. Without it, the error says what's
  missing and how to install it (#68).
