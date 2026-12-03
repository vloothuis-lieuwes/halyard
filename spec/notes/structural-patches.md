# Structural patches: edit frames

Status: accepted after design review. Target: core 2.x, additive.

## Problem

A `patch` frame (section 9) can only replace blocks, markup and classes in
place. It cannot add, remove or reorder anything. The most common board
changes are structural: create a card, delete a card, move a card. Every
confirmed drop is a move. So each of these sends a whole `page` frame to
every client that watches the page.

## Goals

- Send create, delete and move of blocks and markup as small frames.
- A 2.0 client keeps working exactly as today, with no extra requests.
- The client and the server get the same page: equal as JSON values.
- No new tree semantics: reuse sections 4.3 and 4.4.

Non-goals: changing links, actions, title or other page members in place;
client-sent operations.

## Design

### Negotiation

The core reserves the type name `edit@1`. A client that applies edit frames
lists `edit@1` in its caps (section 18.2). A server sends an edit frame only
on a stream whose caps hold `edit@1`. It never sends one otherwise.

- A 2.0 client does not send `edit@1`, so it never sees an edit frame. It
  gets `page` frames as today.
- A 2.0 server ignores names it does not know (18.2), so a new client gets
  `page` frames from it.
- Caps are already parsed once per stream and used for every frame
  (18.3). No new query parameter and no new server state.
- Section 14 says versions are the only axis for changes a reader must
  understand. `edit@1` is a versioned type name; a later incompatible edit
  format is `edit@2`.

`edit` is not a vocabulary type. It is not in the catalog, and no manifest
may use the name `edit`.

### Wire format

A frame member `edit`, with `base` as for `patch`:

```json
{"position": "p43", "base": "p42",
 "edit": {
   "ops": [{"op": "move", "id": "TKT-1", "into": "lane:done", "after": "TKT-7"}],
   "blocks": [{"id": "TKT-1", "type": "entry@1", "label": "Fix login", "class": "c1"}],
   "markup": [],
   "classes": {}
 }}
```

`edit.ops` is a list of tree operations. `edit.blocks`, `edit.markup` and
`edit.classes` work as in `patch` and apply after the ops.

| Op | Members | Effect |
|---|---|---|
| `insert` | `block` or `markup` (exactly one), `into`, `after` | Adds a new node. A markup node is added empty. |
| `remove` | `id` | Removes the node with its whole subtree. |
| `move` | `id`, `into`, `after` | Moves the node, with its subtree, to a new place. |

Placement:

- `into`: the id of the markup node that receives the node. Absent or
  empty: the root.
- `after`: the id of a child of `into`, a block or markup. The node goes
  right after it. Absent or empty: the node becomes the first child.

Blocks and markup share one id space (sections 3 and 4), so `after` can name
either.

### Applying an edit

A frame has exactly one of `page`, `patch`, `edit`, `reload` and `gone`. A
client that holds a page applies an edit frame as follows:

1. If `base` is absent or differs from the page's position: reload.
2. Build the tree (4.3).
3. Apply each op in order to the tree. "On the page" means after the
   earlier ops. Reload when an op does not apply:
   - the op name is unknown, or the op does not decode;
   - `insert` has neither or both of `block` and `markup`, or its id is
     already on the page;
   - `remove` or `move` names an id that is not on the page;
   - `move` first detaches the node. Then `into` must be a markup node on
     the page, and `after` a child of `into`. A node detached by `move` is
     not on the page, so `move` into its own subtree, or after itself,
     reloads.
   - `into` of `insert` is not a markup node on the page, or `after` is not
     a child of `into`.
4. Flatten the tree (4.4).
5. Apply `edit.blocks`, `edit.markup` and `edit.classes` as a `patch`,
   with its reload rules: an unknown id, or a markup entry whose `parent`,
   `start`, `end` or `at` differs from the flattened entry, means reload.
6. Set the position.

A frame whose `edit` member does not decode also means reload, so a
malformed or newer edit never breaks the stream.

The `parent`, `start`, `end` and `at` of a markup entry inside `insert`
are ignored; flattening sets them. A server SHOULD leave them out.

The ops edit the tree, never the flat lists. This is the primitive of the
optimistic `move` (6.7). The result is always a valid page: flattening a
tree gives a valid page, and step 5 cannot change structure.

Edits apply to the confirmed page (7.3), like any frame. A pending change
whose block or target an edit removed is skipped for display, as today.

### Diff rule

A server computes a frame from the old and new page. With `edit@1` in the
caps:

1. `patch` when the structure is unchanged, as today.
2. Else `edit` when everything outside blocks, markup and classes is equal,
   no class was removed, and applying the edit to the old page gives a page
   whose `blocks`, `markup` and `classes` equal those of the new page. This
   is the **verification rule**. Equality is JSON-value equality with an
   absent member equal to an empty list or map (section 9).
3. Else `page`.

Without `edit@1` the rule is unchanged: `patch` or `page`.

Normative level: a server MUST NOT send an edit that fails verification. A
server MAY send `page` instead of an edit at any time. Libraries follow the
algorithm below, and the vectors pin its ops; other servers may find ops
any way they like.

Verification makes the result independent of how a server finds its ops,
and catches pages that are not in flattened form. Flattening fixes the
markup order (parents before children, in walk order) and every `at`. A
server whose pages use another order fails verification and sends `page`.
It gets edits by building its pages in flattened form.

Because each edit is verified, the client's page at position P equals the
server's page at P. Later patches keep matching.

Submit outcomes still carry `page` frames: the server has no old page for
the client there.

#### Library algorithm

1. **Kind changes.** If an id is a block on one page and markup on the
   other, send `page`.
2. **Early removes.** Walk the old tree depth first. For each node whose id
   is not on the new page and whose subtree holds no id of the new page,
   emit `remove` and skip its subtree.
3. **Placement.** Walk the new tree depth first. A node is **placed** once
   this step has visited it. For each node, let `P` be its parent in the new
   tree and `S` its previous sibling there (absent when first). If the
   node is not in the working tree, emit `insert` (the new block, or the
   new markup entry without `parent`, `start`, `end` and `at`). Else, if its
   parent in the working tree is not `P`, or its nearest preceding placed
   sibling there is not `S`, emit `move`. Apply each op to the working tree
   as it is emitted, then mark the node placed.
4. **Late removes.** Walk the working tree depth first. Emit `remove` for
   each node whose id is not on the new page, and skip its subtree.
5. **Replacements.** Flatten the working tree. Each block and markup entry
   that differs from the new page's entry with the same id goes into
   `edit.blocks` or `edit.markup`, in new page order. Classes as in
   `patch`.
6. **Verify.** Apply the edit to the old page. If it does not apply, or
   the result differs from the new page, send `page`.

Step 3 visits parents before children and siblings in order, so `P` and
`S` are in place when used. Skipping unplaced siblings means nodes that
have not been visited yet, and nodes waiting for a late remove, cost
nothing. Moving the top card of a lane to another lane is one `move`.
Reversing three siblings is two.

## Composition with section 4

- **4.3 tree.** Ops act on tree nodes. `into` is a markup node, never a
  block, because blocks are leaves. Empty markup is a node like any other.
- **4.4 flattening.** Applied once, after all ops. Ops do not read the flat
  lists, so flattening once equals flattening after each op. Empty markup
  gets `at` from 4.4, and rebuilding the tree puts it back in the same
  place. The review checked this on 200,000 random trees with empty
  markup, ties and empty parents.
- **Ids.** One id space. `insert` of an id on the page reloads.
- **Links.** Not changed by edits. A link whose end an edit removed is
  ignored (section 5). If the new page drops that link, the pages differ
  outside blocks and markup, and the server sends `page`.
- **Actions.** Not changed. An action whose `target` names a removed id
  matches nothing, as today.

## Threat model

Assets: the user's view of the page (integrity), data the user may not see
(confidentiality), client and server availability.

Actors: the server, which decides what the user sees; the client; other
users whose changes cause frames; a broken or hostile peer.

| Threat | Mitigation |
|---|---|
| **Leak through ops.** A server computes one edit from a global change and sends it to every user. `after` or `into` names an item another user may not see, or an op reveals that a hidden item moved. | A server MUST compute an edit from the old and new page of that user, as for patches. Verification fails when an op names an id that is not on the user's page. Added to section 15. |
| **Leak through ordering.** An insert position hints at hidden neighbours. | Ops name only ids on the user's page. The resulting order is the new page's order, which the user sees anyway. |
| **Leak through caps.** Edit frames carry other data than page frames. | An edit is verified to produce exactly the new page. Caps choose the encoding of a frame, not its content (section 15). |
| **Divergence.** Client and server get different pages from one edit; the client shows wrong data. | One algorithm (tree, ops, 4.4), shared vectors, verification, and reload on any op that does not apply. |
| **2.0 clients.** An old client applies part of an edit, or reloads on each one. | Negotiated: an old client never receives an edit. |
| **Malformed or hostile frame.** Cycles, unknown or duplicate ids, wrong JSON types, huge op lists. | Every bad op, and an `edit` that does not decode, means reload: never a partial page and never a broken stream. The detach-first rule makes cycles impossible. Cost is at most ops times nodes; a client reloads when an edit has more ops than the page has nodes plus 64, and a server sends `page` instead (spec 9.1). TypeScript keeps ids in `Map`s or compares them as strings, never as object keys. |
| **Client-sent operations.** | Unchanged: the client sends only action ids. Edits flow from server to client only. |

## Spec changes

- Section 9: `edit` frames, the apply rules, and the diff rule with
  verification.
- Section 14: unknown ops make a client reload.
- Section 15: edits are per user.
- Section 18: the reserved caps name `edit@1`.
- Schema: `edit` and `op`; the frame `oneOf` gains an `edit` variant.
- Vectors: `frame.json` (each op, each reload case) and `diff.json` (cases
  with `edit: true`, expecting exact ops; runners also check that applying
  the frame gives the new page).
- Libraries: apply and diff in Go, TypeScript and Elixir. The Go and Elixir
  stream servers send edits when the caps hold `edit@1`. The clients do not
  add `edit@1` on their own, because a caller may apply frames with its own
  code. They export the name (`EditCap`, `EDIT_CAP`,
  `Halyard.Edits.cap/0`), and a caller that applies frames through the
  library lists it.

## Design review

A reviewer checked the first draft against the spec and the three
libraries, with fuzz tests on the Go tree code. Changes it led to:

- The first draft sent `reload: true` with each edit as the 2.0 fallback.
  The reviewer showed that this costs a 2.0 client one GET per frame, not
  per change, because a session stops reading the stream while it fetches.
  The server could not avoid it, because it could not tell clients apart.
  Replaced by negotiation through caps.
- The first placement rule compared with the previous sibling in the working
  tree, which counted unvisited nodes. Moving the top card of a four-card
  lane gave four moves. Fixed: compare with the nearest placed sibling.
- An id that changes between block and markup gave an edit that does not
  apply. Now a `page` frame.
- `edit` must decode leniently, or a malformed edit breaks the stream.
- Missing rules added: the `base` check, empty `after` equals absent,
  detach before placing, "on the page" means after earlier ops.
- Equality must treat absent as empty. Go's `nil` and `[]` marshal
  differently.

Considered and not taken: a structure-only edit that sends the full id
order and markup structure instead of ops. It needs no op algorithm, but it
costs O(page) ids per frame and tells the client less about what changed.

## Open questions

- Version string: whether this bumps the page `halyard` value to `2.1` is
  for the maintainer. Edit frames do not depend on it.
- Edits on submit outcomes. The outcome could carry an edit if the server
  kept the page the client last saw, but that page is not known.
- `edit.links` and class removal would turn more changes into edits, such
  as deleting a linked card. They are left for later.
- Unwrap (remove markup, keep its children) costs a `move` per child plus a
  `remove`.
