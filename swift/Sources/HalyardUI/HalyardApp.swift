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
    /// Pages of screens about to show, loaded while the screens on view stay (spec 10.1).
    @State private var early: EarlyPages?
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
    /// The path of the last menu page a phone's Menu tab shows.
    @State private var menuPath: String?
    /// A phone's tab stacks beside Home.
    @State private var stacks: PhoneStacks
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
        var prefetcher: Prefetcher?
        #if os(iOS)
        prefetcher = client.flatMap { c in queue.map { Prefetcher(queue: $0, client: c) } }
        #endif
        _prefetcher = State(initialValue: prefetcher)
        let early = client.flatMap { c in
            queue.map { EarlyPages(client: c, queue: $0, renderers: renderers, prefetcher: prefetcher) }
        }
        _early = State(initialValue: early)
        let navigator = Navigator()
        navigator.accepts = { renderers.accepts($0) }
        navigator.rule = { renderers.regionStyle($0)?.rule }
        navigator.pages = { renderers.regionStyle($0)?.pages ?? 1 }
        navigator.transient = { renderers.regionStyle($0)?.transient ?? false }
        navigator.overlay = { renderers.regionStyle($0)?.placement == .overlay }
        early?.attach(navigator)
        _navigator = State(initialValue: navigator)
        _stacks = State(initialValue: PhoneStacks { rooted in
            let n = Navigator(rooted: rooted)
            n.accepts = { renderers.accepts($0) }
            n.rule = { renderers.regionStyle($0)?.rule }
            n.pages = { renderers.regionStyle($0)?.pages ?? 1 }
            n.transient = { renderers.regionStyle($0)?.transient ?? false }
            n.overlay = { renderers.regionStyle($0)?.placement == .overlay }
            early?.attach(n)
            return n
        })
    }

    var body: some View {
        // A newer token function takes over; a different token then drops
        // held pages.
        let _ = tokens.set(token)
        if let client, let queue {
            let host = Host(client: client, queue: queue, renderers: renderers, navigator: navigator, epoch: epoch,
                moves: moves, prefetcher: prefetcher, visiblePrefetch: visiblePrefetch, early: early)
            layout(host, client)
                .background { NavKeyShortcuts(shell: shell, navigator: navigator, open: keyOpen) }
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
                    .overlay(alignment: .leading) { overlay(host) }
                    .inspector(isPresented: trailingShown(navigator)) { trailing(host) }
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
                LoadingPlaceholder()
            }
        }
        .navigationSplitViewStyle(.balanced)
        .confirmationDialog(s(.discardChanges),
            isPresented: Binding(get: { navigator.pending != nil }, set: { if !$0 { navigator.pending = nil } }),
            titleVisibility: .visible
        ) {
            Button(s(.discard), role: .destructive) { navigator.confirmPending() }
            Button(s(.keepEditing), role: .cancel) { navigator.pending = nil }
        }
    }

    /// A phone shows a tab bar (spec 10): Home, the main destinations, Menu
    /// and Search. iPad and macOS keep the split view.
    @ViewBuilder
    private func layout(_ host: Host, _ client: HalyardClient) -> some View {
        #if os(iOS)
        if #available(iOS 18, *), UIDevice.current.userInterfaceIdiom == .phone, !navigator.stack.isEmpty {
            let tabs = phoneTabs
            let menu = menuPath ?? tabsRegion?.path.flatMap { validPath($0) ? $0 : nil }
            Group {
                if tabs.main.isEmpty, menu == nil, (shell?.nav ?? []).isEmpty, searchPath(shell, query: "x") == nil {
                    TabStack(host: host, decorate: phoneDecorated)
                } else {
                    PhoneShell(home: host, shell: shell, tabs: tabs, stacks: stacks, menuPath: menu,
                        settings: settings, switched: {
                            // The new place's menu page gives its own tabs.
                            provided = nil
                            menuPath = nil
                        }, host: { host.with($0) }, decorate: phoneDecorated)
                }
            }
            .background { tabSource(host) }
            .onChange(of: tabsRegion?.path, initial: true) { _, now in
                if let now, validPath(now) { menuPath = now }
            }
        } else {
            split(host, client)
        }
        #else
        split(host, client)
        #endif
    }

    /// The tabs of a phone: from the tab region's page, else the shell `nav`.
    private var phoneTabs: PhoneTabs {
        (provided ?? PhoneTabs(main: menuPath == nil ? shellMains(shell) : [])).honoured
    }

    /// Opens a shell `nav` entry from its key. On a phone, an entry that is
    /// a main destination selects its tab; another opens on Home.
    private func keyOpen(_ item: NavItem) {
        #if os(iOS)
        if UIDevice.current.userInterfaceIdiom == .phone {
            if phoneTabs.main.contains(where: { $0.path == item.path }) {
                let key = PhoneStacks.mainKey(item.path)
                // The selected tab goes back to its root, as a tap on it does.
                if stacks.selected == key { stacks.existing(key)?.popToRoot() } else { stacks.selected = key }
                return
            }
            stacks.selected = PhoneStacks.home
        }
        #endif
        navigator.reset(item.path)
    }

    /// The leading region whose page gives a phone's tabs. Its entries
    /// replace the stack, so only a region with rule `reset` gives them.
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
                    if let t { provided = t }
                })
                .frame(width: 0, height: 0)
                .clipped()
                .hidden()
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }

    /// A phone tab's screen stack with the trailing regions of its top
    /// screen in an inspector, and its other leading regions in a sheet while
    /// they show an opened page.
    private func phoneDecorated(_ host: Host, _ stack: AnyView) -> AnyView {
        let nav = host.navigator
        // A phone shows overlay regions in the sheet too: it has no room beside the screen.
        let others = placed(.leading, nav).filter { renderers.regionStyle($0.type)?.tabs != true } + placed(.overlay, nav)
        return AnyView(stack
            .inspector(isPresented: trailingShown(nav)) { trailing(host) }
            .onChange(of: nav.regionStacks) { trailingHidden = false }
            .onChange(of: nav.regions) { trailingHidden = false }
            .sheet(isPresented: Binding(
                get: { others.contains { nav.regionDepth($0.id) >= 0 } },
                set: { if !$0 { nav.emptyRegions(others.map(\.id)) } }
            )) {
                NavigationStack { regionColumn(host, others, wide: false) }
            })
    }

    /// The regions of the top screen of nav (default the window's) drawn at p.
    private func placed(_ p: RegionPlacement, _ nav: Navigator? = nil) -> [Region] {
        let nav = nav ?? navigator
        return nav.regions.filter { renderers.regionStyle($0.type)?.placement == p && nav.regionPath($0) != nil }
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
    private func regionColumn(_ host: Host, _ list: [Region], wide: Bool = true, olderWidth: CGFloat? = nil) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(list.enumerated()), id: \.element.id) { i, r in
                if i > 0 { Divider() }
                RegionPane(host: host, region: r, wide: wide, olderWidth: olderWidth)
            }
        }
    }

    /// The overlay regions of the top screen, beside the sidebar over the
    /// screen, which does not move (spec 10.2). A page is as wide as a
    /// sidebar; the second of 2 pages shows an item, so it takes the free
    /// width up to about a page. Escape, or a click on the screen it
    /// covers, closes the top page of the last one (spec 10.2.3).
    @ViewBuilder
    private func overlay(_ host: Host) -> some View {
        let list = placed(.overlay)
        if !list.isEmpty {
            let pages = list.map { navigator.regionPages($0).count }.max() ?? 1
            ZStack(alignment: .leading) {
                if navigator.overlayHoldsPage, navigator.pending == nil { OutsideClick { navigator.closeOverlay() } }
                regionColumn(host, list, olderWidth: 320)
                    .frame(maxWidth: pages > 1 ? 320 + 720 : 320)
                    .frame(maxHeight: .infinity)
                    .background(.background)
                    .overlay(alignment: .trailing) { Divider() }
                    .shadow(color: .black.opacity(0.12), radius: 12, x: 4)
                    .background {
                        Button(s(.close)) { navigator.closeOverlay() }
                            .keyboardShortcut(.cancelAction)
                            .frame(width: 0, height: 0)
                            .opacity(0)
                            .accessibilityHidden(true)
                    }
            }
        }
    }

    /// The inspector shows while a trailing region shows a page. Hiding it
    /// closes what the user opened in it and hides the regions' own pages.
    private func trailingShown(_ nav: Navigator) -> Binding<Bool> {
        Binding(
            get: { !placed(.trailing, nav).isEmpty && (!trailingHidden || placed(.trailing, nav).contains { nav.regionDepth($0.id) >= 0 }) },
            set: { on in
                guard !on else { return }
                nav.emptyRegions(placed(.trailing, nav).map(\.id))
                trailingHidden = true
            })
    }

    @ViewBuilder
    private func trailing(_ host: Host) -> some View {
        regionColumn(host, placed(.trailing, host.navigator))
            #if os(macOS)
            .inspectorColumnWidth(min: 260, ideal: 320, max: 480)
            #endif
    }

    /// Reports refusals, unknown results and dropped submits of pages the user has left.
    /// The top screen shows its own.
    private func report(_ submit: Submit, _ result: SubmitResult) {
        // The top screen of every stack shows its own: a phone keeps each tab's stack live.
        guard !([navigator] + stacks.all).contains(where: { $0.stack.last?.path == submit.path }) else { return }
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
            // A restored first screen opens at once: home was never on view.
            let first = navigator.stack.isEmpty
            navigator.start(s)
            if let start, validPath(start), navigator.stack == [Screen(path: navigator.home)] {
                navigator.reset(start, force: true)
                if first { navigator.showNow() }
            }
        } catch {
            failed = true
        }
    }
}

/// Takes every click on the screen an overlay covers (spec 10.2.3): a click
/// without a modifier key closes the top overlay page, and none reaches the
/// control under it. A drag or a scroll closes nothing, and a press that
/// starts in the overlay panel never reaches this layer.
private struct OutsideClick: View {
    let close: () -> Void

    var body: some View {
        Color.clear
            .contentShape(Rectangle())
            .onTapGesture {
                #if os(macOS)
                guard NSEvent.modifierFlags.intersection([.command, .shift, .option, .control]).isEmpty else { return }
                #endif
                close()
            }
            .accessibilityHidden(true)
    }
}

/// Command-Shift and a navigation key opens that shell entry (spec 10.4).
/// The buttons draw nothing; macOS and iPadOS list their shortcuts.
struct NavKeyShortcuts: View {
    let shell: Shell?
    let navigator: Navigator
    var open: ((NavItem) -> Void)?

    var body: some View {
        let keys = navKeys(shell)
        ZStack {
            ForEach(shell?.nav ?? [], id: \.path) { item in
                if let k = item.key, keys[k] == item.path, validPath(item.path), let c = k.first {
                    Button(item.label) { if let open, item.region == nil { open(item) } else { navigator.openNav(item) } }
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
    let shell: Shell?
    let navigator: Navigator
    var prefetcher: Prefetcher?
    /// Opens an entry; nil replaces the stack, as a `nav` entry does (spec 10.1).
    var open: ((String) -> Void)?
    /// VoiceOver focus, which comes back to an entry after the overlay page it opened closed (spec 10.2.3).
    @AccessibilityFocusState private var spoken: String?

    /// The path of item when it may be prefetched and is not the one shown.
    private func early(_ item: NavItem) -> String? {
        (item.prefetch == .intent || item.prefetch == .visible) && navigator.stack != [Screen(path: item.path)] ? item.path : nil
    }

    var body: some View {
        List {
            ForEach(groups, id: \.name) { group in
                Section {
                    ForEach(Array(group.items.enumerated()), id: \.offset) { _, item in
                        Button { if let open, item.region == nil { open(item.path) } else { navigator.openNav(item) } } label: {
                            Text(verbatim: item.label)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                                .modifier(PrefetchIntent(path: { early(item) },
                                    intent: { prefetcher?.prefetch($0) }, leave: { prefetcher?.cancel($0) }))
                        }
                        .buttonStyle(.plain)
                        // An entry that opens in a region is never the current screen (spec 10.2.3).
                        .listRowBackground(item.region == nil && base(item.path) == navigator.currentPath ? Color.accentColor.opacity(0.15) : nil)
                        .accessibilityFocused($spoken, equals: item.path)
                    }
                } header: {
                    if !group.name.isEmpty { Text(verbatim: group.name) }
                }
            }
        }
        .navigationTitle(Text(verbatim: shell?.title ?? ""))
        .onChange(of: navigator.focusReturn) { _, now in
            if case .nav(let path)? = now?.opener { spoken = path }
        }
    }

    private var groups: [(name: String, items: [NavItem])] {
        var out: [(name: String, items: [NavItem])] = []
        for item in shell?.nav ?? [] where validPath(item.path) {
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
