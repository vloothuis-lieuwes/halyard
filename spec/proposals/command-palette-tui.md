# Proposal: command palette in the terminal client

Status: draft, for discussion with Jeroen. Reviewed once; the findings
are folded in. Client-only; no spec text changes needed. Builds on the
context key bar (branch `jv/tui-context-bar-9a681a`, not yet merged).

## 1. Problem

The terminal client (`go/tui`) has no quick way to go somewhere or to do
something by name. Today a user can:

- press `g` and a nav key (core 10.4), but only for entries with a `key`
  (one of 76 entries in the rela demo);
- move to the sidebar with `tab` and scroll it;
- open `a` (selection actions) or `p` (page actions) and scroll a menu.

The shell's search page (core 10.5) is reachable only as an ordinary
menu entry.

## 2. What exists

| Client | Palette | Search (10.5) |
|---|---|---|
| Web (`ts/lit`) | Yes. Ctrl-K or Cmd-K, also inside text inputs. Lists shell entries, open actions of blocks on leading region pages, page actions, then up to 20 search results. Substring filter, no key hints, no recent pages. Refused while choosing targets, confirming or making a bulk choice. | Yes, in the palette, from the first character. |
| Swift | No. macOS and iPadOS have Cmd-Shift plus nav key. | Phone only, as a search tab. |
| Terminal (`go/tui`) | No. A type-ahead `menu` exists (substring filter, used by choice pickers). | No. |

Core already covers this. Core 10.5: "A client that offers a quick way
to go somewhere, such as a command palette, uses [search] to find items
as well as shell entries", with the query, debounce, result and drill
rules. Core 10.2.3 names a command palette as a control for nav entries.
`go/search.go` has `SearchPath` and `Resolver.SearchResults`.

## 3. Decision

### 3.1 Keys

- **`:`** opens the palette, as in vim, k9s and similar terminal tools.
- **Ctrl-K** opens it too, as in the web client. In tmux setups with
  vim-tmux-navigator, tmux takes Ctrl-K and it never reaches the app;
  `:` always works. The help screen lists both.
- Both are handled in `Update` before lenses and `m.key`, and added to
  `appKeys`, `reserved` and the key bar's early keys. So neither a lens
  nor a server action can take them.
- From the help screen, either key closes help and opens the palette.
  Any other key still just closes help.
- Not while `m.form != nil` (a form box, also when a region has focus
  and the form waits), the full-screen editor, a menu, a dialog, text
  selection (`v`) or a review note. The reason is that those read typed
  text: `:` is a character and Ctrl-K is "delete to end of line" in a
  text input. Leaving a page with unsaved edits is already guarded by
  `askLeave` and `askDirty`.
- `:` is a single-character shortcut. When the terminal client gets the
  core 10.4 setting to turn those off, `:` goes with them and Ctrl-K
  stays.
- Esc closes the palette. The key bar shows `: opdrachten` (Dutch) or
  `: commands` on list and lens pages, after the selection's keys.

### 3.2 What it lists

The palette takes a snapshot of what the client already has when it
opens. It fetches nothing except search (3.5). Live updates while it is
open do not change the rows; enter checks the row again (3.7). Groups,
in this order when the query is empty:

1. **Recent** (`Recent`). The last 8 screens the user opened on the main
   stack this session, newest first, without the current one and without
   duplicates. Kept in memory only, never on disk. A screen with intent
   `task` (from needs_input or an `intent: task` action) is not kept, so
   a task page is never reopened without its flow. The label is the page
   title as last shown. Opens as a drill (pushes onto the stack), like a
   search result, so esc comes back.
2. **This page** (`Deze pagina`). For the focused page (main or region):
   - the lens's labelled keys from `Keys()` (key bar 2.7), except move
     keys; run by passing the first listed key to `lens.Key`;
   - the selection's actions, as the `a` menu lists them;
   - the page's actions, as the `p` menu lists them;
   - the client commands the key bar would show now, except esc, tab
     and q: `Herladen` (r), `Bewerken` (e) when the selection has fields,
     `Filter` (/) when the page has a query form, `Selecteren` (space)
     when bulk actions exist.
   Block actions of rows other than the selection are not listed: a list
   page has dozens of identical `Openen` actions.
3. **Go to** (`Ga naar`). Shell `nav` entries in shell order, with the
   entry's `group` as detail. Then, for each leading region page, the
   blocks with an `open` action (as the web client does; in rela these
   are the sidebar's menu items, including generated ones such as recent
   initiatives). Then the lens's entries (3.6). Nav entries open with
   `openEntry`, so the region rules of core 10.2.3 apply; region blocks
   run their open action as enter on that block would.
4. **Found** (`Gevonden`). Search results, after the user types (3.5),
   then the row `Zoeken naar "<tekst>"`.

Duplicates: a region block whose filled `to` (`Resolver.Fill`) equals a
nav entry's path is dropped.

### 3.3 Each row

```
 Nieuwe taak                          n   Deze pagina
 Mijn taken                       g m     Ga naar
 Back-ups versleutelen        Initiatief  Ga naar
```

- Label, cut to fit; then the detail, dim (nav group, search result
  text); then the key, right-aligned in the key style; then the group,
  dim.
- **Key hints teach shortcuts.** The key column comes from the client's
  own tables, never from a label:
  - actions: the key bar's `bindings(pv)` table. An action shows a key
    only when that key runs exactly this action now. An action whose key
    is reserved, unsendable, taken by a lens or by an earlier action
    shows none.
  - nav entries: `g` plus the key, given only to the first entry that
    carries a valid key (one pass over `shell.Nav`), so two entries with
    the same path do not both show it.
  - lens keys: the keys of the `KeyHint`, joined by `/`.
  - client commands: their fixed key.
- A `danger` label is red, as in menus and the key bar.
- The cursor row is reverse video. The box's last line reads
  `↑/↓ kiezen · enter uitvoeren · esc sluiten`.

### 3.4 Filtering, order and the cursor

- The query is the typed text, at most 64 code points, as in the
  type-ahead menu.
- Matching folds case and removes diacritics (Unicode NFD, drop
  combining marks; `golang.org/x/text`, already an indirect dependency),
  so `categorieen` finds `Categorieën`. Only the label is matched.
- A row matches when the query is a subsequence of its label. Each match
  gets a class, best first: label starts with the query, a word in the
  label starts with it, label contains it, subsequence only.
- With a query, local rows are sorted by class, then non-`danger` before
  `danger`, then group order (Recent, This page, Go to), then their order
  in the group. Found rows follow in server order, as core 10.5 asks.
- At most 50 local rows, then at most 20 found rows (10.5). The box
  shows as many as fit the terminal and scrolls.
- The cursor starts on the first row that is not `danger`. When a
  keystroke filters the cursor row out, the cursor moves to the first
  non-`danger` row. When search results arrive, the cursor keeps its row
  (by identity), and found rows come after local rows, so they never
  push another row under it.
- Core 6.1.4 rule 4: the client records when a row becomes the cursor
  row. Enter on a `danger` row or a vocabulary-kind row within 500 ms of
  that is ignored, as the key bar does for keys (`dangerDelay`). A
  submit with `confirm` still asks, as from the `a` menu.

### 3.5 Search

Exactly core 10.5, using `halyard.SearchPath` and
`Resolver.SearchResults` on a `Resolver` over the fetched page:

- Only when the shell has a valid `search`. The trimmed text goes as `q`,
  from the first character, as in the web client.
- Fetched after a 200 ms pause, only the latest text. Each request has
  its own context and a palette generation number; a newer keystroke or
  closing the palette cancels the context and bumps the number, so a
  late answer is dropped even if it was already on its way. This is the
  pattern relation suggestions use (`inputs.go`).
- While waiting the Found group shows `Zoeken…`; a failure shows
  `Zoeken mislukt` and does not block the local rows.
- A result opens as a drill.
- The last row, whenever the shell has a search and the query is not
  empty, is `Zoeken naar "<tekst>"`. It opens the search page itself
  with the query, as a drill, for when 20 results are not enough. It is
  always there, so arriving results do not move it under the cursor.

### 3.6 Lens hook

The menu lens in halyard-components draws the space switch
(`switch@1`). Its options are paths, not open actions, so the generic
rule in 3.2 cannot list them. An optional interface lets a lens add
entries as data:

```go
// PaletteEntry is a place a lens offers in the command palette.
type PaletteEntry struct {
	Label  string // in the user's language; the app still cleans it
	Detail string // shown dim, may be ""
	Path   string // opened as LensEnv.Reset opens a path
}

// PaletteSource is an optional LensView interface. Entries lists the
// places the lens offers. The app asks lenses of leading region pages.
type PaletteSource interface {
	Entries() []PaletteEntry
}
```

- Data, not callbacks: the app opens `Path` with `resetFrom(pv, path)`,
  the code behind `LensEnv.Reset`, which checks `ValidPath` and asks
  about unsaved edits. Invalid paths are dropped when the palette opens.
- Called under the lens panic guard; at most 100 entries taken.
- The menu lens returns one entry per switch option except the current
  one: label = option label, detail = the switch's name (`Ruimte`). So
  typing `isms` offers the ISMS space.
- Entries from other spaces' menus are not listed: the client has only
  the current space's sidebar page, and fetching every space's sidebar
  would cost a request per space. After switching space, the palette
  lists that space's entries.

### 3.7 Running a row

Enter closes the palette, then checks the row against the current state:

- for an action: the page view is still on the main stack or in a
  region, the subject still exists, and the action is still offered for
  it with the same label and kind (the check `LensEnv.Submit` makes).
  Otherwise the status shows `Deze opdracht is veranderd` and nothing
  runs.
- for a lens key: the lens still lists that key.
- for a path: it passes `ValidPath`.

Then it runs the row as its own control would.

### 3.8 Relation to the context key bar

One source of actions. The key bar's `bindings(pv)` decides which key
runs which action; the palette reads that table for its key column and
never decides keys itself. The This page group is every action and
command the bar could show, plus those without keys:

- the bar shows the most useful keys for what has focus;
- the palette shows all of them, searchable, with the same keys.

In code, the bar's list of client commands with their conditions
becomes one function, `commands(pv)`, used by both. That refactor lands
in this change, after the bar is merged.

### 3.9 Text and language

Every label and detail the palette draws, whatever its source (server
action, nav entry and group, page title for Recent, region block, search
result, lens entry or lens key label), goes through `Line` and is cut to
64 cells by the app. Lenses may pass on server text, so the app does not
trust them to clean it.

Client text is message ids in `i18n.go` with Dutch entries: `Recent`,
`Deze pagina` / `This page`, `Ga naar` / `Go to`, `Gevonden` / `Found`,
`Zoeken…`, `Zoeken mislukt`, `Niets gevonden`, `Zoeken naar "%s"`,
`Deze opdracht is veranderd`, `opdrachten` / `commands`, and the
placeholder `Typ om te zoeken of een opdracht te kiezen`.

## 4. Threat model

Server text (labels, titles, groups, search results) is untrusted. A lens
is trusted code compiled into the client, but may pass on server text.

| Threat | Effect | Mitigation |
|---|---|---|
| A label mimics a key or a client command, such as `Opslaan    q` | The user thinks an entry does something else | The key column is drawn from client tables (3.3), in the key style, never from text. All text is cleaned and cut (3.9). Client commands carry no server text. Residual: a server can label an action misleadingly, as in every menu. |
| A very long label, title or search result | Layout breaks | Cut to 64 cells, then to the row; rows are one line; wide characters count two. |
| Very long lists: hundreds of nav entries, thousands of actions, many lens entries | Slow open or slow keystrokes | Inputs capped at open: 500 nav entries, 500 region blocks, 500 actions, 100 lens entries, 8 recent. Matching is linear in rows times query length (at most 64). Shown rows capped at 50 local plus 20 found. A benchmark covers 2000 rows. |
| Typed text leaves the client | Private text reaches the server and may land in logs or a proxy's URL log | Only when the shell has `search`; only to the same server as every other request; only the trimmed text as `q`; only after a 200 ms pause. The client never logs it and never keeps it (Recent keeps screens, not queries). The placeholder says it searches. Core 10.5 asks the server not to log it. Residual: the query is in a GET URL, which a reverse proxy may log. Same as the web client. |
| A search result or lens entry points somewhere unexpected | Opens a path the user did not mean | Only `open` actions whose filled `to` passes `ValidPath` (done by `SearchResults`); lens paths checked with `ValidPath`; all on the same server. |
| A slow or hostile search answer arrives late | Old results for new text, or rows shift under the cursor | Cancelled context plus generation number (3.5). Found rows and the `Zoeken naar` row come after local rows; the cursor keeps its row. |
| The page changes while the palette is open | Enter runs a changed or removed action | Snapshot at open, full check on enter (3.7). |
| Enter right after typing runs a destructive action | Data loss | The cursor never starts on, or falls back to, a `danger` row; `danger` rows rank after others of the same class; 500 ms delay on `danger` and vocabulary-kind rows (3.4); `confirm` still asks. |
| A lens panics in `Entries` or `Keys` | Crash | Same panic guard as other lens calls; on a panic the lens adds nothing. |
| A lens or server action takes `:` or Ctrl-K | The palette cannot open, or a press runs something else | Handled before lenses; in `appKeys` and `reserved` (3.1). |
| Recent pages show where the user was | Another person at the terminal sees history | Memory only, this process only, gone on quit. Same as the stack. |

## 5. Spec

No spec text is needed. Core 10.5 already describes the palette's search
and core 10.2.3 the nav entry rules. Keys, ranking, recent pages and key
hints are client choices.

Optional, for Jeroen: core 10.4 could recommend one palette key for all
clients. I lean against: it is a client convention, not protocol, and
the terminal needs `:` anyway.

## 6. Web and Swift

- **Web** already has a palette. To match, it would gain key hints,
  recent screens, the This page group with selection actions, diacritic
  folding, the match classes, the `Zoeken naar` row, the danger delay
  and the lens hook. Worth doing; separate change.
- **Swift macOS and iPadOS**: no palette. The same design fits as a
  Cmd-K sheet with a `TextField` and a `List`, using
  `searchPath`/`searchResults` that already exist. Separate change.

I build only the terminal client unless Jeroen agrees to the others.

## 7. Tests

In `go/tui/palette_test.go`:

- `:` and Ctrl-K open it on a list page, a lens page (also a lens that
  would take `:`), a region, the sidebar and from help; neither opens it
  with a form waiting, the editor, a menu or `v`. Ctrl-K in a form box
  still deletes to end of line.
- Groups and order with an empty query; Recent drops the current screen,
  task screens and duplicates, keeps 8.
- Match classes, diacritics, case; danger after non-danger.
- Key column equals the key bar's binding for the same action; an action
  whose key is taken by a lens or an earlier action shows no key; only
  the first nav entry with a key shows `g x`.
- Labels with ANSI, bidi overrides and 500 characters, from every
  source, are cleaned and cut.
- Cursor: never starts on `danger`; falls back to non-`danger` when its
  row is filtered out; keeps its row when results arrive; enter on a
  `danger` row within 500 ms is ignored.
- Search: none for empty text; one request after a pause for several
  keystrokes; a late answer is dropped by generation; a failure shows
  the message and keeps local rows; `Zoeken naar` opens the built path.
  Uses the existing fake server in `tui_test.go`.
- Enter on an action removed or changed by a live update, or whose
  region page closed, runs nothing.
- Lens entries: invalid paths dropped, panics guarded, cap of 100; lens
  move keys not listed.
- Benchmark: open and one keystroke with 2000 rows.
- Dutch and English labels.

halyard-components: the menu lens's `Entries` lists the other spaces of a
switch, with the switch name as detail.

## 8. Delivery

1. Wait for the key bar to merge; rebase.
2. halyard: `palette.go`, `commands(pv)` shared with the bar,
   `PaletteSource`, recent screens, i18n, help text, tests. One PR.
3. halyard-components: `Entries` on the menu lens, bump halyard. One PR,
   after 2 (the interface is optional, so its CI is not blocked).
4. Bump pins in rela's `halyard-ui` worktree locally (never pushed).

## 9. Questions for Jeroen

1. Recent pages and fuzzy matching are new compared with the web
   client. Keep them in the terminal now (and port later), or start with
   the web's substring match and no Recent, and add both to both
   clients together?
2. Recent pages open as a drill (esc returns), or reset the stack like a
   nav entry?
3. Port to web and Swift now, later, or not?
