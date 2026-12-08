# Proposal: find and filterable menus in the terminal client

Status: agreed with Jeroen and built in `go/tui` (`find.go`, `menu.go`).
Client-only; no spec text changes.

## 1. Problem

The terminal client had no quick way to find an item or an action by
name. The shell's search page (core 10.5) was reachable only as a menu
entry, and the `a` and `p` menus had to be scrolled.

## 2. Scope, as discussed

A quick-access dialog can serve three jobs. Two are worth building:

1. **Find a place** (a list, a board). Not built. A menu that needs a
   search is too large; spaces keep menus small, and the sidebar and the
   `g` keys reach every place. Listing shell `nav` entries or sidebar
   entries in a palette would reward large menus, and the shell `nav` is
   a fallback list, not a site map.
2. **Find an item** (a record by name or id). Built, as core 10.5: the
   server decides what matches; the client shows its results.
3. **Do something on this page.** Built as a filter in the existing `a`
   and `p` menus, which already show each action's key. The context key
   bar shows the most useful keys; the menus list all actions.

Recent pages and client-side fuzzy matching are not built: no client has
recent pages, and fuzziness belongs to the server's search.

## 3. Design

### 3.1 Find

- `:` or Ctrl-K opens the find box over any page or region, and from the
  help screen. Not with a form open, the full-screen editor included:
  there `:` is text and Ctrl-K deletes to the end of the line. Ctrl-K
  matches the web client; in tmux setups that bind Ctrl-K (such as
  vim-tmux-navigator) `:` still works.
- Both keys are handled before lenses and are in `reserved`, so no lens
  or server action can take them. The key bar shows `: zoeken` when the
  shell has a search.
- The box sends the trimmed text as `q` to the shell's `search` page
  after a 200 ms pause, and lists the results in server order: label,
  then the detail dim. The last row, `Zoeken naar "<tekst>"`, opens the
  search page itself, for when 20 results are not enough. It is there
  while the request runs and after it fails.
- A newer text or closing the box cancels the request; each query has a
  number, so a late answer is dropped. While waiting the box says
  `Zoeken…`; a failure says `Zoeken mislukt.` and keeps the last row.
- Enter opens a result as a drill (pushed onto the stack), as core 10.5
  asks. Esc closes the box.
- Without a valid `search`, the keys say `Deze app heeft geen
  zoekfunctie.` and open nothing.

### 3.2 Filterable menus

- In the `a` and `p` menus, `/` starts a filter by label. Until then
  `j`/`k` move and an item's key runs it, as before, so no habit breaks.
- While filtering, the actions of a group (`props.menu`) show as
  `Naam › Label`, so `/ini` on the rela dashboard finds `Aanmaken ›
  Initiatief`. Without a filter the group stays one item.
- The cursor starts on the first item that is not `danger`, and moves
  there after each change of the filter. Enter on a `danger` item within
  500 ms of such a change is ignored with a message (core 6.1.4), as the
  key bar does for keys. `confirm` still asks.

## 4. Threat model

| Threat | Effect | Mitigation |
|---|---|---|
| Typed text leaves the client | Private text reaches the server, and may land in a proxy's URL log | Only with a valid `search`; only to the same server as every request; only the trimmed text as `q`; only after a 200 ms pause. The app never logs it. Residual: a GET URL may be logged by a proxy; core 10.5 asks the server not to log it. A review capture taken while the box is open (only with review capture turned on) writes the screen and the page path, which hold the text, to the review folder the user chose. |
| A result label mimics a client row or holds escape codes | The user misreads a row | Labels and details go through `Line` (no control, ANSI or bidi characters) and are cut to 128 bytes after cleaning (tested). Client rows carry no server text. |
| A result leads somewhere unexpected | Opens a path the user did not mean | Only `open` actions whose filled `to` passes `ValidPath` give results (`Resolver.SearchResults`); at most 20; same server. |
| A slow answer arrives for older text | Old results shown for new text | The request is cancelled, and each query has a number; an answer for an older number is dropped (the number is tested). |
| A very long result list | Slow frame, broken layout | At most 20 results (tested); the menu draws 15 rows around the cursor. |
| A lens or server action takes `:` or Ctrl-K | Find cannot open, or a press runs something else | Handled in `Update` before any lens sees a key, and left out of a lens's keys (`earlyKeys`); reserved for server actions, where `Mod+k` maps to `ctrl+k` and is not bound (the server side is tested). |
| Typing a filter puts a destructive action under the cursor | One enter destroys data | The cursor avoids `danger` items; 500 ms delay on `danger` after a change of the filter; `confirm` still asks (tested). The delay does not apply after the user moves the cursor (arrows, `j`/`k`) or to an item run by its own key: those are deliberate. |

## 5. Spec

No spec text is needed: core 10.5 covers search from a quick-access
dialog. A separate question for core: 10.5 says such a dialog finds
items "as well as shell entries", and the web palette lists nav and
sidebar entries. By the reasoning in 2.1 that wording, and those groups,
may go. Not part of this change.

## 6. Web and Swift

Not changed. The web palette already searches. Swift macOS and iPadOS
have no find dialog; the same design (Cmd-K, search only) would fit.
