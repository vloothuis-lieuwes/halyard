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
| `elixir/` | Elixir package: core functions, manifests, server checks, a Plug adapter. |
| `swift/`, `Package.swift` | Swift package: core functions, manifests, client, page session, and a SwiftUI renderer. An iOS example app. |
| `tools/genvectors.py` | Writes the vectors from hand-written expectations. |

## Versions

The spec and each library are tagged separately: `spec/v2.0.0`,
`go/v0.1.0`, npm versions for `ts/`, and Hex versions for `elixir/`. The Swift package has
no releases yet. Within a major version the spec
only grows (spec 14).

## Elixir

The package `halyard` in `elixir/` needs Elixir 1.18 or later. It uses the
built-in `JSON` module and has no required dependencies. `elixir/DESIGN.md`
describes it and lists where it differs from Go.

A server implements `Halyard.Provider` and mounts `Halyard.Plug`. Plug is
an optional dependency; the rest of the package works without it.

```elixir
defmodule MyApp.Pages do
  @behaviour Halyard.Provider

  def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.0", title: "My app"}}

  def page(conn, path, caps) do
    # Authorize with the user's token first. Then build the page from the
    # baseline and the types in caps.
    MyApp.Board.page(Halyard.Plug.authorization(conn), path, caps)
  end

  def submit(conn, submit, caps) do
    # Re-check the submit against the page as it is now.
    with {:ok, page} <- page(conn, submit.path, caps),
         {:ok, action} <- Halyard.Server.check(page, submit) do
      MyApp.Board.perform(action, submit)
    else
      {:error, %Halyard.Problem{} = p} -> {:ok, %Halyard.Outcome{outcome: "refused", refused: [p]}}
      err -> err
    end
  end
end

# In the supervision tree, so that submits wake streams:
children = [{Halyard.Hub, name: MyApp.Hub}]

# In the router, before Plug.Parsers reads the body:
forward "/halyard", to: Halyard.Plug, init_opts: [provider: MyApp.Pages, hub: MyApp.Hub]
```

`halyard gen` writes Elixir structs for a vocabulary, with `decode/1` and
`encode/1` for each type:

```bash
cd go && go run ./cmd/halyard gen -ex ../lib/my_app/demo.ex -ex-module MyApp.Demo demo.json
```

## Swift

The Swift package has two libraries, for iOS 17 and macOS 14 or later, with
no dependencies. `Halyard` is the client: core functions, manifests, the HTTP
client and `PageSession`. `HalyardUI` is a SwiftUI renderer with a registry.
`swift/DESIGN.md` describes both and lists where they differ from
TypeScript.

Generate types for a vocabulary, then register it. Every type of the
vocabulary gets a generic view drawn from the manifest. Register a view to
replace one:

```bash
cd go && go run ./cmd/halyard gen -swift ../MyApp/Tasks.swift tasks.json
```

```swift
import HalyardUI

var renderers = Renderers(vocabularies: [Tasks.self])
renderers.block(Tasks.TaskV1.self) { TaskView(item: $0) }

HalyardApp(server: url, renderers: renderers, token: { await auth.token() })
```

Show labels, details and props as plain text, with `Text(verbatim:)`. The
generic view shows every declared prop, so a prop is never hidden from the
user.

### Example app

`swift/Example` is an iOS app for the demo server in `go/cmd/halyard-demo`.
It needs XcodeGen.

```bash
cd go && go run ./cmd/halyard-demo
```

```bash
cd swift/Example && xcodegen generate && open HalyardExample.xcodeproj
```

The server listens on `127.0.0.1:7730` and changes a task every few seconds.
It has no authentication: do not expose it on a network.
Set `HALYARD_URL` in the scheme to use another server.

## Test

```bash
cd go && go test -race ./...
cd ts && npm test
cd elixir && mix deps.get && mix test
swift test
```
