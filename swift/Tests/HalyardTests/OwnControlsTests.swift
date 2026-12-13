import Foundation
import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private struct OnePage: SessionClient {
    let page: Page
    func page(_ path: String) async throws -> Page { page }
    func submit(_ s: Submit) async throws -> Outcome { Outcome(outcome: "stored") }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

/// Two blocks with a primary action and a grading action. A card needs `owner` and `span.start`.
private func cards(valid: Bool = true) -> Page {
    var p = Page(path: "/t", title: "Cards", position: "1")
    var a = Block(id: "A", type: Demo.CardV1.typeName, label: "Alpha",
        props: valid ? ["owner": .string("x"), "span": .object(["start": .string("2026-01-01")])] : [:])
    var b = Block(id: "B", type: "halyard.entry@1", label: "Beta")
    a.class = "c"
    b.class = "c"
    p.blocks = [a, b]
    var see = Action(id: "see", kind: "open", label: "See", scope: Scope(level: "block"), to: "/see")
    see.prefetch = .visible
    p.actions = [
        see,
        Action(id: "knew", kind: "submit", label: "Knew it", scope: Scope(level: "block")),
    ]
    p.classes = ["c": BlockClass(actions: ["knew"])]
    return p
}

@MainActor private func context(_ page: Page, own: Bool) async throws -> PageContext {
    let session = PageSession(client: OnePage(page: page), path: "/t")
    try await session.load()
    var r = Renderers(vocabularies: [Demo.self])
    r.block(Demo.CardV1.self, ownControls: own) { _ in Text(verbatim: "card") }
    return PageContext(session: session, renderers: r) { _, _ in }
}

@MainActor @Test func aViewWithItsOwnControlsKeepsThemFromRowAndLens() async throws {
    let page = cards()
    let c = try await context(page, own: true)
    let lens = LensItem(page: page, props: (), root: try tree(page), context: c)
    // The row, the prefetch of its primary action and the lens offer nothing for it.
    #expect(c.rowActions("A").isEmpty && c.visiblePath("A") == nil)
    #expect(lens.blockActions("A").isEmpty && lens.primaryAction("A") == nil)
    // Its own view gets them all; another block's view does not.
    let card = try #require(lens.blockItem(page.blocks[0], as: Demo.CardV1.self))
    #expect(card.actions.map(\.id) == ["see", "knew"] && card.actions(of: "A").count == 2)
    #expect(BlockItem(block: page.blocks[1], props: (), context: c).actions(of: "A").isEmpty)
    // Other blocks keep the client's controls.
    #expect(c.rowActions("B").map(\.id) == ["see", "knew"] && lens.primaryAction("B")?.id == "see")
    #expect(c.visiblePath("B") == "/see")
}

@MainActor @Test func theClientDrawsControlsWithoutTheOptionOrWithoutProps() async throws {
    #expect(try await context(cards(), own: false).rowActions("A").count == 2)
    // The placeholder of a block that does not decode draws no controls.
    #expect(try await context(cards(valid: false), own: true).rowActions("A").count == 2)
}
