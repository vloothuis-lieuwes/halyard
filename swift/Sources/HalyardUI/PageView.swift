import Halyard
import SwiftUI

/// One page, kept live while it is shown. It loads the page, follows the
/// stream and stops when the view goes away or the app goes to the background.
public struct PageView: View {
    @State private var context: PageContext
    private let epoch: Int
    private let prefetcher: Prefetcher?
    private let onGone: (Problem) -> Void
    @Environment(\.halyardActive) private var active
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
        queue: SubmitQueue? = nil, prefetcher: Prefetcher? = nil, hooks: ScreenHooks, onGone: @escaping (Problem) -> Void)
    {
        // All pages of one client share its submit queue (spec 7.3).
        let session = PageSession(client: client, path: path, options: renderers.optimisticOptions, queue: queue)
        _context = State(initialValue: PageContext(session: session, renderers: renderers, client: client,
            region: region, hooks: hooks))
        self.epoch = epoch
        self.prefetcher = prefetcher
        self.onGone = onGone
    }

    private func reloadIfStatic() {
        let session = context.session
        guard session.isStatic, session.confirmed != nil, session.gone == nil else { return }
        Task { _ = try? await session.load() }
    }

    public var body: some View {
        @Bindable var context = context
        let session = context.session
        Group {
            if let gone = session.gone {
                ContentUnavailableView {
                    Label("Not available", systemImage: "eye.slash")
                } description: {
                    Text(verbatim: gone.detail ?? "This page is no longer available.")
                }
            } else if let page = session.page {
                PageContent(page: page)
            } else if session.streamError != nil {
                ContentUnavailableView {
                    Label("Cannot load the page", systemImage: "wifi.exclamationmark")
                } description: {
                    Text("Trying again.")
                }
            } else {
                ProgressView()
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if context.region == nil, session.gone == nil { FilterBar() }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if session.stale, session.held != nil {
                HStack {
                    Label("Not up to date", systemImage: "exclamationmark.triangle")
                    Spacer()
                    Button("Try again") { Task { _ = try? await session.load() } }
                }
                .padding(.horizontal)
                .padding(.vertical, 8)
                .background(.bar)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if context.selecting { BulkBar() }
        }
        #if os(iOS)
        .environment(\.editMode, .constant(context.selecting ? .active : .inactive))
        #endif
        .navigationTitle(Text(verbatim: session.page?.title ?? ""))
        .toolbar { if context.region == nil { PageToolbar() } }
        .task(id: TaskKey(epoch: epoch, active: active)) {
            guard active else { return }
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
        }
        .onChange(of: session.gone) {
            if let gone = session.gone { onGone(gone) }
        }
        .sheet(item: $context.form) { FormSheet(request: $0) }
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
            Text(verbatim: context.bulkConfirm.map { "\($0.action.label): \($0.subjects.count) items" } ?? ""),
            isPresented: Binding(get: { context.bulkConfirm != nil }, set: { if !$0 { context.bulkConfirm = nil } }),
            titleVisibility: .visible,
            presenting: context.bulkConfirm
        ) { c in
            Button { context.confirmBulk(c) } label: {
                Text(verbatim: context.bulkLabel(c.action.label, c.subjects.count))
            }
        } message: { _ in
            Text("The selection changed. Run the action on these items?")
        }
        .modifier(ActionConfirmDialog(context: context))
        .alert(Text("Error"), isPresented: Binding(get: { context.error != nil }, set: { if !$0 { context.error = nil } })) {
        } message: {
            Text(verbatim: context.error ?? "")
        }
        .alert(Text("Open this link?"),
            isPresented: Binding(get: { context.external != nil }, set: { if !$0 { context.external = nil } }),
            presenting: context.external
        ) { url in
            Button("Open") { systemOpen(url) }
            Button("Cancel", role: .cancel) {}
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

private struct TaskKey: Hashable {
    let epoch: Int
    let active: Bool
}

/// The page actions in the toolbar: `main` actions as buttons, the rest in a
/// menu. Query forms are in the filter bar. Bulk actions add a select button.
struct PageToolbar: ToolbarContent {
    @Environment(PageContext.self) private var context

    var body: some ToolbarContent {
        let session = context.session
        let actions = context.pageActions.filter { !isQueryForm($0) }
        ToolbarItemGroup(placement: .primaryAction) {
            StreamBadge(state: session.stream, pending: !session.pending.isEmpty)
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
                Button(context.selecting ? "Done" : "Select") {
                    context.selecting.toggle()
                    if !context.selecting { context.setSelection([]) }
                }
            }
            let rest = actions.filter { $0.weight != "main" && $0.props?["menu"]?.stringValue == nil }
            if !rest.isEmpty { ActionMenu(actions: rest) }
        }
    }

    private func shortcut(_ a: Action) -> KeyboardShortcut? {
        guard let k = a.key, k.count == 1, let c = k.first, c.isLetter || c.isNumber else { return nil }
        return KeyboardShortcut(KeyEquivalent(c), modifiers: .command)
    }
}

/// The page's query forms as a bar of inputs under the title (spec 6.5.1).
/// Changing a value opens the form's path at once.
struct FilterBar: View {
    @Environment(PageContext.self) private var context

    var body: some View {
        let forms = context.pageActions.filter { isQueryForm($0) && !($0.form ?? []).contains { $0.type == "file" } }
        if !forms.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 12) {
                    ForEach(forms) { form in QueryForm(action: form) }
                }
                .padding(.horizontal)
                .padding(.vertical, 8)
            }
            .background(.bar)
        }
    }
}

/// One query form drawn inline: a search field, menus for choices, toggles.
struct QueryForm: View {
    let action: Action
    @Environment(PageContext.self) private var context
    @State private var text: [String: String] = [:]

    var body: some View {
        HStack(spacing: 8) {
            ForEach(Array((action.form ?? []).enumerated()), id: \.offset) { _, input in
                field(input)
            }
        }
    }

    private func go(_ name: String, _ value: JSONValue?) {
        context.openQuery(action, Performance(values: [name: value ?? .null]))
    }

    @ViewBuilder
    private func field(_ input: Input) -> some View {
        switch input.type {
        case "choice":
            let current = input.value?.stringValue ?? ""
            Menu {
                if input.required != true {
                    Button { go(input.name, .null) } label: { Text("Any") }
                }
                ForEach(Array((input.choices ?? []).enumerated()), id: \.offset) { _, c in
                    Button { go(input.name, .string(c.value)) } label: {
                        if c.value == current { Label { Text(verbatim: c.label) } icon: { Image(systemName: "checkmark") } }
                        else { Text(verbatim: c.label) }
                    }
                }
            } label: {
                let chosen = input.choices?.first { $0.value == current }?.label
                Text(verbatim: "\(input.label): \(chosen ?? (input.required == true ? "Choose" : "Any"))")
            }
            .fixedSize()
        case "multichoice":
            let current = (input.value?.arrayValue ?? []).compactMap(\.stringValue)
            Menu {
                ForEach(Array((input.choices ?? []).enumerated()), id: \.offset) { _, c in
                    Button {
                        var next = current.filter { $0 != c.value }
                        if !current.contains(c.value) { next.append(c.value) }
                        go(input.name, .array(next.map(JSONValue.string)))
                    } label: {
                        if current.contains(c.value) { Label { Text(verbatim: c.label) } icon: { Image(systemName: "checkmark") } }
                        else { Text(verbatim: c.label) }
                    }
                }
            } label: {
                Text(verbatim: current.isEmpty ? input.label : "\(input.label) (\(current.count))")
            }
            .fixedSize()
        case "boolean":
            Toggle(isOn: Binding(get: { input.value?.boolValue ?? false }, set: { go(input.name, .bool($0)) })) {
                Text(verbatim: input.label)
            }
            .fixedSize()
        default:
            TextField(text: Binding(get: { text[input.name] ?? input.value?.stringValue ?? "" }, set: { text[input.name] = $0 }),
                prompt: Text(verbatim: input.label)) { Text(verbatim: input.label) }
                .textFieldStyle(.roundedBorder)
                .frame(minWidth: 160, maxWidth: 280)
                .onSubmit { go(input.name, .string(text[input.name] ?? "")) }
        }
    }
}

/// The bulk actions for the selection (spec 6.8).
struct BulkBar: View {
    @Environment(PageContext.self) private var context

    var body: some View {
        let entries = context.bulkEntries
        HStack {
            Text("\(context.selection.count) selected").foregroundStyle(.secondary)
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
            ContentUnavailableView("This page cannot be shown", systemImage: "exclamationmark.triangle")
        }
    }
}

/// The default layout: the outline of the page as a list (spec 13).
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
                let loose = root.children.filter { $0.block != nil }
                if !loose.isEmpty || root.children.isEmpty {
                    Section {
                        ForEach(loose, id: \.block!.id) { BlockRow(block: $0.block!) }
                    }
                }
                ForEach(root.children.compactMap(\.markup), id: \.id) { m in
                    if let node = root.children.first(where: { $0.markup?.id == m.id }), m.isLayout {
                        // Layout markup (core 4): no header, no group.
                        Section { Nodes(nodes: node.children, depth: 0) }
                    } else if let node = root.children.first(where: { $0.markup?.id == m.id }) {
                        Section {
                            Nodes(nodes: node.children, depth: 0)
                        } header: {
                            MarkupHeader(markup: m).id(m.id)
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
            .onChange(of: session.focus) {
                guard let id = context.session.takeFocus() else { return }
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

/// The children of a markup entry. Nested markup shows as an indented header row.
struct Nodes: View {
    let nodes: [TreeNode]
    let depth: Int

    @Environment(PageContext.self) private var context

    var body: some View {
        let keys = context.keys
        ForEach(nodes.map { (keys.identity($0), $0) }, id: \.0) { _, n in
            if let b = n.block {
                BlockRow(block: b).padding(.leading, CGFloat(depth) * 16)
            } else if let m = n.markup, m.isLayout {
                Nodes(nodes: n.children, depth: depth)
            } else if let m = n.markup {
                MarkupHeader(markup: m).padding(.leading, CGFloat(depth) * 16).id(m.id)
                Nodes(nodes: n.children, depth: depth + 1)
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
        let actions = context.markupActions(markup.id)
        HStack {
            Group {
                if let custom = r.markup[markup.kind], let v = custom(markup, context) {
                    v
                } else if r.draws(.markup, markup.kind) {
                    Text(verbatim: markup.name)
                } else {
                    Unsupported(label: markup.name, type: markup.kind)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(MoveSource(key: context.keys.markup[markup.id]))
            if !actions.isEmpty { ActionMenu(actions: actions, subject: markup.id) }
        }
        .modifier(Decorated(markup: markup))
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
    let page: Page
    @Environment(PageContext.self) private var context

    var body: some View {
        let names = Dictionary(page.blocks.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a })
        let links = (page.links ?? []).filter { names[$0.from] != nil && names[$0.to] != nil }
        if !links.isEmpty {
            Section("Links") {
                ForEach(Array(links.enumerated()), id: \.offset) { _, l in
                    if let custom = context.renderers.links[l.kind], let v = custom(l, context) {
                        v
                    } else {
                    VStack(alignment: .leading) {
                        Text(verbatim: "\(names[l.from] ?? "") → \(names[l.to] ?? "")")
                        Text(verbatim: context.renderers.draws(.link, l.kind) ? l.name : "Unsupported: \(l.kind)")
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

/// Shows whether the page is live.
struct StreamBadge: View {
    let state: StreamState
    let pending: Bool

    var body: some View {
        if pending {
            ProgressView().accessibilityLabel("Sending")
        } else {
            switch state {
            case .live:
                Image(systemName: "dot.radiowaves.left.and.right").foregroundStyle(.green)
                    .accessibilityLabel("Live")
            case .connecting, .reconnecting:
                Image(systemName: "dot.radiowaves.left.and.right").foregroundStyle(.secondary)
                    .accessibilityLabel("Connecting")
            case .idle:
                EmptyView()
            }
        }
    }
}

/// Asks an action's `confirm` question before it runs (spec 6.1.5).
private struct ActionConfirmDialog: ViewModifier {
    let context: PageContext

    func body(content: Content) -> some View {
        content.confirmationDialog(
            Text(verbatim: context.actionConfirm?.action.confirm ?? ""),
            isPresented: Binding(get: { context.actionConfirm != nil }, set: { if !$0 { context.actionConfirm = nil } }),
            titleVisibility: .visible,
            presenting: context.actionConfirm
        ) { c in
            Button(role: isDanger(c.action) ? .destructive : nil) { c.run() } label: {
                Text(verbatim: c.action.label)
            }
        }
    }
}
