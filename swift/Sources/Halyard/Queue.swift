import Foundation

/// Why a submit was not sent (spec 7.3).
public enum DropReason: String, Sendable {
    case refused, unknown, gone, cancelled, closed
}

/// What became of a submit.
public enum SubmitResult: Sendable {
    case outcome(Outcome)
    /// The server answered 403, 404 or 410: the page is gone.
    case gone(status: Int, problem: Problem)
    /// A timeout, a network failure or a server error: the server may or may not have stored it.
    case unknown(any Error)
    /// The submit was not sent.
    case dropped(DropReason)
}

/// Thrown by `PageSession.submit` for a submit that was not sent.
public struct SubmitDropped: Error, Equatable {
    public let reason: DropReason
    public let submit: Submit
}

/// Why the queue refused to take a submit.
public enum QueueError: Error, Equatable {
    case closed, full
}

/// Whether an action's submits wait for earlier ones (spec 6.1): always with
/// `touches`, otherwise unless `order` is `any`.
public func isQueued(_ a: Action) -> Bool {
    !(a.touches ?? []).isEmpty || a.order != "any"
}

/// Sends the submits of one client in the order they were made (spec 7.3).
/// Make one per client and give it to every `PageSession` of that client.
/// When the user changes, close it and make a new client and queue.
@MainActor
public final class SubmitQueue {
    /// A submit in the queue.
    public final class Entry {
        public fileprivate(set) var submit: Submit
        let touches: [ID]
        let queued: Bool
        let key: String
        let readSeq: Int
        /// `tick()` when it was sent and when its answer arrived.
        public fileprivate(set) var sentSeq = 0
        public fileprivate(set) var answerSeq = 0
        fileprivate var result: SubmitResult?
        fileprivate var waiters: [CheckedContinuation<SubmitResult, Never>] = []

        fileprivate init(submit: Submit, touches: [ID], queued: Bool, key: String, readSeq: Int) {
            self.submit = submit
            self.touches = touches
            self.queued = queued
            self.key = key
            self.readSeq = readSeq
        }
    }

    public let client: any SessionClient
    private let timeout: Duration?
    private let limit: Int
    private var waiting: [Entry] = []
    private var inFlight: Entry?
    private var answers: [(answer: OwnAnswer, seq: Int)] = []
    private var seq = 0
    private var closed = false
    private var listeners: [Int: (Submit, SubmitResult) -> Void] = [:]
    private var nextListener = 0
    private var invalid: [Int: () -> Void] = [:]

    /// - Parameters:
    ///   - timeout: How long to wait for an answer, from when the submit is sent. Nil waits forever.
    ///   - limit: The most unsent queued submits.
    public init(client: any SessionClient, timeout: Duration? = .seconds(30), limit: Int = 100) {
        self.client = client
        self.timeout = timeout
        self.limit = max(1, limit)
    }

    /// The submits not sent yet, then the queued one in flight.
    public var pending: [Submit] { (waiting + (inFlight.map { [$0] } ?? [])).map(\.submit) }

    /// A number that grows with every call, to order page installs and answers.
    public func tick() -> Int {
        seq += 1
        return seq
    }

    /// Calls listener for every submit whose result is known, so that no
    /// refusal is lost when its page has closed; returns an unsubscribe function.
    @discardableResult
    public func subscribe(_ listener: @escaping (Submit, SubmitResult) -> Void) -> () -> Void {
        nextListener += 1
        let key = nextListener
        listeners[key] = listener
        return { [weak self] in self?.listeners[key] = nil }
    }

    /// Calls fn when pages fetched early may be out of date (spec 10.3): a
    /// submit is sent, its result is known, or `invalidate` is called.
    /// Returns a function that removes fn.
    @discardableResult
    public func onInvalidate(_ fn: @escaping () -> Void) -> () -> Void {
        nextListener += 1
        let key = nextListener
        invalid[key] = fn
        return { [weak self] in self?.invalid[key] = nil }
    }

    /// Drops pages fetched early, for example on a user refresh.
    public func invalidate() {
        for fn in invalid.values { fn() }
    }

    /// Adds a submit. key is its path and subject; readSeq the tick no later
    /// than the data of the page it was made on (rule 10).
    public func add(_ submit: Submit, touches: [ID], queued: Bool, key: String, readSeq: Int) throws -> Entry {
        if closed { throw QueueError.closed }
        let e = Entry(submit: submit, touches: touches, queued: queued, key: key, readSeq: readSeq)
        if !queued {
            Task { await send(e) }
            return e
        }
        if waiting.count >= limit { throw QueueError.full }
        waiting.append(e)
        pump()
        return e
    }

    /// The result of e, once known.
    public func result(_ e: Entry) async -> SubmitResult {
        if let r = e.result { return r }
        return await withCheckedContinuation { e.waiters.append($0) }
    }

    /// Cancels e and the later unsent submits on the same path and subject (rule 7).
    /// A sent submit cannot be cancelled.
    public func cancel(_ e: Entry) {
        guard let start = waiting.firstIndex(where: { $0 === e }) else { return }
        drop({ $0.key == e.key }, .cancelled, from: start)
    }

    /// Drops the unsent submits of a page path, for example when it is gone.
    public func dropPath(_ path: String, _ reason: DropReason) {
        drop({ $0.submit.path == path }, reason)
    }

    /// Drops every unsent submit and refuses new ones. The submit in flight still gets its answer.
    public func close() {
        closed = true
        drop({ _ in true }, .closed)
    }

    private func drop(_ pred: (Entry) -> Bool, _ reason: DropReason, from start: Int = 0) {
        var out: [Entry] = []
        var i = waiting.count - 1
        while i >= start {
            if pred(waiting[i]) { out.insert(waiting.remove(at: i), at: 0) }
            i -= 1
        }
        for e in out { finish(e, .dropped(reason)) }
    }

    private func pump() {
        guard inFlight == nil, !closed, !waiting.isEmpty else { return }
        let e = waiting.removeFirst()
        inFlight = e
        // Rule 10: tokens from own answers received after the page was read.
        let own = answers.filter { $0.seq > e.readSeq }.map(\.answer)
        if let pre = refreshPreconditions(e.submit, own) { e.submit.preconditions = pre }
        if let pre = refreshSubjectPreconditions(e.submit, own) { e.submit.subjectPreconditions = pre }
        Task { await send(e) }
    }

    private func send(_ e: Entry) async {
        e.sentSeq = tick()
        invalidate()
        let r = await request(e.submit)
        invalidate()
        e.answerSeq = tick()
        if e.queued {
            if inFlight === e { inFlight = nil }
            if case .outcome(let o) = r {
                if o.outcome == "stored" {
                    answers.append((OwnAnswer(submit: e.submit, touches: e.touches, outcome: o), e.answerSeq))
                    if answers.count > limit { answers.removeFirst() }
                } else if o.outcome == "refused" {
                    drop({ $0.key == e.key }, .refused)
                }
            }
        }
        if case .unknown = r { drop({ _ in true }, .unknown) }
        if case .gone = r { dropPath(e.submit.path, .gone) }
        finish(e, r)
        if e.queued { pump() }
    }

    /// Sends one submit and sorts its answer (rules 5, 6, 12 and 17). The
    /// timeout ends the wait even when the client does not stop on cancel.
    private func request(_ s: Submit) async -> SubmitResult {
        let client = client
        let race = Race()
        let work = Task {
            do { race.settle(.outcome(try await client.submit(s))) } catch { race.settle(Self.sort(error)) }
        }
        let timer: Task<Void, Never>? = timeout.map { limit in
            Task {
                guard (try? await Task.sleep(for: limit)) != nil else { return }
                race.settle(.unknown(SessionError.timedOut))
                work.cancel()
            }
        }
        let r = await race.value()
        timer?.cancel()
        return r
    }

    private nonisolated static func sort(_ error: any Error) -> SubmitResult {
        if let p = error as? ProblemError, (400..<500).contains(p.status) {
            if [403, 404, 410].contains(p.status) { return .gone(status: p.status, problem: p.problem) }
            let problem = p.problem.code.isEmpty ? Problem(code: "invalid") : p.problem
            return .outcome(Outcome(outcome: "refused", refused: [problem]))
        }
        return .unknown(error)
    }

    private func finish(_ e: Entry, _ r: SubmitResult) {
        e.result = r
        let waiters = e.waiters
        e.waiters = []
        for w in waiters { w.resume(returning: r) }
        for l in listeners.values { l(e.submit, r) }
    }
}

/// The first of several results, delivered once.
private final class Race: @unchecked Sendable {
    private let lock = NSLock()
    private var result: SubmitResult?
    private var waiter: CheckedContinuation<SubmitResult, Never>?

    func settle(_ r: SubmitResult) {
        lock.lock()
        guard result == nil else { return lock.unlock() }
        result = r
        let w = waiter
        waiter = nil
        lock.unlock()
        w?.resume(returning: r)
    }

    func value() async -> SubmitResult {
        await withCheckedContinuation { c in
            lock.lock()
            if let r = result {
                lock.unlock()
                c.resume(returning: r)
            } else {
                waiter = c
                lock.unlock()
            }
        }
    }
}
