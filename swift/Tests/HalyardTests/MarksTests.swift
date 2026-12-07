import Foundation
import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private actor Recorder: SessionClient {
    let page: Page
    private(set) var submits: [Submit] = []

    init(_ page: Page) { self.page = page }

    func page(_ path: String) async throws -> Page { page }

    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return Outcome(outcome: "stored")
    }

    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

private func doc() -> Page {
    var p = Page(path: "/d", title: "Doc", position: "1")
    var a = Block(id: "A", type: "halyard.entry@1", label: "A", props: ["text": .string("a😀b token c")])
    a.class = "blk"
    a.marks = .array([
        .object(["id": .string("c1"), "start": .number(1), "end": .number(3), "label": .string("Ann"), "class": .string("own")]),
        .object(["id": .string("c2"), "start": .number(2), "end": .number(9), "label": .string("Bob")]),
    ])
    p.blocks = [a]
    p.actions = [
        Action(id: "comment", kind: "submit", label: "Comment", scope: Scope(level: "gesture", gesture: "quote")),
        Action(id: "resolve", kind: "submit", label: "Resolve", scope: Scope(level: "mark")),
    ]
    p.classes = ["blk": BlockClass(actions: ["comment"]), "own": BlockClass(actions: ["resolve"])]
    return p
}

@MainActor private func context(_ client: Recorder) async throws -> PageContext {
    let session = PageSession(client: client, path: "/d")
    try await session.load()
    return PageContext(session: session, renderers: Renderers()) { _, _ in }
}

@Test func quoteValuesTrimAndBoundTheContext() throws {
    let v = try #require(quoteValues("  token ", before: String(repeating: "x", count: 40), after: "c"))
    #expect(v["quote"] == .string("token"))
    #expect(v["prefix"]?.stringValue == String(repeating: "x", count: 30) + "  ")
    #expect(v["suffix"] == .string(" c"))
    #expect(quoteValues("   ", before: "", after: "") == nil)
    #expect(quoteValues(String(repeating: "😀", count: 1001), before: "", after: "") == nil)
    #expect(quoteProblem(v) == nil)
}

@MainActor @Test func markedTextCutsAtEveryMarkEnd() async throws {
    let c = try await context(Recorder(doc()))
    let marks = c.marks("A")
    #expect(marks.map(\.id) == ["c1", "c2"])
    let t = MarkedText(text: "a😀b token c", marks: marks)
    #expect(t.segments.map(\.text) == ["a", "😀", "b", " token", " c"])
    #expect(t.segments.map(\.covering) == [[], [0], [0, 1], [1], []])
    #expect(c.markActions("c1").map(\.id) == ["resolve"])
    #expect(c.markActions("c2").isEmpty)
}

@MainActor @Test func aBlockSendsAQuoteAndAMarkAction() async throws {
    let client = Recorder(doc())
    let c = try await context(client)
    let block = BlockItem(block: doc().blocks[0], props: (), context: c)
    let comment = try #require(block.actions.first { $0.id == "comment" })
    // Values outside the bounds are not sent.
    #expect(await block.quote(comment, values: ["quote": .string("")]) == nil)
    let v = try #require(quoteValues("token", before: "a😀b ", after: " c"))
    #expect(await block.quote(comment, values: v)?.outcome == "stored")
    let sent = try #require(await client.submits.first)
    #expect(sent.subject == "A")
    #expect(sent.values == v)
    block.perform(try #require(block.markActions("c1").first), mark: "c1")
    try await until { await client.submits.count == 2 }
    #expect(await client.submits.last?.subject == "c1")
}

@MainActor private func until(_ condition: () async -> Bool) async throws {
    for _ in 0..<2500 {
        if await condition() { return }
        try await Task.sleep(for: .milliseconds(2))
    }
    Issue.record("condition not met")
}
