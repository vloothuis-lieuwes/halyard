# Client-side logic

Status: decided 2026-12-05. Halyard keeps only the condition tree of
`conditional-inputs.md` (option C). No expression language or data model.
Option D waits for a real need.

## Question

Should Halyard let a client run logic of its own while the user works,
and if so, how much? Other server-driven UI systems do more on the
client than Halyard:

- **A2UI v1.0** keeps a JSON data model per surface. Inputs write to it
  by JSON Pointer (`{"@path": "/form/email"}`). Components carry
  `@checks`: a list of `{"condition": {"@call": "required", "args":
  ...}, "message": ...}`. When any check fails, a button is disabled.
  The basic catalog has about fifteen functions (`required`, `regex`,
  `length`, `email`, `and`, `or`, `not`, formatters). A catalog may add
  functions, and a renderer that lacks one asks the agent to run it.
- **DivKit** has a string expression language (`@{a + b > 3 ? 'x' :
  'y'}`), nine value types, typed variables at three scopes, actions
  that set variables and switch `div-state` branches, user functions,
  and roughly 200 built-in function overloads. Some functions exist on
  only some platforms. When an expression fails, DivKit silently falls
  back to an old or default value.

Halyard today has none of this. A form has hints (`min`, `max`, `step`,
`minLength`, `maxLength`, `pattern`, 6.5), classes say which actions a
block offers (6.3), and optimism is a fixed list of kinds (6.7). The
proposal `spec/proposals/conditional-inputs.md` adds `when` and
`requiredWhen` with a small JSON condition tree.

## What users want, by case

| Case | Example | Needs client logic? |
|---|---|---|
| Conditional inputs | "Describe" only when "Kind" is "Other". | Yes, or a round trip per change. |
| Conditional requiredness | "Reason" required when "Urgent" is on. | Yes, same reason. |
| Enable or disable a submit | Disable "Save" until the form is valid. | Already covered: `required` and hints block the submit (6.5). |
| Validation beyond hints | "End date after start date"; "email looks like an email". | Cross-field checks need logic. Single-field checks mostly fit `pattern`. |
| Computed values | "Total = quantity × price" shown while typing. | Yes, needs numbers. |
| Local state toggles | Expand a section, switch tabs, show details. | Presentation only. A vocabulary or lens handles it without a language. |
| Dependent choices | Regions filtered by country. | Yes, or a `relation` input with a `source` (6.5.2). |

Only the first two cases have no good answer today. Dependent choices
already have `relation`. Local toggles belong to the vocabulary that
draws the page, as a lens or a block type, not to the core.

## Constraints

1. **The server decides.** Every rule a client runs is a hint. The
   server must re-run it, so the server side of any language must be as
   complete and as exact as the client side.
2. **Same result on Go, TS, Swift and Elixir.** Halyard's outline and
   vectors are byte-exact. Any logic must be testable the same way, with
   vectors in `spec/vectors`. Numbers, dates, string comparison and
   regular expressions are where runtimes differ: float formatting,
   integer range, time zones, Unicode case and normalization, regex
   dialects.
3. **Outline and terminal clients.** A terminal client asks inputs one at
   a time. Logic must be answerable in order, without a live data model
   or reactive bindings. A client that does not implement the logic must
   still let the user finish the task.
4. **Denial of service.** The page comes from the server but can carry
   user data. Evaluation must have a hard bound that every runtime checks
   while it walks, before it does any work.
5. **Small clients.** A new client in a new language should be a few
   days of work. Each feature adds to that cost forever.

## Options

### A. None

Keep the current model. Split dependent inputs into steps served as
separate pages, or show every input and let the server refuse.

- For: no new rules, no drift between runtimes, nothing to secure.
- Against: clumsy forms. `required` cannot be used on a dependent input.
  Real apps (rela's wizards) already have `visible_when` and
  `required_when` and cannot be served well.

### B. Server round trip on change

The client sends the values to the server on each change. The server
answers with a new form.

- For: one implementation of the logic, on the server. Any rule works.
- Against: actions cannot be patched (9), so each change is a whole
  page frame. Typed values need new rules to survive it. Latency on every
  keystroke or blur. Offline and slow links suffer. It is a large new
  mechanism for a small feature.

### C. A small declarative condition tree (the proposal)

JSON nodes `in`, `is`, `filled`, `all`, `any`, `not` over the values of
earlier inputs in the same form. Three value shapes only: boolean, list
of strings, string. At most 64 parts and depth 8. Unknown means active.

- For: no parser. No numbers, dates or coercion to agree on. About 100
  lines per runtime. Exact vectors are easy. Terminal clients evaluate in
  form order. An old client degrades safely: it shows every input and
  requires none of the conditional ones. The bound is checked while
  walking.
- Against: no cross-field comparison, no computed values, no numeric
  conditions such as "quantity > 10".

### D. C plus a few typed comparisons

Add to C a small number of operators on one input at a time, for
example `{"input": "qty", "gt": "10"}` on `number`, and `{"input":
"end", "after": {"input": "start"}}` on `date`. Use them for `when`,
`requiredWhen` and a new `check` (a condition with a message that blocks
the submit, like A2UI `@checks`).

- For: covers "end after start" and numeric thresholds. Still a JSON
  tree, still bounded.
- Against: a number model must be fixed for every runtime. `number`
  values are strings as typed ("1,5", "1e3", "007"). The spec must say
  how to parse them, which decimals are exact, and what a parse failure
  means. Dates are simpler (`YYYY-MM-DD` compares as text), but "today"
  depends on the client's clock and zone, so it must stay out.

### E. A full expression language (DivKit, Lua subset, CEL)

A string syntax with arithmetic, functions and variables. Computed
values and any validation become possible.

- For: expressive. Authors know the style.
- Against, for Halyard specifically:
  - Four runtimes each need a parser, a type checker and a function
    library that agree exactly. DivKit, with one vendor, still has
    functions that exist on some platforms only. rela already sees its
    TS and Go predicate engines disagree.
  - The server must run the same language to decide. It becomes a
    second implementation of the business rules, in a language the
    server does not otherwise use.
  - Bounding cost needs step counting in every interpreter.
  - A terminal or outline client must implement all of it, or lose the
    feature. "Ignore what you cannot evaluate" no longer degrades
    safely once values are computed and shown.
  - Silent fallback, as in DivKit, hides bugs. Strict failure makes the
    form unusable. Neither fits a protocol where the server decides.
  - It invites moving business logic to the client, which the protocol
    is designed against.

### F. A2UI-style data model and function catalog

A shared data model bound by JSON Pointer, checks that call named
functions, and a catalog that may add functions or ask the server to
run them.

- For: open-ended; validation can call the server.
- Against: a reactive data model is a second state alongside the page
  and its frames. Functions the renderer lacks become round trips, so
  this is option B with extra steps. Catalog functions differ per client,
  so the behaviour depends on the client. It does not fit outline or
  terminal clients.

## Comparison

| | A | B | C | D | E | F |
|---|---|---|---|---|---|---|
| Conditional inputs | no | yes | yes | yes | yes | yes |
| Cross-field checks | no | yes | no | some | yes | yes |
| Computed values | no | yes | no | no | yes | yes |
| Same result on every runtime | yes | yes | yes | with care | hard | no |
| Exact vectors | n/a | n/a | easy | moderate | hard | no |
| Terminal clients | yes | slow | yes | yes | costly | no |
| Safe for old clients | yes | no | yes | mostly | no | no |
| Bounded cost | yes | network | yes | yes | needs metering | needs metering |
| Cost per runtime | 0 | high | low | medium | very high | high |

## Recommendation

1. **Adopt option C as the proposal describes it.** It solves the two
   cases with no answer today, at low cost, with exact vectors and safe
   degradation. Its design already chose a JSON tree over a string
   language for the reasons above.
2. **Do not add an expression language (E) or a data model (F).** Both
   break the rules that make Halyard simple: one result on every runtime,
   outline and terminal clients that lose nothing, and a server that
   decides.
3. **Keep computed values on the server.** A total belongs in the page
   the server sends after a submit, or in a field the server fills. If
   live totals become a real need, define a vocabulary block type that
   shows one, not a core language.
4. **Keep cross-field validation on the server for now.** The server
   refuses with `invalid` and a path (8). The cost is one round trip on
   submit, which users already accept for other rules.
5. **Treat option D as a later, separate step,** taken only when a real
   app needs numeric or date conditions. It needs its own proposal with a
   number model and vectors. The proposal's JSON shape leaves room for it:
   a new operator is an unknown part on an old client, so the input stays
   active and the form still works.
6. **Do not add "disabled".** `required` and hints already block a
   submit. The proposal rejected a greyed-out state; this note agrees.
7. **Local toggles go to vocabularies.** Tabs, expanders and detail
   panes are presentation. A lens or block type handles them with no
   effect on submits.

## Relation to `conditional-inputs.md`

This note supports the proposal and adds no change to it. Points it
confirms:

- Decided question 1 (JSON tree) and 2 (no functions, dates, numbers)
  match options C and E above.
- Decided question 5 (unknown means active) is what makes later growth
  toward D safe.
- The size limits (64 parts, depth 8, 256 strings) are the DoS bound of
  constraint 4.

Points the proposal could state more plainly if it goes forward:

- That it is the whole of Halyard's client logic by design, so later
  requests for expressions are measured against this note.
- How a new operator is added: as a new form in the condition table,
  unknown on older clients, with vectors for both.

## Open questions

1. Is there a real app, besides rela, that needs numeric or date
   conditions now? If not, option D waits.
2. Should a `check` (a condition plus a message that blocks submit) join
   C, using only the existing operators? Example: "pick at least one
   tag" is `filled` on a `multichoice`, which `required` already covers.
   It is unclear whether any case needs it without D.
3. Should choice options carry `when` (decided question 10 left this
   open), or is `relation` with a server `source` enough for dependent
   lists?
4. Should a live computed value be a vocabulary block type with a fixed
   formula kind, such as "sum of these number inputs", rather than a
   language? That keeps it outside the core and lets clients ignore it.
5. Should conditions ever read data outside the form, such as a prop of
   the subject block? The proposal says no. Allowing it ties forms to
   vocabulary props, which the core never reads.

## Sources

- A2UI v1.0 specification and basic catalog guide, a2ui.org.
- DivKit documentation: expressions, variables, states, functions,
  divkit.tech.
- `spec/core.md` 6.1.3, 6.5, 6.7, 13, 15.
- `spec/proposals/conditional-inputs.md`.
