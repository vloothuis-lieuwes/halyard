# Design: text selection and marks

Status: accepted by Jeroen on 2026-12-07, then changed after one design
review (see the end). It adds a `quote` gesture (6.4), a `marks` member
on blocks (3.1) and a `mark` scope level (6.2), for comments on part of a
block (halyard-components story `w-thread-anchored-comment`).

## 1. Problem

A client can send values only from inputs, drags and drops. It cannot
tell the server which passage of a block the user means, and the server
cannot show the client where earlier comments sit in a block's text.

Rela does this today: the browser sends the selected text as the user
saw it, with some text before and after it. The server finds it in the
source, stores it, and on every read returns source offsets for each
comment. The client marks the source before it renders it. Images and
diagrams anchor on their whole source text. Rela has no point anchors.

## 2. Design

- **`quote` gesture.** The user selects text inside one block. The
  submit carries `values.quote`, `values.prefix` and `values.suffix`:
  displayed text, not offsets. A web or Swift client renders Markdown
  and cannot map a selection back to source offsets reliably; the server
  can, because it owns the source. A manifest may define more values for
  its type, such as the index of a picture.
- **`marks` on a block.** `[{id, start, end, label, class}]`: code point
  offsets into the block's `text` prop, which is the source. The server
  resolves anchors, so clients never match text.
- **`mark` scope level.** Actions on marks, with the mark id as subject,
  so a mark can open its thread or be resolved like any other subject.
- **Detached anchors.** The server finds each anchor again on every
  read. One it cannot find gets no mark; the thread shows it as detached.

Rejected:

- Client offsets in the submit: they depend on the renderer.
- Markup for highlights: markup covers whole blocks, and markup with the
  same parent may not overlap.
- Point or region anchors on images: rela has none, and a picture in
  Markdown anchors on its source text as a whole.
- A decoration for highlights: decorations carry no actions.

## 3. Threat model

Assets: the text of blocks the user may read; comments and their
threads; the user's intent (what they meant to comment on).

| Threat | Mitigation |
|---|---|
| A client leaks text the user did not choose to send. | The client fills `quote` values only from the one block the selection lies in, and only when the user activates the action's control. Selecting alone sends nothing. |
| A hostile or buggy quote, prefix or suffix (huge, control characters, Markdown, U+2028). | The core bounds them: quote 1 to 1000 code points, prefix and suffix at most 32. The server treats them as untrusted input like any value (15). The library check (`Check` in Go, the same in the other libraries) refuses values out of bounds or of the wrong type; finding the quote in the block's text is the application server's own work. Vectors cover U+2028, U+0085, ESC and Markdown in quotes. |
| A mark with a bad range (negative, past the end, reversed, not an integer) crashes a client or splits a surrogate pair. | A client ignores such a mark. Offsets are code points, so no client can split a UTF-16 pair or a UTF-8 sequence when it converts. Tests cover each case. |
| Many marks or many overlaps slow a client down. | A client draws at most 256 marks per block and ignores the rest. Every client splits the text in one sweep over the mark ends, so drawing is linear in text length plus marks, with at most 513 runs; a run's title names only its first mark. Worst-case tests in Go, TS and Swift check time and output size. |
| A mark id equal to a block or markup id redirects an action to another subject. | Ids are unique among blocks, markup and marks; a duplicate makes the page invalid (`duplicate_id`). |
| A mark label carries markup or terminal escapes, or leaks hidden source. | `label` is required plain text of 1 to 256 code points; it never defaults to the covered source. The terminal cleans it and moves offsets for the characters cleaning removes (tested). |
| A mark hides text or a link, or steals its click. | A mark only adds a background or underline. A link inside a mark keeps its own click. |
| A mark action runs on a comment the user may not touch. | Submit actions on marks fail closed: the mark's own class must list them. The server re-checks every submit for the mark subject (7.1, 15). |

Residual risks: the server decides what the quote anchors to; a server
bug can attach a comment to the wrong passage. A client cannot detect it.
The library check bounds a quote but does not find it: an application
that stores a quote without finding it in text the user may read breaks
6.4. On the web, the twin sends the text selection kept from before its
menu opened; if the text changes while the menu is open, the server's
`touches` precondition refuses it as `stale`, but only when the server
set `touches`.

## 4. Per client

- Web: a floating button with the action label over a selection within
  one block whose class lists a `quote` action. `<mark>` highlights; a
  click runs the mark action or offers a menu where marks overlap. The
  block menu lists the marks.
- Swift: highlights are tappable spans. SwiftUI `Text` reports no
  selection, so v1 sends `quote` through the twin only.
- Terminal: marks underlined in the text; the block menu lists them;
  `quote` through the twin.
- Accessibility: each mark is in its block's menu under its label. The
  floating button does not take focus.

## 5. Review

One design review found these, now in the spec:

- `select` clashed with the class member `select` and bulk selection
  (6.8). The gesture is `quote`; selecting text never changes the bulk
  selection.
- A label that defaults to the covered text would show raw source, such
  as hidden HTML comments. `label` is required and bounded.
- Mark submits checked against the block's class would offer Resolve on
  every comment. A mark has its own `class`.
- Counting rules: code points, a lone surrogate counts as one, the first
  256 entries, non-list `marks` reads as absent, malformed entries. All
  have vectors except the lone surrogate, which some JSON decoders refuse;
  Go and TS unit tests cover it.
- The quote may be matched against changed text. A server gives the
  action `touches` so a stale text is refused; finding the passage is
  the server's own logic and tolerates white space.
- Missed places: id uniqueness on blocks and markup, vocabulary kind
  subjects, `focus`, problems on a mark, `{props.x}` on a mark,
  optimistic changes, and prefetch, which now covers marks.
- Accessibility: every kept mark is in the block menu, even without
  actions; a twin keeps the text selection from before its menu opened.

Kept as proposed: mark ids unique on the page (a duplicate makes the
page invalid), no cap (Halyard is pre-v1), and the core reads `text`
only to bound offsets; a server sends marks only where `text` is the
shown text.
