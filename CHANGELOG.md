# Changelog

## v0.2.0 (unreleased)

Breaking for libraries v0.1.x (Go, TypeScript, Elixir).
- Lit: a menu lens may ask for its menu page to go in a bar at the top of a
  wide window (`LensOptions.placement`, `MenuPlacement`). `Host` gains
  `menuPlacement()`, so a custom `Host` must add it.
- Core 6.1.3: a vocabulary action kind may fetch one file under the server
  base, as a download, and save it. Lit: `ActionItem.download(path, name)`.
  Swift: `ActionItem.download(path)`. Go TUI: `ActionItem.Save`.
- Core 6.1.3: a client refuses a download or image path with a dot segment
  or a backslash, also when encoded. Go TUI and Swift now do; Lit did.
- Go client: `client.New` refuses redirects to another origin unless the
  given `http.Client` sets `CheckRedirect`.
- Swift: a web link with a user name or password in its address is not
  offered.
- Lit, Go terminal, Swift: an optional form action presentation hides a
  submit form's own actions for the current draft, next to the input
  presentation. Lit: a vocabulary may draw a `boolean` input that carries
  one of its decorations (`input("boolean", render, { decor })`).
- Core 6.5.4: a stored autosave change shows nothing. A client shows
  "saving" only after about 2 seconds, and shows a failure as before.
  Lit: `SAVED_MS` becomes `SLOW_SAVE_MS`, the state `saved` is gone, and
  an empty save state takes no room. Closing the window asks while a
  change waits for its answer. An input that becomes `readonly` loses
  its draft and its problem.
- Core 6.5: a client may leave out an input's label that equals the label
  of its form. Lit and Swift do; Swift: `InputControl.labelHidden`.
- Core 6.5 and 20.6: a decoration may say that a markup's label is clear
  from its surroundings. A client that draws it leaves out the visible
  label and keeps it for assistive technology.
- Core 10.1, Lit: after a dismiss, the browser's back no longer shows the
  same screen twice.
- Swift: on iOS, a one-line input with a placeholder shows its label above it.
- Swift: `ServerImage` draws SVG too, and an image in Markdown from a server
  path loads from the server. `ServerPicture` draws an image at its own size
  with its alt text, and `MarkdownInline` draws inline Markdown with images.
- Swift: `Renderers.block` takes `ownControls: true` for a view that draws
  the block's actions and marks itself. The row then has no menu, context
  menu or primary tap, and a lens gets none for that block.
- Lit: a single page action that is not `main` is a button, not a menu with
  one item.
- Lit: the arrow that opens a row shows only with keyboard focus. A click on
  the row opens it.
- Lit: the screen's header stays on view while the page scrolls, also in
  a task dialog. In a narrow window the controls are in a bar (`hy-bar`)
  that stays, and the title has the full width under it. `--hy-sticky-top`
  on a page is the height to leave free for what sticks in it.
- TUI: `InputControl.Choices` draws an app input type as a list of its
  choices, each in a row of its own, on the page and in the form box;
  `InputControl.Marks` marks choices from the input's decorations. An input
  whose label equals its form's label does not draw it. `WithHeading` sets
  a block that draws its label as a heading apart with a blank line. An
  input that becomes `readonly` loses its draft and its problem, also when
  its form lost its autosave action with the same change.
- TUI: `WithControl` and `BlockControl` make a block a control with a state
  of its own, such as a card that flips: a cursor stop, its keys, a reset
  for new content, and the block's actions it offers now. `Item.State`
  holds the state. `InputControl.Ordered` puts the choices of a list in an
  order.
- Lit and Swift: a row leaves the action that a click on the row runs out
  of its menu, and has no menu when that is its only action.
- Core 6.1.3: the clients can run vocabulary action kinds. An app registers
  the code of a kind, and the kind is then in the caps. A client does not
  offer an action when it has nothing to do for its props. The clients
  enforce 6.1.4: no `key`, only as the user acts, and not within 500 ms
  after the action appeared or changed. A vocabulary kind on a mark is
  always picked from the list. Lit: `Renderers.action` and `ActionItem`,
  with `notice` and `href`. Swift: `Renderers.action` and `ActionItem`; a
  notice shows as a short note over the page. Go TUI: `tui.Action` and
  `ActionItem`; a notice shows in the status line. The resolvers take what
  the client has nothing to do for: `offers` (TypeScript), `Kinds.Offers`
  (Go) and `idle` (Swift).
- Core 6.5: the control of an app input type also draws a `readonly`
  input of that type, since its value form need not read well as text.
  Lit and Swift: `InputControl.readonly`; while it is set, the control's
  edits, keep and enter do nothing.
- Lit: an input without a value has the class `hy-empty`, so a style
  that draws inputs as text can still show an empty field. The autosave
  state keeps its line while empty: text appearing under an input moved
  the buttons below it between press and release, and the click missed.
- Core 10.6: the head of the menu. A vocabulary may let the menu page's
  lens draw something in place of the app's name, such as a place switch;
  the page's decorations go around it (20.4). The user may hide the menu
  column. Lit: `Host.menuHead(head?)` and `MenuHead`; the sidebar has a
  hide button, a show button and Ctrl-\ / ⌘\, remembered in
  `localStorage` (`halyard.sidebarHidden`). Swift: `Renderers.lens` takes
  `head`, a view in place of the app's name at the head of the sidebar.
- Core 3: a block's id is never shown to the user. A block without a
  label has no name: no caption, no accessible name from the label. A
  control for it is named with a neutral word ("Item", an input
  "Field"), and a relation value without a known label shows "Selected
  item". Menu entries, search results, relation choices and suggestions
  leave out unlabelled blocks; a menu page with one fails the strict
  check. The outline text keeps ids (core 13). Fallback (manifest 6.2):
  the effective label of a block, markup or region is its label or
  empty, never the id. TS: `nameOf` is removed. Lit: `BlockItem.label`
  and `MarkupItem.label` become `name`, undefined without a label;
  `unsupported` takes an optional label. Go: `Block.Name()` is removed;
  `Resolver.MenuProblems` reports unlabelled entries. Swift:
  `Block.name` and `Markup.name` are `String?`, nil without a label;
  `BlockItem.label` and `MarkupItem.label` become `name`;
  `LinkItem.blockLabel` becomes `blockName`. Elixir: `Block.name/1`
  returns nil without a label; `Markup.name/1` is removed.
- Core 20: a page may carry `decor`. A decoration applies to pages only
  when its `appliesTo` names the new target `page`. The client draws a
  page's decorations with its title where it heads the screen, and the
  menu page's at the app name at the head of the menu, such as a logo.
  Validation, trimming to the caps and `decorFor` take the kind `page`.
  Lit: a decoration's view gets a third argument, `DecorTarget`, with what
  it wraps and `asset`; `Renderers.decorate` takes `"page"` and an asset
  resolver. Swift: `Renderers.pageDecoration` draws one with a page title,
  in the middle of the navigation bar; `Catalog.decorationAppliesToPage`
  and `pageDecorFor`.
- Core 6.5: a library may also replace the control of `date` and of
  `multichoice`, such as a date field in the user's language or a list
  that opens. The value form stays: `YYYY-MM-DD` or empty, and a list of
  choice values. A client never sends a `date` draft that is not a real
  date in that form. Lit: `Renderers.input("date" | "multichoice")`;
  `InputControl` gains `values` and `setValues` for
  `multichoice` (code that builds an `InputControl` adds them); a date or multichoice control calls `set` or `setValues`, and `keep`,
  itself, its inner input events are not the value, and its draft
  applies a form that applies as the user types at once. A multichoice
  control names itself with `aria-labelledby` to `labelId`. The form check
  says "Enter a valid date." for such a draft. Swift keeps its controls.
- Core 6.5: an action names the form it sends with `form`, the form's id,
  as HTML `<button form>`. Its scope only places it: a page action, or a
  markup action on the form, an aside or a section. Its subject stays the
  form. An action scoped to a form without `form` sends no values. A form
  action is offered only at scope level `page` or `markup`. A form that
  holds or lies in another form offers nothing, either one. A server
  refuses a value that names no input of the form for every form action.
- Core 10.1: opening a query does not end the typing. Until the input
  loses focus and no pause runs, no page overwrites what the user typed,
  also in a control a lens draws. A query carries the latest value of
  every input of its form, and a newer update in place replaces an older
  one still loading.
- Lit inspector: edit mode (`@sourcehaven/halyard/lit/inspect-edit`, an
  opt-in module). After a pick, Edit changes the item's label, type or
  kind, props and decorations, and the page's lens, guided by the
  manifests, and the client draws the result. Edits stay in the tab: a
  page with edits sends no submit and no upload, and is marked with a
  banner and an edits badge. Copy the edited item, a diff, the page, or
  the agent text with the edit. Live updates wait while a page shows
  edits; the banner can apply them. `PageSession.setOverlay`, `overlaid`
  and `base` (TS) show such a page; `submit` then throws `SubmitDropped`
  with reason `sandboxed`. `PageSession.hold`, `flush`, `held` and
  `MAX_HELD_FRAMES` hold stream frames. `Catalog.def` returns a type's
  definition.
- Lit inspector: the toolbar and panel always draw above the outline.
  An item a lens draws itself reports `render.by` `lens` ("drawn by the
  lens") instead of `unknown`, and the health note says this is normal.
- Lit: a narrow window (below 768px) gets the phone layout: a tab bar of
  Home, the main entries, Menu and Search; the menu as a view in place of
  the screen; regions as full-screen sheets; 1 main page action as a
  button; 44px touch targets. `RegionOptions` takes `narrow` and
  `sheetLabel`.
- `halyard conform` checks `maxItems`, `maxLength`, `minimum`,
  `maximum` and `minProperties`. It reported them as unsupported, so a
  manifest with a `fallback` list failed the manifests check.
- TUI: `Item.Images` draws images of the server as text, with the labels
  of an SVG as real characters. In terminals that draw them, the points are
  octants (2 by 4 per cell) or sextants (2 by 3). Ghostty and kitty show the
  real image, outside tmux, screen and Zellij. `HALYARD_IMAGES` (`auto`,
  `kitty`, `octants`, `sextants`, `quadrants`, `none`) overrides the choice; it
  replaces `HALYARD_BLOCKS`. In a real image the labels are not text.
  `Config.NoImages` turns images off. `pgdown` and `ctrl+d` no longer skip a
  high row that was cut at the bottom.
- TUI: in the box of a form, a choice with long labels is a list, one choice
  per line. `enter` chooses and goes to the next input; it used to submit.
- TUI: an `open` action of intent `task` on a region page or the menu
  opens a task over the screen. It used to follow the region's rule.
- The shell's `nav` list is gone. The shell carries `menu`, the path of
  the menu page (core 10.6), an ordinary page whose blocks with an `open`
  action are the entries, grouped by sections. A page MAY carry its own
  `menu`. Every client offers the menu: Lit and the TUI as a leading
  column, SwiftUI as a sidebar or the phone's Menu tab. An entry action of
  weight `main` makes a main entry (phone tabs); its `key` is a `g` key
  (10.4); its `prefetch` and `region` work as on any page. `NavItem`,
  `Shell.Nav`, `NavKeys` and the shell argument of prefetch paths are
  removed; `MenuEntries`, `MainEntries`, `MenuKeys` and `MenuOf` replace
  them.
- An input may carry `placeholder` (core 6.5): one line of example text
  shown inside the empty input and never submitted. Lit sets the
  `placeholder` attribute on text, longtext, number and date inputs, the
  TUI shows it dimmed in the empty field and SwiftUI uses it as the
  field's prompt. A read-only input shows none.
- `halyard show [-ranges] [-props] [FILE]` prints a page as an annotated
  outline: ids, types, layout markup, marks, the actions that apply to each
  node, unused actions with a reason, links and regions. `-ranges` adds a
  gutter with the markup ranges as sent. Go: `outline.Annotated`.
- Lit: `HalyardAppElement.inspect(el)` describes the block, markup entry or
  mark under an element and the page of its view, as a JSON copy. The
  development toolbar `@sourcehaven/halyard/lit/inspect` outlines every
  item with its id and type and each area (screens, regions, the menu
  page), and picks one to show its data. On the menu page `inspect`
  describes a menu entry as `0 entry`. `ts/devtools`
  is a browser extension that shows `inspect` for the selected element and
  toggles the overlay. Marks carry `data-hy-mark`.
- Lit: `inspect(el)` describes the item in Halyard's terms: how the
  client drew it (registered view, core, label only, unsupported and why,
  with decode problems), props and typed fields, decorations drawn or
  ignored and why, its place in the tree, every action of its levels with
  whether it is offered and why not, class, version tokens and marks; the
  page part adds facts, warnings, problems the client reported and page
  actions. `Selected.actions` is now a list of rows; `within`,
  `fieldActions` and `dropTargets` give way to `tree` and the rows.
  `inspect(el, { brief: true })` gives only the page's identity and JSON.
  The toolbar's panel shows all this as sections, picks parents,
  children, marks and links, and keeps the raw JSON behind a disclosure
  with a copy button. TypeScript: `Resolver.applies`, `whyNotRun` and
  `whyNotUsable` explain the action lists, for developer tools.
- Lit: `HalyardAppElement.health()` lists what is wrong with each drawn
  page as the client sees it: items shown as unsupported, tolerant-reading
  reports, ignored decorations, actions it can never run, fact problems
  and refused submits. The toolbar shows a badge with the count of errors
  and warnings; it opens the list, and each row picks its item. The panel
  names the app's view functions that drew an item and logs one to the
  console on click (`Renderers.viewOf`), and **Copy for agent** copies the
  item as context for a coding agent: a fixed preamble and one fenced JSON
  block.
- Lit: the page menu is a labelled button ("Actions") instead of "⋯".
  With no main page action beside it, it is drawn as the main button.
- A decoration may colour the chosen value of a `choice` input (core
  20.5). The control, its list, keys, keeping and label stay the core
  ones. Register with `choiceColor(name, decode, (props, value) => token)`
  (Lit: the token picks `--<token>-bg` and `--<token>-fg` from the
  vocabulary's stylesheet), `choiceColor(P.self) { props, value in Color? }`
  (SwiftUI: iOS tints the shown value, macOS and read-only inputs show a
  dot) or `tui.ChoiceColor(r, name, func(props, value) (tui.TagColor,
  bool))` (TUI: the bracketed label gets the colour). Each claims the
  decoration in caps; the TUI now claims decorations too.
- A vocabulary may place the children of markup of its kinds, such as a
  grid (core 4.6): `Renderers.place(kind, decode, it => ({ class, vars,
  cells }))` (Lit) gives class names and number variables for the list
  and each cell, and `Renderers.place(P.self) { item in SomeLayout() }`
  (SwiftUI) gives a `Layout`. The library still draws every child in
  block order. A placed row must fill in block order and the reading
  direction. Both libraries now draw decorations of placed layout markup
  (Lit also of unplaced layout markup). SwiftUI draws root blocks and
  markup in tree order, and draws markup deeper than 64 levels flat, as
  Lit does. The TUI keeps one row per item.
- A region type may say more about its regions (core 10.2): placement
  `overlay` (beside the sidebar, over the screen, only while it holds a
  page; its entry carries no `path`), `pages: 2` (the two top pages side by
  side, older first, both live) and `transient` (it closes when the last
  screen that is not a task changes). An `open` action or query form on a
  region page that leads to the same page with another query updates that
  page in place. An open from the older page replaces the pages above it.
  Escape closes the top page of the last overlay (web, macOS, iPadOS).
  Register with `region(type, { placement: "overlay", rule, pages: 2,
  transient: true })` (Lit), `region(type, placement: .overlay, rule:,
  pages: 2, transient: true)` (SwiftUI) or `tui.Region(r, type,
  tui.Overlay, rule, tui.RegionPages(2), tui.Transient())`. Lit renderers
  get `Host.openQuery(action, form, values)`, and every region section
  carries `data-hy-region-type`. A closed overlay or second page stays as
  an inert `.hy-leaving` element while the theme's CSS animation runs
  (Lit). Libraries: `regionOpen` takes the depth of
  the page the action is on, and `regionInPlace`, `samePage` (TS, Swift),
  `RegionOpenAt`, `RegionInPlace`, `SamePage` (Go),
  `Halyard.Regions.open/5`, `in_place/5` (Elixir). The `RegionTracker`
  (TS) keeps a session per shown page (`older`, `depthOf`, `closeFrom`,
  `inPlace`, `restart`).
- Overlay regions close more easily (core 10.2.3). A click on the screen
  an overlay covers closes its top page and reaches nothing under it (web,
  and the floating panel on iPadOS and macOS). Activating the same `open`
  action or `nav` entry again closes the page it opened (web, SwiftUI,
  TUI). After a close, focus goes back to the control that opened the
  page (web), VoiceOver goes to its row (SwiftUI), or the cursor goes to
  its row (TUI). Esc in a TUI
  region now asks before it drops unsaved edits.
- A library may replace the control of `text`, of `longtext`, or of
  `longtext` with one format (core 6.5), such as a Markdown editor:
  `Renderers.input("longtext", render, { format: "markdown" })` (Lit) and
  `Renderers.input("longtext", format: "markdown") { ... }` (SwiftUI). The
  control gets the draft, keep, Enter, focus and Escape hooks, the
  suggestions of 6.5.2 and, in SwiftUI, the Preview toggle and a link
  opener. Other core types still refuse a control.
- A shell `nav` entry may carry `region` (core 10.2.3). When the current
  screen has that region and no task is on top, choosing the entry (its
  control, its key or the palette) replaces the region's stack with the
  entry's `path`; otherwise it opens as a screen. Lit, SwiftUI and the TUI
  follow it. Libraries: `NavOpen`, `NavRegionProblems`, `server.CheckShell`
  (Go), `navOpen` (TS, Swift), `Halyard.Regions.nav_open/4` and
  `nav_problems/1` (Elixir). Strict servers check the shell too.
- Review capture, a debugging aid (`spec/review-capture.md`). With
  `HALYARD_REVIEW_DIR` set, a reviewer points at a block and saves a
  record (`halyard.review@1`: the block, its ancestors, page, client,
  note) with a window image (Swift debug builds: Cmd+Opt+I, iOS also
  shake) or the screen text (TUI: `ctrl+o`). Swift lenses tag their own
  block views with `reviewTarget(_:)`; TUI lenses may implement
  `LensLines`.
  Swift apps also toggle inspect mode on the Darwin notification
  `dev.halyard.review.toggle` (`xcrun simctl spawn <udid> notifyutil -p
  dev.halyard.review.toggle`).
- A `relation` input may carry `create`, `{"label", "to"}` entries (core
  6.5.2). A client that follows 10.1 shows one control per entry with the
  choices and opens `to`, with the search text as `q`, as a task. A stored
  outcome of that task with `choice` (`{"value", "label"}`, core 7.2) that
  dismisses it back to the input sets the input, as a pick. Lit and
  SwiftUI offer it; the TUI does not follow 10.1 and does not. Libraries:
  `CreateEntries` and `Created` (Go), `createEntries` (TS, Swift),
  `Halyard.Upload.create_entries/2` and `Halyard.Outcome.created/2`
  (Elixir).
- A Markdown `longtext` may carry `suggest`, `{"trigger", "source"}`
  entries (core 6.5.2). Typing an ASCII punctuation trigger at the start
  of a word opens a list from `source` with the rest of the word as `q`;
  each block whose props hold a string `insert` is a choice, and a pick
  replaces the trigger and the query with it. Lit, SwiftUI (at the end of
  the text) and the TUI offer it. Libraries: `SuggestEntries`,
  `QueryBefore` and `SuggestChoices` (Go), `suggestEntries`,
  `suggestQuery` and `suggestChoices` (TS, Swift), `Halyard.Upload`
  (Elixir).
- Marks and the `quote` gesture (core 3.1, 6.2 to 6.4), for comments on
  part of a block. A block's `marks` point out passages of its `text` by
  code point offsets; actions of scope level `mark` act on one, with a
  mark's own `class` for submits. A `quote` gesture sends the text the
  user selected as `values.quote`, `prefix` and `suffix`. Libraries:
  `Marks`, `Resolver.MarkActions`, `QuoteProblem` (Go) and the same in
  TS, Swift and Elixir; the server check refuses quotes out of bounds.
  Clients draw marks, list them in the block menu, and send a quote from
  the text selection (web) or through the twin (Swift, terminal).
- A vocabulary may define app input types named `vocab.name`, such as
  `acme.color` (core 6.5). A client without a control for one draws it as
  `text`; the text hints apply. Lit `Renderers.input` now accepts only app
  type names and gives the control `keep()`. New: SwiftUI
  `Renderers.input` with `InputControl`, TUI `tui.Input` with
  `InputControl` (placeholder and colour swatch), `AppInputType` (Go),
  `appInputType` (TS, Swift).
- Lens host APIs. A submit's `values` may hold values a vocabulary
  defines through the action's `props` (core 7). TUI: `LensEnv.Submit`
  sends a submit with values and gives the lens the outcome,
  `LensEnv.Prompt` asks for one line, `LensForms` lets a lens claim the
  page forms it draws (a page with unclaimed inputs stays a list) and
  `LensEnv.EditForm` opens one. SwiftUI: `LensItem.submit` and
  `BlockItem.submit` are `async` and return the outcome, `ServerImage`
  draws a server path's image fetched with the user's credentials, and
  `Renderers.lens(_:claims:_:)` leaves the claimed page actions out of
  the toolbar. Lit: `submit` asks the action's `confirm` question first
  and resolves null on cancel. In every client a confirm question that
  another takes the place of counts as cancelled.
- The shell may carry `search`, the path of a page that finds items by
  text (core 10.5). A client fetches it with the trimmed text as `q`
  after a 200 ms pause, cancels stale fetches, and offers each block's
  first `open` action as a result, at most 20. Libraries: `SearchPath` and
  `Resolver.SearchResults` (Go), `searchPath` and `searchResults` (TS,
  Swift), `Halyard.Search` (Elixir). The Lit palette lists found items
  under "Items". SwiftUI and the TUI have no palette and do not search.
  `halyard conform` checks the search path and fetches it.
- The shell may carry `lang` (BCP 47) and `timeZone` (IANA) (core 10).
  Lit, the TUI and SwiftUI write their own text from English and Dutch
  tables and format instants in that zone.
- Before the shell arrives, a client uses a starting language and time
  zone (core 10). Lit reads `<halyard-app lang>`, then the page's `lang`,
  then the browser language, and `<halyard-app time-zone>`. SwiftUI takes
  `HalyardApp(lang:timeZone:)`, else the device settings, and sends the
  language as `Accept-Language`. The TUI takes `Config.Lang`, else
  `LC_ALL`, `LC_MESSAGES` or `LANG`, and sends it as `Accept-Language`;
  its zone comes from `TZ`. Lenses read the zone in use from
  `getLocale().timeZone` (Lit), `@Environment(\.timeZone)` (SwiftUI) and
  `tui.Zone()` (TUI).
- Navigation keys (core 10.4): a shell `nav` entry may carry a one-character
  `key`. Lit and the TUI open it on `g` then the key; SwiftUI on macOS and
  iPadOS on Command-Shift and the key. In Lit, `/` focuses the
  page's query input, and the shortcuts list shows the keys.
- Forms are blocks (core 6.5). Actions lose `form` and `submitLabel`. A
  form is markup of kind `halyard.form@1` over input blocks of type
  `halyard.input@1`, which carry `help` and `readonly`. A submit or open
  action scoped to the form sends its values or opens a query. A server
  asks for more input by refusing with `needs_input` and a `to` the client
  opens as a task (core 7.2). Field actions of every kind need the field
  in the class's `edit`.
- SwiftUI: `LensItem.query(_:form:values:)` opens a query form action
  with values a lens chooses, as Lit's lenses build query paths themselves.
- Autosave forms (core 6.5.4). A submit form action with `commit: "change"`
  sends each input the user keeps (a pick, a toggle, Enter, or leaving a
  changed input) as its own submit, with only that input's value and
  precondition, and has no button. Lit draws such inputs bare until hover
  or focus and shows saving, saved or an error per input; SwiftUI and the
  TUI save the same way. Servers refuse a change that names more than one
  input or a readonly one. Go's `CheckPreconditions` accepts a form subject.
- A client leaves HTML comments out of displayed Markdown; templates use
  them as writing hints (core 6.5.2). Comments in code stay, and so does an
  unclosed `<!--`. SwiftUI and the TUI do so; Lit
  draws no Markdown. Editing shows the source.
- A client may leave out a form's label when it equals the page title
  (core 6.5). Lit, the TUI and SwiftUI do so; Lit keeps it as the form's
  accessible name.
- A client may also leave out a form's label when it equals the label of
  its parent section (core 6.5). The TUI does so.
- Actions: weight `danger`, and `confirm` on submit actions, which the
  client asks before sending (core 6.1.5). Page actions of weight `main`
  show as visible controls. Lit drops its form-page guess: an action's
  form always opens from the action.
- A `task` intent from a resetting region, such as a sidebar, opens over
  the current page (core 10.2.5).
- Markup without a label is layout (core 4.6). It prints no outline line,
  adds no depth, is not an accessibility group and carries no actions.
  A markup `label` no longer defaults to the id; block labels still do.
- Markup `axis` is removed from the core. Direction is a prop of layout
  kinds such as `stack@1`.
- Prefetch (core 10.3): `prefetch`, `intent` or `visible`, on actions of
  kind `open` and on shell `nav` entries, and page requests marked
  `prefetch=<level>`. Of the clients only SwiftUI on iOS prefetches: on a
  press (iOS 18), a pointer hover, and, when the app passes
  `visiblePrefetch: true`, for rows on screen (iOS 18). The web client and
  TUI fetch as usual. Go servers read the marker with `server.Prefetch`,
  Elixir with `Halyard.Plug.prefetch/1`.
  Resolvers read only the first 16 marked actions of a page.
- Operators: no server library rate-limits prefetches, counts them
  separately or stops them from extending a session. Do this yourself, in the
  application or its proxy.
- `halyard.field` gains typed values (core 17): `kind`, `raw` and
  `currency`, so clients can sort, align and format dates, instants,
  numbers and money. `value` stays the display text. Optimistic `set`
  removes them. The libraries add a shared raw-value parser (`ParseRaw`,
  `parseRaw`, `Halyard.Raw.parse`) and helpers to build typed fields.
- The Lit client can opt in to custom controls for unknown input types,
  including a text-authoritative native color picker.
- A stored outcome may carry `notice`: one line that says what the write
  did (core 7.2). Clients announce it to assistive technology once the
  outcome's screen is shown (7.3 rule 19). The Go and Elixir servers drop
  it from refused outcomes and clean it. The Go session and the
  TypeScript `PageSession` take an `OnNotice` / `onNotice` hook.
- Form actions may provide `submitLabel` for the form's submit button,
  independently of the action label; missing or empty uses the action label.
- A client fetches a screen's page again when the screen becomes current
  again, unless it kept the page's live stream open while hidden. It shows
  the old page meanwhile (core 10.1).
- After a stored outcome, a client fetches each static region page it
  shows again (core 10.2.5).
- The Go TUI, Lit and SwiftUI clients follow both rules. TypeScript and
  Swift sessions expose `isStatic`.

- Bulk selection (core 6.8, design `spec/design/selection.md`): a class
  may carry a `select` group key, and one selection holds one key. Only
  blocks with a bulk action are selectable. A bulk action is offered when
  it applies to at least one selected block, with both counts, and is sent
  for the applicable subjects only. A `drop` action with `many` is a bulk
  drop: `subjects` with `target`. Bulk submits carry
  `subjectPreconditions`. `BulkActions` returns each action with its
  applicable subjects; new `SelectKey`, `ApplicableSubjects` and
  `DropZones` (Go, TS, Elixir, Swift).

- Actions have a `kind` (core 6.1). It replaces `submit: true` and the
  action member `dismiss`. Core kinds are `open`, `submit` and `dismiss`.
  Vocabulary kinds are type names that run on the client only. A client
  lists the ones it runs in its caps, and a manifest declares them in its
  new `actions` map.
- A client does not offer an action whose kind it does not run, and ignores
  members that do not belong to the action's kind. `to` on a submit no
  longer hides the action when a placeholder has no value.
- Class gates for blocks and fields apply to kind `submit`. Gesture gates
  apply to every kind. A gesture action has kind `open` or `submit`.
- Servers resolve a submit only against actions of kind `submit`.
- Migration: v0.1 readers do not know `kind`. For the v0.2 series, the Go
  and Elixir servers also write `"submit": true` on every action of kind
  `submit`. v0.2 readers ignore it. v0.3 stops writing it.
