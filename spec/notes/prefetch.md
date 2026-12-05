# Prefetch and partial pages

Status: stage 1 is implemented and is part of core 2.1 (10.3), which is
the rule where this note differs. Stage 2 is proposed and not implemented.
Revised after one design review (see the end).

## Problem

After a tap the client knows only the `to` path. It shows a spinner until
the page arrives, and it cannot move an item into a page it does not have
(`match.md`).

## Goals

- The server says which navigation may be fetched early.
- The client decides whether and when to do so.
- Later: the client can ask for only the top of a page.

Non-goals: prefetching submits or query forms, caching pages across app
runs, and preview data inside the current page.

## Stage 1: permission to prefetch

### Members

| Where | Member | Meaning |
|---|---|---|
| Action | `prefetch` | Boolean, default `false`. The client MAY fetch the filled `to` before the user chooses the action. |
| Shell `nav` entry | `prefetch` | The same for its `path`. |

The member counts only on an action of kind `open` with an empty or absent
`form`. Otherwise the client ignores it.

The default is `false` so that the client fails closed, as with classes
(core 6.3). To allow it for some blocks only, the server targets the action
with a selector (6.2). Gesture actions never count.

A path may be prefetched when a `nav` entry, or at least one offered action
(6.3, 6.6) on a subject, gives exactly that string and has `prefetch: true`.
Another action with `false` for the same path does not veto it.

A page request already MUST NOT change data (core 11), so a prefetch cannot
mark anything as read or done. `prefetch` says that the server accepts the
extra load and the extra entry in its access records.

### Request

A prefetch is a page request with `prefetch=1` in the query. The server
MUST authorize it and build the page exactly as without it. It MAY use the
marker for logs, metrics and priority. It MAY refuse a prefetch with 429 or
503 before it builds the page. It SHOULD count prefetches against a separate,
smaller rate limit, and SHOULD NOT extend a session because of one. The
marker is a hint from the client and grants nothing.

A client does not open a stream for a prefetched page.

### Client rules

Using a prefetch:

- A client MAY ignore `prefetch`.
- It SHOULD prefetch on a sign of intent, such as touch-down, hover or
  keyboard focus, and not for every item on screen.
- It limits requests in flight, and cancels one the user moved away from.
- It follows a path only under the path rules of navigation (core 10.1).
- A failed prefetch shows nothing. After 429 or 503 the client stops
  prefetching for a while, following `Retry-After`.

Holding the answer:

- In memory only, for the same path and caps, for at most 30 seconds from
  when the request was **sent**.
- The client drops held pages and cancels requests in flight, discarding
  late answers: when a submit is sent and again at its outcome; on a
  `reload` or `gone` frame; on a user refresh; on a 401; and when the
  credentials or server change.

Opening a held page:

1. The client may show it.
2. It fetches the page, with a time limit. A timeout counts as a failure. Input meanwhile acts on the item the user saw, or is
   ignored.
3. It then opens the stream with the fetched `position`. The two do not run
   together, so an older answer cannot replace a newer frame.

When that fetch answers 401, 403, 404 or 410, the client removes the held
page. On any other failure it marks the page as not up to date, offers no
actions and offers a retry.

### Changes since the review

The note was written before action kinds, query forms and regions landed.

- `submit` is now an action kind. Only kind `open` counts, so `dismiss` and
  vocabulary kinds never do. This answers the open question on action kinds.
- A server that turns a `dismiss` into an `open` for a client without
  `nav@1` removes `prefetch`.
- An `open` action with `region` may be marked. The Lit and SwiftUI clients
  do not prefetch one when the screen has the region, because they do not
  hold pages for regions.
- The origin check on a path is gone from core: in the HTTP binding a path is
  a query value of the page request, so it cannot change the origin.
- A held page is never in the session's confirmed page, so it has no
  position to send and no frame applies to it. It does not choose regions.

### What the libraries do

- Go, TypeScript and Swift have a `Prefetcher` and `PageSession.Hold`.
  Elixir is a server library: it has the member, the resolver result and
  `Halyard.Plug.prefetch?/1`.
- At most 2 requests are in flight and 8 pages are held. After 429 or 503
  they wait for `Retry-After` (default 30 s, at most 5 minutes). A browser
  does not show `Retry-After` of another origin, so the default applies.
- A change of token is seen when the next request is sent. The Lit element
  also drops held pages when its `token` property changes. An app whose
  token changes without a request calls `drop`.
- Hover waits 65 ms in the Lit client. The SwiftUI client reports a touch
  down and pointer hover on block rows and shell entries, not keyboard
  focus. The TUI does not prefetch.
- No server library refuses prefetches or counts them separately. That is
  left to the application or its proxy.

## Stage 2: partial pages

Build this when a real page is too slow with stage 1.

### Request and member

A client adds `limit=<n>`, from 1 to 200, to a prefetch. The server MAY
answer the whole page, or a page with `"partial": true` that holds only the
first blocks in document order. It chooses how many, up to `n`.

### What a partial page holds

The server cuts the tree (4.3), then flattens it (4.4):

1. Keep the first blocks in document order.
2. Delete the other blocks, and empty markup that came after the last kept
   block in tree order.
3. Keep the ancestors of everything kept.
4. Flatten, which sets `start`, `end` and `at` again.

Links whose two ends are kept stay, as do the classes the kept blocks use.
`path`, `title`, `lens`, `props`, `warnings`, `subject` and `position` are
unchanged; `subject` may name a block that was cut. `actions` are left out.

The result is a valid page. Later blocks and markup, such as the other lanes
of a board, are missing. Counts in labels and props still describe the whole
page. `match` keys are judged on the whole page: a key used twice there is
left out of the partial page too.

### Client rules

- A partial page is for display only. The client offers no actions,
  navigation or gestures on it.
- It never sends its `position` to the stream or in a submit, and applies no
  frame to it.
- The holding, dropping and failure rules of stage 1 apply. On a failed
  fetch the client replaces the partial page with the error and a retry.
- On open it may show the partial page, and always fetches the whole page.
- It MUST show that the page is incomplete.
- The whole page replaces the partial one as an ordinary change within one
  page (`match.md`).
- `partial: true` is an error anywhere but in the answer to a request with
  `limit`, including in frames.

## Threat model

| Threat | Mitigation |
|---|---|
| Prefetch multiplies server load. | Off unless the server allows it. Intent signals and in-flight limits in the client. The server may refuse with 429 or 503. |
| A hostile client skips the marker or fetches what is not marked. | `prefetch` is no control. Authorization applies to every page request. The core requires no rate limit on page requests, so this load risk remains. |
| Access records show views that never happened. | The `prefetch=1` marker. |
| A prefetch reveals the user's interest, such as a hover, to the server. | Only for navigation the server marked. A client may turn prefetch off, for example to save data. |
| A held page is shown after access was withdrawn, or to another user. | 30 seconds at most, memory only, and fetched again on open. A 401, 403, 404 or 410 removes it. Content up to 30 seconds old may be seen before that answer. |
| A request in flight answers after a sign-out or a submit. | Dropping also cancels requests in flight and discards late answers. |
| Hover or focus keeps an idle session alive. | The server SHOULD NOT extend a session on `prefetch=1`. A server that does, or a client that omits the marker, still can. |
| Prefetches use up the rate limit, so the real tap is refused. | The server SHOULD use a separate budget, and clients back off on 429 or 503. With a shared budget the risk remains. |
| A prefetched path leaves the server's origin. | The client checks the path; it is only a query value of a request to the base URL. |
| A shared cache serves one user's page to another. | Core 15 already forbids it. |
| Anonymous users of an open server share one rate bucket, so one can block the others' prefetches. | A refused prefetch only costs speed. The budget MUST be separate from that of ordinary requests to keep it so. |
| Prefetches occupy a shared connection pool. | The client's in-flight limit. Servers SHOULD refuse prefetches first under load. |
| Several instances count separately, or a shared limit store is slow. | Remaining risk: limits may be higher than set. A server SHOULD refuse the prefetch rather than wait for the store. |
| A huge or odd `limit`. | Values outside 1 to 200 give 400. |
| Acting on a partial page targets the wrong state. | No actions, no submits and no frames on a partial page. |

## Alternatives

| Alternative | Why not |
|---|---|
| Preview blocks inside the current page. | Grows every page, goes stale, and needs authorization for screens never opened. |
| Prefetch every navigation, with an opt-out. | The server pays for load it did not agree to. |
| A server-named preview path. | Two pages to keep consistent, and the client cannot choose the size. |

## Test vectors and work

Stage 1 (done): `prefetch` in the types and schema, a resolver result with
the paths that may be prefetched (vectors `prefetch.json`), and the
held-page rules in each client library, with tests for late answers.

Stage 2: a `partial` function in each server library, with vectors for
nested markup, empty markup (including one whose `at` block is cut), links,
classes and duplicate keys.

## Open questions

- Should the server set the 30 second limit?
- Should an outcome's `to` be prefetchable?

## Design review

One independent review, done by reading, found these. All are addressed
above: late answers surviving a drop; truncation that could give an invalid
page; a failed fetch leaving old content on screen; a race between stream
and fetch; unclear permission for shared paths; unspecified members of a
partial page; and threats to sessions, rate limits and origins.
