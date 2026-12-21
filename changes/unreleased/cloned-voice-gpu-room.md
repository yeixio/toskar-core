### Fixed

- A voice made from a recording no longer pauses between sentences on a
  computer whose graphics card also holds the chat model. The chat model
  now leaves 6 GB of the card free while voice cloning is installed;
  before, it took all but 1 GB, and the cloned voice read three times
  slower than it speaks. The chat model picks this up the next time it
  starts, such as after the update.
