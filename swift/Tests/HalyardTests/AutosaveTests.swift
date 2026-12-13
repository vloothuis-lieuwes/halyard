import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

private let strings = UIStrings.en

private func resolver(_ p: Page = autosavePage()) throws -> Resolver { try Resolver(p) }

@Test func aKeepSendsOnlyAfterAnEdit() throws {
    var a = Autosave()
    let r = try resolver()
    var kept = a.keep("in:title", form: "f", draft: .string("Fix it"), resolver: r, strings: strings)
    #expect(kept == .nothing)
    a.edit("in:title", read: nil)
    kept = a.keep("in:title", form: "f", draft: .string("Fix it"), resolver: r, strings: strings)
    #expect(kept == .send(values: ["title": .string("Fix it")]))
    // Enter then leaving: the second keep finds no edit.
    kept = a.keep("in:title", form: "f", draft: .string("Fix it"), resolver: r, strings: strings)
    #expect(kept == .nothing)
}

@Test func aKeepOfThePageValueClearsTheDraft() throws {
    var a = Autosave()
    a.edit("in:title", read: nil)
    let kept = a.keep("in:title", form: "f", draft: .string("Fix"), resolver: try resolver(), strings: strings)
    #expect(kept == .clearDraft)
}

@Test func aRevertDiffersFromThePendingChange() throws {
    var a = Autosave()
    let r = try resolver()
    a.edit("in:status", read: nil)
    var kept = a.keep("in:status", form: "f", draft: .string("done"), resolver: r, strings: strings)
    #expect(kept == .send(values: ["status": .string("done")]))
    a.sending("in:status", .string("done"))
    a.edit("in:status", read: nil)
    kept = a.keep("in:status", form: "f", draft: .string("open"), resolver: r, strings: strings)
    #expect(kept == .send(values: ["status": .string("open")]))
    a.sending("in:status", .string("open"))
    a.edit("in:status", read: nil)
    // Equal to the last pending change: nothing to send, and the draft stays.
    kept = a.keep("in:status", form: "f", draft: .string("open"), resolver: r, strings: strings)
    #expect(kept == .nothing)
}

@Test func aRequiredInputWithNoValueShowsAProblemAndKeepsTheDraft() throws {
    var p = autosavePage()
    p.blocks[0].props?["required"] = .bool(true)
    var a = Autosave()
    a.edit("in:title", read: nil)
    let kept = a.keep("in:title", form: "f", draft: .string(""), resolver: try resolver(p), strings: strings)
    #expect(kept == .nothing)
    #expect(a["in:title"].status == .error)
    #expect(a["in:title"].problem == strings(.fillThisIn))
    #expect(a.unsaved("in:title"))
}

@Test func theReadPointIsTakenWhenTheDraftStarts() throws {
    var a = Autosave()
    let first = ReadPoint(page: autosavePage("p1"), seq: 1)
    a.edit("in:title", read: first)
    a.edit("in:title", read: ReadPoint(page: autosavePage("p2"), seq: 2))
    #expect(a["in:title"].read?.page.position == "p1")
}

@Test func escapeDropsADraftThatIsNotKept() throws {
    var a = Autosave()
    var dropped = a.drop("in:title", hasDraft: true)
    #expect(!dropped)
    a.edit("in:title", read: nil)
    dropped = a.drop("in:title", hasDraft: true)
    #expect(dropped)
    dropped = a.drop("in:title", hasDraft: false)
    #expect(!dropped)
    #expect(a["in:title"].read == nil)
}

@Test func storedClearsTheDraftOnlyWhenItStillEqualsTheValueSent() throws {
    var a = Autosave()
    a.edit("in:title", read: nil)
    _ = a.keep("in:title", form: "f", draft: .string("A"), resolver: try resolver(), strings: strings)
    a.sending("in:title", .string("A"))
    let stored = Outcome(outcome: "stored")
    var e = a.finish("in:title", name: "title", value: .string("A"), outcome: stored, failure: "", draft: .string("A"))
    #expect(e.clearDraft)
    #expect(a["in:title"].status == nil)

    a.edit("in:title", read: nil)
    a.sending("in:title", .string("B"))
    a.edit("in:title", read: nil)
    e = a.finish("in:title", name: "title", value: .string("B"), outcome: stored, failure: "", draft: .string("BC"))
    #expect(!e.clearDraft)
}

@Test func onlyAChangeThatWaitsLongIsSlow() throws {
    var a = Autosave()
    let started = a.sending("in:title", .string("A"))
    let first = try #require(started)
    #expect(!a["in:title"].slow)
    // A later change does not start the wait again.
    let second = a.sending("in:title", .string("B"))
    #expect(second == nil)
    a.slow("in:title", waiting: first)
    #expect(a["in:title"].slow)
    let stored = Outcome(outcome: "stored")
    _ = a.finish("in:title", name: "title", value: .string("A"), outcome: stored, failure: "", draft: nil)
    #expect(a["in:title"].slow)
    _ = a.finish("in:title", name: "title", value: .string("B"), outcome: stored, failure: "", draft: nil)
    #expect(!a["in:title"].slow && a["in:title"].status == nil)
    // The timer of an answered change leaves a newer one alone.
    _ = a.sending("in:title", .string("C"))
    a.slow("in:title", waiting: first)
    #expect(!a["in:title"].slow)
}

@MainActor @Test func anInputThatBecomesReadonlyLosesItsDraftAndProblem() async throws {
    var locked = autosavePage("p2")
    let i = try #require(locked.blocks.firstIndex { $0.id == "in:title" })
    locked.blocks[i].props?["readonly"] = .bool(true)
    let client = Answers(autosavePage(), [Outcome(outcome: "refused", refused: [Problem(code: "invalid", detail: "No.")])])
    let (c, _, dirty) = try await taskContext(client)
    c.setTyped("in:title", .string("x"))
    c.keep("in:title")
    try await until { c.auto["in:title"].status == .error }
    #expect(dirty())
    await client.serve(locked)
    try await c.session.load()
    c.dropReadonlyDrafts()
    #expect(c.typed["in:title"] == nil && c.auto["in:title"].status == nil)
    #expect(!dirty())
}

@Test func storedIgnoresNavigationAndNeedsInputOpensATask() {
    var a = Autosave()
    a.sending("in:title", .string("A"))
    var stored = Outcome(outcome: "stored")
    stored.to = "/elsewhere"
    var e = a.finish("in:title", name: "title", value: .string("A"), outcome: stored, failure: "", draft: .string("A"))
    #expect(e.openTask == nil)
    a.sending("in:title", .string("B"))
    var ask = Outcome(outcome: "refused", refused: [Problem(code: "needs_input")])
    ask.to = "/why"
    e = a.finish("in:title", name: "title", value: .string("B"), outcome: ask, failure: "", draft: .string("B"))
    #expect(e.openTask == "/why")
    #expect(a["in:title"].status != .error)
}

@Test func aRefusalShowsTheProblemAtTheInputAndKeepsTheDraft() {
    var a = Autosave()
    a.sending("in:title", .string("A"))
    var p = Problem(code: "invalid", detail: "Too short.")
    p.path = "/fields/title"
    let e = a.finish("in:title", name: "title", value: .string("A"),
        outcome: Outcome(outcome: "refused", refused: [Problem(code: "invalid", detail: "Other."), p]), failure: "", draft: .string("A"))
    #expect(!e.clearDraft && !e.reload)
    #expect(a["in:title"].status == .error)
    #expect(a["in:title"].problem == "Too short.")
    #expect(a.unsaved("in:title"))
}

@Test func staleDropsTheDraftAndReloads() {
    var a = Autosave()
    a.sending("in:title", .string("A"))
    var p = Problem(code: "stale", detail: "Changed by someone else.")
    p.path = "/fields/title"
    let e = a.finish("in:title", name: "title", value: .string("A"),
        outcome: Outcome(outcome: "refused", refused: [p]), failure: "", draft: .string("A"))
    #expect(e.clearDraft && e.reload)
    #expect(a["in:title"].problem == "Changed by someone else.")
}

@Test func aDroppedChangeShowsAsNotSaved() {
    var a = Autosave()
    a.sending("in:title", .string("A"))
    let e = a.finish("in:title", name: "title", value: .string("A"), outcome: nil, failure: "Not sent.", draft: .string("A"))
    #expect(!e.clearDraft)
    #expect(a["in:title"].status == .error && a["in:title"].problem == "Not sent.")
    #expect(a["in:title"].pending.isEmpty)
}

@Test func problemPathsNameInputs() {
    #expect(inputName(of: "/values/a~1b") == "a/b")
    #expect(inputName(of: "/fields/x~0y") == "x~y")
    #expect(inputName(of: "/fields/a/b") == nil)
    #expect(inputName(of: "/other/a") == nil)
    #expect(inputName(of: nil) == nil)
}

/// A client that answers each submit with the next outcome and records them.
private actor Answers: SessionClient {
    var page: Page
    var outcomes: [Outcome]
    private(set) var submits: [Submit] = []
    private(set) var fetches = 0

    init(_ page: Page, _ outcomes: [Outcome]) {
        self.page = page
        self.outcomes = outcomes
    }

    func serve(_ p: Page) { page = p }

    func page(_ path: String) async throws -> Page {
        fetches += 1
        return page
    }

    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return outcomes.isEmpty ? Outcome(outcome: "stored") : outcomes.removeFirst()
    }

    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

@MainActor private func taskContext(_ client: Answers) async throws -> (PageContext, () -> [String], () -> Bool) {
    var opened: [String] = []
    var dirty = false
    let session = PageSession(client: client, path: "/task")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers(), hooks: ScreenHooks(
        navigate: { n, _ in if let to = n.to { opened.append(to) } }, dirty: { dirty = $0 }))
    return (c, { opened }, { dirty })
}

@MainActor private func until(_ condition: () async -> Bool) async throws {
    for _ in 0..<500 {
        if await condition() { return }
        try await Task.sleep(for: .milliseconds(2))
    }
    Issue.record("condition not met")
}

@MainActor @Test func theAutosaveActionHasNoButtonAndAKeepSendsOneInput() async throws {
    var stored = Outcome(outcome: "stored", frame: Frame(position: "p2", page: autosavePage("p2")))
    stored.to = "/elsewhere"
    let client = Answers(autosavePage(), [stored])
    let (c, opened, dirty) = try await taskContext(client)
    #expect(c.autosaveAction("f")?.id == "save")
    c.setTyped("in:title", .string("Fix it"))
    #expect(dirty())
    c.keep("in:title")
    try await until { await client.submits.count == 1 && c.typed["in:title"] == nil }
    let sent = await client.submits
    #expect(sent.count == 1)
    #expect(sent.first?.values == ["title": .string("Fix it")])
    #expect(sent.first?.preconditions == ["title": "t1"])
    #expect(c.typed["in:title"] == nil)
    #expect(opened().isEmpty)
    #expect(!dirty())
    // Leaving again without an edit sends nothing.
    c.keep("in:title")
    try await Task.sleep(for: .milliseconds(20))
    #expect(await client.submits.count == 1)
}

@MainActor @Test func escapeDropsTheDraftAndSendsNothing() async throws {
    let client = Answers(autosavePage(), [])
    let (c, _, dirty) = try await taskContext(client)
    c.setTyped("in:title", .string("Oops"))
    #expect(c.dropDraft("in:title"))
    #expect(c.typed["in:title"] == nil)
    #expect(!dirty())
    #expect(!c.dropDraft("in:title"))
    c.keep("in:title")
    try await Task.sleep(for: .milliseconds(20))
    #expect(await client.submits.isEmpty)
}

@MainActor @Test func aStaleChangeDropsTheDraftAndFetchesThePage() async throws {
    var p = Problem(code: "stale", detail: "Changed by someone else.")
    p.path = "/fields/status"
    let client = Answers(autosavePage(), [Outcome(outcome: "refused", refused: [p])])
    let (c, _, _) = try await taskContext(client)
    c.setTyped("in:status", .string("done"))
    c.keep("in:status")
    try await until { c.auto["in:status"].status == .error }
    #expect(c.typed["in:status"] == nil)
    #expect(c.auto["in:status"].problem == "Changed by someone else.")
    try await until { await client.fetches == 2 }
}

@MainActor @Test func aFormWithoutAutosaveKeepsItsButtons() async throws {
    var page = autosavePage()
    page.actions?[0].commit = nil
    let client = Answers(page, [])
    let (c, _, dirty) = try await taskContext(client)
    #expect(c.autosaveAction("f") == nil)
    #expect(c.formActions("f").map(\.id) == ["save"])
    c.setTyped("in:title", .string("x"))
    c.keep("in:title")
    try await Task.sleep(for: .milliseconds(20))
    #expect(await client.submits.isEmpty)
    #expect(dirty())
}
