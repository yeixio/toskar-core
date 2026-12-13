### Added

- Web APIs as tools, with no code: in Settings › Tools › Add more, an Admin
  pastes an API's OpenAPI description and picks its operations, or describes
  one request with an address such as `https://api.example.com/orders/{id}`.
  Each operation is a tool; one that only reads runs on its own, and one that
  changes data asks first. The key is kept apart and never reaches the model.
