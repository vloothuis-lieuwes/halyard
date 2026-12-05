# Proposal: hint text

Status: proposed for core 2.1-draft. Design review pending. Source:
`spec/notes/a2ui-ideas.md`, candidate 1.

## 1. Problem

A form input may carry hints: `min`, `max`, `step`, `minLength`,
`maxLength` and `pattern` (core 6.5.1). A client that checks them before a
submit must tell the user what is wrong. Today it writes that text itself.

This has three costs:

- Every client needs strings in every language the server supports. The
  server knows the user's language; a generic client may not.
- A `pattern` has no readable meaning. A client can only say "Invalid
  format", while the server knows it means "Three letters, then digits".
- Clients word the same rule differently, so one server feels different
  in each client.

A2UI solves this with a `message` on each check rule. Halyard needs less:
one line per input.

## 2. Decision

A form input MAY carry `hintText`: one line of plain text that says what
a valid value looks like.

```json
{"name": "code", "label": "Code", "type": "text", "minLength": 3, "maxLength": 8,
 "pattern": "[A-Z]{3}[0-9]*", "hintText": "Three capital letters, then up to five digits."}
```

- A client that checks hints shows `hintText` next to the input when a
  hint it checks fails, instead of its own text.
- A client MAY also show `hintText` before the user types, as help.
- `hintText` does not apply to `required`. A missing value keeps the
  client's own "required" text.
- `hintText` without any hint on the input is allowed. It is then only
  help text.
- The server's `invalid` problem (core 8) keeps its own `detail`. The
  server SHOULD word that `detail` to match `hintText`, but nothing checks
  this.

## 3. Spec changes

### 3.1 Core 6.5.1, hints

Add after the hints table:

> An input MAY carry `hintText`: plain text that says what a valid value
> looks like, in the user's language. A client that checks a hint and
> finds it fails SHOULD show `hintText` next to the input instead of text
> of its own. It MAY show `hintText` as help before the user enters a
> value. `hintText` does not describe `required`. A client MAY shorten a
> `hintText` longer than 200 characters for display.

### 3.2 Core 15

Extend the item on text: "`detail`, labels, `hintText` and props are
text."

### 3.3 Schema and vectors

- `halyard.schema.json`: `hintText` is a string on a form input.
- No new vectors for clients: display is not tested byte for byte. The
  strict check (`manifest.md` 4.4) reports `hintText` that is not a
  string.

### 3.4 Libraries

Server builders take an optional hint text on each input. Clients that
check hints use it in their error text.

## 4. Threat model

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | A server puts misleading text in `hintText`, such as "Enter your password from site X". | Same trust as labels: the server already controls all page text. `hintText` is plain text and never a link. | As for labels. |
| T2 | `hintText` contradicts the hints, so the user cannot find a value the client accepts. | Hints are advisory; a client SHOULD let the user submit when it cannot evaluate a hint (core 6.5.1). The server's `invalid` problem still explains. | Author error leads to a confusing form. |
| T3 | `hintText` is rendered as Markdown or HTML. | Core 15: text is never markup. | Client bug. |

## 5. Decided questions

1. **One text per input, not per hint.** Per-hint messages (`minText`,
   `patternText`, ...) double the members for little gain. Most inputs
   have one hint, and a sentence can describe several.
2. **No cap.** A client that does not know `hintText` ignores it (core
   14) and writes its own text, as today.
3. **Not for `required`.** "Required" is the same everywhere and clients
   already say it well. Mixing it in would make `hintText` say two things.
