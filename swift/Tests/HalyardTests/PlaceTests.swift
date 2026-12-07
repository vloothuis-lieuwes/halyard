import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private func page() -> Page {
    var p = Page(path: "/p", title: "P", position: "1")
    p.blocks = ["a", "b", "c", "d"].map { Block(id: ID($0), type: "halyard.entry@1", label: $0.uppercased()) }
    var g = Markup(id: "g", kind: "demo.lane@1")
    g.start = "b"
    g.end = "c"
    var s = Markup(id: "s", kind: "halyard.section@1", label: "S")
    s.start = "c"
    s.end = "c"
    s.parent = "g"
    p.markup = [g, s]
    return p
}

@MainActor @Test func placementsRegisterByKind() {
    var r = Renderers(vocabularies: [Demo.self])
    r.place(Demo.LaneV1.self) { _ in HStackLayout() }
    #expect(r.placements["demo.lane@1"] != nil)
    #expect(r.caps.contains("demo.lane@1"))
}

@Test func rootChildrenKeepTreeOrder() throws {
    let root = try tree(page())
    // Block a, then layout markup g, then block d: never all blocks first (core 4.6).
    #expect(rootParts(root.children).map(\.id) == ["b:a", "m:g", "b:d"])
    #expect(flatBlocks(root.children).map(\.id) == ["a", "b", "c", "d"])
}
