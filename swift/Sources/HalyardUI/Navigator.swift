import Halyard
import SwiftUI

/// The screen stack (spec 10.1) and the side page (spec 10.2) of one window.
///
/// The stack is oldest first. A `task` entry and the entries after it show
/// in a sheet. Navigation of a page acts only while that page is the top
/// screen, so a late outcome cannot move a user who has moved on.
@MainActor @Observable
public final class Navigator {
    public private(set) var stack: [Screen] = []
    /// The shell's home path, the bottom of the stack after a full dismiss.
    public private(set) var home: String = "/"
    /// The shell, for its default side path.
    public private(set) var shell: Shell?
    /// The side path of the top screen, kept while the top screen loads.
    public private(set) var side: String?
    /// The side path the server refused (403, 404, 410 or gone); hidden until the path changes.
    var sideGone: String?
    /// A reset that waits for the user to confirm discarding unsaved edits.
    var pendingReset: String?
    /// Screens with unsaved edits, by stack index.
    private(set) var dirty: Set<Int> = []
    /// Bumped when the stack is replaced from the side, so a compact split view shows the detail.
    private(set) var resets = 0
    /// For a screen opened from an item with a match key: the zoom source it opens from, by stack index.
    private(set) var moves: [Int: MoveID] = [:]
    /// The zoom source of the next push, set by the page that is about to navigate.
    var nextMove: MoveID?

    public init() {}

    /// Starts from the shell: the stack is its home.
    public func start(_ shell: Shell) {
        home = shell.home.flatMap { validPath($0) ? $0 : nil } ?? shell.nav?.first?.path ?? "/"
        self.shell = shell
        if stack.isEmpty { stack = [Screen(path: home)] }
        if side == nil { side = sidePath(nil, shell) }
    }

    /// The path of the top screen without its query, for marking sidebar entries.
    public var currentPath: String { stack.last.map { base($0.path) } ?? "" }

    /// Applies the navigation of the page at index with path.
    func apply(_ n: Nav, from index: Int, path: String, gone: Bool) {
        guard index == stack.count - 1, stack[index].path == path else { return }
        var n = n
        // A page that is gone leaves the history instead of staying under the next one.
        if gone, n.dismiss != true, n.intent == nil || n.intent == "drill" { n.intent = "replace" }
        let old = stack
        stack = navigate(stack, n, home: home)
        // A screen keeps its unsaved mark only while the same entry stays.
        dirty = dirty.filter { $0 < stack.count && $0 < old.count && stack[$0] == old[$0] }
        moves = moves.filter { $0.key < stack.count && $0.key < old.count && stack[$0.key] == old[$0.key] }
        if let move = nextMove, stack.count == old.count + 1, Array(stack.dropLast()) == old {
            moves[stack.count - 1] = move
        }
        nextMove = nil
    }

    /// Replaces the whole stack with path, as a shell `nav` entry, a side page
    /// or a switch does. Asks first when a screen holds unsaved edits.
    public func reset(_ path: String, force: Bool = false) {
        guard validPath(path) else { return }
        if !force, !dirty.isEmpty {
            pendingReset = path
            return
        }
        pendingReset = nil
        dirty = []
        moves = [:]
        stack = [Screen(path: path)]
        resets += 1
    }

    /// Cuts the stack to its first count entries, as back or closing a sheet does.
    func truncate(to count: Int) {
        guard count < stack.count else { return }
        stack = Array(stack.prefix(max(count, 1)))
        dirty = dirty.filter { $0 < stack.count }
        moves = moves.filter { $0.key < stack.count }
    }

    /// Forgets the zoom source of the screen at index, so a page that is gone
    /// or forbidden never zooms back (spec 4.5).
    func dropMove(_ index: Int) {
        moves[index] = nil
    }

    /// Dismisses the screen at index when its page is gone with `not_found` (spec 10.1).
    func revealedGone(_ index: Int, path: String) {
        dropMove(index)
        guard index > 0, index < stack.count, stack[index].path == path else { return }
        truncate(to: index)
    }

    /// Records the page shown at index; the top screen's page chooses the side page.
    func shown(_ page: Page, at index: Int) {
        guard index == stack.count - 1 else { return }
        let next = sidePath(page, shell)
        if next == nil, !(page.side ?? shell?.side ?? "").isEmpty { log.error("side path dropped") }
        if next != side { side = next }
    }

    func setDirty(_ on: Bool, at index: Int) {
        if on { dirty.insert(index) } else { dirty.remove(index) }
    }

    /// The index of the first `task` entry after start, or the stack size.
    func sheetStart(after start: Int) -> Int {
        var i = start + 1
        while i < stack.count, stack[i].intent != "task" { i += 1 }
        return i
    }
}

/// One stack entry as a navigation destination.
struct ScreenRef: Hashable {
    let index: Int
    let path: String
}

/// What a screen needs to show a page.
struct Host {
    let client: HalyardClient
    let queue: SubmitQueue
    let renderers: Renderers
    let navigator: Navigator
    let epoch: Int
    /// The namespace of zoom transitions between screens.
    var moves: Namespace.ID?
}

/// The entries from start up to the next `task`, as a navigation stack. The
/// next `task` and what follows it show in a sheet, recursively.
struct ScreenStack: View {
    let host: Host
    let start: Int

    var body: some View {
        let nav = host.navigator
        let end = nav.sheetStart(after: start)
        NavigationStack(path: Binding(
            get: { (start + 1..<max(start + 1, end)).filter { $0 < nav.stack.count }.map { ScreenRef(index: $0, path: nav.stack[$0].path) } },
            set: { nav.truncate(to: start + 1 + $0.count) }
        )) {
            screen(start)
                .navigationDestination(for: ScreenRef.self) { screen($0.index) }
        }
        .sheet(isPresented: Binding(get: { end < nav.stack.count }, set: { if !$0 { nav.truncate(to: end) } })) {
            ScreenStack(host: host, start: end)
                #if os(macOS)
                .frame(minWidth: 520, minHeight: 480)
                #endif
        }
    }

    @ViewBuilder
    private func screen(_ index: Int) -> some View {
        let nav = host.navigator
        if index < nav.stack.count {
            let path = nav.stack[index].path
            ScreenPage(host: host, index: index, path: path).id(ScreenRef(index: index, path: path))
        }
    }
}

/// The page of one stack entry.
struct ScreenPage: View {
    let host: Host
    let index: Int
    let path: String

    var body: some View {
        let nav = host.navigator
        PageView(path: path, client: host.client, renderers: host.renderers, epoch: host.epoch, queue: host.queue,
            hooks: ScreenHooks(
            stack: { Array(nav.stack.prefix(index + 1)) },
            navigate: { n, gone in nav.apply(n, from: index, path: path, gone: gone) },
            reset: { nav.reset($0) },
            shown: { nav.shown($0, at: index) },
            dirty: { nav.setDirty($0, at: index) },
            move: { source in nav.nextMove = source }
        ), onGone: { problem in
            nav.dropMove(index)
            if problem.code == "not_found" { nav.revealedGone(index, path: path) }
        })
        .modifier(MoveDestination(source: nav.moves[index], namespace: host.moves))
        .toolbar {
            if index > 0, nav.stack[safe: index]?.intent == "task" {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { nav.truncate(to: index) }
                }
            }
        }
    }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}

/// The side page of the top screen, kept while consecutive screens name it.
struct SidePane: View {
    let host: Host
    let path: String

    var body: some View {
        let nav = host.navigator
        PageView(path: path, client: host.client, renderers: host.renderers, epoch: host.epoch, isSide: true,
            queue: host.queue,
            hooks: ScreenHooks(
                navigate: { n, _ in
                    // Side navigation replaces the whole stack (spec 10.2).
                    let next = sideNavigate(nav.stack, n)
                    if next != nav.stack, let to = next.first?.path { nav.reset(to) }
                },
                reset: { nav.reset($0) }
            ), onGone: { _ in nav.sideGone = path })
        .id(path)
        .environment(\.halyardCurrentPath, nav.currentPath)
    }
}

extension EnvironmentValues {
    /// The path of the top screen without its query. A sidebar marks its current entry by it.
    @Entry public var halyardCurrentPath: String = ""
}
