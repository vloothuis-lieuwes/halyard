/// Why a page's tree cannot be built (spec 12).
public struct InvalidPage: Error, Equatable, Sendable {
    public enum Code: String, Sendable {
        case duplicateID = "duplicate_id"
        case unknownBlock = "unknown_block"
        case unknownParent = "unknown_parent"
        case parentCycle = "parent_cycle"
        case halfRange = "half_range"
        case reversedRange = "reversed_range"
        case outsideParent = "outside_parent"
        case overlap
        case atOnRange = "at_on_range"
        /// Markup nested over `Limits.depth`. Not in the spec.
        case tooDeep = "too_deep"
    }

    public let code: Code
    public let id: ID

    init(_ code: Code, _ id: ID) {
        self.code = code
        self.id = id
    }
}

/// One node of the resolved tree. The root has neither markup nor block.
public struct TreeNode: Sendable {
    public var markup: Markup?
    public var block: Block?
    public var children: [TreeNode] = []

    public init(markup: Markup? = nil, block: Block? = nil, children: [TreeNode] = []) {
        self.markup = markup
        self.block = block
        self.children = children
    }
}

private func isSet(_ id: ID?) -> Bool { !(id?.isEmpty ?? true) }

private struct Builder {
    let page: Page
    var blockAt: [ID: Int] = [:]
    var markup: [ID: Markup] = [:]
    var ranges: [ID: ClosedRange<Int>] = [:]
    var childMarkup: [ID: [Markup]] = [:]

    init(_ page: Page) throws {
        self.page = page
        let list = page.markup ?? []
        for (i, b) in page.blocks.enumerated() {
            if blockAt[b.id] != nil { throw InvalidPage(.duplicateID, b.id) }
            blockAt[b.id] = i
        }
        var markSeen: Set<ID> = []
        for b in page.blocks {
            for id in markIDs(b) where blockAt[id] != nil || !markSeen.insert(id).inserted {
                throw InvalidPage(.duplicateID, id)
            }
        }
        for m in list {
            if blockAt[m.id] != nil || markup[m.id] != nil || markSeen.contains(m.id) {
                throw InvalidPage(.duplicateID, m.id)
            }
            markup[m.id] = m
        }
        for m in list {
            if isSet(m.start) != isSet(m.end) { throw InvalidPage(.halfRange, m.id) }
            guard let start = m.start, let end = m.end, !start.isEmpty else {
                if let at = m.at, !at.isEmpty, blockAt[at] == nil { throw InvalidPage(.unknownBlock, m.id) }
                continue
            }
            if isSet(m.at) { throw InvalidPage(.atOnRange, m.id) }
            guard let lo = blockAt[start], let hi = blockAt[end] else { throw InvalidPage(.unknownBlock, m.id) }
            if hi < lo { throw InvalidPage(.reversedRange, m.id) }
            ranges[m.id] = lo...hi
        }
        for m in list {
            var seen: Set<ID> = [m.id]
            var cur = m.parent ?? ""
            while !cur.isEmpty {
                guard let parent = markup[cur] else { throw InvalidPage(.unknownParent, m.id) }
                if !seen.insert(cur).inserted { throw InvalidPage(.parentCycle, m.id) }
                if seen.count > Limits.depth { throw InvalidPage(.tooDeep, m.id) }
                cur = parent.parent ?? ""
            }
            childMarkup[m.parent ?? "", default: []].append(m)
        }
    }

    enum Step {
        case markup(ID, Range<Int>)
        case block(Int)
    }

    /// The node of markup id (empty: the root), which covers the blocks of span.
    /// The work is in `steps`, so each level of recursion uses little stack.
    func build(_ id: ID, _ span: Range<Int>) throws -> TreeNode {
        var node = TreeNode()
        node.markup = markup[id]
        for step in try steps(id, span) {
            switch step {
            case .markup(let m, let r): node.children.append(try build(m, r))
            case .block(let b): node.children.append(TreeNode(block: page.blocks[b]))
            }
        }
        return node
    }

    /// The children of markup id, in tree order. Checks their ranges.
    @inline(never)
    func steps(_ id: ID, _ span: Range<Int>) throws -> [Step] {
        var ranged: [(order: Int, m: Markup, r: ClosedRange<Int>)] = []
        var empty: [Markup] = []
        for (order, m) in (childMarkup[id] ?? []).enumerated() {
            guard let r = ranges[m.id] else {
                if let at = m.at, !at.isEmpty, !span.contains(blockAt[at] ?? -1) {
                    throw InvalidPage(.outsideParent, m.id)
                }
                empty.append(m)
                continue
            }
            if r.lowerBound < span.lowerBound || r.upperBound >= span.upperBound {
                throw InvalidPage(.outsideParent, m.id)
            }
            ranged.append((order, m, r))
        }
        ranged.sort { ($0.r.lowerBound, $0.order) < ($1.r.lowerBound, $1.order) }
        for (a, b) in zip(ranged, ranged.dropFirst()) where b.r.lowerBound <= a.r.upperBound {
            throw InvalidPage(.overlap, b.m.id)
        }
        var items: [(step: Step, blocks: ClosedRange<Int>)] = []
        var k = 0
        var b = span.lowerBound
        while b < span.upperBound {
            if k < ranged.count, ranged[k].r.lowerBound == b {
                let r = ranged[k].r
                items.append((.markup(ranged[k].m.id, Range(r)), r))
                b = r.upperBound + 1
                k += 1
            } else {
                items.append((.block(b), b...b))
                b += 1
            }
        }
        var before: [Int: [Markup]] = [:]
        var tail: [Markup] = []
        var itemAt: [Int: Int] = [:]
        for (i, item) in items.enumerated() {
            for pos in item.blocks { itemAt[pos] = i }
        }
        for m in empty {
            guard let at = m.at, !at.isEmpty, let pos = blockAt[at], !items.isEmpty else {
                tail.append(m)
                continue
            }
            let idx = itemAt[pos] ?? items.count - 1
            before[idx, default: []].append(m)
        }
        var out: [Step] = []
        for (i, item) in items.enumerated() {
            for m in before[i] ?? [] { out.append(.markup(m.id, 0..<0)) }
            out.append(item.step)
        }
        for m in tail { out.append(.markup(m.id, 0..<0)) }
        return out
    }
}

/// Resolves the page's blocks and markup into one tree (spec 4.3). Throws `InvalidPage`.
public func tree(_ page: Page) throws -> TreeNode {
    try Builder(page).build("", 0..<page.blocks.count)
}

/// The first reason the page is invalid (spec 12), or nil.
public func validate(_ page: Page) -> InvalidPage? {
    do {
        _ = try tree(page)
    } catch {
        return error as? InvalidPage
    }
    var seen: Set<ID> = []
    for a in page.actions ?? [] where !seen.insert(a.id).inserted {
        return InvalidPage(.duplicateID, a.id)
    }
    return nil
}

/// Turns a tree back into blocks and markup (spec 4.4). Markup parents come from the tree.
public func flatten(_ root: TreeNode) -> (blocks: [Block], markup: [Markup]) {
    var blocks: [Block] = []
    var markup: [Markup] = []
    func firstBlock(_ nodes: ArraySlice<TreeNode>) -> ID? {
        for n in nodes {
            if let b = n.block { return b.id }
            if let id = firstBlock(n.children[...]) { return id }
        }
        return nil
    }
    func walk(_ n: TreeNode, _ parent: ID?) {
        for (i, c) in n.children.enumerated() {
            if let b = c.block {
                blocks.append(b)
                continue
            }
            guard var m = c.markup else { continue }
            m.parent = parent
            m.start = nil
            m.end = nil
            m.at = nil
            let index = markup.count
            markup.append(m)
            let before = blocks.count
            walk(c, m.id)
            if blocks.count > before {
                markup[index].start = blocks[before].id
                markup[index].end = blocks[blocks.count - 1].id
            } else {
                markup[index].at = firstBlock(n.children[(i + 1)...])
            }
        }
    }
    walk(root, nil)
    return (blocks, markup)
}
