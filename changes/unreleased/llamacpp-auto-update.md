### Added

- Toskar keeps llama.cpp up to date by itself: it checks for a newer release
  at start and once a week, and records each update in What left this
  computer. `TOSKAR_RUNTIME_UPDATES=off` turns the weekly check off.

### Fixed

- A model newer than the installed llama.cpp, such as Qwen 4 35B, no longer
  fails with "llama-server stopped while loading the model". Toskar updates
  llama.cpp and starts the model again, or says plainly that llama.cpp is too
  old for it.
