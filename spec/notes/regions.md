# Regions: live pages beside the screen

Status: specified (2026-12-04) in `spec/core.md` 10.2. The design review
and the settled open points are in `spec/design/regions.md`.
A design review comes before the spec text. Target: core 2.x, after the
action kinds of PR halyard#8. Halyard is pre-v1, so
`side` is replaced without a compatibility path.

## 1. Problem

Core 2.1 has one **side page** (`spec/core.md` 10.2, design
`spec/design/side-bulk-upload.md` 4.1). A page or the shell names it with
`side`. The client keeps it and its stream while the path stays the same.
Navigation from it replaces the whole stack. rela uses it as its sidebar
(`/_side`, or `/s/<space>/_side` inside a space). Every client draws it as
the leading column: web `HalyardApp.vue`, TUI `go/client/tui/layout.go`, Swift
`HalyardApp.swift`.

rela's own web interface has more than a sidebar:

- **Detail panel** (`useDetailPanel`, the `#panel` slot of `RlAppShell`):
  a trailing panel beside a list that shows the selected row. An entity
  page also opens its own details there. It sits inline beside the list,
  or over the page for wide views and below 1080px. It clears on
  navigation.
- **Flyout** (`useFlyout`, `RlSlidePanelStack`): a sidebar row slides a
  list or pile out of the sidebar, over the page. A row in that list opens
  a second panel beside the first. It is not in the URL and closes on the
  next navigation.
- **Configure drawers** (`PropertyDrawer` and others): forms. Core 10.1
  already covers them as `intent: task`, which a client may show as a
  drawer. They are not part of this note.

One fixed slot with fixed meaning cannot serve:

1. A trailing panel beside a list or record.
2. A pane opened by a click, such as the detail panel or the flyout,
   rather than named by the page.
3. A second panel opened from the first, as in the flyout.
4. Several panes at once, such as a sidebar and a detail panel.
5. Panes with different lifetimes: a sidebar follows the space, a detail
   panel follows the screen.
6. A page that wants no side page while the shell names one.
7. Small screens, where the client must know what a pane is for to choose
   a root list, a sheet or a button.

## 2. Principle

Core gives the mechanism. Vocabularies give the meaning. This is how
lenses work: core knows a page has a lens, and a vocabulary says what a
board is.

So core defines **regions**: places beside the current screen where the
client shows live pages. Core gives every region the same rules for
streams, safety, opening and fallback. What a region is for, where it
goes, how it looks on a phone and what navigation from it does belong to
its **region type**, a vocabulary type like a lens.

### Why navigation can leave core

The design of `side` fixed navigation in core: from the side page it
resets the stack. It need not be fixed there. Core 10.1 says the stack is
a hint: a server MUST NOT use it for authority or validation, and a page
never depends on it. So whether a click in a region pushes a screen or
resets the stack cannot break a server. It is a client choice, and a
region type can make it.

## 3. Terms

- **Region**: a place beside the current screen where the client shows
  live pages, declared in `regions`.
- **Region type**: a vocabulary type, such as `sidebar@1`, that says what a
  region is for and how clients draw it.
- **Region stack**: the pages open in one region, oldest first. It is
  separate from the screen stack of 10.1.

## 4. Core rules (replace 10.2)

### 4.1 Declaring regions

A page or the shell MAY carry `regions`, a list of region entries in
display order:

```json
"regions": [
  {"id": "nav", "type": "sidebar@1", "path": "/s/x/_side"},
  {"id": "peek", "type": "flyout@1"},
  {"id": "detail", "type": "inspector@1", "props": {"label": "Details"}}
]
```

| Member | Required | Meaning |
|---|---|---|
| `id` | yes | Unique in the list. Matches `[a-z][a-z0-9-]*`. Actions name it (4.3). |
| `type` | yes | A region type name in canonical form. |
| `path` | no | The page the region opens with. It follows the path rules of 10.1. Absent: the region starts empty. |
| `props` | no | Decoded against the region type's manifest (19). |

At most 32 entries, the same bound as the screen stack a submit sends
(10.1). It guards against a runaway provider, not against normal use: how
many regions an app uses is between the app and its clients. A page that carries `regions` replaces the shell's
list. A page without `regions` uses the shell's. An empty list means no
regions on this screen.

### 4.2 Negotiation and fallback

Region types are listed in caps like any type (18.2). A server sends only
region types in the caps, after the type fallback (`manifest.md` 6). An
entry whose type is not renderable is removed. No core cap is needed: a
client that lists a region type handles regions.

A server SHOULD keep what a region shows reachable for a client that draws
no region of that type: for a sidebar, the shell `nav`; for a region that
actions open, the same actions open their page as a screen (4.3).

A client never draws a region type it does not render. With caps in use,
an unknown type points to a server bug: the client ignores the entry and
reports it.

### 4.3 Opening a page in a region

An action of kind `open` (6.1 of PR halyard#8) MAY carry `region`, the id
of a region:

```json
{"id": "show", "kind": "open", "label": "Show", "to": "/e/42/_detail", "region": "detail",
 "scope": {"level": "block"}}
```

- When the current screen has a region with that id, the client opens
  `to` in it and ignores `intent`.
  - From inside the same region, it pushes `to` onto the region stack.
  - From anywhere else, it replaces the region stack with `{to}`.
- When the current screen has no region with that id, the client ignores
  `region` and opens `to` by `intent` (10.1). So when the server removed
  a region for lack of caps, the action still works as a screen.
- A client keeps at least 2 pages in a region stack, and MAY keep more.
  When it keeps no more, a push drops the oldest. The region type says
  how many pages it shows.
- The client offers a way to close the top page of a region stack. When
  the last page closes, the region is empty again, or shows its declared
  `path`.
- An outcome cannot name a region. Opening in a region is the user's
  choice, made with the action's own control.

### 4.4 Lifetime

Every page in a region is an ordinary page with its own stream. A client
SHOULD close the stream of a page it does not show, and fetch the page again
when it shows it.

When the current screen changes:

- A region whose entry has the same id, type and path as before keeps its
  region stack and streams.
- Every other region starts again from its declared `path`, or empty.
  This clears what actions opened in it, as rela's flyout and detail
  panel do on navigation.
- While the new screen's page loads, the client keeps the regions it has.

### 4.5 Failure

When a page in a region answers 403, 404 or 410, or its stream sends
`gone`, the client removes it from the region stack. The screen and the
other regions stay. An invalid path drops the entry, or ignores the
`open`, and is reported to developers.

### 4.6 Acting in a region

A region is not part of the screen stack.

- A submit from a region sends no `stack`.
- An outcome's `frame` and `focus` apply to that region page only.
- Navigation from a region that does not target a region, of an action
  or an outcome, either pushes `to` onto the screen stack or replaces the
  screen stack with `{to}`. The region type says which. A client that has
  no rule resets. `dismiss` and `until` have no effect. A `to` that
  breaks the path rules of 10.1 is ignored.
- Before navigation drops a form with unsaved edits, the client asks the
  user.

## 5. Vocabulary

`manifest.md` gains a map `regions`, beside `blocks`, `markup`, `links`,
`lenses`, `decorations` and `actions`. A region type has `doc` and
`props`, and MAY have `fallback` to another region type (for example
`inspector@2` to `inspector@1`). It has no baseline: a region with no
route to a renderable type is removed.

The `doc` of a region type says, for people and renderer authors:

- what the region is for and where it goes on a wide screen;
- what it becomes on a narrow screen or a phone;
- how it draws its region stack;
- whether navigation from it pushes onto the screen stack or resets it.

The first shared set, in `halyard-components`:

| Type | For | Wide screen | Phone | Region stack | Navigation |
|---|---|---|---|---|---|
| `sidebar@1` | App or space navigation with live counts | Leading column | Root list | Top page only | Reset |
| `flyout@1` | A quick look opened from the sidebar | Slides out of the sidebar, over the page | Sheet | Side by side, two visible | Reset |
| `inspector@1` | Details of the selected row or the current record | Trailing column, inline or over the page | Sheet behind a button named by `label` | Top page with back | Push |

rela maps onto them as follows:

- The shell declares `nav` (sidebar at `/_side`), `peek` (flyout) and
  `detail` (inspector).
- Sidebar rows that open a flyout today are `open` actions with
  `region: "peek"`. A row in the flyout list is an `open` with
  `region: "peek"` too, so it pushes the entity beside the list: the
  double flyout.
- List rows are `open` actions with `region: "detail"`.
- An entity page declares `detail` with its own details path.

Apps may define their own region types in their own vocabularies. Those
show only on clients that ship the vocabulary, as with lenses.

## 6. Consequences

**Streams.** Each visible page in a region holds a stream, unless it is
static (204, core 11). A window with a sidebar, a double flyout and an
inspector holds five. Browsers on HTTP/1.1 allow six connections per
origin across all tabs, so two tabs exceed it. HTTP/2 carries about 100
streams on one connection. Core 11 SHOULD say that servers serve Halyard
over HTTP/2. Clients close streams of pages they do not show (4.4). A
shared stream for several paths is a separate, later topic.

**Security.** No new surface beyond `side`:

- Every region path, declared or opened, follows 10.1 and comes from the
  server.
- Every region page is built and checked for the user; counts are over
  what the user may see (15).
- A submit from a region sends no stack.
- Only the user's activation of an `open` action fills a region; an
  outcome cannot.
- A client should close the streams of region pages it does not show (4.4), so
  a deep region stack holds no extra streams.

The design doc's threat rows T12 to T14 become region rows. A new row:
connection exhaustion on HTTP/1.1 (T20), mitigated by the bound of 32
regions, closing hidden streams, static pages and HTTP/2.

**Interop.** The same region may draw or navigate differently on two
clients. This is acceptable because the stack is a hint.

**Core shrinks.** 10.2 loses its meaning-specific rules, `side@1` leaves
18.2, and conformance vectors test only the generic rules.

## 7. Fit with action kinds (PR halyard#8)

`region` is a member of the `open` kind, like `intent`. It needs no new
kind and no core cap: a client without the region ignores the member and
opens `to` as a screen. This note lands after PR halyard#8.

## 8. Open points

1. Whether a selected row should show as selected while its page is open
   in a region. rela shows this. It needs the client to know which action
   filled the region.
2. Names of the first types.

## 9. Changes once accepted

- Spec: `core.md` 6.1 (`region` on `open`), 10 (shell carries `regions`),
  10.2 rewritten as above, 11 (HTTP/2 advice), 18.2 (drop `side@1`), 18.3
  (remove non-renderable region entries in the type fallback).
  `manifest.md`: the `regions` map and region fallback. Schema, vectors,
  scenarios. Design doc rows.
- Go: `Page.Side` and `Shell.Side` become `Regions []Region`; `Action`
  gains `Region`. `SidePath` and `SideNavigate` become region helpers; the
  resolver and fallback handle region types. TUI: one page view per
  region and a region stack each.
- TypeScript: the same types; `SideTracker` becomes `RegionTracker`, with
  region stacks.
- Elixir: struct fields; `Halyard.Side` becomes `Halyard.Regions`;
  fallback.
- Swift: `Navigator.side` becomes regions with region stacks.
- halyard-components: the region vocabulary (`sidebar@1`, `flyout@1`,
  `inspector@1`) and its web, TUI and Swift renderers. `HalyardApp.vue`
  lays out regions by renderer.
- rela (`internal/halyardui`, branch `jv/halyard-port`): `withSide`
  becomes `withRegions`; the shell declares `nav`, `peek` and `detail`;
  sidebar and list rows become `open` actions with `region`.
