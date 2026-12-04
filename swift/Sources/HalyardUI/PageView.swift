import Halyard
import SwiftUI

/// One page, kept live while it is shown. It loads the page, follows the
/// stream and stops when the view goes away.
public struct PageView: View {
    @State private var context: PageContext

    /// - Parameter navigate: Opens a path. `replace` is true when this page is gone and should leave the history.
    @MainActor
    public init(path: String, client: any SessionClient, renderers: Renderers,
        navigate: @escaping (_ path: String, _ replace: Bool) -> Void)
    {
        let session = PageSession(client: client, path: path, options: renderers.optimisticOptions)
        _context = State(initialValue: PageContext(session: session, renderers: renderers, navigate: navigate))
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
        .navigationTitle(Text(verbatim: session.page?.title ?? ""))
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                StreamBadge(state: session.stream, pending: !session.pending.isEmpty)
                let actions = context.pageActions
                if !actions.isEmpty { ActionMenu(actions: actions) }
            }
        }
        .task { await session.watch() }
        .sheet(item: $context.form) { FormSheet(request: $0) }
        .confirmationDialog(
            Text(verbatim: context.targets?.action.label ?? ""),
            isPresented: Binding(get: { context.targets != nil }, set: { if !$0 { context.targets = nil } }),
            presenting: context.targets
        ) { request in
            ForEach(request.targets, id: \.id) { t in
                Button { context.perform(request.action, subject: request.subject, target: t.id) } label: {
                    Text(verbatim: t.label)
                }
            }
        }
        .alert(Text("Error"), isPresented: Binding(get: { context.error != nil }, set: { if !$0 { context.error = nil } })) {
        } message: {
            Text(verbatim: context.error ?? "")
        }
        .environment(context)
    }
}

/// The page body: a registered lens, or the list layout.
struct PageContent: View {
    let page: Page
    @Environment(PageContext.self) private var context

    var body: some View {
        if let root = context.resolver?.root {
            let lens = page.lens.flatMap { context.renderers.lenses[TypeName.canonical($0)] }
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

    var body: some View {
        let session = context.session
        ScrollViewReader { proxy in
            List {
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
                    if let node = root.children.first(where: { $0.markup?.id == m.id }) {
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
            .refreshable { _ = try? await session.load() }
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

/// The children of a markup entry. Nested markup shows as an indented header row.
struct Nodes: View {
    let nodes: [TreeNode]
    let depth: Int

    var body: some View {
        ForEach(Array(nodes.enumerated()), id: \.offset) { _, n in
            if let b = n.block {
                BlockRow(block: b).padding(.leading, CGFloat(depth) * 16)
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
                if let custom = r.markup[TypeName.canonical(markup.kind)], let v = custom(markup, context) {
                    v
                } else if r.draws(.markup, markup.kind) {
                    Text(verbatim: markup.name)
                } else {
                    Unsupported(label: markup.name, type: markup.kind)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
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
