# Design: text selection and marks

Status: accepted by Jeroen on 2026-12-07, before the design review (see
the end). It adds a `select` gesture (6.4), a `marks` member on blocks
(3.1) and a `mark` scope level (6.2), for comments on part of a block
(halyard-components story `w-thread-anchored-comment`).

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

- **`select` gesture.** The user selects text inside one block. The
  submit carries `values.quote`, `values.prefix` and `values.suffix`:
  displayed text, not offsets. A web or Swift client renders Markdown
  and cannot map a selection back to source offsets reliably; the server
  can, because it owns the source. A manifest may define more values for
  its type, such as the index of a picture.
- **`marks` on a block.** `[{id, start, end, label}]`: code point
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
| A client leaks text the user did not choose to send. | The client fills `select` values only from the one block the selection lies in, and only when the user activates the action's control. Selecting alone sends nothing. |
| A hostile or buggy quote, prefix or suffix (huge, control characters, Markdown, U+2028). | The core bounds them: quote 1 to 1000 code points, prefix and suffix at most 32. The server treats them as untrusted input like any value (15) and checks the quote is in the block's text. |
| A mark with a bad range (negative, past the end, reversed, not an integer) crashes a client or splits a surrogate pair. | A client ignores such a mark. Offsets are code points, so no client can split a UTF-16 pair or a UTF-8 sequence when it converts. Tests cover each case. |
| Many marks or many overlaps slow a client down. | A client draws at most 256 marks per block and ignores the rest. Drawing is linear in text length plus marks. |
| A mark id equal to a block or markup id redirects an action to another subject. | Ids are unique among blocks, markup and marks; a duplicate makes the page invalid (`duplicate_id`). |
| A mark label carries markup or terminal escapes. | `label` is plain text; terminal clients strip control characters as for all text. |
| A mark hides text or a link, or steals its click. | A mark only adds a background or underline. A link inside a mark keeps its own click. |
| A mark action runs on a comment the user may not touch. | Submit actions on marks fail closed: the block's class must list them. The server re-checks every submit for the mark subject (7.1, 15). |

Residual risks: the server decides what the quote anchors to; a server
bug can attach a comment to the wrong passage. A client cannot detect it.

## 4. Per client

- Web: a floating button with the action label over a selection within
  one block whose class lists a `select` action. `<mark>` highlights; a
  click runs the mark action or offers a menu where marks overlap. The
  block menu lists the marks.
- Swift: highlights are tappable spans. SwiftUI `Text` reports no
  selection, so v1 sends `select` through the twin only.
- Terminal: marks underlined in the text; the block menu lists them;
  `select` through the twin.
- Accessibility: each mark is in its block's menu under its label. The
  floating button does not take focus.

## 5. Review

(Filled in after the design review.)
