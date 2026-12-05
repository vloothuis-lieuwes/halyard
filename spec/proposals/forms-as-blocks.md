# Proposal: forms as blocks

Status: accepted by Jeroen on 2026-12-05 for core 2.1-draft. It replaces
`form` on actions. Halyard is pre-v1: the old form is removed outright, with
no fallback.

## 1. Problem

Today a form is a list of inputs inside an action (`action.form`, core 6.5).
Everything else on a screen is a block. That split has these costs:

- Inputs are a second content language. A help line, a heading or a
  paragraph in a form each needs a new input member. QA finding C-12 (help
  text under fields) was the first such request.
- The questions are fixed before the user acts. A server cannot ask for a
  reason only when a task moves to "blocked".
- A form cannot be part of a page, such as a contact form or a filter bar
  between other content. A form only exists behind a button.
- The drop twin, a drag twin, a bulk action and a field edit each carry a
  form of their own, with their own rules.

## 2. Decision

1. **Input blocks.** A new baseline block type `halyard.input@1`. Its props
   are `name`, `input` (the input type), `required`, `value`, `choices`,
   the hints, `source`, `format` and `help`. The block's `label` is the
   input's label. Every client renders it, as it renders every baseline
   type.
2. **Form markup.** A new baseline markup kind `halyard.form@1`. Its range
   holds the form's blocks: input blocks and any other blocks, such as text.
   A form never holds another form.
3. **Form actions.** An action of kind `submit` or `open` whose scope is
   `{"level": "markup", "target": "<form id>"}`, where the target is a form,
   is a **form action**. A submit form action sends the values of the
   form's inputs as `values`. An open form action is a query form: it opens
   `to` with the values as a query (the rules of 6.5.1 stay).
4. **No `form` member on actions.** An action that needs input from the user
   opens a page that holds a form, usually with `intent: task`. A client
   shows such a page as a dialog or sheet. `prefetch` makes it open at once.
5. **The server may ask.** A refused outcome with problem code
   `needs_input` may carry `to` (and `intent: task`). It is the one refused
   outcome with navigation. Nothing was stored, so rollback and queue rules
   stay those of `refused`. The page at `to` asks for what the server needs.
   A server uses it for a drop that needs a reason, for the twin of a drag,
   or for a bulk action that needs a value.

## 3. Scenarios

| Scenario | How it works |
|---|---|
| A. Contact form on a page | Page holds form markup over a text block and input blocks; a submit form action on the form. |
| B. Create button, modal | Page action `open` with `intent: task` and `prefetch: intent` to `/tasks/new`. That page holds a form; its submit outcome has `dismiss: true`. |
| C. Drop that needs input | The drop submit is sent. The server stores it, or answers `needs_input` with `to: /tasks/T1/move?to=blocked`. That page asks for the reason. |
| D. Filter bar | Form markup with inputs at the top of a list page, and an `open` form action to the page's own path. Same-page query rules of 6.5.1 apply. |
| E. Edit one field | A field action `open` with `intent: task` to a page with one input. |
| F. Bulk action with a value | The bulk submit is sent without values. The server answers `needs_input` with a page that names a server-side draft of the subjects. |
| G. Quick prompt from a menu | As B, with a one-input page. Prefetch hides the round trip. |
| H. Server rejects a value | Refused outcome with `/values/<name>`. The client keeps the values and shows the problem at that input block. Unchanged. |
| I. Dependent inputs | The server asks again (`needs_input`) or builds the next page. No client rules. |
| J. Relation and file inputs | Input types `relation` and `file`, as 6.5.2 today, as props of the input block. |
| K. Terminal and keyboard | The TUI renders form markup and input blocks in the page; a task page is a screen. The drop twin is unchanged (a choice of drop zones, no form). The drag twin submits without values; the server answers `needs_input`. |

## 4. Rules

- Input `name`s are unique within one form and not empty. A form with a bad
  name, or an input whose `value` has the wrong shape, offers no form
  actions. An input block outside a form is shown, read-only, and sends
  nothing.
- The client keeps what the user typed per input block id until the form is
  submitted or the page closes. A frame that replaces an input block does
  not overwrite what the user typed in it (as "updates in place", 10.1).
- A submit form action takes values from its form only. Values never cross
  forms.
- The `confirm` question (6.1.5) stays on actions; it is not a form.
- A gesture action has no values of its own. The vocabulary may still fill
  values from the gesture through the action's props (6.4).
- `submitLabel` is removed: the form action's `label` is the button text.

## 4a. Design review resolutions

- Preconditions: form markup MAY carry `v`, like a block. A form action's
  `touches` name fields of the form; the client sends the form's tokens.
  A newer value from another user is then refused as `stale`.
- `edit` in a class gates field actions of every kind, not only `submit`.
- A form needs a non-empty label. An unlabeled form is layout markup and
  offers no form actions.
- A form with a form ancestor offers no form actions. A form's inputs are
  every input block in its subtree.
- Input prop `readonly`. An input block outside a form reads as readonly.
- Outline: a form prints `# ` + label, like a section. An input prints
  `- ` + label, plus `: ` + the server `value` when not empty.
- Form actions are drawn after the form's last block, in action order, never
  in the page header. Enter in a one-line input runs the form's `main`
  action when there is exactly one.
- Optimistic `set` from a task page is not possible; the user waits for the
  outcome. Accepted.
- A drag twin submits without values; the server answers `needs_input`.
- With markup scope, `{id}` is the form id and `{props.x}` reads form props.
- Security: decorations MUST NOT hide an input; a server MUST NOT ask for
  secrets in an input; a client counts `needs_input` hops per client;
  drafts are bound to the user and expire.
- One form per page (`Page.form`) was rejected: a filter bar between other
  content needs form markup.

## 5. Impact

- Spec: 6.1 member tables, 6.4, 6.5 (rewritten), 6.8, 7.2 (`needs_input`), 8, 17
  (two baseline types), 13 (outline lines), 15, schema, manifests,
  vectors (`query.json`, `check.json`), conformance.
- Clients: Lit, TUI and Swift draw input blocks and form markup, gather
  values per form, and handle `needs_input`. Their action-form dialogs go.
- Libraries: Go and Elixir lose `form` on actions, gain the input block and
  form markup types, the `needs_input` outcome, and checks.
- rela: emits form pages and form markup instead of `action.form`; answers
  `needs_input` where it needs input after a drop.
- halyard-components: styles the input block and form markup; drops its
  query-form claim on `action.form`.
- Proposals `hint-text.md` and `conditional-inputs.md` are closed: help is a
  prop of the input block, and conditions are server pages (`needs_input`).

## 6. Threat model

| Threat | Mitigation |
|---|---|
| A page plants input blocks that look like a login prompt. | No change: a page could already show any text. Clients draw no password type; the input types are unchanged. |
| Values of one form leak into another submit. | A form action sends values of its own form only (4). |
| `needs_input` loops: the server asks forever. | Each `needs_input` opens one task screen; the user can always leave (10.1). A client SHOULD stop following `needs_input` after 8 in a row without user input. |
| `needs_input` from a late outcome moves a user who moved on. | `needs_input` is navigation: 10.1 client rules apply (only when the submit's screen is still current). |
| Forged `needs_input` `to`. | Same path rules as `to` (10.1). |
| A query form puts secrets in URLs. | Unchanged rule: a server MUST NOT use a query form for values that must not be logged (15). |
| Typed text is overwritten by a frame and a different value is submitted. | The client keeps typed values per block id; it submits what the user saw (4). |
| Bulk draft ids guessable. | The server builds a draft per user and checks authority on every submit (15). |
