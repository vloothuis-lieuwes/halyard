import Halyard
import SwiftUI

/// The region id a menu page reports to its lens (spec 10.6). The menu is
/// no region, but it behaves as one: it sends no stack and its navigation
/// resets the screen stack. No region id can take this value.
public let menuRegion = "_menu"

/// The menu page of the top screen (spec 10.6), drawn before the leading
/// regions. It behaves as a leading region that shows 1 page and resets the
/// screen stack. When it fails it shows the problem with a way to try again;
/// the screen stays.
struct MenuPane: View {
    @Environment(\.halyardStrings) private var s
    let host: Host

    var body: some View {
        let nav = host.navigator
        if let problem = nav.menuProblem {
            ContentUnavailableView {
                Label(s(.notAvailable), systemImage: "exclamationmark.triangle")
            } description: {
                Text(verbatim: problem.detail ?? s(.cannotLoad))
            } actions: {
                Button(s(.tryAgain)) { nav.retryMenu() }
            }
        } else if let path = nav.menuPath {
            PageView(path: path, client: host.client, renderers: host.renderers, epoch: host.epoch, region: menuRegion,
                queue: host.queue,
                hooks: host.prefetching(ScreenHooks(
                    navigate: { n, _ in nav.applyMenu(n, path: path) },
                    reset: { nav.reset($0) },
                    shown: { nav.menuShown($0, path: path) },
                    // An entry action with a region opens there (spec 10.6); a query form is no entry.
                    openRegion: { id, to, by in
                        by == nil ? nav.openRegion(id, to, from: nil) : nav.openEntry(to, region: id)
                    },
                    inPlace: { nav.menuInPlace($0, from: path) }
                )), onGone: { nav.menuGone($0, path: path) })
            .id("\(menuRegion)/\(path)/\(nav.menuReloads)")
            .environment(\.halyardCurrentPath, nav.currentPath)
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text(verbatim: s(.menu)))
        }
    }
}

/// The entries of a menu page with a usable key (spec 10.4), each key from
/// the first entry that carries it.
func keyedEntries(_ page: Page?) -> [(key: Character, entry: MenuEntry)] {
    guard let page, let r = try? Resolver(page) else { return [] }
    var seen = Set<String>()
    var out: [(key: Character, entry: MenuEntry)] = []
    for e in r.menuEntries() {
        guard let k = e.action.key, validNavKey(k), seen.insert(k).inserted, let c = k.first else { continue }
        out.append((c, e))
    }
    return out
}

/// Command-Shift and a navigation key opens that menu entry (spec 10.4).
/// The buttons draw nothing; macOS and iPadOS list their shortcuts.
struct MenuKeyShortcuts: View {
    /// The menu page shown for the current screen.
    let page: Page?
    let open: (MenuEntry) -> Void

    var body: some View {
        ZStack {
            ForEach(keyedEntries(page), id: \.key) { k in
                Button(k.entry.label) { open(k.entry) }
                    .keyboardShortcut(KeyEquivalent(k.key), modifiers: [.command, .shift])
            }
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }
}
