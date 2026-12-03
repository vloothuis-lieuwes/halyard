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

The core defines one small baseline vocabulary that every client renders.
Other block types and lenses come from vocabularies, such as
[halyard-components](../halyard-components). A JSON manifest describes each
vocabulary. A client sends the types it renders as caps; the server sends
only those and the baseline.

Blocks and markup may carry **decorations**: presentation effects such as
a card surface. A client may always ignore a decoration, so decorations
never carry information.

## Layout

| Path | Contents |
|---|---|
| `spec/core.md` | The core specification. |
| `spec/manifest.md` | Vocabulary manifests: format, decoding, compatibility. |
| `spec/manifests/halyard.json` | The baseline vocabulary's manifest. |
| `spec/schema/` | JSON Schema for pages, frames, submits, outcomes, the shell and manifests. |
| `spec/vectors/` | Test vectors every implementation runs. |
| `go/` | Go runtime: core functions, manifests, HTTP server helpers, client, the `halyard` tool. |
| `ts/` | TypeScript runtime: core functions, client, page session. |
| `tools/genvectors.py` | Writes the vectors from hand-written expectations. |

## Versions

The spec and each library are tagged separately: `spec/v2.0.0`,
`go/v0.1.0`, and npm versions for `ts/`. Within a major version the spec
only grows (spec 14).

## Test

```bash
cd go && go test -race ./...
cd ts && npm test
```
