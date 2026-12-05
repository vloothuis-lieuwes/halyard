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

    /// The identity of a row within its page: its kind, id and usable key,
    /// compared byte for byte. A row keeps its identity across frames only
    /// when its id and key both stay, so focus and menus never move to an
    /// item with another id (spec 4.5). An id change is drawn as a removal
    /// and an insertion.
    func identity(_ n: TreeNode) -> RowID {
        if let b = n.block { return RowID(kind: 0, id: b.id, key: blocks[b.id].map { ID($0) }) }
        if let m = n.markup { return RowID(kind: 1, id: m.id, key: markup[m.id].map { ID($0) }) }
        return RowID(kind: 2, id: "", key: nil)
    }
}

/// See `MatchKeys.identity`.
struct RowID: Hashable {
    let kind: Int
    let id: ID
    let key: ID?
}

/// The id of a zoom source: the page it is on and its key, compared byte for
/// byte, so the same key on two screens of the stack does not pair.
struct MoveID: Hashable, Sendable {
    let path: ID
    let key: ID
}

func moveSourceID(path: String, key: String) -> MoveID { MoveID(path: ID(path), key: ID(key)) }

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
        if let key, let namespace, context.region == nil, #available(iOS 18, *) {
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
    let source: MoveID?
    let namespace: Namespace.ID?

    func body(content: Content) -> some View {
        #if os(iOS)
        if let source, let namespace, #available(iOS 18, *) {
            // An inline title from the start: with the large title inherited
            // from the screen below, the page lays out lower during the zoom
            // and jumps when the bar settles at the end.
            content.navigationTransition(.zoom(sourceID: source, in: namespace))
                .navigationBarTitleDisplayMode(.inline)
        } else {
            content
        }
        #else
        content
        #endif
    }
}
