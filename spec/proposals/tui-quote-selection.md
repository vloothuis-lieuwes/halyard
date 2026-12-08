# Proposal: selecting a passage in the terminal

Status: accepted by Jeroen on 2026-12-08 (goldmark rewrite in v1). Reviewed
once; findings folded in (section 6).
Client change in `go/tui` and halyard-components `go/tuilens`, one
sentence in the components vocabulary (12.2), one fix in rela. No core
change.

## 1. Problem

Jeroen asked for a way for a terminal user to press `v`, select text, and
comment on it.

The protocol has this: the `quote` gesture (core 6.4) sends
`values.quote`, `values.prefix` and `values.suffix` as displayed text, and
`marks` (core 3.1) show where comments sit. Rela offers "Reageren op de
passage" on the description, a `text@1` block with Markdown in the
`item@1` lens.

`go/tui` already has a `v` selection (`selection.go`, #86), but:

- It works only on `halyard.entry@1` blocks on list pages, so `v` does
  nothing on a rela description.
- The `a` menu sends the quote twin without values, as core 6.4 says. Rela
  then answers `invalid` ("Select a passage of the description") instead
  of `needs_input` with its form. That is a rela bug (5).
- Movement is partial, steps split emoji and accented letters, and the
  view shows no marks.

## 2. Design

### 2.1 Opening the view

- `v` on a block with a quote action (its class lists it, core 6.3) opens
  the selection view. On a lens page the app takes the lens's selected id
  (`LensView.Selected`) and checks that it is a block with a quote action;
  a markup id does nothing. `v` joins `appKeys`, so the app sees it
  before a lens.
- Choosing the quote action from the `a` menu also opens the view, when
  the block has a passage (2.3). `enter` without a selection then sends
  the twin without values, as core 6.4 says, so a server can still ask
  for the passage in its own form. A block without a passage keeps the
  plain twin.
- The view replaces the page body, like the editor, titled with the
  block label (through `Line`). One view for list and lens pages, so
  lenses need no new method.

### 2.2 Keys

The view is a mode, like a text input: server action keys and nav keys do
not apply while it is open.

| Key | Does |
|---|---|
| `h` `l` `←` `→` | one character (a grapheme cluster, 2.4) |
| `j` `k` `↓` `↑` | one drawn line, keeping the column |
| `w` `b` `e` | next word start, previous word start, word end |
| `0` `$` `home` `end` | start and end of the drawn line |
| `{` `}` | previous and next paragraph |
| `gg` `G` | start and end of the text; `g` then another key does nothing |
| `v` | start a selection at the cursor; again: drop it |
| `V` | select whole paragraphs (2.5); again: drop it |
| `o` | go to the other end of the selection |
| shift+arrows | extend at once, as today |
| `enter` | send (2.6) |
| `esc` | drop the selection; with none, close the view |

These keep their app meaning: `ctrl+c` quits; `tab` and `ctrl+b` close
the view and move focus, as today; `?` opens help. `space` does nothing:
selecting text never changes the bulk selection (core 6.4). `y` is left
free: in vim it copies, and a later copy to the clipboard may want it.
Counts and text objects are out of v1.

### 2.3 The passage

The quote must be the text the server can find. Rela matches it with
goldmark (GFM) against the rendered text, tolerating white space. Today's
terminal Markdown is a line scanner that differs from that: each source
line is drawn as its own line (rela stores bodies reflowed at 80
columns), `snake_case` loses its underscores, and tables are drawn raw.
A quote built from it would often not be found.

So `text@1` moves to goldmark with the extensions rela uses, and one AST
gives both the drawn lines and the passage:

```go
// PassageLine is one paragraph, heading, list item, table row or code
// line of a block's displayed text (core 6.4).
type PassageLine struct {
	Lead string // before the first drawn part: "• ", "1. ", "☐ ", "│ ". Never selected.
	Hang string // before each wrapped part: spaces of the bullet's width, or "│ " again.
	Runs []PassageRun
}

type PassageRun struct {
	Text  string
	Src   int  // code point offset of Text in the block's text prop, or -1
	Extra bool // drawn but not displayed text on the web: a link target. Skipped by the cursor, never sent.
}
```

- `Block` registration gets an option for the passage, so the decode is
  not repeated: `tui.Block(r, typ, decode, view, tui.WithPassage(fn))`.
- `go/tui` gives `halyard.entry@1` one line per `\n`.
- `text@1` with Markdown: a soft break is a space; a paragraph, heading,
  list item or table row ends a line. List markers, task boxes and quote
  bars are `Lead` and `Hang`. A link's text is text and its target
  `Extra`. An image is drawn as its alt text, which is text, with its
  target `Extra`. A code line's indentation is text, as on the web.
  Table cells join with one space, as rela's rendered text has them.
- `Src` counts code points of the cleaned `text` prop, after the app's
  `cleanMarks`, through `dropComments` and `Clip`. Marks are drawn from
  `Src` only when `text` equals `markdown` and nothing was cut, as
  vocabulary 12.2 says. The list view draws its marks from the same runs,
  and the private-use marker code goes. One mark system, not two.
- The call runs under the panic guard. A panic, a `Src` outside the text,
  or a type without a passage means: no passage, or no marks.

### 2.4 Wrapping and wide characters

- The app wraps each passage line at the view width between words, and
  cuts a word longer than the line at a cluster. The space at a wrap stays
  in the text.
- Steps and selection ends are grapheme clusters (`uniseg`, already a
  dependency): an emoji, a flag or an accented letter is one step and is
  never split. A wide character takes two cells and wraps whole when one
  cell is left.
- The app sets the terminal cursor (`tea.View.Cursor`) on the cursor's
  cell. This needs the body's screen origin, which `render` does not track
  yet (sidebar, header, problems, regions); that is part of the work. It
  helps magnifiers and screen readers that follow the cursor.

### 2.5 Paragraph mode

`V` selects whole passage lines: a paragraph, list item, heading or table
row. `j` and `k` grow it by drawn lines, and the selection covers each
passage line they touch.

### 2.6 Sending

- The quote is the selected text without `Extra` runs and without white
  space at either end. White space is what JavaScript's `\s` matches, so
  Go, TS and Swift agree (Go's `unicode.IsSpace` differs, on U+FEFF for
  one). Passage lines join with `\n`; blank lines between them add none;
  wrapped parts join with nothing.
- `prefix` and `suffix`: up to 32 code points of the same text before and
  after the quote, cut to whole clusters, `""` at the start or end. Where
  the text was cut for size, the suffix stops at the cut.
- 1 to 1000 code points. The count shows in the status slot and turns red
  above 1000; `enter` then says why and sends nothing.
- One quote action: `enter` runs it through `ask`, so `confirm` still
  asks. Several: a menu picks one, as today. The actions are looked up
  again at `enter`; none left sends nothing.
- Rela answers `needs_input` and opens its form with the passage filled
  in and a field for the comment. The app follows it as any submit (core
  7.2).

### 2.7 Marks and screen readers

- Marks are underlined in the view, as on the page; the selection is
  reverse video, and both can show at once.
- The status line says what changed, once: on open ("Passage kiezen in
  Beschrijving"), on `v` or `V`, above the bound, and on close. With the
  alternate screen Bubble Tea redraws only changed cells, so whether a
  screen reader speaks it depends on the reader; the cursor (2.4) is the
  dependable part. The marks stay listed in the block's `a` menu, as
  today (core 3.1).

### 2.8 Live changes

When a live update changes the block's passage or removes the block, the
view closes and says so (today's `keepSelect`). Rela gives the action
`touches`, so a quote of text that changed after the check is refused as
`stale`.

### 2.9 Key rules and the context key bar

- `v` is a client key (`reserved`), so no server action takes it. Core
  10.4 asks that single-key shortcuts can be turned off; the terminal has
  no such setting yet, and when it comes it covers server and nav keys,
  not client keys. The `a` menu opens the view without `v` anyway.
- The key bar (branch `jv/tui-context-bar-9a681a`) cuts at the first
  hint that does not fit, so the view orders its hints by need:
  - before a selection: `v kiezen · V alinea · esc sluiten`;
  - with one: `enter <action label> · esc wissen · o ander eind ·
    w/b woord`; the count is in the status slot.
  - On a list row or lens block with a quote action: `v <action label>`,
    after the enter hint and the `main` actions.
  The view's keys are a mode, like the editor's, so the bar draws them
  instead of the binding table. Whichever lands second wires this in; I
  will tell that session once this design is agreed.

### 2.10 Vocabulary text

Components vocabulary 12.2: "Swift sends quotes through the twin. The
terminal opens a selection view of the displayed text, from a key or
from the twin." The passage hook is a `go/tui` API, not a protocol rule.

## 3. Threat model

Assets: the text of blocks the user may read; the user's intent (which
passage they meant); that what the user sees is what is sent.

| Threat | Mitigation |
|---|---|
| The client sends text the user did not choose. | Values come only from the selection in the one block the view opened on, and only on `enter`. Opening, moving and selecting send nothing. `Extra` runs are never sent. |
| Hidden source is sent: an HTML comment, a link target. | The passage holds only displayed text: comments are dropped before parsing, targets are `Extra`. Tests cover both. |
| The quote goes to another block. | The subject is the block id at open; if the block leaves or its passage changes, the view closes. The server re-checks the class and `touches`. |
| Server text spoofs the view or the status line. | Text is cleaned with the page and again by the passage builder. The title goes through `Line`. |
| A huge text or many marks slow each key press. | The passage and its wrap are built once per text and width, linear in the text (Markdown at most 16 KiB). A key press redraws only visible lines. At most 256 marks, mapped in one sweep. A test with 16 KiB and 256 marks checks the time. |
| A renderer panics or returns bad offsets. | Guarded call. Offsets only place marks; they never choose what is sent. |
| A key sends by accident. | Only `enter` sends; `esc` first only drops the selection; `confirm` still asks; rela opens its form before it stores anything. |
| A live update changes the actions before `enter`. | The actions are looked up again at `enter`. |

Residual risks:

- The server decides what a quote anchors to. Where the terminal's text
  still differs from rela's rendered text, a quote is refused with a
  problem, not stored wrongly. Known case: a quote across a picture (rela
  matches the alt text; the web sends none).
- Rela refuses quotes under 5 characters. Core allows them, so the user
  learns it only after `enter`.
- A screen reader may not speak status changes (2.7).

## 4. Tests

- `go/tui`: `entry@1` passage; cluster steps over emoji, flags and
  combining accents; a wide character at the wrap edge; each key in 2.2,
  including `gg`, `g` then another key, and `esc` twice; `V` over wrapped
  lines; `Extra` inside and at the ends of a quote; prefix and suffix
  across a line break, at both ends and at a cut; the 1000 bound; `\s`
  trimming with U+FEFF and U+00A0; `a` menu opens the view and `enter`
  without a selection sends no values; lens page through `Selected`, and
  a markup id; `v` reaches the app before a lens; a live change closes the
  view; the cursor position; a panicking passage; 16 KiB with 256 marks.
- halyard-components: `text@1` passage and drawn lines for a hard-wrapped
  paragraph, headings, setext headings, `snake_case`, numbered and nested
  lists, task items, quotations, links, server and other images, code
  fences, escapes, entities and a table; drawn text and passage agree;
  marks from `Src` on the existing mark fixtures.
- rela: the twin without values answers `needs_input` with the form.
- Demo: comment on a passage of a rela description in the terminal.

## 5. Delivery

1. halyard: passage types and the `Block` option, the view (rework of
   `selection.go`), `v` in `appKeys`, the twin from `a`, lens pages, the
   cursor origin, tests. Rebase on the key bar if it has landed.
2. halyard-components: `text@1` on goldmark with one AST for the drawn
   lines, the marks and the passage; marker code removed; vocabulary
   12.2; pin bump.
3. rela (local worktree, not pushed): the quote twin without values
   answers `needs_input` with the form.
4. Pin bumps where the demo client is built.

## 6. Review

A fresh reviewer read the first draft against core, the code, rela and
the key bar proposal. Changed after it:

- The twin keeps core 6.4: without a selection it sends no values. Rela's
  `invalid` answer is a rela bug, now in the delivery.
- The passage comes from goldmark, as rela's matcher does, instead of the
  line scanner, which splits reflowed paragraphs and eats `_` in words.
  The list view uses the same runs, and the marker code goes.
- `Src` is defined against the cleaned text and cuts; `Lead` and `Hang`
  split; join rules for blank lines and wrap spaces; image alt text is
  text; tables covered.
- `v` joins `appKeys`; `Selected` may return markup.
- `esc` drops the selection first; `y` dropped; app keys in the view
  listed; `g` then another key does nothing.
- Key bar hints ordered so `enter` survives a narrow bar.
- The cursor needs the body origin; the screen reader claim is softer.
- Cut: mark announcements, `Style` on runs, a separate `Quotable`.
- White space is JavaScript's `\s`.
