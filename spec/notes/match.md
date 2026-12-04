# Match keys: pairing items across pages

Status: accepted and implemented. The normative text is core 4.5; this note
records the reasons, the threat model and the design review.

## Problem

A client can animate between two states of one page, because ids are stable
within a page. It cannot tell that a row on one page and a card on another
are the same thing. Ids are unique within one page only (core 3), so equal
ids on two pages prove nothing. Only the server knows.

With that knowledge a client can move an item from one screen into the next,
as Keynote's "magic move" does, and back again.

## Goals

- The server says which items are the same thing. The client decides what to
  do with that.
- Web, native, desktop and terminal clients can all follow the rules.

Non-goals:

- Animation names, durations, curves or haptics on the wire.
- Pairing parts of a block, such as a title or an avatar. A later proposal
  may name parts in manifests.
- A page-level key. See "Open questions".
- Saying what kind of step opens a page. `navigation.md` covers that.

## Design

### The member

Blocks and markup gain an optional member `match`.

```json
{"id": "TKT-1", "type": "card@1", "label": "Fix login", "match": "ticket:TKT-1"}
```

| Field | Required | Meaning |
|---|---|---|
| `match` | no | Opaque string. Items with equal `match` stand for the same thing. |

A `match` is **well formed** when it is 1 to 128 characters of printable
ASCII (U+0020 to U+007E). This avoids differences between languages in
Unicode normalisation, invalid text and length. It is **usable** on a page
when it is well formed and exactly one block or markup entry on that page
carries it.

A client ignores a `match` that is not usable. The page stays valid. A
`match` that is not a string reads as absent, so libraries MUST decode it
tolerantly. Clients compare keys byte for byte and read nothing else from
them.

### Pairing

A pairing takes an old page, a new page, and whether they are two states of
**one page**: the same screen of one client, with equal `Page.path` strings.
A change of query, such as a filter or sort, therefore gives another page,
and only keys pair across it.

1. Pair each old item with the new item that has the same usable `match`. A
   block may pair with a markup entry.
2. For one page only: pair each remaining old block with the remaining new
   block of the same `id`, and likewise for markup, when both have no
   `match`, or both have the same well-formed `match`. Any other difference
   means the server may mean two different things.

Each item is in at most one pair. Across two pages, ids never pair. An item
that gains or loses a key is therefore not paired by id in that step.

The result lists pairs of old id and new id: first those whose new item is a
block, in block order, then markup, in markup order. An invalid page (core
12) gives no pairs.

A client pairs the pages it displays, including optimistic changes (6.7). It
pairs once per navigation step, against the page it displays first. A later
fetch of that page is an ordinary change within one page.

### Server rules

- A server MUST NOT give two different things the same key, on one page or
  across pages. It SHOULD build a key from a kind and an id that never
  changes, such as `ticket:1042`.
- A server MUST NOT build a key from text a user can edit, and SHOULD NOT
  put personal data in it.
- A server SHOULD give one thing the same key on every page it appears on.
- A server SHOULD keep a key stable while the thing exists.
- A server that falls back to a baseline type (18.3) keeps the item's
  `match`.

### Client rules

- A client MAY ignore `match`, and MAY ignore any pair.
- `match` never carries information. Anything the user must see MUST NOT
  depend on it, or on motion.
- A client MUST pair only pages from one server. The application MUST drop
  what is kept for pairing when its credentials or server change.
- A client shows content of a held page during motion only when it would
  show that page without motion.
- On `gone`, or 403, a client stops any running motion and drops what it
  kept of that page.
- Motion MUST NOT redirect input. Moving copies take no input. Input acts on
  the item the user saw when they started it, or is ignored.
- Focus, an open form or a confirmation never moves to an item with another
  `id` because of a pair.
- An item the client does not draw as a box takes no part in motion. When an
  item and its ancestor are both paired, the client draws the inner item
  once.

Motion is not specified. Guidance for renderers, not part of the spec:
honour the platform's reduced motion setting, keep motion interruptible,
and switch without motion when the paired item is not on screen. There
is no pair until the client holds the new page, so it does not guess where an
item will land. With a held page, such as on back or after a prefetch
(`prefetch.md`), it can pair at once. A client may also use pairs to keep scroll position.

### Compatibility

- No caps name is needed, because ignoring `match` is always safe.
- A changed `match` is a change to the item. The diff rule (9) puts it in a
  patch. `match` is not a structural member.
- Tree and flatten (4.3, 4.4) keep `match`. A library that rebuilds blocks
  or markup member by member must copy it.
- The outline (13) ignores it. Manifests do not change.
- `subject`, selectors (6.2) and placeholders (6.6) do not read it.

## Threat model

The server is already trusted for page content. The assets are what the user
may see and a responsive client.

| Threat | Mitigation |
|---|---|
| A key reveals data, such as an email address or the id of a hidden item. | A server MUST build keys only from data the user may read on that page, and SHOULD NOT use personal data. Keys follow the per-user rules of core 15. |
| One key for two things, by mistake or through user-chosen text, makes one item turn into another. | The server rules on uniqueness: a kind and a fixed id, never editable text. Duplicates on one page are ignored. |
| A move changes what a tap or key press acts on. | The client rules on input and focus. |
| A key reaches logs or third parties. | A client SHOULD NOT log, persist or send keys. |
| A key injects code or style, for example into a CSS name. | A client MUST NOT interpret a key as markup, style or code. A web client that animates with keys MUST map each key to a name it generates. |
| Long or repeated keys cost memory or time. | The 128 character limit, ignored duplicates, and one dictionary lookup per item. The core does not limit the number of items, so pairing a very large page can take seconds. This risk remains. |
| Kept snapshots of old pages grow without bound, or outlive the user's session. | A client keeps them only for screens it can return to, and drops them on sign-out or a server change. |
| Content the user lost access to is shown during a move. | Motion shows only what would be shown without it, and stops on `gone` or 403. A held page may still be out of date, as it is today. |
| The SwiftUI renderer cannot see a token change, so it does not drop pairing state itself. | Remaining risk: the application creates a new app object when the user or server changes (`swift/MATCH.md`). |
| A move suggests two items are the same when they are not. | Only the server sets keys, and it already controls both pages. |
| A client treats a key as proof of identity for a submit. | Submits name ids and actions (7). The server re-checks them (7.1). A key is never sent back. |

## Alternatives

| Alternative | Why not |
|---|---|
| Pair equal ids across pages. | Ids are only unique per page, so equal ids would produce wrong moves. |
| Pair a block with the next page's `subject`. | It covers only list to detail, and relies on a convention the core does not state. |
| Put the target on the action that opens a page. | A page is reached in many ways, and back needs the reverse. |
| Make it a decoration. | A decoration describes one item and needs caps. A match relates two items. |
| A `match` prop in each vocabulary. | The core reads no props, and pairing must work across vocabularies. |

## Test vectors

The op `pair`, with inputs `page`, `new` and `same` (boolean), expecting a
list of `[old id, new id]`. Cases:

- across pages: equal keys pair, equal ids do not;
- block to markup;
- one page: id pairing, key pairing across an id change, and no id pairing
  when both keys differ;
- one side of an id pair has no key;
- a key used twice, an empty key, keys of 128 and 129 characters;
- a key with a non-ASCII or control character, a number and `null`;
- an id pair refused because one side lacks a key, or because the keys
  differ while one is used twice;
- an invalid page.

## Evidence

A SwiftUI spike showed that the key is enough to pair items. It compared a
custom overlay, which moved a row into the matching header but lost swipe
back, with the system zoom, which keeps swipe back but grows the row into the
whole page. The zoom shipped; `swift/MATCH.md` records what shipped and how it
differs from the client rules.

Only SwiftUI has animated with keys. Web and Android have not, and nested
moves are untested.

## Open questions

- **Page-level key.** A lens that draws a detail header from `title` and
  `props` has no item to carry a key. Add a page member when a client needs
  it. Adding it later is additive.
- **Parts.** A manifest could mark a prop as a named part, so that paired
  items also pair their titles or avatars across types.
- **One key, several items.** A page may show one thing twice, for example in
  a list and a summary. This proposal then ignores the key. Preferring the
  first item would need a rule for which one is meant.

## Design review

One independent review, done by reading, found these. All are addressed
above.

1. The id fallback paired items whose keys differed when one key was unusable.
2. "One page" relied on a user the client cannot know.
3. Nothing forbade one key for two things.
4. A move back could show a held page the user had lost.
5. Moves could change what input acts on.
6. Nested and undrawn pairs were undefined.
7. Non-strings and Unicode keys behave differently between libraries.

Still unproven: nested moves on web.
