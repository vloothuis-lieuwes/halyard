# @sourcehaven/halyard

The TypeScript runtime for Halyard, a server-driven UI protocol. It follows
`../spec/core.md` and passes every test vector in `../spec/vectors`. It is
ESM, written in strict TypeScript and has no runtime dependencies. It runs in
browsers and in Node.

## API

Types: `Page`, `Block`, `Markup`, `Link`, `Action`, `Scope`, `Target`,
`Class`, `Problem`, `Submit`, `Outcome`, `Frame`, `Patch`, `Shell`,
`MenuEntry`. Manifest types: `Manifest`, `TypeDef`, `Struct`, `Member`,
`TypeRef`, `DecodeResult`, `DecodeProblem`, `PropTypes`, `FallbackEntry`,
`FallbackExpr`.

Core functions:

| Function | Spec | Result |
|---|---|---|
| `tree(page)` | 4.3 | The resolved tree. Throws `InvalidPage`. |
| `validate(page)` | 12 | An `InvalidPage` with a `code`, or `null`. |
| `flatten(root)` | 4.4 | `{blocks, markup}` from a tree. |
| `new Resolver(page, {catalog, caps, offers})` | 6 | `pageActions`, `markupActions`, `blockActions`, `fieldActions`, `dropTargets`, `dropAction`, `runs`, `applies`, `whyNotRun`, `whyNotUsable` (the last three for developer tools), `fill`, `query`, `preconditions`, and for forms (6.5) `isForm`, `isFormAction`, `isQueryForm`, `formOf`, `formActions`, `enterAction`, `formBlocks`, `formInputs`, `formValues`, `autosaveAction`. The functions `actionForm`, `isFormAction` and `isQueryForm` read an action's `form` member. `catalog` (default: the baseline) and `caps` (a list of names or a predicate; default: none) say which vocabulary action kinds the client runs (6.1.1). `offers` leaves out an action for whose props the client has nothing to do (6.1.3). |
| `applyFrame(page, frame)` | 9 | The new page, `RELOAD` (`"reload"`) or `GONE` (`"gone"`; the problem is `frame.gone`). |
| `diff(old, next)` | 9 | A `page` or `patch` frame. |
| `optimisticMove(page, id, target)`, `optimisticSet(page, types, id, field, value)` | 6.7 | A new page. |
| `optimistic(page, submit, {types, kinds})` | 6.7 | The page with the submit's change, or `null`. `types` looks up prop types for `set`; `kinds` adds vocabulary kinds. |
| `display(confirmed, pending, {types, kinds})` | 7.3 | The page shown with the pending submits applied in order. |
| `refreshPreconditions(submit, answers)`, `frameBlock(frame, id)` | 7.3 | A queued submit's preconditions updated from its own earlier answers; the block with an id in a frame, else the markup (a form) with it. |
| `new SSEParser()`, `readFrames(body)` | 11 | Frames from event-stream text or a response body. |
| `streamStatus(status)` | 11 | What to do with a stream answer: `frames`, `static`, `gone` or `retry`. |
| `outline(page)` | 13 | The canonical outline text, over the baseline. |
| `parseTypeName(name)`, `isTypeName(name)`, `namePart(name)`, `isCoreWord(word)` | 2.1, 6.1.1 | Type names: only `vocab.name@major`, compared byte for byte. `BASELINE_ENTRY`, `BASELINE_INPUT`, `BASELINE_SECTION`, `BASELINE_FORM` and `BASELINE_RELATED` are the baseline types. |
| `formatCaps(names)`, `parseCaps(list)`, `parseCapsValue(value)`, `capsHash(names)`, `capsSnap(profiles, posted)` | 18.2 | A caps list, the names a server keeps from it, a list or a token, the caps hash (synchronous SHA-256), and the token a closed-mode server answers to `POST {base}/caps`. |
| `filterActionKinds(page, caps)`, `filterActionKindsFrame(frame, caps)` | 18.3 | For a server: the page without actions of a vocabulary kind outside the caps. |
| `escape(value)` | 6.6 | The percent-encoded value. |
| `parseQuery(path)` | 6.5.1 | The query of a path as ordered pairs, with repeated names kept. |
| `queryValues(type, value)`, `initialValue(props)`, `submitValue(type, pairs)`, `MAX_PATH` | 6.5, 6.5.1 | The parts `Resolver.query` and `Resolver.formValues` use: the values an input gives (`null` for a wrong shape), an input's initial value from its props, the typed value a submit sends, and the 2048-byte limit. |
| `needsInput(outcome)`, `NEEDS_INPUT`, `NEEDS_INPUT_LIMIT` | 7.2 | The path a `needs_input` refusal asks for input at, or `null` for an ordinary refusal. `outcomeNav` opens it with intent `task`. |
| `regionsOf(page, shell)`, `regionOpen(regions, stacks, from, action)`, `regionNavigate(rule, stack, nav)`, `regionKeep(before, after, stacks)`, `regionProblems(regions)`, `new RegionTracker(queue, opts)` | 10.2 | The region entries of a screen, bad ones dropped; the region stacks after an `open` action with `region` (`null`: open as a screen); the screen stack after navigation from a region page and whether its top page closes; the stacks kept when the screen changes; the strict check of a list; the region stacks of the current screen with one session per shown page, which submits without a `stack`. |
| `menuOf(shell, page)`, `menuEntries(resolver)`, `mainEntries(resolver or entries)`, `menuKeys(resolver or entries)`, `currentEntry(entries, path)`, `menuOpen(regions, stacks, entry, task)`, `menuNavigate(stack, entry)`, `menuPathProblems(shellOrPage)`, `menuProblems(resolver)`, `tooManyMainEntries(resolver or entries)` | 10.4, 10.6 | The menu path of a screen (`null`: none); the entries of a menu page, its main entries (at most 3) and its navigation keys; the entry to mark as current; the region stacks after choosing an entry with `region` (`null`: open as a screen); the screen stack after choosing an entry as a screen (a task, else a reset); the strict checks of a `menu` path and of a menu page (more than 3 main entries, counted before the limit and before repeated paths are removed). |
| `isBulk(action)`, `bulkActions(resolver, ids)`, `check(page, submit)`, `MANY_CAP`, `MAX_SUBJECTS` | 6.8 | Whether an action is a bulk action; the bulk actions that apply to every selected block; the server-side re-check of a submit, bulk or not, as `{action}` or `{problem}`. |
| `relationPath(source, text)`, `relationChoices(page)` | 6.5.2 | The path a relation input fetches for the typed text (`null`: treat the input as text); the choices from the source page. |
| `createEntries(create, text)` | 6.5.2 | The create controls of a relation input: each entry's path with the search text as `q`. |
| `suggestEntries(suggest)`, `suggestQuery(entries, text, caret)`, `suggestChoices(page)` | 6.5.2 | The suggestion entries of a Markdown input a client uses; the trigger and query before the caret (in code points); the choices of a suggestion page with their cleaned `insert`. |
| `client.upload(file, name?, signal?)`, `UPLOAD_CAP`, `UPLOAD_HEADER`, `UPLOAD_PART` | 11.1 | The upload id to submit as a `file` value. Sends one `Halyard-Upload: 1` header. Throws `ProblemError` on 400, 403, 413 or 429. |
| `capsFallbackPage(page, caps)`, `capsFallbackShell(shell, caps)`, `capsFallbackFrame(frame, caps)` | 18.3 | What a server leaves out for the caps (region entries whose type is not in the caps, `many`, form actions of forms with a `file` input, navigation), after the type fallback. |

Manifests (spec 16 to 19, `spec/manifest.md`):

```ts
const catalog = new Catalog(await client.manifests());
const r = catalog.decode("block", block.type, block.props); // {value, problems, ok} or null
```

`Catalog` holds the baseline and the given manifests, the baseline first and
the others in code-point order of their vocabulary. The baseline manifest
object in the list is skipped, so the server's list can be passed as is;
another manifest named `halyard` throws. It has
`types()`, `kind(name)`, `decode(kind, name, props)`, `propTypes` and
`caps()`. `decodeProps` and `encodeProps` work on one manifest.
`baselineCatalog()` is the baseline only. The namespace `baseline` holds the
generated baseline code, such as `baseline.decodeEntryV1`.

Map keys are short (`card@1`); the full name is the vocabulary, `.` and the
key (`demo.card@1`). Every other reference is a full name. The constructor
throws when the set is not valid (`spec/manifest.md` 3): a vocabulary given
twice, a `requires` that lists `halyard`, is not in the set or forms a
cycle, a lens list, member struct or fallback target that names a
vocabulary outside `halyard`, its own and `requires`, or does not resolve,
an `appliesTo` type of the set that is not a block or markup type, and a
fallback with props that do not fit the target or a cycle (6.1). It does
not check members and defaults of each manifest on its own.

Type fallback (`spec/manifest.md` 6), for tools and tests that act as a
server:

```ts
const out = applyFallback(catalog, parseCaps(caps) ?? [], page, { strict, report });
const frame = fallbackFrame(catalog, caps, outcome.frame); // null: send the page instead
const shell2 = capsFallbackShell(applyShellFallback(catalog, caps, shell), caps);
```

`applyFallback` rewrites every item outside the caps and the baseline and
adjusts selectors and placeholders. A region type has no last resort: a
region entry with no route is removed, and reported only when a candidate
failed. `applyShellFallback` does the same for the shell's regions. It returns `page` itself when nothing
changes and never modifies it. `report` gets each problem without values.
With `strict`, the first problem throws `FallbackError`. `evalExpr`,
`resolvePointer`, `fillTemplate`, `templateText` and `fallbackCandidates`
expose the parts.

`halyard gen` (in `../go/cmd/halyard`) writes typed code for a vocabulary:
an interface, `decodeX` and `encodeX` per type, the `manifest` and its
`names`. Point `-ts-import` at this package.

HTTP binding (spec 11):

```ts
const client = new HalyardClient({ base: "https://example.test/halyard", token, caps: names });
const page = await client.page("/board/tickets");
await client.stream(page.path, page.position, (frame) => { /* ... */ }, signal);
```

The client sends the caps hash of `caps` with every shell, page, submit and
stream request (spec 18.2.2). On 409 with code `caps-unknown` it posts the
list to `POST {base}/caps`, retries with the token the server answers and
keeps it; a stream reconnects at once. `capsToken` starts from a stored
token, and `onCapsToken` reports a new one. `token` may be
a function; it is then called for every request. `catalog()` and
`manifests()` fetch the server's types and manifests. `stream` stops after a
`gone` frame. Its optional `onOpen` runs once the
server accepts the stream. On a 204 answer it resolves to `"static"`: the
page has no live updates.

`PageSession` holds one page for a UI framework of your choice. Its
submits go through a `SubmitQueue`, made once per client:

```ts
const queue = new SubmitQueue(client, { timeout: 30_000 });
queue.subscribe((e) => report(e.submit, e.result, e.detached));
const session = new PageSession(queue, "/board/tickets", {
  types: catalog.propTypes,
  kinds: vocabularyKinds,
});
session.subscribe((s) => render(s.page, s.problems, s.gone, s.takeFocus()));
await session.load();
void session.watch(signal);
await session.submit(action, { subject: "TKT-1", target: "lane:done" });
```

The queue sends submits one at a time, in the order made, across all pages
of the client (spec 7.3). An action with `order: "any"` and no `touches`
skips the queue. Just before it sends a submit, the queue updates its
preconditions with the tokens of its own earlier writes
(`refreshPreconditions`), so quick edits of one field are not refused as
`stale`. When a submit is refused, the queued submits on the same subject
are dropped. When a result is unknown (a timeout, counted from sending; a
network failure; a server error), every queued submit is dropped and
nothing is sent again. Every result, and every dropped submit, is reported
to the queue's subscribers. Close the queue, and make a new client and
queue, when the user changes.

The session keeps the confirmed page and the submits it does not yet
reflect (`pending`). `page` is the confirmed page with their optimistic
changes applied in order. Each outcome applies its frame, or fetches the
page when the frame may be older than the page, and removes its change in
the same step. `problems` and `warnings` are kept per subject until a new
submit on that subject. `focus` is set when the page's latest outcome
names an id on the page.

`submit` throws `SubmitDropped` for a submit that was not sent. Its signal
cancels the submit, and the later queued submits on its subject, until it
is sent; after that the signal is ignored. `close()` stops the stream and
detaches the page: its submits are still sent and reported, but their
frames are not applied.

`watch` applies stream frames, fetches the page again on a reload, and
reconnects from the confirmed position with backoff when the stream ends
or fails. `stream` reports `idle`, `connecting`, `live` or `reconnecting`.
A `gone` frame, or a 403, 404 or 410 answer to the stream, sets `gone`; the
session then stops streaming and refuses submits. A 204 answer means the
page is static: `watch` ends without a reconnect, `stream` goes back to
`idle` and the page stays as fetched.

Development tools can show local edits with `setOverlay(fn)`: `page` is
then `fn(base)`, where `base` is the page without them, and `overlaid` is
true. `confirmed` and `read()` never see the edits. While an overlay is
set, `submit` throws `SubmitDropped` with reason `sandboxed`. `hold(true)`
holds stream frames instead of applying them; `held` counts them,
`flush()` applies them and keeps holding, and `hold(false)` applies them
and stops. A `gone` frame is never held. Past `MAX_HELD_FRAMES`, or when a
fetch or outcome installed a newer page meanwhile, the release fetches
the page again instead of replaying the frames.

## Scripts

`npm run build`, `npm test`, `npm run typecheck`.
