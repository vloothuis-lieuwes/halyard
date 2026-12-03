# Design: submits in order

Status: accepted after two design reviews. It changes `spec/core.md` 3,
6.1, 7.2, 7.3, 9 and 15, and the TypeScript session.

## 1. Problem

A client may submit several actions in quick succession, for example when it
saves each field as soon as the user changes it. Today the TypeScript session
(`ts/src/session.ts`) sends every submit at once. A probe against commit
`cca392b` showed four faults:

1. **Order.** Two quick submits are both in flight. The server may handle
   them in either order.
2. **False `stale`.** The user sets a field to Medium and then to Low. Both
   submits carry the version token the user saw before Medium. The server
   stores Medium, then refuses Low as `stale`, although nobody else changed
   the field.
3. **Late frame.** An outcome frame that arrives after a newer stream frame
   replaces the newer page with an older one.
4. **Lost problems.** A new submit clears the problems of an earlier refused
   submit, so the user may never see them.

Example of fault 1: the user corrects a title and clicks Publish. If the
server handles Publish first, it publishes the old title.

## 2. Goals and non-goals

Goals:

- Submits from one client reach the server in the order the user made them.
- A submit that depends on an earlier one is not sent when the earlier one
  failed.
- The client does not treat its own earlier change as someone else's.
- A server author can let an action skip the wait when order does not
  matter, such as a counter.
- No new server state.

Non-goals:

- Offline use, and resending after a failure. There is no submit id.
- Order between two clients, tabs or users. Preconditions cover that (7.1).
- Merging waiting submits. Each submit is sent as made.

## 3. Design

### 3.1 The `order` field on an action

```json
{"id": "like", "kind": "submit", "label": "+1", "scope": {"level": "block"}, "order": "any"}
```

| Field | Required | Meaning |
|---|---|---|
| `order` | no | `queue` (default) or `any`. How the client sends this action's submits (7.3). |

- `queue`: the submit waits in the client's queue.
- `any`: the client sends the submit at once. Use it only for actions whose
  effect does not depend on the order of other submits, such as adding one
  to a count.
- An action with `touches` is always queued, whatever `order` says.
  Preconditions only make sense in order. The rule depends on the action
  alone, so one action is queued on every block or on none.
- A client treats an unknown value as `queue` (tolerant reading, 19).
- `order` is a hint like `optimistic`. The server decides every submit.

### 3.2 The queue

Each client has one queue for all its pages. A client is one connection to
one server base URL for one user. The queue is made from the client, so a
page cannot use a queue of another client. A change of user means a new
client and a new queue. The client closes the old queue first, while the
old user is still shown; closing drops its unsent submits and reports them.

1. A submit of a queued action goes to the end of the queue. It records
   `position`, its preconditions, and which confirmed page they came from,
   when the user acts.
2. The client sends the first submit in the queue when no other queued
   submit is in flight. `any` submits neither wait for the queue nor hold
   it up.
3. A queued submit leaves the queue when its answer is received and its
   tokens are recorded (3.3). Then the next one is sent. Fetches and frames
   that the answer causes (3.4) run on their own and do not hold up the
   queue.
4. **Refused.** When a queued submit is refused, the client drops the
   unsent queued submits with the same path and subject, rolls back their
   optimistic changes, and reports them as not sent. A submit without a
   subject counts as having the page's `subject`. Other queued submits, and
   submits the user makes after that, are sent as usual.
5. **Unknown result.** After a timeout, a network failure or an answer
   that is not an outcome (3.5), the client cannot know whether the server
   stored the submit. It does not send it again. It drops **all** unsent
   queued submits, as in rule 4, fetches the affected pages again, and
   tells the user that the result is unknown. The server may still store
   the lost request later (threat T3).
6. **Timeout.** The client waits for an answer at most a set time, counted
   from when the submit is sent. The default is 30 seconds; an application
   should set it above the server's slowest submit. A shorter timeout turns
   slow successes into unknown results.
7. **Cancel.** The caller may cancel a submit that is not sent yet. It is
   dropped with the later queued submits on the same path and subject, as
   in rule 4. A sent submit cannot be cancelled: a cancel after sending is
   ignored.
8. **Limit.** The queue holds at most a set number of unsent submits; the
   default is 100. A submit beyond it is refused at once and not shown.

The optimistic display (6.7) does not change: every submit that is waiting,
in flight, or answered but not yet confirmed is a pending change, shown in
the order made.

### 3.3 Preconditions

The client records the preconditions when the user acts, from the confirmed
page, as today. Just before it sends a queued submit S, it updates them by a
pure rule over the **own answers**: the stored outcomes of earlier queued
submits on the same path and subject, received after the **read point** of
the confirmed page S read, in the order received. The read point is a time
no later than the page's data: when a fetched page was requested, or when
the submit of an outcome frame was sent. A stream frame does not move it,
because it may show the page from before an answer that arrived first. A
fetch that ran while an answer arrived may have been served before the
write, so its install time is too late.

- For each field `f` in S's preconditions, take the last own answer E
  whose action touches `f`.
- If E's `frame` holds the subject block with a `v.f` token, S uses that
  token, whether or not the frame was applied to the display. A frame holds
  a block in `page.blocks`, `patch.blocks`, `edit.blocks`, or the `block`
  of an `insert` op.
- Otherwise S keeps its recorded token. A precondition is never dropped,
  because that would disable the check.

Answers received before the read point are already part of the page. An
answer taken although the page already holds it gives the same token,
unless another user wrote the field in between; then S is refused as
`stale`, which the user can see. So an early read point can cause a false
`stale`, but never a lost update.

The token comes only from the own outcome frame, never from a stream frame
or a later fetch. A stream frame or a fetch can carry a colleague's change,
and taking its token would overwrite that change without a `stale`.

Only fields the earlier submit touched are updated. On a server whose
tokens are per row rather than per field, a stored change to one field
also changes the token of the others. A quick edit of another field of the
same block is then refused as `stale`. Spec 3 says tokens SHOULD be per
field. A stored outcome with no frame, or with a `reload` frame, gives no
token, so 7.2 says such an outcome SHOULD carry a frame that holds the
subject block.

### 3.4 Handling an answer

Frames and page fetches of one page run one at a time, in the order they
arrive, whether they come from the stream or from an outcome.

1. A `gone` frame, or an answer that means gone (3.5), is handled as on the
   stream (9). The client also drops the page's unsent queued submits and
   reports them.
2. A `reload` frame, or a `stored` outcome without a frame, fetches the
   page again.
3. A frame whose `position` equals the confirmed position changes nothing.
   This applies to every frame but `reload` and `gone`, also on the stream (9).
4. An outcome frame applies as a stream frame does, unless the page took a
   stream frame, a fetch, or the answer of a submit that was answered after
   this one was sent. The own frames of earlier queued submits do not
   count: they were built before this submit reached the server. Comparing
   positions instead would fetch after every burst, because the earlier
   submit's frame moves the position after the later submit was sent.
5. Otherwise fetch the page again, because the frame may be older than the
   page. Stream frames keep the `base` rules of 9.
6. **Fetches.** At most one fetch runs and one waits. A fetch requested
   while one waits joins the waiting one. A frame that arrives while a
   fetch waits is covered by it: the fetch starts later, so it returns a
   page at least as new. A fetch for an outcome never joins a fetch that
   is already running, because that fetch may not hold the write.
7. The submit's optimistic change is removed in the same step that
   installs the new confirmed page, or in the step of rule 3. A refused
   outcome without a frame removes it at once. A failed fetch removes it
   too, so the display does not keep a change the server may not have.
8. `focus` applies only if the page is still open and the user has made no
   newer submit on it. Navigation after an outcome is left to the sibling
   proposal.

### 3.5 Answers that are not an outcome

| Answer | Treated as |
|---|---|
| 403, 404, 410 | `gone` for that page (3.4, rule 1). |
| Any other 4xx | Not stored: refused (3.2, rule 4), with the answer's problem, or `invalid`. |
| 5xx, other status, timeout, network failure | Unknown result (3.2, rule 5). |

### 3.6 Problems and closed pages

A refused outcome's problems are kept with the submit's subject. They are
cleared when the user makes a new submit with the same subject, when the
page is fetched without that block, or when the page is closed. Warnings
work the same way.

Queued submits outlive the page that made them. The queue owns them, with
their timeout and their reporting. When the user leaves a page, its queued
submits are still sent. Their answers update the tokens of 3.3, but no
frame is applied and no fetch is made for a closed page. Every answer, and
every submit dropped by rule 4, 5 or 7, is reported on the queue, for
example as an event, so the application can show it anywhere. A refused
save is never lost silently.

### 3.7 Changes to the spec

- 6.1: add `order` as in 3.1.
- 7.2: the outcome `frame` MUST include the effect of the write
  (read-your-writes). A server that reads from a lagging replica breaks
  rules 3.3 and 3.4. A stored outcome of an action with `touches` SHOULD
  carry a frame that holds the subject block.
- 7.3: replace the client rules with 3.2 to 3.6. Keep the text about
  pending changes.
- 9: a frame whose position equals the client's position changes nothing.
- 3: version tokens SHOULD be per field, not per row (3.3).
- 15: `order` is a hint. A server MUST NOT depend on the order in which
  submits arrive for authority or validity.
- Schema (`spec/schema/halyard.schema.json`): add `order` to Action.
- Vectors: op `refresh_preconditions` for the rule in 3.3, as a function of
  the submit and the own answers.

### 3.8 Changes to the implementations

- TypeScript: a new `SubmitQueue`, made from a client:
  `new SubmitQueue(client, {timeout, limit})`. A `PageSession` takes the
  queue instead of the client, so it cannot pair a queue with another
  client. `PageSession.submit` takes an optional `AbortSignal` (3.2, rule
  7) and resolves when the answer is handled. The queue has an event for
  answers and dropped submits, and `close()`. `PageSession.close()` stops
  the stream and detaches the page from its submits; it no longer aborts
  them. `refreshPreconditions` implements 3.3. The `Action` type gets
  `order`.
- Go: the `Action` type gets `order`, and `RefreshPreconditions`
  implements 3.3. `client.Client` has no session, so it does not queue. Its
  documentation says a caller must wait for one submit before sending the
  next.
- Elixir: the `Action` struct gets `order`, and
  `Halyard.Order.refresh_preconditions/2` implements 3.3.
- Servers: no change in code. Server authors must meet the read-your-writes
  rule in 7.2.

### 3.9 Compatibility and cost

`order` is a new optional field, so this is a minor change (14). An old
client ignores it and sends at once, as today. An old server sends no
`order`, so every action is queued.

A queued submit waits for every queued submit made before it, on every page
of the client. A burst of N edits takes N round trips to confirm; the
screen shows each edit at once. One slow submit delays all later queued
saves of that user, up to the timeout.

Rules 3.2.4 and 3.3 key on path and subject. An edit of TKT-1 on its item
page followed by an edit on the board does not take the first answer's
token, so the second may get a false `stale`.

## 4. Threat model

Assets: the integrity of each user's data, the user's knowledge of what was
stored, and the server's capacity.

Actors: the user, other users editing the same data, a server author who
sets `order`, a malicious client, and the network.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | The token in 3.3 includes a colleague's write made between the own write and the building of the outcome frame. | The next own submit overwrites the colleague's change without a `stale`. | The token comes only from the own stored outcome's frame, only for fields that outcome touched. | The window is the time the server takes to build the outcome frame. Closing it needs the outcome to carry the tokens it wrote; a possible later addition. |
| T2 | The client takes a token from a stream frame, a fetch, or a page fetched after an unknown result. | Lost update, with a long window. | Not allowed by 3.3. | A false `stale` the user can see. |
| T3 | After a timeout, the lost request still reaches the server and is stored after a newer submit. | Order is broken, and the user was told the result is unknown. | All unsent queued submits are dropped on an unknown result (3.2, rule 5), so nothing queued overtakes it. A default timeout of 30 seconds. | A submit the user makes after the notice may still be overtaken by the lost request. |
| T4 | The client resends a submit whose result is unknown. | The action runs twice, such as a double payment. | No resend. | The user may retry by hand. A timeout shorter than the server's slowest submit makes this more likely (3.2, rule 6). |
| T5 | A dependent submit is sent after its prerequisite was refused or cancelled. | Publish publishes the old title. | Rules 4 and 7 drop later queued submits on the same path and subject. | Dependencies between different subjects, pages or paths are not detected. Example: a refused edit of a ticket, followed by an action on its project. |
| T6 | A malicious client ignores the queue or `order`. | None beyond today. | Servers keep 7.1. Spec 15 says a server MUST NOT depend on arrival order. | None new. |
| T7 | A server author marks an action `any` whose effect depends on order. | Wrong data for that server's own users. | Default `queue`; `touches` forces `queue`; the spec says when `any` is right. | Author error. |
| T8 | A slow or hanging submit holds up the queue. | All the user's saves stall, on every page. | Timeout; pending changes stay visible. | Up to the timeout. |
| T9 | Many `any` submits or outcomes cause fetches (3.4), including `any` outcomes whose frame is older than the page (rule 5). | Load on the server. | At most one fetch runs and one waits per page; equal positions are a no-op. | About one extra fetch per burst. |
| T10 | A refused save is cleared or never shown, for example after the user left the page. | The user believes a change was stored. | Problems kept per subject until a new submit on it; client-level event for answers of closed pages; dropped submits reported. | The application must show the event. |
| T11 | Queued submits of one user are sent after a change of user, or reported in the next user's interface. | Writes under the wrong account; one user's values shown to another. | The queue is made from the client, so a new user means a new queue. The old queue is closed, and its dropped submits reported, before the switch. | The application must close the old queue first. |
| T12 | The server builds the outcome frame from a lagging replica. | The own write is missing from the display, and 3.3 takes an old token. | 7.2 requires read-your-writes. | Server author error. |
| T13 | The queue grows without bound. | Memory use; a long burst of stale saves. | A limit of unsent submits (3.2, rule 8). | None new. |

No new data crosses the wire except `order`, which carries no user data.

## 5. Related proposals

A sibling proposal adds navigation to the outcome (`to`, `close`). Rule
3.4.8 already keeps a late outcome from moving the user.
