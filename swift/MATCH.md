# Spike: match keys and magic move

Status: spike on branch `jv/magic-move-spike`. Not part of the spec. The
spec vectors are unchanged.

## 1. Goal

When the user opens a page, a block on the old page moves into the item on
the new page that matches it, as Keynote's "magic move" does. Back does the
reverse. Within one live page, blocks that are inserted, moved or removed
animate in place.

## 2. Proposed wire change

An optional member `match` on blocks, markup and the page.

```json
{"id": "T-4", "type": "task@1", "label": "Try magic move", "match": "task:T-4"}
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

## 3. Threat model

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
