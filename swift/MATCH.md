# Match keys and moves between pages

Status: `match` is in the spec (core 4.5), following the reviewed proposal
(match.md), with a `pair` function and vectors in Go, TypeScript, Elixir and
Swift. HalyardUI ships the zoom variant of section 6 and the
in-page animation. This file keeps the design, the threat model and what the
spike found, including the overlay variant that was tried and not shipped.

## 1. Goal

When the user opens a page, a block on the old page moves into the item on
the new page that matches it, as Keynote's "magic move" does. Back does the
reverse. Within one live page, blocks that are inserted, moved or removed
animate in place.

## 2. Proposed wire change (spike history)

Superseded by spec 4.5; kept as the spike tried it.

An optional member `match` on blocks, markup and the page.

```json
{"id": "T-4", "type": "tasks.task@1", "label": "Try magic move", "match": "task:T-4"}
```

- `match` is an opaque string of at most 128 bytes. Clients compare it for
  equality, byte for byte, and read nothing else from it.
- Across pages, a block or markup entry pairs only with one of the same
  `match`. Ids never pair across pages.
- Within one page, items pair by `match`, else by `id`.
- A `match` used twice on one page is ignored for all its items. A longer
  one is ignored too.
- The page's `match` says which item the page as a whole stands for. The
  spike does not use it yet.
- Keys pair only between pages of the same server and user.
- Clients may ignore `match`. It never carries information the user needs.
- The wire carries no durations, curves or other timing.

Client rules:

- No animation for a `gone` page, or when reduced motion is on.
- When the next page is slow, or the matching item is not on screen, the
  client switches pages without the move.
- Items move whole. Their content is not split or morphed piece by piece.

## 3. Threat model (spike history)

Superseded by the threat model in spec 4.5 and 15, and in section 7 below.

`match` comes from the server, which the client already trusts for content.
The risks are cost, misleading motion, and leaks.

| Threat | Mitigation |
|---|---|
| A long or repeated `match` costs memory or CPU. | Keys over 128 bytes are ignored. Pairing is a dictionary lookup per item. Frames are kept only for items with a key and are dropped with the page. |
| Duplicate keys make an item fly to the wrong place. | A key used twice on a page is ignored on that page. |
| A move suggests that two items are the same when they are not. | Only the server sets keys, and it already controls both pages. Each item draws its own content, so the move shows no data the page does not have. |
| A key leaks data, for example in logs or to other users. | Keys are never shown, logged or sent anywhere. They live in memory for one app session and one server. They are dropped when the app shell reloads. |
| A slow page leaves a stale overlay on screen. | A move waits at most 0.6 seconds for its target, then gives up. The overlay holds only the two items, never a whole page. |
| Motion harms users who are sensitive to it. | Reduced motion turns all moves off. |
| A move hides a refusal or a `gone` page. | `gone` never animates. A move never covers problem banners: it lasts under half a second. |

No new data crosses the network except the key, which the server already
knows. Nothing is persisted.

## 4. Design review

| Question | Decision |
|---|---|
| Key on the item or on the action that opens a page? | On the item. A page can be reached in many ways, and items on a live page need pairing too. |
| Pair across pages by `id`? | No. Ids are unique within a page only, so `T-4` on two pages may be different things. |
| Who decides timing? | The client, for its platform. A TUI may not animate at all. |
| SwiftUI tool for moves across screens? | A custom overlay at the app root. `matchedGeometryEffect` works only inside one view tree, and the iOS 18 zoom transition grows a cell into the whole screen, not into one item. |
| SwiftUI tool for moves within a page? | Stable row identity (`match`, else `id`) and an animation on page change. |
| Interactive swipe back? | Not in the spike. Pages pushed by the app hide the system back button so pop can be animated. |

## 5. Findings

Tried in the iPhone 18 Pro Simulator (iOS 27.2) against `go/cmd/halyard-demo`.
The demo sends `match: "task:<id>"` on task blocks, on the board and on each
task's page, and moves a task between lanes every few seconds.

What works:

- Open: the tapped board row flies into the matching header card of the task
  page, about 0.45 s. The new page appears at once and the header stays empty
  until the row lands.
- Back: the header flies back into its row on the board, also when the row
  is in another lane than when the page was opened.
- Within the board, a live move between lanes, an insert (Add task) and a
  removal animate in place. Rows keep their identity by `match`, else `id`.
- Reduced motion turns both kinds of motion off. A slow page (over 0.6 s)
  or a target off screen gives a plain switch.

What does not, or not yet:

- The system's slide is gone for pages opened with a move, and so is the
  interactive swipe back. The app hides the system back button there.
- `NavigationStack` ignores `disablesAnimations` when it pops. The spike
  turns off UIKit animations for 100 ms around the pop, which is a hack.
- Going back, the target row can flash for one frame before it is hidden,
  because the move waits up to 150 ms for the board to report the row again.
- The moving item is drawn twice, old and new, and cross-fades. Content does
  not morph piece by piece, as the design intends.
- The page's own `match` is not used yet.
- Frames of visited pages are kept until the shell reloads. They are small,
  but the store grows with every page visited.

Recording: `magic-move.mp4` and `magic-move-frames.png` in the session notes
folder, not in the repository.

## 6. Zoom variant

`HalyardApp(moves: .zoom)` uses the system zoom transition (iOS 18:
`matchedTransitionSource` on every item with a usable key,
`navigationTransition(.zoom)` on a page opened from one). The example app
switches with `HALYARD_MOVES=zoom`. The same keys pair the same items. On
iOS 17 it falls back to the system slide.

Tried in the same Simulator (`magic-move-zoom.mp4`, stills
`magic-move-zoom-*.png` in the notes folder):

| Case | Overlay | Zoom |
|---|---|---|
| Open | The row flies into the page's header card. | The row grows into the whole page, which fades in over it. There is no item-to-item move: the header is not a target. |
| Back button | The header flies back into the row. Needs a custom back button and a UIKit hack. | The page shrinks back into the row. System back button. |
| Swipe back | Not available. | Interactive: the page follows the finger and shrinks into the row; cancelling works. |
| Row moved lanes while the page was open | Flies to the row's new place once the board reports it (within 150 ms), else the old one. | Shrinks into the row's old place, then the row slides to its new lane as the board catches up. |
| Row off screen | Plain switch. | Not tried: the demo board fits on one screen. Apple documents a fallback to a plain transition. |
| Reduced motion | Off. | The system handles it (cross-fade). |
| Live moves on the same page | Same code in both. | Same. |

Threat model: no change. The zoom uses the same keys, in a SwiftUI
namespace in memory. It keeps no frames of its own.

The zoom is less code (about 40 lines against 250) and keeps every system
gesture, but it cannot move an item into an item. The overlay does what the
design asks but fights the navigation stack.

## 7. What shipped

Sections 2 and 3 describe the spike. The spec (core 4.5) follows the
reviewed proposal instead: no page-level `match`; a key is 1 to 128
printable ASCII characters; a value that is not a string reads as absent;
pairing has two steps, and ids pair only within one page and only when both
items have no key or the same well-formed key; server rules forbid one key
for two things. The threat model is in spec 4.5 and 15, plus the demo's new
write path below.

- Every runtime keeps `match` as a raw JSON value, so a bad value never fails
  a page, and has a `pair` function that passes the `pair` vectors. Pairing
  the largest page within the limits (100,000 blocks with 128-character
  keys) takes about 2 s in a release build of Swift, 11 s in a debug build.
- HalyardUI, between pages: the system zoom (iOS 18). A block row or markup
  header with a usable key is a zoom source, named by its page's path and
  key, compared byte for byte. Keys on screens with other paths therefore do
  not pair. The navigator records which item opened each screen; back and
  swipe back reverse the zoom. A page that is gone or forbidden loses its
  record, so it does not zoom back. Region pages are not sources. Before
  iOS 18, and on macOS, the push is the usual one. The zoom grows the row
  into the whole page; it does not move it into the matching item.
- HalyardUI, within a page: rows inside markup keep their identity across
  frames by id and usable key together, and the list animates each new
  frame; off with reduced motion. An id change is drawn as a removal and an
  insertion, so focus and menus never move to another id. Loose top-level
  blocks and markup headers are keyed by id.
- Not implemented in HalyardUI: dropping pairing state on a credential
  change, because the app cannot see the token change. An app that changes
  user or server creates a new `HalyardApp`, which starts with no state.
- Not shipped: the overlay variant (section 5). It needs its own back button,
  loses swipe back, and fights the navigation stack, which since the
  navigator (spec 10.1) is driven from the stack of screens.
- The demo server sends `match: "task:<id>"` on task blocks on the board and
  on each task page. It offers a "Delete" block action on the board, which
  goes through the server's submit check (tested: it works on the board and
  is refused on a task page). Its chaos also moves tasks between lanes, so a
  live page shows inserts, moves and removals.

## 8. Showcase demo

Two demo screens show moves on richer content:

- **Gallery.** Cards with a thumbnail and the title below it. Opening one
  zooms into a poster: a large picture with the title on top.
- **Stories.** Plain titles. Opening one zooms into a page whose title is
  set large, in display type, with a slowly shifting colour.

Design:

- The tasks vocabulary gains `poster@1` (`subtitle`, `palette`, `symbol`,
  `size`) and `headline@1` (`kicker`, `palette`, `size`). `size` is
  `card` or `hero` for posters and `line` or `display` for headlines, so one
  type draws both ends of a move. The title is the block's label.
- The pictures are drawn by the client: a gradient from a named palette and
  an SF Symbol. `palette` and `symbol` are enums in the manifest. The server
  sends no image URLs or image data.
- The example app registers a view for each type; other clients draw them
  with the generic view, as a label and fields. A client without the types
  in its caps gets `entry@1` blocks.
- Each item carries `match: "poster:<id>"` or `"story:<id>"` on the list and
  on its page, so the zoom pairs them.

Threat model:

| Threat | Mitigation |
|---|---|
| Images track the user or load hostile content. | No remote images. The art is a gradient and an SF Symbol chosen from enums the manifest lists; any other value decodes to the default. |
| Text from the server is shown as markup. | Titles and subtitles are shown with `Text(verbatim:)`. |
| The colour shift harms users sensitive to motion. | It stops when reduced motion is on, and it changes hue only, slowly, with no flashing. |
| New write paths. | None: the new pages have no submit actions. |

Design review: decided with Jeroen in chat that the demo should show a card
to poster move and a title to display-type move. Drawing art on the client
instead of loading images was chosen to keep the demo free of network
images; real vocabularies that need photos would add an image type with
its own threat model.

Small motion on top of the zoom, in the example app only: a card or story row shrinks
while pressed, and the title and the line above it rise into place after the
zoom. Both are off with reduced motion. A press runs the block's own open
action, as a tap on the row does, so there is no new input or write path.

Posters also carry the `parallax@1` decoration: the symbol shifts at most
18 points while the page scrolls, and not at all with reduced motion. The
decoration has no props, so the server can only turn it on or off.
