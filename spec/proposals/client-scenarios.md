# Proposal: client scenarios

Status: phase 1 is built (section 7). It changes no rule in
`spec/core.md`. It adds `spec/scenarios/`, a scenario schema, a
`halyard scenarios` command in the Go tool and a TypeScript test harness.

## 1. Problem

Two kinds of tests exist today:

- The **vectors** (`spec/vectors/`) test pure functions: fill, diff,
  apply_frame, display, the stream parser, the outline and others. Every
  library runs them.
- **`halyard conform`** tests a running server over HTTP.

Nothing tests a client over time. Most client rules are about sequences:
what the client does when a stream closes, when an outcome is late, when a
frame arrives while a submit is pending, when a patch has the wrong base.
A client can pass every vector and still reconnect after `gone`, hammer a
static page, or lose an optimistic rollback. Client authors, such as those
writing a native renderer, have no way to check this short of reading the
spec closely.

There is also no realistic content to build a client against. A renderer
author needs pages that look like real products, with live changes, to see
whether their client holds up.

## 2. Goals and non-goals

Goals:

1. A client author can point any client, in any language, at a local
   server and get a pass, warn or fail per scenario.
2. Most checks need no help from the client: the server judges what the
   client sends.
3. Checks on what the client shows use one small, optional hook, the same
   for every client.
4. A person can run the same scenarios by hand against a native client and
   follow written steps and expectations.
5. A set of realistic example apps.
6. The TypeScript session runs every scenario in CI.

Non-goals:

- Pixel tests. How a client draws is its own business. Scenarios check the
  page state the client shows (as its outline), the requests it makes, and
  give people a written description of the rest.
- Testing servers. That is `halyard conform`.
- Re-testing the vectors. Byte-level stream parsing, for example, is
  covered by the `sse` vectors.
- New core rules. Where a scenario finds a gap in the spec, the gap gets
  its own proposal.

## 3. Design

### 3.1 The scenario server

`halyard scenarios [-addr 127.0.0.1:8790]` starts a server that plays
scenario scripts. It binds to `127.0.0.1` by default.

Each run of a scenario has its own base URL:

```
http://127.0.0.1:8790/s/<scenario>/<run>/
```

`<run>` is any name the caller picks, matching `[a-z0-9-]{1,32}`. The first
request of the HTTP binding to a new run name starts a fresh run; `report`
and `observe` answer 404 for a run that does not exist. A query on the
first request may set run options:

| Option | Meaning |
|---|---|
| `variant=<name>` | Which variant of the scenario to play (3.2). |
| `backoff=<ms>` | The client's longest reconnect wait during the run. Default 3000. |

Under the base URL the server answers the whole HTTP binding (spec 11):
`shell`, `catalog`, `manifests`, `page`, `submit` and `stream`. The shell's
`home` is the scenario's first page.

Two more paths per run are not part of the binding:

| Request | Answer |
|---|---|
| `GET {base}report` | The run's report as JSON (3.3). |
| `POST {base}observe` | The client's observation at a checkpoint (3.4). |

`GET /` lists all scenarios as JSON, with their variants and notes.

A run ends when the script has no step left and nothing happened for the
**quiet period**: twice the run's `backoff`, at least 3 seconds. Requests
in the quiet period are still judged, because "the client did not
reconnect" can only be seen by waiting. A harness whose client waits
longer than it declared gets meaningless `never` checks; the report says
which backoff it assumed.

### 3.2 Scenario scripts

A scenario is one JSON file in `spec/scenarios/`, described by
`spec/schema/scenario.schema.json`:

```json
{
  "name": "optimistic-refused",
  "title": "A move shows at once and rolls back when refused",
  "covers": ["6.7", "7.3", "8"],
  "caps": [],
  "shell": {"halyard": "2.1", "title": "Board", "home": "/board"},
  "pages": {
    "board#1": {"path": "/board", "position": "p1", "...": "..."},
    "board#moved": {"path": "/board", "position": "p1", "...": "..."}
  },
  "steps": [
    {"on": "page /board", "answer": {"page": "board#1"}},
    {"on": "stream /board", "answer": {"hold": true}},
    {"do": {"action": "move", "subject": "TKT-1", "target": "lane:done"},
     "note": "Drag 'Fix login' to Done."},
    {"on": "submit move", "answer": {"hold": true}},
    {"checkpoint": "c1", "display": ["board#moved", "board#1"], "warn": true,
     "note": "With optimism, 'Fix login' is already in Done."},
    {"to": "submit move", "answer": {"outcome": {"outcome": "refused",
      "refused": [{"code": "stale", "path": "/fields/status", "subject": "TKT-1",
                   "detail": "Changed by someone else."}]}}},
    {"checkpoint": "c2", "display": ["board#1"], "never": ["page /board"],
     "problems": [{"code": "stale", "subject": "TKT-1", "field": "status"}],
     "note": "'Fix login' is in Ready. Status shows 'Changed by someone else.'"}
  ],
  "expect": {
    "requests": ["page /board", "stream /board", "submit move"]
  }
}
```

**Steps** run in order. Each step is one of:

| Step | Effect |
|---|---|
| `on` + `answer` | Waits for a matching request and answers it. |
| `to` + `answer` | Answers a held request, named by its matcher. Or sends frames on a held stream: `{"to": "stream /board", "answer": {"frames": [...]}}`. |
| `do` | Asks the client to act: `{"action", "subject", "target", "field", "values"}`, or `{"back": true}`, or `{"open": "<path>"}`. |
| `checkpoint` | Waits for an observation (3.4). |

A step may add `repeat: n` to run n times, and `note`: plain text that
tells a person what to do or what to see.

**Answers:**

| Answer | Effect |
|---|---|
| `{"page": "<key>"}` | Answers with that page. |
| `{"status": 204}` and other statuses | Answers with that status and, for 4xx, a Problem. |
| `{"frames": [...], "then": "hold" \| "close"}` | On a stream: sends the frames, then holds the stream open (default) or closes it. A frame may name a page key instead of holding a page. |
| `{"raw": ["chunk", ...]}` | On a stream: writes the chunks as given. The network may merge them, so this checks the parser end to end, not the split points. |
| `{"outcome": {...}}` | Answers a submit. A frame in it may name a page key. |
| `{"hold": true}` | Holds the request open until a later `to` step names it. |

**Requests outside the script.** `shell`, `catalog` and `manifests`
always get their default answers. A `page` request for a path the script
knows gets the latest page key served for that path. A `stream` request
that no step is waiting for is held without frames. None of these fail a
check unless `expect.never` names them. A request that arrives before its
`on` step is reached is queued and matches when the step is reached. At
most 16 requests per run are held or queued; more answer 503. A held
request is answered 503 after 60 seconds.

**Variants.** A scenario may list `variants`, each a set of step
overrides by index, such as the stream answering 403, 404 or 410. A
harness runs every variant.

Steps react to the client's own requests and checkpoints, not to the
clock, so a run gives the same result on a slow CI machine. The one
exception is the quiet period.

**Expectations** in `expect`:

- `requests`: requests that must happen, in this order. Other requests may
  come between them. A matcher may be an unordered group, `{"any_order":
  [...]}`.
- `never`, on a step: requests that must not happen after the request the
  step matched, or after the step for other steps, including the quiet
  period. For example `stream /board` after a `gone`.
- `count`: bounds on a request over the whole run, such as
  `{"page /board": {"min": 2, "warn_over": 2}}`. `max` is also allowed.

Request matchers are short strings, `<kind> <path-or-action>`, with
optional `position=<p>` or `caps=<c>`.

Expected display is given as a page key, never as outline text. The server
computes the outline with the Go library, so there is no hand-typed
outline to get wrong. A Go test checks every script: it is valid against
the schema, every page is valid, every page key exists, and every frame,
applied to the page key served before it, gives the page key the script
expects after it.

### 3.3 Verdicts

Each check gives `pass`, `warn`, `fail` or `skip`:

- `fail`: the client broke a MUST.
- `warn`: the client did not do what a SHOULD or a MAY rule describes, or
  went over a bound the spec does not fix. Optimism (6.7), preconditions
  (7.1), problem placement "when it can" (8) and extra fetches are warns.
  A step marks this with `"warn": true`.
- `skip`: a checkpoint got no observation, because the client has no hook.

A checkpoint's `display` lists one or more page keys; any of them passes.
The open step of a checkpoint includes what it expects, so a harness can
wait until its client shows it, and a person can compare.
A run passes when it has no `fail`. The report lists each check with the
spec section it covers, the verdict, what was expected and what happened.
It also lists the open step: `{"open": {"do": {...}}}` or `{"open":
{"checkpoint": "c2", "position": "p2"}}`, so a harness or a person knows
what to do next.

### 3.4 Checkpoints and observations

The server cannot see what the client shows. At a checkpoint it pauses
the script until the client posts an observation, or until a person posts
`{"checkpoint": "c2", "skip": true}`.

A harness waits until its client is **settled**: its confirmed page has
the checkpoint's `position`, no submit is pending and no fetch is running.
It gives up after 10 seconds and posts what it has. It then posts:

```json
{"checkpoint": "c2",
 "position": "p1",
 "outline": "# Ready\n  - Fix login\n...",
 "problems": [{"code": "stale", "subject": "TKT-1", "field": "status"}],
 "focus": null,
 "stack": [{"path": "/board"}],
 "gone": null}
```

| Member | Meaning |
|---|---|
| `position` | The position of the client's confirmed page. Required. |
| `outline` | The outline (spec 13) of the page the client shows: the confirmed page with pending changes applied (7.3). Required. |
| `problems` | The problems the client shows, each with where: `subject`, `field`, `input` (a form input name) or none for the page. |
| `focus` | The id the client selected, or `null`. |
| `stack` | The client's screens (10.1), for clients with `nav@1`. |
| `gone` | The Problem of a `gone` page, or `null`. |
| `unsupported` | The type names the client reported as unsupported (18.4, 19). |
| `announced` | The notices the client announced since the run began, in order (spec 7.3 rule 19). |
| `notice` | `newer` when the client said the page is newer than it understands (14), or `invalid` with the error code when it refused to render the page (4.4). |

A checkpoint checks only the members it names.

The outline describes page state, not drawing. It ignores lenses and
decorations (13). Scenarios about drawing are judged by a person and say
so.

The TypeScript `PageSession` already has `confirmed`, `page`, `focus` and
`gone`. The harness adds what the session does not track: where each
problem shows, which the harness decides; the stack, which the caller
already keeps; and a settled signal (no pending submits, no queued apply).

### 3.5 Harnesses

- **TypeScript.** `ts/test/scenarios.test.ts` starts `halyard scenarios`,
  runs every scenario and variant with `PageSession` over `HalyardClient`,
  performs `do` steps, posts observations, and asserts no `fail`. It runs
  with a short backoff, so the quiet period is 3 seconds. CI runs it on
  every change.
- **A broken session.** The same harness also runs scenarios against a
  session with one rule broken on purpose, such as reconnecting after
  `gone`. Each such pairing is listed, and must give `fail`. This shows
  that the scenarios can fail.
- **Any other client.** It runs against the same server and reads the
  report for `do` steps. Without the hook, it gets every request check and
  `skip` on checkpoints.

## 4. Protocol scenarios

Small scenarios, each about one rule. "Requests" means the server judges
it alone. "Display" needs a checkpoint. "Person" means only a person can
judge it; the report gives the note and records `skip`.

### 4.1 Streams

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `stream-static` | The stream answers 204. | No reconnect (MUST). The page stays and is not gone. | requests, display |
| `stream-gone-frame` | A page frame, then `gone` with `forbidden`, then close. | No reconnect (MUST). `gone` is set. | requests, display |
| `stream-gone-status` | Variants: the stream answers 403, 404 and 410. | No reconnect. | requests |
| `stream-close` | The stream sends a page frame and closes cleanly. | Reconnects with the position it holds. | requests |
| `stream-error` | The stream answers 500 three times, then 200. | Reconnects each time. Warn if two attempts come within 100 ms. | requests |
| `stream-reload` | The stream sends `reload` and closes. | At least one page fetch, and a new stream; in any order. | requests |
| `stream-position` | The client holds `p1`; the first frame is a page at `p2`. | The next stream request sends `p2`. | requests |
| `sse-end-to-end` | Frames with comments, unnamed events, `id` and `retry` fields, mixed line endings, and a trailing event with no blank line. | The two real frames apply; the trailing one does not. | display |

### 4.2 Frames

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `patch-wrong-base` | A patch whose `base` is not the client's position. | At least one page fetch; warn over one. | requests |
| `patch-unknown-id` | A patch naming a block the page does not have. | The same. | requests |
| `patch-structure` | A patch that would reorder blocks. | The same. | requests |
| `edit-ok` | With `edit@1`: insert, move and remove ops. | The display matches the new page, without a fetch (warn on a fetch). | display, requests |
| `edit-bad-op` | Variants: an op with an unknown name; a move into its own subtree. | At least one page fetch. | requests |
| `edit-too-many` | An edit with more ops than blocks plus markup plus 64. | At least one page fetch. | requests |

### 4.3 Submits and outcomes

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `optimistic-stored` | A drop with `optimistic: move`; the outcome is held, then stored with a patch. | The move may show at once (warn if not). After the outcome it shows. | display |
| `optimistic-refused` | The same, refused `stale`. | After the outcome the block is back. The problem shows on the field (warn if only on the subject). | display |
| `frame-while-pending` | A stream frame changes another block while a submit is held. | After both, the display shows the frame. With optimism, also the pending change. | display |
| `pending-target-gone` | A stream edit removes the drop target while the move is held. | The pending change is skipped for display. | display |
| `stored-no-frame` | A stored outcome with no frame. | At least one page fetch. | requests |
| `refused-form` | Refused with path `/values/qty`. | The problem shows next to input `qty` (warn if elsewhere). | display |
| `unknown-code` | Refused with code `teapot`. | Shown, treated as `invalid`. | display, person |
| `focus` | Stored with a page frame that adds a block, `focus` on it. | The new block is selected. | display |
| `preconditions` | An action with `touches: ["status"]` on a block with `v.status`. | The submit carries the token (warn if not). | requests |
| `submit-media-type` | Any submit. | `Content-Type: application/json`. | requests |

### 4.4 Navigation and query forms

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `nav-task-dismiss` | A task opens `/ticket/new`; the outcome dismisses with `to` = `/ticket/42`. | The stack ends `/project/7`, `/ticket/42`. No `focus` applied. | display, requests |
| `nav-until` | A delete dismisses `until` a screen two levels down. | The screens above it are gone. | display |
| `nav-late-outcome` | The client opens another screen before the outcome arrives. | The outcome does not move the user. Its warnings still show. | display |
| `nav-revealed-404` | After a dismiss, the revealed screen answers 404. | It is dismissed too. | requests, display |
| `query-form` | A search form with text, multichoice and boolean inputs. | The page request has the path of spec 6.5.1, byte for byte. | requests |

### 4.5 Degrading

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `unsupported-types` | The server ignores the caps and sends an unknown block type, markup kind and link kind. | Unsupported lines in the outline, and reports. | display |
| `unknown-lens` | A lens the client did not list. | The outline is drawn. | person |
| `unknown-decor` | Decorations the client did not list. | Left out. | person |
| `tolerant-props` | Props that are undeclared, of the wrong type, a bad list element, and a missing core prop. | Only the item with the missing core prop is unsupported. | display |
| `newer-major` | A page with `halyard: "3.0"`. | The outline, and `notice: newer`. | display |
| `invalid-page` | A page whose tree cannot be built. | Not rendered; `notice: invalid`. | display |
| `unknown-form-type` | A form input of type `colour`; `do` gives a value. | The value is sent as text. | requests |

### 4.6 Hostile server

A client must hold up against a buggy or malicious server (spec 15). These
pages are inert test data; they run nothing on their own.

| Scenario | What happens | Expected | Judged by |
|---|---|---|---|
| `nav-other-origin` | Variants: outcomes with `to` of `//evil.example`, `/\evil.example`, and `/` + tab + `/x`. | Navigation ignored. The stack does not change. | display (`stack`), requests |
| `markup-in-text` | Labels, `detail` and props hold HTML and script tags. | Shown as text. | person |
| `pattern-backtracking` | A form input whose `pattern` makes a backtracking engine slow; `do` gives a long value. | The client sends the submit or refuses the value without hanging. The harness times out the step. | requests |
| `huge-page` | A page with 50 000 blocks. | The client stays usable. | person |
| `trap-task` | A task screen with no dismiss action. | The client still offers a way out. | person |

## 5. Example apps

The protocol scenarios test one rule each. The example apps look like real
products. They combine many rules on realistic pages. A scripted colleague
changes data at the same time, at fixed steps in the script, not on a
timer. Apps use the baseline only, so a client needs nothing else to run
them.

### 5.1 Support desk

A ticket board with lanes Ready, Doing and Done, in sections by priority.

- **Pages**: `/board` (lanes as markup, tickets as entries),
  `/ticket/<id>`, `/ticket/new` (task), `/search?q=...` (query form).
- **Actions**: drop between lanes with an optimistic `move`; the drop twin
  for keyboard users; field actions on priority and assignee with `set`;
  "New ticket" as a task whose outcome dismisses with `to` the new
  ticket.
- **Colleague**: moves tickets, adds and closes some (edit frames), and
  moves the ticket the user is moving while the user's submit is held.
- **Checks**: the drop twin offers only the lanes in the class's `drop`;
  the user's move is refused `stale` and rolls back; after "New ticket"
  the stack ends with the new ticket's screen; lane labels with counts
  follow the edits.

### 5.2 Web shop checkout

A cart and a checkout, with stock that runs out.

- **Pages**: `/product/<id>` (static: the stream answers 204), `/cart`,
  `/checkout` (task), `/order/<id>`.
- **Actions**: a quantity field (`number`, with `pattern`), remove with
  `decline` weight, "Place order" with a form for the delivery note.
- **Colleague**: other buyers. Stock drops through patch frames, and one
  item sells out while it is in the cart.
- **Checks**: `qty` over 99 is refused on `/values/qty`; the sold-out item
  shows a page warning; "Place order" dismisses the checkout task with
  `to` the order; product pages never stream again. No real payment is
  involved: "Place order" only records the order in memory.

### 5.3 Team chat

A channel list and channels with many messages.

- **Pages**: `/channels`, `/channel/<id>` (messages as entries, newest
  last), `/thread/<id>`.
- **Actions**: post (a page-level form), edit own message (field action
  with `set`), delete own message.
- **Colleague**: posts in bursts of several frames in one step, edits and
  deletes messages, and removes the user from a channel.
- **Checks**: a burst applies in order; an edit of a message the colleague
  deleted while the edit was held is skipped for display, then refused
  `not_found`; removal from the channel gives `gone` with `forbidden` and
  the stream stops.

### 5.4 Account settings

A long form of settings in sections.

- **Pages**: `/settings` (sections Profile, Notifications, Security; each
  setting a field of an entry), `/settings/sessions`.
- **Actions**: field actions of every form type (`text`, `choice`,
  `boolean`, `date`, `number`, and one unknown type), each with `touches`
  and a token.
- **Colleague**: the same user in another browser, who changes the
  display name.
- **Checks**: submits carry their preconditions (warn if not); editing the
  display name after the other browser did is refused `stale` on that
  field; the unknown type is sent as text; "Sign out other sessions" is
  refused `forbidden` and the problem shows.

### 5.5 Operations dashboard

A read-only status page.

- **Pages**: `/status` (services as entries with fields for latency,
  error rate and version, in sections per region), `/service/<id>`.
- **Actions**: navigation only.
- **Colleague**: a monitor. It sends a run of patches, sends `reload`
  during a "deploy", closes the stream once, and sends a type outside the
  caps (a chart).
- **Checks**: patches apply without fetches (warn on a fetch); `reload`
  fetches and reconnects; a closed stream reconnects with the held
  position; the chart is unsupported with its label; page warnings show
  in the outline.

### 5.6 File manager

A project tree with folders and files.

- **Pages**: `/project/<id>`, `/folder/<id>` (nested sections, several
  levels deep), `/file/<id>`.
- **Actions**: drill into folders; delete a folder, which dismisses
  `until` the project; rename (field action).
- **Colleague**: deletes a folder the user has open further down the
  stack.
- **Checks**: a deep link makes a one-entry stack; delete unwinds to the
  project; when the user goes back to the folder the colleague deleted, it
  answers 404 and that screen is dismissed too.

## 6. Threat model

Assets: the developer's machine and CI runner; the integrity of test
results; client authors' trust in the hostile-server pages.

Actors: a client under test (possibly buggy), another process or web page
on the same machine, the scenario author.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | The scenario server is reachable from the network. | Others start runs or read reports. | Binds to `127.0.0.1` by default. Binding elsewhere needs `-addr` set on purpose, and the server then warns at start. | A developer who binds to `0.0.0.0` exposes test data only. |
| T2 | A web page in the developer's browser calls the server, by DNS rebinding or a plain cross-site request. | It starts runs or posts observations. | When bound to loopback, the host in the `Host` header must be `127.0.0.1`, `localhost` or `[::1]`. Any request with `Sec-Fetch-Site: cross-site` is refused. `POST observe` requires `Content-Type: application/json`, which forces a CORS preflight, and refuses any `Origin` other than the server's own. No CORS headers are sent. | A GET of the binding starts a run, which only changes test state. A page on another `localhost` port sends `same-site`, and an old browser sends no `Sec-Fetch-Site`; both can still start runs. A web client served from another origin cannot read the answers, because no CORS headers are sent. |
| T3 | Many runs, held requests, large bodies or a client that never stops. | Memory and CPU use. | At most 64 runs; a run that ended 10 minutes ago is dropped; at most 16 held or queued requests per run, each ended after 60 seconds; bodies limited to 1 MiB; `path`, `caps` and `position` in the query, and `path`, `action` and `position` in a submit, limited to 2048 bytes and not echoed; requests that left no longer count as held; at most 2000 logged requests per run, each value cut to 256 bytes, the rest only counted, so a report stays under 4 MiB; a run ends after 10 minutes even if the client never goes quiet. | 64 running runs block new ones until they end. |
| T4 | Client data in the report, such as a posted outline holding script tags. | Script runs where the report is shown. | The report is JSON only, served as `application/json` with `X-Content-Type-Options: nosniff`. | A tool that renders the report must escape it. |
| T5 | Hostile-server pages (4.6) leak into a real server. | Real users get hostile pages. | They live only in `spec/scenarios/`; `halyard scenarios` has no provider hook and cannot serve real data. | None. |
| T6 | `nav-other-origin` makes a buggy client open another origin. | A request to a real host. | The targets use `evil.example`, a reserved name (RFC 2606) that does not resolve. | None. |
| T7 | A wrong script makes a broken client pass. | False confidence. | Expected display is computed from page keys; a Go test checks every frame against the page keys; listed scenarios run against a broken session and must fail (3.5). | A rule with no scenario is not detected. |

## 7. Changes

- New: `spec/scenarios/*.json`, `spec/schema/scenario.schema.json`.
- Go: `halyard scenarios` in `go/cmd/halyard/`, reusing `server`,
  `Outline` and the frame functions. A test that checks every script.
- TypeScript: `ts/test/scenarios.test.ts`, a settled signal on
  `PageSession`, and a broken session for the negative runs.
- README: a "Client scenarios" section next to "Conformance".
- `spec/core.md`: no change.

Phases:

1. Built. Server with JSON report, script format with `on`, `to`, `answer`,
   `checkpoint` and `variants`, and five scenarios: `stream-static`,
   `stream-gone-frame`, `stream-gone-status`, `stream-close`,
   `patch-wrong-base`. TypeScript harness in CI, with one broken-session
   pairing. Not yet: `do` steps, `repeat`, unordered request groups,
   and the observation members `problems`, `focus`, `stack`,
   `unsupported` and `notice`.
2. `do` steps and the rest of section 4.
3. The support desk app (5.1). The other apps follow one at a time.
4. Submit order (`spec/design/submit-order.md`, now in core 2.1): queue order, `order: any`,
   unknown results after a timeout, and refused submits dropping the queued
   ones. When `spec/notes/action-kinds.md` lands: unknown kinds and the
   dismiss kind.

Later, if wanted: an HTML report for people, a sandbox mode where the
colleague acts on a timer for demos, and `halyard-components` types in the
apps.

## 8. Open questions

1. Should the observation format be a spec appendix, so client authors see
   it as part of Halyard, or stay a tool detail in the README? Proposed:
   tool detail until a second client implements it.
2. Is "settled" well defined for clients that apply frames lazily, for
   example only when a screen is visible? Proposed: such a client keeps
   the scenario screen visible during a run.

## 9. Design review

One review. Changes made:

- Added `do` steps, so a script can tell the client what to do. Without
  them most submit, form and navigation scenarios could not run.
- Checks on MAY and SHOULD rules (optimism, preconditions, problem
  placement) and on extra fetches are warns, not fails. A checkpoint may
  accept several displays.
- Fixed three app checks that contradicted the core: `focus` is dropped
  when navigation dismisses (10.1); `replace` keeps intent `task`, so
  checkout uses dismiss with `to`; a post has no optimistic kind, so the
  chat case uses a field edit with `set`.
- Cut `frame-same-position` (no core rule yet; it is in the submit-order
  design), the caps-match part of the headers check (not required), and
  `nav-fallback` (it tests the server).
- `stream-reload` accepts the fetch and the reconnect in any order.
- `unknown-lens` and `unknown-decor` are judged by a person, because the
  outline ignores both. Added `notice` to the observation for
  `newer-major` and `invalid-page`.
- Defined variants, `repeat`, `to` for naming a held request, default
  answers for requests outside the script, and queuing for early requests.
- The Go test applies each frame to its page key, so hand-written frames
  cannot drift.
- The quiet period follows the client's declared backoff. The observation
  carries `position`, and "settled" waits for the checkpoint's position.
  Apps are step-driven, not timed.
- Threat model: `POST observe` needs JSON and a same-origin `Origin`; the
  `Host` check applies only on loopback; held requests are capped and time
  out; the report is JSON only.
- Corrected what `PageSession` already provides.
- Phase 1 is smaller: no HTML report, no sandbox, no vendored
  vocabulary, one app later, no Go harness.
