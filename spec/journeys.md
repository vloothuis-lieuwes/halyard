# Portable app testing

One Go walk supplies server responses to each client. The
[trace schema](schema/trace.schema.json) defines two version 1 formats.

* A **recording** (`-trace`) holds the seed, capabilities, actor count,
  starting path, options and steps needed to exercise a live fixture again.
  Keep the original unsigned 64-bit integer seed intact when editing JSON.
* A **journey** (`-journey`) holds a decimal string seed, home, start,
  optional menu and completed events in execution order. Each event has a
  step, before and after pages, the resulting screen stack and, for writes,
  the actual submit and outcome. A failed walk can leave a completed prefix.
  Use the recording to reproduce failures before a step completes.

Actor numbers start at zero and default to zero. Each actor starts with one
screen at `start`. A step has either an action ID or a client operation
(`refresh`, `stream`, `menu`, `back`). Its values are user input. Clients
rebuild the wire submit, including form defaults, tokens and stack. The
result is `navigate` for operations without an outcome, otherwise the outcome
followed by each refusal code separated by slashes. The step also records the
source path and any focus, choice value or destination returned by the server.

The next event for the same actor starts from its last visible page, even
when another actor wrote in between. Drivers compare reconstructed requests,
navigation, settled pages and outcome observations with Go. Navigation and
explicit reads take the destination snapshot as server input. In-place
frames are applied locally. A stream step supplies one snapshot. The
transcript does not model reconnect timing, unsent drafts, overlapping
requests or intermediate fetches during a navigating submit. Keep live
session and application tests for those cases.

Treat both files as sensitive. Journeys include full page content and
submit values. Only publish synthetic fixtures. A journey contains no
server configuration or executable hooks. Run trusted checkers only.

## Run locally

From the repository root, with the toolchains used by CI, install dependencies
once and replay the demo.

```sh
(cd ts && npm ci && npm run build)
(cd ts/lit && npm ci && npx playwright install --only-shell chromium)
(cd elixir && mix deps.get)
python3 tools/portable.py --seed 42
```

The full runner needs macOS for SwiftUI. It generates a two-actor walk
(seed 71) and a form journey using the requested seed. In CI the seed for
the forms is the workflow run ID. The native suites can also run separately
using the checked-in [task journey](client-journey.json) and
[refusal and correction cases](client-refusal.json). To repeat a CI run,
download the demo-journey artifact and set `HALYARD_JOURNEY` to the absolute
path of journey.json and `HALYARD_APP_JOURNEY` to that of walk.json.

For another app, start with a read-only walk. Use a disposable demo with
external effects disabled before passing `-write`.

```sh
(cd go && go build -o ../halyard ./cmd/halyard)
./halyard explore -seed 42 -steps 50 -trace walk.json -journey app.json "$BASE"
python3 tools/portable.py --journey app.json
```

The generic runner checks baseline vocabulary transcripts in the terminal renderer,
TypeScript and Swift sessions and Elixir protocol implementation. The
Chromium and hosted SwiftUI control tests have app-specific selectors for
the demo. Add equivalent control tests for custom renderers. The demo tests
exercise keyboard form submission, accessibility roles, text input focus,
dismissal and visibility of the saved title. See the [Playwright
test](../ts/lit/journeys/portable.spec.ts), [terminal keyboard test](../go/client/tui/journey_test.go), [session rendering test](../tools/portable_test.go)
and [SwiftUI test](../swift/Tests/HalyardTests/PageContextTests.swift).
Elixir has no graphical client.

## Application properties

Use the callback for assertions that hold after each interaction. Keep
model state outside the callback and initialize it once per replay. The
following examples assume a task app whose add action focuses the new item.

```ts
import { replayJourney } from "@sourcehaven/halyard";
import { expect } from "vitest";

await replayJourney(journey, ({ submit, outcome, after }) => {
  if (submit?.action === "add" && outcome?.outcome === "stored") {
    expect(after.blocks.find(b => b.id === outcome.focus)?.label).toBe(submit.values?.title);
  }
});
```

```swift
let journey = try JSONDecoder().decode(Journey.self, from: data)
try await journey.replay { event in
    if event.submit?.action == "add", event.outcome?.outcome == "stored" {
        let task = try #require(event.after.blocks.first { $0.id == event.outcome?.focus })
        #expect(task.label == event.submit?.values?["title"]?.stringValue)
    }
}
```

```elixir
Halyard.Journey.replay!(JSON.decode!(data), fn event ->
  if event.submit && event.submit.action == "add" && event.outcome.outcome == "stored" do
    task = Enum.find(event.after.blocks, &(&1.id == event.outcome.focus))
    assert task.label == event.submit.values["title"]
  end
end)
```

```go
err := transcript.Replay(ctx, func(e explore.Interaction, sess *session.Session) error {
    screen, _, err := tui.RenderSession(ctx, sess, nil, 100, 30)
    if err != nil {
        return err
    }
    if e.Step.Action == "add" && e.Step.Result == "stored" &&
        !strings.Contains(screen, e.Submit.Values["title"].(string)) {
        return errors.New("created title is missing")
    }
    return nil
})
```

See the [Go guide](../go/explore/README.md) for generation, reset and shrinking.
