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

## 3. Build order

1. **Runtime.** `Halyard`, passing the vectors in `spec/vectors/`.
2. **App.** `HalyardUI` with the baseline renderers and the registry, and an
   example iOS app against a Go demo server.
3. **Schema.** `halyard gen -swift` (in `go/gen`), the generic renderer, and
   a demo vocabulary in the example.

## 4. Planned UI API

This section applies to steps 2 and 3.

```swift
var renderers = Renderers(vocabularies: [Demo.self])
renderers.block(Demo.CardV1.self) { card in CardView(card) }

HalyardApp(server: url, renderers: renderers)
```

- Caps come from the registry. A client claims only types it can draw.
- A generic renderer draws any block type of a known manifest from its
  declared props. A registered view replaces it.
- An unknown block shows its label and actions. An unknown or invalid lens
  shows the outline.
- A renderer gets typed props, the id, the label, the allowed actions,
  `perform` and `open`. It never gets the client or the token.
- The library wraps every block and supplies the action menu, forms and
  pending state. The wrapper is keyed by block id.
- `halyard gen -swift` writes one `Vocabulary` type with a typed struct per
  type version. Running it needs the `halyard` binary only.

## 5. Threat model

The app trusts the configured server to supply content. It does not trust it
to run code, to crash the app, or to choose where the token goes. The network
is untrusted.

| Threat | Mitigation |
|---|---|
| Server text becomes a link or formatting. | Views show server text verbatim, never as Markdown or a localisation key. The documentation says custom renderers must do the same. |
| A `to` value opens another site or app. | It is only ever a Halyard page path, sent as the `path` query value. It is never opened as a URL. |
| A query value changes the request. | Every value is percent-encoded except unreserved characters. |
| The token is sent to another host. | Redirects to another origin (scheme, host, port) are refused. |
| The token or pages are read on the network. | The client refuses `http` except for loopback hosts, unless the caller opts out. |
| Pages or tokens stay on the device. | Ephemeral URL session without cache, cookies or credential store. Nothing is logged. |
| Malformed data crashes the app. | No forced unwraps on server data. Duplicate ids give `InvalidPage`, never a trap. |
| Large or deeply nested data exhausts memory or the stack. | Limits: 8 MiB per response body and per stream event, 64 levels of JSON nesting, 64 levels of markup nesting. These bound memory and the stack, not CPU time. |
| Two ids that look alike are treated as one. | Ids compare byte for byte (`ID`), as in Go and TypeScript. Object keys are an exception (section 6). |
| A hidden or forged action is submitted. | The server checks every submit. Classes stay hints. |
| A page stays visible after access is removed. | A `gone` frame or a 403, 404 or 410 sets `gone`. The UI then replaces the content with the problem. |
| A prop with no custom view is assumed hidden. | The generic renderer shows every declared prop. The documentation says props are visible to the user. |
| Manifest names or docs inject code through the generator (step 3). | Names are checked by the manifest grammar, Swift keywords are escaped, and strings are written as escaped literals. |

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
| Registry in the first build? | Yes, with codegen and the generic renderer. |
| Scaffolding a new Xcode project from a schema? | Left out for now. |
| Match keys and transitions? | Out of scope. The block wrapper of section 4 is where they would attach. |

Until step 3, the baseline types are written by hand in `Baseline.swift`.
A test checks that the embedded manifest equals
`spec/manifests/halyard.json`.
