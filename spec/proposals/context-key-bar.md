# Proposal: context key bar (terminal client)

Status: accepted and built in `go/client/tui` (`keybar.go`). Client-only; no
spec text changes. Reviewed once; the findings are folded in.

## 1. Problem

The bottom bar of the terminal client (`go/client/tui`) is mostly fixed text:

```
● live  enter Beschrijving bewerken · a acties · e bewerken · p pagina · esc terug · tab venster · ? hulp · q stoppen
```

- It lists `a`, `e` and `p` even when they do nothing for the selection.
- It never shows the selection's own action keys (core 6.1 `key`), so
  the user must open `a` to learn them.
- Page actions with a key are in the header toolbar, far from the bar,
  and only the first six.
- A narrow terminal cuts the line at the right, so `? hulp` is the first
  thing lost.

lazygit solves this with a bar that shows the keys of the focused panel
and its selected item, most useful first, and always ends with the key
for the full list.

## 2. Decision

The bar shows the keys that work now, for what has focus, in priority
order, cut to the terminal width. Wherever a press of `?` opens the help,
`? hulp` is always visible. The help screen keeps the full list.

### 2.1 One binding table

Today the bar text and the key handler are separate code, so they can
disagree. The client gets one function, `bindings(pv)`, that returns the
keys of the focused page in the order the handler tries them:

1. the lens's keys (2.5);
2. the selection's actions with a key;
3. the page's actions with a key.

The first entry for a key wins. `hotkey` looks keys up in this table and
the bar draws from it, so the bar shows exactly the action a key runs.
The table skips:

- keys in the client's `reserved` list (they never run a server action);
- keys Bubble Tea cannot send: a key is shown and bound only when it is
  one character, a named key (`enter`, `delete`, `f1` to `f12`, …), or
  modifiers with one of these. Today any printable text up to 16
  characters passes, so `stop` would be drawn as a key;
- actions of a vocabulary kind (core 6.1.4: the key does not apply).
  `hotkey` gets the same rule.

### 2.2 Layout

```
<state> <status>  <hint> · <hint> · … · ? hulp
```

The state (`● live`) and the status message stay at the left. The state
follows the focused page, so a focused region shows its own stream.
Hints fill the rest. `? hulp` is pinned at the right end. A hint is a key
and a label: `d Verwijderen`. Keys use the key style, labels are dim, and
a `danger` label is red, as in menus.

### 2.3 What each focus shows

Only hints that apply are listed, in priority order.

| Focus | Hints |
|---|---|
| Loading (no page yet) | `tab venster`, `q stoppen` |
| Page gone, static or reconnecting | `r herladen` first, then as below |
| Sidebar (nav) | `enter openen`; `g… ga naar` when the shell has nav keys; `esc` back to the page when there is one; `tab venster` |
| After `g`, for two seconds | each nav key with its entry label |
| List row, main or region | 2.4 |
| Lens page | the lens's labelled keys, then as a list row |
| Marked rows (6.8) | `space markeren`, `a bulkacties`, `esc wissen`. No action keys: `hotkey` runs them on the cursor row only. |
| Text selection (`v`) | today's `selectHint` |
| Form box | the box's keys from `form.hint()`, moved into the bar. No `? hulp`: `?` is typed. |
| Form waiting behind a focused region | the region's keys, plus `ctrl+b formulier` |
| Full-screen editor | the editor's keys, moved into the bar. "Saving…" goes to the status slot. No `? hulp`. |
| Menu or dialog (confirm, leave) | the menu keeps its own hint line; the bar shows only the state |
| Help screen | `elke toets sluit`; no `? hulp` |
| Review note | `enter opslaan · esc annuleren`, unchanged |

### 2.4 List row order

1. `enter <wat het doet>` (today's `enterLabel`; on a lens page it uses
   the lens's label for enter when the lens names one).
2. The selection's keyed actions of weight `main`.
3. The selection's other keyed actions, then the page's keyed actions
   that are not `main` (those stay in the header, 2.6).
4. Keyed `danger` actions, selection then page.
5. `e bewerken` when the selection has fields; `a acties` when the
   selection has an action not listed above; `p pagina` when the page
   has an action not listed above.
6. `space selecteren` when bulk actions exist; `/ filter` when the page
   has a query form.
7. `esc terug`, `esc sluiten` or `esc hoofdvenster`, as today.
8. `tab venster`, then `q stoppen`.

When a keyed selection action is the one enter runs, its key joins the
enter hint (`enter/b Beschrijving bewerken`) instead of a second hint.
Within one step, actions keep page order. Actions that share a `menu`
prop stay one hint, `Naam ▸ x/y`, as in the header toolbar today.

### 2.5 Fitting the width

The client adds hints in priority order while they fit in the width left
after the state, the status and `? hulp`. The first hint that does not
fit ends the list: no later, shorter hint jumps ahead, so the order stays
predictable. When the status is too long for even one hint, the status
is cut, never `? hulp`. The bar is computed every frame; it is cheap.

### 2.6 Header toolbar

Core 6.1.5 asks that a `main` page action be a visible control with its
key. The bar changes with focus, so it cannot be that control. The
header keeps `main` page actions, keyed or not. Other keyed page actions
move from the header to the bar.

### 2.7 Lens hook

Today the app gives a lens every key that is not an app key, and the
lens may take any of them silently. So the bar cannot know which keys a
lens takes. The hook makes the lens's key list binding:

```go
// KeyHint is keys a lens handles now. The bar draws Keys joined by
// "/". Label is the text the bar shows, in the user's language; "" takes
// the keys without showing them.
type KeyHint struct {
	Keys  []string
	Label string
}

type LensView interface {
	// ... existing methods ...

	// Keys lists the keys the lens handles for its current selection,
	// most useful first. The app passes a lens only these keys and the
	// movement keys (arrows, j/k, g/G, home/end, page keys). A lens that
	// wraps another lens includes the inner lens's keys.
	Keys() []KeyHint
}
```

- `Keys` is a required method. Halyard is pre-v1 and halyard-components
  updates its lenses in the same round.
- Keys the app handles before the lens (`q`, `?`, `tab`, `shift+tab`,
  `ctrl+b`, `g` as a prefix, and the app keys `enter a p e r esc
  backspace space /`) are dropped from the list.
- The app calls `Keys` under the same panic guard as other lens calls.
  On a panic the lens takes no extra keys.
- Every listed key counts as taken. At most four labelled lens keys are
  drawn.
- The label is final text. A lens translates it itself; the app adds
  `tui.Lang()`, the current language, next to `tui.Zone()`. The app
  does not run lens labels through `T`, so server text in a label can
  never turn into client text.
- halyard-components then lists its keys: `o koppelingen` (list rows
  with links), `h/l baan` (board), `←/→ tabblad` and `</>` (tabs), the
  timeline zoom and period keys, `h/l` on a switch (menu). This lands in
  halyard-components in the same round.

### 2.8 Language

Client labels are message ids in `i18n.go` with Dutch entries, as today:
short lowercase words (`openen`, `bewerken`, `pagina`). Server labels are
shown as the server sends them, after cleaning (section 3).

## 3. Threat model

Server text, including action labels, keys and menu names, is
untrusted. A lens is trusted code compiled into the client, but may pass
on server text.

| Threat | Effect | Mitigation |
|---|---|---|
| A label spoofs client hints, such as `x` labelled `Opslaan · q stoppen` | The user believes a key does something else | The key comes from the binding table, never from a label. Labels and menu names go through `Line` (no control codes, ANSI or bidi overrides), have `·` replaced by a space, and are cut to 24 cells. Keys are bright and labels dim. |
| A key that is really text, such as `stop` | Looks like a client key | Only keys Bubble Tea can send are bound or shown (2.1). |
| A server binds a client key, such as `q` or `esc` | A press runs a server action | Reserved keys never run server actions and are not shown. |
| A key runs something other than what the bar shows (clash, lens, cap) | The user runs the wrong action | One binding table for the bar and the handler (2.1); lens keys are binding (2.7). |
| A live update rebinds a key just before a press | The user runs an action they did not see | A `danger` action ignores its key for 500 ms after its binding appears or changes, as core 6.1.4 rule 4 does for vocabulary kinds. A submit with `confirm` still asks. |
| A destructive action with a harmless label | One key press destroys data | Unchanged from today: `confirm` asks first, `danger` is red and ranked last. The bar shows keys that already work; it adds none. |
| A very long label | The bar wraps and breaks the layout | Labels cut to 24 cells; the bar is cut by cells (wide characters count two) and is always one line. |
| Many actions (hundreds on a page) | A slow frame | The binding table is linear in the actions, as `hotkey` is today. The bar stops drawing once the width is full. |
| A lens panics or lists many keys | Crash, or a bar full of lens keys | Guarded call; at most four lens labels drawn. Lens keys pass the same `sendable` check as server keys, which refuses control, format and bidi characters. |

Residual risks:

- A live update can rebind a key of a non-`danger` action just before
  a press; only `danger` keys wait. `confirm` still asks for submits
  that set it.
- A lens can take a key with an empty label, which hides a server
  action on that key from the bar. The action stays in `a` or `p`. A
  lens is trusted code compiled into the client.

Single-key shortcuts (core 10.4 SHOULD let the user turn them off): the
terminal client has no such setting yet, and this proposal does not add
one. When it comes, it turns off server action keys and nav keys; with
one binding table, the bar then shows none of them.

## 4. Spec

No spec text is needed. Core 6.1 makes `key` a hint placed by the
client, 6.1.5 asks for `main` page actions to be visible with their key
(the header keeps them), and components vocabulary section 5 says a
`key` binds while its scope is selected.

## 5. Tests

In `go/client/tui/keybar_test.go`:

- `sendable` accepts named keys, single characters and modifier forms,
  and refuses text, control, format and bidi characters.
- Labels: control codes, U+2028, U+0085, bidi overrides and `·` are
  removed; a 500-character label is cut to 24 cells.
- Fitting: at 20, 40, 80 and 160 columns `? help` is present and the
  hints are a prefix of the full order; a long status is cut.
- The bar shows, and the key runs, the selection's action before the
  page's; `main` page actions are in the header; vocabulary kinds and
  unsendable keys are not shown.
- Enter takes a key only from the action it runs, not from another
  action with the same label.
- A lens gets only the keys it lists; early keys in its list are
  dropped; at most four lens labels; a panicking `Keys`.
- A danger key waits after it appears, and after a new action takes the
  key.
- 200 and 2000 actions: one line, `? help` present, a frame under 50 ms.
- Dutch labels; help, `g` prefix, nav and menu footers.

halyard-components tests that each lens takes no key beyond the
movement keys that its `Keys` does not list, on every fixture.

## 6. Delivery

1. halyard: binding table, bar, header change, `Keys` on `LensView`,
   `tui.Lang`, tests.
2. halyard-components: `Keys` on each lens, Dutch labels, bump of the
   halyard dependency. Its CI fails until it implements `Keys`, so both
   PRs go in one round.
