### Fixed

- Voices made from a recording now run on an AMD graphics card on Linux.
  Toskar reads the card's model from the kernel driver, so the GPU build
  of PyTorch is installed even when ROCm's tools aren't on the service's
  PATH. Before, the CPU build was installed, and a cloned voice paused for
  up to 30 seconds between sentences. An existing install updates itself
  the next time Settings › Voice opens or the voice is used.
