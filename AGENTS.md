# Agent notes

- Halyard is server-driven UI. Do not design for offline use: a client
  without its server has nothing to show. Never trade design simplicity for
  offline support.

## Designing types

Halyard breaks the visual design of an application into abstract
components. The server reasons in those terms. Each client adds its own
platform conventions around the meaning the server provides. These are
guidelines, not rules. Some questions can go either way, and both answers
can be defensible. Pick one and write down why.

**Blocks hold information.** A block type is the information model of one
visual item. Its props are the facts without which the item makes no
sense. To test a prop, remove it. If the item becomes wrong or
meaningless, the prop belongs to the block. If the item is only less
vivid or harder to scan, the prop is presentation.

**Decorations hold presentation.** A client may ignore a decoration and
lose no information. Examples are background, emphasis, colour, icons and
size.

**Weigh the cost of a change.**

- A change to a block's shape needs updated clients.
- A new decoration can apply to many kinds of item. A client that does
  not know it ignores it.
- So an effect that makes sense on many kinds of item, such as background
  styling, is probably a decoration. A prop that only makes sense on one
  block probably belongs to that block.

**Check the platforms.** A prop that every client needs (web, terminal,
mobile) probably belongs to the block or to core. A prop that only some
clients use is probably a decoration.

**Say what a value is, not how it looks.** The client then picks a native
form. Some examples:

- A field whose value is a web address says so through its kind. The
  client makes it a link.
- A chart says what its data is, such as a trend over time or parts of a
  whole. It does not say "line" or "pie".

**Name types after what they are, not where they are drawn.** A type
named after one screen, such as a menu item or a page header, is a sign
that presentation leaked into the type. The same item should keep its
type on a board, in a list and on its own page.

**Destinations belong in actions.** A path or address in a prop works
around the action model. Prefer an action.

**Some cases need a judgement.**

- **Tone** depends on context. It is often decorative, because the state
  it colours is already in a field. It is information only where nothing
  else states that state.
- **Lenses** are their own category. A lens defines how a user is
  expected to interact with a set of blocks, so it mixes meaning and
  presentation. That is fine.
- **Interaction state**, such as which tab is open or whether a group is
  collapsed, depends on context. When every client needs it, it probably
  belongs in core. The server suggests the initial state; the user's
  choice is client state.
- **Layout** is partly structure and partly presentation. Which children
  belong together is structure, so it is markup. How they are arranged
  (axis, columns, spans, weights) is presentation. As props of layout
  markup kinds, the arrangement is negotiated as a type, so the server
  knows the client draws it. As decorations, it is reusable on any markup
  and safe to ignore, but the server cannot count on it. Choose per case.
