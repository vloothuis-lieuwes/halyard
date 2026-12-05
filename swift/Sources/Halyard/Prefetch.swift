import Foundation

/// What a `Prefetcher` needs from a client. `HalyardClient` fits.
public protocol PrefetchClient: Sendable {
    func prefetch(_ path: String) async throws -> Page
}

/// Fetches pages before the user chooses them and holds them in memory (spec
/// 10.3). Which paths may be prefetched is the caller's check: see
/// `Resolver.prefetchPaths`. It drops everything when the queue is
/// invalidated, and on a 401 or a new token. Make one per client and queue.
@MainActor
public final class Prefetcher {
    /// The longest a page may be held, from when it was asked for.
    public static let holdFor = Duration.seconds(30)
    private static let maxInFlight = 2
    private static let maxHeld = 8
    /// The wait after a 429 or 503 without Retry-After, and the longest wait taken from it.
    private static let pause = Duration.seconds(30)
    private static let maxPause = Duration.seconds(300)

    private struct Entry {
        let id = UUID()
        let sent: ContinuousClock.Instant
        /// Nil while the request is in flight.
        var page: Page?
        var task: Task<Void, Never>?
    }

    private let client: any PrefetchClient
    private let now: () -> ContinuousClock.Instant
    private var pages: [String: Entry] = [:]
    private var blockedUntil: ContinuousClock.Instant?

    public init(queue: SubmitQueue, client: any PrefetchClient,
        now: @escaping () -> ContinuousClock.Instant = { .now })
    {
        self.client = client
        self.now = now
        queue.onInvalidate { [weak self] in self?.drop() }
        (client as? HalyardClient)?.onAccessChange { [weak self] in
            Task { @MainActor in self?.drop() }
        }
    }

    /// Asks for path in the background. It does nothing for a path a client
    /// may not follow, one already held or asked for, while too many requests
    /// are in flight, or after the server asked to back off.
    public func prefetch(_ path: String) {
        guard validPath(path) else { return }
        let at = now()
        for (key, e) in pages where e.sent.duration(to: at) >= Self.holdFor {
            e.task?.cancel()
            pages[key] = nil
        }
        if pages[path] != nil || pages.values.filter({ $0.page == nil }).count >= Self.maxInFlight
            || pages.count >= Self.maxHeld || blockedUntil.map({ at < $0 }) == true
        {
            return
        }
        var entry = Entry(sent: at)
        let id = entry.id
        let client = client
        entry.task = Task { [weak self] in
            let result: Result<Page, any Error>
            do { result = .success(try await client.prefetch(path)) } catch { result = .failure(error) }
            self?.finish(path, id, result)
        }
        pages[path] = entry
    }

    private func finish(_ path: String, _ id: UUID, _ result: Result<Page, any Error>) {
        if case .failure(let error) = result, let e = error as? ProblemError, e.status == 429 || e.status == 503 {
            blockedUntil = now().advanced(by: min(e.retryAfter ?? Self.pause, Self.maxPause))
        }
        // A request that was cancelled or dropped is no longer here: its late answer is discarded.
        guard pages[path]?.id == id else { return }
        if case .success(let page) = result, validate(page) == nil {
            pages[path]?.page = page
        } else {
            pages[path] = nil
        }
    }

    /// Cancels the request for path while it is in flight, for example when
    /// the user moved away. A held page stays.
    public func cancel(_ path: String) {
        guard let e = pages[path], e.page == nil else { return }
        e.task?.cancel()
        pages[path] = nil
    }

    /// Returns the held page of path, or nil, and forgets it. A request still
    /// in flight is cancelled: the caller fetches the page now. Give the page
    /// to `PageSession.hold`.
    public func take(_ path: String) -> Page? {
        guard let e = pages.removeValue(forKey: path) else { return nil }
        if e.page == nil { e.task?.cancel() }
        return e.sent.duration(to: now()) < Self.holdFor ? e.page : nil
    }

    /// Forgets every held page and cancels the requests in flight. Call it on
    /// a user refresh and when the credentials change.
    public func drop() {
        for e in pages.values { e.task?.cancel() }
        pages = [:]
    }
}
