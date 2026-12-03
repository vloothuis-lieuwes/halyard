/// Percent-encodes every UTF-8 byte except the unreserved characters, with upper-case hex (spec 6.6).
public func escape(_ s: String) -> String {
    let hex = Array("0123456789ABCDEF".utf8)
    var out: [UInt8] = []
    for byte in s.utf8 {
        switch byte {
        case UInt8(ascii: "A")...UInt8(ascii: "Z"), UInt8(ascii: "a")...UInt8(ascii: "z"),
            UInt8(ascii: "0")...UInt8(ascii: "9"), UInt8(ascii: "-"), UInt8(ascii: "."), UInt8(ascii: "_"),
            UInt8(ascii: "~"):
            out.append(byte)
        default:
            out += [UInt8(ascii: "%"), hex[Int(byte >> 4)], hex[Int(byte & 15)]]
        }
    }
    return String(decoding: out, as: UTF8.self)
}

/// Answers which actions apply where on one page. Build it once per page.
public struct Resolver: Sendable {
    public let page: Page
    public let root: TreeNode
    private var parent: [ID: ID] = [:]
    private var blocks: [ID: Block] = [:]
    private var markup: [ID: Markup] = [:]

    /// Resolves the page's tree. Throws `InvalidPage` on an invalid page.
    public init(_ page: Page) throws {
        self.page = page
        root = try tree(page)
        var seen: Set<ID> = []
        for a in page.actions ?? [] where !seen.insert(a.id).inserted { throw InvalidPage(.duplicateID, a.id) }
        index(root, "")
    }

    private mutating func index(_ node: TreeNode, _ parentID: ID) {
        for c in node.children {
            if let b = c.block {
                parent[b.id] = parentID
                blocks[b.id] = b
            } else if let m = c.markup {
                parent[m.id] = parentID
                markup[m.id] = m
                index(c, m.id)
            }
        }
    }

    private var actions: [Action] { page.actions ?? [] }

    private func matches(_ target: JSONValue?, _ id: ID, _ members: [String: String]) -> Bool {
        switch target {
        case nil, .null?: true
        case .string(let s)?: ID(s) == id
        case .object(let o)?:
            o.allSatisfy { key, value in
                guard let want = value.stringValue, let have = members[key] else { return false }
                let isType = key == "type" || key == "kind"
                return isType ? TypeName.same(have, want) : ID(have) == ID(want)
            }
        default: false
        }
    }

    private func matches(_ target: JSONValue?, markup m: Markup) -> Bool {
        matches(target, m.id, ["kind": m.kind, "parent": parent[m.id]?.string ?? ""])
    }

    private func matches(_ target: JSONValue?, block b: Block) -> Bool {
        matches(target, b.id, ["type": b.type, "class": b.class?.string ?? "", "parent": parent[b.id]?.string ?? ""])
    }

    private func classOf(_ b: Block) -> BlockClass? {
        b.class.flatMap { page.classes?[$0] }
    }

    private func usable(_ a: Action, _ subject: ID, _ target: ID = "") -> Bool {
        if !(a.until ?? "").isEmpty, fillUntil(a, subject: subject, target: target) == nil { return false }
        if (a.to ?? "").isEmpty { return true }
        guard let filled = fill(a, subject: subject, target: target) else { return false }
        return !isQueryForm(a) || queryOK(a, filled)
    }

    public func pageActions() -> [Action] {
        actions.filter { $0.scope.level == "page" && usable($0, page.subject ?? "") }
    }

    public func markupActions(_ id: ID) -> [Action] {
        guard let m = markup[id] else { return [] }
        return actions.filter {
            $0.scope.level == "markup" && matches($0.scope.target, markup: m) && usable($0, id)
        }
    }

    /// The block-level actions, including the twins of gesture actions (spec 6.4).
    public func blockActions(_ id: ID) -> [Action] {
        guard let b = blocks[id] else { return [] }
        let cls = classOf(b)
        let allowed = { (a: Action) in cls?.actions?.contains(a.id) ?? false }
        return actions.filter { a in
            switch a.scope.level {
            case "block":
                matches(a.scope.target, block: b) && (a.submit != true || allowed(a)) && usable(a, id)
            case "gesture" where a.scope.gesture == "drop":
                !targets(a, b).isEmpty
            case "gesture" where a.scope.gesture == "drag":
                matches(a.scope.target, block: b) && allowed(a) && !isQueryForm(a)
            default: false
            }
        }
    }

    public func fieldActions(_ id: ID, _ field: ID) -> [Action] {
        guard let b = blocks[id] else { return [] }
        let editable = classOf(b)?.edit?.contains(field) ?? false
        return actions.filter { a in
            a.scope.level == "field" && a.scope.field == field && matches(a.scope.target, block: b)
                && (a.submit != true || editable) && usable(a, id)
        }
    }

    private func targets(_ a: Action, _ b: Block) -> [ID] {
        guard let cls = classOf(b) else { return [] }
        let drop = Set(cls.drop ?? [])
        return (page.markup ?? []).compactMap { entry in
            guard let m = markup[entry.id], matches(a.scope.target, markup: m),
                drop.contains("*") || drop.contains(m.id),
                usable(a, b.id, m.id)
            else { return nil }
            return m.id
        }
    }

    private func isDrop(_ a: Action) -> Bool {
        a.scope.level == "gesture" && a.scope.gesture == "drop"
    }

    /// The markup ids block id may be dropped on with a drop action, in markup order.
    public func dropTargets(_ actionID: ID, _ id: ID) -> [ID] {
        guard let b = blocks[id], let a = actions.first(where: { $0.id == actionID && isDrop($0) }) else { return [] }
        return targets(a, b)
    }

    /// The first drop action that lets block id land on markup target.
    public func dropAction(_ id: ID, _ target: ID) -> Action? {
        guard let b = blocks[id] else { return nil }
        return actions.first { isDrop($0) && targets($0, b).contains(target) }
    }

    /// Resolves the placeholders of `a.to` (spec 6.6). Nil when a placeholder has no value.
    public func fill(_ a: Action, subject: ID, target: ID = "") -> String? {
        fillPath(a.to ?? "", subject, target)
    }

    /// Resolves the placeholders of `a.until` as `fill` does for `to` (spec 6.6, 10.1).
    public func fillUntil(_ a: Action, subject: ID, target: ID = "") -> String? {
        fillPath(a.until ?? "", subject, target)
    }

    private func fillPath(_ template: String, _ subject: ID, _ target: ID) -> String? {
        var out = ""
        var rest = template[...]
        while let open = rest.unicodeScalars.firstIndex(of: "{") {
            let after = rest.unicodeScalars.index(after: open)
            guard let close = rest.unicodeScalars[after...].firstIndex(where: { $0 == "{" || $0 == "}" }) else { break }
            if rest.unicodeScalars[close] == "{" {
                out += String(rest.unicodeScalars[..<close])
                rest = rest[close...]
                continue
            }
            out += String(rest.unicodeScalars[..<open])
            let name = String(rest.unicodeScalars[after..<close])
            let value: String
            switch name {
            case "id": value = subject.string
            case "subject": value = page.subject?.string ?? ""
            case "target": value = target.string
            default:
                value = name.count > 6 && name.hasPrefix("props.") ? subjectProp(subject, String(name.dropFirst(6))) : ""
            }
            if value.isEmpty || value == "." || value == ".." { return nil }
            out += escape(value)
            rest = rest[rest.unicodeScalars.index(after: close)...]
        }
        return out + String(rest)
    }

    private func subjectProp(_ id: ID, _ prop: String) -> String {
        (blocks[id]?.props ?? markup[id]?.props)?[prop]?.stringValue ?? ""
    }

    /// The subject block's version tokens for the fields the action touches.
    public func preconditions(_ a: Action, subject: ID) -> [ID: String] {
        let v = blocks[subject]?.v
        var out: [ID: String] = [:]
        for field in a.touches ?? [] { out[field] = v?[field] }
        return out
    }
}
