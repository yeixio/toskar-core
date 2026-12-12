### Added

- Models that Hugging Face only has in parts, such as
  `name-00001-of-00003.gguf`, show in the model store and install: Toskar
  downloads every part into one folder and llama.cpp opens them together.
  Most new 30B and larger releases ship this way.
