### Fixed

- Voices made from a recording read again on Linux and Windows. PyTorch
  2.16 took out a part the cloning model still uses, so every sentence
  failed with "module 'torch.jit' has no attribute 'script'"; cloning now
  installs PyTorch 2.14.1, and an existing install updates itself the
  next time Settings › Voice opens or the voice is used. A failed warm-up
  after installing is shown under Your own voices.
- Preview in Settings › Voice and on a persona now shows why it couldn't
  play, and plays on Safari when the voice takes a while to load.
