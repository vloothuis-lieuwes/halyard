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
