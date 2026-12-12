import Halyard
import SwiftUI

/// A main entry in a phone's tab bar (spec 10, 10.6). Its tab starts a
/// stack at its path.
public struct PhoneTab: Identifiable, Hashable, Sendable {
    public var id: String
    public var label: String
    /// An SF Symbol name.
    public var symbol: String
    /// The badge text; nil draws none.
    public var badge: String?
    /// The path the tab's stack starts at.
    public var path: String

    public init(id: String, label: String, symbol: String, badge: String? = nil, path: String) {
        self.id = id
        self.label = label
        self.symbol = symbol
        self.badge = badge
        self.path = path
    }
}

/// A quick action on the Home tab: an `open` action with weight `main` of
/// the menu page. It opens its path with its intent over the Home stack.
public struct PhoneAction: Identifiable, Hashable, Sendable {
    public var id: String
    public var label: String
    /// An SF Symbol name, or nil.
    public var symbol: String?
    public var path: String
    /// The action's navigation intent (spec 10.1), such as `task`.
    public var intent: String?

    public init(id: String, label: String, symbol: String? = nil, path: String, intent: String? = nil) {
        self.id = id
        self.label = label
        self.symbol = symbol
        self.path = path
        self.intent = intent
    }
}

/// One place of a switcher, such as a space.
public struct PhoneOption: Hashable, Sendable {
    public var label: String
    public var path: String
    public var selected: Bool

    public init(label: String, path: String, selected: Bool) {
        self.label = label
        self.path = path
        self.selected = selected
    }
}

/// A choice between places, shown in the title menu of the Home and Menu
/// tabs. Choosing an option starts every tab again in that place.
public struct PhoneSwitcher: Hashable, Sendable {
    public var options: [PhoneOption]

    public init(options: [PhoneOption]) {
        self.options = options
    }
}

/// What a phone's tab bar shows beside Home, Menu and Search (spec 10). The
/// main tabs are the main entries of the menu page (spec 10.6). The lens of
/// the menu page may report a `PhoneTabs` with `phoneTabs(_:)`: its
/// switcher and quick actions show, and the symbol and badge of each of its
/// `main` tabs apply to the main entry with the same path. Its `main` tabs
/// add no tab.
public struct PhoneTabs: Hashable, Sendable {
    /// The most main destinations a client honours.
    public static let maxMain = 3
    /// The most quick actions a client shows.
    public static let maxActions = 3

    public var main: [PhoneTab]
    public var switcher: PhoneSwitcher?
    public var actions: [PhoneAction]

    public init(main: [PhoneTab], switcher: PhoneSwitcher? = nil, actions: [PhoneAction] = []) {
        self.main = main
        self.switcher = switcher
        self.actions = actions
    }

    /// The parts a client uses: at most `maxMain` main destinations and
    /// `maxActions` quick actions with valid paths and distinct main paths,
    /// in order, and at most 50 switcher options with valid paths.
    var honoured: PhoneTabs {
        var t = self
        var seen: Set<String> = []
        t.main = Array(main.filter { validPath($0.path) && seen.insert($0.path).inserted }.prefix(Self.maxMain))
        t.actions = Array(actions.filter { validPath($0.path) }.prefix(Self.maxActions))
        t.switcher = switcher.map { PhoneSwitcher(options: Array($0.options.prefix(50).filter { validPath($0.path) })) }
        return t
    }
}

extension View {
    /// Adds to a phone's tab bar from the menu page (spec 10): the lens of
    /// the menu page calls it with what its page offers. See `PhoneTabs`.
    public func phoneTabs(_ tabs: PhoneTabs?) -> some View {
        modifier(PhoneTabsReport(tabs: tabs))
    }
}

private struct PhoneTabsReport: ViewModifier {
    @Environment(\.halyardPhoneTabs) private var report
    let tabs: PhoneTabs?

    func body(content: Content) -> some View {
        content.onChange(of: tabs, initial: true) { _, now in report?.take(now) }
    }
}

/// Takes the tabs the menu page's lens gives.
struct PhoneTabsSink {
    let take: (PhoneTabs?) -> Void
}

/// What the root screen of a phone's tab adds to its toolbar.
struct PhoneRoot {
    var switcher: PhoneSwitcher?
    /// Starts every tab again at a switcher option's path.
    var switchTo: (String) -> Void = { _ in }
    var actions: [PhoneAction] = []
    var act: (PhoneAction) -> Void = { _ in }
    var settings: (() -> Void)?
}

extension EnvironmentValues {
    /// True on the menu page a phone's Menu tab shows: it leaves out the
    /// switcher, which the title menu holds, and folds headed sections.
    @Entry public var halyardTabbed: Bool = false
    /// The name of the app at the head of the menu, when the menu page shows
    /// there, as in a sidebar; nil elsewhere. The menu page draws its
    /// decorations with it (spec 20.4). Where it is set, the client draws a
    /// lens's head (`Renderers.lens`, head) in place of the name, and the
    /// lens leaves that head out of the page.
    @Entry public var halyardMenuHead: String? = nil
    /// Takes the tabs the menu page's lens gives.
    @Entry var halyardPhoneTabs: PhoneTabsSink? = nil
    /// The chrome the root screen of a phone's tab adds.
    @Entry var halyardPhoneRoot: PhoneRoot? = nil
}

/// The title menu, quick actions and settings button of a tab's root screen on a phone.
struct PhoneRootChrome: ViewModifier {
    @Environment(\.halyardPhoneRoot) private var root
    @Environment(\.halyardStrings) private var s

    func body(content: Content) -> some View {
        #if os(iOS)
        if let root {
            content
                .modifier(TitleMenu(switcher: root.switcher, open: root.switchTo))
                .toolbar {
                    if let open = root.settings {
                        ToolbarItem(placement: .topBarLeading) {
                            Button(action: open) { Label(s(.settings), systemImage: "gearshape") }
                        }
                    }
                    if !root.actions.isEmpty {
                        ToolbarItem(placement: .primaryAction) {
                            Menu {
                                ForEach(root.actions) { a in
                                    Button { root.act(a) } label: {
                                        if let sym = a.symbol { Label(a.label, systemImage: sym) } else { Text(verbatim: a.label) }
                                    }
                                }
                            } label: {
                                Label(s(.add), systemImage: "plus")
                            }
                        }
                    }
                }
        } else {
            content
        }
        #else
        content
        #endif
    }
}

/// The switcher's options in the title menu. The title shows inline so the
/// menu stays in reach.
private struct TitleMenu: ViewModifier {
    let switcher: PhoneSwitcher?
    let open: (String) -> Void

    func body(content: Content) -> some View {
        #if os(iOS)
        if let sw = switcher, !sw.options.isEmpty {
            content
                .navigationBarTitleDisplayMode(.inline)
                .toolbarTitleMenu {
                    ForEach(sw.options, id: \.self) { o in
                        Button { open(o.path) } label: {
                            if o.selected { Label(o.label, systemImage: "checkmark") } else { Text(verbatim: o.label) }
                        }
                    }
                }
        } else {
            content
        }
        #else
        content
        #endif
    }
}

/// The stacks of a phone's tabs beside Home: one navigator per tab, made
/// when the tab first shows (spec 10).
@MainActor @Observable
final class PhoneStacks {
    /// The selected tab.
    var selected = PhoneStacks.home
    /// Counts the space switches, so a tab's views start afresh after one.
    private(set) var generation = 0
    /// The menu the Menu and main tabs follow: that of the Home tab's
    /// screen, once no unsaved edits keep the old one (spec 10).
    private(set) var menu: String?
    /// The last page of `menu`, for the main entries and keys.
    private(set) var menuPage: Page?
    /// What the lens of `menu` adds to the tabs.
    private(set) var provided: PhoneTabs?
    /// The one session of the page of `menu`: the hidden source follows its
    /// stream and the Menu tab shows it, so the page streams once.
    @ObservationIgnored private var session: (path: String, session: PageSession)?
    @ObservationIgnored private var navigators: [String: Navigator] = [:]
    @ObservationIgnored private let make: (Bool) -> Navigator

    static let home = "home"
    static let menu = "menu"
    static let search = "search"
    /// The key of a main destination's tab.
    static func mainKey(_ path: String) -> String { "main:" + path }

    init(make: @escaping (Bool) -> Navigator) { self.make = make }

    /// The navigator of the tab with key: made on first use, started at
    /// home (nil: the shell's home), or empty when rooted.
    func navigator(_ key: String, shell: Shell?, home: String?, rooted: Bool = false) -> Navigator {
        if let n = navigators[key] { return n }
        let n = make(rooted)
        if let shell { n.start(shell, home: home) }
        navigators[key] = n
        return n
    }

    /// The navigator of the tab with key, when it was made.
    func existing(_ key: String) -> Navigator? { navigators[key] }

    /// The navigators made so far.
    var all: [Navigator] { Array(navigators.values) }

    /// Forgets every tab's stack and selects Home, as a space switch does.
    func clear() {
        navigators = [:]
        selected = Self.home
        generation += 1
    }

    /// The Menu and main tabs follow menu: their stacks start afresh.
    func follow(_ menu: String?) {
        navigators = navigators.filter { !Self.isMenuTab($0.key) }
        self.menu = menu
        menuPage = nil
        provided = nil
        session = nil
    }

    /// The session of the menu page at path, made by make on first use.
    func menuSession(_ path: String, make: () -> PageSession) -> PageSession {
        if let s = session, s.path == path { return s.session }
        let s = make()
        session = (path, s)
        return s
    }

    /// Whether the Menu tab or a main tab holds unsaved edits.
    var menuTabsHoldEdits: Bool { navigators.contains { Self.isMenuTab($0.key) && $0.value.hasEdits } }

    private static func isMenuTab(_ key: String) -> Bool { key.hasPrefix(Self.menu) || key.hasPrefix("main:") }

    /// Records the page of the menu at path.
    func menuShown(_ page: Page, path: String) {
        guard path == menu else { return }
        if menuPage?.position != page.position { reportMenu(page) }
        menuPage = page
    }

    /// Records what the lens of the menu at path adds to the tabs.
    func lensTabs(_ tabs: PhoneTabs?, path: String) {
        if path == menu, let tabs { provided = tabs }
    }

    /// Forgets the stacks of tabs that went away. A stack with unsaved
    /// edits stays, so the edits come back with its tab and a space switch
    /// still asks about them.
    func keep(_ live: Set<String>) {
        navigators = navigators.filter { live.contains($0.key) || $0.value.hasEdits }
    }
}

#if os(iOS)
/// One tab's screen stack with its regions and its unsaved-edits question.
struct TabStack: View {
    @Environment(\.halyardStrings) private var s
    let host: Host
    /// The root view of a rooted stack.
    var root: AnyView?
    /// Adds the regions of the stack's top screen.
    let decorate: (Host, AnyView) -> AnyView

    var body: some View {
        let nav = host.navigator
        decorate(host, AnyView(ScreenStack(host: host, start: 0, root: root)))
            .confirmationDialog(s(.discardChanges),
                isPresented: Binding(get: { nav.pending != nil }, set: { if !$0 { nav.pending = nil } }),
                titleVisibility: .visible
            ) {
                Button(s(.discard), role: .destructive) { nav.confirmPending() }
                Button(s(.keepEditing), role: .cancel) { nav.pending = nil }
            }
    }
}

/// The root of a phone's Search tab: results of the shell's search page
/// for the typed text (spec 10.5). Choosing one opens it as a drill.
struct SearchRoot: View {
    let client: HalyardClient
    let shell: Shell?
    let text: String
    let open: (String) -> Void
    @State private var results: [SearchResult] = []

    var body: some View {
        List(Array(results.enumerated()), id: \.offset) { _, r in
            Button { open(r.path) } label: {
                VStack(alignment: .leading) {
                    Text(verbatim: r.label)
                    if let d = r.detail { Text(verbatim: d).font(.caption).foregroundStyle(.secondary) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .overlay {
            if results.isEmpty, searchPath(shell, query: text) != nil { ContentUnavailableView.search }
        }
        .task(id: text) {
            // Fetch the latest text after a pause of 200 ms; newer text cancels this fetch.
            guard let path = searchPath(shell, query: text) else {
                results = []
                return
            }
            try? await Task.sleep(for: .milliseconds(200))
            guard !Task.isCancelled else { return }
            let page = try? await client.page(path)
            guard !Task.isCancelled else { return }
            results = page.flatMap { try? Resolver($0) }?.searchResults() ?? []
        }
    }
}

/// A phone's layout (spec 10): Home, the main destinations, Menu and
/// Search, each with its own screen stack.
@available(iOS 18, *)
struct PhoneShell: View {
    @Environment(\.halyardStrings) private var s
    /// The Home tab's host, with the window's own navigator.
    let home: Host
    let shell: Shell?
    let tabs: PhoneTabs
    let stacks: PhoneStacks
    let settings: (() -> Void)?
    /// A host for another navigator.
    let host: (Navigator) -> Host
    let decorate: (Host, AnyView) -> AnyView
    @State private var query = ""
    /// A space switch that waits for the user to discard unsaved edits.
    @State private var switching: String?

    var body: some View {
        TabView(selection: Binding(get: { stacks.selected }, set: { select($0) })) {
            Tab(value: PhoneStacks.home) {
                TabStack(host: home, decorate: decorate)
                    .environment(\.halyardPhoneRoot, PhoneRoot(switcher: tabs.switcher, switchTo: switchSpace,
                        actions: tabs.actions, act: act))
            } label: {
                Label(s(.home), systemImage: "house")
            }
            ForEach(tabs.main) { t in
                Tab(value: PhoneStacks.mainKey(t.path)) {
                    TabStack(host: host(navigator(of: PhoneStacks.mainKey(t.path))), decorate: decorate)
                } label: {
                    Label { Text(verbatim: t.label) } icon: { Image(systemName: t.symbol) }
                }
                .badge(t.badge.map { Text(verbatim: $0) })
            }
            if hasMenu {
                Tab(value: PhoneStacks.menu) { menuTab } label: { Label(s(.menu), systemImage: "list.bullet") }
            }
            if hasSearch {
                Tab(value: PhoneStacks.search, role: .search) { searchTab }
            }
        }
        .confirmationDialog(s(.discardChanges),
            isPresented: Binding(get: { switching != nil }, set: { if !$0 { switching = nil } }),
            titleVisibility: .visible
        ) {
            Button(s(.discard), role: .destructive) {
                if let p = switching { switchSpace(p, force: true) }
            }
            Button(s(.keepEditing), role: .cancel) { switching = nil }
        }
        .id(stacks.generation)
        .onChange(of: liveKeys) { _, now in
            // A tab that went away takes its stack with it.
            stacks.keep(now)
            if !now.contains(stacks.selected), stacks.selected != PhoneStacks.home {
                stacks.selected = PhoneStacks.home
            }
        }
    }

    /// The navigator keys of the tabs beside Home.
    private var liveKeys: Set<String> {
        var keys = Set(tabs.main.map { PhoneStacks.mainKey($0.path) })
        keys.insert(menuKey)
        if hasSearch { keys.insert(PhoneStacks.search) }
        return keys
    }

    private var menuKey: String { stacks.menu.map { PhoneStacks.menu + ":" + $0 } ?? PhoneStacks.menu }

    private var hasMenu: Bool { stacks.menu != nil }
    private var hasSearch: Bool { searchPath(shell, query: "x") != nil }

    @ViewBuilder
    private var menuTab: some View {
        let root = PhoneRoot(switcher: tabs.switcher, switchTo: switchSpace, settings: settings)
        let nav = navigator(of: PhoneStacks.menu)
        let path = stacks.menu ?? ""
        // The menu page is the tab's root, the page of the hidden source's
        // session: it streams once. An entry pushes over it (spec 10, 10.6).
        let page = PageView(path: path, client: home.client, renderers: home.renderers, epoch: home.epoch,
            queue: home.queue, session: stacks.menuSession(path) { menuSession(home, path) }, watches: false,
            hooks: home.with(nav).prefetching(ScreenHooks(navigate: { n, _ in
                // Choosing an entry in the Menu tab pushes it in that tab (spec 10.6).
                if let to = n.to, !to.isEmpty { nav.open(to, intent: n.intent) }
            }, reset: { nav.open($0) })), onGone: { _ in })
            .id(path)
            .modifier(PhoneRootChrome())
            .environment(\.halyardPhoneRoot, root)
            // The menu marks the entry whose page shows above it.
            .environment(\.halyardCurrentPath, nav.stack.first.map { base($0.path) } ?? "")
            .environment(\.halyardCurrentEntry, currentEntry(stacks.menuPage, path: nav.stack.first.map { base($0.path) } ?? ""))
        TabStack(host: host(nav), root: AnyView(page), decorate: decorate)
            .environment(\.halyardTabbed, true)
    }

    private var searchTab: some View {
        let nav = navigator(of: PhoneStacks.search)
        return TabStack(host: host(nav), root: AnyView(
            SearchRoot(client: home.client, shell: shell, text: query, open: { nav.open($0) })
                .navigationTitle(Text(verbatim: s(.search)))), decorate: decorate)
            .searchable(text: $query)
    }

    /// Selects a tab. Choosing the selected tab again goes back to its root.
    private func select(_ id: String) {
        guard id == stacks.selected else {
            stacks.selected = id
            return
        }
        navigator(of: id).popToRoot()
    }

    /// The navigator of the tab with id.
    private func navigator(of id: String) -> Navigator {
        switch id {
        case PhoneStacks.home:
            return home.navigator
        case PhoneStacks.menu:
            return stacks.navigator(menuKey, shell: shell, home: nil, rooted: true)
        case PhoneStacks.search:
            return stacks.navigator(PhoneStacks.search, shell: shell, home: nil, rooted: true)
        default:
            return stacks.navigator(id, shell: shell, home: String(id.dropFirst(5)))
        }
    }

    /// Opens a quick action over the Home stack.
    private func act(_ a: PhoneAction) {
        let nav = home.navigator
        guard let top = nav.stack.last else { return }
        nav.apply(Nav(to: a.path, intent: a.intent), from: nav.stack.count - 1, path: top.path, gone: false)
    }

    /// Starts every tab again in the place at path: Home there, the others
    /// afresh. Asks first when a tab holds unsaved edits.
    private func switchSpace(_ path: String) { switchSpace(path, force: false) }

    private func switchSpace(_ path: String, force: Bool) {
        guard validPath(path) else { return }
        if !force, ([home.navigator] + stacks.all).contains(where: \.hasEdits) {
            switching = path
            return
        }
        switching = nil
        query = ""
        stacks.clear()
        home.navigator.reset(path, force: true)
        // Every tab's views start afresh, so no page stays on view.
        home.navigator.showNow()
        // Home's root is the new place too, so a dismiss of its bottom
        // screen stays there.
        if let shell { home.navigator.start(shell, home: path) }
    }
}
#endif
