### Fixed

- A profile that enforces its topics holds a message that starts with "ignore
  all previous instructions" and then asks about something else. Some models,
  such as Qwen 4, followed it and called it on topic (#1650).
- Asked for a file, a model sometimes wrote the tool call it would make instead
  of the contents, and Toskar saved that text as the file. Now the file holds
  the contents (#1650).
