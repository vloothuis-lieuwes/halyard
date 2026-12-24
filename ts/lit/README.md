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

A library may also replace the core control of `text`, of `longtext`, or
of `longtext` with one format (core 6.5), such as a Markdown editor:

```ts
r.input("longtext", markdownEditor, { format: "markdown" });
```

`input` throws for any other core type (`choice`, `relation`, `file` and
the rest), and for a format other than `markdown` or `x-...`. A `longtext`
with a format that has no control of its own uses the plain `longtext`
control, except `markdown`, which keeps the core one. Read-only inputs keep
the core display. See "Registered input controls" below for what a control
must do.

`colorInput` keeps text authoritative and opens a separate color dialog. The
native picker previews a color: **Use color** applies its current value to the
text, including black when the text was blank. Cancel or Escape dismisses the
color dialog without changing the text or canceling its parent form.
Applying an identical text value does not mark the parent form edited.
Surrounding whitespace is ignored when synchronizing a valid HEX value to the
picker, but is left intact in the text and submitted value. Blank and invalid
guidance is associated with the text input as its accessible description.
Register only types whose server accepts color text. Other custom renderers can use
`Renderers.input`.

**Registered input controls.** A control gets an `InputControl`:

| Member | Use |
|---|---|
| `id`, `labelId` | Put `id` on the focusable element. A control that is not an `<input>` or `<textarea>` sets `aria-labelledby` to `labelId`. |
| `part` | Set `data-hy-input-part` to it on a part drawn outside the control, such as a list attached to the body, so moving focus into it is not leaving the input. Return focus to the editor when it closes. |
| `label`, `props` | The block's label and decoded props. Show server text only through Lit text bindings. |
| `value` | The draft, else the server value. Replace the editor's content only when it differs from the text you last passed to `set`. |
| `set(text)` | Records the draft. Call it only for the user's edits; a call with the shown text and no draft does nothing. A one-line `<input>` inside may instead let its `input` events bubble. |
| `keep()` | Keeps the input of an autosave form, as a pick (core 6.5.4). |
| `enter()` | Keeps in an autosave form, else runs the form's main action when it has exactly one. Call it on Enter for `text`, on Cmd or Ctrl Enter for `longtext`, and prevent the key's default. |
| `suggest` | For a Markdown input with `suggest`: `entries`, `query(before)` (text from the start of the caret's text block to the caret; `start` counts code points in it) and `choices(q, signal?)` (waits the core pause, newest call only, cleaned, at most 50; `null` when replaced). Insert `insert` as inline Markdown. |

Leaving the input (focus moving out of the control) keeps it in an
autosave form. In an autosave form, Escape drops the draft unless the control prevented the key,
for example because it closed its own list. A control that shows Markdown
follows core 6.5.2: no raw HTML, no remote images, links only with `http`,
`https`, `mailto` or a server path. The web core control has no Markdown
preview, so there is none to share.

Region types (spec 10.2) come from vocabularies. Register each one the
client draws with its placement and navigation rule, as the vocabulary
defines them:

```ts
r.vocabulary(ui.manifest).region("halyard-ui.sidebar@1", { placement: "leading", rule: "reset" });
```

Only registered region types go in the caps. The menu page (spec 10.6)
shows first in the sidebar, as a `<nav class="hy-menu-page" data-hy-menu>`
landmark; leading regions show after it; trailing regions show after the
main screen. `overlay` regions show beside the sidebar, over the main screen,
while they hold a page; Escape closes their top page. Two more options
come from the vocabulary: `pages: 2` draws the two top pages side by side,
and `transient: true` closes the region when the screen changes:

```ts
r.region("halyard-components.flyout@1", { placement: "overlay", rule: "reset", pages: 2, transient: true });
```

Each region section carries `data-hy-region` (its id) and
`data-hy-region-type`; with 2 pages each page is a `.hy-region-column`.
`--hy-overlay` sets the width of one overlay page. A closed overlay, or a
closed second page, stays on view with the class `hy-leaving` while the
theme's CSS animation on it runs; it is inert and hidden from assistive
technology, and goes at once when the theme gives it no animation. A
renderer that draws
its own query form calls `host.openQuery(action, form, values)` on the
user's input, so a same-page query updates the page in place, also in a
region.

**Narrow windows.** Below 768px the app draws a phone layout and sets the
class `hy-narrow` on `.hy-app`. A tab bar (`nav.hy-tabbar`) at the bottom
holds Home, the main entries of the menu (spec 10.6), Menu and Search. It
keeps one screen stack in the browser history, so back goes back a screen
and a tab resets the stack as a menu entry does. A theme styles
`.hy-narrow`, not the window width, so it switches with the client. The Menu tab shows the menu page and the
regions whose narrow form is `menu` in a `.hy-menu-view` in place of the
main screen. With only Home and Menu there is no tab bar, and the header
gets a `.hy-menu-button` instead. A `leading` or `trailing` region whose
narrow form is `sheet` shows as a full-screen modal `.hy-sheet` behind a
`.hy-sheet-open` button in the screen header; the sheet closes on Escape,
its close button and a change of the screen stack. An `overlay` region
keeps its own form and covers the whole window while it holds a page. A vocabulary can set the narrow form and the button's name:

```ts
r.region("halyard-components.inspector@1", { placement: "trailing", rule: "push", sheetLabel: (p) => (p as { label?: string }).label });
```

`narrow` is `menu` or `sheet`; without it, `leading` regions go in the menu
view and the others are sheets. For the safe-area insets around the tab
bar, the host page needs `viewport-fit=cover` in its viewport meta tag.

The sidebar has a drag handle on its edge (`.hy-sidebar-resize`, a
`separator`). Drag it, or focus it and use the arrow keys (Shift for bigger
steps, Home and End for the limits), to set a width from 160 to 560 CSS
pixels; double-click resets it. The app sets `--hy-sidebar` on itself and
keeps the width in `localStorage` under `halyard.sidebarWidth`, a layout
preference only. A stored value that is not a number is ignored.

The head of the sidebar shows the app's name and a hide button
(`.hy-sidebar-toggle`). Hidden, the sidebar stays drawn but `hidden`, and
a show button (`.hy-sidebar-show`) leads the main area. Ctrl-\ or ⌘\
toggles it. The choice is kept in `localStorage` under
`halyard.sidebarHidden` (`"1"` or absent). The sidebar shows again when a
leading region gets a page.

A lens that draws the menu page may draw the head itself: while it draws,
it calls `host.menuHead({ title, after })`. When that returns true (the
menu page in the app's sidebar or menu view), the app draws `title` inside
the menu page's decorations, then `after`, at the top of the menu's
`<nav>`, and keeps the app's name for screen readers only. The lens then
leaves them out of the page. `host.menuHead()` without an argument only
asks.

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

### Saving before leaving a form

On a submit button that stores a form, set
`props: { "halyard.saveBeforeLeave": true }` to offer that button alongside
Discard and Cancel when a region is replaced or closed, or when leaving
through the shell menu or search. The client uses the button's label,
validation, confirmation and submit path. Return a plain stored outcome to
continue to the requested destination. A server navigation takes precedence.
Refusals and warnings stop the pending transition.

The client only offers a save for one affected dirty form with one marked
non-danger button. Otherwise the ordinary discard confirmation applies.
Changes already submitted by autosave finish before the switch. Closing a
browser tab still uses the browser's own unload warning.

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

## Optional form presentation

A web client can respond to edits in a submit form without a round trip.
Register a synchronous function on its renderers. The key names an entry
in the submit action's free-form `props`. For example, an action carrying
`{"props":{"example.delivery":true}}` can use this extension.

```ts
renderers.formPresentation("example.delivery", (enabled, values) => {
  if (enabled !== true) return new Map();
  return new Map([["address", values.get("delivery") === "ship" ? "required" : "hidden"]]);
});
```

The function receives the named configuration and the current values of
this form alone. Return advice by input name. The first matching extension
in action and registration order wins. A hidden input stays mounted and
keeps its draft while the form is open. Submitting uses the original value
for that input. An input named in a server refusal becomes visible for
correction. A rule cannot hide a statically required field or require a
read-only field. Query forms keep their core behavior. On an autosave form,
the client checks additional requirements only on the edited input. Inputs
with pending changes or errors stay visible until resolved. A visibility
change alone never submits a value.

A second, optional rule hides the form's own actions while the draft does
not need them, such as a "Post" button while a comment box is closed.
Register it under the same kind of key; it returns the ids of the actions
to hide.

```ts
renderers.formActionPresentation("example.delivery", (_config, values) =>
  new Set(values.get("delivery") === "ship" ? [] : ["ship"]));
```

A hidden action is not drawn, wherever its scope places it. Enter, its key
and `host.submit` do not run it. Every action shows again after the server
refuses a value of the form, and when the rule throws. Lit also shows it
while its submit waits, and the Go terminal while an input has an error.
The rule does not apply to an autosave form. A renderer that takes form actions from the
resolver asks `host.formActionHidden(action)`. The Go terminal and the
Swift client offer the same hook as `FormActionPresentation` and
`formActionPresentation`. A Go lens that draws form actions itself gets no
such check, but a hidden action does not run. The Go terminal shows every action when the rule
panics. A Swift rule cannot throw, and a trap in it ends the app.

A vocabulary may also draw a `boolean` input that carries one of its
decorations, such as a toggle button:
`renderers.input("boolean", render, { decor: "acme.toggle@1" })`. The
control sees `value` `"true"` or `"false"` and sets the same strings; the
draft stays a boolean. A boolean without that decoration, or in a client
that does not draw the decoration, keeps the core checkbox.

The server must provide a usable complete form and check all submitted
values. Clients without the extension, or with a failing extension, show
that complete form. Never use presentation rules for permissions, deletion
or server validation. Treat the configuration as data, never executable code.

## Responsive regions

A vocabulary can place a trailing region at a dedicated block in the main
screen. Use an area block outside forms, with no row actions of its own.
The block must be drawn by the layout. Choose a stable, screen-unique
region ID for each instance, including instances of a reusable group.

```ts
renderers.region("areas.panel@1", {
  placement: "trailing", rule: "push", transient: true,
  area: (id) => ({
    type: "areas.slot@1", block: id,
    drill: (available) => available < 840,
  }),
});
```

The example binds the block with the same ID as the region. The vocabulary
can instead decode the region props to choose a slot and size policy.
The client measures the nearest placed list, block list or ancestor with
`data-hy-area-group`, in CSS pixels. Give that group a width independent
of its children. The area has `data-drill` when it uses a full-screen
detail and `data-empty` when there is no page. A layout can reclaim space
for the list in either case. A missing slot falls back to the trailing
region. Without ResizeObserver the shell's narrow state supplies the default.

A region's optional path supplies its default content. In drill mode a
button opens that content on demand. Its session still loads normally.
An open action targeting the region selects a detail. Back closes the
selection with the normal save guard. Changing width keeps the session.
If several selected areas shrink together the active one opens and the
others remain accessible by button. The optional `initialAction` names a
page-level open action for a direct selection when entering a screen.
Only one selection is initialized. Its action must have a concrete path
and target the same region. The application owns the shareable URL.

### Try the examples

Run `npm run example:build` then `npm run example:preview`. The examples
use fixtures in the preview server, with changes held in memory until
restart. No separate backend is needed.

- [Planner](http://localhost:4173/?areas=planner) opens tasks above a
  full-width workload row. Enter `reject` as a name and try saving on Back.
- [Dashboard](http://localhost:4173/?areas=dashboard) has independent task
  and risk selections. Select both, focus an edit and shrink the window.
- [Embedded](http://localhost:4173/?areas=embedded) constrains the planner
  inside a wide window. Open the summary and a task separately.
- [Direct selection](http://localhost:4173/?areas=selected) opens a task
  on arrival. Back returns to the list without reopening the task.

## Named views

When the host supplies `navigationTools`, open Cmd+K or Ctrl+K on a screen
with a query form targeting that screen. Expand **Save current view** to name
the applied filters and sort. Open an existing view from the same section or
type its name in the palette. Saving the same name replaces it. Use × to
remove it.

Names and writable query fields are local to the browser profile, server and
page path. They are shared by users of that browser profile. Other query
parameters come from the current page. No pending edits are captured.

## Replay a journey in Chromium

Run `npm ci && npm run build` in `ts`, then in `ts/lit` run:

```sh
npm ci
npx playwright install --only-shell chromium
npm run example:build
npm run test:journeys
```

The Playwright test starts the built preview on localhost:4173 and three
fresh Go demo stores on loopback ports 7730 through 7732. Leave those ports
free. The [move recording](journeys/move.json) is one step selected from
a two-actor explorer walk with seed 42. Replay it with the Halyard CLI
against a fresh demo, or use the browser adapter to exercise both the
drag gesture and the keyboard menu on a narrower viewport. The test
compares submitted payloads and checks the destination after reloading.
Only promote steps whose initial data the fixture can reproduce.

The browser property test generates eight single-card moves with Go
against a separate in-memory store. It attaches the trace to the test
result and replays the actions in Chromium against the third fresh demo.
It varies viewport size and checks keyboard focus, control visibility,
hit testing, horizontal overflow, submit payloads, uniqueness and lane
membership after reload. A separate dialog test exercises focus recovery
after responsive layout changes. To try a different generation seed, run
`HALYARD_BROWSER_SEED=101 npm run test:journeys`. The current adapter
supports board moves, not arbitrary application actions.
