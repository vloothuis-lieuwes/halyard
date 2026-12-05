import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

/// Answers every request when the test says so, and ignores cancellation.
private actor Gate: SessionClient, PrefetchClient {
    var waiting: [CheckedContinuation<Page, any Error>] = []
    var asked = 0

    private func ask() async throws -> Page {
        asked += 1
        return try await withCheckedThrowingContinuation { waiting.append($0) }
    }

    func answer(_ result: Result<Page, any Error>) async {
        while waiting.isEmpty { await Task.yield() }
        waiting.removeFirst().resume(with: result)
        for _ in 0..<100 { await Task.yield() }
    }

    func page(_ path: String) async throws -> Page { try await ask() }
    var levels: [PrefetchLevel] = []
    func prefetch(_ path: String, level: PrefetchLevel) async throws -> Page {
        levels.append(level)
        return try await ask()
    }
    nonisolated func accessChanged() async -> Bool { false }
    nonisolated func onAccessChange(_ fn: @escaping @Sendable () -> Void) -> @Sendable () -> Void { {} }

    private var submitting: CheckedContinuation<Outcome, Never>?
    func submit(_ s: Submit) async throws -> Outcome { await withCheckedContinuation { submitting = $0 } }
    func answerSubmit() async {
        while submitting == nil { await Task.yield() }
        submitting?.resume(returning: Outcome(outcome: "stored"))
        submitting = nil
        for _ in 0..<100 { await Task.yield() }
    }
    func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd { .static }
}

private func held() throws -> Page {
    try JSONDecoder().decode(Page.self,
        from: Data(#"{"halyard":"2.1","path":"/a","title":"A","position":"p1","blocks":[]}"#.utf8))
}

@MainActor
private final class Time { var now = ContinuousClock.now }

@Suite(.timeLimit(.minutes(1))) @MainActor
struct PrefetchTests {
    @Test func holdsDropsAndBacksOff() async throws {
        let gate = Gate()
        let queue = SubmitQueue(client: gate)
        let time = Time()
        let p = Prefetcher(queue: queue, client: gate, now: { time.now })
        func fetch(_ result: Result<Page, any Error>) async {
            p.prefetch("/a")
            await gate.answer(result)
        }
        let page = try held()
        await fetch(.success(page))
        #expect(await p.claim("/a") == page)
        #expect(await p.claim("/a") == nil)
        await fetch(.success(page))
        time.now += Prefetcher.holdFor
        #expect(await p.claim("/a") == nil)
        await fetch(.success(page))
        queue.invalidate()
        #expect(await p.claim("/a") == nil)
        // A late answer after a drop is discarded.
        p.prefetch("/a")
        p.drop()
        await gate.answer(.success(page))
        #expect(await p.claim("/a") == nil)
        await fetch(.failure(ProblemError(status: 429, problem: Problem(code: "unavailable"), retryAfter: .seconds(60))))
        let before = await gate.asked
        time.now += .seconds(59)
        p.prefetch("/a")
        p.prefetch("//evil")
        for _ in 0..<100 { await Task.yield() }
        #expect(await gate.asked == before)
        time.now += .seconds(1)
        await fetch(.success(page))
        #expect(await p.claim("/a") == page)
    }

    /// Lets requests and claims run up to their next wait.
    private func settle() async { for _ in 0..<100 { await Task.yield() } }

    @Test func tapReusesARequestInFlight() async throws {
        let gate = Gate()
        let queue = SubmitQueue(client: gate)
        let p = Prefetcher(queue: queue, client: gate)
        let page = try held()
        #expect(p.prefetch("/a"))
        let tap = Task { await p.claim("/a") }
        await settle()
        p.cancel("/a")  // Leaving after the tap does not cancel it.
        await gate.answer(.success(page))
        #expect(await tap.value == page)
        #expect(await gate.asked == 1)
        #expect(p.counts[.intent] == .init(prefetched: 1, opened: 1))
        // A failure or a drop sends the screen to its normal fetch at once.
        for drop in [false, true] {
            p.prefetch("/a")
            let tap = Task { await p.claim("/a") }
            await settle()
            if drop { queue.invalidate() }
            await gate.answer(.failure(URLError(.timedOut)))
            #expect(await tap.value == nil)
        }
    }

    @Test func visibleRequests() async throws {
        let gate = Gate()
        let time = Time()
        let p = Prefetcher(queue: SubmitQueue(client: gate), client: gate, now: { time.now })
        let page = try held()
        // One visible at a time; leaving does not cancel it.
        #expect(p.prefetch("/a", level: .visible))
        #expect(!p.prefetch("/b", level: .visible))
        p.cancel("/a")
        await gate.answer(.success(page))
        #expect(await p.claim("/a") == page)
        // Intent is not blocked by a visible request, and takes one over.
        #expect(p.prefetch("/a", level: .visible))
        #expect(p.prefetch("/b"))
        #expect(!p.prefetch("/a"))
        p.cancel("/a")
        #expect(await p.claim("/a") == nil)
        p.drop()
        await gate.answer(.success(page))
        await gate.answer(.success(page))
        // Intent goes first.
        #expect(p.prefetch("/b"))
        #expect(!p.prefetch("/a", level: .visible))
        await gate.answer(.success(page))
        // A 429 to a visible request pauses only visible prefetch.
        #expect(p.prefetch("/c", level: .visible))
        await gate.answer(.failure(ProblemError(status: 429, problem: Problem(code: "unavailable"))))
        #expect(!p.prefetch("/c", level: .visible))
        #expect(p.prefetch("/c"))
        await gate.answer(.success(page))
        time.now += .seconds(30)
        #expect(p.prefetch("/d", level: .visible))
        await gate.answer(.success(page))
        #expect(await gate.levels.last == .visible)
    }

    @Test func heldPageTakesNoSubmitAndFails() async throws {
        let page = try held()
        func open(_ gate: Gate) -> PageSession {
            let s = PageSession(client: gate, path: "/a")
            #expect(s.hold(page))
            return s
        }
        func load(_ s: PageSession, _ gate: Gate, _ result: Result<Page, any Error>) async {
            let task = Task { _ = try? await s.load() }
            await gate.answer(result)
            await task.value
        }
        let gate = Gate()
        let s = open(gate)
        #expect(s.page == page && s.confirmed == nil)
        await #expect(throws: SessionError.noPage) {
            try await s.submit(Action(id: "x", kind: "submit", label: "X", scope: Scope(level: "page")))
        }
        await load(s, gate, .failure(URLError(.notConnectedToInternet)))
        #expect(s.stale && s.page == page)
        await load(s, gate, .success(page))
        #expect(!s.stale && s.held == nil && s.confirmed == page)
        for status in [401, 403, 404, 410] {
            let s = open(gate)
            await load(s, gate, .failure(ProblemError(status: status, problem: Problem(code: "forbidden"))))
            #expect(s.held == nil && s.page == nil)
            #expect((s.gone != nil) == (status != 401))
        }
    }

    @Test func newCredentialsDropAHeldPage() async throws {
        final class Token: @unchecked Sendable { var value = "a" }
        let token = Token()
        let client = try HalyardClient(base: URL(string: "https://example.test")!, token: { token.value })
        #expect(await client.accessChanged() == false)
        let s = PageSession(client: client, path: "/a")
        #expect(s.hold(try held()))
        token.value = "b"
        #expect(await client.accessChanged())
        await settle()
        #expect(s.held == nil && s.page == nil)
    }

    /// Waits for work that crosses to the network and back.
    private func until(_ done: () -> Bool) async throws {
        while !done() { try await Task.sleep(for: .milliseconds(5)) }
    }

    @Test func aNewTokenOrA401DropsThroughHalyardClient() async throws {
        final class Token: @unchecked Sendable { var value = "a" }
        let token = Token()
        let body = #"{"halyard":"2.1","path":"/a","title":"A","position":"p1","blocks":[]}"#
        let server = try await StubServer { request in
            request.contains("denied")
                ? response("401 Unauthorized", #"{"code":"unauthorized"}"#) : response("200 OK", body)
        }
        let client = try HalyardClient(base: server.url, token: { token.value })
        let p = Prefetcher(queue: SubmitQueue(client: client), client: client)
        func fill(_ n: Int) async throws {
            #expect(p.prefetch("/a"))
            try await until { p.counts[.intent]?.prefetched == n }
        }
        // A new token on another request. The claim itself then sees no change.
        try await fill(1)
        token.value = "b"
        _ = try await client.page("/other")
        await settle()
        #expect(await p.claim("/a") == nil)
        // A new token that no request has sent yet.
        try await fill(2)
        token.value = "c"
        #expect(await p.claim("/a") == nil)
        try await fill(3)
        await #expect(throws: ProblemError.self) { try await client.page("/denied") }
        await settle()
        #expect(await p.claim("/a") == nil)
        try await fill(4)
        #expect(await p.claim("/a") != nil)
    }

    @Test func aSubmitDropsWhenSentAndAtItsOutcome() async throws {
        let gate = Gate()
        let queue = SubmitQueue(client: gate)
        let p = Prefetcher(queue: queue, client: gate)
        let page = try held()
        func fill() async {
            #expect(p.prefetch("/a"))
            await gate.answer(.success(page))
        }
        await fill()
        let entry = try queue.add(Submit(path: "/a", position: "p1", action: "x"), touches: [], queued: true,
            key: "/a", readSeq: 0)
        await settle()
        #expect(await p.claim("/a") == nil)
        // Fetched while the submit is in flight: gone at the outcome.
        await fill()
        await gate.answerSubmit()
        _ = await queue.result(entry)
        #expect(await p.claim("/a") == nil)
    }

    @Test func reloadAndGoneFramesDrop() async throws {
        let page = try held()
        for frame in [Frame(position: "p1", reload: true),
            Frame(position: "p1", gone: Problem(code: "not_found"))]
        {
            let gate = Gate()
            let queue = SubmitQueue(client: gate)
            let p = Prefetcher(queue: queue, client: gate)
            let session = PageSession(client: gate, path: "/a", queue: queue)
            let load = Task { _ = try await session.load() }
            await gate.answer(.success(page))
            try await load.value
            #expect(p.prefetch("/b"))
            await gate.answer(.success(page))
            let apply = Task { try await session.apply(frame) }
            if frame.reload == true { await gate.answer(.success(page)) }
            try await apply.value
            #expect(await p.claim("/b") == nil)
        }
    }

    @Test func aHeldPageTimesOut() async throws {
        let s = PageSession(client: Slow(), path: "/a", holdTimeout: .milliseconds(20))
        #expect(s.hold(try held()))
        await #expect(throws: SessionError.timedOut) { try await s.load() }
        #expect(s.stale && s.held != nil)
    }

    @Test func aClientThatCannotReportAccessHoldsNothing() throws {
        struct Plain: SessionClient {
            func page(_ path: String) async throws -> Page { throw URLError(.cancelled) }
            func submit(_ s: Submit) async throws -> Outcome { throw URLError(.cancelled) }
            func stream(
                path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
                onFrame: @escaping @Sendable (Frame) async throws -> Void
            ) async throws -> StreamEnd { .static }
        }
        #expect(!PageSession(client: Plain(), path: "/a").hold(try held()))
    }

    @Test func aHeldPageOffersNoActions() throws {
        var page = try held()
        page.blocks = [Block(id: "A", type: "entry@1", label: "A")]
        page.markup = [Markup(id: "m", kind: "section", label: "M")]
        var open = Action(id: "open", kind: "open", label: "Open", scope: Scope(level: "block"), to: "/i/{id}")
        open.prefetch = .visible
        page.actions = [open,
            Action(id: "new", kind: "submit", label: "New", scope: Scope(level: "page")),
            Action(id: "add", kind: "submit", label: "Add", scope: Scope(level: "markup"))]
        let session = PageSession(client: Gate(), path: "/a")
        var opened = 0
        let context = PageContext(session: session, renderers: Renderers()) { _, _ in opened += 1 }
        #expect(session.hold(page))
        #expect(context.pageActions.isEmpty && context.blockActions("A").isEmpty)
        #expect(context.markupActions("m").isEmpty && context.fieldActions("A", "f").isEmpty)
        #expect(context.bulkActions.isEmpty && context.bulkEntries.isEmpty)
        #expect(context.prefetchPath(open, subject: "A") == nil && context.visiblePath("A") == nil)
        context.perform(open, subject: "A")
        context.open("/i/A")
        #expect(opened == 0)
    }

    @Test func aScreenPrefetchesThreeVisiblePaths() {
        let n = Navigator()
        n.start(Shell(halyard: "2.1", title: "T", home: "/home", nav: nil))
        var sent: [String] = []
        func visible(_ path: String, sends: Bool = true) {
            n.prefetchVisible(path, at: 0) {
                if sends { sent.append(path) }
                return sends
            }
        }
        visible("/refused", sends: false)  // Costs nothing.
        n.prefetchedByIntent("/intent", at: 0)  // Uses no budget.
        for path in ["/intent", "/1", "/1", "/2"] { visible(path) }
        #expect(n.hasVisibleBudget(at: 0))
        for path in ["/3", "/4"] { visible(path) }
        #expect(sent == ["/1", "/2", "/3"] && !n.hasVisibleBudget(at: 0))
        // Going on and back does not restore it.
        n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
        n.truncate(to: 1)
        visible("/5")
        #expect(sent.count == 3)
    }

    @Test func retryAfterValues() throws {
        #expect(retryAfter("5") == .seconds(5))
        #expect(retryAfter(" 120 ") == .seconds(120))
        #expect(retryAfter("999999999999999999999999") == .seconds(86_400))
        #expect(retryAfter("100000") == .seconds(86_400))
        for bad in [nil, "", "0", "-5", "soon", "1.5", "Wed, 21 Oct 2015 07:28:00 GMT"] as [String?] {
            #expect(retryAfter(bad) == nil, "\(bad ?? "nil")")
        }
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "GMT")
        f.dateFormat = "EEE, dd MMM yyyy HH:mm:ss 'GMT'"
        let wait = try #require(retryAfter(f.string(from: Date(timeIntervalSinceNow: 90))))
        #expect(wait > .seconds(80) && wait <= .seconds(90))
    }

    @Test func theLatestTokenFunctionIsUsed() async throws {
        let tokens = TokenSource()
        tokens.set { "a" }
        let client = try HalyardClient(base: URL(string: "https://example.test")!, token: { await tokens.token() })
        #expect(await client.accessChanged() == false)
        tokens.set { "b" }
        #expect(await client.accessChanged())
    }
}

/// A client whose page never arrives, and that stops when cancelled.
private struct Slow: SessionClient, PrefetchClient {
    func page(_ path: String) async throws -> Page {
        try await Task.sleep(for: .seconds(60))
        throw URLError(.timedOut)
    }
    func prefetch(_ path: String, level: PrefetchLevel) async throws -> Page { try await page(path) }
    func accessChanged() async -> Bool { false }
    func onAccessChange(_ fn: @escaping @Sendable () -> Void) -> @Sendable () -> Void { {} }
    func submit(_ s: Submit) async throws -> Outcome { throw URLError(.cancelled) }
    func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd { .static }
}

/// Off the main actor, which other tests wait for.
@Test func pathsOfALargePageStayWithin16PerBlock() throws {
    var page = try held()
    page.blocks = (0..<1000).map { Block(id: ID("b\($0)"), type: "entry@1", label: "B") }
    page.actions = (0..<1000).map {
        var a = Action(id: ID("a\($0)"), kind: "open", label: "A", scope: Scope(level: "block"), to: "/\($0)/{id}")
        a.prefetch = .intent
        return a
    }
    let r = try Resolver(page)
    var count = 0
    let took = ContinuousClock().measure { count = r.prefetchPaths().count }
    #expect(count == 16 * 1000)
    #expect(took < .seconds(20))
}
