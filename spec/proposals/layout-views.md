# Proposal: placing the children of markup

Status: accepted after one design review (section 6). Jeroen agreed to
the direction on 2026-12-07.

## 1. Problem

rela's review-and-version screen shows a review request form with owner,
team, version and due date side by side on one row, and the description
below. The server can already ask for this. It wraps the four inputs in
layout markup of kind `halyard-components.grid@1` with
`{"cols": {"compact": 1, "medium": 2, "expanded": 4}}`. Inputs under
child markup still belong to the form (core 6.5).

No client can draw that grid. A vocabulary can register a view for a
markup kind, but that view draws only the markup's header. The core
library draws the children itself, one row each:

- Lit: `Renderers.markup` draws the header (`renderers.ts`). `nodes()` in
  `views.ts` draws the children of layout markup as a plain list.
- Swift: `Renderers.markup` draws the header. `Nodes` in `PageView.swift`
  draws the children of layout markup as list rows.
- TUI: `Renderers.markupHeader` draws the header. The list draws the
  children as rows.

halyard-components is building the wide form of `grid@1`, `stack@1` and
`split@1` (branch `jv/wide-layout`). It needs a way to place children.

## 2. Decision

1. **The library draws, the vocabulary places.** The Lit and Swift
   libraries get a new registration for a markup kind: a **placement**.
   The library draws every child as it does today and keeps the
   structure: the list, each row, focus, keys and decorations. The
   placement only says where children go. It never receives the drawn
   children, so it cannot reorder, drop or double them.
   - **Lit:** the placement returns a class and number variables for the
     container, and a class and number variables for each cell. The
     vocabulary's stylesheet does the rest with CSS grid or flex and
     container queries. The library sets the variables with
     `style.setProperty`, which a policy of `style-src 'self'` allows.
   - **Swift:** the placement returns a SwiftUI `Layout`. The library
     wraps the cells in it.
2. **What the placement sees.** The markup, its decoded props, and each
   child's tree node: the block or markup with its `decor`. So a grid can
   read `span@1` and `weight@1` on its children.
3. **Width.** The placement measures nothing itself in Lit: the
   stylesheet uses container queries on the container. In Swift the
   `Layout` gets the proposed width. Core has no size classes; the
   vocabulary maps widths to its classes.
4. **Order.** A placement MUST fill rows in block order, in the reading
   direction. In Lit, DOM order stays block order; a stylesheet MUST NOT
   use `order`, `grid-area` placement out of order, or `flex-direction:
   *-reverse`. In Swift, a `Layout` places subviews in the order given.
5. **Cells.** Each child is one cell:
   - a block: its list row;
   - labelled markup: its section, with header and children;
   - unlabelled markup: its own children, placed by its own placement or
     as a plain list. It counts one level toward the depth limit.
6. **Which markup.** A placement applies to markup of its kind, labelled
   or not. Labelled markup keeps its header, section and form as today.
   `halyard.form@1` and `halyard.section@1` take no placement; the
   library refuses to register one.
7. **Decorations on layout markup.** The library now draws them around
   the container (core 20.4); today both libraries skip them. Lit draws
   them placed or not. Swift draws them on placed markup only: unplaced
   children are separate `List` rows, with no container to wrap.
8. **Fallbacks.** The library draws the children as today, one row each,
   when the kind has no placement, its props do not decode, the
   placement throws (Lit), the markup is past the depth limit, or, in
   Swift, while the page is selecting for a bulk action (6.8), because
   `List` selects whole rows.
9. **Lenses.** `host.tree` in Lit uses the same code, so lenses that
   draw subtrees get placement too. Swift lenses have no tree helper.
10. **TUI: no placement.** The terminal list moves the cursor by row, one
    item per row (`stops.go`). Side-by-side cells break that. Layout
    markup keeps drawing its children in block order. The Go
    `GridColumns` resolver for terminal columns stays unused for now.
11. **Caps.** In Lit a placement claims its kind, as a markup view does,
    and `remove` removes both. Swift already claims every markup kind of
    its catalog.
12. **Spec.** Core 4.6 gets, after "Reading and focus order is block
    order":

    > A renderer that places the children of markup side by side MUST
    > fill each row in block order, in the reading direction.

### Swift fixes this needs

- `ListLayout` draws all loose root blocks first, then all root markup. A
  root of block, grid, block comes out as block, block, grid, which
  already breaks core 4.6. Root children are drawn in tree order.
- Cells in one `List` row: buttons in cells use `.buttonStyle(.borderless)`
  so one tap does not fire all of them; the highlight is a cell
  background, because `.listRowBackground` does nothing inside a cell.
- `Nodes` gets the same depth limit as Lit (64).
- `PlaceCell` ids reuse `keys.identity`, so match-key animation (4.5)
  keeps working.

### API

Lit:

```ts
r.place("halyard-components.grid@1", decodeGrid, (it) => ({
  class: "hc-grid",
  vars: { "--hc-cols-compact": 1, "--hc-cols-expanded": 4 },
  cells: it.children.map((c) => ({ vars: { "--hc-span": spanOf(c) } })),
}));
```

`it` has `markup`, `props` and `children: readonly TreeNode[]`. Variable
names must start with `--`, and values are finite numbers; the library
drops anything else. Class names must match `[a-z][a-z0-9-]*`.

Swift:

```swift
r.place(Grid.self) { item in GridLayout(cols: item.props.cols, spans: item.children.map(span)) }
```

`item` has `markup`, `props` and `children: [TreeNode]`. The closure
returns `any Layout`.

## 3. Out of scope

- Drawing `grid@1`, `stack@1` and `split@1`: halyard-components.
- Tighter spacing between inputs in a grid: halyard-components styles.
- A client rule that packs short inputs without markup: dropped, because
  the server already has layout markup.

## 4. Threat model

Assets: the user's ability to read and operate every page (keyboard,
screen reader, zoom, larger text); the link between each label and its
value; typed text and focus across frames; the client's layout time.

Attackers: a buggy or hostile server that sends markup, props and
decorations; anyone who can put text into a label. Vocabulary code is app
code and is trusted, but may be buggy.

| # | Threat | Impact | Mitigation | Residual |
|---|---|---|---|---|
| T1 | A placement reorders, drops or doubles children. | Reading and focus order differ (WCAG 1.3.2, 2.4.3); content hidden. | The library draws every child once, in block order; the placement never gets the views. Lit DOM order is block order. | A stylesheet using `order` or a Swift `Layout` that places out of order. Forbidden by decision 4; covered by vocabulary tests. |
| T2 | Huge or odd props, such as `cols: 1000000`. | Allocation or layout math blows up. | Only numbers reach CSS variables, and the library drops non-finite ones. Bounds are the vocabulary's job: halyard-components bounds counts to 1..12 (`isCount`), and its decoding is tolerant. | A vocabulary that forgets its bounds; CSS clamps grid tracks itself. |
| T3 | CSS injection through placement output. | Style or script injection on the web. | Only class names matching `[a-z][a-z0-9-]*` and `--` variables with number values reach the DOM, through Lit bindings. No server string reaches a style. | None known. |
| T4 | A placement throws. | Broken screen. | Lit catches it, logs the kind (not the error text, which may hold server text), and draws children as today. | Swift `Layout` code cannot throw but can crash; as for any view. |
| T5 | A frame changes one child of placed markup. | Focus or typed text jumps to another input. | Typed values stay per block id (6.5). Lit renders cells with `repeat` keyed by id; Swift by `keys.identity`. | A reflow while the user types, as with any inserted block. |
| T6 | Swift: cells share one `List` row. | Bulk selection, taps and highlights misfire; a large grid loses laziness. | No placement while selecting; borderless buttons; highlight on the cell. | A very large grid is laid out in full. Scroll-to-block lands on the row. |
| T7 | Deep nesting of placed markup. | Stack depth and layout cost. | Depth limit 64 in Lit and now in Swift; deeper markup is drawn flat. Servers SHOULD NOT nest layout more than 4 deep (layout-control T2). | Large pages stay as costly as today. |
| T8 | Cells too narrow to read. | Cut labels; reflow fails at 400% zoom or large text. | Web: container width shrinks with zoom. Swift: the `Layout` gets the width; the vocabulary must scale its minimum cell width with Dynamic Type. | Depends on each vocabulary. |
| T9 | A server learns the client's width or placement. | Fingerprinting. | Nothing new is sent. | None new. |
| T10 | Decorations now drawn on layout markup (Lit always, Swift when placed). | A hostile decoration adds chrome around a group. | Decorations follow core 20: they may not change actions or hide content; only registered ones draw. | As for decorations on any markup today. |

## 5. Clients

- Lit: `Renderers.place`, `PlaceItem`; `views.ts` `nodes()` and
  `markupSection` draw placed children; styles keep `.hy-row` borders per
  cell.
- Swift: `Renderers.place`, `PlaceItem`; `PageView.swift` draws root
  children in order, `Nodes` draws placed rows and gets a depth limit.
- TUI: unchanged.
- Spec: core 4.6 sentence; `CHANGELOG.md`.

## 6. Review

A first draft proposed a client rule that packed short inputs without
markup. Jeroen pointed out that layout markup already covers it, so that
draft was dropped. The second draft handed drawn child views to a place
view. One design review found eleven points; all were taken:

1. Children carry their tree node, so `span@1` and `weight@1` are
   readable (decision 2).
2. A place view returning views broke the Lit list markup and allowed
   reordering. The library now draws, the placement only places
   (decision 1, T1).
3. Unlabelled child markup is one cell (decision 5).
4. Decorations on layout markup are drawn (decision 7).
5. The spec sentence is a MUST and covers labelled markup (decision 12).
6. Swift `List` row issues: borderless buttons, cell highlight, depth
   limit (section 2, T6, T7).
7. Swift root order bug fixed first.
8. Width: container queries on web, `Layout` in Swift, Dynamic Type
   (decision 3, T8).
9. Keys: ids are unique; Swift reuses `keys.identity`.
10. T2 credits the bounds to `isCount`, and decoding is tolerant.
11. Registration: caps and `remove`, baseline kinds refused, lenses
    covered (decisions 6, 9, 11).

The rela-port session asked for the same four things: input rows as
today in block order, child nodes with decorations, the width, and
updates in place.
