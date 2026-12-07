# Proposal: create from a relation input, and suggestions in Markdown

Status: accepted by Jeroen (2026-12-07). Core 6.5.2, 7.2, 10.1.

## 1. Problem

Two widgets of rela's data entry need the server where core 6.5.2 has no
way to ask it:

- **Create from a relation picker.** rela shows "+ New {type}" under the
  picker's results. It opens a create form, and the new item becomes the
  input's value. A `relation` input can only pick from `source`, and a task
  opened from a form cannot hand its stored id back.
- **@-mention.** Typing `@` in the Markdown editor lists entities and
  inserts a reference. A `longtext` cannot ask the server for candidates.
  rela writes a reference as a code span holding the id, `` `TKT-1` ``,
  not as a Markdown link, so the inserted text must be the server's choice.
  Other apps want other triggers: `#` for tags, `/` for templates.

## 2. Decision

### 2.1 `create` on a relation input

```json
{"name": "project", "input": "relation", "source": "/pick/project",
 "create": [{"label": "New project", "to": "/project/new"},
            {"label": "New programme", "to": "/programme/new"}]}
```

- `create` is a list of `{label, to}`, one per kind of item. The client
  shows one control per entry with the input's choices, labelled `label`.
- The client builds the path as for `source`, with the search text as `q`,
  so the create form can prefill a title. An entry whose path breaks the
  `source` rules, or whose `label` is empty, is left out. A server MUST NOT
  use a `to` that already has the query key `q`.
- The client opens the path with intent `task` (10.1). A client offers
  `create` only when it follows 10.1 and the input is drawn as `relation`.
- The create page is an ordinary task page with a form. Its stored outcome
  names the new item in a new outcome member `choice`, the shape of a
  `choices` entry:

```json
{"outcome": "stored", "dismiss": true, "choice": {"value": "PRJ-7", "label": "Website relaunch"}}
```

- **Applying `choice`.** The client remembers which input of which screen
  opened the create screen. It applies `choice` only when all hold: the
  outcome is `stored`; the submit came from the create screen itself; after
  the outcome's navigation, the screen of the input is current again; and
  that screen's page still holds the input, not `readonly`. It then sets the
  input to `choice.value`, shown with `choice.label` (default the value), as
  if the user picked it from the list. In an autosave form (6.5.4) that is
  a pick, so the client keeps it. In every other case the client ignores
  `choice`. A `choice` with an empty `value` is ignored.
- Why not `focus`: the client drops `focus` when navigation dismisses the
  screen (10.1), it carries no label, and it names a block of the page, not
  a value.
- No cap. A client that does not know `create` ignores the prop; one that
  does not know `choice` ignores the member (19). A server MAY send
  `choice` on any stored outcome; a client applies it only as above.

### 2.2 `suggest` on a Markdown input

```json
{"name": "body", "input": "longtext", "format": "markdown",
 "suggest": [{"trigger": "@", "source": "/pick/mention"},
             {"trigger": "#", "source": "/pick/tag"}]}
```

- `suggest` is a list of `{trigger, source}` on a `longtext` with
  `format: markdown`. A trigger is one ASCII punctuation character.
- The query is the rest of the word before the caret when the word starts
  with a trigger (whitespace: space, tab, LF, CR; at most 64 code points).
  A typed character opens the list; paste and server values do not.
- Each block of the fetched page whose props hold a string `insert` is a
  choice. The server builds `insert` as the Markdown it wants, such as
  `` `TKT-1` ``; the client removes control characters and inserts it as
  is. A first draft had an insert template on the input with `{id}`,
  `{label}` and `{to}`; the review showed that client escaping cannot be
  right in every Markdown context, so the server builds the text.
- While the list is open, arrows move, Enter and Tab pick, Escape closes
  the list only. A client without caret access may use the end of the
  text. A toolbar control may open the same list.

## 3. Scenarios

- A. The user types "jan", sees no Jan, picks "New person". A task opens
  at `/person/new?q=jan` with the name prefilled. The user saves; the
  outcome dismisses with `choice` `{"value": "P-9", "label": "Jan Vos"}`.
  The form is current again and shows "Jan Vos". Other typed values are kept.
- B. Same, in an autosave form: the pick is kept and sent at once.
- C. The user cancels the create task: no outcome, nothing changes.
- D. The create outcome has `to` as well: the client pushes `to`, the
  input's screen is not current, `choice` is ignored.
- E. The user types `Fixed in @tk`; the list shows TKT-1 "Login"; Enter
  gives `Fixed in `TKT-1``.
- F. An email address `a@b.nl`: `@` follows a letter, no list.

## 4. Threat model

| Threat | Mitigation |
|---|---|
| A `create` or `source` path sends the client to another origin. | The paths follow 10.1: start with `/`, not `//` or `/\`, no control characters. The client fetches and opens them only on the server of the page. |
| The search text leaks into logs through `q` in the create path. | Same as `source` today: the text is what the user typed into a search box. A server MUST NOT use either for secrets (6.5.1, 15). |
| A page sets an input's value without the user. | `choice` applies only to the input whose `create` the user pressed, from the outcome of the create screen the user submitted, while that input's screen is current. |
| A stale or late outcome sets a value after the user moved on. | The input's screen must be current after navigation (10.1 client rules); otherwise `choice` is ignored. |
| An autosave form writes because of an outcome. | Only after the user picked create and submitted the create form: two gestures. The value then goes through the normal keep, preconditions and server checks. |
| The server is handed an id the user may not see. | The server checks every submitted id (6.5.2, 15), whatever the client shows. |
| An `insert` injects markup, a link or terminal escapes. | It comes from the server, which builds the page, and is no more trusted than the page. The client removes control characters; the display rules of 6.5.2 drop raw HTML, remote images and bad schemes; the text is the user's to edit before saving. |
| Requests on every keystroke. | Lit and SwiftUI wait for the same pause as for a relation input; a trigger after a letter opens nothing; the list closes after 64 characters. Residual: the TUI fetches on every key, as it does for relation inputs. |
| Terminal escape sequences or bidi overrides in labels or inserts. | The TUI cleans labels with `Line` and inserts with `Clean`, as any text it shows (tested with U+2028 and U+202E). |

## 5. Design review resolutions

An independent review raised 13 findings. Resolved:

- `choice` against "only the user starts a send" (6.5.4): an explicit
  exception; the draft starts when the user opens the create entry.
- A late outcome after the user went back: `choice` applies only when the
  client applied the outcome's navigation, which removed the create entry.
- `needs_input` chains: a submit from the create entry or any entry above
  it counts.
- Escaping of `{id}`, `{label}` and `{to}` in code spans, link titles,
  autolinks and at a line start: templates dropped; the server builds
  `insert` per block (Jeroen, 2026-12-07).
- Keys and focus with autosave: while the list is open it owns arrows,
  Enter, Tab and Escape; moving focus into it is not leaving the input.
- iOS 17 has no caret API: a client may use the end of the text.
- Trigger detection across platforms: ASCII punctuation triggers, a fixed
  whitespace set, code points, typed characters only, with vectors.
- Regions: no `create` on region pages.
- Refetch on reveal: `choice` becomes a typed value, checked against the
  page on view.
- Pending-create lifetime: one per screen, replaced by a newer create,
  ended when the create entry leaves the stack.
- Create paths over 2048 bytes, query forms, and query text in logs:
  covered in 6.5.2 and 15.

## 6. Impact

Spec: 6.5 prop table, 6.5.2, 7.2 member table, 14, schema, manifest.
Libraries: `create` and `suggest` props, outcome `choice`, the create path
(reuse `relation_path`), a `suggest_insert` function with vectors, and a
`suggest_query` function that finds the open trigger and query before the
caret, with vectors. Clients: Lit, SwiftUI, TUI. Server helpers: Go and
Elixir types and outcome builders.
