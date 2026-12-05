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
    func submit(_ s: Submit) async throws -> Outcome { Outcome(outcome: "stored") }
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
}
