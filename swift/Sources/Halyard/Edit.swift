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

/// The path of child indexes to the node with id, or nil.
private func path(_ n: TreeNode, _ id: ID) -> [Int]? {
    for (i, c) in n.children.enumerated() {
        if nodeID(c) == id { return [i] }
        if let p = path(c, id) { return [i] + p }
    }
    return nil
}

private func node(_ root: TreeNode, _ p: [Int]) -> TreeNode {
    p.reduce(root) { $0.children[$1] }
}

private func mutate(_ root: inout TreeNode, _ p: ArraySlice<Int>, _ f: (inout TreeNode) throws -> Void) rethrows {
    guard let first = p.first else { return try f(&root) }
    try mutate(&root.children[first], p.dropFirst(), f)
}

private func stripStructure(_ m: Markup) -> Markup {
    var m = m
    m.parent = nil
    m.start = nil
    m.end = nil
    m.at = nil
    return m
}

/// Applies one op to the tree (spec 9.1). Throws when it does not apply.
private func applyOp(_ root: inout TreeNode, _ op: Op) throws {
    var moving: TreeNode
    switch op.op {
    case "insert":
        guard (op.block == nil) != (op.markup == nil) else { throw OpError() }
        moving = op.block.map { TreeNode(block: $0) } ?? TreeNode(markup: stripStructure(op.markup!))
        if path(root, nodeID(moving)) != nil { throw OpError() }
    case "remove", "move":
        guard let id = op.id, !id.isEmpty, let p = path(root, id) else { throw OpError() }
        moving = node(root, p)
        mutate(&root, p.dropLast()) { $0.children.remove(at: p.last!) }
        if op.op == "remove" { return }
    default:
        throw OpError()
    }
    var into: [Int] = []
    if let target = op.into, !target.isEmpty {
        guard let p = path(root, target), node(root, p).markup != nil else { throw OpError() }
        into = p
    }
    let parent = node(root, into)
    var at = 0
    if let after = op.after, !after.isEmpty {
        guard let i = parent.children.firstIndex(where: { nodeID($0) == after }) else { throw OpError() }
        at = i + 1
    }
    mutate(&root, into[...]) { $0.children.insert(moving, at: at) }
}

/// Applies replacements as a patch does (spec 9). False when one does not apply.
func replace(_ out: inout Page, _ blocks: [Block], _ markup: [Markup], _ classes: [ID: BlockClass]) -> Bool {
    for b in blocks {
        guard let i = out.blocks.firstIndex(where: { $0.id == b.id }) else { return false }
        out.blocks[i] = b
    }
    for m in markup {
        guard let i = out.markup?.firstIndex(where: { $0.id == m.id }), let old = out.markup?[i], sameStructure(old, m)
        else { return false }
        out.markup?[i] = m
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
    do {
        var root = try tree(out)
        for op in e.ops ?? [] { try applyOp(&root, op) }
        setFlat(&out, root)
    } catch {
        return nil
    }
    guard replace(&out, e.blocks ?? [], e.markup ?? [], e.classes ?? [:]) else { return nil }
    out.position = position
    return out
}

func jsonEqual(_ a: some Encodable, _ b: some Encodable) -> Bool {
    JSONValue.of(a).canonical == JSONValue.of(b).canonical
}

/// The edit that turns old into next (spec 9.1; spec/notes/structural-patches.md),
/// or nil when the pages need a page frame. The caller has checked that
/// everything outside blocks, markup and classes is equal and no class was removed.
public func findEdit(_ old: Page, _ next: Page) -> Edit? {
    guard var work = try? tree(old), let target = try? tree(next) else { return nil }
    var isBlock: [ID: Bool] = [:]
    for b in next.blocks { isBlock[b.id] = true }
    for m in next.markup ?? [] { isBlock[m.id] = false }
    if old.blocks.contains(where: { isBlock[$0.id] == false }) { return nil }
    if (old.markup ?? []).contains(where: { isBlock[$0.id] == true }) { return nil }
    func keep(_ n: TreeNode) -> Bool { isBlock[nodeID(n)] != nil }
    func holdsAny(_ n: TreeNode) -> Bool { n.children.contains { keep($0) || holdsAny($0) } }

    var ops: [Op] = []
    func emit(_ op: Op) throws {
        ops.append(op)
        try applyOp(&work, op)
    }
    func removes(_ n: TreeNode, _ skip: (TreeNode) -> Bool, _ out: inout [ID]) {
        for c in n.children {
            if skip(c) { out.append(nodeID(c)) } else { removes(c, skip, &out) }
        }
    }
    var placed: Set<ID> = []
    func placedBefore(_ parent: TreeNode, _ index: Int) -> ID {
        for j in stride(from: index - 1, through: 0, by: -1) where placed.contains(nodeID(parent.children[j])) {
            return nodeID(parent.children[j])
        }
        return ""
    }
    func withPlace(_ op: Op, _ into: ID, _ after: ID) -> Op {
        var op = op
        if !into.isEmpty { op.into = into }
        if !after.isEmpty { op.after = after }
        return op
    }
    func place(_ n: TreeNode, _ into: ID) throws {
        var after: ID = ""
        for c in n.children {
            let id = nodeID(c)
            if let p = path(work, id) {
                let parent = node(work, Array(p.dropLast()))
                if nodeID(parent) != into || placedBefore(parent, p.last!) != after {
                    try emit(withPlace(Op(op: "move", id: id), into, after))
                }
            } else {
                var op = Op(op: "insert")
                if let b = c.block { op.block = b } else { op.markup = c.markup.map(stripStructure) }
                try emit(withPlace(op, into, after))
            }
            placed.insert(id)
            if c.markup != nil { try place(c, id) }
            after = id
        }
    }
    do {
        var first: [ID] = []
        removes(work, { !keep($0) && !holdsAny($0) }, &first)
        for id in first { try emit(Op(op: "remove", id: id)) }
        try place(target, "")
        var rest: [ID] = []
        removes(work, { !keep($0) }, &rest)
        for id in rest { try emit(Op(op: "remove", id: id)) }
    } catch {
        return nil
    }

    var e = Edit()
    if !ops.isEmpty { e.ops = ops }
    let flat = flatten(work)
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
