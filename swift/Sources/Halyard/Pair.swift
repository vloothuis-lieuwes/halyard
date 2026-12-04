/// The longest match key in characters (spec 4.5).
public let maxMatch = 128

/// The key of a match value: a string of 1 to 128 printable ASCII
/// characters (spec 4.5), else nil.
public func wellFormedMatch(_ v: JSONValue?) -> String? {
    guard case .string(let s)? = v, (1...maxMatch).contains(s.utf8.count),
        s.utf8.allSatisfy({ (0x20...0x7e).contains($0) })
    else { return nil }
    return s
}

/// Each usable key of the items, well formed and on exactly one item, to that item's id.
public func usableMatches(_ items: [(id: ID, match: JSONValue?)]) -> [String: ID] {
    var count: [String: Int] = [:]
    var owner: [String: ID] = [:]
    for it in items {
        guard let k = wellFormedMatch(it.match) else { continue }
        count[k, default: 0] += 1
        owner[k] = it.id
    }
    return owner.filter { count[$0.key] == 1 }
}

private func idPairable(_ a: JSONValue?, _ b: JSONValue?) -> Bool {
    func isString(_ v: JSONValue?) -> Bool { if case .string? = v { true } else { false } }
    if !isString(a) && !isString(b) { return true }
    guard let x = wellFormedMatch(a), let y = wellFormedMatch(b) else { return false }
    return x.utf8.elementsEqual(y.utf8)
}

/// The pairs of old id and new id of two pages (spec 4.5): by usable match
/// key and, when `same` says they are two states of one page, by id. Pairs
/// follow the new items: blocks, then markup. An invalid page gives none.
public func pair(_ old: Page, _ new: Page, same: Bool) -> [(old: ID, new: ID)] {
    guard validate(old) == nil, validate(new) == nil else { return [] }
    let ob = old.blocks.map { (id: $0.id, match: $0.match) }
    let om = (old.markup ?? []).map { (id: $0.id, match: $0.match) }
    let nb = new.blocks.map { (id: $0.id, match: $0.match) }
    let nm = (new.markup ?? []).map { (id: $0.id, match: $0.match) }
    let oldKeys = usableMatches(ob + om)
    let newAll = nb + nm
    let newKeys = usableMatches(newAll)
    var used: Set<ID> = []
    var pairOf: [Int: ID] = [:]
    for (i, it) in newAll.enumerated() {
        guard let k = wellFormedMatch(it.match), newKeys[k] == it.id, let o = oldKeys[k], !used.contains(o) else {
            continue
        }
        used.insert(o)
        pairOf[i] = o
    }
    if same {
        func step(_ olds: [(id: ID, match: JSONValue?)], _ offset: Int, _ news: [(id: ID, match: JSONValue?)]) {
            let byID = Dictionary(olds.map { ($0.id, $0.match) }, uniquingKeysWith: { a, _ in a })
            for (j, it) in news.enumerated() where pairOf[offset + j] == nil {
                guard let om = byID[it.id], !used.contains(it.id), idPairable(om, it.match) else { continue }
                used.insert(it.id)
                pairOf[offset + j] = it.id
            }
        }
        step(ob, 0, nb)
        step(om, nb.count, nm)
    }
    return newAll.enumerated().compactMap { i, it in pairOf[i].map { (old: $0, new: it.id) } }
}
