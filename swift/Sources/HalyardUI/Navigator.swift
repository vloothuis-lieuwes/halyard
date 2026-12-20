import Halyard
import SwiftUI

/// The screen stack (spec 10.1) and the regions (spec 10.2) of one window.
///
/// The stack is oldest first. A `task` entry and the entries after it show
/// in a sheet. Navigation of a page acts only while that page is the top
/// screen, so a late outcome cannot move a user who has moved on.
@MainActor @Observable
public final class Navigator {
    public private(set) var stack: [Screen] = [] {
        didSet {
            pruneCreates()
            followAnchor(oldValue)
            follow()
        }
    }
    /// The stack on view. It is `stack`, except while the page of a new top
    /// screen loads: the screens on view before stay, inert, so a quick load
    /// shows no loading state (spec 10.1, 10.2.4). A change that only adds
    /// screens, a drill or a task, waits at most `LoadingSign.delay` and then
    /// shows its screen as it loads. Any other change waits for the page,
    /// with a progress bar after the delay.
    public private(set) var onView: [Screen] = []
    /// The change of the stack that waits for its top screen's page, if any.
    private(set) var arriving: Arriving?
    /// Starts loading the page of the screen about to show at index with
    /// path, and calls `arrived` when it has something to show. Nil shows
    /// every screen at once. Set by the app.
    @ObservationIgnored var preload: ((_ index: Int, _ path: String) -> Void)?
    /// Waits for the loading delay. Tests replace it.
    @ObservationIgnored var sleep: @MainActor (Duration) async -> Void = { try? await Task.sleep(for: $0) }
    @ObservationIgnored private var arrivals = 0
    /// The renewals of the screens on view, while a change waits.
    @ObservationIgnored private var renewalsOnView: [Int: Int] = [:]
    /// Pending creates (spec 6.5.2), by the stack index of the screen whose
    /// relation input opened them.
    private(set) var creates: [Int: PendingCreate] = [:]
    /// The new item of a create, waiting for the screen at its index to set
    /// its input (spec 6.5.2).
    private(set) var choices: [Int: DeliveredChoice] = [:]
    private var choiceToken = 0
    /// The shell's home path, the bottom of the stack after a full dismiss.
    public private(set) var home: String = "/"
    /// The shell, for its default regions.
    public private(set) var shell: Shell?
    /// The regions of the top screen that the client draws, kept while the top screen loads.
    public private(set) var regions: [Region] = []
    /// The region stack of each region in `regions` (spec 10.2.3).
    public private(set) var regionStacks: RegionStacks = [:] {
        didSet { alignOpeners() }
    }
    /// The opener of each page of each region stack, by the same index
    /// (spec 10.2.3, toggle). Nil for a page without one. A change of the
    /// stacks that names no openers keeps those of the pages that stay at
    /// their index, which covers closes, cuts and updates in place.
    @ObservationIgnored private(set) var regionOpeners: [String: [RegionOpener?]] = [:]
    /// The openers and focus of a region change that waits for the user to
    /// confirm discarding edits.
    @ObservationIgnored private var pendingRegion: (openers: [String: [RegionOpener?]]?, focus: RegionOpener?)?
    /// The opener whose control gets focus back after the user closed an
    /// overlay page (spec 10.2.3, focus after a close). The token tells two
    /// returns apart.
    private(set) var focusReturn: FocusReturn?
    /// The last opener that opened a page, and when, so the second click of
    /// a double click does not close it again (spec 10.2.3, toggle).
    @ObservationIgnored private var lastOpen: (opener: RegionOpener, at: ContinuousClock.Instant)?
    /// The clock of `lastOpen`. Tests replace it.
    @ObservationIgnored var now: () -> ContinuousClock.Instant = { .now }
    /// Regions whose own path the server refused (spec 10.2.6); empty until the regions change.
    private(set) var regionGone: Set<String> = []
    /// Regions whose shown page holds unsaved edits.
    private(set) var regionDirty: Set<String> = []
    /// How often each region's page was chosen again from a menu entry; a
    /// change draws the page anew, which fetches it (spec 10.2.3).
    private(set) var regionReloads: [String: Int] = [:]
    /// A change that waits for the user to confirm discarding unsaved edits.
    var pending: PendingChange?
    /// The regions each screen's page declared, by stack index.
    private var declared: [Int: [Region]] = [:]
    private var destinations: [Int: [String: [String]]] = [:]

    func adjacent(_ region: Region) -> (previous: String?, next: String?)? {
        guard regionDepth(region.id) == 0, let current = regionPath(region),
              let paths = destinations[stack.count - 1]?[region.id], paths.count > 1,
              let i = paths.firstIndex(of: current) else { return nil }
        return (i > 0 ? paths[i - 1] : nil, i + 1 < paths.count ? paths[i + 1] : nil)
    }

    private func rowDestinations(_ page: Page) -> [String: [String]] {
        guard let r = try? Resolver(page) else { return [:] }
        var result: [String: [String]] = [:]
        var seen: [String: Set<String>] = [:]
        for block in page.blocks {
            for a in r.blockActions(block.id) where a.kind == "open" && a.intent != "task" && a.confirm == nil && a.form == nil {
                guard let id = a.region, let to = r.fill(a, subject: block.id),
                      seen[id, default: []].insert(to).inserted else { continue }
                result[id, default: []].append(to)
            }
        }
        return result
    }
    /// The menu of each screen whose page showed, by stack index; "" for none (spec 10.6).
    private var declaredMenu: [Int: String] = [:]
    /// The menu of the top screen (spec 10.6), kept while the top screen
    /// loads. Nil when it has none.
    public private(set) var menu: String?
    /// The path an update in place gave the menu page, until the menu changes (spec 10.6).
    private(set) var menuInPlace: String?
    /// The menu page failed; it shows the problem with a way to try again (spec 10.6).
    private(set) var menuProblem: Problem?
    /// How often the menu page was fetched again; a change draws it anew.
    private(set) var menuReloads = 0
    /// The last page the menu showed, for its keys and main entries.
    private(set) var menuPage: Page?
    /// Whether the client draws a region entry. Set by the app from its renderers.
    @ObservationIgnored var accepts: (Region) -> Bool = { _ in true }
    /// The navigation rule of a region type (spec 10.2.5); nil resets.
    @ObservationIgnored var rule: (String) -> String? = { _ in nil }
    /// How many top pages of its region stack a region type shows (spec 10.2.3).
    @ObservationIgnored var pages: (String) -> Int = { _ in 1 }
    /// Whether a region type is transient (spec 10.2.4).
    @ObservationIgnored var transient: (String) -> Bool = { _ in false }
    /// Whether a region type is an `overlay` (spec 10.2): its pages toggle
    /// with their opener and give focus back when the user closes them.
    @ObservationIgnored var overlay: (String) -> Bool = { _ in false }
    /// Set while a navigation with intent `replace` changes the stack, which
    /// may be an update in place that keeps transient regions (spec 10.2.4).
    @ObservationIgnored private var replacing = false

    /// A reset that waits for the user to confirm, kept for callers that only reset.
    var pendingReset: String? {
        if case .reset(let p)? = pending { p } else { nil }
    }
    /// Screens with unsaved edits, by stack index.
    private(set) var dirty: Set<Int> = []
    /// Screens whose page went away while a screen covered them, by stack
    /// index. Each is dismissed once it is revealed (spec 10.1).
    private var goneCovered: [Int: Screen] = [:]
    /// How often the screen at each stack index was loaded anew in place, as
    /// when an outcome replaces a gone page with itself. Part of its view identity.
    private(set) var renewals: [Int: Int] = [:] {
        didSet { if arriving == nil { renewalsOnView = renewals } }
    }
    /// The top screen whose page went away, which leaves the way back does:
    /// its view dismisses itself. A path change made from outside does not
    /// pop a screen in a collapsed split view, whose stack root is out of the window.
    private(set) var leaving: Int?
    /// Bumped when the stack is replaced from the side, so a compact split view shows the detail.
    private(set) var resets = 0
    /// For a screen opened from an item with a match key: the zoom source it opens from, by stack index.
    private(set) var moves: [Int: MoveID] = [:]
    /// What each screen prefetched, by stack index (spec 10.3).
    @ObservationIgnored private var prefetched: [Int: PrefetchBudget] = [:]
    /// The zoom source of the next push, set by the page that is about to navigate.
    var nextMove: MoveID?

    /// A rooted stack may be empty: its root is a view, not a page, such as
    /// the search of a phone's Search tab. Back from its bottom screen shows the root.
    let rooted: Bool

    public init() { rooted = false }

    init(rooted: Bool) { self.rooted = rooted }

    /// Starts from the shell: the stack is its home. With home, the stack
    /// starts there instead, as a phone's tab does (spec 10). A rooted stack
    /// starts empty.
    public func start(_ shell: Shell, home: String? = nil) {
        if rooted {
            self.home = ""
        } else if let home, validPath(home) {
            self.home = home
        } else {
            self.home = shell.home.flatMap { validPath($0) ? $0 : nil } ?? "/"
        }
        self.shell = shell
        if stack.isEmpty, !rooted { stack = [Screen(path: self.home)] }
        if declared.isEmpty { setRegions(regionsOf(nil, shell)) }
        // The first screen's page and the shell's menu load at once (spec 10.6, startup).
        if let m = shell.menu, !validPath(m) { log.error("shell menu breaks the path rules") }
        if declaredMenu.isEmpty { setMenu(menuOf(shell, nil)) }
    }

    /// The path of the top screen without its query, for marking sidebar entries.
    public var currentPath: String { stack.last.map { base($0.path) } ?? "" }

    /// The index of the anchor: the last entry of the stack that is not a
    /// task (spec 10.2.4). The menu follows it (spec 10.6).
    var anchorIndex: Int? { stack.lastIndex { $0.intent != "task" } }

    /// The path of the anchor without its query, for marking the menu's current entry (spec 10.6).
    public var anchorPath: String { anchorIndex.map { base(stack[$0].path) } ?? "" }

    /// Opens to, a create entry of relation input id on the screen at index
    /// with path, as a task, and remembers it as that screen's pending create
    /// (spec 6.5.2). A newer create of the screen replaces it.
    func openCreate(_ to: String, input id: ID, from index: Int, path: String) {
        guard index == stack.count - 1, stack[index].path == path else { return }
        apply(Nav(to: to, intent: "task"), from: index, path: path, gone: false)
        guard stack.count == index + 2 else { return }
        creates[index] = PendingCreate(input: id, entry: index + 1, screen: stack[index + 1])
    }

    /// The screen at index took its delivered choice.
    func takeChoice(_ index: Int) { choices[index] = nil }

    /// Drops pending creates whose screen or create entry left the stack, and
    /// choices for screens that left.
    private func pruneCreates() {
        creates = creates.filter { o, c in
            o < stack.count && c.entry < stack.count && stack[c.entry] == c.screen
        }
        choices = choices.filter { $0.key < stack.count }
    }

    /// Applies the navigation of the page at index with path. With choice,
    /// the outcome's new item goes to the input of a pending create when the
    /// navigation removes its create entry and its screen is the top again
    /// (spec 6.5.2).
    func apply(_ n: Nav, from index: Int, path: String, gone: Bool, choice: Choice? = nil) {
        guard index == stack.count - 1, stack[index].path == path else { return }
        // The submit came from the create entry or a screen above it; a
        // create page may open a create of its own, and the innermost wins.
        let create = choice == nil ? nil : creates.filter { $0.value.entry <= index }.max { $0.value.entry < $1.value.entry }
        var n = n
        // A page that is gone leaves the history instead of staying under the next one.
        if gone, n.dismiss != true, n.intent == nil || n.intent == "drill" { n.intent = "replace" }
        let old = stack
        replacing = n.intent == "replace"
        stack = navigate(stack, n, home: home)
        replacing = false
        // A dismiss of a rooted stack's last screen shows its root.
        if rooted { stack.removeAll { $0.path.isEmpty } }
        // Navigation to a screen whose page went away loads it anew there.
        let top = stack.count - 1
        if n.to?.isEmpty == false, let was = goneCovered[top], was == stack[top] {
            goneCovered[top] = nil
            renewals[top, default: 0] += 1
        }
        // A screen keeps its unsaved mark only while the same entry stays.
        dirty = dirty.filter { $0 < stack.count && $0 < old.count && stack[$0] == old[$0] }
        moves = moves.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        // Only a push zooms: a task shows in a sheet, whose presenter has no zoom source.
        if let move = nextMove, stack.count == old.count + 1, Array(stack.dropLast()) == old,
            stack.last?.intent != "task"
        {
            moves[stack.count - 1] = move
        }
        nextMove = nil
        // A screen replaced in place stays the same entry, with its budget.
        prefetched = prefetched.filter {
            $0.key < stack.count && $0.key < old.count
                && (stack[$0.key] == old[$0.key] || (n.intent == "replace" && stack.count == old.count))
        }
        stackChanged(from: old)
        if let create, let choice, stack.count == create.key + 1, stack[create.key] == old[create.key] {
            choiceToken += 1
            choices[create.key] = DeliveredChoice(input: create.value.input, choice: choice, token: choiceToken)
        }
    }

    /// Replaces the whole stack with path, as a menu entry, a region page or
    /// a switch does. Asks first when a screen holds unsaved edits.
    public func reset(_ path: String, force: Bool = false) {
        guard validPath(path) else { return }
        // A transient region closes with the screen, so its edits count too (spec 10.2.4).
        if !force, !dirty.isEmpty || regions.contains(where: { transient($0.type) && regionDirty.contains($0.id) }) {
            pending = .reset(path)
            return
        }
        pending = nil
        dirty = []
        creates = [:]
        choices = [:]
        moves = [:]
        declared = [:]
        destinations = [:]
        declaredMenu = [:]
        prefetched = [:]
        goneCovered = [:]
        leaving = nil
        stack = [Screen(path: path)]
        renewals = [:]
        resets += 1
    }

    /// Applies the waiting change after the user agreed to discard edits.
    func confirmPending() {
        switch pending {
        case .reset(let p)?: reset(p, force: true)
        case .regions(let s)?:
            let extra = pendingRegion
            setStacks(s, openers: extra?.openers, focus: extra?.focus, force: true)
        case .root?:
            pending = nil
            truncate(to: rooted ? 0 : 1)
        case nil: break
        }
    }

    /// Goes back to the stack's root, as tapping a phone's selected tab
    /// does. Asks first when a screen it closes holds unsaved edits.
    func popToRoot() {
        let keep = rooted ? 0 : 1
        guard stack.count > keep else { return }
        if dirty.contains(where: { $0 >= keep }) {
            pending = .root
            return
        }
        truncate(to: keep)
    }

    /// Opens path over the top screen as a drill, from outside any page,
    /// as a phone's menu or search does (spec 10.1).
    func open(_ path: String, intent: String? = nil) {
        guard validPath(path) else { return }
        let old = stack
        stack = navigate(stack, Nav(to: path, intent: intent == "task" ? "task" : nil), home: home)
        prefetched = prefetched.filter { $0.key < old.count }
        stackChanged(from: old)
    }

    /// Keeps a stack change's marks only for entries that stay.
    private func stackChanged(from old: [Screen]) {
        destinations = destinations.filter { declared[$0.key] != nil && $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        declared = declared.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        declaredMenu = declaredMenu.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        goneCovered = goneCovered.filter { $0.key < stack.count && stack[$0.key] == $0.value }
        renewals = renewals.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        if let l = leaving, l >= stack.count || l >= old.count || stack[l] != old[l] { leaving = nil }
        // A revealed screen whose page went away is dismissed as well (spec 10.1).
        // Under a task it waits until the sheet is gone: a screen that is
        // still dismissing its sheet does not pop.
        // The menu follows the anchor; while its page loads the menu stays (spec 10.6).
        if let a = anchorIndex, let m = declaredMenu[a] { setMenu(m.isEmpty ? nil : m) }
        let top = stack.count - 1
        if top > 0, goneCovered[top] != nil {
            if old.count > top + 1, old[top + 1].intent == "task" { return }
            settleGone()
            return
        }
        if let top = declared[top] { setRegions(top) }
    }

    // MARK: Regions (spec 10.2)

    /// The page a region shows: the top of its region stack, else its own
    /// path unless the server refused it. Nil when it shows nothing.
    public func regionPath(_ r: Region) -> String? {
        if let top = regionStacks[r.id]?.last { return top }
        return regionGone.contains(r.id) ? nil : r.path
    }

    /// The depth of the shown page of region id: its index in the region stack, or -1 for its own path.
    func regionDepth(_ id: String) -> Int { (regionStacks[id]?.count ?? 0) - 1 }

    /// The new regions of the top screen: matching regions keep their stacks (spec 10.2.4).
    private func setRegions(_ next: [Region]) {
        let next = next.filter(accepts)
        guard next != regions || regionStacks.count != next.count else { return }
        let stacks = regionKeep(regions, next, regionStacks)
        let kept = Set(next.filter { r in regions.contains { $0.id == r.id && $0.type == r.type && $0.path == r.path } }.map(\.id))
        regionGone = regionGone.intersection(kept)
        regionDirty = regionDirty.intersection(kept)
        regions = next
        regionStacks = stacks
    }

    /// Replaces the region stacks, with the openers of their pages when
    /// given. Asks first when a region whose shown page holds unsaved edits
    /// would show another page (spec 10.2.5). With focus, the control of
    /// that opener gets focus back once the change applies.
    private func setStacks(_ next: RegionStacks, openers: [String: [RegionOpener?]]? = nil,
        focus: RegionOpener? = nil, force: Bool = false)
    {
        let changed = regions.filter { regionStacks[$0.id] != next[$0.id] }.map(\.id)
        if !force, changed.contains(where: regionDirty.contains) {
            pending = .regions(next)
            pendingRegion = (openers, focus)
            return
        }
        if case .regions? = pending { pending = nil }
        pendingRegion = nil
        regionDirty.subtract(changed)
        if let openers { regionOpeners = openers }
        regionStacks = next
        if let focus { focusReturn = FocusReturn(opener: focus, token: (focusReturn?.token ?? 0) + 1) }
    }

    /// Keeps one opener per page of each region stack: the openers of pages
    /// that left go, and a page without a known opener has none.
    private func alignOpeners() {
        var out: [String: [RegionOpener?]] = [:]
        for (id, st) in regionStacks {
            let o = Array((regionOpeners[id] ?? []).prefix(st.count))
            out[id] = o + Array(repeating: nil, count: st.count - o.count)
        }
        regionOpeners = out
    }

    /// Whether region id is drawn as an overlay.
    private func isOverlay(_ id: String) -> Bool {
        regions.first { $0.id == id }.map { overlay($0.type) } ?? false
    }

    /// Applies the toggle rule of an overlay region (spec 10.2.3): when
    /// opener pushed a page that is still in region id's stack, closes that
    /// page and the pages above it. The second activation of a double click
    /// does nothing. Nil when the activation opens its page as usual.
    private func toggled(_ id: String, _ opener: RegionOpener) -> Bool? {
        guard isOverlay(id) else { return nil }
        if let last = lastOpen, last.opener == opener, last.at.duration(to: now()) < doubleClick { return true }
        guard let at = regionOpeners[id]?.firstIndex(where: { $0?.matches(opener) == true }) else { return nil }
        lastOpen = nil
        closeRegion(id, from: at, returnFocus: true)
        return true
    }

    /// Opens path in region id after the user's activation of opener, from
    /// region from (nil: a screen) at depth in its stack (nil: the top).
    /// False when the screen has no such region (spec 10.2.3). In an overlay
    /// region, activating the opener of a page in its stack again closes
    /// that page instead.
    func openRegion(_ id: String, _ path: String, from: String?, depth: Int? = nil, opener: RegionOpener? = nil) -> Bool {
        var a = Action(id: "open", kind: "open", label: "", scope: Scope(level: "page"), to: path)
        a.region = id
        guard let next = regionOpen(regions, regionStacks, from: from, a, depth: depth) else { return false }
        if let opener, let done = toggled(id, opener) { return done }
        lastOpen = opener.map { ($0, now()) }
        if next != regionStacks { setStacks(next, openers: openersAfterOpen(id, path, from: from, depth: depth, opener)) }
        return true
    }

    /// The openers after opening path in region id, as `regionOpen` changes
    /// its stack: a push takes opener, an update in place keeps the page's own.
    private func openersAfterOpen(_ id: String, _ path: String, from: String?, depth: Int?, _ opener: RegionOpener?) -> [String: [RegionOpener?]] {
        var out = regionOpeners
        guard from == id else {
            out[id] = [opener]
            return out
        }
        let st = regionStacks[id] ?? []
        let at = min(depth ?? st.count - 1, st.count - 1)
        let shown = at >= 0 ? st[at] : regions.first { $0.id == id }?.path
        if let shown, samePage(shown, path) {
            // The region's own path has no opener, so its update has none either.
            if at < 0 { out[id] = [nil] }
        } else {
            out[id] = Array((out[id] ?? []).prefix(at + 1)) + [opener]
        }
        return out
    }

    /// Updates the page at depth of region id in place with to, the same
    /// page with another query (spec 10.2.3). False when to is not in place.
    /// What the user typed carries over, so it asks nothing.
    func inPlace(_ id: String, _ to: String, depth: Int) -> Bool {
        guard let next = regionInPlace(regions, regionStacks, from: id, to: to, depth: depth) else { return false }
        if next != regionStacks { setStacks(next, force: true) }
        return true
    }

    /// The pages region r shows with their depth in its region stack, older
    /// first: the top one, and the one below it when its type shows 2 and
    /// wide is true (spec 10.2.3). Depth -1 is the region's own path.
    func regionPages(_ r: Region, wide: Bool = true) -> [(depth: Int, path: String)] {
        let st = regionStacks[r.id] ?? []
        if wide, pages(r.type) >= 2, st.count >= 2 { return [(st.count - 2, st[st.count - 2]), (st.count - 1, st[st.count - 1])] }
        guard let path = regionPath(r) else { return [] }
        return [(st.count - 1, path)]
    }

    /// Whether region id shows path at depth of its region stack.
    private func regionShows(_ id: String, depth: Int, path: String) -> Bool {
        guard let r = regions.first(where: { $0.id == id }) else { return false }
        let st = regionStacks[id] ?? []
        if depth < 0 { return st.isEmpty && regionPath(r) == path }
        return depth < st.count && st[depth] == path && depth >= st.count - max(pages(r.type), 1)
    }

    /// Starts transient regions again when the last entry of the stack that
    /// is not a task becomes another entry (spec 10.2.4). An update in place
    /// keeps them.
    private func followAnchor(_ old: [Screen]) {
        func anchor(_ s: [Screen]) -> (Int, Screen)? {
            s.lastIndex { $0.intent != "task" }.map { ($0, s[$0]) }
        }
        guard let a = anchor(old) else { return }
        let b = anchor(stack)
        if let b, b.0 == a.0, b.1 == a.1 { return }
        if replacing, let b, b.0 == a.0, samePage(a.1.path, b.1.path) { return }
        for r in regions where transient(r.type) {
            if regionStacks[r.id]?.isEmpty == false { regionStacks[r.id] = [] }
            regionGone.remove(r.id)
            regionDirty.remove(r.id)
        }
    }

    /// Opens menu entry e as choosing it does (spec 10.6, choosing an
    /// entry): in its entry action's region when the current screen has it
    /// and no task is on top; else as a task when its intent is `task`; else
    /// as a new stack. Choosing the one screen the stack holds fetches it again.
    public func openMenuEntry(_ e: MenuEntry) {
        // A path of the menu page itself with another query updates it in place.
        if let m = menuPath, menuInPlace(e.path, from: m) { return }
        if openEntry(e.path, region: e.action.region) { return }
        if e.action.intent == "task", let top = stack.last {
            apply(Nav(to: e.path, intent: "task"), from: stack.count - 1, path: top.path, gone: false)
            return
        }
        resetOrReload(e.path)
    }

    /// Replaces the stack with path; when it holds only that screen, draws
    /// that screen anew, which fetches it, unless it holds unsaved edits.
    private func resetOrReload(_ path: String) {
        if !rooted, stack == [Screen(path: path)] {
            if dirty.isEmpty { renewals[0, default: 0] += 1 }
            return
        }
        reset(path)
    }

    /// Opens path in region id for a menu entry that names it (spec 10.6).
    /// False when the screen has no such region or a task is on top: the
    /// caller then opens path as a screen. Choosing the page the region
    /// shows again draws it anew, which fetches it, unless it holds unsaved
    /// edits. In an overlay region it closes the entry's page instead (spec
    /// 10.2.3, toggle).
    func openEntry(_ path: String, region id: String?) -> Bool {
        guard let id, !id.isEmpty else { return false }
        var a = Action(id: "", kind: "open", label: "", scope: Scope(level: "block"), to: path)
        a.region = id
        let entry = MenuEntry(id: "", label: "", path: path, action: a)
        guard let next = menuOpen(regions, regionStacks, entry, task: stack.last?.intent == "task") else { return false }
        let opener = RegionOpener.menu(path: path)
        if let done = toggled(id, opener) { return done }
        lastOpen = (opener, now())
        if next == regionStacks {
            if !regionDirty.contains(id) { regionReloads[id, default: 0] += 1 }
        } else {
            var openers = regionOpeners
            openers[id] = [opener]
            setStacks(next, openers: openers)
        }
        return true
    }

    // MARK: Menu (spec 10.6)

    /// The page the menu shows: the menu of the top screen, or the path an
    /// update in place gave it. Nil when the screen has no menu.
    public var menuPath: String? { menu.map { menuInPlace ?? $0 } }

    /// The menu of the top screen changes. The same path keeps the menu page
    /// and its stream; another starts afresh.
    private func setMenu(_ m: String?) {
        guard m != menu else { return }
        menu = m
        menuInPlace = nil
        menuProblem = nil
        menuPage = nil
    }

    /// Records the page the menu shows at path.
    func menuShown(_ page: Page, path: String) {
        guard path == menuPath else { return }
        if menuPage?.position != page.position { reportMenu(page) }
        menuPage = page
        menuProblem = nil
    }

    /// The menu page at path failed (spec 10.6): it shows the problem with a
    /// way to try again. The screen stays.
    func menuGone(_ problem: Problem, path: String) {
        guard path == menuPath else { return }
        menuProblem = problem
    }

    /// Fetches the menu page again after it failed.
    func retryMenu() {
        menuProblem = nil
        menuReloads += 1
    }

    /// Updates the menu page in place with to, the same page with another
    /// query (spec 10.6, 10.2.3), until the menu of the screen changes.
    /// False when to is another page.
    func menuInPlace(_ to: String, from path: String) -> Bool {
        guard path == menuPath, validPath(to), to != path, samePage(path, to) else { return false }
        menuInPlace = to
        menuPage = nil
        return true
    }

    /// Applies navigation n of the menu page at path (spec 10.6): it resets
    /// the screen stack, unless its intent is `task`. A dismiss closes
    /// nothing. Applies only while the menu shows path.
    func applyMenu(_ n: Nav, path: String) {
        guard path == menuPath, let to = n.to, !to.isEmpty, validPath(to) else { return }
        if n.intent == "task", let top = stack.last {
            apply(Nav(to: to, intent: "task"), from: stack.count - 1, path: top.path, gone: false)
        } else {
            resetOrReload(to)
        }
    }

    /// Closes the top page of region id's stack, as its close control does.
    /// With depth, closes the page at depth and the pages above it. With
    /// returnFocus, a close by the user, the opener of the page at depth of
    /// an overlay region gets focus back (spec 10.2.3).
    public func closeRegion(_ id: String, from depth: Int? = nil, returnFocus: Bool = false) {
        guard let s = regionStacks[id], !s.isEmpty else { return }
        let at = depth ?? s.count - 1
        guard at >= 0, at < s.count else { return }
        var next = regionStacks
        next[id] = Array(s.prefix(at))
        let focus = returnFocus && isOverlay(id) ? regionOpeners[id]?[safe: at] ?? nil : nil
        setStacks(next, focus: focus)
    }

    /// Closes the top page of the last overlay region that holds a page, as
    /// Escape and a click outside it do (spec 10.2.3), and gives focus back
    /// to its opener. False when there is none.
    @discardableResult
    func closeOverlay() -> Bool {
        guard let r = regions.last(where: { overlay($0.type) && regionStacks[$0.id]?.isEmpty == false }) else { return false }
        closeRegion(r.id, returnFocus: true)
        return true
    }

    /// Whether an overlay region holds a page, which a click outside it closes.
    var overlayHoldsPage: Bool {
        regions.contains { overlay($0.type) && regionStacks[$0.id]?.isEmpty == false }
    }

    /// Empties the region stacks of ids, as hiding their column does. Asks first for unsaved edits.
    func emptyRegions(_ ids: [String]) {
        var next = regionStacks
        for id in ids where next[id] != nil { next[id] = [] }
        if next != regionStacks { setStacks(next) }
    }

    /// Applies navigation n of the page at depth in region id (spec 10.2.5),
    /// only while that page is still shown in its region.
    func applyRegion(_ n: Nav, region id: String, depth: Int, path: String) {
        guard let r = regions.first(where: { $0.id == id }), regionShows(id, depth: depth, path: path) else { return }
        let (next, close) = regionNavigate(rule(r.type), stack, n)
        if close, depth >= 0 { closeRegion(id, from: depth) }
        guard next != stack else { return }
        if rule(r.type) == regionPush || n.intent == "task" {
            let old = stack
            stack = next
            dirty = dirty.filter { $0 < stack.count && $0 < old.count && stack[$0] == old[$0] }
            moves = moves.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
            prefetched = prefetched.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
            stackChanged(from: old)
        } else if let to = next.first?.path {
            reset(to)
        }
    }

    /// Removes the refused page at depth of region id (spec 10.2.6).
    func regionPageGone(_ id: String, depth: Int, path: String) {
        guard regionShows(id, depth: depth, path: path) else { return }
        regionDirty.remove(id)
        if depth < 0 {
            regionGone.insert(id)
        } else {
            // The pages above it came from it, so they go too.
            regionStacks[id] = Array((regionStacks[id] ?? []).prefix(depth))
        }
    }

    func setRegionDirty(_ on: Bool, region id: String) {
        if on { regionDirty.insert(id) } else { regionDirty.remove(id) }
    }

    /// Cuts the stack to its first count entries, as back or closing a sheet does.
    func truncate(to count: Int) {
        guard count < stack.count else { return }
        let old = stack
        stack = Array(stack.prefix(max(count, rooted ? 0 : 1)))
        dirty = dirty.filter { $0 < stack.count }
        moves = moves.filter { $0.key < stack.count }
        prefetched = prefetched.filter { $0.key < stack.count }
        stackChanged(from: old)
    }

    /// Forgets the zoom source of the screen at index, so a page that is gone
    /// or forbidden never zooms back (spec 4.5).
    func dropMove(_ index: Int) {
        moves[index] = nil
    }

    /// Dismisses the screen at index when its page is gone with `not_found`
    /// (spec 10.1). A covered screen is dismissed once it is revealed, so the
    /// screens above it, such as the task an outcome opened, stay.
    func revealedGone(_ index: Int, path: String) {
        dropMove(index)
        guard index > 0, index < stack.count, stack[index].path == path else { return }
        if index == stack.count - 1 {
            leaving = index
        } else {
            goneCovered[index] = stack[index]
        }
    }

    /// Dismisses the top screen when its page went away while it was covered.
    /// The view calls it once a task sheet over that screen is dismissed.
    func settleGone() {
        let top = stack.count - 1
        guard top > 0, goneCovered[top] != nil else { return }
        goneCovered[top] = nil
        leaving = top
    }

    /// Records the page shown at index; the top screen's page chooses the
    /// regions. With path, only while the screen at index has that path: a
    /// screen kept on view while another loads chooses nothing.
    func shown(_ page: Page, at index: Int, path: String? = nil) {
        guard index < stack.count, path == nil || stack[index].path == path else { return }
        let next = regionsOf(page, shell)
        if next.count < (page.regions ?? shell?.regions ?? []).count { log.error("region entries dropped") }
        if let m = page.menu, !validPath(m) { log.error("page menu breaks the path rules") }
        destinations[index] = next.isEmpty ? [:] : rowDestinations(page)
        declared[index] = next
        declaredMenu[index] = menuOf(shell, page) ?? ""
        if index == stack.count - 1 { setRegions(next) }
        // A task on top keeps the menu of the anchor (spec 10.6).
        if index == anchorIndex { setMenu(menuOf(shell, page)) }
    }

    /// Records that the screen at index fetched path through intent.
    func prefetchedByIntent(_ path: String, at index: Int) {
        prefetched[index, default: PrefetchBudget()].paths.insert(path)
    }

    /// Calls send for a visible prefetch of path by the screen at index, when
    /// it may: each path once, and `PrefetchBudget.visible` paths in all.
    /// send returns false when it sent nothing, which costs nothing.
    func prefetchVisible(_ path: String, at index: Int, send: () -> Bool) {
        var b = prefetched[index, default: PrefetchBudget()]
        guard index == stack.count - 1, b.spent < PrefetchBudget.visible, !b.paths.contains(path), send() else { return }
        b.paths.insert(path)
        b.spent += 1
        prefetched[index] = b
    }

    /// Whether the screen at index may still prefetch rows that are on screen.
    func hasVisibleBudget(at index: Int) -> Bool {
        (prefetched[index]?.spent ?? 0) < PrefetchBudget.visible
    }

    /// Whether a screen holds unsaved edits.
    var hasEdits: Bool { !dirty.isEmpty }

    /// Forgets the unsaved edits of the screens, whose pages left the window.
    func forgetEdits() { dirty = [] }

    func setDirty(_ on: Bool, at index: Int) {
        if on { dirty.insert(index) } else { dirty.remove(index) }
    }

    /// The index of the first `task` entry on view after start, or the size of the stack on view.
    func sheetStart(after start: Int) -> Int {
        var i = start + 1
        while i < onView.count, onView[i].intent != "task" { i += 1 }
        return i
    }

    // MARK: Loading (spec 10.1)

    /// The renewal count of the screen on view at index.
    func renewal(_ index: Int) -> Int { renewalsOnView[index] ?? 0 }

    /// Whether the screen on view at index is kept while another loads: it
    /// takes no input.
    func isHeld(_ index: Int) -> Bool { arriving != nil && index == onView.count - 1 }

    /// Shows the new stack, or keeps the screens on view while the new top
    /// screen's page loads. A screen that was on view shows at once, as on
    /// back. With nothing on view there is nothing to keep.
    private func follow() {
        let top = stack.count - 1
        guard let preload, top >= 0, !onView.isEmpty || rooted, onView[safe: top] != stack[top] else {
            return showStack()
        }
        arrivals += 1
        let id = arrivals
        let push = stack.count > onView.count && Array(stack.prefix(onView.count)) == onView
        arriving = Arriving(index: top, path: stack[top].path, push: push, id: id)
        preload(top, stack[top].path)
        guard arriving?.id == id else { return }
        Task { [weak self] in
            await self?.sleep(LoadingSign.delay)
            self?.delayPassed(id)
        }
    }

    private func showStack() {
        arriving = nil
        renewalsOnView = renewals
        if onView != stack { onView = stack }
    }

    /// The page of the screen at index with path has something to show: its
    /// page or a problem.
    func arrived(_ index: Int, path: String) {
        guard let a = arriving, a.index == index, a.path == path else { return }
        showStack()
    }

    /// The loading delay passed: a push shows its screen, any other change
    /// shows the progress bar.
    private func delayPassed(_ id: Int) {
        guard let a = arriving, a.id == id else { return }
        if a.push { showStack() } else { arriving?.slow = true }
    }

    /// Shows the stack at once, as when the views around it start afresh.
    func showNow() {
        if arriving != nil { showStack() }
    }
}

/// A change of the stack that waits for the page of its new top screen.
struct Arriving: Equatable {
    let index: Int
    let path: String
    /// The change only adds screens.
    let push: Bool
    let id: Int
    /// The loading delay passed: the progress bar shows.
    var slow = false
}

/// When a loading sign shows (spec 10.1): only once a load takes longer
/// than `delay`, so a quick one shows nothing.
enum LoadingSign {
    static let delay: Duration = .milliseconds(200)

    /// How long a load that started at since waits before it shows a sign.
    static func wait(since: ContinuousClock.Instant, now: ContinuousClock.Instant = .now) -> Duration {
        max(.zero, delay - since.duration(to: now))
    }
}

/// A create opened from a relation input (spec 6.5.2): the input and the
/// stack entry the create pushed.
struct PendingCreate: Equatable {
    var input: ID
    var entry: Int
    var screen: Screen
}

/// The new item of a create for the input of a screen (spec 6.5.2). The
/// token tells two deliveries apart.
struct DeliveredChoice: Equatable {
    var input: ID
    var choice: Choice
    var token: Int
}

/// What one screen-stack entry prefetched (spec 10.3).
struct PrefetchBudget {
    /// How many distinct paths an entry may prefetch because they are on screen.
    static let visible = 3
    var paths: Set<String> = []
    var spent = 0
}

/// One stack entry as a navigation destination.
struct ScreenRef: Hashable {
    let index: Int
    let path: String
}

/// The view identity of a screen's page.
private struct ScreenKey: Hashable {
    let ref: ScreenRef
    let renewal: Int
}

/// What a screen needs to show a page.
struct Host {
    let client: HalyardClient
    let queue: SubmitQueue
    let renderers: Renderers
    var navigator: Navigator
    let epoch: Int
    /// The namespace of zoom transitions between screens.
    var moves: Namespace.ID?
    var prefetcher: Prefetcher?
    var visiblePrefetch = false
    /// Pages of screens about to show (spec 10.1).
    var early: EarlyPages?

    /// The same host for another navigator, as a phone's tab has.
    func with(_ navigator: Navigator) -> Host {
        var h = self
        h.navigator = navigator
        return h
    }

    /// Adds what a page needs to report intent to open (spec 10.3).
    @MainActor
    func prefetching(_ hooks: ScreenHooks, screen: Int? = nil) -> ScreenHooks {
        var h = hooks
        let navigator = navigator
        let prefetcher = prefetcher
        h.hasRegion = { id in navigator.regions.contains { $0.id == id } }
        h.intent = { path in
            if prefetcher?.prefetch(path) == true, let screen { navigator.prefetchedByIntent(path, at: screen) }
        }
        if visiblePrefetch, let prefetcher, let screen {
            h.visibleLeft = { navigator.hasVisibleBudget(at: screen) }
            h.visible = { path in
                navigator.prefetchVisible(path, at: screen) { prefetcher.prefetch(path, level: .visible) }
            }
        }
        h.leave = { prefetcher?.cancel($0) }
        h.focusReturn = { navigator.focusReturn }
        return h
    }
}

/// The entries from start up to the next `task`, as a navigation stack. The
/// next `task` and what follows it show in a sheet, recursively.
///
/// With root, the stack's root is that view and every entry from start on
/// is pushed over it, as in a rooted navigator.
struct ScreenStack: View {
    let host: Host
    let start: Int
    var root: AnyView?

    var body: some View {
        let nav = host.navigator
        let end = nav.sheetStart(after: start)
        let first = root == nil ? start + 1 : start
        // The stack on view, which keeps its screens while the next page loads.
        let shown = nav.onView
        NavigationStack(path: Binding(
            get: { (first..<max(first, end)).filter { $0 < shown.count }.map { ScreenRef(index: $0, path: shown[$0].path) } },
            // Only a change by the user, such as back, cuts the stack: a push on hold is not undone.
            set: { if first + $0.count < min(end, nav.onView.count) { nav.truncate(to: first + $0.count) } }
        )) {
            Group {
                if let root { root } else { screen(start, end: end) }
            }
            .navigationDestination(for: ScreenRef.self) { screen($0.index, end: end) }
        }
    }

    /// The screen at index. The top screen of this stack presents the
    /// sheet: a screen under it is out of the window, as is the stack's
    /// root in a collapsed split view, and a sheet needs its presenter there.
    @ViewBuilder
    private func screen(_ index: Int, end: Int) -> some View {
        let nav = host.navigator
        if index < nav.onView.count {
            let path = nav.onView[index].path
            ScreenPage(host: host, index: index, path: path)
                .id(ScreenKey(ref: ScreenRef(index: index, path: path), renewal: nav.renewal(index)))
                .modifier(TaskSheet(host: host, end: end, on: index == ScreenStack.top(start: start, end: end)))
                // A phone's tab adds its chrome to the bottom screen of a stack without a root view.
                .modifier(BottomChrome(on: index == 0 && root == nil))
        }
    }

    /// The index of the top screen of the stack that starts at start and ends before end.
    static func top(start: Int, end: Int) -> Int { max(start, end - 1) }
}

private struct BottomChrome: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        if on { content.modifier(PhoneRootChrome()) } else { content }
    }
}

/// Shows the entries from end on in a sheet, on the screen that presents it.
private struct TaskSheet: ViewModifier {
    let host: Host
    let end: Int
    let on: Bool

    func body(content: Content) -> some View {
        let nav = host.navigator
        content.sheet(
            isPresented: Binding(get: { on && end < nav.onView.count }, set: { if !$0, on { nav.truncate(to: end) } }),
            onDismiss: { if on { nav.settleGone() } }
        ) {
            ScreenStack(host: host, start: end)
                #if os(macOS)
                .frame(minWidth: 520, minHeight: 480)
                #endif
        }
    }
}

/// The page of one stack entry.
struct ScreenPage: View {
    @Environment(\.halyardStrings) private var s
    @Environment(\.dismiss) private var dismiss
    let host: Host
    let index: Int
    let path: String

    var body: some View {
        let nav = host.navigator
        let held = nav.isHeld(index)
        PageView(path: path, client: host.client, renderers: host.renderers, epoch: host.epoch, queue: host.queue,
            prefetcher: host.prefetcher, early: host.early?.entry(nav, index: index, path: path), held: held,
            hooks: host.prefetching(ScreenHooks(
            stack: { Array(nav.stack.prefix(index + 1)) },
            navigate: { n, gone in nav.apply(n, from: index, path: path, gone: gone) },
            navigateChoice: { n, gone, c in nav.apply(n, from: index, path: path, gone: gone, choice: c) },
            openCreate: { id, to in nav.openCreate(to, input: id, from: index, path: path) },
            choice: { nav.choices[index] },
            tookChoice: { nav.takeChoice(index) },
            reset: { nav.reset($0) },
            shown: { nav.shown($0, at: index, path: path) },
            dirty: { nav.setDirty($0, at: index) },
            move: { source in nav.nextMove = source },
            openRegion: { id, to, by in
                nav.openRegion(id, to, from: nil, opener: by.map { .action(id: $0.action, block: $0.block, page: OpenerPage(region: nil, path: path)) })
            }
        ), screen: index), onGone: { problem in
            nav.dropMove(index)
            if problem.code == "not_found" { nav.revealedGone(index, path: path) }
        })
        // The next page is slow to arrive.
        .overlay(alignment: .top) { LoadingBar(on: held && nav.arriving?.slow == true) }
        .modifier(MoveDestination(source: nav.moves[index], namespace: host.moves))
        .onChange(of: nav.leaving == index, initial: true) { _, now in if now { dismiss() } }
        .toolbar {
            if index > 0, nav.onView[safe: index]?.intent == "task" {
                ToolbarItem(placement: .cancellationAction) {
                    Button(s(.close)) { nav.truncate(to: index) }
                }
            }
        }
    }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}

/// A change of the screen or the regions that waits for the user to confirm.
enum PendingChange: Equatable {
    case reset(String)
    case regions(RegionStacks)
    /// Back to the stack's root.
    case root
}

/// What opened a page of a region stack (spec 10.2.3, toggle).
enum RegionOpener: Hashable {
    /// An `open` action: its id, the block it acts on and the page it is on.
    case action(id: ID, block: ID, page: OpenerPage)
    /// A menu entry, by its path (spec 10.6).
    case menu(path: String)

    /// Whether o is the same opener. The page it is on may have been
    /// updated in place since, so only the part before `?` counts.
    func matches(_ o: RegionOpener) -> Bool {
        switch (self, o) {
        case let (.action(a, b, p), .action(a2, b2, p2)):
            a == a2 && b == b2 && p.region == p2.region && samePage(p.path, p2.path)
        case let (.menu(x), .menu(y)): x == y
        default: false
        }
    }
}

/// The page an `open` action is on: a screen (region nil) or a region page.
struct OpenerPage: Hashable {
    var region: String?
    var path: String
}

/// The opener whose control gets focus back after a close (spec 10.2.3).
struct FocusReturn: Equatable {
    let opener: RegionOpener
    let token: Int
}

/// Two activations closer together than this are a double click: the
/// second is not a new activation (spec 10.2.3, toggle).
let doubleClick: Duration = {
    #if os(macOS)
    .milliseconds(Int(NSEvent.doubleClickInterval * 1000))
    #else
    .milliseconds(350)
    #endif
}()

/// The shown page of one region, with a close control while its region stack is not empty.
struct RegionPane: View {
    @Environment(\.halyardStrings) private var s
    let host: Host
    let region: Region
    /// Whether there is room for 2 pages side by side (spec 10.2.3).
    var wide = true
    /// With 2 pages, the width of the older one; the newer takes the rest. Nil shares the width.
    var olderWidth: CGFloat? = nil

    var body: some View {
        let pages = host.navigator.regionPages(region, wide: wide)
        HStack(spacing: 0) {
            ForEach(Array(pages.enumerated()), id: \.element.depth) { i, p in
                if i > 0 { Divider() }
                if let olderWidth, pages.count > 1, i == 0 {
                    page(depth: p.depth, path: p.path).frame(width: olderWidth)
                } else {
                    page(depth: p.depth, path: p.path).frame(minWidth: 0, maxWidth: .infinity)
                }
            }
        }
    }

    private func page(depth: Int, path: String) -> some View {
        let nav = host.navigator
        let id = region.id
        return PageView(path: path, client: host.client, renderers: host.renderers, epoch: host.epoch, region: id,
            queue: host.queue,
            hooks: host.prefetching(ScreenHooks(
                navigate: { n, _ in nav.applyRegion(n, region: id, depth: depth, path: path) },
                reset: { nav.reset($0) },
                dirty: { nav.setRegionDirty($0, region: id) },
                openRegion: { target, to, by in
                    nav.openRegion(target, to, from: id, depth: depth,
                        opener: by.map { .action(id: $0.action, block: $0.block, page: OpenerPage(region: id, path: path)) })
                },
                inPlace: { to in nav.inPlace(id, to, depth: depth) }
            )), onGone: { _ in nav.regionPageGone(id, depth: depth, path: path) })
        .id("\(id)/\(depth)/\(path)/\(nav.regionReloads[id] ?? 0)")
        .environment(\.halyardCurrentPath, nav.currentPath)
        .safeAreaInset(edge: .top, spacing: 0) {
            if depth >= 0 {
                HStack {
                    Spacer()
                    Button { nav.closeRegion(id, from: depth, returnFocus: true) } label: { Label(s(.close), systemImage: "xmark") }
                        .labelStyle(.iconOnly)
                        .buttonStyle(.borderless)
                }
                .padding(.horizontal)
                .padding(.vertical, 4)
            }
        }
    }
}

extension EnvironmentValues {
    /// The path of the top screen without its query. A sidebar marks its current entry by it.
    @Entry public var halyardCurrentPath: String = ""
    /// The block of the menu page's current entry (spec 10.6); nil elsewhere.
    @Entry public var halyardCurrentEntry: ID? = nil
}
