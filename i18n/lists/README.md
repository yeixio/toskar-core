# Shared list words

The words that change a shared list from chat (#1364), one file per
language: "Add milk to the shopping list", "Setz Milch auf die
Einkaufsliste", "買い物リストに牛乳を追加して". Core (`internal/lists/words.go`)
builds patterns from them, and a message is checked against every language.

A phrase is the whole message, but for the words in `polite` before it and
`please` after it.

| In a phrase | Means |
| --- | --- |
| `{item}` | What to add or check off |
| `{list}` | The list: a name in `shopping`, or another list's name with a word in `list` ("packing list", "Liste Urlaub") |
| `{name}` | A new list's name |
| `{the}` | An optional word from `the`, with the space after it |
| `(a\|b)` | Either; `(a\|)` is optional |
| `{:}` | A colon |

A person's own private notes (#453) use the same phrases once the word for
private is taken out: "add milk to my private packing list". They need that
word every time, so a request about something else never reaches them.

- `private` is each form of that word. `mine` is the words for "my": a list
  that doesn't exist is only answered when one is there. Leave it empty
  where people don't say it.
- `noteWord` is what a note is called, used like `list`.
- `note` writes one, `createPrivate` makes a checklist, `delete` names one to
  delete, and `all` asks for all of them.

- `spaced` is false for Japanese, Korean, and Chinese, where a space in a
  phrase is optional.
- `and` joins the last two items: "milk, eggs and bread". `keep` is what
  isn't split at it: "salt and pepper".
- `drop` is left off the front of an item: "some milk".
- `refers` points at something said earlier, such as "these ingredients".
  Toskar asks for the names instead.

To add a language, copy a file of a language like it, translate it, and add
its cases to `internal/lists/words_test.go`.
