import Halyard
import HalyardUI
import SwiftUI

@main
struct HalyardExampleApp: App {
    /// The demo server: `go run ./cmd/halyard-demo` in `go/`. Set HALYARD_URL to use another.
    let server = URL(string: ProcessInfo.processInfo.environment["HALYARD_URL"] ?? "http://localhost:7730/halyard")!

    var renderers: Renderers {
        // Every type of the tasks vocabulary is drawn from its manifest.
        var r = Renderers(vocabularies: [Tasks.self])
        // tasks.task@1 gets its own view; tasks.note@1 keeps the generic one.
        r.block(Tasks.TaskV1.self) { TaskView(item: $0) }
        return r
    }

    var body: some Scene {
        WindowGroup {
            HalyardApp(server: server, renderers: renderers)
        }
    }
}
