# Design: domain, client and server in the code layout

Status: proposed (2026-12-08). Go first; TS, Swift and Elixir follow.

## 1. Goal

A reader should see from the folder names what the code is about and which
side runs it. The top level of each runtime names the role; the level below
names the domain, using the names of the spec sections.

## 2. Placement rule

- `domain/` holds the rules that both a client and a server run.
- `client/` holds what only a client runs: transport, live state, and the
  client rules of the spec (6.1.4, 7.3, 10.1, 10.2, 13).
- `server/` holds what only a server runs: the HTTP binding and fitting a
  response to a client's caps (16 to 18).
- The module root (package `halyard`) holds the protocol: the wire types,
  their JSON codecs, limits and syntax checks such as `ValidPath`.

Imports point one way: `client` and `server` import `domain` and the root;
`domain` imports the root; neither side imports the other.

Two exceptions keep code with the rule it shares internals with:

- `Resolver` stays whole in `domain/action`. The server uses its form, bulk
  and autosave methods to check submits, and Go keeps methods with their
  type. Its client-only methods (drop zones, form values, search results)
  stay with it.
- `Diff` and `DiffEdit` stay in `domain/frame` next to `ApplyFrame`. They
  share the edit helpers and are tested as inverses.

## 3. Go layout

```text
go/                     package halyard: wire types, codecs, limits
  domain/
    page/               tree, validate, flatten, pairing, marks, decorations, clone
    action/             Resolver: actions, kinds, bulk, forms, query, prefetch, search
    frame/              apply, diff, edit frames
    submit/             notices
    manifest/           vocabulary manifests, catalog, caps
    baseline/           generated baseline types
  client/               HTTP transport, SSE
    session/            live page, queue, optimistic changes, refreshed preconditions
    shell/              navigation, regions, navigation keys, search paths
    view/               outline, raw values, relation suggestions
    tui/                terminal client (own module)
  server/               HTTP binding, hub, uploads
    vocab/              type fallback, caps fallback, kind fitting, decoration trim, nav fallback
  cmd/  gen/
  vectors/              the shared test vectors, run against all packages
```

Go names a package by its last path element, so `domain/frame` and a
future `client/frame` would both be `frame`. Code that needs both uses an
import alias.

## 4. Threat model

The change moves code; it does not change behaviour. The threats are
regressions introduced by the move.

| Threat | Effect | Control |
|---|---|---|
| A server check is dropped or no longer called (submit validation, preconditions, upload limits, strict kind checks). | The server accepts input it used to refuse. | The server and vector tests run unchanged; no test is deleted, only moved. |
| A limit constant is duplicated and the copies drift. | One side enforces a different limit. | Limits live once, in the root package. |
| An unexported helper is exported to cross a package line. | Callers can bypass an invariant the helper assumed. | Each newly exported name is listed in the PR and reviewed. |
| A client rule moves to the server side or back. | The wrong side trusts it. | Placement follows section 2; imports enforce the direction. |

## 5. Review

Pending.
