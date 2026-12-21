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
| `spec/manifests/halyard/` | The baseline vocabulary's manifest, one file per type. Edit these. |
| `spec/manifests/halyard.json` | The baseline manifest as one document, built by `halyard bundle`. `go/domain/manifest/` and `elixir/priv/` hold copies. |
| `spec/schema/` | JSON Schema for pages, frames, submits, outcomes, the shell, manifests and scenarios. |
| `spec/vectors/` | Test vectors every implementation runs. |
| `spec/scenarios/` | Client scenarios that `halyard scenarios` plays. |
| `go/` | Go runtime. The module root holds the protocol types; `spec/design/code-layout.md` describes the layout. |
| `go/domain/` | Rules both sides run: pages, actions and forms, frames, manifests, the baseline types. |
| `go/client/` | HTTP client, [page session](spec/design/session-invariants.md), navigation and regions, inputs, the outline. |
| `go/server/` | HTTP server helpers, and fitting responses to a client's caps. |
| `go/cmd/`, `go/gen/`, `go/vectors/` | The `halyard` tool (gen, bundle, diff, conform, explore, replay, scenarios), code generation, the shared vectors. |
| `go/client/tui/` | Terminal client built with Bubble Tea. Its own Go module. |
| `ts/` | TypeScript runtime: core functions, client, page session. |
| `ts/lit/` | Web client built with Lit: renderer registry, `<halyard-app>`, forms, the screen stack in browser history. A Git install of this repository exports it as `@sourcehaven/halyard/lit`, `@sourcehaven/halyard/lit/app` and `@sourcehaven/halyard/lit/style.css`; install `lit` alongside. |
| `elixir/` | Elixir package: core functions, manifests, server checks, a Plug adapter. |
| `swift/`, `Package.swift` | Swift package: core functions, manifests, client, page session, and a SwiftUI renderer. An iOS example app. |
| `tools/genvectors.py` | Writes the vectors from hand-written expectations. |

## Versions

The spec and each library are tagged separately: `spec/v2.0.0`,
`go/v0.1.0`, npm versions for `ts/`, and Hex versions for `elixir/`. The Swift package has
no releases yet. Within a major version the spec
only grows (spec 14).

## Terminal client

`go/client/tui` draws Halyard pages in a terminal. It is its own Go module, so the
core module keeps no dependencies. `go/client/tui/DESIGN.md` describes it.

Generate the typed props and a renderer scaffold for each vocabulary, edit
the scaffold, and compile your app:

```sh
halyard gen -go tasks/tasks_gen.go -package tasks tasks.json
halyard gen -tui renderers.go -tui-types example.com/app/tasks tasks.json
```

The scaffold registers every type of the vocabulary. Delete a registration
to stop claiming that type; the server then sends its baseline fallback.
`go/client/tui/example` is a client for the shared demo server.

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

It also sends hostile input and checks that the server stays correct and
up: paths over 2048 bytes (in bytes, not characters), submits of the wrong
media type, malformed, truncated, deeply nested or 4 MiB submit bodies,
garbage in query values, wrong methods and odd `stack` values. It checks
that a stream works with gzip accepted, that caps do not change which blocks
a user sees, that no other origin gets credentialed CORS access, and that a
5xx answer shows no stack trace. Without `-fixture` it never stores data:
every submit names an unknown action or does not parse.

Each check gives `ok`, `warn`, `FAIL` or `skip`. `FAIL` is a broken MUST or
a server fault (a 5xx for bad input, a hang). `warn` is a broken SHOULD or
a production concern the spec does not fix, such as a missing
`Cache-Control: no-store` or slow answers. Warnings fail the run only with
`-strict`.

`-load N` adds load checks: 32×N parallel page requests, 16×N parallel
streams and 64×N streams dropped at once. A p95 latency over `-budget`
(default 1 s) is a warning. Load checks are off by default, so a run
against a shared server stays light.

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
| `/conform/echo` and below | A fixed page whose `path` is the path asked for, byte for byte. Its stream answers 204. |
| `/conform/counter/<run>` | One counter per path. Block `n` (class `counter`, which lists `bump`) has field `count`, and `v.count` and the page position both equal the count as a decimal string, starting at `0`. Block `locked` has no class and the same token. Block action `bump` (submit, `touches: ["count"]`) adds one in the same step as it compares the preconditions. It refuses a missing precondition with `invalid` on `/fields/count`, a wrong or extra one with `stale` on `/fields/<field>`, and an unresolvable submit with `unknown_action`. A stored bump wakes the page's streams. |
| `/conform/nav` | Like `live`, with page actions `finish` (submit; its outcome is stored with `to: /conform/live`, `intent: task`, `dismiss: true`), `close` (`dismiss: true`, no `to`) and `back` (`dismiss: true`, `until: /conform/live`). |
| `/conform/big` | Position `1`. 10 000 `halyard.entry@1` blocks `b0`…`b9999` labelled `Item <i>` with text `Text <i>`, in 100 `halyard.section@1` markup entries `s0`…`s99` labelled `Section <j>`, each over 100 blocks. |
| `/conform/weird` | Position `1`. One `halyard.entry@1` block per entry of `spec/conform/weird.json`, in that order, with that id, and the label as both `label` and text. |
| `/conform/grow/<run>` | One page per path. Build n (1, 2, …) has position n, `5000 + n` `halyard.entry@1` blocks `g0`… labelled `Item <i>`, and one `halyard.section@1` entry `all` labelled `All` over all of them. |
| `/conform/broken` | The build fails with an internal error whose text looks like a stack trace. Page and stream must not show it. |
| anything else | `not_found`. |

The runner picks a random `<run>`, so runs against one server do not
share counters. The stream must send a heartbeat within `-timeout`
(default 5 seconds); without one it warns. The fixture providers are
`go/cmd/halyard/conform_test.go` and
`elixir/test/support/conform_fixture.ex`. They are test code: serve them on
loopback only, because the echo and grow pages take any path. To run the
Elixir one:

```bash
cd elixir && MIX_ENV=test mix run test/conform/server.exs
cd go && go run ./cmd/halyard conform -fixture -load 1 http://127.0.0.1:4100
```

## Testing applications

`halyard explore` walks an app from its shell home. It chooses among the
actions on the current page, generates inputs and checks the pages, frames
and outcomes it receives. By default it browses without submitting and
uses a fresh in-memory graph to find untried interactions. Use
`-strategy family` for the previous action-family selection.

```sh
cd go
go run ./cmd/halyard explore -seed 42 -steps 100 -trace walk.json "$BASE"
go run ./cmd/halyard replay walk.json "$BASE"
```

On a disposable fixture, add `-write` to exercise submits. The
[application testing guide](go/explore/README.md) covers coverage reports,
fixture resets, shrinking, multiple actors, Go properties and the
[Rela Sail Atlas example](go/explore/atlas_test.go).

Use `-journey app.json` to capture full pages and submits for
[portable replay](spec/journeys.md). From the repository root,
`python3 tools/portable.py --journey app.json` compares the same walk
in TypeScript, Swift, Elixir and the Go terminal client. Keep these files
private. Use `-check-journey` to shrink failures of a native property.

To promote a recorded interaction into a browser regression test, see
[the Chromium journey](ts/lit/README.md#replay-a-journey-in-chromium).
It takes a move from a walk, exercises it by dragging and by keyboard,
and checks the saved result after reloading. For request timing and the
state shown between events, see the [session matrix](spec/design/session-matrix.md)
and [bounded schedules](spec/design/session-invariants.md#exploring-completion-order).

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
