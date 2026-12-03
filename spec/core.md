# Halyard core specification

Version: 1.0-draft. Status: draft.

Halyard is a protocol for server-driven user interfaces. A server sends
**pages**. A generic client draws them, lets the user act on them, and keeps
them fresh. The client knows nothing about the server's domain.

This document defines the core: the page structure, actions, submits,
frames, the shell, the HTTP binding and the rules for evolution. It defines
no block types, lenses or facets. Those come from a **vocabulary**, such as
`halyard-components`. The core defines how any client renders any page
without a vocabulary: the **outline**.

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
- **Vocabulary**: a named, versioned set of lenses, block types, facets and
  markup kinds, with rules for drawing them.
- **Lens**: how a vocabulary draws a whole page, such as a board.
- **Outline**: the rendering every client can produce from the core alone.
- **Frame**: a message that brings a page up to date.
- **Position**: an opaque string that identifies a page state.

## 2. Page

```json
{
  "halyard": "1.0",
  "path": "/board/tickets",
  "title": "Ticket board",
  "subject": "TKT-1",
  "position": "p42",
  "uses": [{"name": "halyard-components", "version": "1.0"}],
  "lens": "board",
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
| `path` | yes | The page's address on its server. Opaque to the client except for the HTTP binding. |
| `title` | yes | Page title. |
| `subject` | no | Id of the thing the page is about, for pages about one item. |
| `position` | yes | Opaque. Changes when the page changes. Clients compare for equality only. |
| `uses` | no | Vocabularies the page draws on. |
| `lens` | no | A lens from one of `uses`. Absent or unknown: the client renders the outline. |
| `facets` | no | Vocabulary data for the lens, such as table columns. The core does not interpret it. |
| `blocks` | yes | Blocks in document order. |
| `markup` | no | Stand-off markup. |
| `links` | no | Links between blocks. |
| `actions` | no | Actions on this page. |
| `classes` | no | Class id to class. |
| `warnings` | no | Problems the user should see (section 8). |

An absent optional list or map means the same as an empty one, everywhere in
this specification.

## 3. Block

```json
{
  "id": "TKT-1",
  "type": "card",
  "props": {
    "title": "Fix login",
    "text": "Longer description",
    "fields": [{"field": "priority", "label": "Priority", "value": "high"}]
  },
  "facets": {"category": {"axis": "status", "value": "ready"}},
  "class": "c1",
  "v": {"priority": "7f3a", "status": "19bc"}
}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's blocks and markup. |
| `type` | yes | A block type from a vocabulary. The core does not interpret it. |
| `props` | no | Display properties. |
| `facets` | no | Vocabulary data, such as a time span. The core does not interpret it. |
| `class` | no | A key of `Page.classes`. |
| `v` | no | Version token per field, for preconditions (section 7). |

The core reads three props, so it can render any block:

- `props.title`: string. The block's name.
- `props.text`: string. Plain text.
- `props.fields`: list of `{field, label, value}`. `field` is the field's key
  for field actions; `label` and `value` are strings for display. `field`
  MAY be absent for a field that cannot be edited.

A vocabulary MAY define more props. It MUST NOT change the meaning of these
three.

## 4. Markup

```json
{"id": "lane:ready", "kind": "lane", "parent": "group:high", "axis": "column",
 "start": "TKT-1", "end": "TKT-9",
 "props": {"title": "Ready", "count": 12}}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's blocks and markup. |
| `kind` | yes | A markup kind from a vocabulary. |
| `parent` | no | The enclosing markup's id. Absent: the page root. |
| `start`, `end` | no | First and last block covered, inclusive, in block order. Both or neither. |
| `at` | no | For empty markup only: the block id it sits before. |
| `axis` | no | `row` or `column`: the direction a vocabulary lays the children out. |
| `props` | no | Display properties. The core reads `props.title`. |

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

## 5. Link

```json
{"id": "d1", "kind": "depends", "from": "TKT-1", "to": "TKT-2", "props": {"title": "blocks"}}
```

`from` and `to` are block ids on the page. `kind` comes from a vocabulary.
A link whose end is not on the page is ignored.

## 6. Actions and classes

### 6.1 Action

```json
{
  "id": "move",
  "label": "Move",
  "help": "Move to another column",
  "weight": "main",
  "scope": {"level": "gesture", "gesture": "drop", "target": {"kind": "lane"}},
  "key": "m",
  "form": [{"name": "note", "label": "Note", "type": "text", "required": false}],
  "touches": ["status"],
  "optimistic": "move",
  "to": "/item/{id}"
}
```

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique among the page's actions. |
| `label` | yes | Short text. |
| `help` | no | Longer text. |
| `weight` | no | `main`, `other` (default) or `decline`. A hint for emphasis. |
| `scope` | yes | Where the action applies (6.2). |
| `key` | no | A keyboard hint. |
| `form` | no | Inputs to ask before submitting (6.5). |
| `touches` | no | Fields of the subject block this action changes. Drives preconditions. |
| `optimistic` | no | `move`, `set` or absent (6.7). |
| `to` | no | A path to open. With no `submit`, the action is navigation only. |
| `submit` | no | `true` when the action is sent to the server. Default `false`. |
| `facets` | no | Vocabulary data, such as how a drag maps to form values. The core does not interpret it. |

An action with `submit: true` is sent as a submit (section 7). An action
with `to` and no `submit` opens `to`. An action with both opens the `to` of
the outcome, if any, after a stored submit.

### 6.2 Scope

```json
{"level": "block", "target": {"type": "card"}, "field": "priority", "gesture": "drop"}
```

`level` is one of:

| Level | Applies to | Subject | `target` matches |
|---|---|---|---|
| `page` | the page | `Page.subject`, if any | not used |
| `markup` | each matching markup entry | the markup | markup |
| `block` | each matching block | the block | blocks |
| `field` | field `field` of each matching block | the block | blocks |
| `gesture` | a gesture on a block | the dragged block | see 6.4 |

`target` is either a string (one id) or a **selector**: an object whose
members all must match. Absent `target` matches everything at that level.

| Selector member | Matches |
|---|---|
| `kind` | markup kind |
| `type` | block type |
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

Capabilities **fail closed**:

- A block-level action with `submit: true` applies to a block only when the
  block's class lists the action id in `actions`.
- A `drag` gesture action applies to a block only when the block's class
  lists the action id in `actions`.
- A field action applies only when the class lists the field in `edit`.
- A drop applies only when the class's `drop` lists the target markup id or
  `*`.
- A block without a class has none of these.

Navigation actions (no `submit`) need no class. Page and markup actions need
no class. The server re-checks every submit (section 7); classes are hints
that keep the client from offering what will be refused.

### 6.4 Gestures

The core defines two gestures:

- `drop`: drag a block onto a markup entry. `target` matches the markup
  entries that are drop zones.
- `drag`: drag a block along an axis a vocabulary defines, such as moving a
  bar in time. `target` matches the blocks. The vocabulary defines which
  `form` values the gesture fills.

Every gesture action MUST have a non-gesture twin: the client MUST offer it
as a block action as well. For `drop`, the twin asks for the target in a
choice of the allowed drop zones (their `props.title`). For `drag`, the twin
shows the action's `form`. A keyboard or terminal client therefore loses no
capability.

### 6.5 Form

```json
{"name": "due", "label": "Due date", "type": "text", "required": true,
 "value": "2026-12-01", "choices": [{"value": "a", "label": "A"}]}
```

`type` is `text`, `longtext`, `choice`, `multichoice`, `date`, `number` or
`boolean`. A client that does not know a type uses `text`. `value` is the
initial value. The client sends the values as `values` in the submit.

### 6.6 Placeholders

`to` MAY contain placeholders:

| Placeholder | Value |
|---|---|
| `{id}` | the subject block or markup id |
| `{subject}` | `Page.subject` |
| `{target}` | the drop target markup id |
| `{props.<name>}` | a string prop of the subject |

Values are percent-encoded: every byte of the UTF-8 value except the
unreserved characters `A-Z a-z 0-9 - . _ ~` becomes `%XX` with upper-case
hex digits. A value that is exactly `.` or `..` has no value, so a
placeholder never forms a dot segment. When a placeholder has no
value, the client MUST NOT offer the action. Unknown placeholders count as
having no value.

### 6.7 Optimistic changes

A client MAY show a submit's effect before the server answers, then keep it
or roll it back on the outcome (section 7.3).

- `move`: on a drop, remove the block from the tree, append it as the last
  child of the target markup, and flatten (4.4).
- `set`: on a field action, set the `value` of the action's field in the
  subject's `props.fields` to the submitted `values.value`. On any other
  action, set the `value` of every `props.fields` entry whose `field` is a
  key of `values`. A value that is not a string becomes its JSON text
  (`true`, `3`). Fields the block does not have are ignored.

A vocabulary MAY define more kinds, such as a kind that changes a facet. A
client that does not know a kind, or does not support optimism, waits for
the outcome.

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
| `subject` | no | Block or markup id, when the scope has one. |
| `target` | no | Drop target markup id. |
| `field` | no | For field actions. |
| `values` | no | Form values. |
| `preconditions` | no | For each field in the action's `touches`, the subject block's `v` token. |

### 7.1 Server rules

The server:

1. MUST re-check authority and capability. Classes are never trusted.
2. MUST resolve the action by id against the page as it now is for this
   user. An unknown action is refused with `unknown_action`.
3. MUST compare each precondition with the field's current token and refuse
   with `stale` on a mismatch. Fields not named are not checked.
4. MUST NOT refuse because `position` moved. Concurrency is per field.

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
| `focus` | A block or markup id to select after applying `frame`, such as a created block. |

### 7.3 Client rules

The client keeps the **confirmed page** and a list of **pending changes**:
the submits it has sent that have no outcome yet, in the order sent. It
shows the confirmed page with each pending change applied in order (6.7).
A pending change that no longer applies, because its block or target is
gone, is skipped for display.

- Stream frames apply to the confirmed page.
- When an outcome arrives, the client removes that submit from the pending
  list and applies the outcome's `frame` to the confirmed page.
- On `refused` it also shows the problems.
- When a `stored` outcome has no `frame`, the client fetches the page again.
- After applying the frame, or after the fetch when there is no frame, the
  client selects the outcome's `focus`, if it is on the page.

## 8. Problems

```json
{"code": "stale", "path": "/fields/status", "subject": "TKT-1", "detail": "Changed by someone else."}
```

`code` is a short machine word. `path` is a JSON pointer into the subject,
such as `/fields/<field>`. `detail` is text for people. A client shows a
problem next to the field `path` names when it can, else with the subject,
else on the page.

Core codes: `stale`, `forbidden`, `invalid`, `not_found`, `unknown_action`,
`conflict`, `unavailable`. Servers MAY pass other codes through. A client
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
  `start`, `end` or `at`. A server sends `page` for those.
- `reload`: the client fetches the page again.
- `gone`: a Problem. The page is no longer available to this user, for
  example `not_found` or `forbidden`. The client shows the problem and MUST
  NOT reconnect the stream. The server closes the stream after it.

A patch frame carries `base`: the position of the page it was computed
from. A client whose page has another position MUST reload instead of
applying the patch. A client that receives a patch naming an id it does not
have, or a patch that would change structure, MUST reload.

Two values are equal when their JSON values are equal, with an absent
member equal to an empty list or map. A server computes a frame from the old
and new page with the **diff rule**:
`patch` when block order, markup order and every markup's structural members
are unchanged; else `page`.

## 10. Shell

```json
{"halyard": "1.0", "title": "Tickets", "home": "/board/tickets",
 "nav": [{"label": "Board", "path": "/board/tickets", "group": "Delivery"}]}
```

The shell is what a client loads first. `nav` entries are in display order;
`group` is a heading.

## 11. HTTP binding

A Halyard server has a base URL. All bodies are `application/json` UTF-8.

| Request | Answer |
|---|---|
| `GET {base}/shell` | Shell |
| `GET {base}/page?path=<path>` | Page, or 404 with a Problem |
| `POST {base}/submit` with a Submit | 200 with an Outcome, also when refused |
| `GET {base}/stream?path=<path>&position=<p>` | `text/event-stream` |

The stream sends `event: frame` with a Frame as `data`. When `position` in
the query is not the current one, the first frame is a `page` frame. On
reconnect the client sends the position it holds. A 403, 404 or 410
answer to the stream request means the same as a `gone` frame: the client
does not reconnect.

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

Authentication is out of scope. A server SHOULD take a bearer token in
`Authorization` and use it for every read and write it makes for the user.

## 12. Validation

A client or library MUST report these errors for an invalid page:

| Code | When |
|---|---|
| `duplicate_id` | An id is used twice among blocks and markup, or among actions. |
| `unknown_block` | `start`, `end`, `at`, or a link names no block. Links are exempt: they are ignored. |
| `unknown_parent` | `parent` names no markup. |
| `parent_cycle` | Following `parent` loops. |
| `half_range` | Only one of `start` and `end`. |
| `reversed_range` | `end` comes before `start`. |
| `outside_parent` | A range or `at` lies outside the parent's range. |
| `overlap` | Two siblings overlap. |
| `at_on_range` | `at` on markup that has a range. |

## 13. Outline

The outline is the rendering every client can produce. Its canonical text
form makes it testable. Libraries MUST produce it byte for byte.

Walk the tree depth first. Indent two spaces per depth level (root children
at depth 0). For each node:

- markup: `# ` + `props.title` (or the id when there is no title)
- block: `- ` + `props.title` (or the id), then each field with a `value` as
  `  label: value` one level deeper, then `props.text` one level deeper as
  `  > text` when present.

After the tree, for each link in order whose ends are both on the page:
`link <kind>: <from title> -> <to title>`. Then, for each warning:
`warning <code>: <detail>`. Lines end with `\n`.

## 14. Evolution

- Within a major version, changes are additive. A field keeps its meaning;
  a new meaning is a new field.
- A client MUST ignore unknown members of any object.
- An unknown enum value degrades: an unknown scope level, gesture or form
  type is skipped (form type: treated as `text`); an unknown lens renders the
  outline; an unknown block type or markup kind renders as in the outline.
- A client that receives a page with a higher **major** version renders the
  outline and says that the page is newer than it understands.
- Vocabularies extend pages only through `facets` (page, block, action),
  block and markup `props` beyond the core three, and their own `type`,
  `kind`, `lens` and link `kind` values. Anything the user must see in the
  outline must also be in the core props.
- Vocabularies version separately from the core. A page's `uses` names the
  versions it needs.

## 15. Security considerations

- Classes, `touches` and `optimistic` are hints. The server decides every
  submit (7.1).
- The client never sends an operation, only an action id. A server never
  executes client-supplied operations.
- Pages are per user. A server or intermediary MUST NOT cache a page and serve
  it to another user.
- A server that computes counts or summaries (such as `props.count`) MUST
  compute them over what the user may see. A count over hidden items reveals
  that they exist.
- Placeholder values are percent-encoded, so ids cannot change a path's
  shape.
- `detail` and props are text. Clients MUST NOT interpret them as markup or
  code.
