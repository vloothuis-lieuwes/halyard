# Halyard

Halyard is a protocol for server-driven user interfaces. A server sends
pages; a generic client draws them, lets the user act on them, and keeps
them fresh. The client knows nothing about the server's domain.

A page is flat **blocks**, **stand-off markup** over them (lanes, groups,
sections), **links** between blocks, and **actions** scoped to the page,
markup, a block, a field or a gesture. Shared **classes** say what each block
may do. Submits name an action; the server decides. **Frames** keep pages
fresh. Every client can draw every page as an **outline**, so a client
degrades instead of failing.

The core defines no block types or lenses. Those come from a vocabulary,
such as [halyard-components](../halyard-components).

## Layout

| Path | Contents |
|---|---|
| `spec/core.md` | The core specification. |
| `spec/schema/` | JSON Schema for pages, frames, submits, outcomes and the shell. |
| `spec/vectors/` | Test vectors every implementation runs. |
| `go/` | Go runtime: core functions, HTTP server helpers, client. |
| `ts/` | TypeScript runtime: core functions, client, page session. |
| `tools/genvectors.py` | Writes the vectors from hand-written expectations. |

## Versions

The spec and each library are tagged separately: `spec/v1.0.0`,
`go/v0.1.0`, and npm versions for `ts/`. Within a major version the spec
only grows (spec 14).

## Test

```bash
cd go && go test -race ./...
cd ts && npm test
```
