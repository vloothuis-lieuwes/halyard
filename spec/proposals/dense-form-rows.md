# Proposal: dense form rows

Status: draft after one design review (section 8), for discussion. No
code yet.

## 1. Problem

rela's review-and-version screen shows a review request form with owner,
team, version and due date side by side on one row, and the description
below. Core clients draw every input on its own line. A form with four
short inputs then takes four rows and looks sparse next to a status card
and a document diff.

The server cannot fix this with a size or a column hint. The server never
controls sizes or pixels (`spec/design/layout-control.md`, section 1; core
15 says the client picks the size class and never sends it). The server
can group blocks with layout kinds such as `grid@1` from
`halyard-components`, but:

- only clients that know that vocabulary draw them, and web draws them in
  their narrow form only today;
- every form on every page would need the same wrapper.

So the dense look must be a client rule that needs nothing from the
server.

## 2. Terms

- **Short input**: an input block inside a form (6.5) that a client draws
  as one line with its own control. Its `input` is `text`, `choice`,
  `date`, `number` or `relation`, or a value the client reads as `text`.
  It is not drawn by an app control (6.5, "App input types" and
  "Replacing a text control"). It has no actions of its own, no marks, no
  decorations, and a bulk action cannot select it. A `readonly` input of
  a form may be short.
- **Tall input**: any other input block, such as `longtext`,
  `multichoice`, `file` and `boolean`. An input block outside a form
  reads as `readonly` (6.5) and is never packed.
- **Run**: two or more short inputs next to each other in block order,
  with the same parent node in the tree (4.3). Any other block, a tall
  input, or markup ends a run. This includes layout markup: its children
  form runs of their own.
- **Wide area**: the width the client gives the run is at least 600 CSS
  px or 600 points (`medium` in layout-control note 6.1). It is the
  run's area, not the screen: a page in a narrow inspector region does
  not pack.

## 3. Decision

1. **Packing.** In a wide area, a client MAY draw a run as rows of cells,
   several inputs per row. It fills each row in block order and in the
   reading direction: left to right, or right to left for a right-to-left
   language. Outside a run, and in an area that is not wide, every input
   keeps its own row.
2. **Columns.** The client draws packed rows on columns of equal width:
   2 columns from 600, 3 from 840 and 4 from 1200 CSS px or points. These
   are client numbers; the spec names none.
3. **A cell holds one whole input.** The label is a wrapping line above
   the control. The required mark, the autosave state, `help` and any
   problem stay in the input's own cell, in the same order as today.
   Labels and help wrap; they are never cut off. Cells in a row align at
   the top. A packed input always shows its control's border, also in an
   autosave form where inputs are otherwise drawn bare.
4. **No new structure.** A row is not a group, a region or a landmark for
   assistive technology, and has no name. Each input keeps its own label
   association. Reading and focus order stay block order (4.6). Keys that
   move between items, such as the web's ArrowUp and ArrowDown, keep
   moving in block order.
5. **Tighter spacing.** A client MAY use less space between packed rows
   than between inputs on rows of their own. This is style, not spec.
6. **No hint and no feedback.** No prop, decoration or capability turns
   packing on, and no request tells the server whether a client packed.
   The server keeps the control it has today: block order and grouping.
   A server that wants two short inputs on separate rows puts other
   content, or layout markup, between them.

### Spec wording

Core 6.5 does not say how a client places inputs, and 4.6 fixes the
order, so packing is allowed today. We propose one sentence at the end of
core 4.6, after "Reading and focus order is block order":

> A client MAY place sibling blocks side by side when it fills each row
> in block order and in the reading direction.

The rest of this proposal goes into the library documentation of each
client. The layout-control note, rule 3 of 6.1 ("Blocks have no class"),
gains: "A client that places sibling blocks side by side takes the class
of the area it draws them in."

## 4. Clients

### Web (Lit)

Today `ts/lit/src/views.ts` `nodes()` puts sibling blocks in one
`<ul class="hy-blocks">`, one `<li class="hy-row">` per block
(`blockRow`). `ts/lit/src/form.ts` `inputBlock()` draws a `div.hy-input`:
a `label for=` and the control.

Change:

- The list stays one `ul`, so screen readers announce the same list. A
  wrapper element is the query container, because a container query
  cannot style the element it measures. Inside a form, the `ul` is a CSS
  grid with 1, 2, 3 or 4 equal columns by the wrapper's width. Every
  `li` that is not part of a run has `grid-column: 1 / -1`.
- `.hy-row` borders and rounded corners assume one row per line
  (`style.css`, `.hy-row` rules). Packed cells get their own border rules.
- DOM order is block order, so tab order, screen reader order, the grid's
  fill order and `moveFocus` in `keys.ts` agree.
- 400% zoom shrinks the CSS width of the area, so the grid drops to one
  column (WCAG 1.4.10 reflow).
- The relation suggestion list gets a minimum width, such as 20 rem, so
  it does not shrink to its cell. It floats over the cells below.
- Help and problem text get `aria-describedby` on the control. This is
  missing today and becomes more noticeable in cells.

### Swift (iOS and macOS)

Today `PageView.swift` `ListLayout` and `Nodes` draw one `List` row per
block (`BlockRow`). `InputBlock.swift` draws text and number fields with
the label as placeholder only. `Picker`, `DatePicker` and `LabeledContent`
put the label at the leading edge and the value at the trailing edge.

Change:

- A packed cell draws its label as a wrapping `Text` above the control
  and hides the control's own label with `.labelsHidden()`. The label
  stays the control's accessibility label.
- `Nodes` and the loose-block section group a run into one `List` row.
  The row uses a small `Layout` that places cells in order and wraps
  them. It packs only when the row is at least 600 points wide: an iPhone
  in portrait never packs; an iPad, a Mac window or a wide region can.
- `BlockRow` gives each block a context menu, a highlight, a selection
  limit and prefetch on view. A packed cell keeps the highlight and the
  context menu on the cell.
- Row identity in `Nodes` is `keys.identity` (match key, else id). A
  packed row needs a stable id; the client keeps a map from block id to
  row id, so scrolling to a block scrolls to its row.
- Focus is a `@FocusState` inside each `InputBlock` today, so a regrouped
  row would lose it. Focus moves to a value keyed by block id first.
- No packing while the page is selecting (6.8): bulk selection works by
  `List` row.
- Problems are not announced to VoiceOver today. Not changed here.

### TUI

- `go/tui/pageform.go` `drawField` draws each input in a page list as
  one line, `Label: value`, and each line is a cursor stop. That is
  already dense. No change.
- `go/tui/form.go` `form.view` draws the edit box: a blank line, a label
  line and a control line per input, over a flat list of the form's
  inputs. A `choice` draws all its choices on one line. Change: no blank
  line before a short input that follows a short input. No side-by-side
  cells: the edit box moves with up and down, and the terminal is narrow
  more often than not. This does not depend on width.

## 5. Threat model

Assets: the user's ability to read and operate every form (keyboard,
screen reader, zoom, terminal); the link between each label and the value
the user types; the integrity of what the user submits; the client's
layout time.

Attacker: a buggy or hostile server, and anyone who can put text into a
label or `help`.

| # | Threat | Impact | Mitigation | Residual |
|---|---|---|---|---|
| T1 | A user types into the wrong input because labels in a row are ambiguous. | Wrong value stored, such as a due date in the version field. | The label is a visible line above its own control in its own cell, on every client; Swift does not rely on a placeholder. The gap between cells is larger than between label and control. Packed controls keep their border, also in autosave forms. | A user who skims can still mix up neighbours, as in any multi-column form. |
| T2 | Visual order differs from focus or reading order. | WCAG 1.3.2 and 2.4.3 fail; a keyboard user lands on an unexpected input. | Cells fill in block order in the reading direction. DOM and view order equal block order. Arrow keys between items follow block order. No reordering prop exists. | Up and down arrows move to the next cell, not the row below. Open question 2. |
| T3 | A label or `help` is cut off in a narrow cell, hiding meaning. A hostile server could put "and delete all" at the end of a label. | User acts on a partial label. | Labels and help wrap and are never truncated (decision 3), also on Swift where native controls would truncate. The accessible name is the full label. | A very long label makes one tall cell; content stays visible. |
| T4 | Packing breaks reflow at 400% zoom or on a phone. | Horizontal scrolling; WCAG 1.4.10 fails. | Packing depends on the area's own width in CSS px or points, which shrinks with zoom. Below 600 every input has its own row. | None known. |
| T5 | A server learns the client's width or packing choice. | Fingerprinting; pages tuned to one client. | No member or request carries it (decision 6). Same rule as size classes. | A server can still vary pages by User-Agent, as today. |
| T6 | A server arranges inputs so that two look like one field, such as "Amount" next to a choice that is really "Recipient". | User misreads what they send. | The server can only order and group, as today. Each input keeps its own visible label and accessible name. | Misleading labels are the server's own content, as today. |
| T7 | Layout cost with many inputs. | Slow layout on a large form. | Packing is one pass over siblings. At most 4 columns. The width comes from the parent, with no measuring loop (layout-control note 6.1, rule 2). | None beyond today's cost of a large page. |
| T8 | A frame inserts or removes an input inside a run, or changes an input's type, `readonly` or actions, so it joins or leaves a run. | Cells jump; focus or typed text is lost. | Typed values are kept per block id (6.5). Web renders rows keyed by block id. Swift keeps focus by block id and maps block ids to rows. | A visible reflow while the user types, as with any frame that inserts a block. |
| T9 | An overlay, such as a relation's suggestion list or a date picker, covers neighbour cells. | User cannot see a neighbour while the overlay is open. | On web the suggestion list has a minimum width and floats; it closes on Escape or on leaving the input. On Swift the relation picker is a sheet. | Neighbours stay hidden while the overlay is open, as on any page today. |
| T10 | An input with a problem in a packed row is missed. | User does not see why the form did not send. | The problem stays in the input's cell. On web it has `role="alert"` and, with this change, is linked by `aria-describedby`. | Swift does not announce problems today; a separate fix. |

## 6. Alternatives

- **Server hint**, such as `"width": "short"` on an input. Rejected: the
  server never controls sizes, and the client knows its control's
  natural size better than the server.
- **`grid@1` from halyard-components around the inputs.** Still possible
  and not affected: a grid cell is its own area, usually narrow, so its
  inputs do not pack. It needs the vocabulary and per-page markup, so it
  is not the default.
- **Pack every input, including `longtext`.** Rejected: a tall input
  beside short ones leaves holes and makes rows uneven.
- **A core paragraph in 6.5 describing packing.** Rejected after review:
  it would need core to define "one-line input" and a width class. One
  general sentence in 4.6 is enough.

## 7. Open questions

1. Should `boolean` pack? It is one line, but its label sits after the
   box, so a row would mix two label positions. This draft says no.
2. Should up and down arrows on web move by visual row in packed rows,
   with left and right within a row? This draft keeps block order.
3. Core sentence in 4.6, or only library documentation?
4. Should `relation` pack? This draft says yes.

## 8. Review

One design review by a fresh reviewer found ten points. All were taken:

1. Swift showed labels as placeholders or on the leading edge, where they
   would be cut off. Packed cells now draw the label above the control
   (section 4, T1, T3).
2. Web arrow keys move in DOM order. Decision 4 keeps block order and
   open question 2 asks about row-wise movement.
3. The first web CSS plan was wrong: `auto-fill` gave more than 4 columns
   and a container query cannot style its own container. Now one `ul`
   with fixed column steps, a wrapper container and full-width rows for
   non-packed blocks.
4. Swift list rows carry more than identity: context menu, highlight,
   selection, prefetch, scrolling. Section 4 now covers each, and no
   packing while selecting.
5. A short input now also has no marks, no decorations, no bulk
   selection; inputs outside a form never pack; T8 covers frames that
   change type, `readonly` or actions.
6. TUI facts corrected: `choice` draws on one line, the blank line comes
   before each label, the edit box has no tree, and the change does not
   depend on width.
7. T9 now gives the relation list a minimum width and notes the Swift
   sheet.
8. Autosave bare inputs keep their border when packed;
   `aria-describedby` added on web; T10 no longer claims a Swift alert.
9. The 6.5 paragraph is replaced by one sentence in 4.6 and library
   documentation.
10. Citations fixed; layout-control note rule 3 gets an amendment;
    decision 6 says the server keeps order and grouping; decision 2 says
    columns of equal width.
