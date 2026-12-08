### Fixed

- Videos and pictures no longer fail on a computer with a graphics card when
  the main chat model is kept ready there, such as Qwen 4 35B on a 24 GB card.
  The kept model steps aside while the clip is made and loads again after.
