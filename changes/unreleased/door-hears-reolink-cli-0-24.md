### Fixed

- A camera automation that talks with the visitor hears them again. Since
  Toskar moved to reolink-cli 0.24 it greeted visitors and then heard
  nothing, because that version sends the camera's sound in a new form.
  Toskar now asks reolink-cli for the sound alone.
