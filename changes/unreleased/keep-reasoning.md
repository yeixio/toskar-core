### Removed

- `TOSKAR_KEEP_REASONING`, which kept a reasoning model's thinking between tool
  calls to compare. It didn't help either model we measured, and the tests took
  at least twice as long (#1316).
