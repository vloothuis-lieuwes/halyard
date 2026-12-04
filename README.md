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
[halyard-components](https://github.com/vloothuis-lieuwes/halyard-components). A JSON manifest describes each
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
| `spec/schema/` | JSON Schema for pages, frames, submits, outcomes, the shell, manifests and scenarios. |
| `spec/vectors/` | Test vectors every implementation runs. |
| `spec/scenarios/` | Client scenarios that `halyard scenarios` plays. |
| `go/` | Go runtime: core functions, manifests, HTTP server helpers, client, page session, the `halyard` tool (gen, diff, conform, scenarios). |
| `go/tui/` | Terminal client built with Bubble Tea. Its own Go module. |
| `ts/` | TypeScript runtime: core functions, client, page session. |
| `ts/lit/` | Web client built with Lit: renderer registry, `<halyard-app>`, forms, the screen stack in browser history. |
| `elixir/` | Elixir package: core functions, manifests, server checks, a Plug adapter. |
| `swift/`, `Package.swift` | Swift package: core functions, manifests, client, page session, and a SwiftUI renderer. An iOS example app. |
| `tools/genvectors.py` | Writes the vectors from hand-written expectations. |

## Versions

The spec and each library are tagged separately: `spec/v2.0.0`,
`go/v0.1.0`, npm versions for `ts/`, and Hex versions for `elixir/`. The Swift package has
no releases yet. Within a major version the spec
only grows (spec 14).

## Terminal client

`go/tui` draws Halyard pages in a terminal. It is its own Go module, so the
core module keeps no dependencies. `go/tui/DESIGN.md` describes it.

Generate the typed props and a renderer scaffold for each vocabulary, edit
the scaffold, and compile your app:

```sh
halyard gen -go tasks/tasks_gen.go -package tasks tasks.json
halyard gen -tui renderers.go -tui-types example.com/app/tasks tasks.json
```

The scaffold registers every type of the vocabulary. Delete a registration
to stop claiming that type; the server then sends its baseline fallback.
`go/tui/example` is a client for the shared demo server.

## Elixir

The package `halyard` in `elixir/` needs Elixir 1.18 or later. It uses the
built-in `JSON` module and has no required dependencies. `elixir/DESIGN.md`
describes it and lists where it differs from Go.

A server implements `Halyard.Provider` and mounts `Halyard.Plug`. Plug is
an optional dependency; the rest of the package works without it.

```elixir
defmodule MyApp.Pages do
  @behaviour Halyard.Provider

  def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "My app"}}

  def page(conn, path, caps) do
    # Authorize with the user's token first. Then build the page from the
    # baseline and the types in caps.
    MyApp.Board.page(Halyard.Plug.authorization(conn), path, caps)
  end

  def submit(conn, submit, caps) do
    # Re-check the submit against the page as it is now. The precondition
    # checks are a first line of defence: perform/2 still compares the
    # tokens in the same step as its write.
    with {:ok, page} <- page(conn, submit.path, caps),
         {:ok, action} <- Halyard.Server.check(page, submit),
         :ok <- Halyard.Server.require_preconditions(page, action, submit),
         :ok <- Halyard.Server.check_preconditions(page, submit) do
      MyApp.Board.perform(action, submit)
    else
      {:error, %Halyard.Problem{} = p} -> {:ok, %Halyard.Outcome{outcome: "refused", refused: [p]}}
      {:error, [%Halyard.Problem{} | _] = ps} -> {:ok, %Halyard.Outcome{outcome: "refused", refused: ps}}
      err -> err
    end
  end
end

# In the supervision tree, so that submits wake streams:
children = [{Halyard.Hub, name: MyApp.Hub}]

# In the router, before Plug.Parsers reads the body:
forward "/halyard", to: Halyard.Plug, init_opts: [provider: MyApp.Pages, hub: MyApp.Hub]
```

### Phoenix

Mount the plug in the router. Phoenix calls `Halyard.Plug.init/1` on every
request of a `forward`, and `Plug.Parsers` in the endpoint reads the body
first, so its body limit applies instead of `:max_body`.

```elixir
forward "/halyard", Halyard.Plug,
  provider: MyApp.Pages,
  hub: {Halyard.Hub.PubSub, MyApp.PubSub}
```

`Halyard.Hub.PubSub` wakes streams on every node through the application's
`Phoenix.PubSub` (an optional dependency). The provider must read its writes
from a source every node sees at once, and topics must not hold secrets.
Topics travel over Erlang distribution or Redis, so use TLS on those links
when they cross a network. Use
`Halyard.Hub.notify({Halyard.Hub.PubSub, MyApp.PubSub}, topics)` after
writes made outside the plug.

`Halyard.Vocabulary` defines structs for a vocabulary at compile time, with
`decode/1` and `encode/1` for each type. The path is relative to the file:

```elixir
defmodule MyApp.Vocab.Demo do
  use Halyard.Vocabulary, manifest: "../../../priv/demo.json"
end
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

A block or markup entry with a `match` key (spec 4.5) zooms into the page it
opens on iOS 18, and back. Live changes to a list animate in place.
`swift/MATCH.md` has the design and the spike's findings. An app that
changes user or server creates a new `HalyardApp`, so no pairing state
carries over.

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

## Conformance

`halyard conform` tests a running server against the HTTP binding (spec 11
and 18.2) without knowing its domain:

```bash
cd go && go run ./cmd/halyard conform https://example.com/halyard
```

It checks that the shell, catalog, manifests, pages, outcomes, problems and
frames match `spec/schema/`, and that pages hold only types in the caps or
the baseline. It sends bad caps and checks for 400 with `invalid` and no
echo of the value. It also checks the caps limits, 404 for an unknown page,
`unknown_action` for an unknown action, and the stream's content type and
first frame. `-path` picks the page to test; the default is the shell's
home. `-token` sends a bearer token.

With `-fixture`, it also tests rules that need a cooperating server. The
server then serves a fixture provider with these pages:

| Path | Behaviour |
|---|---|
| `/conform/live` | A fixed page. Its stream answers 200. The shell's home. |
| `/conform/static` | A fixed page. Its stream answers 204. |
| `/conform/forbidden` | Page and stream answer 403. |
| `/conform/race` | Every build has a new position, so the stream's rebuild after subscribing must send a second frame. |
| `/conform/reload` | Every build asks for a reload. The stream sends a reload frame and closes. |
| `/conform/gone` | Odd builds succeed; even builds answer `not_found`. The stream sends a page frame, then a gone frame, and closes. |
| anything else | `not_found`. |

The stream must send a heartbeat within `-timeout` (default 5 seconds).
The fixture providers are `go/cmd/halyard/conform_test.go` and
`elixir/test/support/conform_fixture.ex`. To run the Elixir one:

```bash
cd elixir && MIX_ENV=test mix run test/conform/server.exs
cd go && go run ./cmd/halyard conform -fixture http://127.0.0.1:4100
```

## Client scenarios

`halyard scenarios` tests a client. It plays the scripts in
`spec/scenarios/` and judges what the client does
(`spec/proposals/client-scenarios.md`):

```bash
cd go && go run ./cmd/halyard scenarios
```

Each run has its own base URL, `http://127.0.0.1:8790/s/<scenario>/<run>/`,
where `<run>` is any name of up to 32 characters `a-z`, `0-9` and `-`. The
first request of the HTTP binding starts the run. It may set
`variant=<name>` and `backoff=<ms>`, the client's longest reconnect wait.
`GET /` lists the scenarios.

Point the client at the base URL. The server checks the requests it makes,
such as no reconnect after a `gone` frame. `GET {base}report` gives the
verdict and the open step. At a checkpoint, a client with a test hook posts
the outline of the page it shows to `POST {base}observe`; without one the
checkpoint is skipped. `ts/test/scenarios.test.ts` does this for
`PageSession`:

```bash
cd ts && HALYARD_SCENARIOS=http://127.0.0.1:8790 npx vitest run test/scenarios.test.ts
```

`go/cmd/halyard/scenarios/` holds a copy of `spec/scenarios/`; a test
keeps them equal.

## Test

```bash
cd go && go test -race ./...
cd ts && npm test
cd elixir && mix deps.get && mix test
swift test
```
