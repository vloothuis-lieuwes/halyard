import Halyard
import SwiftUI

/// One tab of a phone's tab bar (spec 10). Choosing it replaces the whole
/// stack with its path, as a shell `nav` entry or a reset region does.
public struct PhoneTab: Identifiable, Hashable, Sendable {
    public var id: String
    public var label: String
    /// An SF Symbol name.
    public var symbol: String
    /// The badge text; nil draws none.
    public var badge: String?
    /// The tab is selected while the path of the bottom screen, without its
    /// query, equals prefix or starts with prefix and `/`.
    public var prefix: String
    /// The path choosing the tab opens.
    public var path: String

    public init(id: String, label: String, symbol: String, badge: String? = nil, prefix: String, path: String) {
        self.id = id
        self.label = label
        self.symbol = symbol
        self.badge = badge
        self.prefix = prefix
        self.path = path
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

/// A choice between places, shown in the title menu of root screens.
/// Choosing an option replaces the whole stack with its path.
public struct PhoneSwitcher: Hashable, Sendable {
    public var options: [PhoneOption]

    public init(options: [PhoneOption]) {
        self.options = options
    }
}

/// The tab bar a leading region's page gives a phone.
public struct PhoneTabs: Hashable, Sendable {
    public var tabs: [PhoneTab]
    /// A More tab shows the region's page, which lists the other entries.
    public var more: Bool
    public var switcher: PhoneSwitcher?

    public init(tabs: [PhoneTab], more: Bool, switcher: PhoneSwitcher? = nil) {
        self.tabs = tabs
        self.more = more
        self.switcher = switcher
    }

    /// The tabs and whether a More tab is needed (spec 10): when every entry
    /// is a candidate and there are at most 5, all are tabs. Otherwise the
    /// first 4 primary entries are tabs and More lists the rest.
    public static func rule<T>(primary: [T], candidates: [T], total: Int) -> (tabs: [T], more: Bool) {
        if total <= 5, candidates.count == total { return (candidates, false) }
        let tabs = Array(primary.prefix(4))
        return (tabs, total > tabs.count)
    }
}

/// Whether path equals prefix or lies under it.
func underPrefix(_ path: String, _ prefix: String) -> Bool {
    !prefix.isEmpty && (path == prefix || path.hasPrefix(prefix.hasSuffix("/") ? prefix : prefix + "/"))
}

/// The tab the bottom screen's path selects: the longest matching prefix, then the first.
func phoneSelection(_ tabs: [PhoneTab], bottom: String) -> String? {
    var best: PhoneTab?
    for t in tabs where underPrefix(bottom, t.prefix) {
        if best == nil || t.prefix.count > best!.prefix.count { best = t }
    }
    return best?.id
}

/// The shell `nav` as tabs (spec 10): the entries of the first group are
/// the primary ones. Nil when there are none.
@MainActor
func shellTabs(_ shell: Shell?) -> PhoneTabs? {
    let items = (shell?.nav ?? []).filter { validPath($0.path) }
    guard let first = items.first else { return nil }
    let primary = items.filter { $0.group == first.group }
    let (chosen, more) = PhoneTabs.rule(primary: primary, candidates: items, total: items.count)
    let tabs = chosen.enumerated().map { i, item in
        PhoneTab(id: item.path, label: item.label, symbol: "\(i + 1).circle", prefix: base(item.path), path: item.path)
    }
    return PhoneTabs(tabs: tabs, more: more)
}

extension View {
    /// Gives a phone's tab bar from a leading region's page: a lens of a
    /// region type registered with `tabs` calls it with what its page offers.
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

/// Takes the tabs a region's page gives.
struct PhoneTabsSink {
    let take: (PhoneTabs?) -> Void
}

/// The root chrome of a phone's tab bar: the switcher and the settings button.
struct PhoneRoot {
    var switcher: PhoneSwitcher?
    /// Replaces the stack with a path.
    var open: (String) -> Void
    var settings: (() -> Void)?
    /// There is a More tab: its list holds the settings button, else root screens do.
    var more: Bool
}

extension EnvironmentValues {
    /// True on the page a phone's More tab shows: it leaves out the entries
    /// that are tabs and the switcher, which the title menu holds.
    @Entry public var halyardTabbed: Bool = false
    /// Takes the tabs a region's page gives.
    @Entry var halyardPhoneTabs: PhoneTabsSink? = nil
    /// The chrome a root screen of a phone's tab bar adds.
    @Entry var halyardPhoneRoot: PhoneRoot? = nil
}

/// The title menu and settings button of a root screen on a phone.
struct PhoneRootChrome: ViewModifier {
    @Environment(\.halyardPhoneRoot) private var root
    @Environment(\.halyardStrings) private var s
    /// The chrome goes on the More list, not on a root screen.
    var moreList = false

    func body(content: Content) -> some View {
        #if os(iOS)
        if let root {
            content
                .modifier(TitleMenu(switcher: root.switcher, open: root.open))
                .toolbar {
                    if root.more == moreList, let open = root.settings {
                        ToolbarItem(placement: .topBarLeading) {
                            Button(action: open) { Label(s(.settings), systemImage: "gearshape") }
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

/// The switcher's options in the title menu.
private struct TitleMenu: ViewModifier {
    let switcher: PhoneSwitcher?
    let open: (String) -> Void

    func body(content: Content) -> some View {
        if let sw = switcher, !sw.options.isEmpty {
            content.toolbarTitleMenu {
                ForEach(sw.options, id: \.self) { o in
                    Button { open(o.path) } label: {
                        if o.selected { Label(o.label, systemImage: "checkmark") } else { Text(verbatim: o.label) }
                    }
                }
            }
        } else {
            content
        }
    }
}

#if os(iOS)
/// A phone's layout: a tab bar whose selected tab shows the screen stack. The
/// More tab shows the region's page; a page chosen there is pushed over it.
@available(iOS 18, *)
struct PhoneShell: View {
    @Environment(\.halyardStrings) private var s
    let host: Host
    let tabs: PhoneTabs
    let settings: (() -> Void)?
    /// The More list.
    let more: AnyView
    /// Adds the regions that go with a screen stack.
    let decorate: (AnyView) -> AnyView
    /// The More list shows instead of the stack.
    @State private var moreList = false
    /// The user asked for the More list while edits are unsaved.
    @State private var asking = false

    private static let moreID = "\u{0}more"

    var body: some View {
        let nav = host.navigator
        let found = phoneSelection(tabs.tabs, bottom: base(nav.stack.first?.path ?? ""))
        let selected = moreList ? Self.moreID : found ?? (tabs.more ? Self.moreID : tabs.tabs.first?.id ?? Self.moreID)
        TabView(selection: Binding(get: { selected }, set: { id in
            if id == Self.moreID {
                showMoreList()
            } else if let t = tabs.tabs.first(where: { $0.id == id }) {
                moreList = false
                nav.reset(t.path)
            }
        })) {
            ForEach(tabs.tabs) { t in
                Tab(value: t.id) {
                    if selected == t.id { decorate(AnyView(ScreenStack(host: host, start: 0))) }
                } label: {
                    Label { Text(verbatim: t.label) } icon: { Image(systemName: t.symbol) }
                }
                .badge(t.badge.map { Text(verbatim: $0) })
            }
            if tabs.more {
                Tab(value: Self.moreID) {
                    if selected == Self.moreID {
                        decorate(AnyView(ScreenStack(host: host, start: 0,
                            root: AnyView(more.modifier(PhoneRootChrome(moreList: true)).navigationBarTitleDisplayMode(.inline)), rootShown: moreList, back: showMoreList)))
                    }
                } label: {
                    Label(s(.more), systemImage: "ellipsis")
                }
            }
        }
        .tabViewStyle(.sidebarAdaptable)
        .environment(\.halyardPhoneRoot, PhoneRoot(switcher: tabs.switcher, open: { nav.reset($0) }, settings: settings, more: tabs.more))
        .onChange(of: nav.resets) { moreList = false }
        .confirmationDialog(s(.discardChanges), isPresented: $asking, titleVisibility: .visible) {
            Button(s(.discard), role: .destructive) {
                nav.forgetEdits()
                moreList = true
            }
            Button(s(.keepEditing), role: .cancel) {}
        }
    }

    /// Shows the More list. The stack's pages leave the window, so unsaved
    /// edits are lost: ask first.
    private func showMoreList() {
        if host.navigator.hasEdits { asking = true } else { moreList = true }
    }
}
#endif
