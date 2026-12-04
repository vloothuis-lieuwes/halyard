import Halyard
import SwiftUI

/// A whole Halyard client: the side page or the shell's navigation beside a
/// stack of live screens.
///
///     HalyardApp(server: url, renderers: Renderers(vocabularies: [Tasks.self]))
///
/// On a wide screen the side page is the sidebar of a split view. On a
/// phone the sidebar is a list that pushes screens. A `task` screen shows
/// as a sheet. Pages stop their streams while the app is in the background
/// and reconnect when it returns.
public struct HalyardApp: View {
    private let client: HalyardClient?
    private let renderers: Renderers
    private let settings: (() -> Void)?
    private let start: String?
    @State private var navigator = Navigator()
    @State private var shell: Shell?
    @State private var failed = false
    @State private var column = NavigationSplitViewColumn.sidebar
    /// The sidebar stays visible on wide screens, as in the web layout.
    @State private var visibility = NavigationSplitViewVisibility.all
    @State private var epoch = 0
    @Environment(\.scenePhase) private var phase

    /// - Parameters:
    ///   - server: Base URL of the server. Plain `http` only to loopback, unless `allowInsecure`.
    ///   - token: Sent as a bearer token when it returns a value.
    ///   - settings: When set, the sidebar offers a settings button that calls it.
    ///   - start: The first screen instead of the shell's home, such as a restored path.
    @MainActor
    public init(server: URL, renderers: Renderers = Renderers(), allowInsecure: Bool = false,
        token: (@Sendable () async -> String?)? = nil, settings: (() -> Void)? = nil, start: String? = nil)
    {
        self.renderers = renderers
        self.settings = settings
        self.start = start
        // PageSession applies every frame through applyFrame, so it takes edit frames too.
        client = try? HalyardClient(base: server,
            caps: renderers.caps + [editCap, navCap, sideCap, manyCap, uploadCap],
            allowInsecure: allowInsecure, token: token)
    }

    public var body: some View {
        if let client {
            let host = Host(client: client, renderers: renderers, navigator: navigator, epoch: epoch)
            NavigationSplitView(columnVisibility: $visibility, preferredCompactColumn: $column) {
                sidebar(host)
                    #if os(macOS)
                    .navigationSplitViewColumnWidth(min: 200, ideal: 240, max: 360)
                    #endif
                    .toolbar {
                        if let settings {
                            ToolbarItem {
                                Button(action: settings) { Label("Settings", systemImage: "gearshape") }
                            }
                        }
                    }
            } detail: {
                if !navigator.stack.isEmpty {
                    ScreenStack(host: host, start: 0)
                } else if failed {
                    ContentUnavailableView {
                        Label("Cannot reach the server", systemImage: "wifi.exclamationmark")
                    } actions: {
                        Button("Try again") { Task { await load(client) } }
                        if let settings { Button("Settings", action: settings) }
                    }
                } else {
                    ProgressView()
                }
            }
            .navigationSplitViewStyle(.balanced)
            .task { await load(client) }
            .onChange(of: navigator.resets) { column = .detail }
            .onChange(of: phase) { _, now in
                // Streams close in the background; returning bumps the epoch so they reconnect.
                if now == .active { epoch += 1 }
            }
            .environment(\.halyardActive, phase != .background)
            .confirmationDialog("Discard unsaved changes?",
                isPresented: Binding(get: { navigator.pendingReset != nil }, set: { if !$0 { navigator.pendingReset = nil } }),
                titleVisibility: .visible
            ) {
                Button("Discard", role: .destructive) {
                    if let p = navigator.pendingReset { navigator.reset(p, force: true) }
                }
                Button("Keep editing", role: .cancel) { navigator.pendingReset = nil }
            }
        } else {
            ContentUnavailableView {
                Label("The server address must use HTTPS", systemImage: "lock.slash")
            } actions: {
                if let settings { Button("Settings", action: settings) }
            }
        }
    }

    @ViewBuilder
    private func sidebar(_ host: Host) -> some View {
        if let side = navigator.side, navigator.sideGone != side {
            SidePane(host: host, path: side)
        } else {
            ShellNav(shell: shell, navigator: navigator)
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

/// The shell's static navigation, for servers without side pages.
struct ShellNav: View {
    let shell: Shell?
    let navigator: Navigator

    var body: some View {
        List {
            ForEach(groups, id: \.name) { group in
                Section {
                    ForEach(Array(group.items.enumerated()), id: \.offset) { _, item in
                        Button { navigator.reset(item.path) } label: {
                            Text(verbatim: item.label)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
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
