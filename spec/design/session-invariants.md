# Page session invariants

Use these checks when changing the Go Session or the Swift and TypeScript
PageSession. The [core rules](../core.md#73-client-rules) govern all three.

## Settle each submit once

A queue entry ends with an outcome, a drop, a gone response or an unknown
result. A late answer cannot settle it again. A refusal drops dependent
queued changes for the same subject while unrelated work can continue.
If the response is lost, the server may have stored the change. Drop unsent
queued work, fetch current state and never replay the request. An observer
failure cannot change a stored outcome into a failed submit.

## Rebuild the display from confirmed state

Start with the confirmed page. Apply pending changes in creation order,
skipping changes whose targets disappeared. When a frame confirms an edit,
install the frame and remove its pending change together. Recompute the
remaining display. Rolling back to a saved screen would erase intervening
stream updates. Bulk work waits for its outcome without a local preview.

Keep the read point separate from the displayed page. If a form opened at
v1 and a stream brings v2, send v1 for each edited subject. Only the
client's own intervening confirmed writes may advance those preconditions
under rule 11. Reconnect from the confirmed position.

## Keep effects with their screen

Navigation can detach a session while its submit still belongs to the
shared queue. Finish the request and report its result to the queue.
Before applying a response, check the owning session again, including
after asynchronous fetches. A departed screen cannot replace the active
page, move its focus or navigate it, even if the new path is identical.
