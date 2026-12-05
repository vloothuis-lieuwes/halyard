# Design: layout markup, layout decorations and size classes

Status: accepted after one design review (section 6 below). It builds
sections 4, 4.1, 4.2 and 5 of `notes/layout-control.md`. The note's open
questions (its section 6) stay open. Section 5 below lists the smallest
choices this change makes where it had to.

## 1. Problem

A server can group content and pick a lens, but cannot say "these cards
side by side" or "this column twice as wide" without a vocabulary lens for
each screen. The note agreed to give the server control over grouping,
slot choice and relative weight, never over sizes, pixels or order.

## 2. Terms

- **Layout markup**: markup without a label. It groups children for
  layout only.
- **Layout kind**: a markup kind whose meaning is a layout: `stack@1`,
  `grid@1` and `split@1` in `halyard-components`.
- **Size class**: `slim`, `compact`, `medium`, `expanded` or `wide`
  (note 6.1). Each layout markup takes it from the width it is drawn at.
  The server never learns it.

## 3. Decisions

1. **Core: the label decides.** Markup whose `label` is absent or `""`
   is layout. Any other string, spaces included, is a label; nobody
   trims it. A markup `label` no longer
   defaults to the id. Block labels keep their default.
2. **Outline.** Layout markup prints no line. Its children print at the
   parent's depth, in tree order.
3. **Accessibility.** Layout markup is not a group, not a landmark and has
   no accessible name. Reading and focus order is block order.
4. **Actions.** A markup-level action never applies to layout markup, and
   layout markup is never a drop target. A server MUST NOT offer either.
   A client ignores them.
5. **No chrome.** Layout markup draws no border or background of its own.
   Chrome comes only from decorations such as `surface@1`.
6. **Bounds in the vocabulary.** The manifest format has no ranges. The
   `halyard-components` vocabulary sets them: every count and weight is
   1 to 12, a client reads other values as 1, and clamps `span@1` to the
   grid's columns. Manifest `min`/`max` is a follow-up (section 5).
7. **Vocabulary.** `halyard-components` adds `stack@1`, `grid@1`,
   `split@1` (markup), `span@1` and `weight@1` (decorations), and structs
   `cols` and `axes` with one member per size class.
   `appliesTo` cannot name a parent kind, so a vocabulary rule makes a
   client drop `span@1` and `weight@1` on items whose parent is not the
   right layout kind.

## 4. Threat model

Assets: the user's ability to read and operate every page (screen reader,
keyboard, terminal), the client's memory and CPU, and the integrity of
what the user sees versus what the server means.

Attacker: a buggy or hostile server or provider that builds pages, and
anyone who can put text into a page (user data in labels or props).

| # | Threat | Impact | Mitigation | Residual |
|---|---|---|---|---|
| T1 | Huge layout props, such as `cols: 1000000` or `grow: 1e308`. | Client allocates or loops per column; layout math overflows. | The vocabulary bounds every count and weight to 1..12; a client reads other values as 1 and clamps before it sizes anything. Props are integers, so `1e308` fails to decode. | The components resolvers (`resolveClass`, `ResolveClass`) bound counts and are tested with huge, fractional and wrong-type values. No renderer sizes from them yet: web draws the compact form, TUI and Swift draw children in order. Manifest `min`/`max` would move the check into generated decoders. |
| T2 | Deep nesting of layout markup to rebuild a box tree. | Stack depth and layout cost in renderers. | The tree is bounded by the page size already (one node per markup). Renderers that recurse use the same limits as for any markup. Servers SHOULD NOT nest layout markup more than 4 deep; a client MAY draw deeper layout as a plain stack. | Large pages stay as expensive as today. |
| T3 | Visual order differs from reading order. | WCAG 1.3.2 and 2.4.3 fail; a user acts on the wrong item. | No layout prop or decoration may reorder. Renderers place children in tree order; grids fill row by row. | A native layout engine that reflows differently; covered by the renderer rule. |
| T4 | Layout hides content (zero weight, zero columns, narrow-only hints). | User cannot see or reach data the server meant to show. | `min` is 1 for every count and weight. No hide prop exists. Hiding is a server decision made by sending a different page. | None known. |
| T5 | Spoofing via unlabelled markup that carries actions. | A control with no accessible name; a drop target the user cannot name. | Unlabelled markup carries no actions and is never a drop target (core rule, enforced by clients ignoring them). | A server could still label layout markup to give it actions; it then shows in the outline, which is correct. |
| T6 | Forgotten label on a lane hides the lane heading. | Outline and screen readers lose a heading. | Not a security issue: content stays visible. A validator warning is an open question (note 6.1). | Authors must label meaningful markup. |
| T7 | Style injection through layout props. | XSS or CSS injection on the web. | Layout props are integers and enums only. No string reaches a style engine. | None known. |
| T9 | A blank label such as `" "` on markup. | An outline line and a group with a blank name. | Treated as a label, by exact string test, so all clients agree. Content stays visible. | A blank accessible name; authors must not send one. |
| T10 | Selector `parent` shifts when a server wraps blocks in layout markup. | A `parent` selector stops matching (under-application). It never over-applies: the server re-checks every submit (7.1). | Documented; servers target by class or type. | Lost actions until the server fixes its selectors. |
| T8 | Server learns the size class (fingerprinting, page variation by device). | Privacy leak; pages that differ by client and break 400% zoom reflow. | The class is chosen by the client and never sent. Size classes are only in props, read on the client. | A server can still vary pages by User-Agent, as today. |

## 5. Smallest choices

- **Plain values for size-class props.** Note 6.1 allows a plain value
  for every class. The manifest format has no union types, so the
  manifest declares the object form, and the vocabulary's own resolver
  (web and Go) also accepts a plain value from the raw props. Generic
  strict checking reports a plain value as a `type` problem until the
  manifest gains unions.
- **Axis.** Moved from the core to `stack@1` props (note decision).
- **Bounds.** In the vocabulary, not the manifest (decision 6). Adding
  `min`/`max` to the manifest format touches four decoders, the
  validators, code generation and the compatibility rules; it is a
  follow-up.
- **Strict checking.** Not extended to flag markup actions that match
  only layout markup.
- **Web rendering.** The web client draws the layout kinds in their compact
  form only. Wide drawing is a follow-up.
- **Selector `parent` and layout markup.** A block inside a grid inside a
  lane has the grid as its parent in the tree. Selectors keep that rule.
  Servers that target actions by lane should target the class or type.
- **Patches.** Layout markup is markup, so changing it is structural
  (core 9). Note 6.3 stays open.
- **Manifest marking of layout kinds.** Not added (note 6.1).

## 6. Review

One review found nine points; all were taken:

1. Core 13 itself now says layout markup prints no line, for any kind.
2. The label test is exact: absent or `""` only (T9).
3. One struct, `cols`, with fixed bounds in the vocabulary; an absent
   struct reads as 1.
4. Manifest `min`/`max` was dropped for vocabulary bounds (decision 6).
5. Core 6.2 and 6.4 exclude layout markup before matching.
6. `span@1` and `weight@1` parents are a vocabulary rule; spans clamp to
   the grid's columns.
7. A depth of 4 is the stated limit (T2).
8. Empty layout markup is valid and draws nothing (core 4.6).
9. The selector shift is T10.
