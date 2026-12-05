# Prefetch and partial pages

Status: stage 1 with levels and visible prefetch is implemented. It is part
of core 2.1 (10.3), which is the rule where this note differs. Stage 2 is not
implemented.

Decision: only the SwiftUI client on iOS prefetches. A phone has a small
screen and often a slower network, so the gain is worth the load. The web
client does a normal fetch. The protocol is the same in every library. This
decision was not design reviewed.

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
| Action | `prefetch` | `"intent"` or `"visible"`. Absent or any other value: no prefetch. |
| Shell `nav` entry | `prefetch` | The same for its `path`. |

- `intent`: the client MAY fetch the filled `to` when the user shows intent
  to choose it.
- `visible`: the client MAY also fetch it because the item is on screen. A
  server grants this only where building the page is cheap and the user is
  likely to open it, such as unread items.

The member counts only on an action of kind `open` with an empty or absent
`form`. Otherwise the client ignores it.

The default is no prefetch so that the client fails closed, as with classes
(core 6.3). To allow it for some blocks only, the server targets the action
with a selector (6.2). Gesture actions never count.

A path may be prefetched when a `nav` entry, or at least one offered action
(6.3, 6.6) on a subject, gives exactly that string and has a level. Libraries read the member
tolerantly: a value of another type or string means no prefetch, and never
rejects the page.
The highest level wins: `visible`, then `intent`. An action without the
member does not veto. Only the first 16 actions of a page that can count are
read (core 10.3).

A page request already MUST NOT change data (core 11), so a prefetch cannot
mark anything as read or done. `prefetch` says that the server accepts the
extra load and the extra entry in its access records.

### Request

A prefetch is a page request with `prefetch=intent` or `prefetch=visible`
in the query, so a server can shed, limit and count the two apart. The server
MUST authorize it and build the page exactly as without it. It MAY use the
marker for logs, metrics and priority. It MAY refuse a prefetch with 429 or
503 before it builds the page. It SHOULD count prefetches against a separate,
smaller rate limit, and SHOULD NOT extend a session because of one. The
marker is a hint from the client and grants nothing.

A client does not open a stream for a prefetched page.

### Client rules

Using a prefetch:

- A client MAY ignore `prefetch`.
- Intent is a hover, keyboard focus or a press. A touch press counts only
  after 100 ms without scrolling, and its request is cancelled when a scroll
  starts. Some requests are still sent and then aborted.
- It limits requests in flight. Leaving cancels only a request that intent
  started or took over. Intent on a visible request in flight takes it over.
- A tap or click on a path whose request is in flight does not cancel it.
  The screen takes its answer as a held page, then fetches normally as for
  any held page. If that request fails or is dropped, the screen goes
  straight to the normal fetch.
- It follows a path only under the path rules of navigation (core 10.1).
- A failed prefetch shows nothing. After 429 or 503 the client stops
  prefetching for a while, following `Retry-After`.

Visible items:

- Only the primary `open` action of a block row in the screen's own page
  counts, at level `visible`. Shell `nav`, menus and region pages do not.
- Each screen-stack entry has a budget of 3 distinct paths. It is spent over
  all the times scrolling rests, and is not restored by going back, a stream
  frame, a drop or a reconnect. Paths already fetched through intent do not
  use it.
- When scrolling has rested for 300 ms, the client takes rows at least half
  in view, in page order. Rows under bars or sheets are not in view. With
  nested scrollers, all of them must rest.
- Each path is fetched once per entry, with no timer and no retry.
- At most 1 visible request is in flight, and intent goes first. A 429 or
  503 to a visible request pauses only visible prefetch.
- The embedding app switches visible prefetch on; it is off by default. The
  client also skips it in the background, while the shown page is held, and
  on metered, low-data or battery-saving states where it can tell.
- A client that cannot tell which rows are in view does not do it. SwiftUI
  needs iOS 18.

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
actions and offers a retry. Such a page may stay on screen with no time
limit, until a fetch answers, the client sees a change of credentials (when a
request or an opening reads the token) or the user leaves. The
30 seconds limit only how long a page waits to be opened.

### Changes since the review

The note was written before action kinds, query forms and regions landed.

- `submit` is now an action kind. Only kind `open` counts, so `dismiss` and
  vocabulary kinds never do. This answers the open question on action kinds.
- A server that turns a `dismiss` into an `open` for a client without
  `nav@1` removes `prefetch`.
- An `open` action with `region` may be marked. The SwiftUI client does
  not prefetch one when the screen has the region, because it does not
  hold pages for regions.
- The origin check on a path is gone from core: in the HTTP binding a path is
  a query value of the page request, so it cannot change the origin.
- A held page is never in the session's confirmed page, so it has no
  position to send and no frame applies to it. It does not choose regions.

### What the libraries do

- Actions fill at most 1000 paths per page, subjects taken in page order
  (core 10.3).
- Go, TypeScript, Swift and Elixir have the member and the resolver result.
  Go and Elixir servers read the marker. The Go and TypeScript client code of
  the boolean form (`Prefetcher`, held pages) is removed, because no client
  uses it.
- Swift has `Prefetcher` and `PageSession.hold`. `HalyardApp` prefetches on
  iOS only. A press and visible rows need iOS 18; pointer hover works on 17.
  Keyboard focus is not reported.
- A new intent request is sent only while fewer than 2 that intent owns are
  in flight, and a visible one only while nothing is. Intent that takes over
  a visible request can make 3 that intent owns. At most 8 pages are held or
  asked for. After 429 or 503 the wait is `Retry-After` (default 30 s, at most
  5 minutes).
- The app's token must stay the same until the credentials change. A client
  that signs a new token for each request gets no use from prefetch: the
  requests are still sent and their answers dropped, which only adds load.
- `PrefetchClient` requires `accessChanged` and `onAccessChange`, with no
  default, so a wrapper client has to pass them on. A `PageSession` whose
  client is not one holds no page.
- `HalyardApp` makes a new client, queue and prefetcher for a new server,
  `allowInsecure` or set of types. A new `token` function is used at once.
- `HalyardApp` has no switch for intent prefetch, and intent does not look at
  low-data or low-power state. Only visible prefetch does.
- A touch shorter than 100 ms sends no prefetch; the screen fetches at once.
- A screen replaced in place (10.1) keeps its budget of visible paths.
- Custom lenses that do not draw rows with `BlockRow` get neither press
  intent nor visible prefetch.
- `Prefetcher.counts` holds the counts of Measuring. Nothing reports them.
- No server library rate-limits prefetches, counts them separately or stops
  them from extending a session. That is left to the application or its
  proxy.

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
| A page with many blocks and many marked actions makes the client compute and keep a huge set of paths. | Only the first 16 actions that can count are read. |
| Prefetch multiplies server load. | Off unless the server allows it. Intent signals and in-flight limits in the client. The server may refuse with 429 or 503. A client that signs a new token per request sends prefetches it then drops. |
| Visible prefetch multiplies requests with no user action, for example on a live board that reorders. | A separate level, off unless the app enables it. 3 paths per screen entry, each once, 1 in flight. A hostile or faulty client can ignore this. |
| Access records show pages the user only scrolled past. | The marker. A server whose records matter does not grant `visible` there. |
| Which items were visible tells the server what the user looked at. | At most 3 granted paths per screen entry. This still shows where the user stopped scrolling. The app may leave it off. |
| Visible prefetch spends mobile data or battery. | Off by default. Skipped on an expensive or constrained network and in low power mode. The web client does not prefetch. |
| A user cannot turn intent prefetch off in `HalyardApp`, and it runs on low-data networks and in low power mode. | Remaining risk. Only navigation the server marked is fetched. |
| A hostile client skips the marker or fetches what is not marked. | `prefetch` is no control. Authorization applies to every page request. The core requires no rate limit on page requests, so this load risk remains. |
| Access records show views that never happened. | The `prefetch` request marker. |
| A prefetch reveals the user's interest, such as a hover, to the server. | Only for navigation the server marked. A client may ignore `prefetch`; `HalyardApp` has no switch for intent. |
| A held page is shown after access was withdrawn, or to another user. | Held at most 30 seconds before it is opened, memory only, and fetched again on open. A 401, 403, 404 or 410 removes it. When that fetch fails otherwise, the page stays on screen, marked as not up to date, with no time limit. |
| A request in flight answers after a sign-out or a submit. | Dropping also cancels requests in flight and discards late answers. |
| Hover or focus keeps an idle session alive. | The server SHOULD NOT extend a session on a prefetch request. A server that does, or a client that omits the marker, still can. |
| Prefetches use up the rate limit, so the real tap is refused. | The server SHOULD use a separate budget, and clients back off on 429 or 503. With a shared budget the risk remains. |
| A prefetched path leaves the server's origin. | The client checks the path; it is only a query value of a request to the base URL. |
| A shared cache serves one user's page to another. | Core 15 already forbids it. |
| Anonymous users of an open server share one rate bucket, so one can block the others' prefetches. | A refused prefetch only costs speed. The budget SHOULD be separate from that of ordinary requests to keep it so. |
| Prefetches occupy a shared connection pool. | The client's in-flight limit. A server MAY refuse prefetches. |
| Several instances count separately, or a shared limit store is slow. | Remaining risk: limits may be higher than set. A server MAY refuse the prefetch rather than wait for the store. |
| Stage 2: a huge or odd `limit`. | Values outside 1 to 200 give 400. |
| Stage 2: acting on a partial page targets the wrong state. | No actions, no submits and no frames on a partial page. |

## Alternatives

| Alternative | Why not |
|---|---|
| Preview blocks inside the current page. | Grows every page, goes stale, and needs authorization for screens never opened. |
| A longer hold, revalidated by `position`. | Saves transfer but usually not build time, and shows older content after access is withdrawn. |
| A ranking number for likely items. | Selectors already mark the likely blocks. |
| Prefetch every navigation, with an opt-out. | The server pays for load it did not agree to. |
| A server-named preview path. | Two pages to keep consistent, and the client cannot choose the size. |

## Test vectors and work

Stage 1 (done): `prefetch` in the types and schema, a resolver result with
the paths and levels (vectors `prefetch.json`), and the held-page rules in
the Swift library, with tests for late answers and requests taken over.

Stage 2: a `partial` function in each server library, with vectors for
nested markup, empty markup (including one whose `at` block is cut), links,
classes and duplicate keys.

## Measuring

Before `visible` is kept, the iOS client counts, per level, the pages it
prefetched and the held pages it opened. If few visible ones are opened,
remove the level.

## Open questions

- Held pages live 30 seconds. A user who reads a list longer than that gets
  nothing from a visible prefetch. Is that acceptable?
- Should visible prefetch wait for stage 2 and fetch only the top of a page?

- Should the server set the 30 second limit?
- Should an outcome's `to` be prefetchable?

## Design review

First review, of the original note:

One independent review, done by reading, found these. All are addressed
above: late answers surviving a drop; truncation that could give an invalid
page; a failed fetch leaving old content on screen; a race between stream
and fetch; unclear permission for shared paths; unspecified members of a
partial page; and threats to sessions, rate limits and origins.

Second review, of the levels and visible prefetch, done by reading: reuse of
a request in flight against the hold rules; an unclear budget; levels the
server could not tell apart; SwiftUI limits; missing data and battery signals
on the web; and touch presses that turn into scrolls. All are addressed
above. The changes after it were not reviewed again, and neither was the
iOS-only decision, which narrows what is implemented.
