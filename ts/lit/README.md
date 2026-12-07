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
import { createApp } from "@sourcehaven/halyard-lit/app";
import "@sourcehaven/halyard-lit/style.css";
import { tasks } from "./renderers.js";

const app = createApp({ vocabularies: [tasks], server: "/halyard" });
app.token = token; // a property, never an attribute
document.body.append(app);
```

A vocabulary is an object: `{ manifest, renderers, stylesheet }`.
Importing it registers nothing. `createApp` and `new Renderers({
vocabularies })` register the baseline first, then the given
vocabularies. They throw on a vocabulary given twice, one named
`halyard`, a `requires` that is not registered, and a vocabulary whose
`renderers` registers a type its own manifest does not declare. Caps come
from the registered views. The client sends their caps hash and posts the
list to `POST {base}/caps` when the server does not know it. Type names are
full names, such as `tasks.task@1`.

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

An app input type (core 6.5), such as `acme.color`, uses a text input
unless the client registers a control for it:

```ts
import { colorInput, Renderers } from "@sourcehaven/halyard-lit";
const r = new Renderers().input("acme.color", colorInput);
```

`input` throws for a name that is not an app type, so core types keep their
own controls.

`colorInput` keeps text authoritative and opens a separate color dialog. The
native picker previews a color: **Use color** applies its current value to the
text, including black when the text was blank. Cancel or Escape dismisses the
color dialog without changing the text or canceling its parent form.
Applying an identical text value does not mark the parent form edited.
Surrounding whitespace is ignored when synchronizing a valid HEX value to the
picker, but is left intact in the text and submitted value. Blank and invalid
guidance is associated with the text input as its accessible description.
Register only types whose server accepts color text. Other custom renderers can use
`Renderers.input`: they get an `InputControl` (`id`, `label`, the decoded
input block `props`, the `value` to show and `keep`), must render the
authoritative text input with the provided id, preserve its required state,
and let its `input` events bubble: the client reads what the user typed from
them. After a pick, a control calls `keep()` so an autosave form sends it;
Enter and leaving keep it as for text. A control shows server text only
through Lit text bindings.

Region types (spec 10.2) come from vocabularies. Register each one the
client draws with its placement and navigation rule, as the vocabulary
defines them:

```ts
r.vocabulary(ui.manifest).region("halyard-ui.sidebar@1", { placement: "leading", rule: "reset" });
```

Only registered region types go in the caps. Leading regions show in the
sidebar instead of the shell's `nav`; trailing regions show after the main
screen.

The sidebar has a drag handle on its edge (`.hy-sidebar-resize`, a
`separator`). Drag it, or focus it and use the arrow keys (Shift for bigger
steps, Home and End for the limits), to set a width from 160 to 560 CSS
pixels; double-click resets it. The app sets `--hy-sidebar` on itself and
keeps the width in `localStorage` under `halyard.sidebarWidth`, a layout
preference only. A stored value that is not a number is ignored.

A renderer gets an item with the typed props, the block, its actions,
`perform`, `open`, `field` and `generic`; `item.host` has the lens hooks.
Show server text only through Lit text bindings: never `unsafeHTML` or
`innerHTML`, and never a server value in a `src`, `style` or `on*`
attribute. Link to a page path only with `host.link` or `host.href`, and
load an image only from `host.asset`.

An input block (`halyard.input@1`) renders a `longtext` input as a
`<textarea data-hy-input>`, where `data-hy-input` is the block id. When
the input has a `format`, the textarea also carries it as
`data-hy-format`, such as `data-hy-format="markdown"`. An app can put its
own editor over such a textarea, matched by format. The editor keeps the
textarea's `value` equal to its text and dispatches a bubbling `input`
event when it changes, because the client reads typed values from those
events.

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
