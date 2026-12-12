### Added

- Settings › About › Dependencies lists the programs Toskar installs for
  features, such as llama.cpp, stable-diffusion.cpp, Kitten TTS and
  reolink-cli, with each one's version, how it updates, and when it was last
  checked. An admin can press Update now, or turn off Update dependencies
  automatically, which replaces the TOSKAR_RUNTIME_UPDATES environment
  variable (it still turns updates off).

### Changed

- reolink-cli is updated with llama.cpp as Toskar starts and once a week,
  and both stop when automatic dependency updates are off.
