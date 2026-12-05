# Proposal: conditional inputs

Status: closed. Superseded by `forms-as-blocks.md`: a server asks for
further input with a `needs_input` refusal (core 7.2).

## 1. Problem

A form (spec 6.5) is a flat list of inputs. Some inputs only make sense
for some values of an earlier input:

- "Describe" only when "Kind" is "Other".
- "Delivery address" only when "Delivery" is "Ship".
- "Reason" required only when "Urgent" is on.

Today a server has two choices. It can show every input, which confuses
the user and makes `required` impossible on the dependent input. Or it
can split the form into several actions or pages, which is clumsy for one
dependent input.

The client never asks the server anything while the user fills in a form.
So either the client decides which inputs apply, or the form needs a round
trip on every change.

## 2. Decision

An input MAY carry two conditions:

- `when`: the input is **active** only when the condition holds. An
  inactive input is not shown and its value is not sent.
- `requiredWhen`: the input is required when it is active and the
  condition holds.

A condition is a small JSON tree over the values of earlier inputs in the
same form.

```json
{"id": "report", "label": "Report", "scope": {"level": "page"}, "submit": true,
 "form": [
   {"name": "kind", "label": "Kind", "type": "choice",
    "choices": [{"value": "bug", "label": "Bug"}, {"value": "other", "label": "Other"}]},
   {"name": "describe", "label": "Describe", "type": "longtext",
    "when": {"input": "kind", "in": ["other"]}, "requiredWhen": true},
   {"name": "urgent", "label": "Urgent", "type": "boolean"},
   {"name": "reason", "label": "Reason", "type": "text",
    "requiredWhen": {"input": "urgent", "is": true}}
 ]}
```

The client and the server evaluate the conditions with the same rules
(section 3.4). The server treats the value of an inactive input as absent,
and warns when it drops one that is not empty.

No caps are needed. A client that does not know `when` or `requiredWhen`
ignores them (spec 14). It shows every input and requires none of the
conditional ones. The server still checks requiredness itself.

To make the client and the server read values the same way, this proposal
also fixes the shape of submit values (section 3.1). Until now only query
forms had fixed shapes.

Rejected:

- A string expression language, such as the Lua subset of rela's
  `internal/predicate`. Every runtime would need a parser, and every
  client and server would have to agree on its typing, number model and
  functions (section 6.2).
- A server round trip on each change. Actions cannot be patched (spec 9),
  so each refresh would be a whole `page` frame, and the values the user
  typed would need new rules to survive it.
- Inputs nested under a choice option. A client that does not know the
  nesting would never show the nested inputs, so the user could not
  submit.
- A cap such as `when@1` that gates the feature. It gives an old client
  nothing that the rules above do not already give it (section 6.3).

## 3. Spec changes

### 3.1 Section 6.5, value shapes

After the example, add:

> Every form value has one of three shapes:
>
> | Type | Value |
> |---|---|
> | `boolean` | `true` or `false` |
> | `multichoice` | a list of strings |
> | any other type, including unknown types | a string |
>
> `number` and `date` values are strings as the user entered them; a
> `date` is `YYYY-MM-DD`. The **empty value** of a type is `false`, the
> empty list or the empty string. An initial `value` that is absent,
> `null` or of another shape is the empty value.
>
> For a `choice` with non-empty `choices`, a value that is not one of the
> choice values is the empty value. For a `multichoice` with non-empty
> `choices`, items that are not choice values are left out. A client
> shows an empty `choice` as "no selection", and does not select the first
> choice in its place.
>
> In a submit, the client sends a value for every active input (6.5.2),
> including `false`, the empty string and the empty list. The server does
> not fill in initial values: a name absent from `values` is the empty
> value. A server refuses a value of the wrong shape, or a `choice` or
> `multichoice` value that is not among non-empty `choices`, with
> `invalid` and path `/values/<name>`.
>
> An input MAY carry `when` and `requiredWhen` (6.5.2).

### 3.2 Section 6.5, last sentence

> The client sends the values of the active inputs (6.5.2) as `values` in
> the submit, or as the query of a query form (6.5.1).

### 3.3 Section 6.5.1, changes

The value table and the paragraph after it move to 6.5 (section 3.1
above). 6.5.1 keeps the pair rules:

> | Type | Pairs |
> |---|---|
> | `boolean` | `true`: one pair with the value `true`. `false`: none. |
> | `multichoice` | One pair per non-empty item, in list order. |
> | any other type | One pair. The empty string: none. |

After "A server reads the query of a path as follows", add:

> A server that needs typed values reads each input from the pairs with
> its name. A `boolean` is `true` when one of the pairs has the value
> `true`, and `false` otherwise. A `multichoice` is the list of all the
> values. Any other type is the first value, or the empty string when
> there is none.

In the server rules, replace the rule on `value` with:

> - sets the `value` of each active input (6.5.2) from the query of the
>   page it builds, to show the current filter. An inactive input keeps
>   its default `value`.

Add:

> `required` and `requiredWhen` in a query form are checked by the client
> only. A page request has no outcome to refuse with. A server builds the
> page from the values it has, reading a missing value as empty.

In the hint rules, replace "it MUST check every value itself" with "it
MUST check the value of every active input itself (6.5.2)".

### 3.4 New section 6.5.2, Conditional inputs

> An input MAY carry:
>
> | Field | Meaning |
> |---|---|
> | `when` | A condition. The input is active only when it holds. Absent: always active. |
> | `requiredWhen` | A condition. Together with `required`, it says when an active input is required. |
>
> An input is **required** when it is active and either `required` is
> `true` or `requiredWhen` holds. An input with `when` MUST NOT have
> `required: true`, and no input has both `required: true` and
> `requiredWhen`. A client that does not know conditions then never
> requires an input that does not apply.
>
> A condition is one of:
>
> | Form | Holds when |
> |---|---|
> | `true` | always |
> | `{"input": n, "in": [s, ...]}` | The value of input `n` is one of the strings. For a `multichoice`, when any item is one of the strings. |
> | `{"input": n, "is": b}` | The value of the `boolean` input `n` is `b`. |
> | `{"input": n, "filled": b}` | Input `n` is not empty when `b` is `true`, or is empty when `b` is `false`. |
> | `{"all": [c, ...]}` | Every condition in the list holds. The empty list holds. |
> | `{"any": [c, ...]}` | At least one condition in the list holds. The empty list does not hold. |
> | `{"not": c}` | `c` does not hold. |
>
> An input is **empty** when its value is the empty value of its type
> (6.5), or a `multichoice` list holds only empty strings. A `boolean` is
> empty when it is `false`, so a required `boolean` must be checked.
> `in` compares strings exactly, code point by code point, with the
> choice values, not the labels. Empty items of a `multichoice` never
> match.
>
> **Size.** Each condition node is one part: `true`, an `input` node, and
> each `all`, `any` and `not`. The depth of a condition is the largest
> number of `all`, `any` and `not` nodes on one path from the root,
> counting the root. A condition has at most 64 parts and depth 8. An
> implementation checks both limits while it descends, so it never walks
> a larger tree.
>
> A condition is **unknown** when any part of it:
>
> - is not one of the forms above, has a member the form does not list,
>   or has a member of the wrong JSON type;
> - names an input that is not earlier in the same form, or a name that
>   two inputs share;
> - names an input whose type is not one of the types of 6.5;
> - uses `in` on an input of type `boolean`, `number` or `date`, or with
>   a list that is empty, holds more than 256 strings, or holds an empty
>   string or a string that is not valid Unicode text;
> - uses `is` on an input that is not `boolean`;
> - is over the size limits.
>
> An unknown `when` counts as absent, and the input's `requiredWhen` is
> then ignored as well: the input is always active and required only when
> `required` is `true`. An unknown `requiredWhen` counts as absent. So an
> input whose conditions a client cannot read behaves as on a client that
> ignores conditions. A client SHOULD report an unknown condition, for
> example in a console or log.
>
> **Order.** Inputs are decided in `form` order. A condition reads the
> current value of earlier inputs, with the shapes of 6.5. An inactive
> input reads as the empty value of its type. So an input whose
> controlling input is inactive is inactive too, unless its condition
> holds for the empty value. For example, `{"input": "urgent", "is":
> false}` holds while `urgent` is inactive.
>
> **Client rules.** The client:
>
> - does not show an inactive input, and SHOULD keep what the user typed
>   in it, in case it becomes active again;
> - does not check hints (6.5.1) or `required` on an inactive input;
> - MUST NOT send the value of an inactive input: it is left out of
>   `values`, and gives no pairs in a query form;
> - MUST NOT submit or open the path while a required input is empty;
> - applies an optimistic change (6.7) from the values it sends, not from
>   the values it keeps for inactive inputs;
> - shows a problem whose path names an inactive input with the subject,
>   or else on the page (section 8).
>
> A client that asks for inputs one at a time, such as a terminal client,
> asks them in `form` order and skips inactive ones. When the user changes
> an earlier answer, it asks again for each input that became active, or
> that became required while it is empty.
>
> Conditions apply to every form, including the twin of a gesture (6.4).
> The values a gesture fills count as values the user entered. A server
> MUST NOT put `when` on an input that a gesture fills, because the
> gesture could not send it. The drop target of a `drop` twin is not an
> input, so a condition cannot name it.
>
> **Server rules.** After it has resolved the action (7.1, rules 1 and
> 2), the server:
>
> 1. checks that every value has the shape of its input and, for a
>    `choice` or `multichoice` with non-empty `choices`, is among the
>    choice values (6.5). It refuses any other value with `invalid` and
>    path `/values/<name>`. It ignores names that are not in the form;
> 2. decides which inputs are active from these values with the rules
>    above, using the form as it builds it for this user;
> 3. treats the value of an inactive input as absent, whether or not the
>    client sent it. It does not check hints on such a value. When it
>    drops a value that is not empty, it SHOULD add a warning (7.2) with
>    code `ignored` and path `/values/<name>`;
> 4. checks requiredness and refuses an empty required input with
>    `invalid` and path `/values/<name>` (section 8).
>
> A condition does not protect data. An input the user may not set does
> not belong in the form: its value would be refused, not hidden.
>
> A condition is page content. So are the label, choices and initial
> `value` of an inactive input: every user who gets the page receives
> them. Like the rest of the page, they carry only data the user may see.

### 3.5 Section 6.7, `set`

Add:

> The values are the `values` the client sends, after the values of
> inactive inputs are left out (6.5.2).

### 3.6 Section 8, core codes

Add `ignored`: a warning that the server dropped the value of an inactive
input (6.5.2). A 2.0 client treats it as `invalid`, which it shows in the
same place.

### 3.7 Section 15, new item

> - Conditions on form inputs are hints for the client, like hints and
>   `required`. A user can send a value for an inactive input, or a
>   choice that the form does not offer. The server checks the values,
>   decides which inputs are active and treats the others as absent
>   (6.5.2).

### 3.8 Section 14, the 2.1 change note

> Core 2.1 also adds conditional inputs (6.5.2), fixed shapes for submit
> values (6.5), and the warning code `ignored`. A 2.1 client MUST
> implement 6.5.2. A client that does not, such as a 2.0 client, shows
> every input and requires only the inputs with `required: true`. A
> server cannot tell the two apart and needs no different rules for them.

### 3.9 Schema

`spec/schema/halyard.schema.json` gets a `condition` definition, and the
form input gets `when` and `requiredWhen`. The schema accepts any JSON
value for a condition, so that a newer form stays valid. The libraries
decide what is unknown.

### 3.10 Vectors

New op `active` in `spec/vectors/README.md` and `tools/genvectors.py`:

| op | Inputs | `expect` |
|---|---|---|
| `active` | `form`, `values` | For each input in form order, `[name, active, required]`. A name absent from `values` is the empty value. Initial values do not apply. |

Cases:

- no conditions: every input active, `required` as given;
- each form: `true`, `in` on `choice`, `text`, `longtext` and
  `multichoice`, `is`, `filled` on each type, `all`, `any`, `not`, the
  empty `all` and `any`;
- `in` compares exactly: case, white space and Unicode normalization
  differ; it compares values, not labels;
- a `multichoice` holding `[""]` is empty and matches no `in`;
- a `choice` value outside its `choices` is empty;
- a value of the wrong shape is empty;
- a chain of three inputs, where the first makes the second inactive and
  the third reads the second as empty;
- `{"is": false}` on an inactive boolean holds;
- `requiredWhen` on an inactive input gives not required;
- `required: true` with no conditions, and `requiredWhen` that holds and
  does not hold;
- unknown, each giving active and required only by `required`: an
  unknown form, an extra member, a wrong JSON type, a non-object under
  `not`, a later input, the input itself, an unknown name, a duplicated
  name, an input of an unknown type, `in` on `boolean`, `number` and
  `date`, `in` with an empty list, with 257 strings, with `""` and with
  a non-string item, `is` on `text`, and an unknown part deep inside
  `any`;
- an unknown `when` together with `requiredWhen: true` gives active and
  not required;
- size: 64 parts and depth 8 work; 65 parts and depth 9 are unknown,
  with mixed `all`, `any` and `not`, and with `not` at the root.

New op `query_values`: inputs `form` and `path`; expect the typed values
the server reads from the query (6.5.1), including a repeated name for a
text input, `mine=`, `mine=1` and `mine=true`.

The `query` op gets cases where an inactive input gives no pairs, and
where an empty required input gives `"required"`.

### 3.11 Libraries

`when` and `requiredWhen` are kept as raw JSON in the input types: Go
`json.RawMessage`, TS `unknown`, Elixir `:any`. Decoding them into typed
structs would drop extra members or fail the whole page on a wrong JSON
type. The evaluator decides what is unknown.

Each library gets:

- `active(form, values)`, which returns for each input whether it is
  active and required. A name absent from `values` is the empty value.
  Go `halyard.Active`, TS `active`, Elixir `Halyard.active/2`.
- `initial_values(form)`, for clients: the initial value of each input,
  read with the shape rules of 6.5. Go `halyard.InitialValues`, TS
  `initialValues`, Elixir `Halyard.initial_values/1`.

The server packages get:

- `CheckValues`, which runs the server rules of 6.5.2: it checks shapes
  and choices, drops inactive values with `ignored` warnings and refuses
  empty required inputs. Go `server.CheckValues`, Elixir
  `Halyard.Server.check_values/2`.
- `CheckPage` and `Halyard.Server.check_page/3` report, as author errors
  that leave the page valid:
  - an unknown condition;
  - `required: true` together with `when` or `requiredWhen`;
  - an `in` string that is not among the target input's non-empty
    `choices`;
  - an initial `value` of the wrong shape, on any form.

## 4. Mapping from rela

rela's wizard forms carry `visible_when` and `required_when` as predicate
expressions over `form.<field>`. A rela server that sends such a form as a
Halyard page compiles each expression to a condition when it loads the
form. The compiler uses the declared type of each field:

| rela | Field type | Condition |
|---|---|---|
| `form.x == 'a'` | single choice or text | `{"input": "x", "in": ["a"]}` |
| `form.x == 'a' or form.x == 'b'` | single choice or text | `{"input": "x", "in": ["a", "b"]}` |
| `form.x`, `form.x == true` | boolean | `{"input": "x", "is": true}` |
| `form.x ~= nil` | any | `{"input": "x", "filled": true}`, only if rela reads an empty input as `nil` |
| `a and b`, `a or b`, `not a` | | `all`, `any`, `not` |

A step's `visible_when` is joined with `all` into the `when` of each
field in the step.

Everything else is a load error, including:

- `form.x` on a field that is not boolean, because Lua treats any string
  as true;
- `==` on a list field or a number field;
- function calls, dates and references to `entity.*`.

The author then splits the form into steps that the server serves as
separate pages, or checks the rule on the server. Failing at load time is
the safe direction: a dropped condition would show the input to everyone.

## 5. Threat model

Assets: the user's data and the data of other users on the same server;
the integrity of what a submit writes; server capacity.

Attackers: a user who edits submits by hand; a client with a bug or an
older version; a server author who makes a mistake.

| # | Threat | Impact | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A user sends a value for an inactive input, for example `discount` while `kind` is not `staff`. Or the user sends `kind=staff` although the form does not offer it, to make `discount` active. | A field the form meant to hide is written. | The server checks shapes and choices first, then decides activity and treats inactive values as absent (6.5.2, section 15). `CheckValues` does all three. `CheckPage` reports `in` strings that are not among the choices. | A server that writes `values` without `CheckValues`, or a form with no `choices` on the controlling input. |
| T2 | A server author uses `when` to hide an input from users who may not set it. | Any user can send the value. | 6.5.2: a condition does not protect data; such an input does not belong in the form. Section 15. | Author error. |
| T3 | The client and the server decide activity differently, for example through a library bug, a version difference, or a page that changed between drawing and submit. | The server drops a value the user entered, or the user cannot submit. | One small set of rules, fixed value shapes, exact string comparison, and vectors for every rule. Unknown conditions degrade in the same direction on both sides. The server warns with `ignored` when it drops a value that is not empty. | A library bug that the vectors miss. |
| T4 | A client that does not implement 6.5.2 shows inputs that do not apply. | The user fills in values that are ignored, or is confused by extra inputs. | Such a client requires only `required: true` inputs, which never carry conditions. The server drops the values and warns with `ignored`. | Confusing forms on old clients. |
| T5 | A deeply nested or very large condition, or a long `multichoice` value against many `in` strings. | The client or server spends time or stack on evaluation. | At most 64 parts, depth 8 and 256 strings per `in`, checked while descending. The server checks shapes and choices before it evaluates. `in` is a set lookup. | A `multichoice` with no `choices` can still carry many items, bounded by the submit body limit. |
| T6 | A condition, or the label, choices or initial `value` of an inactive input, holds data the user may not see. | The page leaks it, although the input is hidden. | 6.5.2: these are page content and carry only data the user may see. Conditions read form inputs only, not records or the user. | Author error. |
| T7 | Values of inactive inputs land in URLs because a client that does not implement 6.5.2 sends them in a query form. | Values the user did not mean to submit reach logs. | The 6.5.1 rule on logged values holds for every input, active or not. | As for query forms. |
| T8 | A rela expression is compiled to a condition with different meaning, for example truthiness on a string field or `==` on a list. | An input shows when it should not, or is not required when it should be. | The compiler uses field types and accepts only the cases in section 4; anything else is a load error. | A bug in the compiler. Requiredness is still checked on the server. |

## 6. Decided questions

1. **JSON tree, not a string language.** No runtime needs a parser. The
   operators work on three value shapes, so there is no number model,
   date handling or type coercion to agree on.
2. **No functions, dates, numbers or record access.** rela's predicate
   engine has functions registered by the host, `today()`, typed dates
   and a float number model. In Halyard these would make the client and
   the server disagree: the client's clock differs from the server's,
   and `"1"` and `"1.0"` are different strings. Rules that need them stay
   on the server. rela's own experience shows the risk: its SPA evaluates
   wizard conditions with a permissive TypeScript engine, while the Go
   engine is strict, so the two can already disagree.
3. **No cap.** Without conditions, a client shows every input and
   requires none of the conditional ones. Gating with a cap would make
   the server send that same form to old clients. The rule that
   `required: true` never goes with a condition gives the same result
   with no negotiation.
4. **`requiredWhen` is a new member.** Changing `required` to accept a
   condition would change the meaning of a field (spec 14). An old client
   would read an object as an unknown value.
5. **Unknown means active.** Hiding an input on a condition the client
   cannot read could leave the user unable to submit. Showing it costs a
   confusing input at worst. An unknown `when` also switches off
   `requiredWhen`, so the user is never forced to fill in an input the
   server will drop. This is the opposite of selectors (6.2), which never
   match when unknown: an over-applied action is worse than a missing
   one, while a hidden input is worse than an extra one.
6. **Earlier inputs only, for both conditions.** This rules out cycles,
   gives one order of evaluation, and lets a terminal client know whether
   an input is required when it asks for it. `requiredWhen` could safely
   read later inputs, but the gain is small.
7. **Fixed submit value shapes.** Without them, a client that sends `3`
   for a number would read as empty to the server and silently drop a
   dependent value. Halyard is pre-1.0, so the stricter rule costs no
   compatibility.
8. **The server never fills in initial values.** It already reads an
   absent query name as empty (6.5.1). Doing the same for submits, and
   making the client send every active input, keeps one meaning for
   "absent".
9. **Hide only, no "disabled".** A generic client gains little from a
   greyed-out input, and it adds a third state to every rule.
10. **Choice options with `when` are left for later.** They would filter
    short dependent lists, such as regions by country. They raise a new
    question: what happens to a selected option that becomes hidden.

## 7. Design review

An independent review found these problems in the first draft. All are
fixed above.

- Submit values had no fixed shapes, so a value such as `3` read as empty
  and could drop a dependent value. Shapes now apply to every form, and
  the server refuses a wrong shape.
- The `active` vectors filled in initial values, which a server must not
  do. Absent now means empty everywhere, and the client sends every
  active input.
- An unknown `when` with a known `requiredWhen` could force the user to
  fill in an input the server drops. An unknown `when` now switches off
  `requiredWhen`.
- `required: true` together with `requiredWhen` was undefined.
- Query forms had no rule for requiredness on the server, for reading
  typed values from pairs, or for the `value` of inactive inputs.
- The server dropped values silently. It now warns with `ignored`.
- A user could activate a hidden branch with a choice the form does not
  offer. The server now checks choices before it decides activity.
- Clients could disagree on an empty `choice`, and on a value outside the
  choices.
- Depth and parts were not defined precisely enough for vectors.
- An attacker could make evaluation expensive with a long `multichoice`.
- An input of a type unknown to one side could read differently on each.
- Smaller points: gesture forms and drop twins, problems that name an
  inactive input, optimistic `set`, the empty and `""` cases of `in`,
  the 2.1 client requirement, raw JSON in the libraries, the Go package
  for `CheckValues`, the types in the rela mapping, the order relative to
  7.1, and data sent with inactive inputs.
