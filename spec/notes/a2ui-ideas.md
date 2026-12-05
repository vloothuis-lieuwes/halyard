# Ideas from A2UI

Status: discussed 2026-12-05. Candidates 1 (hint text), 3 (typed values)
and 4 (done text) go forward to proposals. 6 (prop-level patches) is not
worth it now. 7 already exists: manifests carry `doc` at the top level and
on every type, struct and member (manifest 2). 5 (live hints) is open.

## Question

A2UI v1.0 (https://a2ui.org/specification/v1.0-a2ui/) is the nearest
active system to Halyard. Which of its concepts, reshaped to fit Halyard's
model, would improve Halyard?

Halyard's model is the filter: the server owns all state and logic, pages
are flat documents of domain items, readers are tolerant, and types fall
back to the baseline. An idea that needs a client-side data model or hard
schema rejection does not fit, however good it is in A2UI.

Some A2UI field names below come from a summary of the spec, not its full
text. Check them against the source before a proposal cites them.

## Already in Halyard

These A2UI ideas have a Halyard counterpart, so they are not candidates:

| A2UI | Halyard |
|---|---|
| `@checks` with `required`, `length`, `regex`, `numeric` | Input hints (core 6.5.1): `min`, `max`, `step`, `minLength`, `maxLength`, `pattern` as I-Regexp |
| Conditional rendering through bound booleans | `when` and `requiredWhen` (proposals/conditional-inputs.md) |
| `requiresUserActivation` on `openUrl` | Client rules for vocabulary kinds (core 6.1.4), which are stricter |
| Catalog functions with `allowedCallers` | Vocabulary action kinds, client-only (core 6.1.3) |
| Several surfaces per renderer | Regions (notes/regions.md) |
| Rendering before the tree is complete | Partial pages (notes/prefetch.md, stage 2) |
| `allowedParents` style targeting | `appliesTo` on decorations (manifest 2.2.1) |

## Candidates

Ranked by value for Halyard, highest first. Each gives the A2UI concept,
the Halyard reshape, and the cost.

### 1. Messages on input hints

**A2UI.** A `CheckRule` has a `condition` and a `message`. The renderer
shows the agent's text when the check fails.

**Gap.** A Halyard client that checks a hint must write its own text,
such as "At most 99". So every client needs strings in every language the
server supports. The server already knows the user's language; the client
may not.

**Reshape.** An optional `hintText` on a form input: one plain-text line
the client shows when any hint fails. One line, not one per hint, keeps
the wire small and the rule simple.

```json
{"name": "qty", "label": "Quantity", "type": "number", "min": 1, "max": 99,
 "hintText": "Enter a number from 1 to 99."}
```

**Cost.** Small and additive. A client without it writes its own text, as
today.

### 2. Client reports to the server

**A2UI.** A renderer sends an `error` message with a `code`, a JSON
Pointer `path` and a one-sentence `message` back to the agent.

**Gap.** Halyard clients report problems "to developers" only, for example
in a console (core 18.4, 19). A server bug, such as a type sent outside
the caps or a core prop that fails to decode, stays on the user's device.

**Reshape.** An optional `POST {base}/report` with a list of
`{"code", "path", "type"}` entries, where `path` is a JSON Pointer into
the page. Codes come from a fixed list: `unsupported_type`,
`decode_failed`, `invalid_page`, `unknown_kind`. No labels, props or
values: a report names where the problem is, never what the page said.

**Cost.** Medium. It needs rate limits, a rule that reports carry no user
data, and a cap so a client can opt out. In return, server teams see
fallback and manifest bugs that today only the outline would reveal.

### 3. Typed values in fields

**A2UI.** Catalog functions such as `formatDate`, `formatNumber`,
`formatCurrency` and `pluralize` format a raw value on the client, in the
client's locale.

**Gap.** A `halyard.field` value is a display string. A client cannot
sort a column of dates, align numbers, show a relative time ("in 2
days"), or format for a locale the server did not expect.

**Reshape.** Keep the display string, and add an optional typed value
beside it. The client may use the typed value and falls back to the
string. The struct `halyard.field` is fixed for core 2 (core 17), so this
needs a new struct, such as `halyard.field2`, or a decision before v1.

```json
{"field": "due", "label": "Due", "value": "3 Dec", "date": "2026-12-03"}
{"field": "cost", "label": "Cost", "value": "€ 12.50", "amount": {"value": "12.50", "currency": "EUR"}}
```

No format functions travel on the wire. The display string stays what the
outline prints, so outline output does not change.

**Cost.** Medium. It touches the baseline, which every client renders.
Pre-v1 is the cheapest moment.

### 4. Done text on outcomes

**A2UI.** An event carries `userMessage`: a line for the chat transcript,
such as "Booked a table for two".

**Gap.** After a stored submit, a screen reader user hears nothing unless
the client writes a sentence. The client knows the action label, not the
result ("Moved TKT-1 to Done", "Created TKT-9").

**Reshape.** An optional `said` on an outcome: one plain-text line that
the client announces, for example through a live region or a toast. The
server writes it because only the server knows the result.

**Cost.** Small and additive. It also helps logs and terminal clients.

### 5. Live hints on blocks and warnings

**A2UI.** `@accessibility.live` marks a component as a live region.

**Gap.** When a frame changes a counter or adds a warning, a screen
reader user is not told. The client cannot guess which changes matter.

**Reshape.** An optional `live: "polite"` on a block, markup entry or
warning. A client announces the item's label (and text, for a warning)
when a frame changes it. Only `polite`; `assertive` invites abuse.

**Cost.** Small. A client SHOULD rate-limit announcements, since a busy
page could flood them.

### 6. Prop-level patches

**A2UI.** `updateDataModel` writes one value at a JSON Pointer `path`.

**Gap.** A Halyard `patch` replaces whole blocks (core 9). A block with a
long field list or a large `text` is sent again when one value changes.

**Reshape.** A frame op that sets one value inside a block:
`{"op": "set", "id": "TKT-1", "path": "/props/fields/2/value", "value": "high"}`,
together with the block's new `v` tokens. It fits the edit ops of
notes/structural-patches.md. The diff rule picks it when it is smaller.

**Cost.** Medium. Pointer paths into props tie the frame to prop layout,
and token handling (core 7.3 rule 10) must read the op. Measure frame
sizes on real pages before taking this on.

### 7. Guidance for authors in manifests

**A2UI.** A catalog carries `instructions`: Markdown aimed at the model
that writes surfaces.

**Gap.** Manifests have `doc` per item, aimed at people. As providers are
more often written with coding agents, a manifest-level text on when to
use which type (and when to fall back to `entry@1`) would steer them.

**Reshape.** An optional top-level `guide` in a manifest: plain text or
Markdown for page authors. Never on the wire to clients; never in the
catalog.

**Cost.** Small. It is documentation with a fixed place.

## Not a fit

- **A client-side data model with two-way binding.** The client would hold
  state the server must later trust. Per-field tokens and server-owned
  state are Halyard's core.
- **Whole-catalog negotiation.** Per-type caps with fallback degrade
  gracefully. A missing catalog id fails hard.
- **Strict schema rejection.** Tolerant reading keeps a page working
  despite one bad optional prop.
- **Templates over arrays.** Halyard pages are already flat lists. A
  template adds a second way to say the same thing.
- **Function calls in both directions.** Halyard has one write path, the
  submit. A second RPC channel would bypass its queue and preconditions.

## Questions for discussion

1. Which candidates are worth a proposal? Hint text, done text and live
   hints are small. Typed values and reports are larger but address real
   gaps.
2. Typed values change the baseline. Do we decide this before v1, or
   accept a `halyard.field2` later?
3. Is a report endpoint acceptable, given that it sends data from the
   client to the server that the user did not ask to send?
