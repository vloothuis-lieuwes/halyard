# Type fallback

Status: accepted after one design review (see the end). Target: core 2.1
and manifest format 1, additive on the wire.

## Problem

A new major version of a type, such as `card@2`, is a new type (core 2.1).
A client that renders only `card@1` must get `card@1` or a baseline type
(core 18.3). Today every provider does this by hand: it reads the caps and
builds each block in the highest version the client renders. Each server
repeats the same mapping, and each new version adds a branch to every
provider.

Most of these mappings are mechanical: copy a prop, rename it, translate
an enum, turn a list into `halyard.field` entries, or write a line of text
for `entry@1`. The rest need code: a lookup, a computed summary, or text in
the user's language.

The navigation fallback (`nav@1`, core 10.1) already shows the pattern: the
runtime rewrites what the provider built for a client that lacks a cap.

## Goals

- A vocabulary declares, in its manifest, how a type becomes an older type
  or a baseline type.
- The server runtime applies it, so a provider can build pages in the
  newest types only.
- A server can add code for the mappings a manifest cannot express.
- The wire does not change. A client sees only types in its caps and the
  baseline, as today.
- Go, Elixir and TypeScript produce the same output for the same input.

Non-goals:

- Lens fallback. A lens the client does not render gives the outline (core
  14). A lens mapping can be added later.
- Decoration fallback. A decoration has no fallback (core 20.2).
- Changing ids, classes, actions or the tree. A fallback changes one item's
  type, label and props, and nothing else.

## Design

### Manifest

Block types, markup kinds and link kinds gain an optional member
`fallback`: a list of fallback entries, most preferred first.

```json
"card@2": {
  "doc": "A card on a board.",
  "props": {
    "status": {"type": "enum", "values": ["open", "blocked", "late", "done"], "default": "open", "doc": "Status."},
    "due": {"type": "string", "default": "", "doc": "Due date."},
    "owners": {"type": "list<owner>", "default": [], "doc": "People on the card."}
  },
  "fallback": [
    {"to": "card@1", "props": {
      "tone": {"from": "/props/status", "map": {"blocked": "warning", "late": "warning"}, "else": "neutral"},
      "fields": {"each": "/props/owners", "to": {"object": {
        "field": {"value": "owner"},
        "label": {"value": "Owner"},
        "value": {"from": "/name"}
      }}}
    }},
    {"to": "entry@1", "props": {
      "text": {"template": "{/props/status}, due {/props/due}"}
    }}
  ]
}
```

A fallback entry:

| Member | Required | Meaning |
|---|---|---|
| `to` | yes | The target type name, in canonical form. |
| `label` | no | An expression for the target's label. Absent: the label is kept. |
| `props` | no | Target member name to expression. Absent: `{}`. |
| `doc` | no | Text for people. |

Rules:

- `to` is a type of the same set (manifest 3) and of the same kind as the
  source: a block type maps to a block type, and so on. It differs from
  the source.
- The list MUST NOT be empty, MUST NOT have more than 8 entries, and MUST
  NOT name a target twice.
- Every key of `props` MUST be a member of the target. Every core member
  of the target MUST be a key of `props`.
- A set MUST NOT contain a fallback cycle.

`fallback` is advisory for readers. A client ignores it.

### Expressions

An expression reads the source item and gives one JSON value, or nothing.
Its input is `{"label": <label>, "props": <decoded props>}`:

- `label` is the item's effective label: its `label`, or when that is
  absent or empty, the id for a block or markup entry and the name part of
  the kind for a link (core 3, 4, 5).
- `props` is the source props decoded against the source type (manifest
  4), so defaults apply and bad values are already replaced.

An expression is an object with exactly one of these members:

| Member | Other members | Result |
|---|---|---|
| `value` | none | The given JSON value. |
| `from` | `map`, `else` | The value at the pointer, or nothing when it does not resolve. With `map`: a string value that is a key of `map` gives the mapped value; any other value, or nothing, gives `else`, or nothing when `else` is absent. |
| `template` | none | A string (below). |
| `each` | `to` | The value at the pointer must be an array, else nothing. Each element gives `to` evaluated with the element as input. Elements that give nothing are dropped. |
| `object` | none | An object. Each member is an expression. Members that give nothing are left out. |

- The values of `value`, `map` and `else` are JSON literals, not
  expressions.
- `else` needs `map`. `to` belongs to `each` and is required there.
- No `each` appears anywhere inside the `to` of an `each`. This keeps the
  output linear in the size of the source.
- A pointer is a JSON pointer (RFC 6901): the empty string, or `/` tokens
  where `~` is followed only by `0` or `1`. A malformed pointer makes the
  manifest invalid. A token on an array resolves only when it is a decimal
  without leading zeros that is in range; `-` never resolves. Inside
  `each`, the pointer is relative to the element.

**Templates.** A template is text. `{{` writes `{` and `}}` writes `}`.
Any other `{` starts a pointer that ends at the next `}`; the pointer
cannot hold `{` or `}`. A `{` without a closing `}`, or a lone `}`, makes
the manifest invalid. The template is read from left to right, so
`{/a}}` is the pointer `/a` followed by a lone `}`, which is invalid.

Each pointer is replaced by the text of its value:

- a string: as is;
- a number: as ECMAScript Number::toString writes it, as in RFC 8785
  section 3.2.2.3 (so `2.0` is `2`, `-0` is `0`, `1e21` is `1e+21`);
- a boolean: `true` or `false`;
- anything else, or nothing: the empty string.

### Applying an entry

To apply an entry to an item:

1. Decode the source props. When they fail to decode (`ok` false), the
   entry fails.
2. Evaluate `props`. A member that gives nothing is left out.
3. Decode the result against the target type. When it fails, the entry
   fails. The item's new props are the decoded `value`, encoded as in
   manifest 4.3: every member, defaults included. Problems with optional
   members are logged; with strict checking (manifest 4.4) they are
   errors.
4. Evaluate `label`. A string is the new label. Nothing keeps the
   effective label. Any other value fails the entry.

The new label is written out when it differs from the default of the new
type. So a link of kind `depends@1` with no label that becomes
`related@1` gets the label `depends`.

### Routes

For an item of type `T` and the caps `C`, the **renderable** types are `C`
and the baseline. When `T` is renderable, the item is left as it is.

Otherwise the runtime tries **candidate routes** in this order, with a
budget of 4 steps:

1. Each entry of `T`, in order, whose `to` is renderable, as a route of
   one step.
2. Then, for each entry of `T`, in order, whose `to` is not renderable
   and has entries: the candidate routes of `to` with a budget one less,
   each with this step in front. A budget of 0 gives no candidates.

The runtime applies the candidates in order. The first one whose steps
all succeed gives the item. It builds only the first 8 candidates, since
no more can be tried; with at most 8 entries per type, finding them visits
at most 8 + 8^2 + 8^3 + 8^4 = 4680 entries. It computes them once per
source type and page. It stops after 8 entry applications per item,
counting steps of a candidate again when a later candidate shares them.
When no candidate succeeds, the item becomes the **last resort**: the
baseline type of its kind (`entry@1`, `section@1` or `related@1`) with its
effective label and no props. The runtime logs the failure, and with
strict checking it is an error.

The last resort is close to what an old client would show anyway: an
unsupported placeholder with the label (core 18.4).

Core 18.3 says a server sends the highest version of a type in the caps.
A route reaches the first renderable target in entry order, so a
vocabulary lists newer targets first.

### What a fallback changes

A fallback replaces an item's type (or kind), `label` and `props`. It
keeps everything else: `id`, `class`, `v`, `parent`, `start`, `end`, `at`,
`axis`, `from` and `to`. A decoration that no longer applies to the new
type is left out (core 20.2).

So a fallback never adds, removes or moves an item. The same user sees the
same items whatever the caps (core 15).

### Selectors

An action's scope may select by `type` (blocks) or `kind` (markup) (core
6.2, 6.4). Fallback can change which items such a selector matches. For
each selector member `type` with value `X`, after the items are rewritten:

1. `before` is the set of blocks whose type was `X` on the provider's
   page.
2. When `before` is not empty and all its blocks now have one type `Y`
   that is not `X`, the member becomes `Y`. Otherwise it stays as it is.
3. `after` is the set of blocks whose type is now the member's value.
4. When `before` and `after` differ, or the blocks of `before` now have
   more than one type, the selector gets the member `"unmatched":
   "fallback"`. A selector with an unknown member never matches (core
   6.2), so old clients do not offer the action. The runtime logs it, and
   with strict checking it is an error.

The same holds for `kind` over markup entries. Ids, `parent` and `class`
do not change, so they do not change the match.

So a selector matches exactly the items it matched before, or nothing. A
server that checks a submit against the page before fallback may accept
an action that the client was not offered. That is harmless: the server
decides every submit (core 7.1).

### Placeholders

A `{props.<name>}` placeholder (core 6.6) reads a prop of the subject.
When the value of prop `<name>` of a rewritten item, read as the
placeholder reads it (a string, or no value), differs after fallback,
every action whose `to` or `until` reads `{props.<name>}` gets that
placeholder replaced by `{unmatched}`. An unknown placeholder has no
value, so old clients do not offer the action, rather than open another
path. The runtime logs it.

A vocabulary keeps such actions working by copying the prop: `"slug":
{"from": "/props/slug"}`.

### Code fallbacks

A server MAY register a function for a step `T -> U` that the manifest
declares. The function replaces the entry's expressions for that step.
It cannot add steps, so routes stay a function of `T`, the caps and the
catalog, and the cycle check still holds.

The function gets the request context and a read-only item: `id`, `type`,
`label` (effective) and the decoded props. It returns the new label and
raw props. The runtime then goes on from step 3 of "Applying an entry".
An error, a panic or an expired context fails the step.

- A server checks each registered step when it starts: both names are
  canonical, in the set, of the same kind, and the manifest declares the
  step.
- The function runs for each item of type `T` on every page and stream
  wake. It MUST authorize any data it reads, as a provider does.
- The runtime logs the step and an error code, never the error text,
  which can carry values.

Go:

```go
type FallbackItem struct {
	ID, Type, Label string
	Props           map[string]any
}
type CodeFallback struct {
	From, To string
	Map      func(ctx context.Context, it FallbackItem) (label string, props halyard.Props, err error)
}
// server.Options.Fallbacks []halyard.CodeFallback
```

Elixir:

```elixir
fallbacks: [{"card@2", "card@1", &MyApp.Cards.v2_to_v1/2}]
# v2_to_v1(conn, item) :: {:ok, label, props} | {:error, term}
```

TypeScript has the expression evaluator and the pass without code
fallbacks: `ts/` has no server. It runs the vectors.

### Where the runtime applies it

The server applies the fallback:

- to every page a provider returns, before the navigation fallback,
  strict checking and diffing;
- to a page frame in an outcome a provider returns;
- to a patch or edit frame in an outcome a provider returns that holds a
  type that is not renderable, in `blocks`, `markup` or `ops`: the runtime
  drops the frame. A stored outcome then gets the page after the submit,
  as when it has no frame; a refused outcome is sent without one. The
  runtime cannot rewrite selectors without the whole page.

Patch and edit frames that the runtime computes come from pages that were
already rewritten. A rewritten action differs from the old one, so the
diff is then a page frame.

The fallback applies only to types outside the caps and the baseline. A
provider that builds older types itself keeps working unchanged.

Libraries export the pass, so a provider can check a submit against the
page the client saw.

### Compatibility

`fallback` adds this row to manifest section 5:

| Change | Verdict |
|---|---|
| Add, change or remove `fallback` | ok |

Clients ignore `fallback`, so no change to it breaks a client. The
manifest schema now allows the member. Halyard is pre-v1, and tools of
v0.1.x, which reject unknown members, are not supported.

### Vectors

A new op `fallback`: input a set of manifests, caps and a page; output the
page after fallback, or `"error"` under strict checking. Cases: one step,
two steps, the order of entries, a failed step falling to the next
candidate, the budget, `map` with and without `else`, template escapes and
number forms, `each` with dropped elements, defaults written out, the last
resort, the link label default, decorations dropped, selectors rewritten,
widening selectors made unmatched, and placeholders made unmatched.
Vectors compare JSON values, not bytes.

## Threat model

Assets: the user's view of their data; the server's capacity; the
integrity of what the client shows.

Actors: a vocabulary author, a server author, a malicious client, and a
user with access to some data.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A fallback copies data the old type did not show into a visible member. | The user sees data in an old client they would not see in a new one. | A fallback only reads the item's own props and label. The provider already authorized them for this user (core 15). | None beyond what the provider put in the item. |
| T2 | A code fallback fetches extra data. | Data that the provider did not authorize reaches the page. | The function MUST authorize as a provider does. It gets the request context for that. | Server author error. |
| T3 | A fallback drops data the user must see. | The old client hides a warning, such as a blocked status. | Core 18.3 already requires carrying it into the baseline. The last resort keeps the label. | Author error. |
| T4 | A manifest with deep or wide expressions or fallback lists. | CPU or memory on the server per item. | No `each` inside `each`; output linear in the source. At most 8 entries per type, 4 steps per route, 8 candidates built and 8 entry applications per item. Candidates are computed once per type and page. A client chooses only caps, so it cannot raise these bounds. | A large source list costs linear time, as encoding it does. Finding candidates visits up to 4680 entries per type and page. |
| T5 | A fallback cycle. | Endless loop. | Cycles are invalid in a set. Code cannot add steps. The step budget bounds the depth of the search. | None. |
| T6 | Fallback widens or narrows a selector. | An action shows on items it was not meant for. | The match is compared before and after; a changed selector never matches. | Old clients lose that action until the author changes the selector or the mapping. Logged; strict checking finds it in tests. |
| T7 | A `{props.<name>}` placeholder reads a changed prop. | An action opens another path than the server meant. | The placeholder becomes unknown, so the action is not offered. | Old clients lose that action. Logged. |
| T8 | A fallback changes ids, classes, `v` or the tree. | Actions apply to the wrong items, or preconditions break. | The runtime keeps those members. A fallback returns label and props only. | None. |
| T9 | A provider's patch or edit frame brings in an item outside the caps. | Selectors on the client widen, which the runtime cannot see. | The runtime drops such a frame and sends the page after the submit. | One larger frame. |
| T10 | Pages differ by caps, and a cache serves one to another client. | Wrong types for that client. | Per-user caches already key on caps (core 15). The runtime keeps no route cache keyed by client caps. | None new. |
| T11 | A client forges caps to get a different rendering. | Nothing new: it gets the same items in other types. | Caps only choose how a page is drawn. | None. |
| T12 | Template text holds markup. | Script injection in a client. | Labels and props are text; clients MUST NOT interpret them (core 15). | None new. |
| T13 | A failed step, or a code fallback's error, is logged with values. | User data in logs. | Logs name the item id, the step and a reason code, never values or error text. | Item ids in logs, as today. |
| T14 | A code fallback hangs or panics. | A stalled or failed page. | A panic or an expired context fails the step, which falls to the next candidate. | The request still waits for the function until its context ends. |

## Changes

- Note: this file.
- Spec: manifest.md 2.2 (the member), a new section 6 (fallback), section
  5 (one row); core 18.3 (a server MAY derive older types this way, and a
  route chosen this way conforms).
- Schema: `manifest.schema.json`.
- Vectors: op `fallback`.
- Go: `manifest` parses, validates and evaluates fallbacks; `halyard`
  has the pass; `server` applies it, with `Options.Fallbacks`.
- Elixir: `Halyard.Manifest` parses and validates; `Halyard.Fallback`
  evaluates and applies; `Halyard.Plug` option `:fallbacks`.
- TypeScript: manifest type, evaluator and the pass, for the vectors.

## Later

- Lens fallback with a mapping for page props.
- Typed code fallbacks from generated code, such as
  `func(CardV2) (CardV1, error)`.

## Design review

One review. Changes made:

- Selectors: the match is compared before and after fallback, for every
  `type` and `kind` member, not only those naming a rewritten type. A
  changed selector never matches instead of failing the page (T6). The
  first draft missed selectors that already named the target type, and
  failed pages with native `entry@1` blocks.
- A failed step tries the next candidate route before the last resort,
  within a budget of 8 entry applications.
- The props on the wire are the decoded value, encoded with defaults.
- Numbers in templates follow ECMAScript Number::toString. The template
  and pointer grammars are exact, and malformed ones are manifest errors.
  `map` and `else` are literals.
- Provider patch and edit frames with items outside the caps are dropped
  and replaced by the page after the submit (T9). Edit `ops` count.
- `{props.<name>}` placeholders that read a changed prop become unknown
  (T7).
- Code fallbacks only replace declared steps, get a read-only item with
  its id, are checked at startup, and log codes only (T13, T14).
- `to` must be in the set.
- The expression input and the kept label are the effective label. A
  link label is written out when the default would change.
- The route search is a depth-first search with the remaining step
  budget. A later PR check added a cap of 8 entries per type and stops the
  search after 8 candidates, so the work per type is bounded (T4).
  Core 18.3 is amended, and the spec tells authors to list newer targets
  first. Not taken: a tool warning for entry lists that put an older
  version first; there is no check tool yet.
- No route cache keyed by client caps (T10).
- The status no longer contradicts the compatibility section.

Not taken: an error page when a selector widens. Old clients lose one
action instead of the page.
