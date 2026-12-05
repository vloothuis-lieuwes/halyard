# @sourcehaven/halyard-lit

The web client of Halyard, built with Lit. It draws pages from any Halyard
server, follows the stream, and keeps the screen stack of spec 10.1 in the
browser history. `DESIGN.md` describes it, with its threat model.

## Use

```bash
halyard gen -ts src/tasks.gen.ts tasks.json
halyard gen -lit src/renderers.ts -lit-types ./tasks.gen.js tasks.json
```

`-lit` writes a scaffold once and never overwrites it. Edit its views, and
delete the registration of a type you do not want to draw.

```ts
import { Renderers } from "@sourcehaven/halyard-lit";
import "@sourcehaven/halyard-lit/app";
import "@sourcehaven/halyard-lit/style.css";
import { registerTasks } from "./renderers.js";

const r = new Renderers();
registerTasks(r);

const app = document.querySelector("halyard-app")!;
app.renderers = r;
app.token = token; // a property, never an attribute
app.server = "/halyard";
```

`<halyard-app>` takes `server`, `routing` (`path`, the default, `hash` or
`memory`) and `allow-insecure` as attributes. It takes `renderers`,
`token`, `fetch`, `files` and `asset` as properties:

- `fetch` replaces the request function, for an app with a cookie session.
  Without it, no cookies are sent. Its server must check the origin of
  every state-changing request.
- `files` moves uploads and downloads. Default: uploads through the
  client. `null` turns uploads off, and the client then does not list
  `upload@1`.
- `asset` maps a server path to an image URL. Default: no images.
- `footer` returns extra content for the foot of the sidebar, such as a
  theme switch. It is the app's own content, never server text.

With `path` routing, serve the app for every path of its origin.
It renders into the light DOM. `style.css` is optional and is themed with
the `--hy-*` custom properties.

Region types (spec 10.2) come from vocabularies. Register each one the
client draws with its placement and navigation rule, as the vocabulary
defines them:

```ts
r.vocabulary(components).region("sidebar@1", { placement: "leading", rule: "reset" });
```

Only registered region types go in the caps. Leading regions show in the
sidebar instead of the shell's `nav`; trailing regions show after the main
screen.

A renderer gets an item with the typed props, the block, its actions,
`perform`, `open`, `field` and `generic`; `item.host` has the lens hooks.
Show server text only through Lit text bindings: never `unsafeHTML` or
`innerHTML`, and never a server value in a `src`, `style` or `on*`
attribute. Link to a page path only with `host.link` or `host.href`, and
load an image only from `host.asset`.

Serve the app with a Content Security Policy that enforces Trusted Types
(`require-trusted-types-for 'script'; trusted-types lit-html`), as the
example does.

Serve the Halyard server over HTTP/2 or HTTP/3. Each screen has its own
stream, and a navigation ends one stream and opens the next. Over HTTP/1.1
that closes the connection, so every navigation opens a new TCP and TLS
connection, and each open tab holds one of the browser's few connections
to the origin.

## Example

The example uses the shared demo server `go/cmd/halyard-demo`. Its types
come from `go/cmd/halyard-demo/tasks.json`.

```bash
cd go && go run ./cmd/halyard-demo
```

```bash
cd ts && npm ci && npm run build && cd lit && npm ci && npm run example
```

Open http://localhost:5173. Vite proxies `/halyard` to the demo server.
`npm run example:build` and `npm run example:preview` serve the built app
with its policy.

## Develop

The package requires the core as `file:..`, so build the core first. Then
`npm run typecheck` and `npm test`.
