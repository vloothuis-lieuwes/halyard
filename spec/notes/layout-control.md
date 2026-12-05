# Layout control: how much should a server decide?

Status: discussion note (2026-12-05). No spec change yet. Halyard is
pre-v1, so no option needs a compatibility path.

## 1. Problem

A comparison with other server-driven UI (SDUI) systems found that a
Halyard server has little say over layout. Today it has four levers:

1. **The lens** (core 2): one per page, such as `board@1`. It draws the
   whole page. The server picks it and feeds it `props`.
2. **Block types and markup kinds** (core 3, 4): a `lane@1` or a
   `section@1` implies a layout, but the vocabulary decides what it is.
3. **`axis`** on markup (core 4): `row` or `column`. It is the only
   layout field in the core.
4. **Decorations** (core 20): presentation effects, such as a surface.
   A client may always drop them.

Regions (`notes/regions.md`) add a fifth lever for the screen as a whole:
semantic region types, each with a fixed meaning on a wide screen and on
a phone.

The question is whether a server should get more control, for example to
put two cards side by side, give one column twice the width of another,
or show a summary row above a table only on wide screens. And if so, how,
without breaking three guarantees:

- **G1 Generic client.** A client knows nothing about the domain.
- **G2 Outline.** Every page degrades to the outline (core 13), and the
  outline ignores presentation.
- **G3 Every client.** A terminal client, a screen reader and a phone
  can all use every page.

## 2. What the others do

### 2.1 DivKit

DivKit (Yandex, <https://github.com/divkit/divkit>) sends a tree of
`div` objects. Containers (`container`, `grid`, `gallery`, `pager`,
`tabs`) hold children. Every div has `width` and `height` (`fixed`,
`match_parent`, `wrap_content`), margins, paddings, alignment, background
and border. On top come:

- **States** (`state` div): alternative subtrees the client switches
  between, with transitions.
- **Templates**: named partial divs, with fields filled per use. They cut
  payload size.
- **Variables and expressions** (`@{...}`): client-side logic for
  visibility, text and values.
- **Actions** as `div-action://` URLs, including `set_state` and
  `set_variable`.

The server has pixel-level control. The cost: the payload is the layout.
There is no meaning to fall back to. A client that cannot draw a div
cannot draw anything sensible in its place. Accessibility is a per-div
`accessibility` object the server must fill in; if it does not, a screen
reader gets a tree of anonymous boxes. Expressions make the client an
interpreter, which grows the attack surface and the test matrix.

### 2.2 Airbnb Ghost Platform

Ghost Platform (GP) splits a screen into **sections** and a **screen
structure**. Sections are typed data from one shared GraphQL schema, with
a `SectionComponentType` that picks the renderer per platform. A screen
has a **layout** (single column, two columns, a modal and so on) with
named **placements** (`main`, `nav`, `floating footer` and the like).
The layout lists the section ids per placement. Each client implements
each layout type natively.

So GP gives the server control over *which slot* a section goes in and
*which layout type* a screen uses, but not over sizes or spacing. That
lives in each platform's layout and section code. A client that lacks a
section type skips it.

### 2.3 The lesson

| | DivKit | Ghost Platform | Halyard today |
|---|---|---|---|
| Unit | Visual box | Typed section | Typed block |
| Structure | Nested containers | Layout type plus placements | Flat blocks, stand-off markup |
| Sizes and spacing | Server | Client | Client |
| Slot choice | Server | Server | Lens, from markup |
| Fallback | None | Skip section | Outline |
| Accessibility | Server's job | Native renderer | Labels in the core |

GP is the closer model. Its "layout type with named placements" is what a
Halyard lens already is, plus explicit slots. DivKit's control comes from
giving up the semantic layer, which is exactly what G2 and G3 need.

## 3. Options

Each option below says what it buys, what it costs the outline and the
terminal client, and its security and accessibility risks.

### 3.1 A. Keep layout fully client-side

The server sends meaning; lenses and renderers decide layout. `axis` stays
the only hint.

- **Buys:** nothing new. The guarantees stay simple. Every client renders
  every page the same way it always did.
- **Outline and terminal:** no cost.
- **Security and accessibility:** no new risk. Reading order is block
  order.
- **Gap:** a server that wants a dashboard of two-by-two cards needs a
  vocabulary with a `dashboard@1` lens. Apps with many one-off screens end
  up with many lenses, or with screens that look generic.

### 3.2 B. Richer layout markup kinds

Add markup kinds whose meaning *is* a layout: `stack@1` (with `axis`),
`grid@1` (columns), `split@1` (a main and an aside), `cluster@1`
(wrapping row). They live in a vocabulary such as `halyard-components`,
not in the baseline.

- **Buys:** server control over grouping and direction, with no new
  mechanism. The tree already nests. A renderer that knows `grid@1` draws
  a grid; others fall back.
- **Outline:** a layout kind is "other markup", so it prints as
  `# ! grid@1: label`. That is noise: a grid has no heading. The outline
  would need a rule for markup that adds no line and no indent. Section
  4.1 proposes one: unlabelled markup. That is a core change, but a
  small one.
- **Terminal:** a terminal client stacks children vertically, or draws two
  columns when it has the width. It can always ignore the kind and draw
  children in order.
- **Risk:** markup is structure. A patch to it is a structural frame
  (core 9), so pure layout tweaks become expensive. Labels on layout
  markup that has no visible heading confuse screen readers unless the
  kind says the markup is not a landmark.
- **Risk:** layout markup can tempt servers to nest deeply to get a
  look, rebuilding DivKit inside Halyard.

### 3.3 C. Layout hints as decorations

Add decorations such as `span@1` (`{"cols": 2}`), `weight@1`
(`{"grow": 2}`), `gap@1`, `align@1`, applied to blocks and markup.

- **Buys:** fine control (width share, span, alignment) with the
  strongest fallback in the spec: a client may always drop a decoration.
  A patch may change `decor` without a structural frame (core 20.2).
- **Outline:** none. The outline ignores decorations.
- **Terminal:** drops them, or maps the few that make sense (`weight@1`
  to a column ratio).
- **Risk:** it stretches the meaning of decorations. Section 20 defines
  them as effects *on the item's box*. A span or a weight is a relation
  between an item and its siblings, which only means something inside a
  particular container. Each layout decoration would need an "applies
  to" rule naming the parent kinds that understand it.
- **Risk:** order. If a server uses `order` or visual placement
  decorations, visual order can drift from block order. Screen readers
  and keyboard focus follow the DOM or block order. WCAG 1.3.2
  (meaningful sequence) and 2.4.3 (focus order) break. So no decoration
  may reorder.
- **Security:** low. Props decode against the manifest with bounded
  values. Large values (`cols: 1000000`) need a cap in the manifest.

### 3.4 D. A layout lens vocabulary

A generic lens, such as `layout@1`, whose page `props` describe a
template: named slots (`main`, `aside`, `header`, `summary`) and which
markup fills each. This is GP's model in Halyard terms.

```json
"lens": "layout@1",
"props": {"template": "main-aside",
          "slots": {"main": "sec:tickets", "aside": "sec:stats"}}
```

- **Buys:** server choice of page template from a small fixed set, like
  GP. The set is closed and each template is native per platform, so
  it stays testable and accessible.
- **Outline:** none. An unknown lens gives the outline (core 2).
- **Terminal:** a terminal can implement `main-aside` as two columns or
  as main followed by aside. It is cheap because the set is small.
- **Risk:** overlaps with regions. Regions already place *pages* in
  slots on the screen. A layout lens places *markup* in slots on a page.
  The two must not end up as two names for the same thing. Rule of
  thumb: if the slot has its own stream and lifetime, it is a region;
  if it is part of one page's content, it is a lens slot.
- **Risk:** a lens is all or nothing per page. A page cannot use
  `layout@1` and `board@1` at once. Templates that embed a board would
  need lenses that compose, which Halyard does not have.

### 3.5 E. Per-breakpoint hints

Let any of B, C or D vary by width: `{"cols": {"compact": 1, "wide": 3}}`
or a `when` on decorations.

- **Buys:** control over responsive behaviour, which is what most
  "layout control" requests are really about.
- **Outline and terminal:** none if built on C or D. A terminal picks
  `narrow`.
- **Risk:** a breakpoint table is a shared notion of screen size between
  server and every client. Pixel values do not fit a terminal (columns),
  a watch, or zoomed text. Named classes (`narrow`, `medium`, `wide`)
  defined by the client fit better, but each platform will pick
  different cut-offs.
- **Risk:** it multiplies the test matrix by the number of classes.
- **Risk:** at 400% zoom (WCAG 1.4.10 reflow) a desktop becomes
  `narrow`. That is correct, but only if the client, not the server,
  decides the class. So the class must never be sent to the server as a
  request header that changes the page.

### 3.6 Options left out

- **A DivKit-style box tree.** Breaks G2 and G3 by design. No outline,
  accessibility by convention only.
- **Client-side expressions for layout** (show this if width > X). Turns
  the client into an interpreter. Section 15 already keeps logic on the
  server; this note keeps it that way.
- **Raw CSS or style strings.** Not portable to Swift or a terminal, and
  an injection surface on the web.

## 4. Recommendation

Give the server control over **grouping, slot choice and relative
weight**, not over **sizes, pixels or order**. Do it in layers, each
dropping cleanly:

1. **Keep A as the floor.** Every page must make sense in block order,
   as the outline. This is already true and stays the rule.
2. **Adopt B, narrowly**, in `halyard-components`: `stack@1`, `grid@1`
   and `split@1`. Add one core rule: **markup without a label is
   layout** (section 4.1). This makes layout markup free for the
   outline.
3. **Adopt C for weights and spans only**: `span@1` and `weight@1`,
   which apply only to children of layout kinds. No decoration may
   reorder or hide content.
4. **Use named size classes, not breakpoints (E on C)**: `slim`,
   `compact`, `medium`, `expanded` and `wide`, taken from the area
   (section 6.1). The client decides the class. The
   server never learns it.
5. **Defer D.** Regions cover screen slots. Revisit a layout lens once
   `split@1` has real use; it may turn out to be enough.

This keeps the semantic layer intact, gives most of GP's control, and
gives none of DivKit's interpreter. A server that wants pixel control is
asking for a different protocol.

### 4.1 The label decides

Each concern gets one mechanism:

| Concern | Mechanism | If the client lacks it |
|---|---|---|
| Grouping and direction | The markup kind (`grid@1`, `stack@1`, `split@1`) | Children in block order |
| Meaning | The markup `label` | Not applicable: core |
| Chrome (border, background) | A decoration such as `surface@1` | No chrome |
| Proportions | `span@1`, `weight@1` decorations | Equal shares |
| Area size | Size classes in props | Smallest value sent |

Markup with a `label` means something: it prints a line in the outline
and is a group for assistive technology, as today. Markup without a
`label` is layout: it prints no line, adds no depth, is not a group and
carries no actions. Layout markup draws no chrome of its own; a border
comes only from a decoration.

The core change: markup `label` no longer defaults to the id (core 4).
Block labels keep their default.

Alternatives considered:

- **Invisible by default for all markup.** Breaks meaningful markup: the
  outline of a board would lose its lanes.
- **A decoration that makes markup invisible.** Any client may drop a
  decoration, so two clients would print two outlines for one page, and
  the outline must be byte for byte (core 13).
- **A core boolean (`layout: true`).** Works, but adds a member that the
  label already expresses.
- **Layout kinds in the baseline, invisible by name.** Pulls layout into
  the baseline and stops other vocabularies from adding layout kinds.

Risk: a server that forgets the label on a lane hides the lane in the
outline. Today the same mistake gives a broken accessible name such as
`lane:ready`. A validator warning for unlabelled markup of a kind whose
manifest does not mark it as layout can catch it.

### 4.2 Examples

A KPI grid inside a section. One tile spans two columns.

```json
"blocks": [
  {"id": "k1", "type": "entry@1", "label": "Revenue", "props": {"text": "€ 41k"},
   "decor": [{"name": "span@1", "props": {"cols": 2}}]},
  {"id": "k2", "type": "entry@1", "label": "Orders", "props": {"text": "312"}},
  {"id": "k3", "type": "entry@1", "label": "Returns", "props": {"text": "9"}}
],
"markup": [
  {"id": "kpis", "kind": "section@1", "label": "This week", "start": "k1", "end": "k3"},
  {"id": "tiles", "kind": "grid@1", "parent": "kpis", "start": "k1", "end": "k3",
   "props": {"cols": {"compact": 1, "expanded": 3}}}
]
```

Outline: the grid leaves no trace.

```
# This week
  - Revenue
    > € 41k
  - Orders
    > 312
  - Returns
    > 9
```

A record page with the main text beside a details panel.

```json
"markup": [
  {"id": "page", "kind": "split@1", "start": "desc", "end": "meta"},
  {"id": "main", "kind": "stack@1", "parent": "page", "start": "desc", "end": "notes",
   "decor": [{"name": "weight@1", "props": {"grow": 3}}]},
  {"id": "side", "kind": "section@1", "label": "About", "parent": "page",
   "start": "meta", "end": "meta",
   "decor": [{"name": "surface@1", "props": {"variant": "well"}}]}
]
```

On a narrow screen the split stacks and "About" comes last, because it
is last in block order. A terminal prints the blocks in order with one
heading, "About".

## 5. Accessibility and security rules for any option

- Reading and focus order is block order. No layout feature may change
  it.
- Layout never hides content. Hiding on narrow screens is a server
  decision made by sending a different page, not a hint.
- Layout markup has no label, is not a landmark and adds nothing to the
  outline.
- All layout props are bounded in the manifest (counts, weights).
- No layout prop is a string passed to a style engine.

## 6. Answers so far (2026-12-05)

- **`axis` leaves the core.** It becomes a prop of `stack@1`.
- **Layout markup changes are structural** for frames (core 9). Size
  classes let the client rearrange without a frame.
- **Lenses do not compose for now.** A board is a whole page.
- **rela's detail panel and flyouts are regions.** They slide over the
  page with their own area, so they are `inspector@1` and `flyout@1`
  (`notes/regions.md`). `split@1` is for an aside inside one page.

### 6.1 Size classes: five, taken from the area

Platform survey (sources checked: Android; others from known docs):

| System | Classes and cut-offs |
|---|---|
| Apple | compact, regular (traits, no pixel cut-offs) |
| Material 3 | compact <600dp, medium 600-839, expanded 840-1199, large 1200-1599, extra-large 1600+ |
| Bootstrap 5 | 576, 768, 992, 1200, 1400 px |
| Tailwind | 640, 768, 1024, 1280, 1536 px |

Decision, following Material's cut-offs plus one smaller class:

| Class | Width (CSS px or dp) | Typical | Terminal |
|---|---|---|---|
| `slim` | under 360 | Sidebar, aside, small grid cell | under 45 columns |
| `compact` | 360-599 | Phone, 400% zoom | 45-74 |
| `medium` | 600-839 | Tablet portrait, half screen | 75-104 |
| `expanded` | 840-1199 | Tablet landscape, laptop | 105-149 |
| `wide` | 1200 and up | Desktop, ultra-wide, 6K | 150 and up |

Rules:

1. **The area decides, never the screen.** Each layout markup takes its
   class from its own drawn width: the slot its parent gives it. Top-level
   markup gets the width of the region the page is drawn in. A page in a
   720 px inspector on a 6K monitor is `medium`.
2. **The parent decides the slot.** A parent sets each child's width from
   its own width and its props (`cols`, `weight@1`, `span@1`), never from
   the child's content. Classes resolve top-down in one pass, and nothing
   loops. This is the restriction CSS puts on container queries.
3. **Blocks have no class.** A decoration on a block is resolved by the
   layout markup that holds it.
4. **Kinds say what they do when small.** `split@1` stacks below
   `expanded`. A `grid@1` with more columns than fit drops to the largest
   count that does.
5. **Fallback, mobile first.** Take the value of the largest class the
   server sent at or below the markup's class; if none, the smallest
   sent. `{"compact": 1, "expanded": 3}` gives 1 on `slim` and `medium`,
   3 on `wide`. Unknown class names are ignored. A prop may also be a
   plain value, which applies to every class.
6. **Content width.** Above `wide` the client caps content width itself
   (about 1280-1440 px, or 160 terminal columns).
7. The server never learns a class.

Example, a 1400 px region:

```
split@1                       1400 px  wide
├─ stack@1 (weight 3)         1050 px  expanded
│   └─ grid@1                 1050 px  expanded  cols {compact:1, expanded:3} → 3
│       └─ stack@1 in a cell   350 px  slim      axis {slim:column, medium:row} → column
└─ section "About"             350 px  slim
    └─ grid@1                  350 px  slim      cols {slim:1, compact:2} → 1
```

The same page in a 720 px inspector: the split stacks, every part is
`medium`, the first grid gets 1 column and the second 2.

### 6.2 rela survey

A read-only pass over rela's Vue interface (2026-12-05). Forms, lists
and configure screens fit with small changes. Record page, document page
and timeline do not fit. The gaps, most frequent first, and the answer
this note proposes:

| Gap | Where | Proposed answer |
|---|---|---|
| Pixel widths everywhere | Most views, `styles/tokens.css` | Client concern. Size classes replace most breakpoints. |
| Sticky headers | Tables, swimlanes, timeline | Client default: a lens may stick the heading of labelled markup while its range scrolls. No wire field. |
| Different content by width: secondary table columns hidden, rows become cards, mobile action set | `EntityDetail.vue`, `DashboardView.vue` | Hiding stays forbidden. Open question 2. Rows to cards is a renderer choice for a table kind. |
| Panel inline, slide-over or full screen by width | `RlAppShell.vue`, `PageView.vue` | Regions; the client picks the mode. Open question 3. |
| Overlapping elements: timeline bars, comment overlays | `GanttView.vue`, `BlockCommentOverlay.vue` | A lens such as `timeline@1`, not layout markup. |
| Reordering on mobile | `DocumentView.vue` | Drop it. Block order rules. |
| User-resizable sidebar | `RlResizer.vue` | Client-local preference. Not on the wire. |

## 7. Open questions

1. Should a manifest mark a markup kind as layout, so a validator can
   warn about an unlabelled lane? Or is a warning on any unlabelled
   markup of a non-layout vocabulary enough?
2. How does a server mark content that may fold away on small screens,
   such as secondary table columns? A decoration like `minor@1` that
   lets a client collapse it behind a disclosure, never remove it?
3. Can a page ask its region for full width, for example a board that
   should slide over rather than sit inline beside a list?
