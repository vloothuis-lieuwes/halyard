# Halyard DevTools

A browser extension for developers of Halyard apps that use the Lit client
(`ts/lit`). It adds:

- a **Halyard** pane in the Elements panel. Select an element of the page
  (or use the picker), and the pane shows what `<halyard-app>` says about
  it: the block, markup entry or mark under it, whether the client draws
  it with a registered view or as unsupported (and why), its props,
  typed fields, decorations, place in the tree, class and version tokens,
  every action of its levels with whether the client offers it and why
  not, the page's title, path, position, facts, warnings and reported
  problems, its outline and the whole page as JSON. The session snapshot shows stream
  state, confirmed position, edit overlay status and pending actions with
  their subjects and precondition field names. It omits submit values.
- a **Halyard** panel with a button that toggles the overlay of
  `@sourcehaven/halyard/lit/inspect`, when the app loads it. The overlay's
  edit mode (`@sourcehaven/halyard/lit/inspect-edit`) is in the page, not
  in this pane.

To record events, select an element inside the page in Elements. In the
console run `document.querySelector("halyard-app").inspectContext($0).session.recordHistory(true)`.
Reselect the element to refresh **5 session**. Its history holds the last
100 events in order, including stream frames, queue results and reload
reasons. Recording starts empty and keeps no payloads. Pass `false` to
stop and clear it. Closing the session also clears it.

The extension asks for no permissions. It evaluates two fixed expressions
in the inspected page and shows the answers in the browser's own object
viewer. It has no build step and no dependencies.

## Load it

Chrome or Edge: open `chrome://extensions`, turn on Developer mode, choose
**Load unpacked** and pick this folder.

Firefox 109 or later: open `about:debugging#/runtime/this-firefox`, choose
**Load Temporary Add-on** and pick `manifest.json`. Firefox removes an
unsigned add-on when it restarts.

Open DevTools on a page of the app after loading.

## In the app

The pane needs `HalyardAppElement.inspect` from `@sourcehaven/halyard-lit`.
For the overlay, import it in development only:

```ts
if (import.meta.env.DEV) void import("@sourcehaven/halyard/lit/inspect");
```

The import adds a small toolbar at the bottom left of the page.
**Outline** draws the boxes. **Pick** lets you point at an item and click
it to see the same data in a panel; Escape stops picking and closes the
panel. In the panel, the parents, children, marks and links pick that
item, and **JSON** shows the raw inspection. **drawn by** logs the
app's view function to the console, where the browser links it to its
source. **Copy for agent** copies the item for a coding agent: a short
preamble and the inspection as one fenced JSON block, with all page text
inside the fence. When a page has errors or warnings, a badge with
their count appears in the toolbar (✖ when one is an error, ⚠ otherwise); click it for the list. The × button hides the toolbar. Drag the "Halyard" label, or focus it
and use the arrow keys, to move the toolbar.

The pane does not refresh when a frame changes the page. Its `1 page`
entry shows the `position`; select the element again to refresh.
