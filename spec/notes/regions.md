# Regions: live pages beside the screen

Status: direction agreed in discussion; open points in section 7. Nothing
in the spec or the runtimes changes until this note is accepted. Target:
core 2.x. Halyard is pre-v1, so `side` is replaced without a
compatibility path.

## 1. Problem

Core 2.1 has one **side page** (`spec/core.md` 10.2, design
`spec/design/side-bulk-upload.md` 4.1). A page or the shell names it with
`side`. The client keeps it and its stream while the path stays the same.
Navigation from it replaces the whole stack. rela uses it as its sidebar
(`/_side`, or `/s/<space>/_side` inside a space). Every client draws it as
the leading column: web `HalyardApp.vue`, TUI `go/tui/layout.go`, Swift
`HalyardApp.swift`.

One fixed slot with fixed meaning cannot serve:

1. An inspector beside a list or record, such as properties or history.
2. A bottom pane: a log tail, comments, activity or presence.
3. Several panes at once, such as a sidebar and an inspector.
4. Panes with different lifetimes: a sidebar follows the space, an
   inspector follows the screen.
5. A page that wants no side page while the shell names one.
6. Small screens, where the client must know what a pane is for to choose
   a root list, a sheet or a button.

## 2. Principle

Core gives the mechanism. Vocabularies give the meaning. This is how
lenses work: core knows a page has a lens, and a vocabulary says what a
board is.

So core defines **regions**: a page or the shell names other live pages to
show beside the current screen. Core gives every region the same rules for
streams, safety and fallback. What a region is for, where it goes, how it
looks on a phone and what navigation from it does belong to its **region
type**, a vocabulary type like a lens.

### Why navigation can leave core

The design of `side` fixed navigation in core: from the side page it
resets the stack. It need not be fixed there. Core 10.1 says the stack is
a hint: a server MUST NOT use it for authority or validation, and a page
never depends on it. So whether a click in a region pushes a screen or
resets the stack cannot break a server. It is a client choice, and a
region type can make it.

## 3. Terms

- **Region**: a live page the client shows beside the current screen,
  named in `regions`.
- **Region type**: a vocabulary type, such as `sidebar@1`, that says what a
  region is for and how clients draw it.
- **Region path**: the path of the region's page.

## 4. Core rules (replace 10.2)

**Wire.** A page or the shell MAY carry `regions`, a list of region
entries in display order:

```json
"regions": [
  {"type": "sidebar@1", "path": "/s/x/_side"},
  {"type": "inspector@1", "path": "/t/42/_history", "props": {"label": "History"}}
]
```

| Member | Required | Meaning |
|---|---|---|
| `type` | yes | A region type name in canonical form. |
| `path` | yes | The region path. It follows the path rules of 10.1. |
| `props` | no | Decoded against the region type's manifest (19). |

At most 8 entries. A page that carries `regions` replaces the shell's
list. A page without `regions` uses the shell's. An empty list means no
regions on this screen.

**Negotiation.** Region types are listed in caps like any type (18.2). A
server sends only region types in the caps, after the type fallback
(`manifest.md` 6). An entry whose type is not renderable is removed. No
core cap is needed: a client that lists a region type handles regions.

**Fallback of content.** A server SHOULD keep what a region shows
reachable for a client that draws no region of that type: for a sidebar,
the shell `nav`; for an inspector, an action on the screen that opens the
region path.

**Lifetime.** A region is an ordinary page with its own stream. The client
keeps a region and its stream while consecutive screens name an entry with
the same type and path. Otherwise it fetches the new page and closes the
old stream. While the current screen's page loads, the client keeps the
regions it has.

**Failure.** When a region answers 403, 404 or 410, or its stream sends
`gone`, the client hides that region until its path changes. The screen
and the other regions stay. An invalid path drops the entry and is
reported to developers.

**Acting in a region.** A region is not a stack entry.

- A submit from a region sends no `stack`.
- An outcome's `frame` and `focus` apply to the region only.
- Navigation from a region, of an action or an outcome, either pushes
  `to` or replaces the stack with `{to}`. The region type says which. A
  client that has no rule resets. `dismiss` and `until` have no effect. A
  `to` that breaks the path rules of 10.1 is ignored.
- Before navigation from a region drops a form with unsaved edits, the
  client asks the user.

**Unknown types.** A client never draws a region type it does not render.
With caps in use, an unknown type points to a server bug: the client
ignores the entry and reports it.

## 5. Vocabulary

`manifest.md` gains a sixth map, `regions`, beside `blocks`, `markup`,
`links`, `lenses` and `decorations`. A region type has `doc` and `props`,
and MAY have `fallback` to another region type (for example `inspector@2`
to `inspector@1`). It has no baseline: a region with no route to a
renderable type is removed.

The `doc` of a region type says, for people and renderer authors:

- what the region is for and where it goes on a wide screen;
- what it becomes on a narrow screen or a phone;
- whether navigation from it pushes or resets;
- what a server should offer when the type is not in the caps.

A first shared set in `halyard-components`, to discuss:

| Type | For | Wide | Phone | Navigation |
|---|---|---|---|---|
| `sidebar@1` | App or space navigation with live counts | Leading column | Root list | Reset |
| `inspector@1` | Details of the current screen or record | Trailing column | Sheet behind a button named by `label` | Push |
| `drawer@1` | Logs, comments, activity | Bottom pane | Sheet behind a button named by `label` | Push |

Apps may define their own region types in their own vocabularies. Those
show only on clients that ship the vocabulary, as with lenses.

## 6. Consequences

**Streams.** Each region holds a stream, unless its page is static (204,
core 11). A window with a sidebar, an inspector and a drawer holds four.
Browsers on HTTP/1.1 allow six connections per origin across all tabs, so
two tabs exceed it. HTTP/2 carries about 100 streams on one connection.
Core 11 SHOULD say that servers serve Halyard over HTTP/2. A shared stream
for several paths is a separate, later topic.

**Security.** No new surface beyond `side`:

- Every region path follows 10.1 and comes from the server.
- Every region page is built and checked for the user; counts are over
  what the user may see (15).
- A submit from a region sends no stack.
- Navigation from a region only reaches paths that pass 10.1.

The design doc's threat rows T12 to T14 become region rows. A new row:
connection exhaustion on HTTP/1.1 (T20), mitigated by the stream cap of 8
regions, static pages and HTTP/2.

**Interop.** The same region may navigate differently on two clients.
This is acceptable because the stack is a hint.

**Core shrinks.** 10.2 loses its meaning-specific rules, `side@1` leaves
18.2, and conformance vectors test only the generic rules.

## 7. Open points

1. The limit of 8 regions per screen.
2. Whether a region entry needs an `id` so that two entries of the same
   type can be told apart across screens. The proposal uses type and path.
3. Whether `sidebar@1`, `inspector@1` and `drawer@1` are the right first
   types, and their names.
4. A region whose path an action sets, for an inspector that follows the
   selected row. Probably a region type rule plus an action intent. It
   waits for the action kinds work in PR halyard#8.

## 8. Changes once accepted

- Spec: `core.md` 10 (shell carries `regions`), 10.2 rewritten as above,
  11 (HTTP/2 advice), 18.2 (drop `side@1`), 18.3 (remove non-renderable
  region entries in the type fallback). `manifest.md`: the `regions` map
  and region fallback. Schema, vectors, scenarios. Design doc rows.
- Go: `Page.Side` and `Shell.Side` become `Regions []Region`.
  `SidePath` and `SideNavigate` become region helpers; the resolver and
  fallback handle region types. TUI: one page view per region; the
  sidebar renderer keeps today's left pane, and inspector and drawer panes
  follow.
- TypeScript: the same types; `SideTracker` becomes `RegionTracker`.
- Elixir: struct fields; `Halyard.Side` becomes `Halyard.Regions`;
  fallback.
- Swift: `Navigator.side` becomes a region list; region renderers.
- halyard-components: the region vocabulary and its web, TUI and Swift
  renderers. `HalyardApp.vue` lays out regions by renderer.
- rela (`internal/halyardui`, branch `jv/halyard-port`): `withSide`
  becomes `withRegions`; the shell names `sidebar@1` at `/_side`.
