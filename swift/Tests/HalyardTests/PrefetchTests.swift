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
    func prefetch(_ path: String) async throws -> Page { try await ask() }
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
        #expect(p.take("/a") == page)
        #expect(p.take("/a") == nil)
        await fetch(.success(page))
        time.now += Prefetcher.holdFor
        #expect(p.take("/a") == nil)
        await fetch(.success(page))
        queue.invalidate()
        #expect(p.take("/a") == nil)
        // A late answer after a drop is discarded.
        p.prefetch("/a")
        p.drop()
        await gate.answer(.success(page))
        #expect(p.take("/a") == nil)
        await fetch(.failure(ProblemError(status: 429, problem: Problem(code: "unavailable"), retryAfter: .seconds(60))))
        let before = await gate.asked
        time.now += .seconds(59)
        p.prefetch("/a")
        p.prefetch("//evil")
        for _ in 0..<100 { await Task.yield() }
        #expect(await gate.asked == before)
        time.now += .seconds(1)
        await fetch(.success(page))
        #expect(p.take("/a") == page)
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
}
