import Halyard
import SwiftUI

/// The page of a screen about to show, loaded before the screen's view
/// exists, so the screen on view can stay until it arrives (spec 10.1).
@MainActor
final class EarlyPage {
    let session: PageSession
    /// When the load started; a loading sign counts its delay from here.
    let since: ContinuousClock.Instant
    /// Ends when the page has something to show, or failed to load.
    fileprivate(set) var task: Task<Void, Never>?

    fileprivate init(session: PageSession) {
        self.session = session
        since = .now
    }

    /// Waits until the early load ends. The screen then watches the page,
    /// which fetches it only when the early load did not.
    func settled() async { await task?.value }
}

/// Loads the pages of screens about to show, for every navigator of one
/// client. Each navigator's `preload` starts one; the screen's view takes it.
@MainActor
final class EarlyPages {
    private struct Key: Hashable {
        let nav: ObjectIdentifier
        let index: Int
        let path: String
    }

    private let client: any SessionClient
    private let queue: SubmitQueue
    private let renderers: Renderers
    private let prefetcher: Prefetcher?
    private var pages: [Key: EarlyPage] = [:]

    init(client: any SessionClient, queue: SubmitQueue, renderers: Renderers, prefetcher: Prefetcher?) {
        self.client = client
        self.queue = queue
        self.renderers = renderers
        self.prefetcher = prefetcher
    }

    /// Lets nav keep its screens on view while the next page loads.
    func attach(_ nav: Navigator) {
        nav.preload = { [weak self, weak nav] index, path in
            guard let self, let nav else { return }
            self.start(nav, index: index, path: path)
        }
    }

    /// Starts the page of the screen at index of nav anew. A page fetched
    /// early (spec 10.3) shows at once; otherwise the page loads.
    private func start(_ nav: Navigator, index: Int, path: String) {
        let id = ObjectIdentifier(nav)
        // Pages of screens that left the stack are not needed.
        pages = pages.filter { k, _ in k.nav != id || nav.stack[safe: k.index]?.path == k.path }
        let session = PageSession(client: client, path: path, options: renderers.optimisticOptions, queue: queue)
        let page = EarlyPage(session: session)
        let prefetcher = prefetcher
        page.task = Task { [weak nav] in
            let held = await prefetcher?.claim(path)
            if held.map({ session.hold($0) }) != true {
                // A failure shows on the screen, which tries again.
                _ = try? await session.load()
            }
            nav?.arrived(index, path: path)
        }
        pages[Key(nav: id, index: index, path: path)] = page
    }

    /// The early page of the screen at index of nav with path, if any.
    func entry(_ nav: Navigator, index: Int, path: String) -> EarlyPage? {
        pages[Key(nav: ObjectIdentifier(nav), index: index, path: path)]
    }
}

/// A thin bar at the top of a page that stays on view while the next page
/// is slow to load. It fades in, and goes with the page. With Reduce Motion
/// it does not move.
struct LoadingBar: View {
    let on: Bool
    @Environment(\.halyardStrings) private var s
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack {
            if on {
                bar
                    .transition(.opacity)
                    // VoiceOver finds it, but it announces nothing.
                    .accessibilityElement()
                    .accessibilityLabel(Text(verbatim: s(.loading)))
                    .accessibilityAddTraits(.updatesFrequently)
            }
        }
        .frame(height: 3)
        .frame(maxWidth: .infinity)
        .allowsHitTesting(false)
        .animation(.easeInOut(duration: 0.2), value: on)
    }

    @ViewBuilder private var bar: some View {
        if reduceMotion {
            Rectangle().fill(Color.accentColor.opacity(0.6))
        } else {
            GeometryReader { g in
                TimelineView(.animation) { t in
                    let phase = t.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 1.2) / 1.2
                    LinearGradient(colors: [.clear, .accentColor, .clear], startPoint: .leading, endPoint: .trailing)
                        .frame(width: g.size.width / 2)
                        .offset(x: g.size.width * (1.5 * phase - 0.5))
                }
            }
            .clipped()
        }
    }
}

/// The loading state of a place with no page to keep. It shows only once
/// the load has taken `LoadingSign.delay`, and fades in.
struct LoadingPlaceholder: View {
    /// When the load started; nil counts from when this shows.
    var since: ContinuousClock.Instant?
    @Environment(\.halyardStrings) private var s
    @State private var shown = false

    var body: some View {
        ZStack {
            if shown {
                ProgressView()
                    .accessibilityLabel(Text(verbatim: s(.loading)))
                    .transition(.opacity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .animation(.easeIn(duration: 0.2), value: shown)
        .task {
            try? await Task.sleep(for: LoadingSign.wait(since: since ?? .now))
            if !Task.isCancelled { shown = true }
        }
    }
}
