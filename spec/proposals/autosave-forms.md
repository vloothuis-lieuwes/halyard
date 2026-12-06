# Proposal: autosave forms

Status: accepted for core 2.1-draft, 2026-12-06 (spec 6.5.4). Halyard is pre-v1: no
compatibility is kept beyond what 14 asks.

## 1. Problem

A detail page in a data-entry app shows every field of an item. In rela's
legacy web app each field is a live input drawn bare, like text. It saves
on its own when the user picks a choice, toggles a box, or presses Enter in
or leaves a changed text field. Escape drops the edit. A small indicator
shows saving, saved or an error.

Core 6.5 cannot express that today:

- A form action is a button. A form is sent only on a button press or
  Enter.
- A submit sends every input of the form, with preconditions for every
  touched field. One user's save then overwrites or refuses on another
  user's change to an unrelated field of the same item.
- A decoration may not change actions (20), so a vocabulary cannot add it.

Today rela uses a field action per field that opens a one-input form page
as a task dialog. That costs a dialog per edit.

## 2. Decision

1. A submit form action MAY carry the member **`commit`**. With
   `"commit": "change"` it is an **autosave action**. Any other value, and
   absence, is the button of today. A form uses an autosave action only
   when it has exactly one, the action has no `confirm`, and the form holds
   no `file` input. Otherwise every such action is a button that sends the
   whole form.
2. **When.** The client sends a submit each time the user **keeps** a
   changed input: picks a choice, toggles a boolean or a multichoice item,
   picks a relation suggestion, presses Enter in a one-line input, or leaves
   a changed input. Escape drops the draft. Typing alone sends nothing.
   6.5.4 has a table per input type.
3. **What.** One submit holds one input: `values` has one member, and
   `preconditions` hold the form's token for that input's name, if it is in
   `touches`. A field of the form's `v` belongs to the input of the same
   `name`. An input without a token is sent without a precondition: the
   last writer wins.
4. **No double send.** A keep sends only when the input was edited since
   its last keep, and its value differs from its **effective value**: the
   value of its last pending change, else its value on the confirmed page.
5. **Token at draft start.** The client records the input's token when the
   user starts the draft, not at the keep. A stream frame that arrives
   during the draft does not lend its token.
6. **Order.** Changes are queued (6.1). For an autosave change, rule 10 of
   7.3 counts a field as touched only when the change sent it, so a frame
   that shows another user's write to another input lends no token. Rule 4
   drops only later changes of the same input.
7. **After the outcome.** Stored: the client clears the draft of the sent
   input when it still equals the value sent. It ignores `to`, `intent`,
   `dismiss` and `until`, and ignores `focus` while an input has focus. It
   follows `needs_input`. Refused: problem at the input, draft kept. `stale`:
   draft dropped, page fetched, problem shown. A problem at `/fields/<f>`
   shows at the input named `f`.
8. **Drawing.** No button. Saving, saved or error per input. An input MAY
   be drawn bare until hover or focus, where the device has hover. It keeps
   its accessible name and stays reachable by keyboard in block order.
9. **Server.** It accepts any non-empty set of the form's inputs, because an
   old client sends the whole form. It refuses, with `invalid`, a change
   with no values, or one that names something that is not an input of the
   form as it now is (at `/values/<name>`). It writes only the inputs sent,
   never a readonly one, and authorizes each field in its data source. It
   checks cross-field rules against the stored data plus the sent values.
   7.1 rule 5 asks only for the sent inputs' preconditions.
10. **Old clients.** `commit` is an ignorable member, like `order` and
    `prefetch` (14). A client that does not know it draws the button and
    sends the whole form with every touched precondition. That is today's
    behaviour, so no cap is needed. The label MUST read well on a button.

## 3. Scenarios

| Scenario | How it works |
|---|---|
| A. Status pick | User picks "Blocked". One submit: `values: {status: "blocked"}`, `preconditions: {status: <token>}`. |
| B. Title edit | User types, then tabs away. One submit on blur. Escape before tab: nothing. |
| C. Enter then blur | Enter sends. The blur that follows finds no edit since the keep and sends nothing. |
| D. Two quick picks | Pick B then A (the confirmed value) on one input. A differs from the pending B, so it is sent. It waits for B, then takes B's outcome token. |
| D2. Pick on another input while one is in flight | The `status` outcome frame shows another user's `title`. The queued `title` change keeps its own token and gets `stale`. |
| E. Other user edits another field | Only the changed field's token is sent: no `stale`. |
| F. Other user edits the same field | `stale`. The client drops the draft, fetches the page and shows the newer value with the problem. |
| G. Invalid value | `invalid` at `/values/title`. Problem under the input; draft kept; error state. |
| H. Old client | Sees a "Save" button and sends the whole form. |
| I. Tab through without change | Nothing is sent. |
| J. Navigate away with a changed draft | Leaving the input is a keep: the client sends it. The queued submit outlives the page (7.3). A draft that cannot be sent (required, refused) asks first, as unsaved edits do. A closed app may lose an unsent draft. |

## 4. Threat model

| Threat | Mitigation |
|---|---|
| More submits per user: one per kept change instead of one per form. | Each submit follows a user gesture, never a keystroke or timer. The client's queue bound (7.3 rule 9) holds; a change it refuses shows as not saved. Servers rate limit submits as before, and should expect one write, and one audit entry, per field. |
| A server triggers writes without the user. | Only a user's keep starts a send. A frame, patch or outcome that changes an input's value never sends (6.5.4). |
| Double sends of one change (Enter then blur, two blurs, a refused value left again). | Rule 4: no edit since the last keep sends nothing. An unknown result is never resent (7.3 rule 5); the user must edit again. |
| A revert is lost: pick B, then A again before B's answer. | Rule 4 compares with the effective value, the pending B, so A is sent. |
| Two quick changes land out of order, or the second carries an old token. | The queue sends them one at a time in order; rule 10 refreshes the token from the first's outcome frame. |
| Token absorption: an outcome frame for one input shows another user's write to another input, and a queued change takes that token. | Rule 6: for an autosave change only the sent field counts as touched. |
| A long draft takes a token from a stream frame that arrived during typing. | Rule 5: the token is recorded at draft start. |
| A malicious client sends a readonly input, an unknown name, or several inputs. | Rule 9: the library check refuses unknown names and empty changes. Several inputs are a whole-form submit, as from an old client, each with its precondition. The data source never writes a readonly input and authorizes each field, as for any submit. |
| A refused change drops the queued changes of other inputs. | Rule 6: drops are per input. |
| Autofill or paste then Tab writes a value the user did not mean. | Leaving is a keep, as in the legacy app. Lit turns off browser autofill on autosave inputs. |
| An outcome's `focus` or navigation pulls the user out of the next input. | Rule 7. |
| A change overwrites another user's change to a field the user did not edit. | Partial `values` and per-field preconditions. The server MUST NOT clear absent inputs. |
| A change overwrites another user's change to the same field. | The precondition on that field gives `stale`. The client shows the newer value. |
| A half-typed secret leaves the client because the user tabbed away. | Typing alone sends nothing; Escape drops. Leaving is a deliberate keep, as in the legacy app. Input types are unchanged; there is no password input (15). |
| A refused change is lost silently. | Problem at the input, draft kept, error state. A draft that cannot be sent asks before the page closes. |
| A bare input looks like text and hides that it is editable. | The bare look is optional; on hover and focus the input shows its frame. Accessible name and keyboard order stay (6.5). |
| An old client sends a full form and overwrites. | Same as today; the touched preconditions give `stale` on any newer change. |

## 5. Design review resolutions

An independent review of the first draft raised 23 findings. Resolved:

- Lost reverts (pick B, then A again): compare with the effective value
  (2.4).
- Token absorption through rule 10, since every change has the same
  `touches`: count only the sent field (2.6).
- Token recorded at the keep, after a stream frame: record it at draft
  start (2.5).
- A refusal drops other inputs' changes: drop per input (2.6). This needs
  one input per submit, so batching and merging are gone.
- 7.1 rule 5 refuses partial submits: amended (2.9).
- A client could write readonly or unknown names: the server refuses
  unknown names and never writes readonly inputs (2.9). A later check found
  that refusing several inputs would refuse an old client's whole form, so
  several inputs are accepted.
- Queue bound loses a change silently: it shows as not saved.
- "Last sent" undefined after a refusal or unknown result: a keep needs an
  edit since the last keep (2.4).
- Typed values cleared by any outcome: clear only the sent input, if equal
  (2.7).
- Outcome `focus`, navigation and `confirm`: 2.7 and 2.1.
- Keep events per input type, Enter, Escape, required: a table and rules in
  6.5.4.
- Navigation away with an unsendable draft: asks first (scenario J).
- Field to input mapping, `stale` path, cross-field rules, readonly under a
  draft: 2.3, 2.7, 2.9; a draft of an input that turns readonly is dropped.
- Several autosave actions: none is used (2.1).
- Bare look on touch: only where the device has hover (2.8).

No cap: agreed by the review.

## 6. Impact

Spec: 6.1 member table, 6.5 values rule, new 6.5.4, 7 `values`, 7.1
rule 5, 7.3 rules 4 and 10, 8, 14. Types: Go, TS, Swift, Elixir gain
`commit`. Resolver: the autosave action of a form and the values and
preconditions of a change, with vectors (op `commit`); the server check of
a change (op `check`). Go server: preconditions on form markup, and only
for the sent input. Clients: Lit, SwiftUI, TUI.
