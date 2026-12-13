import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

private enum Beeper: Vocabulary {
    static let manifest = Manifest(embedded: #"""
        {"halyardManifest": 1, "vocabulary": "kd", "actions": {"beep@1": {"doc": "Beeps. Nothing leaves the client.",
          "props": {"tone": {"type": "string", "role": "core", "doc": "t"}}}}}
        """#)

    struct BeepV1: ActionProps {
        static let vocabulary = Beeper.manifest
        static let typeName = "kd.beep@1"
        let tone: String
        init(_ values: Props) { tone = values["tone"]?.stringValue ?? "" }
    }
}

private struct OnePage: SessionClient {
    let shown: Page
    func page(_ path: String) async throws -> Page { shown }
    func submit(_ s: Submit) async throws -> Outcome { Outcome(outcome: "stored") }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

private func beep(_ id: ID, _ tone: String?) -> Action {
    var a = Action(id: id, kind: "kd.beep@1", label: "Beep", scope: Scope(level: "block"))
    a.props = tone.map { ["tone": .string($0)] }
    return a
}

private func page(_ actions: [Action]) -> Page {
    var p = Page(path: "/p", title: "P", position: "1")
    p.blocks = [Block(id: "a", type: "halyard.entry@1", label: "Alpha", props: nil)]
    p.actions = actions
    return p
}

@MainActor @Test func aVocabularyKindRunsOnActivation() async throws {
    var ran: [String] = []
    var r = Renderers(vocabularies: [Beeper.self])
    #expect(!r.caps.contains("kd.beep@1"))
    r.action(Beeper.BeepV1.self, offers: { !$0.tone.isEmpty }) { it in
        ran.append("\(it.props.tone)/\(it.subject)")
        it.notice("beeped")
    }
    #expect(r.caps.contains("kd.beep@1"))

    let session = PageSession(client: OnePage(shown: page([beep("low", "low"), beep("none", ""), beep("bad", nil)])), path: "/p")
    try await session.load()
    let c = PageContext(session: session, renderers: r) { _, _ in }
    var clock = Date(timeIntervalSince1970: 0)
    c.now = { clock }
    // Bad props, and props with nothing to do, are not offered.
    #expect(c.blockActions("a").map(\.id) == ["low"])
    let a = try #require(c.blockActions("a").first)

    // Not just after it appeared (spec 6.1.4).
    c.perform(a, subject: "a")
    #expect(ran.isEmpty)
    clock += Settled.wait
    c.perform(a, subject: "a")
    #expect(ran == ["low/a"])
    #expect(c.note?.text == "beeped")
    c.perform(try #require(session.page?.actions?.first { $0.id == "none" }), subject: "a")
    #expect(ran.count == 1)
}

@Test func onlyAChangeOfTheKindOrPropsStartsTheWaitAgain() {
    var s = Settled()
    let t = Date(timeIntervalSince1970: 0)
    s.note(page([beep("b", "low")]), now: t)
    var same = beep("b", "low")
    same.label = "Beep now"
    s.note(page([same]), now: t + 1)
    #expect(s.ready("b", now: t + 1))
    s.note(page([beep("b", "high")]), now: t + 1)
    #expect(!s.ready("b", now: t + 1))
    #expect(s.ready("b", now: t + 1 + Settled.wait))
    #expect(!s.ready("gone", now: t + 9))
}
