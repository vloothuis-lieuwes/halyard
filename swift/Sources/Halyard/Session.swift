import Foundation
import Observation

/// Where an action is performed and with which form values.
public struct Performance: Sendable {
    public var subject: ID?
    public var target: ID?
    public var field: ID?
    public var values: [String: JSONValue]?
    /// For a bulk action: the block ids, instead of `subject` (spec 6.8).
    public var subjects: [ID]?
    /// The client's screens, oldest first (spec 10.1). Nil sends no stack.
    public var stack: [Screen]?
    /// The page the user's input came from, from `PageSession.read()` when
    /// the input started. Preconditions come from it, so a stream frame that
    /// arrives meanwhile lends no token (spec 6.5.4, 7.3 rule 11). Nil: the
    /// confirmed page at submit.
    public var read: ReadPoint?

    public init(subject: ID? = nil, target: ID? = nil, field: ID? = nil, values: [String: JSONValue]? = nil,
        subjects: [ID]? = nil, stack: [Screen]? = nil, read: ReadPoint? = nil)
    {
        self.subject = subject
        self.target = target
        self.field = field
        self.values = values
        self.subjects = subjects
        self.stack = stack
        self.read = read
    }
}

/// A confirmed page and its read point (spec 7.3, rule 10).
public struct ReadPoint: Sendable {
    public let page: Page
    public let seq: Int
}

/// Why a submit was not sent.
public enum SessionError: Error, Equatable {
    /// No outcome arrived within the submit timeout. The server may have stored it.
    case timedOut
    case gone
    case noPage
    case notASubmit(ID)
    /// A bulk submit that breaks spec 6.8: not a bulk action, too many or repeated subjects.
    case badSubjects
    /// The submit queue is full or closed (spec 7.3, rule 9); nothing was shown.
    case queueFull
}

/// State of the stream in `PageSession.watch`.
public enum StreamState: String, Sendable {
    case idle, connecting, live, reconnecting
}

/// Holds one page and keeps it fresh (spec 7.3). It keeps the confirmed page
/// and the submits that have no outcome yet; `page` is the confirmed page
/// with their optimistic changes applied in order.
@MainActor @Observable
public final class PageSession {
    public let path: String
    /// The page as the server last confirmed it.
    public private(set) var confirmed: Page?
    /// The page to show.
    public private(set) var page: Page?
    /// A page fetched early (spec 10.3), shown as `page` until the first fetch
    /// answers. Offer no actions while it is set.
    public private(set) var held: Page?
    /// The fetch of a held page failed: show that it is not up to date and
    /// offer a retry with `load`.
    public private(set) var stale = false
    /// Problems of the last refused submit.
    public private(set) var problems: [Problem] = []
    /// Warnings of the last stored submit.
    public private(set) var warnings: [Problem] = []
    /// Set when the page is no longer available (spec 9).
    public private(set) var gone: Problem?
    /// The id the last outcome asked to select, while it is on the page.
    public private(set) var focus: ID?
    public private(set) var stream: StreamState = .idle
    /// Set when the last watch ended because the stream answered 204: no
    /// stream shows changes to the page.
    public private(set) var isStatic = false
    /// The last stream or reload error, cleared when the stream opens.
    public private(set) var streamError: (any Error)?
    /// The stream failed with an error and has not opened since. A normal
    /// end that reconnects, a static page and a gone page leave it false.
    public private(set) var connectionLost = false

    private var sent: [(key: Int, submit: Submit)] = []
    private var nextKey = 0
    @ObservationIgnored private var listeners: [Int: (PageSession) -> Void] = [:]
    @ObservationIgnored private var queue: Task<Void, Never>?
    @ObservationIgnored private var watching: Task<Void, Never>?
    /// The backoff wait of the current watch, which `retry` cuts short.
    @ObservationIgnored private var waiting: Task<Void, Never>?
    private let client: any SessionClient
    private let options: OptimisticOptions
    private let backoff: @Sendable (Int) -> Duration
    private let holdTimeout: Duration
    /// Stops listening for a change of credentials. Set once a page was held.
    @ObservationIgnored private nonisolated(unsafe) var forgetAccess: (@Sendable () -> Void)?
    /// The client's submit queue (spec 7.3), shared by its pages.
    public let submits: SubmitQueue
    /// The tick no later than the confirmed page's data (spec 7.3, rule 10).
    private var readSeq = 0
    /// The tick when the confirmed page last changed (rule 14).
    private var installSeq = 0

    /// - Parameters:
    ///   - queue: The client's submit queue. Nil makes one for this page alone.
    ///   - submitTimeout: For a queue made here: how long to wait for a submit's outcome. Nil waits forever.
    public init(
        client: any SessionClient, path: String, options: OptimisticOptions = .init(),
        backoff: @escaping @Sendable (Int) -> Duration = {
            let delay = min(30_000, 500 << min($0, 16))
            return .milliseconds(Int.random(in: (delay * 4 / 5)...delay))
        },
        queue: SubmitQueue? = nil, submitTimeout: Duration? = .seconds(30), holdTimeout: Duration = .seconds(30)
    ) {
        self.holdTimeout = holdTimeout
        self.submits = queue ?? SubmitQueue(client: client, timeout: submitTimeout)
        self.client = client
        self.path = path
        self.options = options
        self.backoff = backoff
    }

    /// The confirmed page and its read point, or nil before a page is loaded.
    /// Take it when the user starts an input whose tokens a later submit sends.
    public func read() -> ReadPoint? {
        confirmed.map { ReadPoint(page: $0, seq: readSeq) }
    }

    /// The submits sent without an outcome yet, in the order sent.
    public var pending: [Submit] { sent.map(\.submit) }

    /// Calls `listener` after every change; returns an unsubscribe function.
    /// SwiftUI views can observe the properties instead.
    @discardableResult
    public func subscribe(_ listener: @escaping (PageSession) -> Void) -> () -> Void {
        nextKey += 1
        let key = nextKey
        listeners[key] = listener
        return { [weak self] in self?.listeners[key] = nil }
    }

    /// Returns `focus` and clears it, so a UI selects each focus once.
    public func takeFocus() -> ID? {
        defer { focus = nil }
        return focus
    }

    private func changed() {
        page = confirmed.map { display($0, pending, options) } ?? held
        for listener in listeners.values { listener(self) }
    }

    deinit { forgetAccess?() }

    /// Shows a page fetched early until the session's first fetch answers
    /// (spec 10.3). The session never sends its position and takes no submit
    /// on it. False when the session already has a page or is gone, p is
    /// invalid, or the client is no `PrefetchClient` and so cannot tell when
    /// the page must be dropped.
    @discardableResult
    public func hold(_ p: Page) -> Bool {
        guard confirmed == nil, gone == nil, validate(p) == nil, let access = client as? any PrefetchClient
        else { return false }
        held = p
        stale = false
        if forgetAccess == nil {
            // A held page goes when the credentials change or a request answers 401.
            forgetAccess = access.onAccessChange { [weak self] in
                Task { @MainActor in self?.dropHeld() }
            }
        }
        changed()
        return true
    }

    private func dropHeld() {
        guard held != nil else { return }
        held = nil
        stale = false
        changed()
    }


    /// Gets the page. While a held page shows, the fetch has a time limit and
    /// a failure changes what shows.
    private func fetchPage() async throws -> Page {
        guard held != nil else { return try await client.page(path) }
        let client = client
        let path = path
        let limit = holdTimeout
        do {
            return try await withThrowingTaskGroup(of: Page.self) { group in
                group.addTask { try await client.page(path) }
                group.addTask {
                    try await Task.sleep(for: limit)
                    throw SessionError.timedOut
                }
                defer { group.cancelAll() }
                return try await group.next()!
            }
        } catch {
            if let e = error as? ProblemError, StreamAnswer(status: e.status) == .gone {
                setGone(e.problem)
            } else if held != nil, !(error is CancellationError) {
                if (error as? ProblemError)?.status == 401 { held = nil } else { stale = true }
                streamError = error
                changed()
            }
            throw error
        }
    }

    /// Fetches the page and replaces the confirmed page.
    @discardableResult
    public func load() async throws -> Page {
        try await enqueue { try await self.fetch() }
    }

    @discardableResult
    private func fetch() async throws -> Page {
        let read = submits.tick()
        let p = try await fetchPage()
        confirmed = p
        held = nil
        stale = false
        readSeq = read
        installSeq = submits.tick()
        changed()
        return p
    }

    /// Applies a frame to the confirmed page. Frames apply one at a time, in the order given.
    public func apply(_ frame: Frame) async throws {
        if frame.reload == true || frame.gone != nil { submits.invalidate() }
        try await enqueue { try await self.applyNow(frame) }
    }

    /// Runs the changes of the confirmed page one at a time, in the order given.
    private func enqueue<T: Sendable>(_ change: @escaping @MainActor () async throws -> T) async throws -> T {
        let previous = queue
        let run = Task {
            await previous?.value
            return try await change()
        }
        queue = Task { _ = await run.result }
        return try await run.value
    }

    private func applyNow(_ frame: Frame) async throws {
        if gone != nil { return }
        switch confirmed.map({ applyFrame($0, frame) }) ?? .reload {
        case .gone:
            setGone(frame.gone ?? Problem(code: "not_found"))
        case .reload:
            do {
                try await fetch()
            } catch let e as ProblemError where StreamAnswer(status: e.status) == .gone {
                setGone(e.problem)
            }
        case .page(let next):
            confirmed = next
            installSeq = submits.tick()
            changed()
        }
    }

    private func setGone(_ problem: Problem) {
        gone = problem
        focus = nil
        held = nil
        stale = false
        connectionLost = false
        submits.invalidate()
        watching?.cancel()
        stream = .idle
        changed()
    }

    private func setStream(_ state: StreamState) {
        if stream == state { return }
        stream = state
        changed()
    }

    /// Loads the page if needed and applies stream frames until the task is
    /// cancelled, `close` is called, the page is gone or it is static. Starting
    /// a second watch stops the first.
    public func watch() async {
        watching?.cancel()
        waiting = nil
        let task = Task { await follow() }
        watching = task
        await withTaskCancellationHandler {
            await task.value
        } onCancel: {
            task.cancel()
        }
        if watching == task {
            watching = nil
            connectionLost = false
            setStream(.idle)
        }
    }

    private func follow() async {
        var attempt = 0
        var openedAt: ContinuousClock.Instant?
        let opened: @MainActor @Sendable () -> Void = { [weak self] in
            guard let self, !Task.isCancelled else { return }
            if openedAt == nil { openedAt = .now }
            streamError = nil
            connectionLost = false
            setStream(.live)
        }
        isStatic = false
        setStream(.connecting)
        while !Task.isCancelled, gone == nil {
            openedAt = nil
            do {
                var from = confirmed
                if from == nil { from = try await load() }
                let end = try await client.stream(
                    path: path, position: from?.position ?? "", onOpen: { await opened() },
                    onFrame: { [weak self] frame in
                        await opened()
                        try await self?.apply(frame)
                    })
                if end == .static {
                    streamError = nil
                    connectionLost = false
                    isStatic = true
                    break
                }
                connectionLost = false
            } catch {
                if Task.isCancelled { break }
                if let e = error as? ProblemError, StreamAnswer(status: e.status) == .gone {
                    setGone(e.problem)
                    break
                }
                streamError = error
                connectionLost = true
            }
            if Task.isCancelled || gone != nil { break }
            if let openedAt, openedAt.duration(to: .now) >= .seconds(10) { attempt = 0 }
            setStream(.reconnecting)
            let wait = Task { [backoff, attempt] in _ = try? await Task.sleep(for: backoff(attempt)) }
            waiting = wait
            await withTaskCancellationHandler { await wait.value } onCancel: { wait.cancel() }
            if waiting == wait { waiting = nil }
            attempt += 1
        }
    }

    /// Reconnects at once when the stream waits to reconnect, and returns
    /// true. It keeps the backoff growing, so taps cannot flood the server.
    /// Returns false when no reconnect waits.
    @discardableResult
    public func retry() -> Bool {
        guard let wait = waiting else { return false }
        waiting = nil
        wait.cancel()
        return true
    }

    /// Stops `watch`.
    public func close() {
        watching?.cancel()
    }

    /// Submits action and shows its optimistic change while it is pending
    /// (spec 7.3). A failed request drops the change and rethrows.
    @discardableResult
    public func submit(_ action: Action, _ perf: Performance = .init()) async throws -> Outcome {
        if gone != nil { throw SessionError.gone }
        guard let from = confirmed else { throw SessionError.noPage }
        guard action.kind == "submit" else { throw SessionError.notASubmit(action.id) }
        var s = Submit(path: from.path, position: from.position, action: action.id)
        s.subject = perf.subject
        s.target = perf.target
        s.field = perf.field
        s.values = perf.values
        if let stack = perf.stack, !stack.isEmpty {
            s.stack = .array(stackToSend(stack).map { e in
                var o: [String: JSONValue] = ["path": .string(e.path)]
                if let i = e.intent { o["intent"] = .string(i) }
                return .object(o)
            })
        }
        if let subjects = perf.subjects {
            // A bulk submit has no subject, target, field or preconditions (spec 6.8).
            guard isBulk(action), !subjects.isEmpty,
                subjects.count <= maxSubjects, Set(subjects).count == subjects.count,
                isBulkDrop(action) == !(perf.target ?? "").isEmpty
            else { throw SessionError.badSubjects }
            s.subjects = subjects
            s.subject = nil
            s.field = nil
            if action.touches?.isEmpty == false {
                let r = try Resolver(perf.read?.page ?? from)
                var pre: [ID: [String: String]] = [:]
                for id in subjects {
                    let p = r.preconditions(action, subject: id)
                    if !p.isEmpty { pre[id] = Dictionary(p.map { ($0.key.string, $0.value) }, uniquingKeysWith: { a, _ in a }) }
                }
                if !pre.isEmpty { s.subjectPreconditions = pre }
            }
        }
        // A change of an autosave action touches only its input's field, and
        // its subject is the form and the input (spec 6.5.4).
        var sentFields: [ID]?
        var touches = action.touches ?? []
        if perf.subjects == nil, let subject = perf.subject,
            let r = try? Resolver(from), r.autosaveAction(subject)?.id == action.id
        {
            let names = (perf.values ?? [:]).keys.sorted().map { ID($0) }
            sentFields = names
            touches = touches.filter { names.contains($0) }
        }
        let entryReadSeq = min(readSeq, perf.read?.seq ?? readSeq)
        if perf.subjects == nil, let subject = perf.subject, action.touches?.isEmpty == false {
            let pageFrom = perf.read?.page ?? from
            let pre = try Resolver(pageFrom).preconditions(action, subject: subject, fields: sentFields)
            if !pre.isEmpty { s.preconditions = pre }
        }
        let subject = s.subject ?? from.subject ?? ""
        var queueKey = from.path + "\u{0}" + subject.string
        if let sentFields { queueKey += sentFields.map { "\u{0}" + $0.string }.joined() }
        let entry: SubmitQueue.Entry
        do {
            entry = try submits.add(s, touches: touches, queued: sentFields != nil || isQueued(action),
                key: queueKey, readSeq: entryReadSeq)
        } catch {
            throw SessionError.queueFull
        }
        nextKey += 1
        let key = nextKey
        sent.append((key, s))
        problems = []
        focus = nil
        changed()
        let result = await submits.result(entry)
        sent.removeAll { $0.key == key }
        let out: Outcome
        switch result {
        case .outcome(let o):
            out = o
        case .gone(_, let problem):
            setGone(problem)
            throw SessionError.gone
        case .unknown(let error):
            changed()
            // Rule 5: the server may have stored it; fetch the page again in the background.
            Task {
                do { try await apply(Frame(position: from.position, reload: true)) } catch { streamError = error }
            }
            throw error
        case .dropped(let reason):
            changed()
            throw SubmitDropped(reason: reason, submit: entry.submit)
        }
        var frame = out.frame
        if out.outcome == "stored" {
            warnings = out.warnings ?? []
            frame = frame ?? Frame(position: from.position, reload: true)
        } else {
            // A server asking for input is not an error (spec 7.2).
            problems = needsInput(out) == nil ? out.refused ?? [] : []
            warnings = []
        }
        // Rule 14: a frame older than the page now shown would undo newer data; fetch instead.
        if let f = frame, f.reload != true, installSeq > entry.sentSeq {
            frame = Frame(position: f.position, reload: true)
        }
        if let frame {
            do {
                try await apply(frame)
                if frame.reload != true { readSeq = max(readSeq, entry.sentSeq) }
            } catch where out.outcome == "stored" {
                // The write is stored: report the outcome, not the failed reload. The stream catches up.
                streamError = error
            }
        }
        // Also drops the pending change when the frame did nothing.
        changed()
        if let wanted = out.focus, gone == nil, let p = page,
            p.blocks.contains(where: { $0.id == wanted }) || (p.markup ?? []).contains(where: { $0.id == wanted })
        {
            focus = wanted
            changed()
        }
        return out
    }
}
