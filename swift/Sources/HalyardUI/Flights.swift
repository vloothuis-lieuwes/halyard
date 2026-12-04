import Halyard
import SwiftUI

/// The match keys of one page that pair items (spec 2.2): non-empty, at most
/// 128 bytes, and used once on the page. Others are ignored.
struct MatchKeys {
    static let maxBytes = 128
    private(set) var blocks: [ID: String] = [:]
    private(set) var markup: [ID: String] = [:]

    init(_ page: Page?) {
        guard let page else { return }
        var count: [ID: Int] = [:]
        for k in page.blocks.compactMap(\.match) + (page.markup ?? []).compactMap(\.match) { count[ID(k), default: 0] += 1 }
        let usable = { (k: String?) -> String? in
            guard let k, !k.isEmpty, k.utf8.count <= Self.maxBytes, count[ID(k)] == 1 else { return nil }
            return k
        }
        for b in page.blocks { blocks[b.id] = usable(b.match) }
        for m in page.markup ?? [] { markup[m.id] = usable(m.match) }
    }

    /// The identity of a tree node within its page: its key, else its id.
    func identity(_ n: TreeNode) -> String {
        if let b = n.block { return blocks[b.id].map { "bk:" + $0 } ?? "bi:" + b.id.string }
        if let m = n.markup { return markup[m.id].map { "mk:" + $0 } ?? "mi:" + m.id.string }
        return ""
    }
}

/// The id of a zoom source: the page it is on and its key, so the same key on
/// two screens of the stack never pairs the wrong item.
func moveSourceID(path: String, key: String) -> String { path + "\u{0}" + key }

extension EnvironmentValues {
    /// The namespace of the zoom transitions between screens (iOS 18).
    @Entry var halyardMoves: Namespace.ID? = nil
}

/// Marks an item with a match key as the source of a zoom to the screen it opens.
struct MoveSource: ViewModifier {
    let key: String?
    @Environment(PageContext.self) private var context
    @Environment(\.halyardMoves) private var namespace

    func body(content: Content) -> some View {
        #if os(iOS)
        if let key, let namespace, !context.isSide, #available(iOS 18, *) {
            content.matchedTransitionSource(id: moveSourceID(path: context.session.path, key: key), in: namespace)
        } else {
            content
        }
        #else
        content
        #endif
    }
}

/// Zooms a screen in from the item it was opened from (iOS 18). Back and the
/// interactive swipe back reverse it. Without a source the push is the
/// system's usual one.
struct MoveDestination: ViewModifier {
    let source: String?
    let namespace: Namespace.ID?

    func body(content: Content) -> some View {
        #if os(iOS)
        if let source, let namespace, #available(iOS 18, *) {
            content.navigationTransition(.zoom(sourceID: source, in: namespace))
        } else {
            content
        }
        #else
        content
        #endif
    }
}
