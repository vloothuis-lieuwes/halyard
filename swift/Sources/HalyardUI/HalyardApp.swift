import Halyard
import SwiftUI

/// A whole Halyard client: leading regions or the shell's navigation, a
/// stack of live screens, and trailing regions after it.
///
///     HalyardApp(server: url, renderers: Renderers(vocabularies: [Tasks.self]))
///
/// Leading regions (spec 10.2) fill the sidebar of a split view; without
/// them the sidebar is the shell `nav`. On a phone the sidebar is a list
/// that pushes screens. Trailing regions show in an inspector: a column on
/// a wide screen, a sheet on a compact one. Register region types with
/// `Renderers.region`. A `task` screen shows
/// as a sheet. Pages stop their streams while the app is in the background
/// and reconnect when it returns.
public struct HalyardApp: View {
    private let server: URL
    private let renderers: Renderers
    private let allowInsecure: Bool
    private let token: (@Sendable () async -> String?)?
    private let settings: (() -> Void)?
    private let start: String?
    private let visiblePrefetch: Bool
    private let lang: String?
    private let timeZone: String?

    /// - Parameters:
    ///   - server: Base URL of the server. Plain `http` only to loopback, unless `allowInsecure`.
    ///     A new server starts the app afresh.
    ///   - token: Sent as a bearer token when it returns a value. Return the
    ///     same string until the credentials change: a new one drops pages
    ///     fetched early (spec 10.3).
    ///   - settings: When set, the sidebar offers a settings button that calls it.
    ///   - start: The first screen instead of the shell's home, such as a restored path.
    ///   - visiblePrefetch: Also prefetch rows because they are on screen, where
    ///     the server grants level `visible` (spec 10.3). iOS 18 and later.
    ///   - lang: The starting language, a BCP 47 tag such as `nl`: the app
    ///     writes in it until the shell's `lang` replaces it, and sends it as
    ///     `Accept-Language` (spec 10). Nil uses the device language.
    ///   - timeZone: The starting time zone, an IANA name, until the shell's
    ///     `timeZone` replaces it (spec 10). Nil uses the device's.
    @MainActor
    public init(server: URL, renderers: Renderers = Renderers(), allowInsecure: Bool = false,
        token: (@Sendable () async -> String?)? = nil, settings: (() -> Void)? = nil, start: String? = nil,
        visiblePrefetch: Bool = false, lang: String? = nil, timeZone: String? = nil)
    {
        self.lang = lang ?? Locale.preferredLanguages.first
        self.timeZone = timeZone
        self.server = server
        self.renderers = renderers
        self.allowInsecure = allowInsecure
        self.token = token
        self.settings = settings
        self.start = start
        self.visiblePrefetch = visiblePrefetch
    }

    public var body: some View {
        // The client, queue and held pages belong to one server and one set
        // of types (spec 10.3): another gets new ones.
        HalyardRoot(server: server, renderers: renderers, allowInsecure: allowInsecure, token: token,
            settings: settings, start: start, visiblePrefetch: visiblePrefetch, lang: lang, timeZone: timeZone)
            .id([server.absoluteString, String(allowInsecure), lang ?? "", timeZone ?? ""] + renderers.caps.sorted())
    }
}

/// The token function of the latest `HalyardApp` value, for a client that
/// outlives it.
final class TokenSource: @unchecked Sendable {
    private let lock = NSLock()
    private var fn: (@Sendable () async -> String?)?

    func set(_ new: (@Sendable () async -> String?)?) { lock.withLock { fn = new } }
    func token() async -> String? { await lock.withLock { fn }?() }
}

/// `HalyardApp` for one server.
private struct HalyardRoot: View {
    /// Kept in state with the queue and prefetcher, which use it.
    @State private var client: HalyardClient?
    @State private var tokens: TokenSource
    private let token: (@Sendable () async -> String?)?
    /// Pairs items with the screens they open, for the zoom transition (spec 4.5).
    @Namespace private var moves
    /// One submit queue for the client (spec 7.3).
    @State private var queue: SubmitQueue?
    /// Pages fetched early (spec 10.3).
    @State private var prefetcher: Prefetcher?
    /// A result of a submit whose page is no longer the top screen (spec 7.3: never lost silently).
    @State private var notice: String?
    private let renderers: Renderers
    private let settings: (() -> Void)?
    private let start: String?
    private let visiblePrefetch: Bool
    @State private var navigator = Navigator()
    @State private var shell: Shell?
    /// The client's own texts; they apply when the shell loads (spec 10).
    private var s: UIStrings { UIStrings(shell: shell, start: lang, startTimeZone: timeZone) }
    private let lang: String?
    private let timeZone: String?
    @State private var failed = false
    @State private var column = NavigationSplitViewColumn.sidebar
    /// The sidebar stays visible on wide screens, as in the web layout.
    @State private var visibility = NavigationSplitViewVisibility.all
    @State private var epoch = 0
    /// The user hid the trailing regions that show only their own path.
    @State private var trailingHidden = false
    /// The last tabs the tab region's page gave a phone.
    @State private var provided: PhoneTabs?
    /// The tab region's page said what tabs it gives.
    @State private var answered = false
    @Environment(\.scenePhase) private var phase

    init(server: URL, renderers: Renderers, allowInsecure: Bool, token: (@Sendable () async -> String?)?,
        settings: (() -> Void)?, start: String?, visiblePrefetch: Bool, lang: String?, timeZone: String?)
    {
        self.renderers = renderers
        self.lang = lang
        self.timeZone = timeZone
        self.token = token
        self.settings = settings
        self.start = start
        self.visiblePrefetch = visiblePrefetch
        let navigator = Navigator()
        navigator.accepts = { renderers.accepts($0) }
        navigator.rule = { renderers.regionStyle($0)?.rule }
        _navigator = State(initialValue: navigator)
        let tokens = TokenSource()
        tokens.set(token)
        _tokens = State(initialValue: tokens)
        // PageSession applies every frame through applyFrame, so it takes edit frames too.
        let client = try? HalyardClient(base: server,
            caps: renderers.caps + [editCap, navCap, manyCap, uploadCap],
            allowInsecure: allowInsecure, token: { await tokens.token() }, lang: lang)
        _client = State(initialValue: client)
        let queue = client.map { SubmitQueue(client: $0) }
        _queue = State(initialValue: queue)
        // Only iOS prefetches: a small screen on a slower network gains from it.
        #if os(iOS)
        _prefetcher = State(initialValue: client.flatMap { c in queue.map { Prefetcher(queue: $0, client: c) } })
        #endif
    }

    var body: some View {
        // A newer token function takes over; a different token then drops
        // held pages.
        let _ = tokens.set(token)
        if let client, let queue {
            let host = Host(client: client, queue: queue, renderers: renderers, navigator: navigator, epoch: epoch,
                moves: moves, prefetcher: prefetcher, visiblePrefetch: visiblePrefetch)
            layout(host, client)
                .background { NavKeyShortcuts(shell: shell, navigator: navigator) }
                #if DEBUG
                .background { ReviewShortcut() }
                #endif
                .environment(\.halyardMoves, moves)
                .environment(\.halyardStrings, s)
                .environment(\.locale, s.locale)
                .environment(\.timeZone, s.timeZone)
                .task {
                    // Report results while this view lives; stop when it goes away,
                    // so a view that appears again does not report twice.
                    let unsubscribe = queue.subscribe { submit, result in report(submit, result) }
                    defer { unsubscribe() }
                    await load(client)
                    while !Task.isCancelled {
                        try? await Task.sleep(for: .seconds(3600))
                    }
                }
                .alert(Text(verbatim: s(.notSaved)), isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) {
                } message: {
                    Text(verbatim: notice ?? "")
                }
                .onChange(of: navigator.resets) { column = .detail }
                .onChange(of: phase) { _, now in
                    // Streams close in the background; returning bumps the epoch so they reconnect.
                    if now == .active { epoch += 1 }
                }
                .environment(\.halyardActive, phase != .background)
                .confirmationDialog(s(.discardChanges),
                    isPresented: Binding(get: { navigator.pending != nil }, set: { if !$0 { navigator.pending = nil } }),
                    titleVisibility: .visible
                ) {
                    Button(s(.discard), role: .destructive) { navigator.confirmPending() }
                    Button(s(.keepEditing), role: .cancel) { navigator.pending = nil }
                }
        } else {
            ContentUnavailableView {
                Label(s(.needsHTTPS), systemImage: "lock.slash")
            } actions: {
                if let settings { Button(s(.settings), action: settings) }
            }
        }
    }

    @ViewBuilder
    private func split(_ host: Host, _ client: HalyardClient) -> some View {
        NavigationSplitView(columnVisibility: $visibility, preferredCompactColumn: $column) {
            sidebar(host)
                #if os(macOS)
                .navigationSplitViewColumnWidth(min: 200, ideal: 240, max: 360)
                #endif
                .toolbar {
                    if let settings {
                        ToolbarItem {
                            Button(action: settings) { Label(s(.settings), systemImage: "gearshape") }
                        }
                    }
                }
        } detail: {
            if !navigator.stack.isEmpty {
                ScreenStack(host: host, start: 0)
                    .inspector(isPresented: trailingShown) { trailing(host) }
                    .onChange(of: navigator.regionStacks) { trailingHidden = false }
                    .onChange(of: navigator.regions) { trailingHidden = false }
            } else if failed {
                ContentUnavailableView {
                    Label(s(.cannotReach), systemImage: "wifi.exclamationmark")
                } actions: {
                    Button(s(.tryAgain)) { Task { await load(client) } }
                    if let settings { Button(s(.settings), action: settings) }
                }
            } else {
                ProgressView().accessibilityLabel(s(.loading))
            }
        }
        .navigationSplitViewStyle(.balanced)
    }

    /// A phone shows a tab bar once a leading region's page or the shell
    /// gives tabs (spec 10); otherwise the split view. iPad and macOS keep the split view.
    @ViewBuilder
    private func layout(_ host: Host, _ client: HalyardClient) -> some View {
        #if os(iOS)
        if #available(iOS 18, *), UIDevice.current.userInterfaceIdiom == .phone, !navigator.stack.isEmpty,
            let mode = phoneMode
        {
            Group {
                if case .tabs(let t) = mode {
                    PhoneShell(host: host, tabs: t, settings: settings, more: AnyView(moreList(host)),
                        decorate: { phoneDecorated(host, $0) })
                } else {
                    phoneDecorated(host, AnyView(ScreenStack(host: host, start: 0)))
                }
            }
            .background { tabSource(host) }
        } else {
            split(host, client)
        }
        #else
        split(host, client)
        #endif
    }

    private enum PhoneMode {
        /// A leading region will give tabs; its page has not said which yet.
        case waiting
        case tabs(PhoneTabs)
    }

    /// The phone layout. Tabs stay once given, so the layout does not
    /// change while the user moves between screens.
    private var phoneMode: PhoneMode? {
        if let provided { return .tabs(provided) }
        if tabsRegion != nil { return answered ? nil : .waiting }
        if placed(.leading).isEmpty, let t = shellTabs(shell), !t.tabs.isEmpty {
            return .tabs(t)
        }
        return nil
    }

    /// The leading region whose page gives a phone's tabs. A tab replaces
    /// the stack, so only a region with rule `reset` gives them.
    private var tabsRegion: Region? {
        placed(.leading).first {
            let style = renderers.regionStyle($0.type)
            return style?.tabs == true && style?.rule == regionReset
        }
    }

    /// The tab region's page, out of sight, so its lens reports the tabs and
    /// keeps their badges live.
    @ViewBuilder
    private func tabSource(_ host: Host) -> some View {
        if let r = tabsRegion {
            RegionPane(host: host, region: r)
                .environment(\.halyardPhoneTabs, PhoneTabsSink { t in
                    guard let t else { return }
                    answered = true
                    if !t.tabs.isEmpty { provided = t }
                })
                .frame(width: 0, height: 0)
                .clipped()
                .hidden()
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }

    /// The page of a phone's More tab: the tab region's page, else the shell `nav`.
    @ViewBuilder
    private func moreList(_ host: Host) -> some View {
        Group {
            if let r = tabsRegion {
                RegionPane(host: host, region: r)
            } else {
                ShellNav(shell: shell, navigator: navigator, prefetcher: prefetcher)
            }
        }
        .environment(\.halyardTabbed, true)
    }

    /// A phone's screen stack with the trailing regions in an inspector and
    /// the other leading regions in a sheet while they show an opened page.
    private func phoneDecorated(_ host: Host, _ stack: AnyView) -> AnyView {
        let others = placed(.leading).filter { renderers.regionStyle($0.type)?.tabs != true }
        return AnyView(stack
            .inspector(isPresented: trailingShown) { trailing(host) }
            .onChange(of: navigator.regionStacks) { trailingHidden = false }
            .onChange(of: navigator.regions) { trailingHidden = false }
            .sheet(isPresented: Binding(
                get: { others.contains { navigator.regionDepth($0.id) >= 0 } },
                set: { if !$0 { navigator.emptyRegions(others.map(\.id)) } }
            )) {
                NavigationStack { regionColumn(host, others) }
            })
    }

    private func placed(_ p: RegionPlacement) -> [Region] {
        navigator.regions.filter { renderers.regionStyle($0.type)?.placement == p && navigator.regionPath($0) != nil }
    }

    @ViewBuilder
    private func sidebar(_ host: Host) -> some View {
        let leading = placed(.leading)
        if leading.isEmpty {
            ShellNav(shell: shell, navigator: navigator, prefetcher: prefetcher)
        } else {
            regionColumn(host, leading)
        }
    }

    @ViewBuilder
    private func regionColumn(_ host: Host, _ list: [Region]) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(list.enumerated()), id: \.element.id) { i, r in
                if i > 0 { Divider() }
                RegionPane(host: host, region: r)
            }
        }
    }

    /// The inspector shows while a trailing region shows a page. Hiding it
    /// closes what the user opened in it and hides the regions' own pages.
    private var trailingShown: Binding<Bool> {
        Binding(
            get: { !placed(.trailing).isEmpty && (!trailingHidden || placed(.trailing).contains { navigator.regionDepth($0.id) >= 0 }) },
            set: { on in
                guard !on else { return }
                navigator.emptyRegions(placed(.trailing).map(\.id))
                trailingHidden = true
            })
    }

    @ViewBuilder
    private func trailing(_ host: Host) -> some View {
        regionColumn(host, placed(.trailing))
            #if os(macOS)
            .inspectorColumnWidth(min: 260, ideal: 320, max: 480)
            #endif
    }

    /// Reports refusals, unknown results and dropped submits of pages the user has left.
    /// The top screen shows its own.
    private func report(_ submit: Submit, _ result: SubmitResult) {
        guard navigator.stack.last?.path != submit.path else { return }
        switch result {
        case .outcome(let o) where o.outcome == "refused":
            notice = o.refused?.first?.detail ?? "A change on a page you left was refused."
        case .unknown:
            notice = "A change on a page you left may not have been saved."
        case .dropped(let reason) where reason != .cancelled:
            notice = "A change on a page you left was not sent."
        default:
            break
        }
    }

    private func load(_ client: HalyardClient) async {
        failed = false
        do {
            let s = try await client.shell()
            shell = s
            navigator.start(s)
            if let start, validPath(start), navigator.stack == [Screen(path: navigator.home)] {
                navigator.reset(start, force: true)
            }
        } catch {
            failed = true
        }
    }
}

/// Command-Shift and a navigation key opens that shell entry (spec 10.4).
/// The buttons draw nothing; macOS and iPadOS list their shortcuts.
struct NavKeyShortcuts: View {
    let shell: Shell?
    let navigator: Navigator

    var body: some View {
        let keys = navKeys(shell)
        ZStack {
            ForEach(shell?.nav ?? [], id: \.path) { item in
                if let k = item.key, keys[k] == item.path, validPath(item.path), let c = k.first {
                    Button(item.label) { navigator.reset(item.path) }
                        .keyboardShortcut(KeyEquivalent(c), modifiers: [.command, .shift])
                }
            }
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }
}

/// The shell's static navigation, when the screen has no leading regions.
struct ShellNav: View {
    @Environment(\.halyardTabbed) private var tabbed
    let shell: Shell?
    let navigator: Navigator
    var prefetcher: Prefetcher?

    /// The path of item when it may be prefetched and is not the one shown.
    private func early(_ item: NavItem) -> String? {
        (item.prefetch == .intent || item.prefetch == .visible) && navigator.stack != [Screen(path: item.path)] ? item.path : nil
    }

    var body: some View {
        List {
            ForEach(groups, id: \.name) { group in
                Section {
                    ForEach(Array(group.items.enumerated()), id: \.offset) { _, item in
                        Button { navigator.reset(item.path) } label: {
                            Text(verbatim: item.label)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                                .modifier(PrefetchIntent(path: { early(item) },
                                    intent: { prefetcher?.prefetch($0) }, leave: { prefetcher?.cancel($0) }))
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(base(item.path) == navigator.currentPath ? Color.accentColor.opacity(0.15) : nil)
                    }
                } header: {
                    if !group.name.isEmpty { Text(verbatim: group.name) }
                }
            }
        }
        .navigationTitle(Text(verbatim: shell?.title ?? ""))
    }

    private var groups: [(name: String, items: [NavItem])] {
        var out: [(name: String, items: [NavItem])] = []
        // A phone's More tab leaves out the entries that are tabs.
        let tabs = tabbed ? Set(shellTabs(shell)?.tabs.map(\.path) ?? []) : []
        for item in shell?.nav ?? [] where validPath(item.path) && !tabs.contains(item.path) {
            let name = item.group ?? ""
            if let i = out.firstIndex(where: { $0.name == name }) {
                out[i].items.append(item)
            } else {
                out.append((name, [item]))
            }
        }
        return out
    }
}

extension EnvironmentValues {
    /// False while the app is in the background: pages close their streams.
    @Entry var halyardActive: Bool = true
}
