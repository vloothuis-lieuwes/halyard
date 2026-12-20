import Foundation
import Testing
import os

@testable import Halyard

private typealias Stream = @Sendable (
    _ onOpen: @Sendable () async -> Void, _ onFrame: @Sendable (Frame) async throws -> Void
) async throws -> StreamEnd

private actor FakeClient: SessionClient {
    var pages: [Page]
    var fetches = 0
    var submits: [Submit] = []
    var positions: [String] = []
    var streams: [Stream] = []
    private var waiting: [CheckedContinuation<Outcome, any Error>] = []

    init(_ pages: [Page]) { self.pages = pages }

    func set(streams: [Stream]) { self.streams = streams }

    func page(_ path: String) async throws -> Page {
        fetches += 1
        return pages[min(fetches, pages.count) - 1]
    }

    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return try await withCheckedThrowingContinuation { waiting.append($0) }
    }

    /// Answers the n-th submit still waiting.
    func answer(_ n: Int, _ result: Result<Outcome, any Error>) { waiting.remove(at: n).resume(with: result) }

    func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd {
        positions.append(position)
        if !streams.isEmpty { return try await streams.removeFirst()(onOpen, onFrame) }
        await onOpen()
        try? await Task.sleep(for: .seconds(60))
        return .closed
    }
}

private struct SessionCases: Decodable, Sendable {
    struct Edit: Decodable { let read, stream, sent: String }
    struct Refusal: Decodable { let sent: [ID] }
    struct Lost: Decodable { let requests: Int }
    struct Short: Decodable { let closes: Int; let attempts: [Int] }
    let concurrentEdit: Edit
    let dependentRefusal: Refusal
    let lostResponse: Lost
    let shortStreams: Short
}

private func sessionCases() throws -> SessionCases {
    let data = try Data(contentsOf: repository.appending(path: "spec/session-cases.json"))
    return try JSONDecoder().decode(SessionCases.self, from: data)
}

@MainActor @Test func shortStreamsKeepBackingOff() async throws {
    let scenario = try sessionCases().shortStreams
    let client = FakeClient([board()])
    let close: Stream = { open, _ in await open(); return .closed }
    await client.set(streams: Array(repeating: close, count: scenario.closes))
    let attempts = OSAllocatedUnfairLock(initialState: [Int]())
    let session = PageSession(client: client, path: "/board", backoff: { n in
        attempts.withLock { $0.append(n) }
        return .zero
    })
    let watching = Task { await session.watch() }
    defer { watching.cancel() }
    try await until { await client.positions.count == scenario.closes + 1 }
    #expect(attempts.withLock { $0 } == scenario.attempts)
}

private struct Offline: Error {}

private func board(_ position: String = "p1") -> Page {
    var p = Page(path: "/board", title: "Board", position: position)
    var a = Block(id: "A", type: "halyard.entry@1", label: "Alpha",
        props: ["fields": .array([.object(["field": .string("priority"), "label": .string("P"), "value": .string("high")])])])
    a.class = "c"
    a.v = ["status": "s1"]
    p.blocks = [a, Block(id: "B", type: "halyard.entry@1", label: "Beta")]
    var todo = Markup(id: "todo", kind: "halyard.section@1")
    todo.start = "A"
    todo.end = "B"
    p.markup = [todo, Markup(id: "done", kind: "halyard.section@1")]
    var move = Action(id: "move", kind: "submit", label: "Move", scope: Scope(level: "gesture", gesture: "drop"))
    move.optimistic = "move"
    move.touches = ["status"]
    var prio = Action(id: "prio", kind: "submit", label: "Priority", scope: Scope(level: "field", field: "priority"))
    prio.optimistic = "set"
    prio.order = "any"
    p.actions = [move, prio]
    p.classes = ["c": BlockClass(edit: ["priority"], drop: ["*"])]
    return p
}

private func priority(_ p: Page?) -> String? {
    p?.blocks.first { $0.id == "A" }?.props?["fields"]?.arrayValue?.first?.objectValue?["value"]?.stringValue
}

@MainActor private func until(_ condition: () async -> Bool) async throws {
    for _ in 0..<500 {
        if await condition() { return }
        try await Task.sleep(for: .milliseconds(2))
    }
    Issue.record("condition not met")
}

@MainActor private func loaded(_ client: FakeClient) async throws -> PageSession {
    let s = PageSession(client: client, path: "/board", backoff: { _ in .zero })
    try await s.load()
    return s
}

@MainActor @Test func keepsSeveralSubmitsPending() async throws {
    let client = FakeClient([board()])
    let s = try await loaded(client)
    let actions = try #require(s.page?.actions)
    let first = Task { try await s.submit(actions[0], .init(subject: "A", target: "done")) }
    try await until { await client.submits.count == 1 }
    let second = Task { try await s.submit(actions[1], .init(subject: "A", field: "priority", values: ["value": .string("low")])) }
    try await until { await client.submits.count == 2 }
    #expect(s.pending.map(\.action) == ["move", "prio"])
    #expect(priority(s.page) == "low")
    #expect(s.page?.blocks.map(\.id) == ["B", "A"])
    #expect(await client.submits[0].preconditions == ["status": "s1"])

    await client.answer(1, .success(Outcome(outcome: "refused", refused: [Problem(code: "stale")])))
    _ = try await second.value
    #expect(priority(s.page) == "high")
    #expect(s.page?.blocks.map(\.id) == ["B", "A"])
    #expect(s.problems == [Problem(code: "stale")])

    var stored = Outcome(outcome: "stored", frame: Frame(position: "p2", page: try optimisticMove(board("p2"), "A", "done")))
    stored.focus = "A"
    await client.answer(0, .success(stored))
    _ = try await first.value
    #expect(s.pending.isEmpty)
    #expect(s.page?.position == "p2")
    #expect(s.takeFocus() == "A")
    #expect(s.focus == nil)
}

@MainActor @Test func rollsBackAFailedSubmit() async throws {
    let client = FakeClient([board()])
    let s = try await loaded(client)
    let move = try #require(s.page?.actions?.first)
    let task = Task { try await s.submit(move, .init(subject: "A", target: "done")) }
    try await until { await client.submits.count == 1 }
    await client.answer(0, .failure(Offline()))
    await #expect(throws: Offline.self) { try await task.value }
    #expect(s.page == board())
}

@MainActor @Test func refetchesOnReloadAndAppliesInOrder() async throws {
    let client = FakeClient([board(), board("p5")])
    let s = try await loaded(client)
    let reload = Task { try await s.apply(Frame(position: "p5", reload: true)) }
    let patch = Task {
        try await s.apply(Frame(position: "p6", base: "p5", patch: Patch(blocks: [Block(id: "B", type: "halyard.entry@1", label: "B6")])))
    }
    try await reload.value
    try await patch.value
    #expect(s.page?.position == "p6")
    #expect(await client.fetches == 2)
}

@MainActor @Test func reconnectsFromTheConfirmedPosition() async throws {
    let client = FakeClient([board()])
    await client.set(streams: [
        { open, frame in
            await open()
            try await frame(Frame(position: "p2", base: "p1", patch: Patch()))
            return .closed
        },
        { _, _ in throw Offline() },
    ])
    let s = PageSession(client: client, path: "/board", backoff: { _ in .zero })
    let watching = Task { await s.watch() }
    try await until { await client.positions.count == 3 && s.stream == .live }
    #expect(await client.positions == ["p1", "p2", "p2"])
    #expect(s.streamError == nil)
    watching.cancel()
    await watching.value
    #expect(s.stream == .idle)
}

@MainActor @Test func stopsOnGoneAndStatic() async throws {
    let gone = Problem(code: "forbidden")
    let client = FakeClient([board()])
    await client.set(streams: [{ _, frame in
        try await frame(Frame(position: "p2", gone: gone))
        return .closed
    }])
    let s = try await loaded(client)
    await s.watch()
    #expect(s.gone == gone)
    #expect(s.stream == .idle)
    let move = try #require(s.page?.actions?.first)
    await #expect(throws: SessionError.gone) { try await s.submit(move) }

    let refused = FakeClient([board()])
    await refused.set(streams: [{ _, _ in throw ProblemError(status: 404, problem: Problem(code: "not_found")) }])
    let r = try await loaded(refused)
    await r.watch()
    #expect(r.gone?.code == "not_found")

    let still = FakeClient([board()])
    await still.set(streams: [{ _, _ in .static }])
    let t = try await loaded(still)
    await t.watch()
    #expect(r.isStatic == false)
    #expect(t.gone == nil)
    #expect(await still.positions == ["p1"])
    #expect(t.isStatic)
}

private actor GoneOnReload: SessionClient {
    var fetches = 0
    func page(_ path: String) async throws -> Page {
        fetches += 1
        if fetches > 1 { throw ProblemError(status: 404, problem: Problem(code: "not_found")) }
        return board()
    }
    func submit(_ s: Submit) async throws -> Outcome {
        var out = Outcome(outcome: "stored")
        out.to = "/board"
        return out
    }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .closed }
}

@MainActor @Test func aSubmitThatDeletesItsPageReturnsItsOutcome() async throws {
    let s = PageSession(client: GoneOnReload(), path: "/board")
    try await s.load()
    var delete = Action(id: "delete", kind: "submit", label: "Delete", scope: Scope(level: "page"))
    delete.to = "/board"
    let out = try await s.submit(delete)
    #expect(out.to == "/board")
    #expect(s.gone?.code == "not_found")
}

private actor ReloadFails: SessionClient {
    var fetches = 0
    func page(_ path: String) async throws -> Page {
        fetches += 1
        if fetches > 1 { throw Offline() }
        return board()
    }
    func submit(_ s: Submit) async throws -> Outcome { Outcome(outcome: "stored") }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .closed }
}

@MainActor @Test func aStoredSubmitIsReportedWhenTheReloadFails() async throws {
    let s = PageSession(client: ReloadFails(), path: "/board")
    try await s.load()
    let add = Action(id: "add", kind: "submit", label: "Add", scope: Scope(level: "page"))
    #expect(try await s.submit(add).outcome == "stored")
    #expect(s.streamError is Offline)
}

private actor Slow: SessionClient {
    var fetches = 0
    func page(_ path: String) async throws -> Page {
        fetches += 1
        return board()
    }
    func submit(_ s: Submit) async throws -> Outcome {
        try await Task.sleep(for: .seconds(30))
        return Outcome(outcome: "stored")
    }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .closed }
}

@MainActor @Test func aSubmitWithoutOutcomeTimesOutAndRefetches() async throws {
    let client = Slow()
    let s = PageSession(client: client, path: "/board", submitTimeout: .milliseconds(50))
    try await s.load()
    let add = Action(id: "add", kind: "submit", label: "Add", scope: Scope(level: "page"))
    await #expect(throws: SessionError.timedOut) { try await s.submit(add) }
    #expect(s.pending.isEmpty)
    try await until { await client.fetches == 2 }
}

@MainActor @Test func sendsABulkSubmitWithoutOptimism() async throws {
    let scenario = try sessionCases().concurrentEdit
    var page = board()
    page.blocks[0].v = ["status": scenario.read]
    var close = Action(id: "close", kind: "submit", label: "Close", scope: Scope(level: "block"))
    close.many = true
    close.optimistic = "set"
    close.touches = ["status"]
    page.actions?.append(close)
    let client = FakeClient([page])
    let s = try await loaded(client)
    let read = s.read()
    page.position = "p2"
    page.blocks[0].v = ["status": scenario.stream]
    try await s.apply(Frame(position: "p2", base: "p1", patch: Patch(blocks: [page.blocks[0]])))
    let task = Task {
        try await s.submit(close, .init(subject: "A", values: ["status": .string("done")], subjects: ["A", "B"],
            stack: [Screen(path: "/home"), Screen(path: "/board")], read: read))
    }
    try await until { await client.submits.count == 1 }
    let sent = await client.submits[0]
    #expect(sent.subjects == ["A", "B"])
    #expect(sent.subjectPreconditions?["A"]?["status"] == scenario.sent)
    #expect(sent.subject == nil)
    #expect(sent.preconditions == nil)
    #expect(screens(sent) == [Screen(path: "/home"), Screen(path: "/board")])
    #expect(s.page == page)  // No optimistic change for a bulk submit.
    await client.answer(0, .success(Outcome(outcome: "stored", frame: Frame(position: "p2", reload: false))))
    _ = try await task.value
}

@MainActor @Test func refusesABadBulkSubmit() async throws {
    let client = FakeClient([board()])
    let s = try await loaded(client)
    let prio = try #require(s.page?.actions?[1])
    await #expect(throws: SessionError.badSubjects) { try await s.submit(prio, .init(subjects: ["A"])) }
    var bulk = Action(id: "x", kind: "submit", label: "X", scope: Scope(level: "block"))
    bulk.many = true
    await #expect(throws: SessionError.badSubjects) { try await s.submit(bulk, .init(subjects: ["A", "A"])) }
    await #expect(throws: SessionError.badSubjects) {
        try await s.submit(bulk, .init(subjects: (0...maxSubjects).map { ID("b\($0)") }))
    }
}

@MainActor @Test func queuedSubmitsGoOneAtATimeAndARefusalDropsTheRest() async throws {
    var page = board()
    var note = Action(id: "note", kind: "submit", label: "Note", scope: Scope(level: "block"))
    note.touches = ["status"]
    page.actions?.append(note)
    page.classes?["c"]?.actions = ["note"]
    let client = FakeClient([page])
    let s = PageSession(client: client, path: "/board", backoff: { _ in .zero })
    try await s.load()
    let first = Task { try await s.submit(note, .init(subject: "A")) }
    try await until { await client.submits.count == 1 }
    let second = Task { try await s.submit(note, .init(subject: "A")) }
    let other = Task { try await s.submit(note, .init(subject: "B")) }
    try await until { s.pending.count == 3 }
    #expect(await client.submits.count == 1)  // The others wait for the first answer.
    await client.answer(0, .success(Outcome(outcome: "refused", refused: [Problem(code: "stale")])))
    _ = try await first.value
    await #expect(throws: SubmitDropped.self) { try await second.value }
    try await until { await client.submits.count == 2 }
    let expected = try sessionCases().dependentRefusal.sent
    #expect(await client.submits.compactMap { $0.subject } == expected)
    await client.answer(0, .success(Outcome(outcome: "stored", frame: Frame(position: "p1", reload: false))))
    _ = try await other.value
}

@MainActor @Test func aTimeoutDropsTheQueueAndIsNotResent() async throws {
    let client = FakeClient([board(), board()])
    let queue = SubmitQueue(client: client, timeout: nil)
    let s = PageSession(client: client, path: "/board", backoff: { _ in .zero }, queue: queue)
    try await s.load()
    let move = try #require(s.page?.actions?.first)
    let a = Task { try await s.submit(move, .init(subject: "A", target: "done")) }
    try await until { await client.submits.count == 1 }
    let b = Task { try await s.submit(move, .init(subject: "B", target: "done")) }
    // Inject the timeout only after the dependent work is queued.
    try await until { s.pending.count == 2 }
    await client.answer(0, .failure(SessionError.timedOut))
    await #expect(throws: SessionError.timedOut) { try await a.value }
    await #expect(throws: SubmitDropped.self) { try await b.value }
    let expected = try sessionCases().lostResponse.requests
    #expect(await client.submits.count == expected)
}

/// A task page whose form saves each field on its own (spec 6.5.4).
func autosavePage(_ position: String = "p1", status: String = "s1") -> Page {
    var p = Page(path: "/task", title: "Task", position: position)
    p.blocks = [
        Block(id: "in:title", type: "halyard.input@1", label: "Title", props: ["name": .string("title"), "value": .string("Fix")]),
        Block(id: "in:status", type: "halyard.input@1", label: "Status",
            props: ["name": .string("status"), "input": .string("choice"), "value": .string("open"),
                "choices": .array([.object(["value": .string("open"), "label": .string("Open")]),
                    .object(["value": .string("done"), "label": .string("Done")])])]),
    ]
    var form = Markup(id: "f", kind: "halyard.form@1", label: "Details")
    form.start = "in:title"
    form.end = "in:status"
    form.v = ["title": "t1", "status": status]
    p.markup = [form]
    var save = Action(id: "save", kind: "submit", label: "Save", scope: Scope(level: "markup", target: .string("f")))
    save.commit = "change"
    save.form = "f"
    save.touches = ["title", "status"]
    p.actions = [save]
    return p
}

@MainActor private func loadedTask(_ client: FakeClient) async throws -> PageSession {
    let s = PageSession(client: client, path: "/task", backoff: { _ in .zero })
    try await s.load()
    return s
}

@MainActor @Test func aChangeSendsTheTokenOfItsInputFromWhereTheDraftStarted() async throws {
    let client = FakeClient([autosavePage()])
    let s = try await loadedTask(client)
    let save = try #require(s.page?.actions?.first)
    let read = s.read()
    #expect(read?.page.position == "p1")
    // A stream frame during the draft shows another token for status.
    try await s.apply(Frame(position: "p2", base: "p1", patch: Patch(markup: autosavePage("p2", status: "s2").markup)))
    let task = Task { try await s.submit(save, .init(subject: "f", values: ["status": .string("done")], read: read)) }
    try await until { await client.submits.count == 1 }
    #expect(await client.submits[0].preconditions == ["status": "s1"])
    #expect(await client.submits[0].values == ["status": .string("done")])
    await client.answer(0, .success(Outcome(outcome: "stored", frame: Frame(position: "p3", page: autosavePage("p3")))))
    _ = try await task.value
}

@MainActor @Test func aRefusedChangeDropsOnlyLaterChangesOfTheSameInput() async throws {
    let client = FakeClient([autosavePage()])
    let s = try await loadedTask(client)
    let save = try #require(s.page?.actions?.first)
    let first = Task { try await s.submit(save, .init(subject: "f", values: ["status": .string("done")])) }
    try await until { await client.submits.count == 1 }
    let title = Task { try await s.submit(save, .init(subject: "f", values: ["title": .string("Fix it")])) }
    let again = Task { try await s.submit(save, .init(subject: "f", values: ["status": .string("open")])) }
    try await until { s.pending.count == 3 }
    await client.answer(0, .success(Outcome(outcome: "refused", refused: [Problem(code: "invalid")])))
    _ = try await first.value
    await #expect(throws: SubmitDropped.self) { try await again.value }
    try await until { await client.submits.count == 2 }
    #expect(await client.submits[1].values == ["title": .string("Fix it")])
    #expect(await client.submits[1].preconditions == ["title": "t1"])
    await client.answer(0, .success(Outcome(outcome: "stored", frame: Frame(position: "p2", page: autosavePage("p2")))))
    _ = try await title.value
}

@MainActor @Test func aFailedStreamMarksTheConnectionLostUntilItOpens() async throws {
    let client = FakeClient([board()])
    await client.set(streams: [{ _, _ in throw Offline() }])
    let s = PageSession(client: client, path: "/board", backoff: { _ in .seconds(3600) })
    let watch = Task { await s.watch() }
    try await until { s.connectionLost && s.stream == .reconnecting }
    #expect(s.retry())
    // The reconnect opens the stream without waiting an hour.
    try await until { s.stream == .live }
    #expect(!s.connectionLost)
    #expect(!s.retry())
    watch.cancel()
    await watch.value
}

@MainActor @Test func aNormalEndIsNotALostConnection() async throws {
    let client = FakeClient([board()])
    await client.set(streams: [{ open, _ in await open(); return .closed }])
    let s = PageSession(client: client, path: "/board", backoff: { _ in .seconds(3600) })
    let watch = Task { await s.watch() }
    try await until { s.stream == .reconnecting }
    #expect(!s.connectionLost)
    #expect(s.retry())
    try await until { s.stream == .live }
    watch.cancel()
    await watch.value
    #expect(!s.connectionLost)
}

@MainActor @Test func aSubmitErrorIsNotALostConnection() async throws {
    let s = PageSession(client: ReloadFails(), path: "/board")
    try await s.load()
    let add = Action(id: "add", kind: "submit", label: "Add", scope: Scope(level: "page"))
    _ = try await s.submit(add)
    #expect(s.streamError is Offline)
    #expect(!s.connectionLost)
}

private struct SessionJourneys: Decodable {
    struct Checkpoint: Decodable {
        let event, position, confirmed, shown: String
        let frame: Frame?
        let pending: Int
        let problems: [String]
    }
    let page: Page
    let value: String
    let stream: Frame
    let answer: Outcome
    let journeys: [[Checkpoint]]
}

@MainActor @Test func sharedSessionJourneys() async throws {
    let path = ProcessInfo.processInfo.environment["HALYARD_HISTORIES"]
    let data = try Data(contentsOf: path.map { URL(fileURLWithPath: $0) } ?? repository.appending(path: "spec/session-journeys.json"))
    let fixture = try JSONDecoder().decode(SessionJourneys.self, from: data)
    #expect(!fixture.journeys.isEmpty)
    for journey in fixture.journeys {
        let client = FakeClient([fixture.page])
        let session = try await loaded(client)
        let action = try #require(session.page?.actions?.first)
        let submitted = Task {
            try await session.submit(action, .init(subject: "A", field: "priority", values: ["value": .string(fixture.value)]))
        }
        try await until { await client.submits.count == 1 }
        for step in journey {
            switch step.event {
            case "submit": #expect(await client.submits.first?.preconditions == ["priority": "v1"])
            case "stream": try await session.apply(step.frame ?? fixture.stream)
            case "answer":
                await client.answer(0, .success(fixture.answer))
                _ = try await submitted.value
            default: Issue.record("Unknown session event")
            }
            #expect(session.confirmed?.position == step.position)
            #expect(priority(session.confirmed) == step.confirmed)
            #expect(priority(session.page) == step.shown)
            #expect(session.pending.count == step.pending)
            #expect(session.problems.map(\.code) == step.problems)
        }
        #expect(await client.submits.count == 1)
    }
}
