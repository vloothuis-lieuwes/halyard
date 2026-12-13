import Halyard
import SwiftUI

/// One page, kept live while it is shown. It loads the page, follows the
/// stream and stops when the view goes away or the app goes to the background.
public struct PageView: View {
    @Environment(\.halyardStrings) private var s
    @State private var context: PageContext
    private let epoch: Int
    private let prefetcher: Prefetcher?
    private let early: EarlyPage?
    /// Kept on view while the next screen's page loads: it takes no input.
    private let held: Bool
    private let onGone: (Problem) -> Void
    /// False when another view of the same session follows its stream.
    private let watches: Bool
    @Environment(\.halyardActive) private var active
    @Environment(\.halyardMenuHead) private var menuHead
    @Environment(\.openURL) private var systemOpen

    /// - Parameter navigate: Opens a path. `replace` is true when this page is gone and should leave the history.
    @MainActor
    public init(path: String, client: any SessionClient, renderers: Renderers,
        navigate: @escaping (_ path: String, _ replace: Bool) -> Void)
    {
        self.init(path: path, client: client, renderers: renderers, epoch: 0, hooks: ScreenHooks(navigate: { n, gone in
            if let to = n.to, !to.isEmpty { navigate(to, gone) }
        }), onGone: { _ in })
    }

    @MainActor
    init(path: String, client: any SessionClient, renderers: Renderers, epoch: Int, region: String? = nil,
        queue: SubmitQueue? = nil, prefetcher: Prefetcher? = nil, early: EarlyPage? = nil, held: Bool = false,
        session shared: PageSession? = nil, watches: Bool = true,
        hooks: ScreenHooks, onGone: @escaping (Problem) -> Void)
    {
        // All pages of one client share its submit queue (spec 7.3).
        let session = shared ?? early?.session
            ?? PageSession(client: client, path: path, options: renderers.optimisticOptions, queue: queue)
        _context = State(initialValue: PageContext(session: session, renderers: renderers, client: client,
            region: region, hooks: hooks))
        self.epoch = epoch
        self.prefetcher = prefetcher
        self.early = early
        self.held = held
        self.onGone = onGone
        self.watches = watches
    }

    private func reloadIfStatic() {
        let session = context.session
        guard session.isStatic, session.confirmed != nil, session.gone == nil else { return }
        Task { _ = try? await session.load() }
    }

    @ViewBuilder private var content: some View {
        let session = context.session
        Group {
            if let gone = session.gone {
                ContentUnavailableView {
                    Label(s(.notAvailable), systemImage: "eye.slash")
                } description: {
                    Text(verbatim: gone.detail ?? s(.pageGone))
                }
            } else if let page = session.page {
                PageContent(page: page)
            } else if session.streamError != nil {
                ContentUnavailableView {
                    Label(s(.cannotLoad), systemImage: "wifi.exclamationmark")
                } description: {
                    Text(verbatim: s(.tryingAgain))
                }
            } else if context.region != nil {
                // A region with no page yet shows an empty frame (spec 10.2.4).
                Color.clear
            } else {
                // No page to keep: a placeholder, once the load is slow.
                LoadingPlaceholder(since: early?.since)
            }
        }
    }


    public var body: some View {
        @Bindable var context = context
        let session = context.session
        content
        // A page kept while the next one loads takes no input, nor do its
        // toolbar actions; back still works (spec 10.1).
        .disabled(held)
        #if DEBUG
        // A review capture outside any tagged view names the page.
        .modifier(ReviewTag(id: nil, page: context))
        #endif
        // Facts sit under the title, apart from the client's own notices (spec 2.2).
        .safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) {
                FactsRow(held: held)
                if context.region == nil { ConnectionNotice() }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if context.selecting { BulkBar() }
        }
        #if os(iOS)
        .environment(\.editMode, .constant(context.selecting ? .active : .inactive))
        #endif
        .navigationTitle(Text(verbatim: session.page?.title ?? ""))
        // Page decorations go with the title where it heads the screen, not
        // in a region (spec 20.4).
        .modifier(decoratedTitle(session.page))
        .toolbar { if context.region == nil { PageToolbar(held: held) } }
        .task(id: TaskKey(epoch: epoch, active: active)) {
            guard active, watches else { return }
            // A page loaded before this screen showed is not fetched again.
            await early?.settled()
            if Task.isCancelled { return }
            // A newly opened page may start from the one fetched early (spec 10.3).
            // A request still in flight for it is waited for, not sent again.
            if session.confirmed == nil, session.held == nil, let prefetcher {
                let held = await prefetcher.claim(session.path)
                if Task.isCancelled { return }
                if let held { session.hold(held) }
            }
            await session.watch()
        }
        .modifier(VisibleScan(context: context))
        // A revealed screen keeps its live stream; a static one is fetched
        // again, and stays on view meanwhile (spec 10.1).
        .onAppear { reloadIfStatic() }
        // No stream shows a write on a static region page (spec 10.2.5).
        .onReceive(NotificationCenter.default.publisher(for: .halyardStored)) { _ in
            if context.region != nil { reloadIfStatic() }
        }
        // A held page does not choose the regions.
        .onChange(of: session.confirmed?.position) {
            if session.confirmed != nil, let page = session.page { context.hooks.shown(page) }
            context.pruneSelection()
            context.dropReadonlyDrafts()
        }
        // The new item of a create the user opened from this page (spec 6.5.2).
        .onChange(of: context.hooks.choice()?.token, initial: true) {
            guard let c = context.hooks.choice() else { return }
            context.hooks.tookChoice()
            context.applyChoice(c.input, c.choice)
        }
        // Focus comes back to the block whose action opened an overlay page
        // the user closed (spec 10.2.3).
        .modifier(ReturnsFocus(context: context))
        .onAppear { context.strings = s }
        .onChange(of: s) { context.strings = s }
        // A page gone while its own submit awaits an outcome waits for it,
        // so the outcome's navigation applies first (spec 10.1).
        .onChange(of: session.gone != nil && context.delivering == 0) {
            if let gone = session.gone, context.delivering == 0 { onGone(gone) }
        }
        .confirmationDialog(
            Text(verbatim: context.targets?.action.label ?? ""),
            isPresented: Binding(get: { context.targets != nil }, set: { if !$0 { context.targets = nil } }),
            presenting: context.targets
        ) { request in
            ForEach(request.targets, id: \.id) { t in
                Button {
                    if let subjects = request.subjects {
                        let shown = context.resolver?.applicableSubjects(request.action, subjects, target: t.id) ?? []
                        context.performBulkDrop(request.action, target: t.id, shown: shown)
                    } else {
                        context.perform(request.action, subject: request.subject, target: t.id)
                    }
                } label: {
                    Text(verbatim: t.label)
                }
            }
        }
        .confirmationDialog(
            Text(verbatim: context.bulkConfirm.map { s.items($0.action.label, $0.subjects.count) } ?? ""),
            isPresented: Binding(get: { context.bulkConfirm != nil }, set: { if !$0 { context.bulkConfirm = nil } }),
            titleVisibility: .visible,
            presenting: context.bulkConfirm
        ) { c in
            Button { context.confirmBulk(c) } label: {
                Text(verbatim: context.bulkLabel(c.action.label, c.subjects.count))
            }
        } message: { _ in
            Text(verbatim: s(.selectionChanged))
        }
        .modifier(ActionConfirmDialog(context: context))
        .modifier(NoteOverlay(context: context))
        .alert(Text(verbatim: s(.error)), isPresented: Binding(get: { context.error != nil }, set: { if !$0 { context.error = nil } })) {
        } message: {
            Text(verbatim: context.error ?? "")
        }
        .alert(Text(verbatim: s(.openLink)),
            isPresented: Binding(get: { context.external != nil }, set: { if !$0 { context.external = nil } }),
            presenting: context.external
        ) { url in
            Button(s(.open)) { systemOpen(url) }
            Button(s(.cancel), role: .cancel) {}
        } message: { url in
            Text(verbatim: url.absoluteString)
        }
        .environment(\.openURL, OpenURLAction { url in
            context.openLink(url)
            return .handled
        })
        .environment(context)
    }
}

extension PageView {
    /// The title of page inside its page decorations, where it heads the
    /// screen; on the menu page at the head of a sidebar, the app's name, or
    /// the head the lens draws in its place (spec 10.6, 20.4). No title in a
    /// region, or when no decoration draws.
    fileprivate func decoratedTitle(_ page: Page?) -> DecoratedTitle {
        guard let page else { return DecoratedTitle(title: nil) }
        let title: String
        if context.region == nil {
            title = page.title
        } else if let menuHead {
            if let head = context.renderers.menuHead(page, context) {
                let inner = context.renderers.decoratePageTitle(head.title, page.decor) ?? head.title
                // The head holds controls: it is no single header element.
                return DecoratedTitle(title: AnyView(HStack(spacing: 6) {
                    // The app's name stays for VoiceOver, as the head's header (spec 10.6).
                    Color.clear.frame(width: 0, height: 0)
                        .accessibilityElement()
                        .accessibilityLabel(Text(verbatim: menuHead))
                        .accessibilityAddTraits(.isHeader)
                    inner
                    if let after = head.after { after }
                }), header: false)
            }
            title = menuHead
        } else {
            return DecoratedTitle(title: nil)
        }
        return DecoratedTitle(title: context.renderers.decoratePageTitle(AnyView(Text(verbatim: title).font(.headline).lineLimit(1)), page.decor))
    }
}

/// Shows a page title drawn inside its page decorations in the middle of
/// the navigation bar (spec 20.4). The plain title stays the navigation
/// title, for back buttons and the window. Without one, nothing changes.
struct DecoratedTitle: ViewModifier {
    let title: AnyView?
    /// The title is one header element; false when it holds controls, so each stays reachable.
    var header = true

    func body(content: Content) -> some View {
        if let title {
            content
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .principal) {
                    if header {
                        title.accessibilityElement(children: .combine).accessibilityAddTraits(.isHeader)
                    } else {
                        title
                    }
                }
            }
        } else {
            content
        }
    }
}

private struct TaskKey: Hashable {
    let epoch: Int
    let active: Bool
}

/// The page actions in the toolbar: `main` actions as buttons, the rest in a
/// menu. Bulk actions add a select button.
struct PageToolbar: ToolbarContent {
    @Environment(\.halyardStrings) private var s
    @Environment(PageContext.self) private var context
    /// The page is kept on view while the next one loads: its actions are off.
    var held = false

    var body: some ToolbarContent {
        ToolbarItemGroup(placement: .primaryAction) { items.disabled(held) }
    }

    @ViewBuilder private var items: some View {
        let session = context.session
        let actions = context.toolbarActions
        Group {
            if !session.pending.isEmpty { ProgressView().accessibilityLabel(s(.sending)) }
            ForEach(actionGroups(actions.filter { $0.weight == "main" || $0.props?["menu"]?.stringValue != nil })) { g in
                if let menu = g.menu {
                    Menu {
                        ForEach(g.actions) { a in Button { context.perform(a) } label: { Text(verbatim: a.label) } }
                    } label: {
                        Text(verbatim: menu)
                    }
                } else if let a = g.actions.first {
                    Button { context.perform(a) } label: { Text(verbatim: a.label) }
                        .keyboardShortcut(shortcut(a))
                }
            }
            if !context.bulkActions.isEmpty {
                Button(context.selecting ? s(.done) : s(.select)) {
                    context.selecting.toggle()
                    if !context.selecting { context.setSelection([]) }
                }
            }
            let rest = actions.filter { $0.weight != "main" && $0.props?["menu"]?.stringValue == nil }
            if !rest.isEmpty { ActionMenu(actions: rest) }
        }
    }

    private func shortcut(_ a: Action) -> KeyboardShortcut? {
        // A key never runs a vocabulary kind (spec 6.1.4).
        guard let k = a.key, a.kind.flatMap({ TypeName($0) }) == nil, k.count == 1, let c = k.first, c.isLetter || c.isNumber else { return nil }
        return KeyboardShortcut(KeyEquivalent(c), modifiers: .command)
    }
}

/// The bulk actions for the selection (spec 6.8).
struct BulkBar: View {
    @Environment(\.halyardStrings) private var s
    @Environment(PageContext.self) private var context

    var body: some View {
        let entries = context.bulkEntries
        HStack {
            Text(verbatim: s.selected(context.selection.count)).foregroundStyle(.secondary)
            Spacer()
            ForEach(entries, id: \.action.id) { e in
                Button(role: isDanger(e.action) ? .destructive : nil) {
                    context.performBulk(e.action, shown: e.subjects)
                } label: {
                    Text(verbatim: context.bulkLabel(e.action.label, e.subjects.count))
                }
                .buttonStyle(.bordered)
            }
        }
        .padding(.horizontal)
        .padding(.vertical, 8)
        .background(.bar)
    }
}

/// The page body: a registered lens, or the list layout.
struct PageContent: View {
    @Environment(\.halyardStrings) private var s
    let page: Page
    @Environment(PageContext.self) private var context

    var body: some View {
        if let root = context.resolver?.root {
            let lens = page.lens.flatMap { context.renderers.lenses[$0] }
            if let lens, let view = lens(page, root, context) {
                view
            } else {
                ListLayout(page: page, root: root)
            }
        } else {
            ContentUnavailableView(s(.cannotShow), systemImage: "exclamationmark.triangle")
        }
    }
}

/// The default layout: the outline of the page as a list (spec 13).
/// Gives focus back to the block whose action opened an overlay page the
/// user closed (spec 10.2.3). A modifier of its own keeps the page's body
/// quick to type-check.
private struct ReturnsFocus: ViewModifier {
    let context: PageContext

    func body(content: Content) -> some View {
        content.onChange(of: context.hooks.focusReturn()?.token) { context.returnFocus(context.hooks.focusReturn()) }
    }
}

struct ListLayout: View {
    let page: Page
    let root: TreeNode
    @Environment(PageContext.self) private var context
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let session = context.session
        ScrollViewReader { proxy in
            SelectableList {
                if !session.problems.isEmpty { Notices(problems: session.problems, refused: true) }
                if !session.warnings.isEmpty || !(page.warnings ?? []).isEmpty {
                    Notices(problems: session.warnings + (page.warnings ?? []), refused: false)
                }
                if root.children.isEmpty { Section {} }
                // Root children in tree order (core 4.6): a run of blocks is one section.
                ForEach(rootParts(root.children)) { part in
                    if let m = part.markup, m.isLayout {
                        // Layout markup (core 4): no header, no group.
                        Section { Nodes(nodes: [part.nodes[0]], depth: 0) }
                    } else if let m = part.markup {
                        Section {
                            Nodes(nodes: part.nodes[0].children, depth: 0, level: 1, placedBy: m)
                            FormActions(markup: m.id)
                        } header: {
                            MarkupHeader(markup: m).id(m.id)
                        }
                    } else {
                        Section {
                            ForEach(part.nodes, id: \.block!.id) { BlockRow(block: $0.block!) }
                        }
                    }
                }
                Links(page: page)
            }
            #if os(iOS)
            .listStyle(.insetGrouped)
            #endif
            .refreshable {
                session.submits.invalidate()
                _ = try? await session.load()
            }
            // Rows keep their identity across frames (match key, else id), so a
            // live insert, move or removal animates in place (spec 4.5).
            .animation(reduceMotion ? nil : .smooth(duration: 0.35), value: page)
            .onChange(of: context.returning?.token) {
                guard let id = context.returning?.block else { return }
                withAnimation(reduceMotion ? nil : .default) { proxy.scrollTo(id, anchor: .center) }
            }
            .onChange(of: session.focus) {
                guard let id = context.session.takeFocus(), !context.ignoresFocus else { return }
                withAnimation { proxy.scrollTo(id, anchor: .center) }
                context.highlighted = id
                Task {
                    try? await Task.sleep(for: .seconds(1.5))
                    if context.highlighted == id { context.highlighted = nil }
                }
            }
        }
    }
}

/// A list that takes a multiple selection while the page is selecting (spec 6.8).
public struct SelectableList<Content: View>: View {
    @ViewBuilder let content: () -> Content
    @Environment(PageContext.self) private var context

    public init(@ViewBuilder content: @escaping () -> Content) { self.content = content }

    public var body: some View {
        @Bindable var context = context
        if context.selecting {
            List(selection: Binding(get: { context.selection }, set: { context.setSelection($0) }), content: content)
        } else {
            List(content: content)
        }
    }
}

/// A part of the root: one markup node, or a run of blocks.
struct RootPart: Identifiable {
    let id: String
    let markup: Markup?
    let nodes: [TreeNode]
}

/// The root's children as parts in tree order: each markup alone, and each
/// run of blocks between them together.
func rootParts(_ list: [TreeNode]) -> [RootPart] {
    var out: [RootPart] = []
    var run: [TreeNode] = []
    func flush() {
        guard let first = run.first?.block else { return }
        out.append(RootPart(id: "b:" + first.id.string, markup: nil, nodes: run))
        run = []
    }
    for n in list {
        if n.block != nil {
            run.append(n)
        } else if let m = n.markup {
            flush()
            out.append(RootPart(id: "m:" + m.id.string, markup: m, nodes: [n]))
        }
    }
    flush()
    return out
}

/// Markup nested deeper than this is drawn flat, as on the web.
let maxDepth = 64

/// Every block below list, in tree order, without markup.
func flatBlocks(_ list: [TreeNode]) -> [Block] {
    var out: [Block] = []
    var stack = Array(list.reversed())
    while let n = stack.popLast() {
        if let b = n.block { out.append(b) } else { stack.append(contentsOf: n.children.reversed()) }
    }
    return out
}

/// The children of a markup entry. Nested markup shows as an indented
/// header row. When placedBy has a placement, the children are one row,
/// placed by it (core 4.6).
struct Nodes: View {
    let nodes: [TreeNode]
    let depth: Int
    /// How many markup levels are above nodes.
    var level = 0
    /// The markup whose children nodes are.
    var placedBy: Markup? = nil

    @Environment(PageContext.self) private var context

    var body: some View {
        let keys = context.keys
        if level >= maxDepth {
            ForEach(flatBlocks(nodes)) { b in BlockRow(block: b).padding(.leading, CGFloat(depth) * 16) }
        } else if let m = placedBy, let layout = placement(m) {
            PlacedRow(markup: m, nodes: nodes, layout: layout, level: level)
                .padding(.leading, CGFloat(depth) * 16)
        } else {
            ForEach(nodes.map { (keys.identity($0), $0) }, id: \.0) { _, n in
                if let b = n.block {
                    BlockRow(block: b).padding(.leading, CGFloat(depth) * 16)
                } else if let m = n.markup, m.isLayout {
                    Nodes(nodes: n.children, depth: depth, level: level + 1, placedBy: m)
                } else if let m = n.markup {
                    MarkupHeader(markup: m).padding(.leading, CGFloat(depth) * 16).id(m.id)
                    Nodes(nodes: n.children, depth: depth + 1, level: level + 1, placedBy: m)
                    FormActions(markup: m.id).padding(.leading, CGFloat(depth + 1) * 16)
                }
            }
        }
    }

    /// The layout that places m's children, or nil to draw them as rows: no
    /// placement, props that do not decode, or a page that is selecting,
    /// because a list selects whole rows (spec 6.8).
    private func placement(_ m: Markup) -> AnyLayout? {
        guard !context.selecting, !nodes.isEmpty, let place = context.renderers.placements[m.kind] else { return nil }
        return place(m, nodes, context)
    }
}

/// The children of placed markup as one list row: each child is a cell, in
/// block order, inside the markup's decorations.
struct PlacedRow: View {
    let markup: Markup
    let nodes: [TreeNode]
    let layout: AnyLayout
    let level: Int

    @Environment(PageContext.self) private var context

    var body: some View {
        let keys = context.keys
        layout {
            ForEach(nodes.map { (keys.identity($0), $0) }, id: \.0) { _, n in
                PlacedCell(node: n, level: level)
            }
        }
        // In a list row every default-style button fires on a tap; borderless ones fire alone.
        .buttonStyle(.borderless)
        .modifier(Decorated(markup: markup))
    }
}

/// One cell of placed markup: a block as its row, labelled markup as its
/// section, unlabelled markup as its own children.
struct PlacedCell: View {
    let node: TreeNode
    let level: Int

    @Environment(PageContext.self) private var context

    var body: some View {
        if let b = node.block {
            BlockRow(block: b)
                // A list row background does nothing inside a cell.
                .background(context.highlighted == b.id ? Color.accentColor.opacity(0.15) : nil)
        } else if let m = node.markup, m.isLayout {
            VStack(alignment: .leading) { Nodes(nodes: node.children, depth: 0, level: level + 1, placedBy: m) }
        } else if let m = node.markup {
            VStack(alignment: .leading) {
                MarkupHeader(markup: m).id(m.id)
                Nodes(nodes: node.children, depth: 0, level: level + 1, placedBy: m)
                FormActions(markup: m.id)
            }
        }
    }
}

/// The header of a markup entry: the registered view, or its label, with its actions.
struct MarkupHeader: View {
    let markup: Markup
    @Environment(PageContext.self) private var context

    var body: some View {
        let r = context.renderers
        // Form actions on this markup are drawn after its last block, not here (spec 6.5).
        let actions = context.markupActions(markup.id).filter { !$0.isFormAction }
        let custom = r.markup[markup.kind].flatMap { $0(markup, context) }
        if custom == nil && context.repeatsTitle(markup) {
            // The form's label repeats the page title (spec 6.5).
            EmptyView()
        } else {
            header(custom, actions)
        }
    }

    @ViewBuilder private func header(_ custom: AnyView?, _ actions: [Action]) -> some View {
        let r = context.renderers
        HStack {
            Group {
                if let v = custom {
                    v
                } else if r.draws(.markup, markup.kind) {
                    Text(verbatim: markup.name ?? "")
                } else {
                    Unsupported(label: markup.name, type: markup.kind)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(MoveSource(key: context.keys.markup[markup.id]))
            if !actions.isEmpty { ActionMenu(actions: actions, subject: markup.id) }
        }
        .modifier(Decorated(markup: markup))
        .reviewTarget(markup.id)
    }
}

/// The form actions scoped to markup, after its last block, in action
/// order (spec 6.5). The markup may be their form or any other, such as an
/// aside. Each sends the form it names.
struct FormActions: View {
    let markup: ID
    @Environment(PageContext.self) private var context

    var body: some View {
        // An autosave action has no button (spec 6.5.4); markupActions leaves it out.
        let actions = context.markupActions(markup).filter(\.isFormAction)
        if !actions.isEmpty {
            HStack {
                ForEach(actions) { a in
                    if a.weight == "main" {
                        Button(role: isDanger(a) ? .destructive : nil) { context.perform(a) } label: {
                            Text(verbatim: a.label)
                        }
                        .buttonStyle(.borderedProminent)
                    } else {
                        Button(role: isDanger(a) ? .destructive : nil) { context.perform(a) } label: {
                            Text(verbatim: a.label)
                        }
                        .buttonStyle(.bordered)
                    }
                }
            }
        }
    }
}

private struct Decorated: ViewModifier {
    let markup: Markup
    @Environment(PageContext.self) private var context

    func body(content: Content) -> some View {
        context.renderers.decorate(AnyView(content), .markup, markup.kind, markup.decor)
    }
}

/// The page's links, by kind.
struct Links: View {
    @Environment(\.halyardStrings) private var s
    let page: Page
    @Environment(PageContext.self) private var context

    var body: some View {
        // A block without a label is the neutral word, never its id (spec 3).
        let names = Dictionary(page.blocks.map { ($0.id, $0.name ?? s(.item)) }, uniquingKeysWith: { a, _ in a })
        let links = (page.links ?? []).filter { names[$0.from] != nil && names[$0.to] != nil }
        if !links.isEmpty {
            Section(s(.links)) {
                ForEach(Array(links.enumerated()), id: \.offset) { _, l in
                    if let custom = context.renderers.links[l.kind], let v = custom(l, context) {
                        v
                    } else {
                    VStack(alignment: .leading) {
                        Text(verbatim: "\(names[l.from] ?? "") → \(names[l.to] ?? "")")
                        Text(verbatim: context.renderers.draws(.link, l.kind) ? l.name : "\(s(.unsupported)): \(l.kind)")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    }
                }
            }
        }
    }
}

/// Refusals or warnings.
struct Notices: View {
    let problems: [Problem]
    let refused: Bool

    var body: some View {
        Section {
            ForEach(Array(problems.enumerated()), id: \.offset) { _, p in
                Label {
                    Text(verbatim: p.detail ?? p.code)
                } icon: {
                    Image(systemName: refused ? "xmark.octagon" : "exclamationmark.triangle")
                        .foregroundStyle(refused ? .red : .orange)
                }
            }
        }
    }
}

/// Says that the screen's page may be out of date: its held page could not
/// be fetched, or its stream failed and has not opened for a few seconds.
/// A live page shows nothing. Try again reconnects at once.
struct ConnectionNotice: View {
    @Environment(\.halyardStrings) private var s
    @Environment(PageContext.self) private var context
    @State private var lostLong = false

    /// How long a failed stream may stay closed before the notice shows.
    static let grace: Duration = .seconds(3)

    var body: some View {
        let session = context.session
        let lost = session.connectionLost && session.page != nil && session.gone == nil
        Group {
            if (session.stale && session.held != nil) || (lost && lostLong) {
                HStack {
                    Label(s(.notUpToDate), systemImage: "exclamationmark.triangle")
                    Spacer()
                    Button(s(.tryAgain)) {
                        if !session.retry() { Task { _ = try? await session.load() } }
                    }
                }
                .font(.subheadline)
                .padding(.horizontal)
                .padding(.vertical, 8)
                .background(.bar)
            }
        }
        .task(id: lost) {
            lostLong = false
            guard lost else { return }
            try? await Task.sleep(for: Self.grace)
            if !Task.isCancelled { lostLong = true }
        }
    }
}

/// Asks an action's `confirm` question before it runs (spec 6.1.5).
private struct ActionConfirmDialog: ViewModifier {
    let context: PageContext

    func body(content: Content) -> some View {
        content.confirmationDialog(
            Text(verbatim: context.actionConfirm?.action.confirm ?? ""),
            isPresented: Binding(get: { context.actionConfirm != nil }, set: { shown in
                guard !shown, let c = context.actionConfirm else { return }
                // A dismissal that is not a tap on the action cancels it. The
                // tap may come after the dismissal, so the cancel waits a turn.
                Task { @MainActor in c.cancel() }
                context.actionConfirm = nil
            }),
            titleVisibility: .visible,
            presenting: context.actionConfirm
        ) { c in
            Button(role: isDanger(c.action) ? .destructive : nil) { c.run() } label: {
                Text(verbatim: c.action.label)
            }
        }
    }
}
