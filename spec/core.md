# Halyard core specification

Version: 2.1-draft. Status: draft.

Halyard is a protocol for server-driven user interfaces. A server sends
**pages**. A generic client draws them, lets the user act on them, and keeps
them fresh. The client knows nothing about the server's domain.

This document defines the core: the page structure, actions, submits,
frames, the shell, the HTTP binding, type names, capabilities, decorations
and the rules for evolution. It defines one small **baseline vocabulary** that every
client renders (section 17). Other block types, markup kinds, link kinds and
lenses come from other vocabularies, such as `halyard-components`. Each
vocabulary is described by a **manifest** (`manifest.md`). The core defines
how any client renders any page with the baseline alone: the **outline**.

The core reads no key inside `props`. Props belong to the vocabulary that
defines the type.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Terms

- **Page**: one screen's content, as one JSON document.
- **Block**: one item on a page, such as a card or a row. Blocks are flat: no
  block holds another block.
- **Markup**: a stand-off annotation over a range of blocks, such as a lane
  or a section. Markup nests; it forms the page's structure.
- **Link**: a typed edge between two blocks.
- **Action**: something the user may do. Every action has a scope: the page,
  markup, a block, a field of a block, or a gesture.
- **Class**: a named set of capabilities. A block points to one class. Many
  blocks share a class, so capabilities are sent once per page, not once per
  block.
- **Vocabulary**: a named set of block types, markup kinds, link kinds and
  lenses, with the props each one takes. A manifest describes it.
- **Type name**: the name and major version of a block type, markup kind,
  link kind, lens or decoration, such as `halyard-ui.card@2` (section 2.1).
- **Lens**: how a vocabulary draws a whole page, such as a board.
- **Decoration**: a presentation effect on a block or markup, such as a
  card surface (section 20). A client may always ignore one.
- **Baseline**: the vocabulary `halyard` that every client renders
  (section 17).
- **Outline**: the rendering every client can produce from the core and the
  baseline alone.
- **Caps**: the type names a client renders (section 18).
- **Frame**: a message that brings a page up to date.
- **Position**: an opaque string that identifies a page state.

## 2. Page

```json
{
  "halyard": "2.1",
  "path": "/board/tickets",
  "title": "Ticket board",
  "subject": "TKT-1",
  "position": "p42",
  "lens": "halyard-ui.board@1",
  "props": {"columns": ["status"]},
  "blocks": [],
  "markup": [],
  "links": [],
  "actions": [],
  "classes": {},
  "warnings": []
}
```

| Field | Required | Meaning |
|---|---|---|
| `halyard` | yes | Core version, `major.minor`. |
| `path` | yes | The page's address on its server, including any query the page depends on. Opaque to the client except for the HTTP binding and query forms (6.5.1). |
| `title` | yes | Page title. |
| `subject` | no | Id of the thing the page is about, for pages about one item. |
| `facts` | no | Short facts about the page, shown with the title (2.2). |
| `position` | yes | Opaque. Changes when the page changes. Clients compare for equality only. |
| `lens` | no | The type name of a lens. Absent or not rendered by the client: the client renders the outline. |
| `props` | no | Data for the lens, as its manifest declares. The core does not interpret it. |
| `blocks` | yes | Blocks in document order. |
| `markup` | no | Stand-off markup. |
| `links` | no | Links between blocks. |
| `actions` | no | Actions on this page. |
| `classes` | no | Class id to class. |
| `warnings` | no | Problems the user should see (section 8). |
| `regions` | no | Places beside this screen where the client shows live pages, such as a panel of details (10.2). |
| `menu` | no | The path of the menu page of this screen, in place of the shell's (10.6). |
| `decor` | no | Decorations of the page, drawn with its title (section 20). |

An absent optional list or map means the same as an empty one, everywhere in
this specification.

A submit sends `path` back (section 7), so a server that builds a page from
a query MUST keep the query in `path`.

### 2.1 Type names

Block `type`, markup `kind`, link `kind`, the page `lens` and a
decoration's `name` are **type names**. A type name is `vocab.name@major`:

- `vocab` is the name of the vocabulary that defines the type, such as
  `halyard` for the baseline. It matches `[a-z][a-z0-9-]*`.
- `name` matches `[a-z][a-z0-9-]*`. It is the **name part**.
- `major` is a positive integer without leading zeros, at most 9 digits.
- There is exactly one `.` and one `@`, in that order. Every part is
  present: `card`, `card@1`, `ui.card` and `a.b.c@1` name no type.

Two type names are equal when they are equal byte for byte. No vocabulary
is special: the baseline's types are `halyard.entry@1`,
`halyard.input@1`, `halyard.section@1`, `halyard.form@1` and
`halyard.related@1`.

A new major version is a new type. A client that renders `halyard-ui.card@1` does not
render `halyard-ui.card@2` unless it says so in its caps. Minor changes within a major
version follow the compatibility rules in `manifest.md`.

A value that does not match the grammar names no type. A client renders it
as an unsupported type.

### 2.2 Facts

`facts` is a short list of facts about the page, such as its status, a
key, an owner or a due date. Each entry is a struct `fact` (17): a label,
a value and an optional tone and action. Every client shows the facts in
its header, with the title.

```json
"facts": [
  {"label": "Status", "value": "In review", "tone": "waiting", "action": "status"},
  {"label": "Deadline", "value": "3 dec. 2026", "kind": "date", "raw": "2026-12-03"}
]
```

A server:

- sends at most 4 facts, with at most 120 code points of `label` and
  `value` together, summed over all facts (17);
- sends a `value` that is not blank and states the fact on its own: "In
  review" with tone `waiting`, never a bare colour. A fact with a tone
  other than `neutral` SHOULD have a value that reads without its label;
- SHOULD NOT put instructions, prompts or text that reads as client state,
  such as "Saved" or "Signed in", in a fact;
- sets `action`, when it is not empty, to the id of an action of the page
  whose scope level is `page`. The page action menu offers that action as
  usual. The fact is a second way to reach it, never the only one;
- sends facts in reading order. The first is the most important.

A client reads facts as section 19 says. Then:

- **Cap.** It keeps the first 8 entries of the list and cuts each label
  and value to 256 code points. It reports anything it cuts. Entries it
  drops count toward the 8.
- **Place.** It shows every fact it keeps, in order, in its header. Where
  the title has room, the facts go on the title's line. Otherwise they go
  on a facts row below the title, inside the header, and wrap within that
  row. A client never moves facts into the body and never hides them
  behind a control.
- **Clip.** A client MAY clip the facts of a page over the server budget
  (17) to fit its header, such as to a few lines, and only then. It
  marks the clip, such as with "…", and reports it. Within the budget it
  shows every fact it keeps in full.
- **Tone.** It draws a fact with a tone other than `neutral` emphasised by
  its own means, such as a pill, a colour, bold or an icon. It MAY then
  show the value without the label, but the label stays the start of the
  fact's accessible name, and of its tooltip or hint where the platform
  has one. A client MAY ignore tone and draw every fact as neutral. A
  neutral fact shows its label and its value, such as "Deadline 3 dec.
  2026".
- **Typed values.** It formats a typed value as for `halyard.field` (17)
  and MAY show its own formatting of `raw`.
- **Action.** A fact runs its `action` when that names a page action the
  client offers (6.1.1) and can run now. Otherwise the fact is drawn as
  plain text. An `action` that names no action of scope level `page` on
  the page reads as empty and is reported (19).
- **Name.** A fact's accessible name is its label, a comma and its value.
  An actionable fact has the action's label as its hint.
- **Text.** A label or value is plain text: no markup, no links. Before
  it shows one, the client replaces control characters and bidi controls
  with spaces, as for notices (7.3).
- **Client state.** A client draws its own indicators, such as sending,
  connection and sign-in, apart from the facts, so page content cannot
  pass for client state.

A page over the server budget, but within the cap, is shown and
reported, clipped at most as the rule above allows. It stays valid: this
is not an error of section 12.

## 3. Block

```json
{
  "id": "TKT-1",
  "type": "halyard.entry@1",
  "label": "Fix login",
  "props": {
    "text": "Longer description",
    "fields": [{"field": "priority", "label": "Priority", "value": "high"}]
  },
  "class": "c1",
  "v": {"priority": "7f3a", "status": "19bc"}
}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's blocks, markup and marks. |
| `type` | yes | A type name (2.1). |
| `label` | no | Plain text. The block's name and accessible name. No default: see Name below. |
| `match` | no | Opaque string. Items with equal `match` stand for the same thing (4.5). |
| `props` | no | Data for the type, as its manifest declares. |
| `class` | no | A key of `Page.classes`. |
| `v` | no | Version token per field, for preconditions (section 7). |
| `decor` | no | Decorations, outermost first (section 20). |
| `marks` | no | Marked passages of the block's text (3.1). |

Version tokens SHOULD be per field, not per row: a write to one field
changes only that field's token. With per-row tokens, a quick edit of a
second field after an edit of the first is refused as `stale` (7.3).

`label` is a core member, not a prop, because the label is how a user
knows a block: keyboard and screen-reader use, the drop twin (6.4), focus
and problems name a block by its label when it has one.

**Name.** A block's name is its `label`. A block whose `label` is absent
or the empty string has no name. The test is on the string as sent, as
for markup (4.6); a server SHOULD NOT send a label of only white space.

An id is a key for the server, the outline text (13) and developer tools
such as an inspector. A client MUST NOT show or announce an id to the
user, as a name or in any other place. This holds for the ids of blocks,
markup, marks, links and regions, and for values that are ids, such as a
relation value. For a block without a name:

- The client draws its content with no caption, and sets no accessible
  name from the label. The content names it where it can.
- A control that stands for the block, such as a link, a button or a
  drag handle, still gets an accessible name: a neutral word in the
  user's language, such as "Item".
- A message about the block, such as a problem or an announcement, uses
  the same neutral word. The client also shows a problem on the block
  itself.
- The client leaves it out where the user picks a block by its name:
  relation choices and suggestions (6.5.2), search results (10.5) and
  menu entries (10.6).

A server SHOULD label every block that a user must find or pick. Ids
still reach the client in pages, paths and values, so this rule keeps
ids off the screen but does not hide them: a server MUST NOT put a
secret in an id.

### 3.1 Marks

A mark is a passage of a block's text that the server points out, such
as text a comment is about. Actions on marks (6.2) let the user open or
change what the mark stands for.

```json
{"id": "TKT-1", "type": "halyard.entry@1", "label": "Fix login",
 "props": {"text": "The token expires after one hour."},
 "marks": [{"id": "c:17", "start": 4, "end": 9, "label": "Comment by Ann", "class": "own"}]}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | A non-empty string, unique among the page's blocks, markup and marks. |
| `start`, `end` | yes | Offsets into the block's string prop `text`: the mark covers the code points from `start` up to, not including, `end`. |
| `label` | yes | Plain text, 1 to 256 code points. The mark's accessible name. |
| `class` | no | A key of `Page.classes`: the mark's capabilities (6.3). |

Offsets count the Unicode code points of `text` as sent. For Markdown
that is the source, not the displayed text. A `\u` escape of a lone
surrogate counts as one code point. The core reads `text` only to check
offsets; how the block shows its text is up to its renderer. The server
decides what a mark covers. Clients never search for text.

A client ignores a mark that is not an object, or whose `id` is not a
non-empty string, whose `start` or `end` is not an integer, whose `start`
is negative, whose `end` is not greater than `start` or is past the end
of `text`, or whose `label` is not a string of 1 to 256 code points. It
ignores every mark of a block whose `text` prop is absent or not a
string, and every entry of `marks` after the first 256. A `marks` that
is not a list reads as absent. An ignored mark still counts for
`duplicate_id` (12) when its `id` is a non-empty string.

Marks may overlap. A client draws each mark it keeps over the text it
covers, for example as a background, and keeps the text and any link in
it as they are: a link inside a mark keeps its own click. Where a mark
covers text the client does not display as text, such as Markdown syntax
or a picture, the client MAY draw it on the nearest element it displays,
such as a badge on the picture, or not draw it. A mark whose ends split a
grapheme cluster is drawn as the client sees fit.

Every mark the client keeps is reachable without a pointer: the client
lists the marks of a block, by label in mark order, where it lists the
block's actions, each with the actions that apply to it, even when none
do. Activating a drawn mark offers the same actions, or runs the only
one. Where marks overlap, the client lets the user pick the mark first.

A server finds each passage again whenever it builds the page. A mark
whose passage it no longer finds is left out; what it stands for, such
as a comment, is shown elsewhere, for example as detached in a thread.
Marks are not structure (9): a patch that replaces a block replaces its
marks. Marks have no `v`: a mark action sends no preconditions, and has
no optimistic change (6.7).

## 4. Markup

```json
{"id": "lane:ready", "kind": "halyard-ui.lane@1", "label": "Ready", "parent": "group:high",
 "start": "TKT-1", "end": "TKT-9", "props": {"count": 12}}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's blocks, markup and marks. |
| `kind` | yes | A type name (2.1). |
| `label` | no | Plain text. The markup's accessible name. No default: markup without a label is layout (4.6). |
| `match` | no | Opaque string. Items with equal `match` stand for the same thing (4.5). |
| `parent` | no | The enclosing markup's id. Absent: the page root. |
| `start`, `end` | no | First and last block covered, inclusive, in block order. Both or neither. |
| `at` | no | For empty markup only: the block id it sits before. |
| `props` | no | Data for the kind, as its manifest declares. |
| `v` | no | Version token per field, for preconditions. Used by forms (6.5). |
| `decor` | no | Decorations, outermost first (section 20). |

### 4.1 Range markup

Markup with `start` and `end` covers every block from `start` to `end` in
block order. A range MUST lie within its parent's range. Two markup entries
with the same parent MUST NOT overlap.

### 4.2 Empty markup

Markup without `start` and `end` covers no block, such as an empty lane. It
sits inside its parent, before the child that contains block `at`. Without
`at` it sits at the end of its parent. `at` MUST name a block inside the
parent's range.

### 4.3 The tree

The client resolves blocks and markup into one tree. The root holds every
block and markup entry whose parent is the root. A markup node holds:

1. its child markup (entries whose `parent` is its id), and
2. the blocks in its range that no child markup covers.

Children are ordered by their first block. Empty markup is placed before the
child that contains its `at` block, or last. Among nodes at the same place,
markup order in `Page.markup` decides.

### 4.4 Flattening a tree

A tree flattens back to blocks and markup deterministically. Walk the tree
depth first. Blocks are emitted in walk order. Each markup entry is emitted
in walk order (parents before children); its `start` and `end` are the first
and last block in its subtree. A markup entry whose subtree holds no block is
empty: its `at` is the first block that follows it inside its parent's
subtree, or absent when none follows. Optimistic changes (6.7) edit the tree
and flatten it.

A page is **invalid** when the tree cannot be built. Section 12 lists the
error codes. A client MUST NOT render an invalid page; it shows the error and
the page title.

### 4.5 Match keys and pairing

A `match` on a block or markup entry says which thing the item stands for,
across pages. Only the server knows that two items on two pages are the same
thing: ids are unique within one page only (3).

A `match` is **well formed** when it is 1 to 128 characters of printable
ASCII (U+0020 to U+007E). It is **usable** on a page when it is well formed
and exactly one block or markup entry on that page carries it. A client
ignores a `match` that is not usable; the page stays valid. A `match` that
is not a string reads as absent, so libraries MUST decode it tolerantly.
Clients compare keys byte for byte and read nothing else from them.

A pairing takes an old page, a new page, and whether they are two states of
**one page**: the same screen of one client, with equal `path` strings.

1. Pair each old item with the new item that has the same usable `match`. A
   block may pair with a markup entry.
2. For one page only: pair each remaining old block with the remaining new
   block of the same `id`, and likewise for markup, when both have no
   `match`, or both have the same well-formed `match`.

Each item is in at most one pair. Across two pages, ids never pair. The
result lists pairs of old id and new id: first those whose new item is a
block, in block order, then markup, in markup order. An invalid page (12)
gives no pairs. A client pairs the pages it displays, including optimistic
changes (6.7), once per navigation step.

Server rules:

- A server MUST NOT give two different things the same key, on one page or
  across pages. It SHOULD build a key from a kind and an id that never
  changes, such as `ticket:1042`, and SHOULD give one thing the same key on
  every page it appears on.
- A server MUST NOT build a key from text a user can edit, MUST build it
  only from data the user may read on that page, and SHOULD NOT put
  personal data in it.
- A server that falls back to a baseline type (18.3) keeps the item's
  `match`.

Client rules:

- A client MAY ignore `match`, and MAY ignore any pair. Anything the user
  must see MUST NOT depend on it, or on motion.
- A client MUST pair only pages from one server, and drops what it kept for
  pairing when its credentials or server change.
- A client shows content of a held page during motion only when it would
  show that page without motion. On `gone`, or 403, it stops any motion and
  drops what it kept of that page.
- Motion MUST NOT redirect input: moving copies take no input, and input
  acts on the item the user saw when they started it, or is ignored. Focus,
  an open form or a confirmation never moves to an item with another `id`
  because of a pair.
- A client SHOULD NOT log, persist or send keys, and MUST NOT interpret a
  key as markup, style or code.

Motion is not specified: the wire carries no durations or easing. Guidance
for renderers, not a rule: honour the platform's reduced motion setting, and
switch without motion when the paired item is not on screen. A changed `match` is a change to the
item: the diff rule (9) puts it in a patch; it is not a structural member.
Tree and flatten (4.3, 4.4) keep it. The outline (13) ignores it.

### 4.6 Layout markup

Markup whose `label` is absent or the empty string is **layout
markup**. Any other label, including one of only spaces, makes the markup
meaningful. The test is on the exact string; clients do not trim it.

Layout markup only groups its children for a lens or a renderer. It:

- prints no line in the outline and adds no depth (section 13);
- is not a group, region or landmark for assistive technology, and has no
  accessible name;
- carries no actions: a `markup` level action never applies to it, and it
  is never a drop target (6.2, 6.4). A server MUST NOT offer either. A
  client leaves layout markup out before it matches a target, so a
  selector that matches only layout markup applies nowhere;
- draws no chrome of its own. A border or background comes only from a
  decoration (section 20).

Layout markup is otherwise ordinary markup: it is part of the tree, a
parent and a `parent` in a selector. A change to it is a structural change
for frames (section 9).

The core has no layout fields. Direction, columns and weights are props
and decorations of layout kinds in a vocabulary.
Empty layout markup is valid and draws nothing.

Reading and focus order is block order. Every page MUST make sense in
block order, as the outline. No layout markup, prop or decoration may
reorder or hide content. A renderer that places the children of markup
side by side MUST fill each row in block order, in the reading direction.

## 5. Link

```json
{"id": "d1", "kind": "halyard-ui.depends@1", "label": "blocks", "from": "TKT-1", "to": "TKT-2"}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's links. |
| `kind` | yes | A type name (2.1). |
| `label` | no | Plain text. Default: the name part of `kind`, such as `depends`. |
| `from`, `to` | yes | Block ids on the page. |
| `props` | no | Data for the kind, as its manifest declares. |

A link whose end is not on the page is ignored. A link has no decorations.

## 6. Actions and classes

### 6.1 Action

```json
{
  "id": "move",
  "kind": "submit",
  "label": "Move",
  "help": "Move to another column",
  "weight": "main",
  "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "lane"}},
  "key": "m",
  "touches": ["status"],
  "optimistic": "move"
}
```

Every action has the **shared members**:

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's actions. |
| `kind` | yes | What the action does (6.1.1). |
| `label` | yes | Short text. |
| `help` | no | Longer text. |
| `weight` | no | `main`, `other` (default), `decline` or `danger`. A hint for emphasis and placement (6.1.5). |
| `scope` | yes | Where the action applies (6.2). |
| `key` | no | A keyboard hint. It does not apply to vocabulary kinds (6.1.4). |
| `props` | no | Vocabulary data. For a core kind they are free-form: no manifest declares them, and the core does not interpret them, such as how a drag maps to values. For a vocabulary kind, the kind's manifest declares them (6.1.3). |

The other members belong to kinds:

| Kind | Members | Effect |
|---|---|---|
| `open` | `to` (required), `intent`, `region`, `prefetch`, `form` | Opens `to` (10.1), or opens it in a region (10.2.3). With `form`, it is a query form (6.5.1). |
| `submit` | `confirm`, `touches`, `optimistic`, `order`, `many`, `commit`, `form` | Sends a submit (section 7). The outcome decides what follows (6.1.2). |
| `dismiss` | `until`, `to`, `intent` | Dismisses the current screen, then opens `to`, if any (10.1). Gated by `nav@1`. |
| a vocabulary kind | `props`, as its manifest declares | Runs on the client (6.1.3). |

| Member | Meaning |
|---|---|
| `to` | A path to open. |
| `form` | The id of a form on the same page whose inputs the action sends (6.5). |
| `confirm` | A question the client asks the user before it sends the submit (6.1.5). |
| `touches` | Fields of the subject this action changes: of the subject block, or of the form for a form action (6.5). Drives preconditions. |
| `optimistic` | `move`, `set`, a vocabulary kind of optimism, or absent (6.7). |
| `order` | `queue` (default) or `any`: how the client sends the action's submits (7.3). |
| `many` | `true`: the action may be submitted for several blocks at once (6.8). |
| `commit` | `change`: a form action that sends each change the user keeps, with no button (6.5.4). Absent or any other value: a button. |
| `intent` | How to open `to`: `drill` (default), `task` or `replace` (10.1). |
| `until` | The path to go back to (10.1). |
| `region` | The `id` of a region to open `to` in (10.2.3). |
| `prefetch` | `intent` or `visible`: the client MAY fetch the filled `to` before the user chooses the action (10.3). |

A client ignores a member that does not belong to the action's kind. A
library's strict check (`manifest.md` 4.4) reports it to developers. So
`to` on a submit opens nothing and fills no placeholders.

Libraries v0.1 read a member `submit: true` instead of `kind`. A server
built on libraries v0.2 also writes `submit: true` on every action of kind
`submit`, so that v0.1 readers still see the submit. A client ignores
`submit`.

`order` says whether a submit waits for the client's earlier submits.
`queue` submits are sent one at a time, in the order made (7.3). An `any`
submit is sent at once; it suits only an action whose effect does not
depend on the order of other submits, such as adding one to a count. An
action with `touches` is always queued, whatever `order` says. A client
treats an unknown value as `queue`. Like `optimistic`, `order` is a hint.

#### 6.1.1 Kinds

There are two families of kinds:

- **Core kinds** are words that match `[a-z][a-z0-9-]*`: `open`, `submit`
  and `dismiss`. A value of that form is read as a core word; `permission`
  is an unknown core word.
- **Vocabulary kinds** are type names (2.1), such as
  `demo.permission@1`. A vocabulary declares them in its manifest
  (`manifest.md` 2.1). A client lists the ones it runs in its caps (18.2).
  They run on the client. They never send a submit; the only request
  one may make is the file fetch of 6.1.3.

Core words and type names cannot collide: a type name always has a `.`
and an `@`.

A client cannot say which core words it knows, so a core word added after
`open` and `submit` is gated by a cap the core reserves (18.2). A server
sends an action of that kind only when the caps of the request hold the
cap. Otherwise it applies the fallback the core defines for that kind, or
leaves the action out. `dismiss` is gated by `nav@1` (10.1).

A client does not offer an action whose kind it does not run: a missing
`kind`, an unknown core word, a vocabulary kind not in its caps, or a value
that matches neither grammar. It reports it to developers. Unlike other
enums (section 14), an unknown kind does not degrade to a default: the
default would be a button that does nothing, or one that does the wrong
thing.

#### 6.1.2 After a submit

A submit action has no member that says what follows. The outcome decides
(7.2):

| Outcome | Screen |
|---|---|
| `stored` | Stays, and applies `frame`. |
| `stored` with `to` | Opens `to`. |
| `stored` with `intent`, `dismiss` or `until` | As 10.1 says. |
| `refused` | Stays and shows the problems. The client ignores `to` and any navigation member, except for `needs_input` (7.2). |

Only the server knows the result, such as the id of a created item. A
client cannot tell in advance whether the screen will change. It MAY show
that a submit is in progress.

#### 6.1.3 Vocabulary kinds

The manifest of a vocabulary kind declares its props. The client decodes
them as for any type (section 19). When they fail to decode, the client
does not offer the action and reports it. It does not offer the action
either when the manifest says that this client has nothing to do for these
props, such as a copy with nothing to copy.

When the user activates an action of a vocabulary kind, the client gives
the kind's code:

- the decoded `props`;
- the subject: the block, markup or mark id for a block, field, markup or
  mark action, or `Page.subject` for a page action;
- for a field action, the field key;
- a way to fetch one file: a GET of a path under the server base with
  the user's credentials, as the client fetches any download (section
  15). The client refuses a path that breaks the path rules of 10.1, has
  a `.` or `..` segment before its query, or holds a backslash, as such a
  path can resolve outside the base. This includes the encoded forms
  `%2e`, `%2f` and `%5c`. The same holds for the path of an image it
  fetches. The kind saves the answer as a file and never opens it as a
  page, in a browser window or in a web view. A client without downloads
  fails the fetch.

Nothing else. The file fetch is the only way a kind reaches the server. A kind that needs a value from the subject block reads it
from the props the server sent, not from the page. The core fills no
placeholders in a vocabulary kind's props.

A manifest that declares a kind MUST say in its `doc` what the kind does
and what data, if any, leaves the client, including a file fetch.

#### 6.1.4 Client rules for vocabulary kinds

A vocabulary kind can make the client do something outside the page: show
an OS prompt, open settings, write the clipboard, hand data to another
app. So:

1. A client runs one only when the user activates the action's own
   control: a click or tap on it, or a choice of it from a list. The
   action's `key` hint does not apply.
2. Nothing the server sends can start one other than such an activation.
   It never runs on page load, on a frame, on an outcome, or on a timer.
   An outcome cannot name one.
3. The client runs at most one per activation.
4. A client SHOULD ignore an activation that comes within a short time,
   such as 500 ms, after the action's kind or props changed, or after the
   action appeared under the pointer.
5. Where the effect leaves the client, such as opening a web address in
   another app, the client shows where it goes before it goes, unless the
   platform already does, as an OS permission prompt does. Where it writes
   the clipboard, the client shows what it wrote.
6. A client MAY refuse a vocabulary kind by its own policy. It then does
   not list it in its caps.

#### 6.1.5 Weight and confirm

`weight` says how prominent an action is:

- `main`: a primary action of its scope. A client shows a page action of
  weight `main` as a visible control, such as a header button with its
  `key` hint, and not only in a menu.
  On the menu page, an entry action of weight `main` makes its block a
  main entry, which a phone keeps in its tab bar (10.6).
- `other`: an ordinary action. A client MAY put page actions of this
  weight in an overflow menu.
- `decline`: a negative choice that loses nothing, such as Cancel, Back
  or Reject.
- `danger`: an action that destroys or loses data, such as Delete. A
  client MAY mark it, for example in red or with a warning icon.

A client treats an unknown weight as `other`.

`confirm` is a question for the user, such as "Delete this task?". When a
submit action has a non-empty `confirm`, the client asks it each time the
user chooses the action, before it sends the submit or opens the query.
The answers are the action's label and Cancel. On Cancel the client sends
nothing. A client asks once for a submit of several blocks (6.8). A
client does not ask without `confirm`, whatever the weight.

### 6.2 Scope

```json
{"level": "block", "target": {"type": "card"}, "field": "priority", "gesture": "drop"}
```

`level` is one of:

| Level | Applies to | Subject | `target` matches |
|---|---|---|---|
| `page` | the page | `Page.subject`, if any | not used |
| `markup` | each matching markup entry that is not layout (4.6) | the markup | markup |
| `block` | each matching block | the block | blocks |
| `field` | field `field` of each matching block | the block | blocks |
| `mark` | each mark (3.1) of each matching block | the mark | blocks |
| `gesture` | a gesture on a block | the dragged or quoted block | see 6.4 |

`target` is either a string (one id) or a **selector**: an object whose
members all must match. Absent `target` matches everything at that level.

| Selector member | Matches |
|---|---|
| `kind` | markup kind, compared as type names (2.1) |
| `type` | block type, compared as type names (2.1) |
| `parent` | the parent markup id in the tree (`""` for the root); for a block, the markup that directly holds it |
| `class` | block class |

Selector members that do not apply to the level never match. A selector with
an unknown member never matches, so an old client does not over-apply a
newer selector.

### 6.3 Class

```json
{"c1": {"actions": ["start", "close"], "edit": ["priority"], "drop": ["lane:done"]}}
```

| Member | Meaning |
|---|---|
| `actions` | Block-level action ids the block offers. |
| `edit` | Field keys the block offers field actions for. |
| `drop` | Markup ids the block may be dropped on. `["*"]` means any drop target. |
| `select` | The group key for bulk selection (6.8). 1 to 64 characters from `a-z`, `0-9`, `.`, `_` and `-`. Absent means the empty key. |

Capabilities **fail closed**:

- A block-level action of kind `submit` applies to a block only when the
  block's class lists the action id in `actions`.
- A `drag` or `quote` gesture action applies to a block only when the
  block's class lists the action id in `actions`.
- A mark action of kind `submit` applies to a mark only when the mark's
  own `class` lists the action id in `actions`. The block's class does
  not count. A mark without a class has no submit actions.
- A field action of any kind applies only when the class lists the field
  in `edit`.
- A drop applies only when the class's `drop` lists the target markup id or
  `*`.
- A block without a class has none of these.

The gesture rules apply to every kind. Other actions of kind `open` or
`dismiss`, and actions of vocabulary kinds, need no class. Page and markup
actions need no class. The server re-checks every submit (section 7); classes are hints
that keep the client from offering what will be refused.

### 6.4 Gestures

The core defines three gestures:

- `drop`: drag a block onto a markup entry. `target` matches the markup
  entries that are drop zones. Layout markup (4.6) is never a drop zone.
- `drag`: drag a block along an axis a vocabulary defines, such as moving a
  bar in time. `target` matches the blocks. The vocabulary defines which
  `values` the gesture fills, for example through the action's `props`.
- `quote`: select a passage of one block's displayed text. `target`
  matches the blocks. The submit carries the text selection in `values`:
  - `quote`: the selected text as displayed, without white space at
    either end, 1 to 1000 code points;
  - `prefix`: up to 32 code points of the block's displayed text just
    before the selection, or `""` at its start;
  - `suffix`: the same just after the selection.

  Breaks between displayed paragraphs or lines are `\n`; a line the
  client wraps to fit has no break. The client offers the action only
  while the text selection lies inside one block's text and its length
  is within the bound. It sends nothing on the selection alone: only when
  the user activates the action's control. It fills the values only from
  that block. Selecting text never changes the bulk selection (6.8). The
  block type's manifest MAY define more values, such as the index of a
  picture the user chose; a client that does not know the type sends the
  three above. A `quote` action has kind `submit`; a client skips one of
  another kind.

  Displayed text, not offsets, crosses the wire: only the server can map
  it to its source (3.1). Finding the passage is the server's own logic:
  it uses `prefix` and `suffix` to tell repeats apart and SHOULD tolerate
  differences in white space. It refuses a quote outside the bounds with
  `invalid` and path `/values/quote`, `/values/prefix` or
  `/values/suffix`, and one it cannot find with a problem (7.2). So that
  a quote of text that changed meanwhile is refused as `stale`, a server
  gives the action `touches` with the field whose token covers the text.

Every gesture action MUST have a non-gesture twin: the client MUST offer it
as a block action as well. For `drop`, the twin asks for the target in a
choice of the allowed drop zones, each shown by its `label` (default the
id). For `drag`, the twin sends the submit without values; a server that
needs values answers `needs_input` (7.2). For `quote`, the twin sends
the values of the user's text selection when it lies inside the block
and within the bound, and no values otherwise; a server that needs a
passage then answers `needs_input`. A client whose menu takes the text
selection away keeps it from before the menu opened. A keyboard or terminal
client therefore loses no capability.

A gesture action has kind `open` or `submit`. A client skips a gesture
action of any other kind.

A `drop` action of kind `submit` with `many: true` is a bulk drop (6.8).

### 6.5 Forms

A form is part of a page. It is markup of kind `halyard.form@1` (17) whose
range holds the form's blocks: **input blocks** of type `halyard.input@1`
and any other blocks, such as text. An action that needs input from the
user opens a page that holds a form, usually with intent `task` (10.1),
and MAY carry `prefetch` so the page opens at once (10.3).

```json
{"blocks": [
  {"id": "intro", "type": "halyard.entry@1", "label": "Tell us what went wrong."},
  {"id": "in:title", "type": "halyard.input@1", "label": "Title",
   "props": {"name": "title", "input": "text", "required": true, "help": "One line."}},
  {"id": "in:due", "type": "halyard.input@1", "label": "Due date",
   "props": {"name": "due", "input": "date", "value": "2026-12-01"}}],
 "markup": [{"id": "form:new", "kind": "halyard.form@1", "label": "New ticket",
             "start": "intro", "end": "in:due"}],
 "actions": [{"id": "create", "kind": "submit", "label": "Create", "weight": "main",
              "form": "form:new", "scope": {"level": "markup", "target": "form:new"}}]}
```

An input block's `label` is the input's label. Its props (17):

| Prop | Meaning |
|---|---|
| `name` | The key of the value in the submit. |
| `input` | `text`, `longtext`, `choice`, `multichoice`, `date`, `number`, `boolean`, `relation` or `file` (6.5.2), or an app type (below). A client that does not know a type uses `text`. |
| `required` | `true`: the client does not send the form while the input has no value. |
| `value` | The initial value as a string. For `boolean`, `"true"` is checked and any other value unchecked. Not used by `multichoice`. |
| `values` | For `multichoice`: the initial values, a list of strings. |
| `choices` | For `choice` and `multichoice`: `{"value", "label"}` entries. |
| `help` | One line of plain text that a client shows with the input. |
| `placeholder` | One line of plain text that a client shows inside the input while it has no value, such as an example of what to type. It is not a value: a client never submits it and hides it once the user types. A client MAY ignore it, so it MUST NOT carry information the user needs; that belongs in `help`. |
| `readonly` | `true`: the client shows the value and does not let the user change it. |
| hints | `min`, `max`, `step`, `minLength`, `maxLength`, `pattern` (6.5.3). |
| `source`, `format`, `create`, `suggest` | For `relation` and `longtext` (6.5.2). |

**App input types.** A vocabulary MAY define its own input types, such as
a colour picker. An **app type** is an `input` value of the form
`vocab.name`: a vocabulary name, one `.`, and a name part, each matching
`[a-z][a-z0-9-]*` as in 2.1, such as `halyard-components.color`. It is
not a type name (2.1): it has no `@` and no version, and a new value form
is a new name. A core input type never contains a `.`, and the vocabulary
`halyard` defines no app type, so an app type never clashes with one the
core adds later. The vocabulary defines the value: one string, in a form
a user can type, because a client without a control for the type uses
`text`. Values, query pairs and keeping (6.5.4) are as for `text`, and so
are the hints `minLength`, `maxLength` and `pattern` (6.5.3). A client
draws an app type with a control only when the app registers one for that
name. That control also draws a `readonly` input of the type: it shows
the value and lets the user change nothing, since the value form need not
read well as text. An app control never replaces the control of a core
type with a value form of its own, such as `choice`, `relation` or
`file`, and an `input` value that is neither a core type nor an app type
reads as `text`. A decoration that colours the chosen value of a `choice`
(20.5) does not replace the control. The control gets the input block's
decorations that the client draws (20.3), so a vocabulary MAY define one
that its own control draws, such as a mark per choice. Such a decoration
says so in its documentation, applies to the app type only, and has no
box (20.4), so the control alone draws it. A client without the control
ignores it.

**Replacing a core control.** A client library MAY let an app replace the
control of `text`, of `longtext`, of `longtext` with one `format`, of
`date` or of `multichoice`, such as a rich Markdown editor for `format:
"markdown"`, a date field in the user's language, or a list that opens.
The value form stays: the input's text, a `date` as `YYYY-MM-DD` or empty,
and a `multichoice` as a list of choice values. The replacing control
follows the same rules as the core one: keeping (6.5.4), Escape, Enter,
focus, and, where they apply, the display rules of the format and the
suggestions of 6.5.2. It sets a draft only for the user's edits, never
when it loads or reformats the value. A client checks a `date` draft
before it sends it: a value that is not a real date in that form (17) is
not sent. Of a `multichoice` list, the client keeps only choice values,
once each. A read-only input keeps the client's own display. The other
core types keep their own controls.

**The form's inputs** are every input block in the form's subtree (4.3),
including blocks under child markup, in block order.

A **form action** is an action of kind `submit` or `open` with a
non-empty `form`: the id of the form whose inputs it sends, as the HTML
attribute `<button form="f">`. Its **subject** is that form, wherever it
is drawn: the submit's `subject` is the form id, placeholders fill from
the form (6.6), and `touches` names fields of the form's `v`. Its scope
decides only where the action is drawn and whether it is offered, as for
any action: a page action in the header, a key bar or a menu, a markup
action with its markup, such as the form itself, an aside or a section.
Markup that carries an action has a label (4.6). An action scoped to form
markup without `form` is an ordinary markup action and sends no values.

A client resolves `form` among the markup of the action's own page, never
by an id across pages or a document, since a screen and a region page
(10.2) may use the same ids. A form action is not offered when:

- its scope level is not `page` or `markup`;
- `form` names no markup on the page, or markup of another kind;
- the form's `label` is absent or empty: it is then layout markup (4.6);
- the form holds another form, or lies in one: any markup of kind
  `halyard.form@1`, with a label or without. Neither form offers a form
  action;
- an input `name` is empty, or two of its inputs share a name;
- an input block's props do not decode (19).

`many` has no effect on a form action (6.8).

An input block outside a form reads as `readonly` and sends nothing.

**Values.** A submit form action sends the values of its form's inputs as
`values` (7), keyed by `name`, and only those: values never cross forms.
A `readonly` input sends its `value`. A client MUST NOT send the form
while a `required` input has no value (6.5.1). A server refuses with
`invalid`, at `/values/<name>`, a submit of a form action with a value
whose name is not an input of the form on the page as it now is. An open form action is a
query form (6.5.1). An autosave action sends one input instead (6.5.4).

**Typed values.** The client keeps what the user typed per input block
id until the form is submitted or the page closes. A frame that replaces
an input block does not overwrite what the user typed in it. Preconditions
(7) protect against a newer value from another user. For a query form,
10.1 says when what the user typed may give way to the page's value.

**Preconditions.** Form markup MAY carry `v`, version tokens per field,
like a block (3). For a form action, the form is the subject: `touches`
names fields of the form's `v`, and the client sends those tokens as
`preconditions`.

**Drawing.** A client draws a form action where its scope places it
(6.1.5, 6.2). A form action scoped to its form is a markup action of the
form, drawn with the form, such as after its last block. The **form's
actions** are the offered form actions that name it, in action order,
wherever they are drawn. Pressing Enter in a one-line input runs the
form's action of weight `main` when the form has exactly one, or else its
only action when it has one. In a form with an autosave action, Enter
keeps the input instead (6.5.4). When a required input with no value, or
a problem, blocks a send, the client SHOULD bring that input into view
and focus it, also when a lens collapsed it. Every input of a form MUST be reachable in block
order: no decoration, lens or prop may hide an input whose value is sent.
A client MAY leave out a form's label when it equals the page title after
trimming, as on a task page that holds one form, or the label of the
`halyard.section@1` that is its parent, or when a decoration says so
(20.6). A client that gives the form an accessible name keeps the label as
that name. A client MAY also leave out the label of an input when it
equals the label of its form, as in a form that asks one question. The
label stays the input's accessible name.

The `confirm` question (6.1.5) is not a form and stays on the action.

### 6.5.1 Query forms

```json
{"markup": [{"id": "form:search", "kind": "halyard.form@1", "label": "Search",
             "start": "in:q", "end": "in:mine"}],
 "actions": [{"id": "search", "kind": "open", "label": "Search", "form": "form:search",
              "scope": {"level": "markup", "target": "form:search"}, "to": "/search"}]}
```

An open form action is a **query form**. It works like an HTML form with
`method="get"`: the client takes the values of the form's inputs, then
opens `to` with the values added as a query. With inputs `q` = `login
bug`, `status` = `["open", "blocked"]` and `mine` = `false`, the client
opens `/search?q=login%20bug&status=open&status=blocked`.

A query form is not offered when the form offers no form action (6.5),
when a placeholder in `to` has no value (6.6), when the filled `to`
contains `#`, or when the form holds a `file` input.

Every value of a query form is text, so that every client builds the same
path:

| Type | Value | Pairs |
|---|---|---|
| `boolean` | `true` or `false` | `true`: one pair with the value `true`. `false`: none. |
| `multichoice` | a list of strings | One pair per non-empty item, in list order. Empty items and the empty list: none. |
| any other type, including unknown types | a string | One pair. The empty string: none. |

The same shapes are sent as `values` of a submit (7). The initial value
of an input comes from its props: `values` for `multichoice`, `value ==
"true"` for `boolean`, and `value` for any other type. `number` and `date` values are strings as the user
entered them; a `date` is `YYYY-MM-DD`. An input has **no value** when it gives no pairs. The client MUST NOT open
the path while a `required` input has no value.

The client builds the path as follows:

1. Fill the placeholders of `to` (6.6).
2. Take the form's inputs in block order and write each pair as
   `name=value`. Encode both with the percent-encoding of 6.6. The 6.6
   rule for `.` and `..` does not apply: `q=.` is a normal pair. Join the
   pairs with `&`.
3. When there are no pairs, the path is the filled `to`. Otherwise, append
   `&` and the pairs when the filled `to` contains `?`, else append `?` and
   the pairs.
4. When the result is longer than 2048 bytes, the client MUST NOT open it.
   It tells the user that the input is too long.

The client does not parse or merge the query in `to`.

A server reads the query of a path as follows. The query starts after the
first `?`; a `#` is data. It splits on `&` and skips empty parts. The name
ends at the first `=`; a part without `=` has the empty value. In both name
and value, `+` is a space, and the text is percent-decoded once. A pair
with a bad escape, or that does not decode to valid UTF-8, is left out.
Repeated names are kept in order. The rule "already a query key in `to`"
below uses this reading.

The server:

- MUST NOT use an input name that is already a query key in `to`.
- MUST read an absent name as the empty value of its type. The default of
  a filter is therefore its empty value: "show done" (default off), not
  "hide done" (default on).
- sets each input's `value` from the query of the page it builds, to show
  the current filter.

A query form is navigation. It needs no class, sends no submit and applies
no optimistic change.

When the path a query form builds has the same part before `?` as the
path of the page it is on, the form only refines that page. The client then
opens the path with intent `replace` (10.1), whatever the action's
`intent`. Otherwise, such as a search box on home that opens `/search`, the
client opens the path by the action's `intent`, so back still returns to
the page the form was on. With `region`, the path opens in the region as
10.2.3 says. On a region page, a same-page query updates that region page
in place (10.2.3). The client updates the screen in place for a same-page query,
as 10.1 says under "Updates in place". A client MAY apply a query form
while the user types, without a button. It then waits until the user has
stopped typing text for about 250 ms, and applies other inputs, such as a
choice or a checkbox, at once. Opening the query does not end the
typing (10.1). Its values end up in the URL of a GET
request, so a server MUST NOT use a query form for values that must not be
logged (section 15).

### 6.5.2 Relation, file and Markdown inputs

| Prop | Meaning |
|---|---|
| `input: "relation"` | The value is the id of a block on another page, such as the project a ticket belongs to. |
| `source` | For `relation`: the path of the page that lists the choices. |
| `create` | For `relation`: `{"label", "to"}` entries, each a page that creates a new item. |
| `input: "file"` | The value is an upload id (11.1). |
| `format` | For `longtext`: the kind of text. `markdown` is the only format the core defines; apps MAY define others. |
| `suggest` | For `longtext` with `format: markdown`: `{"trigger", "source"}` entries, each a list of text to insert. |

**Relation.** The client asks the user for some text and fetches the page
at `source` with that text as query `q`. It builds the path as for a query
form (6.5.1) with one `text` input named `q`, so empty text adds no query.
It offers the blocks of the fetched page as choices: the block id is the
value, and the block label is the text shown. A block without a label
(3) is not offered. `choices` SHOULD hold the current value with its
label, so the client can show it before it fetches. When the client
knows no label for the current value, or the label is empty, it shows a
neutral text such as "Selected item", never the value. A relation input
the client treats as `text` (below) shows its value as text, so a server
MUST give a relation input a usable `source`. The client treats the input as `text` when `source` is
absent, breaks the path rules of 10.1 or contains `#`, or when the built
path is longer than 2048 bytes. A client that does not know `relation` uses
`text` too. A server MUST NOT use a `source` that already has the query key
`q`.

The source page is an ordinary page. The server builds it for the user, so
it lists only blocks the user may see. The server checks the submitted id
like any other value (15).

**Create.** `create` lets the user make a new item when the one they
look for is missing:

```json
{"name": "project", "input": "relation", "source": "/pick/project",
 "create": [{"label": "New project", "to": "/project/new"},
            {"label": "New programme", "to": "/programme/new"}]}
```

The client shows a control per entry with the input's choices, labelled
`label`, in list order. It builds the entry's path from `to` and the
search text as it builds the path of `source`, so the create page can
prefill a name. It leaves out an entry with an empty `label`, or whose
path the rules of `source` refuse. It opens the path with intent `task`
(10.1), after it closes any list or picker of the input. A server MUST
NOT use a `to` that already has the query key `q`.

A client offers `create` only when it follows 10.1, the input is drawn as
`relation`, it is not `readonly`, it is on a screen of the stack and not
on a region page (10.2), and its form is not a query form (6.5.1).

The create page is an ordinary task page with a form. A stored outcome
names the new item in `choice` (7.2), a `{"value", "label"}` entry:

```json
{"outcome": "stored", "dismiss": true, "choice": {"value": "PRJ-7", "label": "Website relaunch"}}
```

The client keeps one **pending create** per screen: the input that
opened it and the stack entry it pushed, the **create entry**. A newer
create from the same screen replaces it. It ends when the create entry
leaves the stack. The client applies `choice` when all of these hold:

- the outcome is `stored`, and its submit came from the create entry or
  from an entry above it, such as a page that asks for input (7.2);
- the client applied the outcome's navigation (10.1), which removed the
  create entry and left the input's screen current;
- `choice.value` is not empty, and the page on view still holds the
  input, not `readonly`.

It then sets the input to `choice.value`, shown as `choice.label`
(default the value), as a value the user typed (6.5): it is kept when the
page is fetched again. It ignores `choice` in every other case. In an
autosave form (6.5.4), applying `choice` is a pick of a suggestion, and
the draft started when the user opened the create entry.

**File.** The client lets the user pick a file, uploads it (11.1) and sends
the upload id as the value. A `file` input has no initial `value` and is
never `readonly`: a client ignores both on it, and uploads only a file the
user picked. A server MUST NOT send either on a `file` input. A query
form with a `file` input is not offered. A client that uploads lists
`upload@1` in its caps (18.2). A server sends an input block of type `file`
only when the caps hold `upload@1`. Without it, the server leaves the
form's actions out, because `text` cannot stand in for a file.

**Markdown.** `format: "markdown"` says the text of a `longtext` input is
Markdown: CommonMark 0.31.2 (https://spec.commonmark.org/0.31.2/). A
client MAY also support the GitHub Flavored Markdown tables,
strikethrough, task lists and autolinks; a client that does not shows
them as text. The client MAY offer a Markdown editor or a preview. An
app MAY define its own format, such as a DSL for a code editor. Its
name starts with `x-`, such as `x-acme-rules`, so it never clashes with a
format the core adds later. A
client ignores a format it does not know, and any format on another type:
the value stays plain `longtext` and keeps its line breaks. A client never
renders raw HTML from Markdown: it shows it as text or leaves it out. A
client that displays Markdown leaves out closed HTML comments
(`<!-- ... -->`) outside code, which templates use as writing hints, and
offers no link inside one; an unclosed `<!--` stays text. An editor shows
the source, comments included. A client never loads a remote image from
Markdown and drops links whose scheme is not `http`, `https`, `mailto` or
a path on the server. A terminal client removes control characters from
the text before it renders it, and writes no escape sequence but colour
and style.

**Suggestions.** `suggest` lets the user insert text the server offers
while typing Markdown, such as a reference to an item after `@`:

```json
{"name": "body", "input": "longtext", "format": "markdown",
 "suggest": [{"trigger": "@", "source": "/pick/mention"},
             {"trigger": "#", "source": "/pick/tag"}]}
```

A client ignores `suggest` on any other input, and on a `readonly` one.
`trigger` is one ASCII punctuation character: `!` to `/`, `:` to `@`, `[`
to `` ` `` or `{` to `~`. The client leaves out an entry with another
trigger, with a trigger that an earlier entry has, or whose `source` the
rules for relation `source` refuse. In this section, **whitespace** is
space, tab, line feed and carriage return, and lengths count Unicode code
points.

**The query.** The **word** before the caret is the longest run of
characters that are not whitespace and that ends at the caret. When the
word starts with the trigger of an entry and the rest of it is at most 64
characters, the rest is the **query** of that entry. Otherwise there is
none.

**The list.** When the user types a character, with no selection and no
text being composed, and the caret then has a query, the client opens a
list for its entry. While the list is open, the client fetches the path
built from `source` and the query, as for a relation input, after the
same pause in typing. When the caret no longer has a query of that entry,
the list closes. It also closes on Escape, a pick, or leaving the input.
Pasted text, and a value from the server, open no list.

While the list is open, the arrow keys move in it, Enter and Tab pick, and
Escape closes it and does nothing else. Enter while text is being
composed commits the text. Moving focus into the list is not leaving the
input (6.5.4).

**Choices.** Each block of the fetched page whose props hold a string
`insert` is a choice, labelled as for a relation input, whatever the
block's type. The client removes the control characters (U+0000 to
U+001F and U+007F to U+009F) from `insert`. It leaves out a block whose
`insert` is then empty or longer than 1024 characters.

**Picking** replaces the trigger and the query with the `insert` of the
choice, and puts the caret after it. Nothing else is added.

The server builds each `insert` as the Markdown it wants in the text,
such as `` `TKT-1` `` or `[Fix login](/item/TKT-1)`. It escapes the text
for the place it goes: the client inserts it as is, also at the start of
a line. A server MUST NOT use a `source` that already has the query key
`q`. The query ends up in the URL of a GET request, as for a relation
input. The server checks the text of the input like any other value
(15): the inserted text is the user's to edit.

A client that cannot read the caret MAY take the end of the text as the
caret. A client MAY also offer each entry from a control, such as a
toolbar button, that opens its list with an empty query and inserts the
pick at the caret, without the trigger.

### 6.5.3 Hints

An input block MAY carry **hints** in its props: limits a client can check before it submits.

```json
{"name": "qty", "input": "number", "min": "1", "max": "99", "step": "1"}
{"name": "code", "input": "text", "minLength": 3, "maxLength": 8, "pattern": "[A-Z]{3}[0-9]*"}
```

| Prop | Types | Meaning |
|---|---|---|
| `min` | `number` | The smallest value. |
| `max` | `number` | The largest value. |
| `step` | `number` | Values are `min` (or 0) plus a whole multiple of `step`. Greater than 0. |
| `minLength` | `text`, `longtext`, app types | The fewest characters (Unicode code points). 0: no limit. |
| `maxLength` | `text`, `longtext`, app types | The most characters (Unicode code points). 0: no limit. |
| `pattern` | `text`, `longtext`, app types | An I-Regexp (RFC 9485) the whole value matches. |

`min`, `max` and `step` are strings in the `number` form of 17, such as
`"-12.5"`. The empty string, or a string not in that form, sets no limit.

Hints do not apply to the empty value; `required` covers it.

Hints are advisory. The server still decides: it MUST check every value
itself and refuse a bad one with `invalid` (section 8). A client MAY ignore
any hint, and ignores a hint on a type the table does not list for it. A
client that checks hints SHOULD still let the user submit when it cannot
evaluate one, such as a `pattern` it cannot compile. A client MUST NOT let a
`pattern` block its interface: it SHOULD match with a linear-time engine or
a time limit, and otherwise ignores the pattern.

### 6.5.4 Autosave

```json
{"markup": [{"id": "form:task", "kind": "halyard.form@1", "label": "Details",
             "start": "in:title", "end": "in:status", "v": {"title": "7a", "status": "19bc"}}],
 "actions": [{"id": "save", "kind": "submit", "label": "Save", "commit": "change",
              "touches": ["title", "status"], "form": "form:task",
              "scope": {"level": "markup", "target": "form:task"}}]}
```

A submit form action with `"commit": "change"` is an **autosave
action**. The client draws no control for it. Instead it sends a submit
each time the user keeps a changed input, as a detail page that saves each
field on its own. A form uses an autosave action only when exactly one
of the form's actions (6.5) is one, the action has no `confirm`, and the
form holds no `file` input. Its scope decides only whether it is offered. Otherwise the client reads `commit` as absent on all of them: each
is a button that sends the whole form. Its other form actions stay
buttons that send the whole form.

**Keeping.** The user **keeps** an input as follows:

| Input | Keep |
|---|---|
| `boolean` | Each toggle. |
| `multichoice` | Each toggle of an item. |
| `choice` | A pick in the open list. A change made with the list closed, such as by arrow keys, is kept on leaving. |
| `relation` | A pick of a suggestion. Leaving with text that is not a pick keeps nothing. |
| `longtext` | Leaving the input. Enter adds a line, or picks while a list of suggestions is open (6.5.2). |
| `text`, `number`, `date`, app types and unknown types | Enter, or leaving the input. A pick in a picker, such as a date picker or an app type's control, where the client can tell it from typing. |

Enter while text is being composed, as with an input method, keeps
nothing. Typing alone never sends. Leaving an input is a keep, even when
focus moves for another reason. For an app type that is not typed, such
as one changed by arrow keys, the client does not read a window that
loses focus as leaving: the input has focus again when the user returns. Escape in an input with a draft drops
the draft and does nothing else, unless it closes a list of the input; the next Escape does what it does
elsewhere. Escape never cancels a change already kept. Only the user
starts a send: a frame, patch or outcome that changes an input's value
never does. The one exception is the `choice` of a create the user opened
(6.5.2), which is the user's pick.

A keep sends a submit when the input was edited since its last keep, and
its value differs from its **effective value**: the value of its last
pending change, else its value on the confirmed page. A `required` input
with no value, or a value that fails a hint the client checks (6.5.3), is
not sent: the client shows the problem and keeps the draft. An input that
becomes `readonly` loses its draft.

**The submit.** `values` holds the one kept input, by `name`, shaped as
in 6.5.1. A field of the form's `v` belongs to the input of the same
name. `preconditions` hold the form's token for that field when it is in
`touches`. An input whose name has no token is sent without a
precondition, and the last writer wins. The client records the token when
the user starts the draft, not when the user keeps it, so that a stream
frame that arrives during the draft lends no token (7.3, rule 11).

For the queue (7.3), such a submit **touches** only its input's field,
and its subject is the form and the input. So rule 10 takes a token only
from the outcome of an earlier change of the same input, and rules 4 and
5 drop only later changes of the same input.

**The outcome.**

- `stored`: the client clears the draft when it still equals the value
  sent. It ignores `to`, `intent`, `dismiss` and `until`. It ignores
  `focus` while an input of the page has focus.
- `needs_input`: as 7.2.
- `refused`: the client shows the problems at the input and keeps the
  draft. A problem at `/fields/<f>` shows at the input named `f`, as one at
  `/values/<f>` does. For `stale`, the client drops the draft and fetches
  the page, so the input shows the newer value with the problem.
- A dropped change (7.3, rules 4, 5 and 9) keeps its draft and shows as not
  saved.

**Drawing.** The client shows, per input or per form, a change that
failed. It shows that a change is being saved only when that takes long,
such as 2 seconds, and shows nothing for a change that was stored: the
user may expect saving to work. Where the device has hover, it MAY
draw an input bare, as plain text, until the pointer is over it or it has
focus. A bare input keeps its accessible name and its place in the
keyboard order (6.5). Before it closes a page whose input has a draft that
was not kept, or that was not sent, the client asks, as for any unsaved
form. A draft of a page that the client closes without asking, such as
when the app quits, may be lost.

**Server.** A client sends one input per change, but a client that does
not know `commit` sends the whole form, so a server accepts any non-empty
set of the form's inputs. It refuses with `invalid` a change with no
member in `values`, and, as for any form action (6.5), one that names
something that is not an input of the form. It writes only
the inputs sent, never a `readonly` one, and MUST NOT read the form's
other inputs as cleared. It authorizes each field it writes, as for any
submit (7.1). It checks rules that span inputs, such as a start before an
end, against the stored data with the sent values. The label of an
autosave action reads well on a button, because a client that does not
know `commit` shows it as one.

### 6.6 Placeholders

The `to` of kinds `open` and `dismiss` and the `until` of kind `dismiss`
MAY contain placeholders:

| Placeholder | Value |
|---|---|
| `{id}` | the subject block, markup or mark id |
| `{subject}` | `Page.subject` |
| `{target}` | the drop target markup id |
| `{props.<name>}` | a string prop of the subject, read as is from `props`; a mark has none |

Values are percent-encoded: every byte of the UTF-8 value except the
unreserved characters `A-Z a-z 0-9 - . _ ~` becomes `%XX` with upper-case
hex digits. A value that is exactly `.` or `..` has no value, so a
placeholder never forms a dot segment. When a placeholder has no
value, the client MUST NOT offer the action. Unknown placeholders count as
having no value.

For a form action (6.5), `{id}` is the form id and `{props.<name>}` reads
the form's props.

### 6.7 Optimistic changes

A client MAY show a submit's effect before the server answers, then keep it
or roll it back on the outcome (section 7.3).

- `move`: on a drop, remove the block from the tree, append it as the last
  child of the target markup, and flatten (4.4). `move` is a tree operation
  and needs no manifest.
- `set`: the client looks up the subject block's type in the manifests it
  was built with. The props whose manifest type is `list<halyard.field>`
  (the baseline struct, section 17) are its **field lists**. On a field
  action, set the `value` of the entry whose `field` is the action's field,
  in every field list, to the submitted `values.value`. On any other action,
  set the `value` of every field-list entry whose `field` is a key of
  `values`. A value that is not a string becomes its JSON text (`true`,
  `3`). It also removes `kind`, `raw` and `currency` from each entry it
  writes (17), so a stale raw value never shows; the outcome brings the new
  one. Fields the block does not have are ignored. A block whose type the
  client does not know waits for the outcome.

A `quote` action and an action on a mark have no optimistic change.
A vocabulary MAY define more kinds, such as a kind that changes a span. A
client that does not know a kind, or does not support optimism, waits for
the outcome. Optimism is a hint and is not negotiated.

### 6.8 Bulk actions

A **bulk action** is an action of kind `submit` with `many: true` that is
either block-level or a `drop` gesture (6.4), a **bulk drop**. The client
MAY submit it for several blocks at once: it sends `subjects`, a list of
block ids, instead of `subject` (7). `many` on any other action has no
effect, and so has `many` on a form action (6.5). The twin of a bulk
drop (6.4) is the same action, not a second one.

A submit that acts on one block, from a drag, a twin or a selection with
one applicable subject, sends `subject` as in 7, with its preconditions.

A bulk action **applies** to a block as in 6.2 and 6.3. A bulk drop
applies to a block for a target when the target is among the drop targets
of the action for that block (6.3, 6.4). It applies to a block when it
has at least one such target.

**Selection.** A client offers a way to select blocks when the page has a
bulk action. The **selection** is the block ids the user has marked on one
page at one path. Each page has its own selection, including a region
page (10.2). Opening another path, including the same page with another
query, clears it.

- A block is **selectable** when at least one bulk action applies to it.
  A block without a class is never selectable.
- Every block in a selection has the same **group key**: its class's
  `select`, or the empty key when absent. A client treats a `select` that
  breaks the grammar of 6.3 as absent.
- The first block selected sets the key. While the selection is not
  empty, the client MUST NOT let the user add a block of another key. A
  client that cannot refuse a selection gesture removes the blocks of
  another key right after it.
- "Select all" and range selection add only selectable blocks of the
  selection's key. With an empty selection, the client MAY ask for the
  key, or take the key of the first selectable block in page order. They
  act on the blocks on the page only.
- After each frame, the client removes from the selection every block
  that left the page, is no longer selectable, or has a key other than the
  selection's. When the selection becomes empty, it has no key.

The key is a hint, like the rest of the class. The server does not check
it on a submit.

**Partial actions.** The **applicable subjects** of an action are the
selected blocks it applies to. The client offers a bulk action only when
it has at least one applicable subject. When not every selected block is
applicable, the client shows the number of applicable subjects and the
size of the selection with the action, such as "Close (7 of 10)". It
recomputes both after each frame.

The client takes the applicable subjects when the user activates the
action. If they differ from the set it showed, the client shows the new
count and asks again before it sends. It sends the applicable subjects
only.

**Bulk drop.** Dragging a selected block drags the selection. Dragging a
block that is not selected drags that block alone. While the user drags a
selection, the client highlights the drop zones that at least one dragged block
may drop on, and SHOULD show on each zone how many may. On a drop, it
sends, with `target`, the blocks that may drop on that zone. With a
selection, the twin asks the user to choose a zone among those that at
least one selected block may drop on, with the counts when not all may. A
client whose platform cannot highlight zones while dragging uses the twin.

**Submit.** A submit with a non-empty `subjects` is a bulk submit. The
server checks it in this order:

1. **Shape.** It holds at most 500 ids, none twice and none empty, and has
   no `subject`, `field` or `preconditions`. Every key of
   `subjectPreconditions` is one of `subjects`. A breach is refused with
   `invalid`.
2. **Action.** The action must be a bulk action. Otherwise it is refused
   with `unknown_action`, naming the first subject.
3. **Target.** A bulk drop has a `target`; any other bulk action has
   none. A breach is refused with `unknown_action`, naming the first
   subject.
4. **Subjects.** The action must apply to each subject, as in 7.1, for
   `target` when there is one. Otherwise it is refused with
   `unknown_action`, naming the first such subject.
5. **Preconditions.** `subjectPreconditions` maps a subject id to the
   preconditions of that subject (7). The server checks each as in rules
   3 and 5 of 7.1, with the subject named in each problem.

A missing or hidden subject or target gets the same `unknown_action` as
one the action does not apply to. The server checks authority for each
subject; this is a provider obligation (15). `values` apply to every
subject.

A submit without `subjects` has no `subjectPreconditions`; the server
refuses one that has with `invalid`. A client SHOULD send
`subjectPreconditions` for each subject and each
field in the action's `touches` that has a token on that block.

**Outcome.** In the outcome, a problem about one subject names it in
`subject` (8). `refused` means that nothing was stored. A server that
stores the action for some subjects only answers `stored`, with a warning
for each subject it skipped.

After `stored`, the client removes from the selection each sent subject
that has no warning. A subject with a warning stays selected and shows
its problem. Selected blocks the client did not send stay selected. After
`refused`, the selection stays as it was.

**Queue and optimism.** A bulk submit is one submit in the queue (7.3),
and one pending change. For a bulk drop with `optimistic: "move"`, that
pending change moves each subject, in `subjects` order. The client keeps
or drops it as a whole on the outcome. Other bulk submits apply no
optimistic change.

**Negotiation.** A client that offers bulk actions lists `many@1` in its
caps (18.2). A server sends `many` only when the caps hold `many@1`.
Without it, the server removes `many` from the action, so the client still
offers it for one block.

## 7. Submit

```json
{
  "path": "/board/tickets",
  "position": "p42",
  "action": "move",
  "subject": "TKT-1",
  "target": "lane:done",
  "field": "status",
  "values": {"note": "done after review"},
  "preconditions": {"status": "19bc"}
}
```

| Field | Required | Meaning |
|---|---|---|
| `path` | yes | The page the action came from. |
| `position` | yes | The page position the user saw. Informational; not a lock. |
| `action` | yes | The action id. The client never sends an operation of its own. |
| `subject` | no | Block, markup or mark id, when the scope has one. |
| `target` | no | Drop target markup id. |
| `field` | no | For field actions. |
| `values` | no | The values of a form action's form (6.5), one input for an autosave action (6.5.4), the values a gesture fills (6.4) such as a quote, or values a vocabulary defines for a submit through its `props` (6.1), such as an inline edit's `value`. A client sends them only for a vocabulary it knows. |
| `preconditions` | no | For each field in the action's `touches`, the subject's `v` token: of the subject block, or of the form for a form action (6.5). |
| `stack` | no | The client's screens, oldest first, as `{"path", "intent"}` entries (10.1). |
| `subjects` | no | For a bulk action: the block ids, instead of `subject`. With `target` for a bulk drop (6.8). |
| `subjectPreconditions` | no | With `subjects`: for each subject id, its preconditions, shaped as `preconditions` (6.8). |

### 7.1 Server rules

The server:

1. MUST re-check authority and capability. Classes are never trusted.
2. MUST resolve the action by id against the actions of kind `submit` on
   the page as it now is for this user. An unknown action, or one of
   another kind, is refused with `unknown_action`.
3. MUST compare each precondition with the field's current token and refuse
   with `stale` on a mismatch. A field that no longer has a token has
   changed. Fields not named are not checked, unless the server requires
   them (rule 5).
4. MUST NOT refuse because `position` moved. Concurrency is per field.
5. MAY refuse with `invalid`, path `/fields/<field>`, a submit that has no
   precondition for a field in the action's `touches` when the subject
   block has a token for that field. For an autosave action, only the sent
   input's field counts (6.5.4).

The server SHOULD compare the preconditions and write in one atomic step,
for example in the data source's write. A comparison against the page
alone leaves a window in which another write is lost.

A client SHOULD send a precondition for each field in the action's
`touches` that has a token on the subject block.

When `path` holds a query, the server resolves the action against the page
for that query. If a change moved the subject out of the query's results,
the submit is refused with `unknown_action`. The client shows the problem
and the page as it now is.

### 7.2 Outcome

```json
{"outcome": "stored", "warnings": [], "refused": [], "frame": {}, "to": "/item/TKT-9"}
```

| Field | Meaning |
|---|---|
| `outcome` | `stored` or `refused`. |
| `refused` | Problems that stopped the write. Non-empty if and only if `refused`. |
| `warnings` | Problems the write was stored with. |
| `frame` | A frame for the page the submit came from. |
| `to` | A path to open next, such as a created item. |
| `focus` | A block, markup or mark id to select after applying `frame`, such as a created block. For a mark, the client selects its block. |
| `choice` | `{"value", "label"}`: the item a create page made, for the relation input that opened it (6.5.2). |
| `intent` | How to open `to`: `drill` (default), `task` or `replace` (10.1). |
| `dismiss` | `true`: dismiss the screen the submit came from (10.1). |
| `until` | With `dismiss`: the path to go back to (10.1). |
| `notice` | Plain text: what the write did, for announcement and logs. Stored outcomes only. |

A refused outcome has no navigation, with one exception below. The
client ignores `to`, `intent`, `dismiss` and `until` on it. It also
ignores `notice` on it.

**Asking for input.** A server that needs more from the user before it
can store a submit, such as a reason for a drop or the values of a drag
twin, refuses it with exactly one problem of code `needs_input` and gives
`to`, the path of a page that asks for what it needs. Nothing was stored:
the queue, rollback and problem rules of a refusal apply (7.3). The client
does not show the problem as an error. It opens `to` with intent `task`
(10.1), whatever `intent` says, and only when the submit's screen is still
current. It ignores `dismiss` and `until`. `to` follows the path rules of
10.1; when it does not, or is absent, the client shows the problem's
`detail` as a refusal. The page at `to` holds a form; its outcome decides
what follows. A server that needs state across the two steps, such as the
subjects of a bulk submit (6.8), keeps it bound to the user, with an
expiry, and names it in `to`. Each question follows a submit the user
made, so a server cannot make the client loop.

The outcome's `frame` MUST include the effect of the write: a server builds
it from a read that sees its own write, not from a lagging replica. A
stored outcome of an action with `touches` SHOULD carry a frame that holds
the subject block, so that the client can take its new tokens (7.3).

A `notice` is one line of at most 256 characters (Unicode code points),
with no control characters, in the language of the page's other text. It
does not replace content: a server MUST NOT put in `notice` what the page
the outcome leads to does not show. It does not replace `warnings` either:
a problem the write was stored with goes in `warnings`.

### 7.3 Client rules

The client keeps the **confirmed page** and a list of **pending changes**:
the submits it has made that the confirmed page does not yet reflect, in
the order made. It shows the confirmed page with each pending change
applied in order (6.7). A pending change that no longer applies, because
its block or target is gone, is skipped for display.

Navigation in the outcome follows the client rules of 10.1. They decide
when `frame` and `focus` are dropped.

**The queue.** A client is one connection to one server base URL for one
user. It has one queue for the submits of all its pages.

1. A submit of a queued action (6.1) goes to the end of the queue. It
   records `position`, its preconditions, and which confirmed page they
   came from, when the user acts. For a form action, the
   preconditions come from the form's `v` (6.5).
2. The client sends the first submit in the queue when no other queued
   submit is in flight. `any` submits neither wait for the queue nor hold
   it up.
3. A queued submit leaves the queue when its answer is received and its
   tokens are recorded (rule 10). Then the next one is sent. Applying the
   answer's frame, or fetching the page, does not hold up the queue.
4. **Refused.** When a queued submit is refused, the client drops the
   unsent queued submits with the same path and subject, removes their
   pending changes, and reports them as not sent. A submit without a
   subject counts as having the page's `subject`. A change of an autosave
   action has its form and input as subject (6.5.4).
5. **Unknown result.** After a timeout, a network failure or a server
   error, the client does not know whether the server stored the submit.
   It MUST NOT send it again. It drops all unsent queued submits as in
   rule 4, fetches the page again, and tells the user that the result is
   unknown.
6. **Timeout.** The client waits for an answer at most a set time, counted
   from when the submit is sent. 30 seconds is a sensible default; it
   should be longer than the server's slowest submit.
7. **Cancel.** A submit that is not sent yet may be cancelled. It is
   dropped with the later queued submits on the same path and subject, as
   in rule 4. A sent submit cannot be cancelled.
8. When the user changes, the client drops the queue and reports the
   dropped submits before it shows the new user's pages.
9. **Limit.** A client SHOULD bound the number of unsent queued submits
   and refuse a submit beyond the bound at once, without showing it.

**Preconditions.**

10. Just before it sends a queued submit S, the client updates S's
   preconditions from its **own answers**: the stored outcomes of earlier
   queued submits on the same path and subject, received after the **read
   point** of the confirmed page S was made on. The read point is a time no
   later than that page's data: when the client requested a fetched page,
   or sent the submit whose outcome frame it is. A stream frame does not
   move the read point, because it may show the page from before an answer
   that arrived first. For each field in S's
   preconditions, it takes the last such outcome whose action touches the
   field; a change of an autosave action touches only its input's field
   (6.5.4). If that outcome's `frame` holds the subject (block or form) with a
   token for the field, in `page`, `patch`, `edit` or an `insert` op, S uses that token. Otherwise S keeps its
   recorded token. A precondition is never dropped. For a bulk submit
   (6.8), the client does the same for each subject's entry in
   `subjectPreconditions`. An earlier submit is on a subject when its
   `subject` is that block or its `subjects` hold it.
11. The client MUST NOT take a token from a stream frame or a fetch for
    this. Such a page may carry another user's change, and its token would
    overwrite that change without a `stale`.

**Answers.** Frames and page fetches of one page run one at a time, in the
order they arrive, whether they come from the stream or from an outcome.

12. A `gone` frame, or an answer of 403, 404 or 410, is handled as a `gone`
    frame on the stream (9). The client also drops the page's unsent queued
    submits and reports them.
13. A `reload` frame, or a `stored` outcome without a frame, fetches the
    page again.
14. An outcome frame applies to the confirmed page as a stream frame does,
    unless the page took a stream frame, a fetch, or a later answer after
    the submit was sent. Then the frame may be older than the page, and the
    client fetches the page again instead.
15. At most one fetch of a page runs and one waits. A fetch requested
    while one waits joins it. A frame that arrives while a fetch waits is
    covered by that fetch. A fetch for an outcome never joins a fetch that
    already runs, because that fetch may miss the write.
16. A submit's pending change is removed in the same step that installs the
    confirmed page that reflects it, or when a frame at the confirmed
    position arrives for it. A refused outcome without a frame, a failed
    fetch, or a dropped submit removes it at once.
17. Any other 4xx answer to a submit is a refusal (rule 4), with the
    answer's Problem. Any other answer is an unknown result (rule 5).
18. After its frame is applied, or after the fetch, the client selects the
    outcome's `focus` if it is on the page, the page is still open, and the
    user has made no newer submit on it.
19. **Notice.** Only a parsed `stored` outcome has a notice; rules 5, 12
    and 17 give none. A client SHOULD announce the notice to assistive
    technology, for example through a polite live region, once the
    screen the outcome leads to is shown: after the frame or fetch of
    rules 13 and 14, or after the navigation of 10.1 opens or reveals its
    screen. It does not wait for a frame that navigation drops. When
    `focus` applies too, it announces the notice after the focus move. It
    announces the notice before the warnings, and each notice at most
    once. It MAY drop or merge a notice not yet announced when a newer
    outcome's notice arrives. It MAY also show the notice, such as in a
    toast, and MAY write it to a local log, but does not send it to
    remote logs or telemetry. Before any of this, it replaces control
    characters and bidi controls (U+200E, U+200F, U+202A to U+202E, U+2066
    to U+2069) with spaces and cuts the text to 256 characters.

**Problems and closed pages.** A refused outcome's problems are kept with
the submit's subject. They are cleared when the user makes a new submit
with the same subject, when the page no longer holds that subject, or when
the page is closed. Queued submits outlive the page that made them: when
the user leaves a page, its queued submits are still sent. Their answers
update tokens (rule 10), but no frame is applied and no fetch made for a
closed page. The client reports every answer and every dropped submit, so
that a refused save is never lost silently. A report of a stored answer
SHOULD use its `notice`, with its warnings.

## 8. Problems

```json
{"code": "stale", "path": "/fields/status", "subject": "TKT-1", "detail": "Changed by someone else."}
```

`code` is a short machine word. `path` is a JSON pointer into the subject,
such as `/fields/<field>`. `detail` is text for people. A client shows a
problem next to the field `path` names when it can, else with the subject,
else on the page. A mark (3.1) has no fields: with a mark subject the
client shows the problem with the mark's block.

In an outcome (7.2), a `path` of `/values/<name>` instead names the input
`name` in the form of the submitted form action (6.5). No subject has a `values`
member, so no earlier path changes meaning. `<name>` is unescaped as in any
JSON pointer (`~1` is `/`, `~0` is `~`). The client shows the problem next
to that input, and keeps the form open with the values the user entered
when it can. When the form has no input of that name, the client shows the
problem with the subject, else on the page. For an autosave action,
`/fields/<name>` also names the input (6.5.4).

```json
{"code": "invalid", "path": "/values/qty", "detail": "At most 99."}
```

Core codes: `stale`, `forbidden`, `invalid`, `not_found`, `unknown_action`, `caps-unknown`,
`conflict`, `unavailable`, `needs_input` (7.2). Servers MAY pass other codes through. A client
treats an unknown code as `invalid`.

## 9. Frames and freshness

```json
{"position": "p43", "page": {}}
{"position": "p43", "base": "p42", "patch": {"blocks": [], "markup": [], "classes": {}}}
{"position": "p43", "reload": true}
{"position": "p43", "gone": {"code": "forbidden", "detail": "You no longer have access."}}
```

A frame has exactly one of:

- `page`: the whole new page. It replaces the old one.
- `patch`: in-place changes. Each block in `patch.blocks` replaces the block
  with the same id. Each markup entry in `patch.markup` replaces the entry with
  the same id. `patch.classes` adds or replaces classes. A patch MUST NOT add,
  remove or reorder blocks or markup, or change any markup's `parent`,
  `start`, `end` or `at`. A server sends `edit` (9.1) or `page` for those.
- `edit`: structural changes, such as adding, removing or moving blocks and
  markup (9.1).
- `reload`: the client fetches the page again.
- `gone`: a Problem. The page is no longer available to this user, for
  example `not_found` or `forbidden`. The client shows the problem and MUST
  NOT reconnect the stream. The server closes the stream after it.

A frame whose `position` equals the client's position changes nothing,
unless it is `reload` or `gone`.

A patch or edit frame carries `base`: the position of the page it was
computed from. A client whose page has another position MUST reload instead of
applying the patch. A client that receives a patch naming an id it does not
have, or a patch that would change structure, MUST reload.

Two values are equal when their JSON values are equal, with an absent
member equal to an empty list or map. A server computes a frame from the old
and new page with the **diff rule**:
`patch` when block order, markup order and every markup's structural members
are unchanged, and no class was removed; else `edit` when the caps allow it
and 9.1 permits it; else `page`.

A patch and an edit carry blocks, markup and classes only. So a server
sends a `page` frame when any page-level member other than `position`
differs: `halyard`, `path`, `title`, `subject`, `facts`, `lens`, `props`,
`links`, `actions`, `warnings`, `regions`, `menu` or `decor`. A change to the facts after a
submit, such as a new status, therefore reaches the client.

Frames on a stream follow the caps of the stream request (section 18).

### 9.1 Edit frames

```json
{"position": "p43", "base": "p42",
 "edit": {"ops": [{"op": "move", "id": "TKT-1", "into": "lane:done", "after": "TKT-7"}],
          "blocks": [], "markup": [], "classes": {}}}
```

An `edit` frame changes the structure of a page in place. A server sends one
only when the caps of the request hold `edit@1` (18.2). `edit.ops` is a list
of tree operations. `edit.blocks`, `edit.markup` and `edit.classes` work as
in `patch`.

| Op | Members | Effect |
|---|---|---|
| `insert` | `block` or `markup` (exactly one), `into`, `after` | Adds a new node. A markup node is added empty. |
| `remove` | `id` | Removes the node with its whole subtree. |
| `move` | `id`, `into`, `after` | Moves the node, with its subtree. |

`into` is the id of the markup node that receives the node; absent or empty
means the root. `after` is the id of a child of `into`, a block or markup;
the node goes right after it. Absent or empty `after` makes the node the
first child.

A client applies an edit frame as follows:

1. It reloads when `base` is absent or differs from its page's position.
   It also reloads when the edit has more ops than its page has blocks and
   markup entries plus 64. This bounds the work of one edit. A server sends
   a `page` frame instead of such an edit.
2. It builds the tree (4.3).
3. It applies each op in order to the tree. "On the page" means after the
   earlier ops. `move` first detaches the node with its subtree. The client
   MUST reload when an op does not apply: the op is unknown or does not
   decode; `insert` has neither or both of `block` and `markup`, or its id
   is on the page; `remove` or `move` names an id that is not on the page;
   `into` is not a markup node on the page; or `after` is not a child of
   `into`. So a `move` into the node's own subtree, or after itself,
   reloads.
4. It flattens the tree (4.4). The `parent`, `start`, `end` and `at` of an
   inserted markup entry are ignored; flattening sets them.
5. It applies `edit.blocks`, `edit.markup` and `edit.classes` as a patch,
   with the patch's reload rules.

A frame whose `edit` does not decode means reload. The result of an edit is
always a valid page.

A server MUST NOT send an edit unless everything outside `blocks`, `markup`
and `classes` is equal on both pages, no class was removed, and applying the
edit to the old page gives the new page's `blocks`, `markup` and `classes`
(equal as above). Pages not in flattened form (4.4) therefore get `page`
frames. A server MAY send `page` instead of an edit. Edits are computed per
user, like every frame (section 15).

## 10. Shell

```json
{"halyard": "2.1", "title": "Tickets", "home": "/board/tickets", "menu": "/_menu"}
```

The shell is what a client loads first. The shell MAY carry `menu`, the
path of the menu page (10.6), and `regions`, the regions of screens whose
page declares none (10.2). The shell MAY carry `search`, the path of a
page that finds items by text (10.5).

**Main entries.** A main entry is a menu entry the user needs in reach at
all times (10.6). It is the server's choice, not a user setting. A client
that always shows the whole menu MAY ignore it. A client with little room
keeps main entries in reach.

**On a phone.** A client on a phone SHOULD show a tab bar with these tabs,
in this order. The main entries and the Menu tab come from the menu of
the Home tab's current screen (10.6).

- Home: the shell `home`. A switch between places (spaces) that the
  menu page offers stays visible here, for example as a title menu.
- One tab per main entry, labelled with the entry's label (10.6).
- Menu: the menu page. The client MAY fold headed sections.
- Search, when the shell has `search` (10.5).

Each tab keeps its own stack of screens (10.1). The bottom screen of Home
is `home`, the bottom screen of a main tab is its entry's path, and the
bottom screen of Menu is the menu page. Opening an entry from Menu or a
result from Search pushes a screen in that tab, so back returns to the
menu or the results. Switching tabs keeps every stack. Choosing the tab
that is already selected returns it to its bottom screen, and asks first
when a screen it drops holds unsaved edits. A switch to another place
resets every stack: Home starts at the new path and the other tabs start
afresh. It asks once first when any tab holds unsaved edits. When the
Home tab reaches a screen with another menu path, the client resets the
stacks of the Menu tab and the main tabs in the same way, and asks first
when one of them holds unsaved edits. With no main
entries, no menu and no `search`, a phone shows Home alone, without a tab
bar.

A terminal client MAY show the main entries as a one-line bar with keys,
beside its key hints. A browser in a narrow window MAY show the same tabs
as a phone.

**Language and time zone.** The shell MAY carry `lang` and `timeZone`:

```json
{"halyard": "2.1", "title": "Taken", "lang": "nl", "timeZone": "Europe/Amsterdam"}
```

| Field | Meaning |
|---|---|
| `lang` | The language of the user's interface, as a BCP 47 tag, such as `nl` or `en-GB`. |
| `timeZone` | The user's time zone, as an IANA name, such as `Europe/Amsterdam`. |

The server decides both, for example from a user setting, and sends the
page text in that language. A client uses `lang` for the text it writes
itself, such as Cancel, Loading or "Fill this in.", and for formatting
numbers and dates. It picks the closest language it has: an exact tag,
then the tag's first subtag (`en` for `en-GB`), then its own default. A
client uses `timeZone` to format an `instant` (17). It ignores a value it
cannot use, such as an unknown zone, and then uses the device's setting.
Both apply from the next time the client loads the shell.

Before the shell arrives, a client MAY use a starting language and time
zone: ones the hosting app gives, else the device or browser setting. It
writes its own text, such as Loading or "Cannot reach the server.", in that
language. The shell's `lang` and `timeZone`, when present and usable,
replace them. A client SHOULD send the starting language in
`Accept-Language` on the shell request, so a server without a user setting
can choose `lang` from it.

### 10.1 Navigation

The server says what a step means. The client chooses how it looks: a
phone may push a drill and show a task as a sheet, a desktop may show a
task as a dialog, a terminal may treat every step alike.

**Negotiation.** A client that follows this section lists `nav@1` in its
caps (18.2). A server sends actions of kind `dismiss`, `intent` on actions,
and `intent`, `dismiss` and `until` on outcomes, only when the caps of the
request hold `nav@1`. Without it, the server falls back:

- An outcome with `dismiss` and `until` and no `to` gets `to` = `until`.
- An action of kind `dismiss` becomes an action of kind `open` whose `to`
  is the action's `to`, else its `until`. Without either, the action is
  left out.
- `intent`, `dismiss` and `until` are then removed, and `prefetch` is
  removed from an action that was of kind `dismiss`.

**The stack.** A client keeps a stack of screens per window and server,
oldest first. A phone keeps one per tab (10). The last entry is the current screen. An entry has a `path`,
as the client fetched it, and an `intent`: `drill` (absent) or `task`, how
the screen was opened. A screen opened from the shell or as a deep link is
the bottom entry. Two entries with the same path are still two entries; the
client tells them apart by identity.

**Paths.** A client follows a `to` or `until` only when it starts with `/`,
does not start with `//` or `/\`, and holds no ASCII control character
(U+0000 to U+001F, U+007F). Browsers drop tabs and line breaks from a URL,
so `/`, a tab and `/x` would become `//x`. Otherwise it ignores the whole
navigation of that action or outcome, and reports it to developers. Paths
compare as strings, exactly.

**Steps.** A client applies the navigation of an action of kind `open` or
`dismiss`, or of an outcome, in this order:

1. If the action has kind `dismiss`, or the outcome has `dismiss: true`:
   - Without `until`: remove the last entry.
   - With `until`: search the entries below the last one, nearest first,
     for path `until`. If one is found, remove every entry above it.
     Otherwise replace the last entry with `{until}`, intent `drill`.
   - When the stack is then empty, it becomes one entry: the shell's
     `home`.
2. If `to` is present, open it by `intent`:
   - `drill` (also absent or unknown): push `{to}`. When `to` equals the
     path of the last entry, push nothing and fetch that page again.
   - `task`: push `{to}` with intent `task`.
   - `replace`: set the path of the last entry to `to`. It keeps its
     intent. On an empty stack, push `{to}`.

`until` without `dismiss` has no effect.

**The stack on a submit.** A client that keeps a stack sends its newest 32
entries as `stack` (7). The last entry is the screen the submit came from.
A server uses at most the last 32 entries, ignores the whole stack when the
last entry's path is not the submit's `path` or when it is not a list of
entries, and reads an unknown intent as `drill`.

**Client rules.**

- The client applies an outcome's navigation and `focus` only when the
  entry the submit came from is still the current entry. A late outcome
  does not move a user who has moved on.
- The client shows `refused` problems and `warnings`, and announces a
  stored outcome's `notice` (7.3), even when the submit's screen is no
  longer current, for example in a status line.
- When navigation dismisses or replaces the submit's screen, the client
  drops the outcome's `frame` and `focus`. The new current screen fetches
  its page and shows the outcome's `warnings`. When navigation only pushes,
  the `frame` still applies to the screen underneath, and `focus` is
  dropped.
- When a screen becomes current again, for example when the user goes
  back, the client MUST fetch its page again, unless it held the page's
  stream open and live the whole time the screen was hidden. A page whose
  stream answered 204 is fetched again too. So a client may close the
  streams of screens it does not show. The client SHOULD show the page it
  has at once and replace it when the fetch answers, rather than show a
  loading state. It may animate the changes, as the platform suits. The
  user may act on the old page meanwhile: preconditions (7.1) catch any
  change the fetch would have shown.
- When a revealed screen's page answers 404 or 410, or its stream sends
  `gone` with code `not_found`, the client dismisses it as well, also when
  the user goes back. A 403 or another problem is shown in place. When
  `home` is gone, the client shows the problem. When the page goes away
  while a submit from it awaits its outcome, the client handles the
  outcome first, so a delete's outcome can open a screen over it.
- A client MUST always offer a way to leave a screen: back, cancel or
  close.
- A web client replaces browser history on a dismiss, so forward does not
  re-enter a dismissed task. The browser then has two entries with the same
  stack. Going back SHOULD skip the second, so the user does not see the
  same screen twice.

**Updates in place.** Some navigation refines the current screen instead
of leaving it: a query form whose path differs from the current page only
in its query (6.5.1), and a change of tab when a client draws a page as
tabs and only the query or the open tab changes. The
client opens these with intent `replace`. It does not show them as a new
screen:

- The client keeps the current page on view until the new page arrives.
  It then swaps the content without a blank or loading state in between.
  It MAY show a small progress sign while it waits.
- Where the same element is still on the page, such as the input of the
  query form, the client keeps focus, caret, selection and scroll.
- Opening the query does not end the typing. Until an input has lost
  focus and no pause before applying it runs (6.5.1), neither the page on
  view nor a new page overwrites what the user typed in it. This holds for
  every control that applies a query form, including one a lens draws.
  After that, the client MAY show the value of the page on view.
- A query opened from a form carries the user's latest value of every
  input of the form, also one whose own query is still in its pause or on
  its way.
- A newer update in place replaces one still loading. The client ignores
  the older page when it arrives.
- A web client replaces the browser history entry. It does not add one.

**Server rules.** The stack is a hint. A server MAY use it to choose
navigation. It MUST NOT use it for authority or validation, and MUST NOT
assume the user saw or may see the pages it names. A page never depends
on the stack.

### 10.2 Regions

A **region** is a place beside the current screen where the client shows
live pages, such as a list with live counts or a panel with the details
of a selected row. A **region type** is a vocabulary type, such as
`halyard-ui.inspector@1`, that says what a region is for and how clients draw it
(`manifest.md` 2.2). The **region stack** is the list of pages open in one
region, oldest first. It is separate from the screen stack of 10.1.

Core gives every region the same rules for streams, safety, opening and
fallback. What a region is for, where it goes, how it looks on a small
screen and what navigation from it does belong to its region type.

**What a region type says.** Besides what its regions are for, a region
type says:

- Its placement on a wide screen. `leading` regions go after the menu
  (10.6), before the main screen, in display order. `trailing` regions go after the main screen.
  `overlay` regions go beside the leading regions, over the main screen,
  which does not move or shrink. An `overlay` region shows only while its
  region stack holds a page, and its entry carries no `path` (10.2.1). A
  client that cannot draw over the screen, such as a terminal, places it
  as `leading`. On a narrow screen the region type says where its regions
  go, such as a sheet.
- Its navigation rule, `push` or `reset` (10.2.5).
- How many top pages of the region stack it shows: 1 or 2 (10.2.3).
- Whether it is transient: its regions close when the screen changes
  (10.2.4).

Dialogs, such as a confirm question or a task, are drawn over every
region.

A region page has facts like any page (2.2). Where a client draws a title
for a region page, such as in the region's header, it shows the page's
facts with that title, by the rules of 2.2.

#### 10.2.1 Declaring regions

A page or the shell MAY carry `regions`, a list of region entries in
display order:

```json
"regions": [
  {"id": "lists", "type": "halyard-ui.lists@1", "path": "/s/x/_lists"},
  {"id": "peek", "type": "halyard-ui.flyout@1"},
  {"id": "detail", "type": "halyard-ui.inspector@1", "props": {"label": "Details"}}
]
```

| Member | Required | Meaning |
|---|---|---|
| `id` | yes | Unique in the list. Matches `[a-z][a-z0-9-]*`. Actions name it (10.2.3). |
| `type` | yes | A region type name in canonical form (2.1). |
| `path` | no | The page the region shows when its region stack is empty. It follows the path rules of 10.1. Absent: the region starts empty. |
| `props` | no | Decoded against the region type's manifest (section 19). |

A list holds at most 32 entries. The regions of a screen are the
`regions` of its page, or else the `regions` of the shell. An empty list
means no regions on that screen.

A client drops an entry whose `id` breaks the grammar or repeats an
earlier `id`, whose `path` breaks the path rules of 10.1, whose props
fail to decode, or that has a `path` while its type has placement
`overlay` (10.2). It uses at most the first 32 entries. It reports each of
these to developers. A library's strict check (`manifest.md` 4.4) reports
such a list to the server's developers.

#### 10.2.2 Negotiation and fallback

Region types are listed in caps like any type (18.2). A server sends a
region entry only when its type is in the caps, after the type fallback
(`manifest.md` section 6). It removes any other entry. A region type has
no baseline, so no core cap is needed: a client that lists a region type
handles regions.

A server SHOULD keep what a region shows reachable for a client that draws
no region of that type. For a region that actions open, the same actions
open their page as a screen (10.2.3).

A client never draws a region type it does not render. With caps in use,
an unknown type points to a server bug: the client ignores the entry and
reports it.

#### 10.2.3 Opening a page in a region

An action of kind `open` (6.1) MAY carry `region`, the `id` of a region:

```json
{"id": "show", "kind": "open", "label": "Show", "to": "/e/42/_detail",
 "region": "detail", "scope": {"level": "block"}}
```

- When the current screen has a region with that id, the client opens `to`
  in it and ignores `intent`.
  - From a page in the same region, it drops the pages above that page
    from the region stack, then pushes `to`. So a row in the older of 2
    shown pages replaces the newer one.
  - From anywhere else, it replaces the region stack with `{to}`.
- When the current screen has no region with that id, the client ignores
  `region` and opens `to` by `intent` (10.1). So when the server removed a
  region for lack of caps, the action still works as a screen.
- A query form (6.5.1) with `region` opens the path it builds in the
  region.
- **Updates in place.** When an `open` action or a query form on a region
  page leads to a path with the same part before `?` as that page, and
  names no region or that page's own region, the client replaces that
  page in the region stack with the new path. The pages above it stay. It
  does not push, and it does not navigate the screen (10.2.5). It follows
  the rules of 10.1 under "Updates in place". Unlike on a screen, this
  holds for every `open` action, so paging links stay in the region. When
  the page was the region's `path`, the new page becomes the only entry of
  the region stack, so closing it shows the `path` again.
- A client keeps at least 2 pages in a region stack, and MAY keep more.
  When it keeps no more, a push drops the oldest.
- A region type shows 1 or 2 top pages of the region stack. With 2, the
  client draws the top 2 pages of the region stack side by side, older
  first. It never draws the region's `path` beside a page of the stack.
  Both pages are live: each has its stream, and the user can act on both.
  A client without room for 2 draws only the top page.
- The client offers a way to close the top page of a region stack. When the
  last page closes, the region is empty again, or shows its `path`. The
  client need not offer to close a region that shows only its `path`. With
  2 pages shown, closing the older one closes both.
- On a client with a keyboard, Escape closes the top page of the last
  `overlay` region in display order that holds a page, when nothing else
  uses the key first: an open dialog or menu, an input that drops a draft
  (6.5.4), or a page's own use such as clearing a bulk choice (6.8). It
  asks first as 10.2.5 says. Focus then moves as "Focus after a close"
  below says.
- **Outside click.** On a client with a pointer that draws an `overlay`
  region over the screen, a click on the screen it covers closes the top
  page of the last `overlay` region in display order that holds a page, as
  Escape does. Such a click is a press and a release of the primary button,
  without a modifier key, both on the covered screen and outside every
  region. A press that starts in a region and ends outside it is not one,
  nor is a drag or a scroll. While a dialog, a menu or a command palette is
  open, a click is not an outside click; a click outside an open menu
  closes only that menu. The outside click only closes: the control under
  it gets no press, focus or activation, also when the user keeps a draft
  (10.2.5). So a click behind the overlay never runs an action. A click on
  another part of the window, such as the menu (10.6), acts as
  usual. Where the client draws the region as a sheet, the platform's
  rules for sheets apply instead.
- **Toggle.** Each page of an `overlay` region's stack keeps its opener: the
  `open` action that pushed it, by the action's `id`, the block it acts on
  and the page it is on. When the user activates
  that opener again, with any control or key, while the page it pushed is
  still in the region stack, the client closes that page and the pages
  above it instead of opening the page again. It asks first as 10.2.5 says.
  An update in place keeps the opener of the page. A query form (6.5.1) is
  no opener: sending it again shows its new results. For an `overlay` region
  this replaces the rule of 10.6 that a menu entry fetches the page again.
  The second click of a double click is not a new activation.
- **Focus after a close.** When the user closes a page of an `overlay`
  region with Escape, a close control, an outside click or a toggle, focus
  moves to the control the user activated to open that page, or, when they
  used a key, to the element that had focus then. When that element is no
  longer on screen, focus moves to the block the opener acts on. When that
  is gone too, focus moves to the page that remains in the region, else to
  the current screen. A client with a cursor instead of focus, such as a
  terminal, moves its cursor the same way.
- An outcome cannot name a region. Only the user's activation of an `open`
  action, from the screen, a region or the menu (10.6), with its own control or its
  `key`, fills a region.
- A client MAY mark the block whose action filled a region as selected,
  while the page that action opened is in the region.

A menu entry (10.6) whose entry action has `region` follows the rules of
10.6 for choosing an entry.

#### 10.2.4 Lifetime

Every page in a region is an ordinary page with its own stream. A client
SHOULD close the stream of a region page it does not show, and fetch the
page again when it shows it.

When the current screen changes:

- A region whose entry has the same `id`, `type` and `path` as before keeps
  its region stack and streams, and takes the new `props`.
- Every other region starts again from its `path`, or empty. This clears
  what actions opened in it.
- While the new screen's page loads, the client keeps the regions it has.

A region whose type is transient starts again from its `path`, or empty,
whenever the anchor of the screen stack becomes another entry, even when
the region keeps its entry. The anchor is the last entry that is not a
task. So a drill, back, or a reset of the stack, such as a switch to
another space (10), closes it. An update in place (10.1) keeps the entry
and does not, nor does a task opened over the current screen, nor the
return from such a task.

A region keeps the last page it showed on view until a new page of that
region arrives or its path changes: through a fetch, a reconnect, a hidden
tab and a restart of the client. A region with no page yet shows an empty
frame.

#### 10.2.5 Acting in a region

A region is not part of the screen stack.

- A submit from a region page sends no `stack`.
- An outcome's `frame` and `focus` apply to that region page only.
- A dismiss, of an action of kind `dismiss` or of an outcome with
  `dismiss: true`, closes the page it came from and the pages above it in
  the region stack. On an empty region stack it closes nothing. `until`
  has no effect.
- Navigation to `to` from a region page, of an action that names no region
  or of an outcome, follows the region type. A type that **pushes** opens
  `to` on the screen stack by `intent` (10.1, step 2). A type that
  **resets** replaces the screen stack with one entry `{to}`, intent
  `drill`, as a menu entry does (10.6), unless `intent` is `task`: then it
  opens `to` as a task on the current screen stack (10.1, step 2), so a
  form or dialog from the menu opens over the current page. A client that
  knows no rule for the type resets. A `to` that breaks the path rules of 10.1 is ignored.
- The client applies an outcome's navigation and `focus` only while the
  page the submit came from is still shown in its region.
- After a `stored` outcome of any submit, the client fetches each region
  page it shows again when that page's stream answered 204, because no
  stream will show the write. It shows the page it has until the fetch
  answers, as in 10.1.
- Before navigation or opening a page in a region drops a form with
  unsaved edits, the client asks the user.

#### 10.2.6 Failure

When a region page answers 403, 404 or 410, or its stream sends `gone`, the
client removes it from the region stack, with the pages above it, which
were opened from it. The screen and the other regions stay. When it was
the region's `path`, the region stays empty until the
regions of the screen change.

### 10.3 Prefetch

The server says which navigation may be fetched early. The client decides
whether and when to do so. The default is not to.

**Levels.** The member `prefetch` has one of two values:

- `intent`: the client MAY fetch the path when the user shows intent to
  choose it.
- `visible`: the client MAY also fetch it because the item is on screen. A
  server grants this only where building the page is cheap and the user is
  likely to open it.

Absent, or any other value or type, means no prefetch. It never makes the
page invalid.

**Permission.** A path may be prefetched from a page when at least one
offered action (6.3, 6.6) on a subject of the page gives
exactly that string and has a level. The highest level wins: `visible`, then
`intent`. An action without a level does not veto. On actions the member
counts only for kind `open` that is not a query form (6.5.1), and never
for scope level `gesture`. A client ignores it elsewhere. A path that breaks the
path rules of 10.1 never counts. To allow it for some blocks only, a server
targets the action with a selector (6.2). Each page the client shows, the
menu page and region pages included, gives permission for its own actions,
each within the limits below.

Only the first 16 actions of the page, in page order, that have a level,
kind `open`, are not a query form and have a scope level other than `gesture` count. The rest
are ignored. A `to` or a filled path over 2048 bytes (UTF-8) never counts,
The actions fill at most 1000 paths: actions in page order, and for each
its subjects in the order of `blocks` or `markup`; for level `mark`, the
kept marks of each block in `blocks` order, in mark order. Later subjects get none.
So a page gives at most 1000 paths of at most 2048 bytes.

**Request.** A prefetch is a page request with `prefetch=intent` or
`prefetch=visible` in the query. The server MUST authorize it and build the
page exactly as without it. It MAY use the marker for logs, metrics and
priority. It MAY refuse a prefetch with 429 or 503 before it builds the
page. It SHOULD count prefetches against a separate, smaller rate limit than
other requests, and SHOULD NOT extend a session because of one. The marker
is a hint from the client and grants nothing. A client does not open a
stream for a prefetched page.

**Prefetching.**

- A client MAY ignore `prefetch`.
- Intent is a hover, keyboard focus or a press. A touch press counts only
  after 100 ms without scrolling, and its request is cancelled when a scroll
  starts.
- A client limits requests in flight. Leaving cancels only a request that
  intent started or took over. Intent on a `visible` request in flight takes
  it over.
- Opening a path whose request is in flight does not cancel it. The client
  uses its answer as a held page and then fetches as below. If the request
  fails or is dropped, the client fetches at once.
- A client follows a path only under the path rules of 10.1.
- A failed prefetch shows nothing. After 429 or 503 the client stops
  prefetching for a while, following `Retry-After`. After a 429 or 503 to a
  `visible` request it need only stop `visible` ones.

**Visible items.** A client MAY ignore `visible` and treat it as `intent`.
One that fetches because items are on screen:

- SHOULD do so only when the app or user switched it on, and not in the
  background, while the shown page is held, or on a metered, low-data or
  battery-saving state it can tell.
- MUST count only the primary `open` action of a block in the screen's own
  page. The menu page, menus and region pages do not count.
- MUST fetch at most 3 distinct paths per screen-stack entry, each once,
  without retry. Going back, a frame, a drop or a reconnect does not restore
  this. Paths fetched through intent do not use it.
- SHOULD wait until scrolling has rested for 300 ms, and take blocks at
  least half in view, in page order, one request at a time and after
  requests for intent.

**Holding the answer.**

- In memory only, for the same path and caps, for at most 30 seconds from
  when the request was sent.
- The client drops held pages and cancels requests in flight, discarding
  late answers: when a submit is sent and again at its outcome; on a
  `reload` or `gone` frame; on a user refresh; on a 401; and when the
  credentials or server change.

**Opening a held page.**

1. The client may show it. It offers no actions on it.
2. It fetches the page, with a time limit. A timeout counts as a failure.
   Input meanwhile acts on the item the user saw, or is ignored.
3. It then opens the stream with the fetched `position`. The fetch and the
   stream do not run together, so an older answer cannot replace a newer
   frame.

A client never sends the held page's `position`, in a stream request or a
submit, and applies no frame to it. When the fetch answers 401, 403, 404 or
410, the client removes the held page. On any other failure it marks the
page as not up to date, offers no actions and offers a retry.

### 10.4 Navigation keys

```json
{"id": "go-mine", "kind": "open", "label": "Open", "to": "/tasks/mine", "key": "t",
 "scope": {"level": "block", "target": "mine"}}
```

The `key` of a menu entry's entry action (10.6) also names the entry for
the keyboard, wherever the user is. It is valid when it is one character
from `a-z` or `0-9`. Like any action's `key` (6.1), it is a hint: the
server does not rely on it.

The usable keys of a menu page are the valid keys of its entries, each
taken from the first entry, in block order, that carries it. A client
ignores a key that is not valid and a key that an earlier entry already
carries. The keys in use are those of the menu page the client shows for
the current screen, read when the user presses the key. A screen whose
page names its own menu uses that menu's keys only.

The client chooses the gesture that suits its platform. A web client and
a terminal client SHOULD open an entry when the user presses `g` and then
the entry's key, within about two seconds, outside a text input. Browsers
and window managers already take modifier keys and digits. A desktop
client MAY offer the entries in a menu with its own shortcuts instead. A
client opens the entry as when it is chosen from the menu (10.6).

A client that lists keyboard shortcuts lists these keys with the entry
labels. A client that draws a page with a query form (6.5.1) SHOULD focus
the form's first text input when the user presses `/` outside a text input.

Single-character shortcuts get in the way of speech input and of some
assistive technology. A client SHOULD let the user turn them off.

### 10.5 Search

```json
{"halyard": "2.1", "title": "Tickets", "search": "/search"}
```

The shell's `search` is the path of a **search page**: an ordinary page
that lists the items whose title, id or other text matches a query. A
client that offers a quick way to find an item, such as a command palette,
uses it, and lists only the results. Menu entries and actions are not
part of such a dialog: a menu that needs a search is too large.

**Query.** The client removes ASCII white space (U+0009, U+000A, U+000C,
U+000D and U+0020) from both ends of the user's text.
When the trimmed text is empty, it fetches nothing. Otherwise it builds the
path as a relation input builds its source path (6.5.2): the trimmed text
becomes the query value `q`. The client ignores `search` when it is absent,
breaks the path rules of 10.1 or contains `#`, and fetches nothing when the
built path is longer than 2048 bytes. A server MUST NOT use a `search` that
already has the query key `q`.

The client fetches as the user types. It waits until the user has paused
for at least 200 ms, and fetches only the latest text. When the text
changes, it cancels a fetch that has not answered and ignores its answer.
A failed fetch shows no results and says that the search failed.

**Results.** Each block of the search page, in block order, gives at most
one result: the block's first block action (6.2) of kind `open` whose
filled `to` (6.6) follows the path rules of 10.1. A block without one gives
no result.

| Result | Value |
|---|---|
| path | The filled `to`. |
| label | The block label. A block without a label (3) gives no result. |
| detail | For a block of type `halyard.entry@1`: its `text` prop, when not empty. Otherwise none. |

The client shows at most the first 20 results. Label and detail are plain text. The
client opens a result as a drill (10.1): it pushes the path onto the
current stack. The action's `intent`, `region` and `prefetch` do not apply.

**Server rules.** A server MUST build the search page for the user and
list only items the user may see, as for a relation source (6.5.2). A
server SHOULD put at most 20 blocks on the page and MAY limit how often a
user searches. A page request does not change data (11), so a fetch per
pause is safe to repeat. The text is user input: a server checks it like
any other value, and SHOULD NOT write it to logs.

### 10.6 Menu

```json
{"halyard": "2.1", "path": "/_menu", "title": "Tickets", "position": "m1",
 "blocks": [
   {"id": "board", "type": "halyard.entry@1", "label": "Board"},
   {"id": "mine", "type": "halyard.entry@1", "label": "My tasks"}],
 "markup": [{"id": "work", "kind": "halyard.section@1", "label": "Work", "start": "board", "end": "mine"}],
 "actions": [
   {"id": "go-board", "kind": "open", "label": "Open", "to": "/board", "weight": "main", "key": "b",
    "scope": {"level": "block", "target": "board"}},
   {"id": "go-mine", "kind": "open", "label": "Open", "to": "/tasks/mine", "region": "peek", "key": "t",
    "prefetch": "intent", "scope": {"level": "block", "target": "mine"}}]}
```

The **menu page** is an ordinary page (section 2) that lists where the
user can go: the places of the app, grouped by `halyard.section@1`
markup. The shell's `menu` names it. The page of a screen MAY carry
`menu` too, such as a menu per space. The **menu of a screen** is its
page's `menu`, else the shell's. Only the page of a screen counts: a
`menu` on a region page or on a menu page is ignored. A `menu` that breaks
the path rules of 10.1 counts as absent; the client reports it to
developers, and a library's strict check reports it to the server's
developers. While a task is on top of the screen stack, the menu is that
of the anchor (10.2.4), so opening a task does not change the menu.

The name says what the page is: the list of what the app offers. It
stays the menu whether a client draws it as a column, a tab or a list.

**Entries.** The **entry action** of a block of the menu page is the
first action of the page, in page order, that is offered on the block
(6.3, 6.6), has kind `open`, is not a query form (6.5.1) and has scope
level `block`. A block with an entry action whose filled `to` follows the
path rules of 10.1 is a **menu entry**, when the block has a label
(section 3). Its **label** is the block's label; its **path** is the
filled `to`. The client leaves out a block that would be an entry but
has no label, and reports it; a library's strict check reports it too. A block whose entry
action breaks the path rules is not an entry, and the client reports it;
it does not fall back to a later action. The block's other actions are
ordinary actions.

**Main entries.** A menu entry is a main entry when its entry action has
weight `main` (6.1.5), no `region`, and an `intent` other than `task`. A
client honours at most 3 main entries, in block order, each with a path
that no earlier main entry has, and ignores the rest. A library's strict
check reports a menu page with more than 3 entries that the rule above
makes main, counted before the limit and before repeated paths are
removed. On the menu page,
`weight: main` on an entry action means exactly this. The main entries of
a screen come from its menu.

**Drawing.** A client MUST offer the menu of the current screen whenever
the screen has one: a web or desktop client as a column before the main
screen, a phone as its Menu tab (10), a terminal as a column or behind a
key. A client that draws no regions offers it too. It draws the page with
its lens, or as the outline (section 13), like any page, and where the
platform has one, as a navigation landmark. When the current screen is the
menu page itself, the client MAY leave the menu out.

**Head.** A web or desktop client draws the name of the app (the shell's
`title`) at the head of the menu. A vocabulary MAY let the menu page's
lens draw something in its place, such as a switch between places. The
app's name then stays available to assistive technology, and the window
title still names the app. Whether the column shows is the user's own
state: a client MAY let the user hide it and remember that on the device,
and it shows the column again when a leading region (10.2) gets a page.

The menu is not a region and has no region `id`, so no action opens a
page in it. It behaves as a region of placement `leading` that comes
before every other region, shows 1 page and has navigation rule `reset`
(10.2):

- When the current screen changes and the menu of the new screen has the
  same path, the client keeps the menu page and its stream. Otherwise it
  shows the new menu. While the new screen's page loads, or when it
  fails, the client keeps the menu it shows.
- An update in place (10.2.3) replaces the menu page with the new path,
  until the menu of the screen changes. It comes before the rules for
  choosing an entry below: an entry action that leads to the menu page's
  own path with another query updates the menu in place.
- A submit from the menu page sends no `stack`; a dismiss from it closes
  nothing (10.2.5).
- Navigation from the menu page, of an action that names no region or of
  an outcome, resets the screen stack, unless `intent` is `task`
  (10.2.5). On a phone, choosing an entry in the Menu tab pushes it in
  that tab instead (10).
- When the menu page fails, with any problem or a network error, the
  client shows the problem in its place, with a way to try again. The
  menu never goes empty without a sign. The screen stays.

**Startup.** Once the client has the shell, it fetches the first screen's
page and the shell's menu page at once, and draws each when it arrives.
When the first page names another menu, the client drops the shell's and
fetches that one.

**Choosing an entry.** The user's activation of a menu entry, from any
control that offers it (the menu, a tab bar, its key), follows these
rules:

- When the entry action has `region`, the current screen has a region
  with that id, and the current entry of the screen stack is not a task,
  the client opens the path in that region (10.2.3). When the region
  already shows that path, the client fetches it again. In an `overlay`
  region where this entry opened that page, the toggle rule of 10.2.3
  closes it instead. The screen stack does not change.
- Otherwise, when the entry action has `intent: task`, the client opens
  the path as a task on the current screen stack (10.1, step 2).
- Otherwise the client resets the screen stack to `{path}`. When the
  stack is that one screen already, it fetches the page again.

A server that wants an entry to open in a region on every screen declares
that region on the shell, and on each page that declares its own
`regions`, since those replace the shell's (10.2.1).

**Current entry.** A client SHOULD mark as current the entry whose path,
without its query, equals the path of the anchor (10.2.4) without its
query; else the entry whose path, without its query, followed by `/`, is
the longest prefix of it; with a tie, the first entry. So an entry `/` is
current only on the screen `/`. It marks it with `aria-current` or the platform's
equivalent. It does not mark an entry whose entry action has `region`. A
link the client draws for such an entry still leads to its path as a
screen, so opening it in a new window or tab opens a screen.

## 11. HTTP binding

A Halyard server has a base URL. All bodies are `application/json` UTF-8.

| Request | Answer |
|---|---|
| `GET {base}/shell?caps=<caps>` | Shell |
| `GET {base}/catalog` | Catalog (18.1) |
| `GET {base}/manifests` | `{"manifests": [...]}`: every manifest the server uses, the baseline first |
| `GET {base}/page?path=<path>&caps=<caps>` | Page, or 404 with a Problem. With `prefetch=intent` or `prefetch=visible`, a prefetch (10.3) |
| `POST {base}/submit?caps=<caps>` with a Submit | 200 with an Outcome, also when refused |
| `GET {base}/stream?path=<path>&position=<p>&caps=<caps>` | `text/event-stream`, or 204 with no body |
| `POST {base}/upload` with `multipart/form-data` | 200 with `{"id": "..."}` (11.1) |
| `POST {base}/caps` with `{"caps": [...]}` | 200 with `{"caps": token}` (18.2.2) |

`<path>` and the other query values are percent-encoded as query values,
so a `?`, `&`, `=` or `#` inside a path reaches the server intact. The
server decodes each value once. A `path` longer than 2048 bytes, after
decoding in a query or in a submit body, gives 400 with a Problem of code
`invalid`. The answer MUST NOT echo the value. A page request and a stream request MUST NOT change data.

`caps` is optional on every request that takes it (section 18). The shell
takes `caps` since core 2.1, for `regions` (10.2). A `caps`
value that breaks the rules in 18.2 gives 400 with a Problem of code
`invalid`. A token the server does not know gives 409 with a Problem of
code `caps-unknown`, before the server acts on the request. Neither answer
echoes the value.

The stream sends `event: frame` with a Frame as `data`. When `position` in
the query is not the current one, the first frame is a `page` frame. On
reconnect the client sends the position it holds.

A server MUST NOT lose a change made while it opens a stream. It builds the
page, then starts listening for changes. A change can land between the two.
So right after it starts listening, the server builds the page once more,
in the same way as when a change wakes the stream, and sends the diff when
the position moved.

A page with nothing live is **static**. The server decides this. For a
static page the stream answers 204 No Content with no body, after the
same access checks as for a stream: a page the user may not see still
answers 403 or 404.

When the server cannot compute a frame but the client only needs to fetch
the page again, for example after a change it cannot diff, it sends a
`reload` frame and closes the stream. This is a normal end, not a server
failure. It applies both to the first build of the page and to a build
after a wake-up.

A client acts on the status of the stream request as follows:

| Status | Client |
|---|---|
| 200 | Reads frames. When the stream closes, it reconnects after a backoff. |
| 204 | The page is static. The client stops streaming the page. It MUST NOT reconnect and MUST NOT treat the page as gone. The page stays as fetched; a navigation or refresh fetches it again. |
| 403, 404, 410 | The same as a `gone` frame: the client does not reconnect. |
| 409 with `caps-unknown` | The client posts its caps (18.2.2), then reconnects at once with the new token. |
| Other | Reconnects after a backoff. |

A client does not show that a page is live: a live page is the normal
state. It SHOULD show a quiet notice that the page may not be up to date
when the stream of the screen's page failed with an error and has not
opened again for a few seconds, and when it shows a page fetched early
whose fetch failed (10.3). The notice offers to try again, which
reconnects at once instead of after the backoff. A stream that ends
normally and reconnects, a static page and a gone page show no notice.
The spec has no heartbeat, so a stream that stalls without closing is not
detected.

A client parses the stream as follows, so that every client agrees:

- Lines end with `\n`, `\r\n` or `\r`. The stream may arrive in chunks
  that split lines anywhere, including between `\r` and `\n`.
- A blank line ends an event.
- A line starting with `:` is a comment and is ignored.
- Otherwise the field name is the text before the first `:`, and the value
  is the text after it with one leading space removed. A line without `:`
  is a field with an empty value.
- `event` sets the event name. `data` lines are joined with `\n`. Other
  fields (`id`, `retry`) are ignored.
- An event named `frame` with non-empty data is a Frame. Other events are
  ignored. An event with no name is ignored.
- Data at the end of the stream without a closing blank line is discarded.

A screen may hold several streams: one for its page and one for each
region page it shows (10.2). Browsers on HTTP/1.1 allow six connections per
origin across all tabs. A server SHOULD therefore serve Halyard over
HTTP/2, which carries many streams on one connection.

Authentication is out of scope. A server SHOULD take a bearer token in
`Authorization` and use it for every read and write it makes for the user.

A server MUST answer a submit whose media type is not `application/json`
with 415 and a Problem of code `invalid`. Parameters such as
`; charset=utf-8` are allowed. A missing Content-Type is refused too.

### 11.1 Uploads

A server that takes files for `file` inputs (6.5.2) serves
`POST {base}/upload`. The request:

- has the media type `multipart/form-data` with exactly one part: the
  file, in the part named `file`, with a file name;
- carries the header `Halyard-Upload: 1`;
- carries the user's credentials, like every other request.

The server answers 400 with a Problem of code `invalid` when the header is
missing, appears more than once or is not `1`, when the first part is
not the `file` part, or when another part follows it. A server reads the
body as a stream and stops at the first part it refuses, so a body of many
small parts costs no more than one. A browser sends a cross-origin request with a custom header only
after a CORS preflight, so the header keeps other sites from uploading with
the user's cookies (15). The server answers 413 with a Problem of code
`invalid` when the file is larger than it takes, and 403 with a Problem of
code `forbidden` when the user may not upload.

The server MUST authorize the request before it reads the body. It checks
the header, the media type, a declared `Content-Length` against its limit
and the user's right to upload, in any order, and only then parses the
body. So a user who may not upload cannot make the server read, parse or
store a large body. A body without a declared length is cut off at the
limit while it is read.

The server limits the upload ids that wait for a submit, per user and in
total. When the user or the server is at its limit, it answers 429 with a
Problem of code `unavailable`. The client shows the problem. The user can
submit a form that uses an upload, or wait until ids expire.

On success the server answers 200 with `{"id": "<id>"}`. The **upload id**:

- is opaque to the client: the client only sends it back;
- cannot be guessed: forging a valid id is at least as hard as guessing
  128 random bits. A random value from a secure source meets this, and so
  does a value the server signs with a secret key. The choice is the
  server's;
- is bound to the user who uploaded the file; a request without a user
  gets no upload id (403);
- expires when no submit has used it within one hour of the upload.

The client sends the id as the value of the `file` input. The server checks
it on the submit like any other value: an id that is unknown, expired or
bound to another user gets `invalid` with path `/values/<name>`. The same
problem for all three keeps the id from revealing anything. A submit uses
an id at most once. What a submit does with the file, and how long the
server keeps it after that, is up to the server.

When an id expires unused, the server deletes the stored file. It also
deletes stored files that no submit claimed and that are older than one
hour, such as files whose ids were lost in a restart. So unclaimed uploads
do not fill the server's storage.

## 12. Validation

A client or library MUST report these errors for an invalid page:

| Code | When |
|---|---|
| `duplicate_id` | An id is used twice among blocks, markup and marks, or among actions. |
| `unknown_block` | `start`, `end`, `at`, or a link names no block. Links are exempt: they are ignored. |
| `unknown_parent` | `parent` names no markup. |
| `parent_cycle` | Following `parent` loops. |
| `half_range` | Only one of `start` and `end`. |
| `reversed_range` | `end` comes before `start`. |
| `outside_parent` | A range or `at` lies outside the parent's range. |
| `overlap` | Two siblings overlap. |
| `at_on_range` | `at` on markup that has a range. |

Props are not part of page validity. A block whose props fail to decode is
drawn as an unsupported block (section 19); the page stays valid.

## 13. Outline

The outline is the rendering every client can produce. It uses the core and
the baseline vocabulary (section 17) only. Its canonical text form makes it
testable. Libraries MUST produce it byte for byte.

Walk the tree depth first. Indent two spaces per depth level (root children
at depth 0). For each node:

- layout markup (4.6), of any kind: no line. Its children are walked at
  the same depth, in place of the markup.
- markup of kind `halyard.section@1` or `halyard.form@1`: `# ` + label.
- other markup: `# ! ` + kind + `: ` + label.
- block of type `halyard.input@1` whose props decode: `- ` + label, then
  `: ` + its `value` when the value gives pairs (6.5.1), with the pairs'
  values joined by `, `. Typed text never shows in the outline.
- block of type `halyard.entry@1` whose props decode (section 19): `- ` + label,
  then each entry of `fields` with a non-empty `value` as `  label: value`
  one level deeper, then `text` one level deeper as `  > text` when it is
  not empty.
- any other block, or an `halyard.entry@1` whose props do not decode: `- ! ` +
  type + `: ` + label. This is the **unsupported** line.

The outline ignores decorations (section 20) and marks (3.1).

In the outline, a block's label is its `label`, or its id when `label` is
absent or empty. This is the one place where an id stands in for a
block's name: the outline text is for tests, agents and developer tools,
and a client does not show it to the user. A client that draws a page
as the outline for the user (14, 18.4) draws the same tree with the
names of section 3, so it shows no ids. A markup line uses the markup's
`label` as sent.
A type or kind is written in canonical form when it is a valid type name,
and as sent otherwise.

After the tree, for each link in order whose ends are both on the page:
`link ` + label + `: ` + from label + ` -> ` + to label for a link of kind
`halyard.related@1`, and `link ! ` + kind + `: ` + from label + ` -> ` + to label
for any other kind. The link label defaults to the name part of its kind.
Then, for each fact the client keeps (2.2), in order: `fact ` + label +
`: ` + value, after the client cleaned and cut them. Tone, action and
`raw` do not print. Then, for each warning: `warning <code>: <detail>`.
Lines end with `\n`.

## 14. Evolution

- The core version is `major.minor`. Within a major version, core changes
  are additive. A field keeps its meaning; a new meaning is a new field.
- A client MUST ignore unknown members of any object.
- An unknown enum value degrades: an unknown scope level or gesture
  is skipped; an unknown input type is treated as `text`; a lens the client does not
  render gives the outline; a block type, markup kind or link kind the
  client does not render shows as unsupported (section 18.4); a decoration
  the client does not render is left out (section 20.3); an edit op the
  client does not know makes it reload (9.1); an unknown `intent` is
  `drill` (10.1). An action kind is the exception: an action of a kind the
  client does not run is not offered (6.1.1).
- A client that receives a page with a higher **major** version renders the
  outline and says that the page is newer than it understands.
- Vocabularies extend pages only through `props` (page, block, markup, link,
  action, decoration) and their own type names. A vocabulary declares the
  props of each type in its manifest, including action kinds. The props of
  an action of a core kind are free-form.
- Types version by major version. A change that breaks a type's readers is
  a new major version of the type, such as `halyard-ui.card@2`. `manifest.md` lists
  which changes break. There are no feature flags: versions are the only
  axis for changes a reader must understand.
- Anything the user must see when a page degrades to the baseline must be
  in the baseline types the server sends instead (section 18.3).

Core 2.1, while it is a draft, breaks the additive rule once, before the
libraries reach v1. Every type name carries its vocabulary (2.1),
including the baseline's, and the shorthand `name` for `name@1` is gone.
Manifests gain `requires` (`manifest.md` 2.7). Caps gain tokens and
`POST {base}/caps` (18.2.2). A 2.0 reader does not read the type names of
2.1 pages; libraries before v1 support one version only.

Core 2.0 differs from 1.0 as follows. Blocks, markup and links gained
`label`. The props `title`, `text` and `fields` are no longer read by the
core: `text` and `fields` moved into the baseline type `halyard.entry@1`. `facets`
merged into `props`. `uses` is gone; caps and the catalog replace it.
Blocks and markup gained `decor` (section 20).

Core 2.1 adds query forms (6.5.1), a 2048-byte limit on `path`
(section 11), and submits in order: the action member `order` (6.1), the
client queue (7.3) and read-your-writes outcome frames (7.2). A 2.0 client
opens a query form's `to` without the query, which shows the unfiltered
page. It ignores `order` and sends every submit at once. Core 2.1 also adds
navigation (10.1): `intent`, `dismiss`, `until` and the submit `stack`. A
server sends them only to clients whose caps hold `nav@1`. Core 2.1 also
adds regions (10.2), bulk actions (6.8), the `relation` and `file`
inputs with uploads (6.5.2, 11.1) and the `format` hint. A server sends a
region only to clients whose caps hold its type, and `many` and `file`
inputs only to clients whose caps hold `many@1` and `upload@1`. A 2.0
client sees a `relation` input as `text`, ignores `regions` and opens the
`to` of an action with `region` as a screen. Core 2.1 also adds prefetch
(10.3): the `prefetch` member and request marker. Other clients
ignore the member. Core 2.1 also adds the outcome member `notice`
(7.2). A 2.0 client ignores it. Core 2.1 adds typed values to
`halyard.field` (17): `kind`, `raw` and `currency`. A 2.0 client ignores
them and shows `value`. Core 2.1 also adds autosave forms (6.5.4): the
action member `commit`. A client that does not know it shows the action
as a button that sends the whole form. Core 2.1 also adds page facts
(2.2): the page member `facts`, the struct `fact` and the enum `tone`
(17). A 2.1 client MUST show them; no cap gates them, because 2.1 is a
draft. Changes to `title`, `actions` and `facts` reach the client in a
`page` frame (9). A 2.0 client ignores `facts`.

Core 2.0 as a draft replaced the action member `submit: true` with `kind`
(6.1), with core kinds `open`, `submit` and, gated by `nav@1`, `dismiss`,
and with vocabulary kinds (6.1.3). Libraries v0.1 read `submit`; servers of
libraries v0.2 still write `submit: true` on actions of kind `submit`.

## 15. Security considerations

- Classes, `touches`, `optimistic` and input hints are hints. The
  server decides every submit (7.1) and checks every value itself. A
  `pattern` is never a security check.
- A `pattern` comes from the server but may hold user data. A client runs
  it so that it cannot hang the interface (6.5).
- Preconditions detect concurrent changes. They are not authorization: a
  user can read the current tokens and send them. `v` tokens are page
  content: like the rest of the page, they carry only data the user may
  read. A field's `raw` (17) is page content in the same way: it carries
  only data the user may read, and a client may show it.
- The client never sends an operation, only an action id. A server never
  executes client-supplied operations.
- A server resolves a submit only against actions of kind `submit` (7.1),
  so a client cannot submit an action the page offers as navigation or as
  a client-local kind.
- An action of a vocabulary kind runs on the client, and only on the
  user's activation of its own control (6.1.4). Its only request is the
  file fetch of 6.1.3, under the server base with the download rules
  above; the server checks access on that fetch as on any. A server cannot start one
  from a frame, an outcome or a key binding. A client shows where data goes
  before it leaves the client, and what it wrote to the clipboard. A client
  MAY refuse any vocabulary kind.
- A client does not run an action of a kind it does not know, and ignores
  members that do not belong to an action's kind (6.1).
- `order` and the client queue (7.3) are hints. A server MUST NOT depend
  on the order in which submits arrive for authority or validity. A client
  that ignores the queue gains nothing that 7.1 does not already check.
- An outcome's `notice` is text, never markup or a link. A client does
  not turn ids or URLs in it into links, and cleans it of control and
  bidi characters before it shows, announces or logs it (7.3), so it
  cannot forge log lines or terminal output. It names the user's records,
  so a client does not send it to remote logs.
- Page facts (2.2) sit in the header, next to client controls. So:
  - A fact is plain text on every client, never markup or a link.
  - A client replaces control characters and bidi controls in a label or
    value with spaces before it shows one (7.3). Terminal sequences cannot
    change the screen, and a fact cannot read as part of the title.
  - A client draws its own indicators, such as sending, connection and
    sign-in, apart from the facts. A server SHOULD NOT send facts that
    read as client state. A hostile server can still write misleading
    words, as it can in the title.
  - A client keeps at most 8 facts and cuts each label and value to 256
    code points, so a page cannot grow the header without bound. Servers
    keep to the smaller budget of 17.
  - A fact's action is a page action. It has the same scope, confirm and
    server checks as from the action menu (6.1.5, 7.1). Only an action the
    client offers runs; any other id gives plain text.
  - A fact never states its state by tone alone: `value` states it, and
    tone only adds emphasis.
- A client never resends a submit whose result is unknown (7.3), so an
  action does not run twice without the user asking.
- Pages are per user. A server or intermediary MUST NOT cache a page and serve
  it to another user. A per-user cache MUST include the caps in its key.
- A server that computes counts or summaries (such as a lane's count prop)
  MUST compute them over what the user may see. A count over hidden items
  reveals that they exist.
- Placeholder values are percent-encoded, so ids cannot change a path's
  shape. Query form names and values are percent-encoded the same way, so
  `&`, `=`, `?` and `#` in them stay data.
- A query in a path is user input, like submit values. The server MUST
  authorize the data a query selects, for example a filter on another
  user's items, and MUST compute results and counts over what the user may
  see.
- Query form values appear in URLs, so they reach access logs and proxies.
  Values that must not be logged belong in a submit.
  The search text of a relation input, of its create paths and of
  suggestions, up to 64 characters after a trigger, does too (6.5.2).
- Halyard has no password input. A server MUST NOT ask for a password,
  key or other secret in an input block, and a client MUST NOT offer to
  save input values in a password manager.
- A form sends the values of all its inputs, including `readonly` ones and
  ones the server filled in. Every input whose value is sent is reachable
  in block order (6.5), so the user can see what is sent. The server still
  checks every value (7.1).
- A form action may be drawn away from its form, such as in an aside or
  the header. Its form is on the same page, and the client resolves the
  form id only within that page (6.5), so values never cross pages. The
  submit names the form only as its subject; the server reads the action's
  `form` from the page as it now is and refuses a value that names no
  input of that form, so a frame that changed `form` cannot route values
  to another form.
- State a server keeps between a `needs_input` refusal and the follow-up
  submit (7.2) is bound to the user and expires. The server checks
  authority again on the follow-up submit.
- Text from a query that the server puts in a label can be chosen by
  whoever wrote the link. Clients show it as text only.
- A `quote` submit carries text the user chose from one block, and only
  when the user activates the action (6.4). A server treats `quote`,
  `prefix` and `suffix` as untrusted values: it checks their length and
  finds the quote in text the user may read before it stores anything.
- A mark label is plain text. A mark only adds emphasis: it never hides
  or replaces text, and never takes a link's click (3.1). A server checks
  every submit on a mark subject as on a block (7.1).
- `to` and `until` are paths on the same server. A client ignores one that
  does not start with exactly one `/` or that holds a control character,
  so a server cannot send the user to another origin (10.1). A client that
  turns a path into a URL MUST resolve it against the server's base URL and
  check that the origin did not change.
- The submit `stack` is a hint (10.1). It holds paths that may carry
  search terms and ids. A server MUST NOT store it beyond the request and
  SHOULD NOT log it.
- A client MUST always offer a way to leave a screen, so a server cannot
  trap the user in a task (10.1).
- `detail`, labels and props are text. Clients MUST NOT interpret them as
  markup or code.
- Caps only choose how a page is drawn. A server MUST authorize before it
  maps data to types, and the same user MUST see the same blocks whatever
  the caps.
- A server computes each patch and edit from the old and new page of the
  same user. It MUST NOT send one edit, computed from a change to shared
  data, to several users: its ops could name items a user may not see.
- The catalog and the manifests describe vocabularies only. They are the
  same for every user and carry no user data.
- A server that authenticates with cookies is open to cross-site request
  forgery: another site can post a form to `/submit` with the cookies
  attached. Only `application/json` submits are accepted (11), so a
  browser sends a CORS preflight first. Such a server MUST NOT allow
  credentialed cross-origin requests from origins it does not trust.
- Uploads need the header `Halyard-Upload: 1` (11.1) for the same reason:
  a plain HTML form cannot send it, so a browser sends a preflight first.
- A server MUST authorize an upload before it reads the body (11.1), and
  MUST cap the upload ids that wait for a submit, per user and in total.
  Some risk remains: a user who may upload can still send files up to the
  limit until the caps stop them, and a server behind a proxy that buffers
  whole bodies reads the body before the server sees the request.
- Upload ids are unguessable, bound to the user and short-lived (11.1). A server
  MUST refuse an id of another user, MUST apply its own limits on file
  size and type, and MUST NOT trust the file name or media type the client
  sends. It deletes files whose ids expired unused.
- A server that offers files for download, such as uploaded attachments,
  serves them under its base URL with `Content-Disposition: attachment`,
  `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`.
  So a file cannot run as a page of the server's origin. A client fetches
  a download with the user's credentials and saves it. It never opens one
  as a navigation.
- A bulk submit (6.8) is checked for each subject. A server MUST authorize
  each one, and gives a missing and a hidden block the same
  `unknown_action`, so the problems do not reveal which ids exist. A bulk
  drop MUST give a missing or hidden target the same `unknown_action`. The
  limit of 500 subjects bounds the work of one submit. A class's `select`
  key is a hint for the client: a server MUST NOT rely on it to keep
  blocks apart, and puts no data in it that the page does not show. The
  counts of a partial action show only what each block's class already
  shows.
- A relation input's source page is built for the user like any page. On
  the submit, the server checks the id again: a missing, hidden or
  forbidden target gets the same `invalid` problem, so the input does not
  reveal which ids exist.
- A client applies an outcome's `choice` only to the relation input whose
  create the user opened, after the create screen closed (6.5.2), so a page
  cannot set a value in another form. The server checks the id as for a
  pick. A suggestion's `insert` is text the user can edit, and the display
  rules of 6.5.2 apply to it like to any Markdown.
- **Provider obligations.** A library that serves this binding knows the
  page and the submit, but not who may see or change a record. These
  checks are therefore the duty of the application code that builds pages
  and handles submits:
  - authorize each subject of a bulk submit, and authorize all of them
    before it stores any, unless it reports the skipped ones as warnings
    (6.8);
  - check a relation value again on the submit, with the same problem for
    a missing, hidden and forbidden target (6.5.2);
  - check an upload id on the submit, with the same problem for an
    unknown, expired and foreign id (11.1);
  - authorize an upload before the body is read (11.1).
  A library SHOULD offer the hooks and helpers for these checks, and its
  tests SHOULD include a reference application that does them.
- A region `path` follows the path rules of 10.1, like `to`. Navigation
  from a region page can only push onto or replace the screen stack with a
  path on the same server, and a region page submit sends no stack (10.2).
- Only the user's activation of an `open` action fills a region. An
  outcome cannot name a region (10.2.3).
- Every region page holds a stream unless it is static. A client closes the
  streams of region pages it does not show (10.2.4), and a screen has at
  most 32 regions, so a page cannot make the client hold many connections.
  Servers SHOULD serve Halyard over HTTP/2 (section 11).
- Prefetch (10.3) is off unless the server allows it, and the marker is no
  access control: authorization applies to every page request. A held page
  may be up to 30 seconds old when opened, so content may be seen after
  access was withdrawn, until the fetch on open answers. When that fetch
  fails other than with 401, 403, 404 or 410, the page may stay on screen,
  marked as not up to date, with no time limit. It is kept in memory only and
  dropped on a change of credentials. Access records may show views that
  never happened; the marker tells them apart. A prefetch tells the server
  what the user pointed at, and at level `visible` where the user stopped
  scrolling. A server that extends sessions on prefetches, or
  a client that omits the marker, lets hover keep an idle session alive. The
  core requires no rate limit, so the load of a hostile client remains.
- Markdown in a `longtext` value is text. A client renders it without raw
  HTML.
- A `match` (4.5) is built only from data the user may read on that page,
  never from editable text, and never names two things. Clients never send
  it back; submits name ids (7).
- Motion from a pair never shows content the user could not see without
  it, and never changes what input acts on (4.5).
- Layout markup (4.6) and layout props never change reading or focus
  order: both follow block order (WCAG 1.3.2, 2.4.3). No layout feature
  hides content; a server hides content by sending a different page.
- Layout markup carries no actions, so a control or drop zone always has
  an accessible name.
- Layout props are bounded counts and weights, never strings passed to a
  style engine. A client clamps them before it sizes anything, so a
  huge value cannot exhaust memory or layout time.
- A client picks a size class, such as `compact` or `wide`, from the
  width it draws each layout area at. It never sends the class to the server, so the
  server cannot vary pages by it, and 400% zoom reflows correctly.

## 16. Vocabularies and manifests

A vocabulary is described by one manifest: a JSON document that lists its
structs, block types, markup kinds, link kinds and lenses, and the props of
each. `manifest.md` defines the format, how a reader decodes props against
it, and which manifest changes break readers.

A manifest gives each prop a type and a role. A **core** prop is required
and has no default. An **optional** prop has a default. A reader is
tolerant (section 19): a missing or bad optional prop reads as its default.

Each type name includes its vocabulary, and no two manifests a server
uses have the same vocabulary, so type names are unique across them.
Within a manifest a name is unique across kinds: `halyard-ui.card@1`
cannot be both a block type and a lens. A manifest lists the other
vocabularies it refers to in `requires` (`manifest.md` 2.7).

Vocabularies are equal. The baseline is only the one every client renders
(section 17); it has no shorter names. Optional vocabularies, such as
`halyard-ui` and its extras, ship as separate packages, and a client
registers the ones it renders.

## 17. Baseline vocabulary

The core defines one vocabulary, `halyard`. Every client MUST render it.
A server can therefore always fall back to it. Its manifest is
`manifests/halyard.json`, built from the source tree `manifests/halyard/`
(`manifest.md` section 7).

| Name | Kind | Props |
|---|---|---|
| `halyard.entry@1` | block | `text`: string, optional, default `""`. `fields`: list of `field`, optional, default `[]`. |
| `halyard.input@1` | block | The input props of 6.5, `name`: string, core. All others optional: `input`, `value`, `help`, `placeholder`, `source`, `format`, `pattern`, `min`, `max`, `step`: string, default `""` (`input` default `text`). `values`: list of string, default `[]`. `choices`: list of `choice`, default `[]`. `create`: list of `create`, default `[]`. `suggest`: list of `suggest`, default `[]`. `required`, `readonly`: boolean, default `false`. `minLength`, `maxLength`: integer, default `0`. |
| `halyard.section@1` | markup | none |
| `halyard.form@1` | markup | none |
| `halyard.related@1` | link | none |

The struct `field` has these members:

| Member | Type | Role | Meaning |
|---|---|---|---|
| `field` | string | optional, default `""` | The field's key for field actions. Empty: the field cannot be edited. |
| `label` | string | core | The field's name for display. |
| `value` | string | optional, default `""` | The value for display. |
| `kind` | enum `""`, `date`, `instant`, `number`, `money` | optional, default `""` | What `raw` holds. `""`: no raw value. |
| `raw` | string | optional, default `""` | The value in a fixed form, by `kind`. |
| `currency` | string | optional, default `""` | For `money`: the currency code, such as `EUR`. |

The struct `choice` has the members `value` and `label`, both strings.
The struct `create` has the members `label` and `to`, both strings, both core.
The struct `suggest` has the members `trigger` and `source`, both strings, both core.

Other vocabularies refer to the struct as `halyard.field`. Changes to it
follow `manifest.md` section 5.

**Typed values.** `kind`, `raw` and `currency` give a client the value
behind the display text, so that it can sort, filter, align or format it
for the user's locale. Each `kind` has one form for `raw`. A `raw` is at
most 64 characters.

| `kind` | Form of `raw` | Example |
|---|---|---|
| `date` | `YYYY-MM-DD`. | `2026-12-03` |
| `instant` | `YYYY-MM-DDTHH:MM:SS`, an optional `.` and 1 to 9 digits, then `Z`, `+HH:MM` or `-HH:MM`. | `2026-12-03T14:00:00Z` |
| `number` | `-?(0\|[1-9][0-9]*)(\.[0-9]+)?`, but not a negative zero such as `-0` or `-0.00`. | `-12.50` |
| `money` | As `number`, in the unit of `currency`. | `12.50` |

A date, alone or in an instant, is a real date in the Gregorian calendar,
years 0000 to 9999. `T` and `Z` are upper case. Hours run 00 to 23,
minutes and seconds 00 to 59: there is no leap second. An offset has hours
00 to 23 and minutes 00 to 59, and `-00:00` is not allowed. `currency` is
exactly three letters `A` to `Z`. It is not checked against the ISO 4217
list, and the number of decimals need not match the currency.

```json
{"field": "cost", "label": "Cost", "value": "€ 12.50", "kind": "money", "raw": "12.50", "currency": "EUR"}
```

- `value` stays the display text. A server MUST send a non-empty `value`
  when `kind` is not empty. The outline prints `value` only.
- A client MAY use `raw` to sort, filter or align, and MAY show its own
  formatting of `raw` instead of `value`.
- An unknown `kind` reads as `""` and is reported, as any enum (19).
- An empty `raw` means no raw value and is not reported. A `raw` with
  kind `""`, and a `currency` with a kind other than `money`, are ignored.
- A non-empty `raw` that does not match the form for its `kind`, or a
  `money` whose `currency` is not well formed, reads as no raw value. The
  client shows `value` and reports it (19).
- A client that sorts may parse numbers as it likes. It MUST NOT compare
  `money` values of different currencies.
- A client that formats an `instant` uses the user's time zone: the
  shell's `timeZone` (10), else the device's. One that
  formats a `date` MUST NOT shift it by a time zone.

**Facts.** The struct `fact` is one fact about a page (2.2). It is
`halyard.field` without the member `field`, with `value` core, plus two
members:

| Member | Type | Role | Meaning |
|---|---|---|---|
| `label` | string | core | The fact's name. |
| `value` | string | core | The value for display. Not blank (19). |
| `kind`, `raw`, `currency` | | | As in `field`, with the same rules for typed values. |
| `tone` | enum `tone` | optional, default `neutral` | The state the value is in, for emphasis. |
| `action` | string | optional, default `""` | The id of a page action (6.2, level `page`) the fact runs. `""`: none. |

The enum `tone` has the values `neutral`, `info`, `active`, `waiting`,
`success`, `warning` and `danger`. Other vocabularies use the same values
when they mean the same thing.

```json
{"label": "Status", "value": "In review", "tone": "waiting", "action": "status"}
```

**Budget.** A server MUST send at most 4 facts on a page, and at most 120
code points of `label` and `value` together, summed over all facts. The
server budget counts every entry as sent, malformed ones too: each entry
counts toward the 4, and each `label` and `value` that is a string
toward the 120. A library's page builder refuses to build a page over
this budget. A client shows such a page within its own cap (2.2) and
reports it. The client's report counts only the facts it keeps (19), so
it can miss a page that the server budget refuses.

The baseline has no lens. The outline (section 13) draws it.

## 18. Catalog and capabilities

### 18.1 Catalog

`GET {base}/catalog` answers the catalog: every type the server may send.

```json
{"types": [{"kind": "block", "name": "halyard.entry@1"}, {"kind": "markup", "name": "halyard.section@1"},
           {"kind": "link", "name": "halyard.related@1"}, {"kind": "block", "name": "halyard-ui.card@1"}]}
```

`kind` is `block`, `markup`, `link`, `lens`, `decoration`, `action` or
`region`. Types are
listed by manifest, the baseline first, then the others in code-point
order of their vocabulary name; within a manifest by kind in that order,
then by name. The catalog is informative. A client does not need it to build its
caps. It is the same for every user and carries no data.

### 18.2 Caps

A client says which types it renders with `caps`, in the query of every
`page`, `submit` and `stream` request. The value is a **list** or a
**token**. A value that contains `@` is a list; any other non-empty value
is a token.

#### 18.2.1 Lists

A list is the comma-separated names:

```text
caps=edit@1,halyard-ui.board@1,halyard-ui.card@1,nav@1
```

A server parses a list as follows:

- The value is at most 4096 bytes and holds at most 256 names.
- Every name is a type name (2.1) or a **core cap**: a bare `name@major`.
  There is no white space and no empty name.
- Duplicates are allowed.
- Type names the server does not know are ignored, and so are core caps it
  does not know, so the core can add caps later.
- The baseline types are always implied, whether listed or not.
- An absent or empty `caps` means the baseline only. The outline client
  sends no caps.

A value that breaks a rule gives 400 (section 11).

The core caps are a closed list: `edit@1` (a client that applies edit
frames, 9.1), `nav@1` (a client that follows navigation, 10.1), `many@1`
(6.8) and `upload@1` (11.1). They are not vocabulary types and are not in
the catalog. A future core cap is added to this list.

A client lists the vocabulary action kinds it runs (6.1.3) in its caps,
like any other type name.

#### 18.2.2 Tokens

A list grows with the types a client renders, and it travels in the same
request line as `path`. A client SHOULD send a token instead, once it has
one. A token is 1 to 64 characters of `A-Z a-z 0-9 - _ :`.

The **caps hash** of a list is a token the client computes itself: the
names, sorted by code point, without duplicates, joined by `,`, hashed
with SHA-256, cut to the first 16 bytes, and encoded as base64url without
padding, after `h:`. Every client of one build has the same hash.

1. The client sends its caps hash.
2. A server that does not know the token answers 409 with a Problem of
   code `caps-unknown` (section 11), before it acts on the request. A
   retried `submit` is therefore safe.
3. The client sends `POST {base}/caps` with `{"caps": [names]}`. The
   server answers `{"caps": token}`.
4. The client retries the request with that token and uses it from then
   on. It MAY store it, keyed by server and build.

The body of `POST {base}/caps` is at most 64 KiB and holds at most 1024
names, parsed like a list. A body whose media type is not
`application/json` gives 415; any other body that breaks a rule gives 400.
A server keeps only the names its catalog or the core defines. The
endpoint needs no sign-in, so a deployment SHOULD rate limit it like any
such endpoint; the libraries do not.

The token a server returns stands for a **subset** of the posted names.
It never stands for a type the client did not post: such caps would make
the server leave out the baseline content a client needs (section 18.3).
A token carries no authority and does not identify a user.

#### 18.2.3 Profiles and modes

A server keeps **pinned profiles**: lists it expects, such as those of its
own client builds, keyed by their caps hash. Pinned profiles are never
forgotten. The empty list, the baseline only, is always pinned.

When a server gets `POST {base}/caps`, it answers with:

- the caps hash of the posted list, when a pinned profile has that hash,
  or when it stores the list (below); or else
- the caps hash of the **largest pinned profile that is a subset** of the
  posted list. Ties go to the profile whose hash is first in code-point
  order.

A server stores a list only under the hash it computes itself. The
operator picks a mode; the protocol is the same in each, so a client
cannot tell which one is in use:

| Mode | Stores | An unknown list gets |
|---|---|---|
| Open (default) | Pinned profiles and a size-bounded LRU of other lists | Its own hash |
| Mixed | Pinned profiles and a small LRU; when it is full, nothing more | Its own hash, or a subset profile when the LRU is full |
| Closed | Pinned profiles only | A subset profile |

A client whose list was forgotten gets `caps-unknown` and posts again.
Nothing fails.

### 18.3 Server rules

- A page MUST contain only types that are in the caps or in the baseline:
  block types, markup kinds, link kinds, the lens, decorations and action
  kinds. A server leaves out an action of a vocabulary kind that is not in
  the caps. There is no fallback, as for decorations.
- What the user must be able to do MUST NOT depend on a vocabulary kind,
  or on a gated core kind, alone. When a step needs a client-local effect,
  such as a permission, the page also says in baseline types what the
  user must do and how to do it elsewhere.
- When the server has several major versions of a type, it sends the
  highest one in the caps. A server MAY build a page in newer types and
  derive the types it sends from the manifests' `fallback` entries
  (`manifest.md` section 6). The type a fallback route reaches conforms.
- Every lens draws the baseline types too. A server MAY mix baseline types
  into a page with any lens.
- A server that falls back to the baseline for a type MUST carry anything
  the user must see into the baseline type, for example as `halyard.entry@1`
  fields or text.
- The server parses caps once per stream and uses them for every frame of
  that stream.
- A server applies the type fallback first. It then leaves out or removes
  what the caps do not allow: navigation members without `nav@1` (10.1),
  region entries whose type is not in the caps (10.2), `many` without `many@1` (6.8) and actions
  with a `file` input without `upload@1` (6.5.2). This second pass is the
  caps fallback. It does the same to the frame of an outcome.

### 18.4 Client rules

- A client sends the names of the types it renders, including any lens and
  any decoration, and the action kinds it runs. It builds them from the
  vocabularies it registered, never by hand, and lists caps for a
  vocabulary only when it also has every vocabulary in its `requires`.
- A block type, markup kind or link kind the client does not render is
  drawn as an unsupported placeholder that shows its type, and its label
  when it has one (section 3). The client
  reports it, for example in a console or log. With caps in use, this
  points to a server bug.
- A lens the client does not render gives the outline.
- A type of a vocabulary the client never registered is an unknown type
  like any other. A client never breaks on content it does not understand;
  the page gets poorer, and stays valid.
- A client answers `caps-unknown` as 18.2.2 says.

## 19. Tolerant reading

A client decodes the props of each type, including those of an action of a
vocabulary kind, against the type's manifest (`manifest.md`, section 4):

- Props the manifest does not declare are ignored.
- An optional prop that is missing reads as its default. One that has the
  wrong JSON type, or an enum value the manifest does not list, reads as
  its default and is reported.
- A list element with the wrong type is dropped and reported.
- A core prop that is missing or has the wrong type makes the props fail to
  decode. The client draws the item as unsupported and reports it. An
  action whose props fail to decode is not offered.

Page facts (2.2) are read the same way, each entry against the struct
`fact` (17), with these cases:

- An entry that does not decode, such as one without `label`, is dropped
  and reported. So is an entry whose `value` is blank: empty, or only
  characters with the Unicode property White_Space once cleaned as 2.2
  says. A bidi control alone, such as U+200F, is blank. The report has
  the path of `value` and the code `value`. A `label` may be empty.
- An unknown `tone` reads as `neutral` and is reported.
- `kind`, `raw` and `currency` follow the rules for typed values (17).
- An `action` that names no action of scope level `page` on the page
  reads as `""` and is reported.
- A `facts` value that is not a list reads as absent.
- More than 8 entries, and a label or value longer than 256 code points,
  are cut and reported (2.2).
- More than 4 kept facts, or kept facts with more than 120 code points
  of label and value before cleaning and cutting, are over the budget
  (17). Entries the client drops do not count. The facts are shown and
  reported.

Reports are for developers. A client does not show them to the user.

## 20. Decorations

A decoration is a presentation effect on a block, a markup entry or a
page, such as a card surface with a background, a border and an inset, or
an image beside a page's title. Decorations compose: an
item may carry several.

**A client may always ignore a decoration.** That is what makes decorations
a separate axis from types. Anything the user must see MUST NOT depend on a
decoration. A decoration never changes the tree, the actions, the labels or
the props of its item.

### 20.1 Wire format

Blocks, markup and pages carry an optional `decor`: a list of
decorations, outermost first.

```json
{"id": "blocked", "kind": "halyard-ui.lane@1", "label": "Blocked",
 "decor": [{"name": "halyard-ui.surface@1", "props": {"variant": "well", "tone": "danger"}}]}
```

| Field | Required | Meaning |
|---|---|---|
| `name` | yes | A type name (2.1) of a decoration. |
| `props` | no | Data for the decoration, as its manifest declares. |

Links have no `decor`. Decorations do not nest.

A vocabulary declares its decorations in its manifest (`manifest.md` 2.2).
Each decoration says which items it applies to: blocks, markup, pages,
or specific types. A decoration applies to a page only when it says so. The baseline has no decorations.

### 20.2 Negotiation

Decorations are types. They are listed in the catalog with kind
`decoration` (18.1), and a client lists the decorations it renders in its
caps (18.2). A server:

- MUST send only decorations that are in the caps;
- MUST send a decoration only on an item it applies to;
- SHOULD leave out a decoration rather than fall back: a decoration has no
  fallback.

A patch frame MAY change the `decor` of a block or markup entry. It is not
structure (section 9). A change to the page's `decor` needs a `page` frame
(section 9).

### 20.3 Client rules

A client draws, for each item, the decorations in `decor` in order. It
leaves out, without a placeholder:

- a decoration it does not render, or that is not in its caps;
- a name that is not a decoration of its manifests, or not a type name;
- a decoration that does not apply to the item;
- a decoration whose props fail to decode (`manifest.md` 4.1).

An optional prop that is missing or bad reads as its default, as for any
type. A client MAY report a dropped decoration to developers.

### 20.4 Scope

A decoration covers what the lens draws for its item:

- On a block: the block's box.
- On container markup, such as a lane, a group or a section: the whole
  region the lens draws for the markup, its heading included. On a board,
  a decorated lane is the entire column.
- On range markup that has no region of its own: the drawn extent of its
  range.
- On a page: the page's title where it heads the screen, such as the
  header of a screen or task or the navigation bar of a phone. A client
  does not draw them where the title only labels the page, such as a back
  button, a history list, a window title or the head of a region. On the
  menu page (10.6), they go at the head of the menu, beside the name of
  the app the client draws there or what the lens draws in its place,
  and on a phone in the bar of the Menu tab. A client that draws no
  such heading leaves the page's decorations out. A page decoration
  never replaces or hides the title text, and a client never draws its
  own controls or indicators inside it.

Every lens MUST either apply decorations to the markup it draws or ignore
them. Decorations are listed outermost first: the first wraps the others.

### 20.5 Colours inside a control

A decoration on an input block whose `input` is `choice` MAY give a
colour to the chosen value. Its vocabulary says so in the decoration's
documentation. A client that draws it shows the chosen value of the core
control in that colour, such as a tag in the colour. Nothing else changes:

- the label of the chosen choice is drawn as text, in full;
- the control, its list, its keys, keeping (6.5.4), `required`,
  `readonly`, problems and the accessible name stay those of the core
  control;
- a client that does not draw the decoration draws the control as without
  it;
- a colour for a value the choices do not have is ignored;
- the colour follows the value the user chose, before any keep;
- when several such decorations are on one input, the first in `decor`
  that the client draws counts.

Such a decoration has no box: 20.4 does not apply to it. Colour is never
the only signal, and a client drops it where the user's settings ask for
it, such as forced colours or `NO_COLOR`. The colour scheme is the
vocabulary's, and the client maps it to its own colours.

### 20.6 Labels that are clear from context

A decoration on markup MAY say that the markup's label is clear from its
content and its surroundings. Its vocabulary says so in the decoration's
documentation, and says which kinds it applies to. A client that draws it
leaves out the visible label. This does not hide content (4.6): the
`label` member does not change, and

- the label stays available to assistive technology, with the role and
  the name it has when it is drawn;
- the actions, problems and other parts of the heading are drawn as
  before;
- the client draws the label where it is also a control, such as one that
  opens and closes the part, and where a control or an input has left out
  its own label because it equals this one (6.5);
- a client that does not draw the decoration, or that has no separate text
  for assistive technology, such as a terminal, draws the label.

A server MUST NOT send it on markup whose label states something the page
shows nowhere else.
