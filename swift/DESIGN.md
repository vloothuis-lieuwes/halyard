# Halyard for Swift: design

This document describes the Swift implementation of the Halyard client. It
follows `spec/core.md` 2.0 and `spec/manifest.md` 1. The TypeScript runtime
in `ts/` is the reference for behaviour and API shape. Where Swift differs,
section 6 lists it.

## 1. Goal

A developer provides a vocabulary manifest and a server URL, and gets a
working app with very little code. They then replace generic views with
their own, one type at a time.

## 2. Products

| Product | Contents |
|---|---|
| `Halyard` | Protocol types, core functions, manifests, HTTP client, page session. Foundation only. |
| `HalyardUI` | Renderer registry, app shell, baseline and generic renderers. SwiftUI. |

The minimum versions are iOS 17 and macOS 14. `Package.swift` is at the
repository root, because SwiftPM needs it there for Git installs. The
sources are in `swift/`.

## 3. Code generation

`halyard gen -swift FILE [-swift-name NAME] MANIFEST` writes one enum per
vocabulary, named after the vocabulary by default. It holds the embedded
manifest and a struct per struct and type version. A type struct conforms to
`BlockProps`, `MarkupProps`, `LinkProps`, `LensProps` or `DecorationProps`,
and `decode(_:)` returns nil when a core member is missing or bad. Each enum
member gets a Swift enum. Running the generator needs the `halyard` binary
only. `Baseline.swift` in the runtime is generated the same way.

## 4. UI

```swift
var renderers = Renderers(vocabularies: [Tasks.self])
renderers.block(Tasks.TaskV1.self) { TaskView(item: $0) }

HalyardApp(server: url, renderers: renderers)
```

- `HalyardApp` loads the shell, shows its navigation in a split view and
  opens pages in a navigation stack. `PageView` shows one page and can be
  used on its own.
- A `PageView` owns a `PageSession`. It watches the stream while it is on
  screen and stops when it goes away.
- Caps come from the registry: every block type, markup kind and link kind
  of a registered vocabulary, plus registered lenses and decorations.
- Type names are qualified, `vocab.name@major` (spec 2.1), and compared
  byte for byte. A vocabulary whose `requires` the registry lacks adds no
  caps. A type of an unregistered vocabulary is unknown and shows as
  unsupported.
- `HalyardClient` sends the caps hash (spec 18.2.2), not the list. On 409
  with `caps-unknown` it posts the list to `{base}/caps`, retries once with
  the returned token, and keeps that token. A stream reconnects at once.
- The generic view draws a block from its manifest: the label, `text`, the
  other props by name, then field lists with their field actions. A
  registered view replaces it.
- A view registered with `block(_:ownControls: true)` draws the block's
  actions and marks itself. The client and the page's lens then draw none
  around it: no menu, context menu or tap on the row.
- A block whose type is not in the catalog, or whose props fail to decode,
  shows as unsupported with its label and actions.
- A page without a registered lens is drawn as a list: loose blocks, then a
  section per top-level markup, nested markup as indented headers, then
  links. A markup renderer draws only the header.
- Every block row adds the action menu, the context menu, and a tap on the
  first navigation action. The row is keyed by block id; transitions would
  attach there.
- A drop gesture's twin is a submenu or dialog of its targets. A field
  action of any kind needs `edit` in the block's class.
- Forms (spec 6.5): input blocks draw their control in the list, with
  `help` under it. A form action is drawn where its scope places it:
  after the last block of the markup it is scoped to, such as the form or
  an aside, or in the toolbar for a page action. Enter in a one-line input
  runs the form's only `main` action, wherever it is drawn. Typed values are kept per input block id in the page
  context until a stored submit; a frame does not overwrite them. A submit
  sends the form's values, `readonly` inputs with their server value, and
  preconditions from the form's `v`. An input outside a form is read-only.
- A refused outcome with only `needs_input` and a valid `to` opens `to`
  as a task instead of showing an error.
- A renderer gets typed props, the block, its actions, `perform` and
  `open`. It never gets the client or the token.
- After a stored outcome with `to`, the app opens `to`. When the outcome
  made its own page gone, `to` replaces that page in the history.
- `HalyardApp` follows `nav@1` (spec 10.1) with a `Navigator`: a stack of
  screens, oldest first. `drill` pushes, `replace` swaps the top, `task`
  and what follows it show in a sheet, `dismiss` and `until` pop. Only the
  top screen's navigation acts. A revealed screen that answers 404 is
  dismissed. Submits send the stack.
- Loading (spec 10.1, 10.2.4): when a drill, task, replace or reset puts a
  new screen on top, the `Navigator` keeps the stack on view (`onView`) as
  it was, and the app loads the new screen's page before the screen has a
  view. The screen on view stays, its page disabled for input; back still
  works. A drill or task pushes or opens its sheet when
  the page arrives or after 200 ms, whichever is first, so a quick load
  never shows an empty pushed screen and a slow one still answers the tap.
  A replace or reset keeps the old page until the new one arrives; after
  200 ms a thin bar at the top of the page fades in (it does not move with
  Reduce Motion). The bar is a VoiceOver element labelled Loading and
  posts no announcement. Back shows the screen under it at once. A
  placeholder shows only where there is no page to keep (app start, a
  new tab, a pushed screen whose page is slow), and only once the load
  has taken 200 ms. A region with no page yet is an empty frame. A phone's
  space switch rebuilds every tab, so it keeps no page.
- Regions (spec 10.2): an app registers each region type it draws with
  `Renderers.region(_:placement:rule:)`, as `leading` or `trailing` and with
  rule `push` or `reset`. Only registered types of a registered vocabulary
  go in caps; the runtime knows no region type by name. The `Navigator`
  takes the regions of the top screen through `regionsOf`, drops entries it
  does not draw or whose props fail to decode, and keeps one region stack
  per region with `regionOpen` and `regionKeep`. Each region shows its top
  page, or its own path, as a live page with its own session; hidden pages
  have no view, so their streams close. The menu page (spec 10.6) heads
  the sidebar, then the leading regions; it is a live page that behaves as
  a leading region with no id, kept while the screen's menu path stays, and
  shows its problem with a retry when it fails. A phone shows it as the Menu
  tab, and its main entries as tabs. Trailing regions show in an
  inspector: a column on wide screens, a sheet on compact ones. A close
  button closes the top page of a non-empty region stack. A region page
  sends no stack; its navigation goes through `regionNavigate`, and only
  while it is the top of its region stack. A page that is gone leaves its
  region stack. Replacing a region page with unsaved edits asks first.
  Overlay regions (spec 10.2.3) float beside the sidebar over the detail
  column on iPad and macOS, and show in a sheet on a phone. The `Navigator`
  keeps the opener of each page of a region stack beside it: the `open`
  action's id, the block it acts on and the page it is on, or the menu
  entry's path. A close or cut drops openers with their pages; an
  update in place keeps them. In an overlay region, activating a page's
  opener again closes that page and the pages above it, and asks first
  about unsaved edits, instead of fetching it again. A second activation within the double
  click interval does nothing. A query form keeps no opener, so sending it
  again shows new results. After Escape, the close button, an outside
  click or a toggle, the opener's block gets focus back: its page scrolls
  to it, highlights it for a moment and moves VoiceOver to it; a menu entry
  in the sidebar gets VoiceOver focus through its lens. SwiftUI has no way to name the view
  that held keyboard focus, so keyboard focus is left to the system, as it
  is when the opener's block or page is no longer on screen. On the
  floating panel, a clear layer under the panel covers the detail column
  while an overlay holds a page and no discard question is open. A tap
  on it closes the top overlay page; no tap or drag on it reaches the
  screen beneath. On macOS a click with a modifier key closes nothing;
  on iPadOS SwiftUI's tap gesture does not report modifier keys, so a
  modified tap also closes. The layer may also take scroll wheel events
  over the covered screen on macOS (not checked by hand). A drag that
  starts in the panel never reaches the layer. The phone's sheet follows the system's
  sheet rules.
- An open form action is a query form. A query on the same page replaces
  the screen, so filters do not grow the history.
- Bulk actions (spec 6.8) add a Select button; the list takes a multiple
  selection (edit mode on iOS) and a bar shows the actions that apply to
  every selected block.
- Inputs: `relation` opens a searchable list over `source?q=`, `file`
  picks a file or photo and uploads it, `longtext` with `format:
  markdown` has a preview.
- Registered input controls (spec 6.5): `Renderers.input(_:format:_:)`
  takes an app input type, or replaces the control of `text`, of
  `longtext`, or of `longtext` with `format` `markdown` or `x-...`; it traps for other core
  types. A `longtext` with a format that has no control of its own uses the
  plain `longtext` control, except `markdown`, which keeps the core one;
  read-only inputs keep the core display. The control gets an
  `InputControl`: `value` (a binding; setting the shown text with no draft
  does nothing, so set it only for the user's edits), `keep()`, `enter()`
  (Enter for `text`, Command-Return for `longtext`), `focusChanged(_:)` and
  `dropDraft()` for a view that is not a `TextField` (a wrapped
  `UITextView` or `NSTextView` reports focus and Escape itself), `textField(_:)`
  for one that is, `suggest` (`entries`, `query(_ before:)`, `choices(_:)`
  after `InputSuggest.pause`, nil when its task is cancelled, at most 50),
  `preview` (the core Preview toggle's state for a Markdown input) and
  `openLink(_:)` (asks, then opens an http(s) URL or a server path; a
  Markdown control must open links only through it and must load no remote
  image).
- A `relation` input's `create` entries (spec 6.5.2) show under its list
  on a screen of the stack. One closes the list and opens its path as a
  task; the `Navigator` keeps one pending create per screen, and a stored
  outcome with `choice` that dismisses the create entry back to that
  screen sets the input, as a pick. A nested create hands its item to the
  innermost input.
- A Markdown input's `suggest` (spec 6.5.2): SwiftUI gives no caret on
  iOS 17, so the end of the text is the caret. One character typed at the
  end that ends a query opens a list under the field; a tap replaces the
  trigger and the query with the block's `insert`; Escape closes it.
- Submits go through one `SubmitQueue` per client (spec 7.3): queued
  submits are sent one at a time, preconditions are refreshed from the
  client's own answers, a refusal drops later submits on the same path and
  subject, an unknown result drops all unsent ones and is never resent.
  The app reports results of pages the user has left.
- Pages close their streams in the background and reconnect when the app
  returns.
- `MarkdownView` draws Markdown: raw HTML stays text, relative links open
  as pages, `http(s)` links open after the user confirms, images are not
  loaded.

- Review capture (`spec/review-capture.md`), in debug builds with
  `HALYARD_REVIEW_DIR` set: Cmd+Opt+I (iOS also shake or a three-finger
  long press; any app also the Darwin notification
  `dev.halyard.review.toggle`) starts inspect mode, a click or tap picks the tagged view
  under it, and a note alert saves a record. `reviewTarget(_:)` tags a
  view with a block or markup id; each tag puts a probe view behind it
  that registers with its window, so picks also work inside `List` cells.
  The pick is the smallest tagged visible rect at the point. Windows are
  drawn with `cacheDisplay` (macOS) or `drawHierarchy` (iOS), so no screen
  recording permission is needed.

The example app in `swift/Example` uses the Go demo server
`go/cmd/halyard-demo`, which serves the `tasks` vocabulary.

## 5. Threat model

The app trusts the configured server to supply content. It does not trust it
to run code, to crash the app, or to choose where the token goes. The network
is untrusted.

| Threat | Mitigation |
|---|---|
| Server text becomes a link or formatting. | Views show server text verbatim, never as Markdown or a localisation key. The documentation says custom renderers must do the same. |
| A `to` value opens another site or app. | It is only ever a Halyard page path, sent as the `path` query value. It is never opened as a URL. |
| A region path or Markdown link leads off the server. | Region paths and relative links must pass the spec 10.1 path rules. Other schemes are dropped. `http(s)` links open in the browser only after the user confirms the shown URL. Remote images are never fetched. |
| A download writes outside its folder or opens as a page. | A download path must pass the path rules and is fetched under the base only. The file name loses directory parts and control characters. It is saved or shared, never shown in a web view. |
| An upload goes to another site. | Uploads go to `{base}/upload` with `Halyard-Upload: 1`; the file name loses quotes and control characters. |
| A server refuses requests without `Origin` (a CSRF check). | The client sends the server's own origin, as a same-origin page would. It never sends another origin. |
| Navigation from a region page, or opening a page in a region, discards a half-filled form. | A screen or region page with unsaved edits makes the change ask first. |
| A query value changes the request. | Every value is percent-encoded except unreserved characters. |
| The token is sent to another host. | Redirects to another origin (scheme, host, port) are refused. |
| The token or pages are read on the network. | The client refuses `http` except for loopback hosts, unless the caller opts out. |
| Pages or tokens stay on the device. | Ephemeral URL session without cache, cookies or credential store. The unified log gets only the type names of unsupported types and "invalid page", never page content or the token. |
| Malformed data crashes the app. | No forced unwraps on server data. Duplicate ids give `InvalidPage`, never a trap. |
| Large or deeply nested data exhausts memory or the stack. | Limits: 8 MiB per response body and per stream event, 64 levels of JSON nesting, 64 levels of markup nesting. A test decodes and resolves the worst flat page within the limit: 105,000 blocks in 1.6 s in a release build on an M-series Mac. It runs on the main actor, so such a page freezes the UI for that long (residual risk). |
| A hostile edit frame (spec 9.1) crashes or freezes the app. | An edit with more ops than blocks + markup + 64 reloads. Ids are indexed, siblings are linked lists and each markup node keeps the heights of its markup children, so an op costs O(depth), at most 64 steps. Replacements are matched through one index. An op that would nest markup deeper than 64 levels, or put an item into itself, makes the edit reload, as does a malformed edit. Tested: 1,000 nested inserts reload; in a debug build, 5,064 moves on 5,000 blocks, moves of a markup entry over 5,000 blocks, and replacing all 5,000 blocks each finish well under 10 s. Measured in release, the slowest edit within 8 MiB found so far replaces all 100,000 blocks of a page (4.7 MB): 1.3 s, on the main actor (residual risk). |
| A query form builds a path that leaves the server or breaks it. | The path is the filled `to` plus percent-encoded pairs, at most 2,048 bytes; work stops once that is passed. It is opened only as a page path of the same server. A `#` in `to`, duplicate or empty names, or bad initial values mean the form is not offered. Tested by the spec vectors. |
| A submit never answers and its change stays shown. | After 30 s the change is dropped, the call fails and the page is fetched again, since the server may have stored it. Tested. |
| Two ids that look alike are treated as one. | Ids compare byte for byte (`ID`), as in Go and TypeScript. Object keys are an exception (section 6). |
| A hidden or forged action is submitted. | The server checks every submit. Classes stay hints. |
| A `ServerImage` sends the token elsewhere, or a small file decodes to a huge image. | It fetches only a path that passes core 10.1 under the server base, through the download path (8 MiB cap, cross-origin redirects refused). It reads the pixel size before decoding, refuses more than 50 million pixels, and decodes a thumbnail of at most `maxPixelSize` (default 256) off the main actor. Images are kept per screen, at most 512 and about 64 MiB of pixels. Tested. |
| A lens submit skips the action's `confirm` question, or its caller waits forever. | `submit` asks the question first and returns nil on cancel; a question that another takes the place of is cancelled. The submit runs in its own task, so cancelling the caller does not cut it off. Tested. |
| A mark with a bad range crashes the app, or a quote leaks text. | `marks(_:)` drops a mark that is not an object, has a bad id, non-integer or out-of-range offsets, or a label outside 1 to 256 code points, and reads at most 256 entries. Offsets count Unicode scalars, never `String.count`, so no index splits a character's encoding. `BlockItem.quote` sends only values that pass `quoteProblem`, and only when the user activates it; `MarkedText` reports no selection, so the built-in twin sends no values. Tested by the spec vectors and `MarksTests`. |
| A page stays visible after access is removed. | A `gone` frame or a 403, 404 or 410 sets `gone`. The UI then replaces the content with the problem. |
| A prop with no custom view is assumed hidden. | The generic renderer shows every declared prop. The documentation says props are visible to the user. |
| Manifest names or docs inject code through the generator. | Names pass the manifest grammar first. Swift keywords get backticks, and names that clash with types the generated code uses are refused. A vocabulary named like another standard type, such as `date`, gives a type that shadows it in the app's module (residual risk; rename with `-swift-name`). Strings are escaped literals, docs are single lines, and the manifest is a raw string with enough `#` signs that its text cannot end it. |

### SVG images

`ServerImage` also draws SVG, such as the figure of a question. iOS has no
public way to decode SVG, so `SVGImage.swift` draws it with WebKit: one
`<img>` with a `data:` URL on an empty page, of which it takes a picture.
The SVG comes from the server, but may be written by one of its users.

| Threat | Mitigation |
|---|---|
| Script in the SVG runs. | WebKit runs no script in an image. JavaScript is off for the page, and its policy is `default-src 'none'`. The client's own two scripts run in a separate content world. Tested. |
| The SVG loads a file from elsewhere, which leaks the reader's address. | WebKit loads nothing from within an image. The policy allows only `data:` images, the base URL is nil, and every navigation after the first is refused. Tested with a local server that counts connections. |
| The page reads the token, cookies or other pages. | The client fetches the bytes itself through the download path. The web view gets only those bytes, has a data store of its own that is not kept, and serves one image. |
| A large file or a huge size fills the memory. | At most 1 MiB of source. The picture has at most `maxPixelSize` pixels on its longer side, and never more than 4096, whatever size the SVG claims. Tested. |
| Many large images on one page fill the memory. | At most 4 images load at once. When the decoded images in memory take 256 MiB, no new one loads and its `alt` shows. Tested. |
| An SVG takes very long, such as nested `use` or filters. | 5 seconds per image, then `alt` shows and the web view is dropped. After 3 in a row a screen draws no more SVG. WebKit draws in a process of its own, so the app stays usable. That process may go on for a moment after the web view is gone (residual risk). Tested with a time limit of zero. |
| A page with very many images starts as many web views. | At most 2 at the same time in the app; the others wait. One whose screen is gone is skipped. Tested. |
| A Markdown image loads from another site. | Only a path that passes core 10.1 loads. Any other source stays a link or text. Tested. |

On macOS the picture has a white background, as no public API makes a web
view transparent there.

Other inputs and outputs, with what they do not cover:

| Path | Notes |
|---|---|
| `allowInsecure` | Lets the client use plain `http` to any host. For development only; with it, the token and pages cross the network in clear text. |
| `HALYARD_REVIEW_DIR` | Debug builds only; release builds hold no capture code. Captures may hold personal data from the page; they are written only to that folder (0700, files 0600, a `.gitignore` of `*`), never sent anywhere, and hold no token. Folder names come from the time, never from server text. Any local process can post `dev.halyard.review.toggle`; it only toggles inspect mode, and a capture still needs a tap and a note. |
| `HALYARD_URL` (example app) | Read from the environment at launch. The example allows plain `http` only to local addresses (ATS `NSAllowsLocalNetworking`). |
| Demo server (`go/cmd/halyard-demo`) | No authentication. Listens on `127.0.0.1:7730` unless `-addr` says otherwise. Refuses a foreign `Host` (DNS rebinding), a foreign `Origin`, and submits that are not JSON, so a web page cannot read or change it; tested. Its task list is in memory and grows with every add; restart it to reset. Never expose it on a network. |
| Generated code | Written by `halyard gen -swift` from a manifest the developer chooses. |

Authentication is out of scope, as in the other runtimes. The caller supplies
a bearer token.

## 6. Differences from TypeScript

None changes a vector result.

- Ids are the type `ID`, which compares bytes.
- The limits of section 5. Markup nested deeper than 64 levels is invalid
  with code `too_deep`.
- The client refuses plain `http` and cross-origin redirects.
- Cancelling the Swift task replaces `AbortSignal`.
- `PageSession` runs on the main actor.
- A custom optimistic kind returns a page or nil, and cannot throw.
- `URLSession` delivers a response only with its first body byte. A stream
  therefore counts as open at the first frame or heartbeat, 15 seconds by
  default in the Go and Elixir servers. A server that sends a comment when it
  opens the stream would remove the delay. 
- A reload that the server answers with 403, 404 or 410 sets `gone`, as a
  stream does. TypeScript throws. So a submit that deletes its own page
  returns its outcome, and the app can open the outcome's `to`.
- When the reload after a stored outcome fails, `submit` still returns the
  outcome and sets `streamError`. TypeScript throws, which reads as a write
  that was not sent.
- `close()` stops the stream but does not give up pending submits; they end
  by outcome, error or the submit timeout (30 s by default).
- An edit frame's `edit` is kept as raw JSON and decoded when applied. A
  malformed edit reloads, as in TypeScript, but an op's block must also have
  a `type`.
- Encoding a decoded page drops members the types do not declare.
- Foundation merges object keys that Unicode treats as equal, and keeps the
  first of two equal keys. TypeScript and Go keep them apart and keep the
  last. This affects the keys of `classes`, `v` and `props`. Ids in values
  compare byte for byte.
- Decoding is stricter below the page: a field of the wrong JSON type, such
  as a numeric choice value or an input without a label, fails the whole page
  or frame. A stream then reconnects with backoff. TypeScript accepts these.
- A `default` on a struct member is ignored, as the manifest spec forbids one.
- Optimistic `set` can write a non-string value differently: very large
  numbers, and the key order of objects.

## 7. Design review

Reviewed with Jeroen on 2026-12-03.

| Question | Decision |
|---|---|
| Where does the SwiftUI renderer live? | Here, as `HalyardUI`. Every client must render the baseline. Renderers for other vocabularies belong in `halyard-components`. |
| Hand-written or generated block types? | Generated, by `halyard gen -swift`. |
| Port of the demo server? | 7730. 7710 is often taken by other local servers. |
| Registry in the first build? | Yes, with codegen and the generic renderer. |
| Scaffolding a new Xcode project from a schema? | Left out for now. |
| Match keys and transitions? | Out of scope. The block wrapper of section 4 is where they would attach. |
