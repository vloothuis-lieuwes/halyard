# Agent notes

- Halyard is server-driven UI. Do not design for offline use: a client
  without its server has nothing to show. Never trade design simplicity for
  offline support.

## Designing types

Halyard breaks an application's visual design into abstract components.
The server reasons in those terms; clients add platform conventions around
the meaning it sends. These are guidelines, not rules: when both answers
are defensible, pick one and write down why.

- **Block:** the information model of one visual item. Its props are the
  facts without which the item makes no sense.
- **Decoration:** presentation. A client may ignore it and lose no
  information: background, emphasis, colour, icons, size.
- **Lens:** how a user is expected to interact with a set of blocks. It
  mixes meaning and presentation; that is fine.
- **Removal test:** without the prop, is the item wrong or meaningless?
  Then it belongs to the block. Only less vivid? Then it is presentation.
- **Reuse test:** an effect that fits many kinds of item is a decoration.
  A prop that only makes sense on one block belongs to that block.
- **Cost:** a change to a block's shape needs updated clients. A new
  decoration works anywhere and is ignored where unknown.
- **Platform test:** a prop every client needs (web, terminal, mobile)
  belongs to the block or to core. A prop only some clients use is a
  decoration.
- **Meaning, not looks:** say what a value is and let the client pick the
  native form. A field kind says "web address", not "link"; a chart says
  "trend" or "parts of a whole", not "line" or "pie".
- **Names:** name a type after what it is, not where it is drawn. A type
  named after one screen (menu item, page header) has presentation leaked
  into it. An item keeps its type on a board, in a list and on its own
  page.
- **Destinations:** paths and addresses belong in actions, not in props.
- **Tone:** usually decorative, since the state is already in a field. It
  is information only where nothing else states that state.
- **Interaction state** (open tab, collapsed group): core when every
  client needs it. The server suggests the initial state; the user's
  choice is client state.
- **Layout:** which children belong together is structure, so markup.
  Their arrangement (axis, columns, spans, weights) is presentation.
  - As props of layout markup kinds: negotiated as a type, so the server
    knows the client draws it, but each new arrangement is a new type.
  - As decorations: reusable on any markup and safe to ignore, but the
    server cannot count on it.
  - Choose per case.
