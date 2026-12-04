import Halyard
import SwiftUI

/// The usable match keys of one page (spec 4.5): well formed and used once.
/// Others are ignored.
struct MatchKeys {
    private(set) var blocks: [ID: String] = [:]
    private(set) var markup: [ID: String] = [:]

    init(_ page: Page?) {
        guard let page else { return }
        let items = page.blocks.map { (id: $0.id, match: $0.match) } + (page.markup ?? []).map { (id: $0.id, match: $0.match) }
        let usable = usableMatches(items)
        let ownerOf = Dictionary(usable.map { ($1, $0) }, uniquingKeysWith: { a, _ in a })
        for b in page.blocks { blocks[b.id] = ownerOf[b.id] }
        for m in page.markup ?? [] { markup[m.id] = ownerOf[m.id] }
    }

    /// The identity of a tree node within its page: its usable key, else its
    /// id. This follows the two steps of pairing within one page (spec 4.5),
    /// except that a present but unusable key falls back to the id.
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
