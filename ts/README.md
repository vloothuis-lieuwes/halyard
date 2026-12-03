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
| `applyFrame(page, frame)` | 9 | The new page, or `RELOAD` (`"reload"`). |
| `diff(old, next)` | 9 | A `page` or `patch` frame. |
| `optimisticMove`, `optimisticSet` | 6.7 | A new page. |
| `outline(page)` | 13 | The canonical outline text. |
| `escape(value)` | 6.6 | The percent-encoded value. |

HTTP binding (spec 11):

```ts
const client = new HalyardClient({ base: "https://example.test/halyard", token });
const page = await client.page("/board/tickets");
await client.stream(page.path, page.position, (frame) => { /* ... */ }, signal);
```

`PageSession` holds one page for a UI framework of your choice:

```ts
const session = new PageSession(client, "/board/tickets");
session.subscribe((s) => render(s.page, s.problems));
await session.load();
void session.watch(signal);
await session.submit(action, { subject: "TKT-1", target: "lane:done" });
```

`watch` applies stream frames and fetches the page again on a reload.
`submit` shows the action's optimistic change, then applies the outcome
frame. On a refusal it rolls the change back and sets `problems` (spec 7.3).

## Scripts

`npm run build`, `npm test`, `npm run typecheck`.
