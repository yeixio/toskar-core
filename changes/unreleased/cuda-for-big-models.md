### Changed

- On an NVIDIA card, models bigger than the card answer faster. The first
  time you start one, Toskar downloads llama.cpp's CUDA build in the
  background (about 700 MB) and uses it for those models from their next
  start. In our test on a 16 GB laptop card, Qwen 3.6 35B-A3B wrote 1.5
  times as fast (#1200).
