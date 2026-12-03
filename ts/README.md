# @sourcehaven/halyard

The TypeScript runtime for Halyard, a server-driven UI protocol. It follows
`../spec/core.md` and passes every test vector in `../spec/vectors`. It is
ESM, written in strict TypeScript and has no runtime dependencies. It runs in
browsers and in Node.

## API

Types: `Page`, `Block`, `Markup`, `Link`, `Action`, `Scope`, `Target`,
`Class`, `Input`, `Problem`, `Submit`, `Outcome`, `Frame`, `Patch`, `Shell`,
`NavItem`.

Core functions:

| Function | Spec | Result |
|---|---|---|
| `tree(page)` | 4.3 | The resolved tree. Throws `InvalidPage`. |
| `validate(page)` | 12 | An `InvalidPage` with a `code`, or `null`. |
| `flatten(root)` | 4.4 | `{blocks, markup}` from a tree. |
| `new Resolver(page)` | 6 | `pageActions`, `markupActions`, `blockActions`, `fieldActions`, `dropTargets`, `dropAction`, `fill`, `preconditions`. |
| `applyFrame(page, frame)` | 9 | The new page, `RELOAD` (`"reload"`) or `GONE` (`"gone"`; the problem is `frame.gone`). |
| `diff(old, next)` | 9 | A `page` or `patch` frame. |
| `optimisticMove`, `optimisticSet` | 6.7 | A new page. |
| `optimistic(page, submit, kinds?)` | 6.7 | The page with the submit's change, or `null`. `kinds` adds vocabulary kinds. |
| `display(confirmed, pending, kinds?)` | 7.3 | The page shown with the pending submits applied in order. |
| `new SSEParser()`, `readFrames(body)` | 11 | Frames from event-stream text or a response body. |
| `outline(page)` | 13 | The canonical outline text. |
| `escape(value)` | 6.6 | The percent-encoded value. |

HTTP binding (spec 11):

```ts
const client = new HalyardClient({ base: "https://example.test/halyard", token });
const page = await client.page("/board/tickets");
await client.stream(page.path, page.position, (frame) => { /* ... */ }, signal);
```

`stream` stops after a `gone` frame. Its optional `onOpen` runs once the
server accepts the stream.

`PageSession` holds one page for a UI framework of your choice:

```ts
const session = new PageSession(client, "/board/tickets", { kinds: vocabularyKinds });
session.subscribe((s) => render(s.page, s.problems, s.gone, s.takeFocus()));
await session.load();
void session.watch(signal);
await session.submit(action, { subject: "TKT-1", target: "lane:done" });
```

The session keeps the confirmed page and the submits without an outcome
(`pending`). `page` is the confirmed page with their optimistic changes
applied in order (spec 7.3). Several submits may be pending at once. Each
outcome removes its submit, applies its frame to the confirmed page, sets
`problems` or `warnings`, and sets `focus` when it names an id on the page.

`watch` applies stream frames, fetches the page again on a reload, and
reconnects from the confirmed position with backoff when the stream ends
or fails. `stream` reports `idle`, `connecting`, `live` or `reconnecting`.
A `gone` frame, or a 403, 404 or 410 answer to the stream, sets `gone`; the
session then stops streaming and refuses submits.

## Scripts

`npm run build`, `npm test`, `npm run typecheck`.
