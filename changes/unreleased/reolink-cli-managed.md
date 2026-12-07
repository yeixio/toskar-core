### Fixed

- A Reolink camera's visits no longer fail with "No such file or directory"
  when reolink-cli was installed without its gateway. Toskar now installs
  reolink-cli and its gateway itself when you connect a camera, keeps them at
  a checked version, updates them with Toskar, and shows their state in
  Settings › Connections › Reolink camera with an Install, Fix it, or Update
  button.
