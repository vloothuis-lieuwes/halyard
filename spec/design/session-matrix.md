# Session capability matrix

Run `python3 tools/session_matrix.py` from the checkout with Go, Swift and
the TypeScript dependencies installed (`npm ci` in `ts`). Replace the table
below with stdout only when the command succeeds. A missing test, a skip
or a failed suite prevents a complete report.

| Session behavior | Go | Swift | TypeScript |
| --- | --- | --- | --- |
| Stream and refusal order | Pass | Pass | Pass |
| Concurrent bulk edit | Pass | Pass | Pass |
| Dependent refusal | Pass | Pass | Pass |
| Lost response | Pass | Pass | Pass |
| Short streams | Pass | Pass | Pass |

## What the results establish

The [shared cases](../session-cases.json) exercise the session layer using
each client's controlled transport. The tests hold back an answer until
the dependent submissions are queued. For lost responses, Go advances a
virtual clock, Swift injects a timeout and TypeScript rejects the request.

- **Stream and refusal order** runs [two identical journeys across all
  clients](../session-journeys.json). Each starts the same optimistic edit.
  The stream and refusal then arrive in either order. The shared checkpoint
  values check the confirmed version, stored and displayed field, pending
  count and problem codes after every event. Each client also checks the
  outgoing read token and request count. A change to the expected history
  therefore applies to all three clients.
- **Concurrent bulk edit** checks the read token after a stream update
  under core 6.8 and 7.3 rule 11.
- **Dependent refusal** checks that the second edit to A is dropped
  and B still reaches the server under 7.3 rule 4.
- **Lost response** checks that a request with an unknown result is
  never replayed and the waiting queue is dropped under 7.3 rule 5.
- **Short streams** checks increasing attempt numbers across three
  closures. Core 11 calls for backoff. The ten-second reset and jitter
  are shared implementation choices.

All three session implementations meet these four expectations. A client
without editing cannot claim the submit checks from rendering tests alone.
A static response ends streaming under core 11 and gives no evidence about
reconnects. Keep these profiles separate when reporting results. This
sample supports keeping the current protocol requirements and says
nothing about full renderer, HTTP or navigation conformance.

## Differential client journeys

[client-moves.json](../client-moves.json) defines the same board, input
and three server replies for the terminal, Lit in Chromium and Swift.
The terminal test drives Bubble Tea keys, Chromium opens the action menu,
and Swift invokes PageContext's drop twin. Each starts with a fresh client.
The server stores the move, refuses it or corrects the optimistic move
with a different final board. A changed label distinguishes the stored
response from the optimistic display. The harness compares the request
path, position, action, subject and target plus the final lane, error
detail and label. Only semantic observations are shared, not screenshots.

Run `python3 tools/differential.py` from a macOS checkout with Go, Swift,
the TypeScript and Lit packages installed and built, the Lit example built
and Playwright Chromium installed. CI runs each adapter in its platform
job and compares the three JSON artifacts in compare-clients. The comparator
requires every client to match the fixture, so identical errors across all
three also fail. The Swift harness covers PageContext and its session.
It does not drive native screen rendering.

## Generated histories

CI seeds tools/session_histories.py with the tested Git SHA. Go, Swift and
TypeScript each replay the same 32 additional histories against one reference
model. They check pending count, displayed and confirmed values, position and
problem codes at every checkpoint, including stream patches before and after a
refusal. The original two examples always run. To reproduce locally from root:

```sh
export HALYARD_HISTORIES="$(mktemp)"
python3 tools/session_histories.py "$(git rev-parse HEAD)" > "$HALYARD_HISTORIES"
python3 tools/session_matrix.py
```

For a pull request use the workflow's merge SHA. The generated histories cover
one outstanding optimistic edit and up to eight stream frames. Queued and bulk
operations have separate example tests.
