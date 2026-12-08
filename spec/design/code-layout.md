# Design: domain, client and server in the code layout

Status: accepted (2026-12-08) for Go. TS, Swift and Elixir follow.
Section 6 records the design review.

## 1. Goal

A reader should see from the folder names what the code is about and which
side runs it. The top level of each runtime names the role; the level below
names the domain, using the names of the spec sections.

## 2. Placement rule

- `domain/` holds every rule whose definition client and server share,
  whichever side calls a given function.
- `client/` holds what only a client runs: transport, live state, and the
  client rules of the spec (7.3, 10.1, 10.2, 13).
- `server/` holds what only a server runs: the HTTP binding and fitting a
  response to a client's caps (16 to 18).
- The module root (package `halyard`) holds the protocol: the wire types,
  their JSON codecs, wire limits, caps names and syntax checks such as
  `ValidPath` and `RegionProblems`.

By this rule `Resolver` stays whole in `domain/action`: the server uses its
form, bulk and autosave methods to check submits, and spec 6 defines all
of them. `Diff` stays in `domain/frame` with `ApplyFrame`: spec 9 defines
both directions.

## 3. Layers

```text
domain/manifest, domain/baseline   vocabularies; import nothing else here
halyard (module root)              protocol; imports the vocabularies
domain/*                           imports the protocol and the vocabularies
client/*, server/*                 import the layers above, never each other
cmd, gen, vectors                  may import every layer
```

`go/layout_test.go` enforces this by reading the imports of every Go
file, in both Go modules.
Production code and internal tests follow it strictly. An external test
package of the client may start a server, and the reverse, to test the
HTTP binding end to end.

## 4. Go layout

```text
go/                     package halyard: wire types, codecs, wire limits, caps names
  domain/
    page/               tree, validate, flatten, pairing, decorations, clone
    action/             Resolver: actions, kinds, bulk, forms, query, quotes,
                        relation paths, prefetch paths, search results
    frame/              apply, diff, edit frames
    manifest/           vocabulary manifests, catalog, caps
    baseline/           generated baseline types
  client/               HTTP transport, SSE
    session/            live page, queue, optimistic changes, refreshed preconditions
    shell/              navigation, regions, navigation keys, search paths
    input/              relation suggestions, created entries, raw values
    outline/            the outline
    tui/                terminal client (own module)
  server/               HTTP binding, hub, uploads
    fit/                type fallback, caps fallback, kinds, decorations, nav fallback
  cmd/  gen/
  vectors/              the shared test vectors, run against all layers
```

Go names a package by the last element of its path. Code that imports a
package whose name it also uses for a local name needs an alias; the TUI
imports `client/input` as `hinput` because it has its own `input` type.

## 5. Threat model

The change moves code; it does not change behaviour. The threats are
regressions introduced by the move.

| Threat | Effect | Control |
|---|---|---|
| A server check is dropped or no longer called (submit validation, preconditions, upload limits, strict kind checks). | The server accepts input it used to refuse. | The same 1,400 tests pass before and after, by name, including all 838 vector cases. |
| A white-box test is lost when it moves package. | A rule loses its test without notice. | The test names before and after are compared; none is missing. |
| A JSON codec method is detached from its type. | The wire encoding changes with no compile error. | Codecs stay in the root with their types; the vector round trips cover them. |
| An error value is defined twice. | `errors.Is` stops matching, for example a reload becomes a generic error. | Each error moved once; none was copied. |
| A limit constant is duplicated and the copies drift. | One side enforces a different limit. | Each limit is defined once, in the package that enforces it; none was copied. |
| An unexported name is exported to cross a package line. | Callers can bypass an invariant, or a field reaches the wire. | Four names were exported, listed in section 7. Fields were kept unexported: `Edit` gained a `Malformed` method instead. |
| A client rule moves to the server side or back. | The wrong side trusts it. | `layout_test.go` fails on an import against section 3. It finds a misplaced rule only through such an import. |

## 6. Review

A design review accepted the layout with changes, all adopted except one:

- Region checks, notices, codecs and caps names stay in the root;
  `RelationPath` and the quote checks go to `domain/action`.
- `kinds.go` splits: the kind rules go to `domain/action`, `FitKinds` and
  `FitFrame` to `server/fit`.
- `domain/submit` is dropped; notices are protocol.
- `server/vocab` is `server/fit`; `client/view` is `client/outline` and
  `client/input`.
- The placeholder pattern is exported, not copied.
- An import test replaces the claim that imports enforce the direction.

Not adopted: the review proposed leaving `manifest` and `baseline` at the
top of the module. They moved under `domain/` because they are shared
domain code; section 3 states their layer.

## 7. Newly exported names

| Name | Why |
|---|---|
| `halyard.PrefetchLevel.Rank` | `domain/action` orders prefetch levels. |
| `halyard.Edit.Malformed` | `domain/frame` reloads on an edit that did not decode. |
| `action.Resolver.OnFileForm` | `server/fit` drops file forms for clients without uploads. |
| `action.Placeholder` | `server/fit` finds placeholders in fallback actions. |
