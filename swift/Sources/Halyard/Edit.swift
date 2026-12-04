import Foundation

/// The caps name of a client that applies edit frames (spec 9.1).
public let editCap = "edit@1"

/// Structural changes (spec 9.1): ops on the tree, then replacements as in a patch.
public struct Edit: Codable, Equatable, Sendable {
    public var ops: [Op]?
    public var blocks: [Block]?
    public var markup: [Markup]?
    public var classes: [ID: BlockClass]?

    public init() {}
}

/// One tree operation of an edit (spec 9.1). Absent `into` is the root; absent `after` is the first place.
public struct Op: Codable, Equatable, Sendable {
    public var op: String
    public var id: ID?
    public var block: Block?
    public var markup: Markup?
    public var into: ID?
    public var after: ID?

    public init(op: String, id: ID? = nil) {
        self.op = op
        self.id = id
    }
}

private struct OpError: Error {}

private func nodeID(_ n: TreeNode) -> ID { n.block?.id ?? n.markup?.id ?? "" }

private func stripStructure(_ m: Markup) -> Markup {
    var m = m
    m.parent = nil
    m.start = nil
    m.end = nil
    m.at = nil
    return m
}

/// Applies replacements as a patch does (spec 9). False when one does not apply.
func replace(_ out: inout Page, _ blocks: [Block], _ markup: [Markup], _ classes: [ID: BlockClass]) -> Bool {
    // Index once, so a frame that replaces every item costs linear time.
    if !blocks.isEmpty {
        let at = Dictionary(out.blocks.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        for b in blocks {
            guard let i = at[b.id] else { return false }
            out.blocks[i] = b
        }
    }
    if !markup.isEmpty {
        let at = Dictionary((out.markup ?? []).enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        for m in markup {
            guard let i = at[m.id], let old = out.markup?[i], sameStructure(old, m) else { return false }
            out.markup?[i] = m
        }
    }
    if !classes.isEmpty { out.classes = (out.classes ?? [:]).merging(classes) { _, new in new } }
    return true
}

func sameStructure(_ a: Markup, _ b: Markup) -> Bool {
    a.id == b.id && (a.parent ?? "") == (b.parent ?? "") && (a.start ?? "") == (b.start ?? "")
        && (a.end ?? "") == (b.end ?? "") && (a.at ?? "") == (b.at ?? "")
}

/// The most ops an edit on page may have (spec 9.1). It bounds the work of one edit.
public func maxOps(_ page: Page) -> Int { page.blocks.count + (page.markup?.count ?? 0) + 64 }

private func setFlat(_ out: inout Page, _ root: TreeNode) {
    let flat = flatten(root)
    out.blocks = flat.blocks
    out.markup = flat.markup.isEmpty ? nil : flat.markup
}

/// The page after edit e (spec 9.1), or nil when the client must reload.
/// A malformed edit also reloads.
public func applyEdit(_ page: Page, _ raw: JSONValue, base: String?, position: String) -> Page? {
    guard let base, base.utf8.elementsEqual(page.position.utf8), case .object = raw,
        let e = try? JSONDecoder().decode(Edit.self, from: JSONEncoder().encode(raw))
    else { return nil }
    return applyEdit(page, e, position: position)
}

func applyEdit(_ page: Page, _ e: Edit, position: String) -> Page? {
    if (e.ops?.count ?? 0) > maxOps(page) { return nil }
    var out = page
    guard let root = try? tree(out), let work = EditTree(root) else { return nil }
    do {
        for op in e.ops ?? [] { try work.apply(op) }
    } catch {
        return nil
    }
    setFlat(&out, work.treeNode())
    guard replace(&out, e.blocks ?? [], e.markup ?? [], e.classes ?? [:]) else { return nil }
    out.position = position
    return out
}

/// A tree with parent links, linked sibling lists and an id index, so each
/// op of an edit costs about the depth of the tree, not a walk of it.
private final class EditTree {
    final class Node {
        var block: Block?
        var markup: Markup?
        weak var parent: Node?
        var first: Node?
        weak var last: Node?
        var next: Node?
        weak var prev: Node?
        /// For markup: levels of markup from this node down, itself included.
        private(set) var height = 0
        /// How many markup children have each height. Kept so the height
        /// follows from a change in O(depth), without walking the children.
        private var kidHeights: [Int: Int] = [:]

        init(block: Block?, markup: Markup?) {
            self.block = block
            self.markup = markup
            height = markup == nil ? 0 : 1
        }

        /// Counts a markup child of height h in (+1) or out (-1).
        func count(_ h: Int, _ delta: Int) {
            change(from: delta < 0 ? h : 0, to: delta > 0 ? h : 0)
        }

        /// Records that a child's height went from old to new (0: no markup
        /// child), and passes a change of this node's height up once.
        private func change(from old: Int, to new: Int) {
            if old > 0 {
                kidHeights[old, default: 0] -= 1
                if kidHeights[old] == 0 { kidHeights[old] = nil }
            }
            if new > 0 { kidHeights[new, default: 0] += 1 }
            let mine = markup == nil ? 0 : 1 + (kidHeights.keys.max() ?? 0)
            if mine == height { return }
            let was = height
            height = mine
            parent?.change(from: was, to: mine)
        }

        var id: ID { block?.id ?? markup?.id ?? "" }

        /// Levels of markup above this node's children.
        var depth: Int {
            var d = 0
            var n: Node? = self
            while let cur = n, cur.markup != nil {
                d += 1
                n = cur.parent
            }
            return d
        }

        var children: [Node] {
            var out: [Node] = []
            var c = first
            while let n = c {
                out.append(n)
                c = n.next
            }
            return out
        }

        /// Puts n among the children, after `after`, or first when nil.
        func insert(_ n: Node, after: Node?) {
            n.parent = self
            n.prev = after
            n.next = after?.next ?? (after == nil ? first : nil)
            if let p = after { p.next = n } else { first = n }
            if let nx = n.next { nx.prev = n } else { last = n }
            count(n.height, 1)
        }

        func unlink(_ n: Node) {
            if let p = n.prev { p.next = n.next } else { first = n.next }
            if let nx = n.next { nx.prev = n.prev } else { last = n.prev }
            n.prev = nil
            n.next = nil
            n.parent = nil
            count(n.height, -1)
        }
    }

    let root = Node(block: nil, markup: nil)
    private(set) var byID: [ID: Node] = [:]
    /// Every node, so the sibling chains can be cut before release: a long
    /// chain of strong links would otherwise be released recursively.
    private var all: [Node] = []

    deinit {
        for n in all {
            n.first = nil
            n.next = nil
        }
        root.first = nil
    }

    init?(_ t: TreeNode) {
        func add(_ t: TreeNode, to parent: Node) -> Bool {
            for c in t.children {
                let n = Node(block: c.block, markup: c.markup)
                all.append(n)
                if byID.updateValue(n, forKey: n.id) != nil { return false }
                parent.insert(n, after: parent.last)
                if !add(c, to: n) { return false }
            }
            return true
        }
        if !add(t, to: root) { return nil }
    }

    func apply(_ op: Op) throws {
        let moving: Node
        switch op.op {
        case "insert":
            guard (op.block == nil) != (op.markup == nil) else { throw OpError() }
            moving = Node(block: op.block, markup: op.markup.map(stripStructure))
            if byID[moving.id] != nil { throw OpError() }
            all.append(moving)
        case "remove", "move":
            guard let id = op.id, !id.isEmpty, let n = byID[id], let parent = n.parent else { throw OpError() }
            parent.unlink(n)
            if op.op == "remove" {
                forget(n)
                return
            }
            moving = n
        default:
            throw OpError()
        }
        var into = root
        if let target = op.into, !target.isEmpty {
            guard let n = byID[target], n.markup != nil, n.parent != nil else { throw OpError() }
            into = n
        }
        // A node cannot go into itself, and markup may not nest deeper than the limit.
        var up: Node? = into
        while let cur = up {
            if cur === moving { throw OpError() }
            up = cur.parent
        }
        if into.depth + moving.height > Limits.depth { throw OpError() }
        var after: Node?
        if let id = op.after, !id.isEmpty {
            guard let a = byID[id], a.parent === into else { throw OpError() }
            after = a
        }
        into.insert(moving, after: after)
        if op.op == "insert" { byID[moving.id] = moving }
    }

    private func forget(_ n: Node) {
        byID[n.id] = nil
        var c = n.first
        while let k = c {
            forget(k)
            c = k.next
        }
    }

    func treeNode() -> TreeNode {
        func convert(_ n: Node) -> TreeNode {
            TreeNode(markup: n.markup, block: n.block, children: n.children.map(convert))
        }
        return convert(root)
    }
}

/// Whether a and b have the same JSON form, with an absent member equal to an
/// empty one. Equal values need no encoding.
func jsonEqual<T: Encodable & Equatable>(_ a: T, _ b: T) -> Bool {
    a == b || JSONValue.of(a).canonical == JSONValue.of(b).canonical
}

/// The edit that turns old into next (spec 9.1; spec/notes/structural-patches.md),
/// or nil when the pages need a page frame. The caller has checked that
/// everything outside blocks, markup and classes is equal and no class was removed.
public func findEdit(_ old: Page, _ next: Page) -> Edit? {
    guard let root = try? tree(old), let work = EditTree(root), let target = try? tree(next) else { return nil }
    var isBlock: [ID: Bool] = [:]
    for b in next.blocks { isBlock[b.id] = true }
    for m in next.markup ?? [] { isBlock[m.id] = false }
    if old.blocks.contains(where: { isBlock[$0.id] == false }) { return nil }
    if (old.markup ?? []).contains(where: { isBlock[$0.id] == true }) { return nil }
    func keep(_ n: EditTree.Node) -> Bool { isBlock[n.id] != nil }
    func holdsAny(_ n: EditTree.Node) -> Bool { n.children.contains { keep($0) || holdsAny($0) } }

    var ops: [Op] = []
    func emit(_ op: Op) throws {
        ops.append(op)
        try work.apply(op)
    }
    func removes(_ n: EditTree.Node, _ skip: (EditTree.Node) -> Bool, _ out: inout [ID]) {
        for c in n.children {
            if skip(c) { out.append(c.id) } else { removes(c, skip, &out) }
        }
    }
    func withPlace(_ op: Op, _ into: ID, _ after: ID) -> Op {
        var op = op
        if !into.isEmpty { op.into = into }
        if !after.isEmpty { op.after = after }
        return op
    }
    // Placement in new tree order. Under each markup node, the children that
    // are already there in the right relative order (a longest increasing
    // subsequence of their current indexes) stay; the rest are moved or
    // inserted after their new predecessor. One moved block gives one op.
    func place(_ n: TreeNode, _ into: ID) throws {
        guard let intoNode = into.isEmpty ? work.root : work.byID[into] else { throw OpError() }
        var at: [ObjectIdentifier: Int] = [:]
        for (i, c) in intoNode.children.enumerated() { at[ObjectIdentifier(c)] = i }
        let seq = n.children.compactMap { c in work.byID[nodeID(c)].flatMap { at[ObjectIdentifier($0)] } }
        let stay = Set(longestIncreasing(seq))
        var after: ID = ""
        for c in n.children {
            let id = nodeID(c)
            if let w = work.byID[id] {
                let i = w.parent === intoNode ? at[ObjectIdentifier(w)] : nil
                if !(i.map(stay.contains) ?? false) {
                    try emit(withPlace(Op(op: "move", id: id), into, after))
                }
            } else {
                var op = Op(op: "insert")
                if let b = c.block { op.block = b } else { op.markup = c.markup.map(stripStructure) }
                try emit(withPlace(op, into, after))
            }
            if c.markup != nil { try place(c, id) }
            after = id
        }
    }
    do {
        var first: [ID] = []
        removes(work.root, { !keep($0) && !holdsAny($0) }, &first)
        for id in first { try emit(Op(op: "remove", id: id)) }
        try place(target, "")
        var rest: [ID] = []
        removes(work.root, { !keep($0) }, &rest)
        for id in rest { try emit(Op(op: "remove", id: id)) }
    } catch {
        return nil
    }

    var e = Edit()
    if !ops.isEmpty { e.ops = ops }
    let flat = flatten(work.treeNode())
    let blockByID = Dictionary(flat.blocks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    let markupByID = Dictionary(flat.markup.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    let blocks = next.blocks.filter { b in blockByID[b.id].map { !jsonEqual($0, b) } ?? true }
    let markup = (next.markup ?? []).filter { m in markupByID[m.id].map { !jsonEqual($0, m) } ?? true }
    let classes = (next.classes ?? [:]).filter { k, c in old.classes?[k].map { !jsonEqual($0, c) } ?? true }
    if !blocks.isEmpty { e.blocks = blocks }
    if !markup.isEmpty { e.markup = markup }
    if !classes.isEmpty { e.classes = classes }

    guard let got = applyEdit(old, e, position: next.position), jsonEqual(got.blocks, next.blocks),
        jsonEqual(got.markup ?? [], next.markup ?? []), jsonEqual(got.classes ?? [:], next.classes ?? [:])
    else { return nil }
    return e
}

/// The values of a longest strictly increasing subsequence of seq, in O(n log n).
func longestIncreasing(_ seq: [Int]) -> [Int] {
    var tails: [Int] = []  // tails[k]: index in seq of the smallest tail of a run of length k + 1
    var prev = [Int](repeating: -1, count: seq.count)
    for (i, v) in seq.enumerated() {
        var lo = 0
        var hi = tails.count
        while lo < hi {
            let mid = (lo + hi) / 2
            if seq[tails[mid]] < v { lo = mid + 1 } else { hi = mid }
        }
        if lo > 0 { prev[i] = tails[lo - 1] }
        if lo == tails.count { tails.append(i) } else { tails[lo] = i }
    }
    var out = [Int](repeating: 0, count: tails.count)
    var i = tails.last ?? -1
    for k in stride(from: tails.count - 1, through: 0, by: -1) {
        out[k] = seq[i]
        i = prev[i]
    }
    return out
}
