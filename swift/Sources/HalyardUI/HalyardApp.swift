import Halyard
import SwiftUI

/// A whole Halyard client: the shell's navigation and live pages.
///
///     HalyardApp(server: url, renderers: Renderers(vocabularies: [Tasks.self]))
public struct HalyardApp: View {
    private let client: HalyardClient?
    private let renderers: Renderers
    @State private var shell: Shell?
    @State private var failed = false
    @State private var selection: String?
    @State private var stack: [PagePath] = []

    /// - Parameters:
    ///   - server: Base URL of the server. Plain `http` only to loopback, unless `allowInsecure`.
    ///   - token: Sent as a bearer token when it returns a value.
    @MainActor
    public init(server: URL, renderers: Renderers = Renderers(), allowInsecure: Bool = false,
        token: (@Sendable () async -> String?)? = nil)
    {
        self.renderers = renderers
        // PageSession applies every frame through applyFrame, so it takes edit frames too.
        client = try? HalyardClient(base: server, caps: renderers.caps + [editCap], allowInsecure: allowInsecure,
            token: token)
    }

    public var body: some View {
        if let client {
            NavigationSplitView(preferredCompactColumn: .constant(.detail)) {
                List(selection: $selection) {
                    ForEach(groups, id: \.name) { group in
                        Section {
                            ForEach(Array(group.items.enumerated()), id: \.offset) { _, item in
                                Text(verbatim: item.label).tag(item.path)
                            }
                        } header: {
                            if !group.name.isEmpty { Text(verbatim: group.name) }
                        }
                    }
                }
                .navigationTitle(Text(verbatim: shell?.title ?? ""))
            } detail: {
                NavigationStack(path: $stack) {
                    Group {
                        if let selection {
                            page(selection, client).id(selection)
                        } else if failed {
                            ContentUnavailableView {
                                Label("Cannot reach the server", systemImage: "wifi.exclamationmark")
                            } actions: {
                                Button("Try again") { Task { await load(client) } }
                            }
                        } else {
                            ProgressView()
                        }
                    }
                    .navigationDestination(for: PagePath.self) { page($0.path, client) }
                }
            }
            .task { await load(client) }
            .onChange(of: selection) { stack = [] }
        } else {
            ContentUnavailableView("The server address must use HTTPS", systemImage: "lock.slash")
        }
    }

    private func page(_ path: String, _ client: HalyardClient) -> some View {
        PageView(path: path, client: client, renderers: renderers) { next, replace in
            navigate(from: path, to: next, replace: replace)
        }
    }

    /// Opens next from the page at path. It acts only while that page is on top, so a late
    /// outcome cannot change a history the user has moved on from.
    private func navigate(from path: String, to next: String, replace: Bool) {
        let onTop = stack.last.map { $0.path == path } ?? (selection == path)
        guard onTop else { return }
        if replace, stack.isEmpty {
            selection = next  // The gone page is the root.
            return
        }
        if replace { stack.removeLast() }
        stack.append(PagePath(path: next))
    }

    private func load(_ client: HalyardClient) async {
        failed = false
        do {
            let s = try await client.shell()
            shell = s
            selection = selection ?? s.home ?? s.nav?.first?.path
        } catch {
            failed = true
        }
    }

    private var groups: [(name: String, items: [NavItem])] {
        var out: [(name: String, items: [NavItem])] = []
        for item in shell?.nav ?? [] {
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

struct PagePath: Hashable {
    let path: String
}
