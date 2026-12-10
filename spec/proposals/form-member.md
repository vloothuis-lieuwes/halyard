# Proposal: an action names its form

Status: accepted after design review, 2026-12-10, for core 2.1-draft (section 6 records the review). Halyard is pre-v1: the wire
format changes outright, with no fallback.

## 1. Problem

A form action (core 6.5) is a `submit` or `open` action whose scope is
`{"level": "markup", "target": "<form id>"}`. That one target decides two
things:

- **what is gathered:** the inputs in the form's range;
- **where the button is drawn:** after the form's last block.

The Openvwr prototype has a form in the main column. Its Submit and Cancel
buttons belong in an aside next to it. Today the server cannot say that:
an action scoped to the aside gathers nothing, and an action scoped to the
form is drawn under the form.

Moving the inputs into the aside is not an answer: only the buttons move.
Multiple ranges per form, or a `form` prop on each input, would make the
form a second tree beside the markup tree.

## 2. Decision

1. **`form` member.** An action of kind `submit` or `open` MAY carry
   `form`: the id of form markup on the same page. Such an action is a
   **form action**. It is the HTML `<button form="f">` attribute. The
   string reference is accepted here because the alternatives (multiple
   ranges, an input-level form prop, a button block) are worse.
2. **Scope is placement only.** A form action is drawn where its scope
   places it, as any other action: a page action in the header, key bar or
   menu; a markup action with its markup, such as an aside or a section; a
   block action with its block. The rule "draw a form's actions after its
   last block, not in the header or a menu" is removed, from 6.5 and from
   6.1.5. The common case keeps its look: an action scoped to the form
   markup is a markup action of the form, drawn with it.
3. **Explicit only.** An action scoped to form markup without `form` is an
   ordinary markup action. It gathers nothing. One rule decides what is a
   form action: the member.
4. **Levels.** A form action is offered only at scope level `page`,
   `markup` or `block` (with the usual class rule for a block-level
   submit). At `field`, `mark` and `gesture` it is not offered: those
   levels fill values of their own. `many` has no effect on a form action
   (6.8).
5. **Subject.** The submit's `subject` follows the scope, as for any
   action: absent for a page action, the markup or block id otherwise.
   The server finds the form through the action's `form` on the page as it
   now is. `touches` and `preconditions` of a form action still refer to
   the form's `v`. Placeholders fill from the scope's subject (6.6); the
   special "`{id}` is the form id" rule goes, and holds by itself when the
   action is scoped to the form.
6. **Not offered.** A form action is not offered when `form` names no
   markup, or markup of another kind, or a form that offers no form action
   (the rules of 6.5: duplicate or empty names, props that do not decode,
   nesting). The server's developer check reports it.
7. **Enter.** Enter in a one-line input runs the offered action of weight
   `main` that names the input's form, when there is exactly one, else the
   only offered action that names it. Where it is drawn does not matter.
   Autosave keeps the input instead, as today.
8. **Autosave.** The autosave action of a form is its one offered submit
   action with `form` naming it and `commit: "change"`. Its scope only
   decides whether it is offered; it is never drawn.
9. **One range.** A form stays one range of markup. No multiple ranges and
   no input-level `form` prop.

Example, the Openvwr case:

```json
{"markup": [{"id": "form:new", "kind": "halyard.form@1", "label": "New ticket",
             "start": "in:title", "end": "in:due"},
            {"id": "side", "kind": "openvwr.aside@1", "label": "Actions", "at": "in:due"}],
 "actions": [{"id": "create", "kind": "submit", "label": "Create", "weight": "main",
              "form": "form:new", "scope": {"level": "markup", "target": "side"}},
             {"id": "cancel", "kind": "dismiss", "label": "Cancel", "weight": "decline",
              "scope": {"level": "markup", "target": "side"}}]}
```

## 3. Trims (for the review to accept or reject)

- **T1. An unlabelled form still gathers.** Today a form without a label
  is layout markup (4.6) and offers no form action. With `form` naming the
  form by id, a page action can submit an unlabelled form, as an HTML form
  needs no name. Layout rules still apply to it: no markup actions scope
  onto it, no group, no outline line. 6.5 loses one special rule; 4.6 is
  untouched.
- **T2. Nested forms offer nothing.** Today an inner form offers nothing
  and the outer form takes its inputs. Proposed: a form that holds or lies
  in another form offers nothing, either one. That removes the one case
  where an input belongs to a form it does not sit in directly, and a
  case vectors and four clients must define. The page stays valid (12);
  the server's developer check reports it.

## 4. Threat model

Assets: the user's typed values; the server's records; the user's trust
that a button does what it says.

| Threat | Mitigation |
|---|---|
| A button far from the form sends values the user does not connect with it. | Every input whose value is sent stays reachable in block order (6.5). The form is on the same page as the action; the button's label is server text, as today. |
| An action on one page gathers a form of another page, such as a region page. | `form` resolves only among the markup of the action's own page. Values never cross pages or forms. |
| A forged submit names another form to write other fields. | The submit carries no form id. The server resolves the action by id on the page as it now is (7.1) and reads its `form` there. It checks every value and authorizes each field it writes, as today. |
| A block-level form action multiplies one form's values over many subjects. | No bulk: `many` has no effect on a form action. Each submit has one subject that the server authorizes. |
| A dangling `form` id turns a button into one that sends nothing or the wrong thing. | Not offered (fail closed). The developer check reports it. |
| Enter runs a button the user cannot see, such as a page action in an overflow menu. | Enter already runs the form's main action; the action is offered on this page, and its `confirm` still asks. Clients SHOULD keep a page-scoped main form action visible (6.1.5 already draws page `main` actions visibly). |

No new data leaves the client. Query forms keep their rules (URL logging,
2048 bytes, no file input).

## 5. Changes

- Spec: 6.1 member table; 6.1.5 (drop the drawing sentence); 6.5 form
  action definition, not-offered list, drawing and Enter; 6.5.1 example
  and rules; 6.5.4 example and autosave rule; 6.6 placeholder sentence;
  6.8 `many`; 7 `preconditions`/`values` wording; 17 unaffected; 13
  affected only by T1 (no: layout forms already print no line).
- Vectors: `query`, `autosave`, `check` and any page with a form action
  gain `form`. New cases: a page-scoped and an aside-scoped form action;
  scope-on-form without `form` gathers nothing; dangling and non-form
  `form`; field-level form action not offered; Enter target (as a
  `form_enter` op).
- Libraries: Go (`domain/action`, server validation and submit checks,
  TUI), TS core and Lit, Swift, Elixir. Demo and tests.

## 6. Review outcome

A reviewer subagent reviewed this note on 2026-12-10. Changes adopted:

- **Subject is the form.** Point 5 is replaced: the subject of a form
  action is always its form, at every scope level. The queue (7.3, rules
  4, 7 and 10), preconditions and problems stay keyed on the form, and
  `{id}` stays the form id. The scope only decides placement and whether
  the action is offered.
- **Levels.** Point 4 is narrowed to `page` and `markup`. A block-level
  form action would compete with its block as subject and multiply one
  form over many rows. It can be added later.
- **Values check.** The server refuses with `invalid`, at
  `/values/<name>`, a value that names no input of the form, for every
  form action, not only autosave. A frame that changes `form` between
  draw and click then cannot route one form's values to another.
- **Host markup.** A markup-scoped form action needs labelled host markup
  (4.6), as any markup action. The developer check reports a `submit`
  scoped to form markup without `form`.
- **T1 rejected.** The form's label is what tells the user which form a
  distant button sends; an unlabelled form still offers nothing.
- **T2 accepted.** A form that holds or lies in another form offers
  nothing, either one.
- **Threat model additions.** Clients resolve `form` within the action's
  own page, never by a document-wide id (a screen and a region page may
  share ids). When a required input blocks a send, a client SHOULD reveal
  and focus it, also when it sits in a collapsed group.
