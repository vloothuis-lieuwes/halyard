import Foundation

/// What a `Prefetcher` needs from a client. `HalyardClient` fits.
public protocol PrefetchClient: Sendable {
    func prefetch(_ path: String, level: PrefetchLevel) async throws -> Page
    /// True when the credentials differ from those seen before.
    func accessChanged() async -> Bool
    /// Calls fn when what the user may see can have changed: new credentials
    /// or a 401. Returns a function that removes fn. A wrapper of a client
    /// must pass this and `accessChanged` on, or held pages outlive a change.
    @discardableResult
    func onAccessChange(_ fn: @escaping @Sendable () -> Void) -> @Sendable () -> Void
}

/// Fetches pages before the user chooses them and holds them in memory (spec
/// 10.3). Which paths may be prefetched, and at which level, is the caller's
/// check: see `Resolver.prefetchPaths`. It drops everything when the queue is
/// invalidated, and on a 401 or a new token. Make one per client and queue.
@MainActor
public final class Prefetcher {
    /// The longest a page may be held, from when it was asked for.
    public static let holdFor = Duration.seconds(30)
    private static let maxIntent = 2
    private static let maxHeld = 8
    /// The wait after a 429 or 503 without Retry-After, and the longest wait taken from it.
    private static let pause = Duration.seconds(30)
    private static let maxPause = Duration.seconds(300)

    /// Pages fetched and held pages opened at one level, to judge whether the
    /// level is worth its load.
    public struct Count: Equatable, Sendable {
        public var prefetched = 0
        public var opened = 0
    }

    private struct Entry {
        let id = UUID()
        let sent: ContinuousClock.Instant
        /// The level of the request marker.
        let level: PrefetchLevel
        /// Counts as the one visible request while in flight. Cleared when
        /// intent or a tap takes the request over.
        var visible: Bool
        /// Nil while the request is in flight.
        var page: Page?
        var task: Task<Void, Never>?
        var expiry: Task<Void, Never>?
        /// Screens that opened the path while its request was in flight.
        var waiters: [UUID: CheckedContinuation<Page?, Never>] = [:]
    }

    private let client: any PrefetchClient
    private let now: () -> ContinuousClock.Instant
    private var pages: [String: Entry] = [:]
    private var blockedUntil: ContinuousClock.Instant?
    private var visibleBlockedUntil: ContinuousClock.Instant?
    public private(set) var counts: [PrefetchLevel: Count] = [:]

    public init(queue: SubmitQueue, client: any PrefetchClient,
        now: @escaping () -> ContinuousClock.Instant = { .now })
    {
        self.client = client
        self.now = now
        _ = queue.onInvalidate { [weak self] in self?.drop() }
        _ = client.onAccessChange { [weak self] in
            Task { @MainActor in self?.drop() }
        }
    }

    /// Asks for path in the background: at level `intent` for a hover, focus
    /// or press, at `visible` for an item on screen. Intent on a visible
    /// request in flight takes it over. True when a request was sent. None is
    /// sent for a path a client may not follow, one already held or asked
    /// for, while too many requests are in flight, or after the server asked
    /// to back off.
    @discardableResult
    public func prefetch(_ path: String, level: PrefetchLevel = .intent) -> Bool {
        guard validPath(path), level == .intent || level == .visible else { return false }
        let at = now()
        for (key, e) in pages where e.sent.duration(to: at) >= Self.holdFor { remove(key) }
        if pages[path] != nil {
            if level == .intent { pages[path]?.visible = false }
            return false
        }
        let flying = pages.values.filter { $0.page == nil }
        if pages.count >= Self.maxHeld || blockedUntil.map({ at < $0 }) == true { return false }
        if level == .visible {
            // One at a time, and intent goes first.
            if !flying.isEmpty || visibleBlockedUntil.map({ at < $0 }) == true { return false }
        } else if flying.filter({ !$0.visible }).count >= Self.maxIntent {
            return false
        }
        var entry = Entry(sent: at, level: level, visible: level == .visible)
        let id = entry.id
        let client = client
        entry.task = Task { [weak self] in
            let result: Result<Page, any Error>
            do { result = .success(try await client.prefetch(path, level: level)) } catch { result = .failure(error) }
            self?.finish(path, id, level, result)
        }
        // Nothing is kept longer than that, and a request that hangs does not
        // keep a screen that opened its path waiting.
        entry.expiry = Task { [weak self] in
            guard (try? await Task.sleep(for: Self.holdFor)) != nil, let self,
                pages[path]?.id == id
            else { return }
            remove(path)
        }
        pages[path] = entry
        return true
    }

    private func finish(_ path: String, _ id: UUID, _ level: PrefetchLevel, _ result: Result<Page, any Error>) {
        if case .failure(let error) = result, let e = error as? ProblemError, e.status == 429 || e.status == 503 {
            let until = now().advanced(by: min(e.retryAfter ?? Self.pause, Self.maxPause))
            if level == .visible { visibleBlockedUntil = until } else { blockedUntil = until }
        }
        // A request that was cancelled or dropped is no longer here: its late answer is discarded.
        guard let e = pages[path], e.id == id else { return }
        guard case .success(let page) = result, validate(page) == nil, e.sent.duration(to: now()) < Self.holdFor
        else { return remove(path) }
        counts[level, default: Count()].prefetched += 1
        if e.waiters.isEmpty {
            pages[path]?.page = page
        } else {
            counts[level, default: Count()].opened += 1
            remove(path, page)
        }
    }

    /// Forgets the entry of path, cancels its request and answers its waiters.
    private func remove(_ path: String, _ page: Page? = nil) {
        guard let e = pages.removeValue(forKey: path) else { return }
        e.expiry?.cancel()
        if e.page == nil { e.task?.cancel() }
        for w in e.waiters.values { w.resume(returning: page) }
    }

    /// The user moved away: cancels the request for path while it is in
    /// flight, if intent started it or took it over and no screen opened the
    /// path. A held page stays.
    public func cancel(_ path: String) {
        guard let e = pages[path], e.page == nil, !e.visible, e.waiters.isEmpty else { return }
        remove(path)
    }

    /// For a screen that opens path: returns the held page and forgets it. A
    /// request still in flight is not cancelled; this waits for its answer.
    /// Nil when there is none, or it fails or is dropped. Give the page to
    /// `PageSession.hold`, then fetch as usual.
    public func claim(_ path: String) async -> Page? {
        guard pages[path] != nil else { return nil }
        // The user may have changed since the last request.
        if await client.accessChanged() {
            drop()
            return nil
        }
        guard let e = pages[path] else { return nil }
        if e.sent.duration(to: now()) >= Self.holdFor {
            remove(path)
            return nil
        }
        if let page = e.page {
            counts[e.level, default: Count()].opened += 1
            remove(path)
            return page
        }
        let waiter = UUID()
        return await withTaskCancellationHandler {
            await withCheckedContinuation { c in
                if pages[path]?.id == e.id, !Task.isCancelled {
                    pages[path]?.visible = false
                    pages[path]?.waiters[waiter] = c
                } else {
                    c.resume(returning: nil)
                }
            }
        } onCancel: {
            Task { @MainActor [weak self] in
                self?.pages[path]?.waiters.removeValue(forKey: waiter)?.resume(returning: nil)
            }
        }
    }

    /// Forgets every held page and cancels the requests in flight. Call it on
    /// a user refresh and when the credentials change.
    public func drop() {
        for path in Array(pages.keys) { remove(path) }
    }
}
