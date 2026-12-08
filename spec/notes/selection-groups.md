# Selection: which blocks go together in a bulk action

Status: direction agreed (C2, B2, E2; see the end). Spec text and design
review not done yet. Target: core 2.1 (`many@1`), which is
pre-v1, so the rules may change without a new cap name.

## Problem

Core 6.8 lets a client submit a bulk action with `subjects`: up to 500
block ids. It says how one action applies to a selection: the action
applies when it applies to every selected block. It says nothing about
the selection itself:

- which blocks may be selected at all;
- whether a selection must stay inside one group, such as a lane, a list
  group or a table;
- whether some blocks exclude others, such as a ticket and a comment, or
  two tickets with different allowed transitions;
- how a client shows that an action applies to only part of a selection.

Today every client lets the user select any block on the page as soon as
the page has one bulk action. The web board and table draw a checkbox on
every card or row, even a card whose class offers no bulk action. The bar
then shows the actions that apply to every selected block. When that set
is empty, the bar shows only "Clear", and the user does not learn why.

A second gap: a bulk submit has no `target`, so the user cannot drag
several cards onto a lane in one step.

## Terms

- **Selection**: the block ids the user has marked on one page.
- **Applies**: an action applies to a block when the block's class lists
  it (6.3) and the scope's `target` matches the block (6.2).
- **Common actions**: the bulk actions that apply to every selected block.
  This is the rule of 6.8 today.
- **Partial action**: a bulk action that applies to some, but not all,
  selected blocks.
- **Group key**: a proposed string on a class. Blocks with different keys
  cannot be in one selection.

## Use cases

From rela (section "rela" below has the details). Cases 1 to 3 exist in
the SPA today; 4 to 6 are wanted or appear in other pages.

1. **Bulk delete** on a list. Rows the user may not delete stay out of
   the request.
2. **Bulk assign** and **set a field**, such as priority, with a form.
   One value for all subjects.
3. **Configured actions**: workflow buttons a space defines, such as
   "Approve". Each row allows only some of them.
4. **Transitions**: a card in "Open" may go to "In progress" or "Closed",
   a card in "Review" only to "Done". The allowed set differs per card.
5. **Drag several cards** from different lanes onto one lane.
6. **Mixed pages**: a pile or an item page lists records of several types.
   Each type has its own bulk actions.

From other applications:

| Application | Selection scope | Mixed selection | Action applies to part |
|---|---|---|---|
| Gmail, Apple Mail | Whole list, across groups ("Today", "Yesterday") | All messages are alike | Actions apply to all |
| Finder, Files (iOS) | One folder (one window) | Files and folders together | Items that cannot take part disable the action, such as "Open with" |
| Jira bulk change | A search result, any project | Any issue | Transition step groups the issues by workflow and status; one group per run. Issues that cannot do the step are listed as skipped |
| Linear | A list or board, across columns | Issues from several teams | Shows only statuses all selected teams share |
| GitHub issues | A list page | Issues and pull requests | Actions apply to all |
| Trello, many kanban tools | One lane at a time, or none | Not offered | Not offered |

Two patterns stand out:

- Selection is wide (the whole list), not bound to one visual group.
  Lanes and date groups are presentation, not meaning.
- When the allowed set differs per item, good tools either **filter**
  (offer the step for the items that can take it, and say how many are
  skipped) or **partition** (one run per group of alike items). They rarely
  forbid the selection itself.

## Options

### A. Selection scope

| Option | Rule | For | Against |
|---|---|---|---|
| A1 page (today) | Any block on the page | Simple; matches mail and Jira; works across lanes | Lets the user build selections no action fits |
| A2 markup | One parent markup (lane, group) | Matches Trello and Finder | Breaks use cases 3 and 5; "close all overdue" spans groups. A lens that regroups rows would change what may be selected |
| A3 class | Blocks of one class | Exact | Classes are a server-side dedup of capabilities. Two cards with different transitions have different classes, so A3 forbids "assign these two" |

### B. Exclusivity

| Option | Rule | For | Against |
|---|---|---|---|
| B1 none | Applicability alone decides | No new member | Use case 6 lets the user mix tasks and attachments and then find no action |
| B2 group key on the class | `"select": "task"` on a class. A selection holds one key. The first block selected fixes it. Blocks of other keys cannot be selected until the selection is empty | Small; a hint like the rest of the class; servers group by entity type, not by state | One more member. Needs a rule for blocks without a key |
| B3 group key on the action | Each bulk action names the group it works on | Clear per action | A block can be in the selection for one action and not another; the selection has no stable meaning |
| B4 derived | Blocks whose classes share at least one bulk action are compatible | No new member | Not transitive: A shares with B, B with C, A not with C. Hard to explain to users |

Blocks whose class lists no bulk action are never selectable, whatever the
option. That is a client rule that needs no new member.

### C. Applicability of an action to a selection

| Option | Rule | For | Against |
|---|---|---|---|
| C1 common (today) | Show an action only when it applies to every selected block | Strict; what you see is what runs | Use case 3 and 4: the bar goes empty for mixed states |
| C2 partial, client filters | Show an action when it applies to at least one selected block, with the count ("Close 7 of 10"). The client submits only the blocks it applies to | Matches Jira's skip list; the server rule stays strict (every subject must apply) | The user may not notice the 3 that were skipped; needs a clear label |
| C3 partial, server filters | Client sends the whole selection; server skips blocks the action does not apply to and warns per skipped subject | One code path for "not allowed" and "not applicable" | Weakens `Check`: a subject that does not apply is no longer an error. Mixes a client mistake with a business rule |
| C4 server declares | The page lists, per bulk action, which selections it allows | Exact | Large pages; the client already has the data in classes |

The client can compute C1 and C2 from classes and selectors alone. Go,
TypeScript and Swift already have `Resolver.BulkActions`; C2 needs a
variant that returns the count per action.

### D. Differing allowed values (transitions)

Use case 4 has two encodings:

| Encoding | Shape | Bulk behaviour |
|---|---|---|
| D1 one action per transition | `to_done`, `to_review`, … Each class lists the transitions its state allows | Works with C1 or C2 directly: "Move to Done (7 of 10)" |
| D2 one action with a choice | `set_status` with a `choice` form. The allowed choices differ per card | The form cannot say "Done is allowed for 7 of 10". The server must skip or refuse per subject. Only C3 or partial store fits |

D1 suits bulk work. D2 suits one card at a time. A server may send both:
D2 for the single card menu, D1 actions with `many` for the bar.

### E. Several cards onto one lane

Today 6.8 forbids `target` with `subjects`. Options:

- **E1 keep the ban.** The twin of a drop is a block action with a choice
  of lanes. A server that wants bulk moves sends a bulk action with a
  `choice` input of lanes (or D1 actions). Drag of several cards is then a
  client gesture that opens that form. No protocol change.
- **E2 bulk drop.** Allow `target` with `subjects` for a drop action with
  `many`. Each subject must be allowed to drop on the target (class
  `drop`). `Check` checks `DropTargets` per subject. Optimistic `move` can
  apply to each card. The drop zones highlighted are those every selected
  card may drop on (C1) or any (C2).

### F. Partial outcome

Today a server that stores some subjects answers `stored` with a warning
per skipped subject. The protocol already carries enough; the client
rules are missing. Proposal, independent of A to E:

- After `stored`, the client clears the subjects that have no warning and
  keeps those with a warning selected, each with its problem shown.
- After `refused`, the client keeps the whole selection and shows each
  problem with its subject.

## How it looks per client

| Client | Selecting | Group key (B2) | Partial action (C2) |
|---|---|---|---|
| Web | Checkbox on selectable rows and cards; shift-click for a range within one list | Checkboxes of other keys disabled, with a tooltip naming the key's label | Button "Close (7 of 10)"; a confirm line lists the skipped count |
| TUI | `space` marks, `a` opens the bulk menu | Marking a block of another key fails with a hint in the status line | Menu entry "Close 7/10" |
| iOS | `EditMode` on `List` with a `selection` set; a toolbar at the bottom | Rows of other keys have `.selectionDisabled()` (iOS 17) | Toolbar button with the count; a confirmation dialog for skips |
| macOS | `Table` or `List` selection with Cmd and Shift; context menu `forSelectionType` | Selection change is filtered to the first key | Menu item "Close 7 of 10 Items" |

## Security and limits

- **Classes stay hints.** Group keys and partial counts come from classes
  on a page built for the user. They add no data the page does not already
  show. The server does not trust them.
- **`Check` stays strict.** Under C1 or C2, `Check` refuses a bulk submit
  in which any subject does not apply, with `unknown_action` naming it. It
  does not check group keys: a key may change between the page and the
  submit (a card changes state), and refusing on that adds nothing the
  per-subject check does not already guard.
- **Existence oracle.** Unchanged: a missing and a hidden subject both get
  `unknown_action`. Under E2, a subject that may not drop on the target gets
  `unknown_action` too, like a single drop today.
- **Caps.** 500 subjects stays. A group key is a short string: at most 64
  bytes, the type-name grammar without `@`. Under C2 the client computes
  applicability for each selected block and each bulk action: at most 500
  by the number of bulk actions on the page. With the existing resolver
  index that is well under the 50 ms `Check` budget.
- **Partial store.** A provider that stores some subjects must authorize
  every subject first, then write. Spec 15 already says so; F adds no new
  duty.

## Recommendation

Long term, the best fit for rela and for other applications:

1. **A1**: selection stays page wide. Groups and lanes are presentation.
2. **B2**: an optional `select` key on the class. Blocks without a bulk
   action in their class are not selectable. Blocks with a bulk action
   and no key share the empty key.
3. **C2**: show an action that applies to at least one selected block,
   with the count when it is not all. Submit only the blocks it applies
   to. `Check` keeps refusing a subject that does not apply.
4. **D1** for transitions in bulk: one bulk action per target state.
5. **E2** bulk drop, in the same change, since rela's board needs it and
   the check is the per-subject drop check.
6. **F** as client rules.

Rejected: A2 and A3 (too narrow for "close all overdue"), B3 and B4 (no
stable meaning of a selection), C3 (weakens `Check`), C4 (duplicates
classes).

## Changes if accepted

- **Spec.** 6.3: class member `select`. 6.8: selectable blocks, one key per
  selection, partial actions and their count, bulk drop with `target`,
  client rules after a partial store. 15: note that keys are hints.
  Schema and vectors: `select` on a class; bulk drop submits; a mixed-key
  selection.
- **Go.** `Class.Select`; `Resolver.Selectable(id)`,
  `Resolver.SelectKey(id)`; `BulkActions` returns each action with the
  subjects it applies to; `checkBulk` accepts `target` for a drop action
  and checks `DropTargets` per subject. `go/client/tui`: mark only selectable
  blocks of the current key; "7/10" in the menu; keep warned subjects
  marked.
- **TypeScript.** The same resolver changes; `PageSession.submit` with
  `subjects` and `target`; optimistic `move` per subject.
- **Elixir.** `Halyard.Bulk` and `Halyard.Server.check/2` as in Go; the
  class struct field.
- **Swift.** `Class.select`; resolver as in Go; `PageContext.selection`
  filtered by key; `.selectionDisabled()` on rows; counts in the toolbar.
- **halyard-components.** Web `BoardLens` and `TableLens`: checkbox only on
  selectable blocks, disabled for another key; multi-card drag; bar
  buttons with counts. Swift `Table.swift` the same.
- **rela mapper** (`internal/halyardui/pages/list*.go`, `kanban*.go`): see
  below.

## rela

**The SPA today** (`frontend/src`, branch `jv/halyard-port`):

- Only lists select several rows (`EntityList.vue`, `useListSelection.ts`).
  The board selects one card, and a drag moves one card.
- Selection spans list groups: "select all" in one section selects every
  row of the list (`EntityList.vue:1051`). A list has one entity type, so
  a selection never mixes types.
- Rows are selectable when the list has configured actions, a deletable
  row or add-to-pile.
- **Delete** is C2: the button shows when at least one selected row may
  be deleted; rows that may not are left out of the request and stay
  selected (`EntityList.vue:276-310`). Failed rows stay selected too.
- **Configured actions** show when at least one row allows `update`, but
  run on every selected row; refusals come back per row (C3 in effect).
  Afterwards the whole selection is cleared.
- There is no bulk transition ("deferred to phase 3").
- The backend has no bulk endpoint except `POST /_assign`, which is
  partial, takes at most 100 entities and answers per entity.

**The mapper** (`internal/halyardui/pages`):

- Lists: `delete`, `run:<action>` and `assign` are bulk (`list.go:575`).
  A row's class lists `delete` when allowed, every `run:` action always,
  and `assign` when configured.
- Board: nothing is bulk. Allowed transitions become each card's class
  `drop` list (`kanban.go:575`), so classes already carry use case 4 as
  drop targets.
- `submitMany` refuses all when a subject is not a row of the page, else
  stores per row and warns for each refusal (`list_submit.go:64`).

**What the recommendation changes in rela:**

1. `run:<action>` goes into a row's class only when the row's `_actions`
   allow it. With C2 the bar then shows "Approve (7 of 10)" instead of
   sending all ten and warning for three.
2. Classes get `select: <entity type>`. On today's lists that is one key
   per page, so nothing changes for the user; it matters for pages that
   mix types, such as a pile.
3. Board: `move` gets `many: true`. Bulk drop (E2) checks each card's
   `drop` list; `boardSubmit.move` loops over `subjects` like `submitMany`.
   The board lens gets checkboxes once the page has a bulk action.
4. Optional bulk transitions on lists (D1): one bulk action per target
   status, listed in the class of rows whose `_transitions` allow it.

Bugs found on the way, independent of this note:

- `listSubmit.assign` decodes `/_assign` as a bare array of
  `{id, error}` (`list_submit.go:157`). The handler answers
  `{"results": [{id, ok, status, code, matches}]}`. Bulk assign through
  Halyard likely fails to decode, and would miss per-row failures.
- `/_assign` takes at most 100 entities; the mapper allows 500. The mapper
  should split into chunks of 100.

## Questions for Jeroen

1. Decided (2026-12-04): C2. The client shows an action that applies to
   at least one selected block, with the count, and submits only those
   blocks.
2. Decided (2026-12-04): B2 now. Classes get the optional `select`
   group key in this change.
3. Decided (2026-12-05): E2 now. A bulk submit may carry `target` for a
   drop action with `many`; `Check` tests each subject's drop targets.
