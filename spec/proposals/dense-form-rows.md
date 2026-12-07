# Proposal: dense form rows

Status: draft, for discussion. No code yet.

## 1. Problem

rela's review-and-version screen shows a review request form with owner,
team, version and due date side by side on one row, and the description
below. Core clients draw every input on its own line. A form with four
short inputs then takes four rows and looks sparse next to a status card
and a document diff.

The server cannot fix this with a size or a column hint. The server never
controls sizes or pixels (core 15; `spec/design/layout-control.md`). It
can group blocks with layout kinds such as `grid@1` from
`halyard-components`, but:

- only clients that know that vocabulary draw them, and web draws them in
  their narrow form only today;
- every form on every page would need the same wrapper.

So the dense look must be a client rule that needs nothing from the
server.

## 2. Terms

- **Short input**: an input block that a client draws as one line: `input`
  is `text`, `choice`, `date`, `number` or `relation`, or a value a client
  reads as `text` (6.5). The client draws it with its own control, not an
  app control (6.5, "App input types" and "Replacing a text control"),
  and the block has no actions of its own.
- **Tall input**: any other input block: `longtext`, `multichoice`,
  `file`, `boolean`, and any input drawn by an app control.
- **Run**: two or more short inputs next to each other in block order,
  with the same parent node in the tree (4.3). Any other block, a tall
  input, or markup ends a run. This includes layout markup: its children
  form runs of their own.
- **Wide area**: the area the run is drawn in is at least `medium` wide:
  600 CSS px or points, or 75 terminal columns (layout-control note 6.1).
  The area is the width the client gives the run, not the screen.

## 3. Decision

1. **Packing.** In a wide area, a client MAY draw a run as rows of cells,
   several inputs per row. It fills each row in block order, in the
   reading direction (left to right, or right to left for a right-to-left
   language), and starts a new row when the next cell does not fit.
   Outside a run, and in an area that is not wide, every input keeps its
   own row.
2. **Cell width.** Each cell is at least about 12 rem (web) or 180 points
   (Swift) wide, and a row holds at most 4 cells. Cells in a row share the
   width equally. The client picks these numbers; the spec names none.
3. **A cell holds one whole input.** The label, the control, the required
   mark, the autosave state, `help` and any problem stay in the input's
   own cell, in the same order as today. Labels and help wrap; they are
   never cut off. Cells in a row align at the top.
4. **No new structure.** A row is not a group, a region or a landmark for
   assistive technology, and has no name. Each input keeps its own label
   association. Reading and focus order stay block order (4.6).
5. **Tighter spacing.** A client MAY use less space between packed rows
   than between inputs on rows of their own. This is style, not spec.
6. **The server does not ask and does not learn.** No prop, decoration or
   capability turns packing on or off, and no request says whether a
   client packed. A server that wants two short inputs on separate rows
   puts other content, or layout markup, between them.

### Spec wording

Core 6.5 already allows this: it does not say how a client places inputs,
and 4.6 fixes the order. We still propose one paragraph in 6.5,
"Drawing", so the three clients agree and server authors know what to
expect:

> In an area at least `medium` wide, a client MAY draw one-line inputs
> that follow each other in block order, under the same parent, side by
> side. It fills each row in block order and in the reading direction, and
> keeps each input's label, help and problems with its control. In a
> narrower area each input has its own row. The server cannot ask for
> this and does not learn whether a client did it.

The size class names live in the layout-control note, not in core. The
paragraph can say "at least 600 CSS px, 600 points or 75 terminal
columns" instead, if we do not want core to name a class.

## 4. Clients

### Web (Lit)

- `ts/lit/src/views.ts` `nodes()` puts sibling blocks in one
  `<ul class="hy-blocks">`, one `<li class="hy-row">` per block
  (`blockRow`). `ts/lit/src/form.ts` `inputBlock()` draws a
  `div.hy-input`: a `label for=` plus the control.
- Change: `nodes()` splits a sibling list into runs and wraps each run in
  its own `ul.hy-blocks.hy-pack`. That list is a CSS grid,
  `grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr))`, inside
  a container query on the list's own width, so one column below 600 px.
  DOM order is block order, so tab order, screen reader order and the
  grid's fill order agree.
- 400% zoom shrinks the CSS width of the area, so the container query
  drops to one column (WCAG 1.4.10 reflow).
- A relation's suggestion list floats over the cells below; it must not
  push them.

### Swift (iOS and macOS)

- `PageView.swift` `ListLayout` and `Nodes` draw one `List` row per block
  (`BlockRow`). `InputBlock.swift` draws each input as `LabeledContent`
  or the control with its label.
- Change: `Nodes` and the loose-block section group a run into one list
  row. The row uses a small flow `Layout` that places cells in order and
  wraps them. It packs only when the row is at least 600 points wide, so
  an iPhone in portrait never packs, an iPad, a Mac window and an iPhone
  in a wide region can.
- Each cell keeps `.accessibilityElement(children: .contain)` off, so
  VoiceOver reads each control with its own label as today.
- List row identity today is the block's id. A packed row needs a stable
  id that does not change when the run's first input is replaced by a
  frame. Today focus is a `@FocusState` inside each `InputBlock`, so a
  regrouped row would lose it. Focus must move to a value keyed by block
  id in `PageContext` first.

### TUI

- `go/tui/pageform.go` `drawField` draws each input in a page list as one
  line, `Label: value`, and each line is a cursor stop. That is already
  dense. No change.
- `go/tui/form.go` `form.view` draws the edit box: a label line, a control
  line and a blank line per input. Change: no blank line between two
  short inputs. No side-by-side cells: a `choice` opens its list below the
  input, and moving with up and down between cells of one row would not
  match the rows the user sees.

## 5. Threat model

Assets: the user's ability to read and operate every form (keyboard,
screen reader, zoom, terminal); the link between each label and the value
the user types; the integrity of what the user submits; the client's
layout time.

Attacker: a buggy or hostile server, and anyone who can put text into a
label or `help`.

| # | Threat | Impact | Mitigation | Residual |
|---|---|---|---|---|
| T1 | A user types into the wrong input because labels in a row are ambiguous. | Wrong value stored, such as a due date in the version field. | Each label sits above its own control in its own cell. The gap between cells is larger than between label and control. Labels wrap, so a long label never runs into the next cell. Problems name the input by label. | A user who skims can still mix up neighbours, as in any multi-column form. The server sees typed values by `name` only, so the mix-up is the user's, not the protocol's. |
| T2 | Visual order differs from focus or reading order. | WCAG 1.3.2 and 2.4.3 fail; a keyboard user lands on an unexpected input. | Cells fill in block order in the reading direction. DOM and view order equal block order. No reordering prop exists. | A native layout that fills by column; ruled out by decision 1 and tested per client. |
| T3 | A label or `help` is cut off in a narrow cell, hiding meaning. A hostile server could hide "and delete all" at the end of a label. | User acts on a partial label. | Labels and help wrap and are never truncated (decision 3). The accessible name is the full label. | A very long label makes one tall cell; content stays visible. |
| T4 | Packing breaks reflow at 400% zoom or on a phone. | Horizontal scrolling; WCAG 1.4.10 fails. | Packing depends on the area's own width in CSS px or points, which shrinks with zoom. Below 600 every input has its own row. | None known. |
| T5 | A server learns the client's width or packing choice. | Fingerprinting; pages tuned to one client. | No member or request carries it (decision 6). Same rule as size classes. | A server can still vary pages by User-Agent, as today. |
| T6 | A server forces or blocks packing to spoof layout. | A server makes two unrelated inputs look like one field, such as "Amount" and a "Currency" choice that is really "Recipient". | The server cannot control packing beyond block order and grouping, which it controls today. Each input keeps its own visible label and accessible name. | Misleading labels are a server's own content; out of scope, as today. |
| T7 | Layout cost with many inputs. | Slow layout on a large form. | Packing is a linear pass over siblings. The cell count per row is bounded (4). No measuring loop: width comes from the parent (layout-control note, rule 2). | None beyond today's cost of a large page. |
| T8 | A frame inserts or removes an input inside a run. | Cells jump; focus or typed text is lost. | Typed values are kept per block id (6.5). Web renders rows keyed by block id. Swift moves focus to a value keyed by block id (section 4). | A visible reflow while the user types, as with any frame that inserts a block. |
| T9 | An overlay, such as a relation's suggestion list or a date picker, covers a neighbour cell. | User cannot see or reach a neighbour while the overlay is open. | Overlays already float and close on Escape or on leaving the input. Leaving the input moves focus to the next cell in order. | Same as today on any page. |
| T10 | Input with a problem in a packed row is missed. | User does not see why the form did not send. | The problem stays in the input's cell, with `role="alert"` on web, as today. | As today, the user may need to scroll to find it. |

## 6. Alternatives

- **Server hint**, such as `"width": "short"` on an input. Rejected: core
  15 keeps sizes away from the server, and the client knows the control's
  natural size better than the server.
- **`grid@1` from halyard-components around the inputs.** Still possible
  and not affected: a grid cell is its own area, usually narrow, so its
  inputs do not pack. It needs the vocabulary and per-page markup, so it
  is not the default.
- **Pack every input, including `longtext`.** Rejected: a tall input
  beside short ones leaves holes and makes rows uneven.

## 7. Open questions

1. Should `boolean` pack? A checkbox is one line, but its label sits
   after the box, so a row would mix two label positions.
2. Should `relation` pack? It is one line until its list opens.
3. Does core get the paragraph in section 3, or is this only a client
   note in the library documentation?
4. Should the TUI edit box pack at 105 columns and more?
