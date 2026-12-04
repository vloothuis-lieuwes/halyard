# Regions: more than one side page

Status: discussion. Nothing in the spec or the runtimes changes until we
agree on a direction. Target: core 2.x. Halyard is pre-v1, so `side` may be
replaced without a compatibility path.

## 1. Where we are

Core 2.1 has one **side page** (`spec/core.md` 10.2, design
`spec/design/side-bulk-upload.md` 4.1). A page or the shell names it with
`side`. The page's `side` wins over the shell's. The client keeps the side
page and its stream while the side path stays the same. Navigation from it
replaces the whole stack, like a shell `nav` entry. rela uses it as its
sidebar: `/_side`, or `/s/<space>/_side` inside a space.

All three clients draw it as the leading column:

- Web (`HalyardApp.vue`): the left sidebar, through `SideTracker`.
- TUI (`go/tui/layout.go`, `side.go`): the left pane, a quarter of the width,
  focused with tab.
- Swift (`HalyardApp.swift`): the sidebar column of a `NavigationSplitView`.
  On an iPhone it collapses to the root list that pushes screens.

So `side` today means one thing: **the navigation column**.

## 2. What one side page cannot serve

1. **An inspector or detail pane** on the trailing side. Example: a list on
   the left of the main area and the selected record's properties on the
   right, as in Finder, Xcode or Linear. Its content follows the screen or
   the selection, not the space.
2. **A bottom panel**: a log tail, comments, activity or presence ("Anna is
   editing"). It belongs to the current screen and is live.
3. **Several panes at once**: navigation and an inspector together. With
   one `side`, a page must choose.
4. **Panes with different lifetimes.** Navigation follows the space and
   should keep its stream across many screens. An inspector follows one
   screen and should change with it. One slot cannot hold both.
5. **A page that wants no side page** while the shell names one. Today an
   absent `side` falls back to the shell's. There is no way to say "none".
6. **Small screens.** An iPhone shows one pane at a time. The client needs
   to know what a pane is for, to choose between a root list, a sheet or a
   button. A bare second path does not say that.

A **header bar** (global search, account menu) is not in this list. It is
the same on every screen and holds no live data of its own. The shell and
the page toolbar already cover it.

## 3. Options

Terms: a **region** is a place beside the current screen where the client
shows a live page. A **role** says what a region is for, for example `nav`.

### (a) Keep one `side` (status quo)

- Wire: `"side": "/s/x/_side"` on a page or the shell.
- Caps: `side@1`.
- Streams: main plus one.
- Navigation: from the side page, replace the stack.
- Security: settled (threat model T12 to T14).
- Drawing: settled on all clients.
- Cost: none. It cannot serve cases 1 to 5.

### (b) Named regions with a small fixed set of roles in core

- Wire: `"regions": {"nav": "/s/x/_side", "inspector": "/t/42/_inspect"}`
  on a page or the shell. The path of a region is the page's entry for that
  role, or else the shell's. An empty string means "none on this screen".
  Unknown roles are ignored.
- Roles (core 2.x): `nav` (leading; follows the space; today's `side`),
  `inspector` (trailing; follows the screen), `panel` (bottom; follows the
  screen). New roles come only with a core minor version.
- Caps: one cap, `regions@1`. A client that lists it understands every
  core role. It chooses how to show each one: a column, a pane, a sheet or
  a toggle. This is the rule of 10.1: the server says what a thing is, the
  client chooses how it looks. Without the cap, the server removes
  `regions`. The client then uses the shell `nav`, and the server SHOULD
  keep the content of the other regions reachable, for example as an
  action that opens the inspector path as a drill.
- Streams: one per region. With main, `nav`, `inspector` and `panel` that
  is four open streams per window. A browser on HTTP/1.1 allows six
  connections per origin, shared by all tabs. Two tabs already exceed it.
  HTTP/2 allows about 100 streams on one connection. Mitigation: servers
  SHOULD serve Halyard over HTTP/2, and a static region page answers 204
  and holds no stream (11). A shared stream for several paths is a
  separate, later topic.
- Navigation per role:
  - `nav`: as `side` today. Replace the stack; no `stack` on submit.
  - `inspector` and `panel`: they belong to the current screen.
    Navigation from them pushes onto the stack, as from the screen itself.
    `dismiss` and `until` have no effect. Submits send no `stack`. A
    `frame` and `focus` apply to the region page only.
  - A region that answers 403, 404 or 410, or whose stream sends `gone`,
    is hidden until its path changes. The screen stays.
- Security: the same as `side` today. Every region path follows the path
  rules of 10.1. Each region page is an ordinary page, built and checked
  for the user. The server chooses every region path, so no new existence
  oracle appears. Counts on any region page are over what the user may see
  (15).
- Drawing:
  - Web: CSS grid areas (leading, main, trailing, bottom). On a narrow
    window, `nav` and `inspector` become drawers and `panel` a collapsible
    strip.
  - TUI: `nav` left as today. `inspector` right when the terminal is wide
    enough (about 120 columns), else behind a key that swaps it with the
    main pane. `panel` as the bottom rows above the status line. Tab
    cycles focus over the shown regions.
  - iOS: `nav` stays the split view sidebar. `inspector` uses SwiftUI's
    `.inspector`, which is a trailing column on a regular width and a sheet
    on a compact one. `panel` is a toolbar button that opens a sheet.
  - macOS: `nav` sidebar, `inspector` trailing column, `panel` a bottom
    split in the detail column.

### (c) Region roles as vocabulary types

Roles would be types in the catalog, such as `inspector@1`, with
manifests and fallbacks.

- Pro: new roles without a core change.
- Con: the parts that matter are core rules, not props: which stack
  navigation affects, what a submit sends, when a stream is kept. A
  manifest cannot carry these. Layout of the app is the client shell's
  job, not a renderer's. Every client would still need code per role.
- Verdict: rejected. Option (b) ignores unknown roles, so core can add
  roles later at little cost.

### (d) Layout pages

A page whose lens arranges child pages, for example a `split` lens with
blocks that embed other live paths.

- Pro: the most flexible; the server composes any layout.
- Con: it mixes app chrome with page content. Navigation persists across
  screens only if the client diffs layouts to keep streams. Navigation from
  an embedded page has no clear stack. Phones cannot show it, and each
  layout page needs its own fallback. It is close to iframes.
- Verdict: rejected for chrome. An `embed` block for dashboards of live
  widgets may be worth its own note later.

## 4. Recommendation

Option (b), named regions with the core roles `nav`, `inspector` and
`panel`, and one cap `regions@1`. It replaces `side` (pre-v1, no
compatibility). It covers cases 1 to 6, keeps the core small, and leaves
layout to the client.

A second step, only when rela or another app needs it: a selection-driven
inspector. An action with intent `inspect` opens its `to` in the inspector
region instead of pushing a screen, until the screen changes. Without
`regions@1` the caps fallback turns `inspect` into `drill`. This touches
the action kinds work in open PR halyard#8, so it waits for that.

### What changes

- Spec: 10.2 becomes "Regions". 18.2 reserves `regions@1` in place of
  `side@1`. 18.3 caps fallback removes `regions`. JSON schema, vectors and
  scenarios follow. The design doc gets a region section and threat rows
  for stream count (T20: connection exhaustion on HTTP/1.1).
- Go: `Page.Side` and `Shell.Side` become `Regions map[string]string`.
  `SidePath` and `SideNavigate` become `RegionPath(page, shell, role)` and
  `RegionNavigate(role, ...)`. Caps fallback. TUI: `side *pageView`
  becomes one page view per role; layout gains a right and a bottom pane.
- TypeScript: the same fields; `SideTracker` becomes `RegionTracker`, one
  per role. Web `HalyardApp.vue`: grid areas and one `LivePage` per role.
- Elixir: struct fields, `Halyard.Side` becomes `Halyard.Regions`, caps
  fallback.
- Swift: `Navigator.side` becomes a region map; `SidePane` serves every
  role; `.inspector` and a panel sheet.
- rela (`internal/halyardui`, branch `jv/halyard-port`): `withSide`
  becomes `withRegions`, and the shell sets `{"nav": "/_side"}`. This is a
  rename. An inspector for entity pages (relations, history) is optional
  and can follow.

## 5. Questions for Jeroen

1. Is a fixed set of roles in core right, or do you want apps to define
   their own?
2. Are `nav`, `inspector` and `panel` the right first three?
3. Navigation from `inspector` and `panel`: push onto the stack, as
   proposed?
4. Do we require HTTP/2 for web servers, or design a shared stream now?
5. Selection-driven inspector: now, or after PR halyard#8?
