# Design: selection groups, partial bulk actions and bulk drop

Status: draft for design review. It records the design and the threat
model of three changes to core 6.8 (`many@1`). The discussion and the
options that were rejected are in `spec/notes/selection-groups.md`.
Halyard is pre-v1, so the cap name `many@1` stays.

## 1. Problem

Core 6.8 says when one bulk action applies to a selection: when it
applies to every selected block. It does not say:

- which blocks may be selected;
- which blocks may not be selected together;
- what a client offers when an action applies to part of a selection;
- what a client does with the selection after a partial store.

Every client lets the user select any block once the page has a bulk
action. A selection of blocks with nothing in common shows an empty bar.

A bulk submit cannot carry `target`, so the user cannot drop several
cards on one lane.

## 2. Terms

- **Selection**: the block ids the user has marked on one page.
- **Applies**: as in 6.2 and 6.3. A bulk drop applies to a block for a
  target when the block's class `drop` allows that target.
- **Selectable block**: a block to which at least one bulk action applies.
- **Group key**: the class member `select`. One selection holds blocks of
  one key.
- **Applicable subjects**: for one action and one selection, the selected
  blocks the action applies to.

## 3. Goals and non-goals

Goals:

- A selection only holds blocks that a bulk action can act on, and only
  blocks the server groups together.
- An action that fits part of a selection is still offered, and the user
  sees how many blocks it acts on.
- The server check stays strict: every subject of a submit must fit the
  action.
- Several cards move to one lane in one submit, with the same checks as
  one drop.
- Every client (web, terminal, iOS, macOS) follows the same rules.

Non-goals:

- A selection across pages or across page loads.
- Server-side "select all matching", for results beyond the page.
- Atomic bulk writes. A provider still chooses all or partial (6.8).

## 4. Decisions

### 4.1 Selectable blocks and group keys (6.3, 6.8)

- A class MAY have `select`: a string of 1 to 64 characters from `a-z`,
  `0-9`, `.`, `_` and `-`. Absent means the empty key.
- A client treats a `select` that breaks the grammar as absent.
- A block is selectable when at least one bulk action applies to it. A
  block without a class is never selectable.
- All blocks in one selection have the same key. The first block selected
  sets the key. While the selection is not empty, the client does not let
  the user select a block of another key.
- A range selection (shift-click, select all) adds only selectable blocks
  of the selection's key. With an empty selection, "select all" takes the
  key of the first selectable block in page order.
- The key is a hint. The server does not check it on a submit.

Why on the class: classes already group blocks by what they can do, and
the server computes them per user. Keys follow entity types, not states,
so a card that changes state usually keeps its key.

### 4.2 Partial actions (6.8)

- The client offers a bulk action for a selection when it applies to at
  least one selected block.
- When it applies to only some, the client shows the count of applicable
  subjects and the size of the selection, such as "Close (7 of 10)".
- On submit the client sends the applicable subjects only.
- The server refuses a submit with a subject the action does not apply
  to, with `unknown_action` naming it. This rule does not change.

### 4.3 Bulk drop (6.4, 6.8)

- A drop action of kind `submit` with `many: true` is a bulk action too.
  A client MAY submit it with `subjects` and `target`.
- `target` is allowed with `subjects` for a bulk drop only. `field`,
  `subject` and `preconditions` stay forbidden.
- The server resolves the drop for each subject as in 7.1: the target must
  be a drop target of the action for that subject. A subject that may not
  drop there gets `unknown_action` naming it.
- Dragging a selected block drags the selection. Dragging a block that is
  not selected drags only that block.
- While dragging a selection, the client marks the drop zones that at
  least one dragged block may drop on. On drop, it submits the blocks that
  may drop on that zone, and shows the count when not all may.
- The non-gesture twin (6.4) with a selection asks for the zone in a
  choice of the zones at least one selected block may drop on. Each choice
  shows the count when not all may.
- The client MAY apply optimistic `move` to each submitted subject. Other
  optimistic kinds still wait for the outcome.

### 4.4 Outcome (6.8)

- After `stored`, the client removes from the selection the submitted
  subjects that have no warning. Subjects with a warning stay selected,
  each with its problem shown. Selected blocks the client did not submit
  stay selected.
- After `refused`, the selection stays as it was.
- Blocks that leave the page leave the selection. If the selection
  becomes empty, its key is cleared.

## 5. Client mapping

| Client | Select | Other key | Partial action | Bulk drop |
|---|---|---|---|---|
| Web | Checkbox on selectable blocks only; shift-click for a range | Checkbox disabled, with a title that says why | Bar button "Close (7 of 10)" | Drag a selected card drags all; lanes outlined when at least one card fits |
| Terminal | `space` marks a selectable block | Marking fails with a status-line hint | Menu entry "Close 7/10" | Twin only: `m` asks for a lane, with counts |
| iOS | `EditMode` with a selection set | `.selectionDisabled()` on rows of another key | Toolbar button with count; confirm dialog when not all | Twin: "Move" in the toolbar asks for a lane |
| macOS | `Table` or `List` selection, Cmd and Shift | Selection changes filtered to the key | Menu item "Close 7 of 10 Items" | Drag of the selection onto a lane; twin in the context menu |

## 6. Threat model

Assets: records and their existence, the integrity of records, the
server's CPU.

Actors: the user, a malicious client, another user of the same server.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| S1 | A malicious client sends subjects of mixed group keys. | Write on blocks the server meant to keep apart. | Keys are hints. The server resolves the action for each subject (7.1) and refuses any it does not apply to. An action that applies to two blocks may act on both, with or without keys. | A provider that relies on keys for a business rule. Spec 15 says it MUST NOT. |
| S2 | A malicious client sends subjects the action does not apply to, hoping for a partial store. | Write on a block that may not take the action. | `Check` refuses the whole submit with `unknown_action`, before the provider runs. | None known. |
| S3 | A bulk drop names a target that one subject may not drop on. | A card in a lane its workflow forbids. | `Check` tests the drop targets of each subject. The provider re-checks the transition in its write. | A provider whose class `drop` is wider than its write rule; the write rule wins. |
| S4 | A bulk drop with hidden ids or a hidden target. | Existence oracle. | A missing or hidden subject and a missing or hidden target all give `unknown_action`, as for a single drop. | A provider that answers `forbidden` for a hidden record. |
| S5 | Group keys or counts reveal data. | Information leak. | Keys and classes are part of a page built for the user. Counts are over the blocks on that page. Spec 15: a key carries no data the page does not show. | A server that puts record data in a key. Keys are a short grammar, but a server could still encode data. |
| S6 | A bulk drop with 500 subjects costs too much. | CPU exhaustion. | Same cap of 500. The drop-target check per subject is a class lookup. `Check` stays linear in subjects. | The provider's per-subject work, as today. |
| S7 | Optimistic `move` of many cards hides a refusal. | The user believes cards moved. | On `refused` the client rolls back every card. On a partial store, the frame of the outcome holds the true lanes, and warned subjects stay selected. | None for conforming clients. |
| S8 | A long `select` value or odd characters. | Memory or rendering abuse in clients. | A grammar of at most 64 characters; a client treats a bad key as absent. | None known. |
| S9 | A client submits subjects the user did not see as applicable. | Surprise writes. | The client shows the count and submits only applicable subjects. The server checks each one. | A client bug that miscounts; the server still checks. |

## 7. Changes

- **Spec.** 6.3: `select`. 6.4: a drop action may be a bulk action. 6.8:
  selectable blocks, one key per selection, partial actions, bulk drop,
  the selection after an outcome. 7: `target` with `subjects`. 15: keys are
  hints. Schema: `select` on a class. Vectors: `check.json` (bulk drop,
  a subject that may not drop, a subject the action does not apply to)
  and a new `selection.json` (selectable, keys, counts).
- **Go.** `Class.Select`; `Resolver.Selectable`, `Resolver.SelectKey`,
  `Resolver.BulkCounts` (each bulk action with its applicable subjects);
  `checkBulk` accepts `target` for a drop action. `go/tui`: marks,
  counts and the twin with a selection.
- **TypeScript, Swift, Elixir.** The same model and check changes;
  `PageSession.submit` with `subjects` and `target`; optimistic `move` per
  subject.
- **halyard-components.** Web `BoardLens` and `TableLens`: checkboxes on
  selectable blocks, disabled for another key, multi-card drag, counts.
  Swift `Table.swift`: `selectionDisabled` and counts.
- **rela mapper.** `run:<action>` in a row's class only when the row
  allows it; `select` set to the entity type; board `move` with
  `many: true` and `boardSubmit.move` over `subjects`.
