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
    private var nodes: [ID: TreeNode] = [:]
    /// Each kept mark (spec 3.1) with its block.
    private var markOf: [ID: (block: Block, mark: Mark)] = [:]
    private let catalog: Catalog
    private let caps: Set<String>
    private let idle: Set<ID>

    /// Resolves the page's tree. Throws `InvalidPage` on an invalid page.
    /// The client runs the vocabulary action kinds in caps that catalog
    /// declares (spec 6.1.1); by default none. idle names the actions of such
    /// a kind for whose props the client has nothing to do (spec 6.1.3).
    public init(_ page: Page, catalog: Catalog = .baseline, caps: [String] = [], idle: Set<ID> = []) throws {
        self.page = page
        self.catalog = catalog
        self.caps = Set(caps)
        self.idle = idle
        root = try tree(page)
        var seen: Set<ID> = []
        for a in page.actions ?? [] where !seen.insert(a.id).inserted { throw InvalidPage(.duplicateID, a.id) }
        index(root, "")
        for b in page.blocks {
            for m in marks(b) { markOf[m.id] = (b, m) }
        }
    }

    private mutating func index(_ node: TreeNode, _ parentID: ID) {
        for c in node.children {
            if let b = c.block {
                parent[b.id] = parentID
                blocks[b.id] = b
            } else if let m = c.markup {
                parent[m.id] = parentID
                markup[m.id] = m
                nodes[m.id] = c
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
        !m.isLayout && matches(target, m.id, ["kind": m.kind, "parent": parent[m.id]?.string ?? ""])
    }

    private func matches(_ target: JSONValue?, block b: Block) -> Bool {
        matches(target, b.id, ["type": b.type, "class": b.class?.string ?? "", "parent": parent[b.id]?.string ?? ""])
    }

    private func classOf(_ b: Block) -> BlockClass? {
        b.class.flatMap { page.classes?[$0] }
    }

    /// Reports whether the client runs a's kind at its level (spec 6.1.1, 6.4):
    /// `open` needs `to`, `submit` and `dismiss` always run, a vocabulary kind
    /// runs when the caps hold it, its props decode and it is not idle,
    /// anything else never.
    /// A gesture action runs only with kind `open` or `submit`, and a quote
    /// gesture only with `submit`.
    public func runs(_ a: Action) -> Bool {
        let gesture = a.scope.level == "gesture"
        if isQuote(a) && a.kind != "submit" { return false }
        switch a.kind {
        case "open"?: return !(a.to ?? "").isEmpty
        case "submit"?: return true
        case "dismiss"?: return !gesture
        case let k? where TypeName(k) != nil && !gesture:
            guard caps.contains(k), !idle.contains(a.id) else { return false }
            return catalog.decode(.action, k, a.props.map { .object($0) })?.ok ?? false
        default: return false
        }
    }

    private func usable(_ a: Action, _ subject: ID, _ target: ID = "") -> Bool {
        guard runs(a) else { return false }
        if a.kind == "dismiss", !(a.until ?? "").isEmpty, fillUntil(a, subject: subject, target: target) == nil {
            return false
        }
        // A form action is offered only at level page or markup; its
        // subject is its form, wherever it is drawn (spec 6.5).
        var subject = subject
        let formAction = a.isFormAction
        if let f = a.formID {
            guard a.scope.level == "page" || a.scope.level == "markup", let inputs = form(f) else { return false }
            if a.kind == "open" && inputs.contains(where: { $0.type == "file" }) { return false }
            subject = f
        }
        if a.kind != "open" && a.kind != "dismiss" || (a.to ?? "").isEmpty { return true }
        guard let filled = fill(a, subject: subject, target: target) else { return false }
        return !formAction || !filled.utf8.contains(UInt8(ascii: "#"))
    }

    private func isForm(_ m: Markup) -> Bool { TypeName.same(m.kind, formType) }

    /// The form's actions (spec 6.5): the offered form actions that name
    /// form id, in action order, wherever their scope draws them. An action
    /// at level markup counts when it applies to at least one markup entry.
    public func formActions(_ id: ID) -> [Action] {
        guard !id.isEmpty else { return [] }
        return actions.filter { a in
            guard a.formID == id, usable(a, id) else { return false }
            switch a.scope.level {
            case "page": return true
            case "markup": return (page.markup ?? []).contains { e in markup[e.id].map { matches(a.scope.target, markup: $0) } ?? false }
            default: return false
            }
        }
    }

    /// The action Enter in a one-line input of form id runs (spec 6.5): the
    /// form's one action of weight `main`, else its only action. Nil when
    /// there is none, or when the form has an autosave action, where Enter
    /// keeps the input instead (spec 6.5.4).
    public func enterAction(_ id: ID) -> Action? {
        guard autosaveAction(id) == nil else { return nil }
        let acts = formActions(id)
        let main = acts.filter { $0.weight == "main" }
        if main.count == 1 { return main[0] }
        return acts.count == 1 ? acts[0] : nil
    }

    /// The input blocks in the subtree of markup id, in block order (spec 6.5).
    public func formInputs(_ id: ID) -> [Block] {
        guard let node = nodes[id] else { return [] }
        var out: [Block] = []
        func walk(_ n: TreeNode) {
            for c in n.children {
                if let b = c.block {
                    if TypeName.same(b.type, inputType) { out.append(b) }
                } else {
                    walk(c)
                }
            }
        }
        walk(node)
        return out
    }

    /// The inputs of form id, or nil when the form offers no form actions:
    /// it is not a labelled form, it holds or lies in another form, an input
    /// name is empty or used twice, or an input's props do not decode (spec 6.5).
    public func form(_ id: ID) -> [FormInput]? {
        guard let m = markup[id], isForm(m), !(m.label ?? "").isEmpty else { return nil }
        var up = parent[id]
        while let p = up, let pm = markup[p] {
            if isForm(pm) { return nil }
            up = parent[p]
        }
        if let n = nodes[id], holdsForm(n) { return nil }
        var seen: Set<ID> = []
        var out: [FormInput] = []
        for b in formInputs(id) {
            guard let input = FormInput(b), !input.name.isEmpty, seen.insert(ID(input.name)).inserted else { return nil }
            out.append(input)
        }
        return out
    }

    /// Reports whether markup below n is form markup.
    private func holdsForm(_ n: TreeNode) -> Bool {
        n.children.contains { c in c.block == nil && (c.markup.map(isForm) == true || holdsForm(c)) }
    }

    /// The form that holds input block id and offers form actions, if any.
    /// A form that holds or lies in another form offers none (spec 6.5).
    public func formOf(_ id: ID) -> ID? {
        var up = parent[id]
        while let p = up, let m = markup[p] {
            if isForm(m) { return form(p) == nil ? nil : p }
            up = parent[p]
        }
        return nil
    }

    /// Reports whether a is a form action on a form that holds a `file` input (spec 6.5.2).
    func targetsFileForm(_ a: Action) -> Bool {
        guard let f = a.formID, let m = markup[f], isForm(m) else { return false }
        return formInputs(f).contains { Baseline.InputV1.decode($0.props)?.input == "file" }
    }

    /// The paths a client may fetch early (spec 10.3), from the offered
    /// actions of the page, each with its highest level. Each page a client
    /// shows, the menu page and region pages included, gives its own. Only the first 16 actions that can count are read, which bounds
    /// the result by the page size.
    public func prefetchPaths() -> [String: PrefetchLevel] {
        var out: [String: PrefetchLevel] = [:]
        func add(_ path: String, _ level: PrefetchLevel?) {
            guard let level, level.rank > (out[path]?.rank ?? 0), path.utf8.count <= maxPath, validPath(path) else { return }
            out[path] = level
        }
        let marked = actions.lazy.filter { a in
            (a.prefetch?.rank ?? 0) > 0 && a.kind == "open" && !a.isFormAction && !(a.to ?? "").isEmpty && (a.to ?? "").utf8.count <= maxPath
                && ["page", "markup", "block", "field", "mark"].contains(a.scope.level)
        }
        // At most 1000 paths are filled, subjects taken in page order.
        var fills = 0
        for a in marked.prefix(16) {
            let subjects: [ID] = switch a.scope.level {
            case "page": [page.subject ?? ""]
            case "markup": (page.markup ?? []).compactMap { markup[$0.id] }.filter { matches(a.scope.target, markup: $0) }.map(\.id)
            case "block", "field": page.blocks.compactMap { blocks[$0.id] }.filter { matches(a.scope.target, block: $0) }.map(\.id)
            case "mark":
                page.blocks.compactMap { blocks[$0.id] }.filter { matches(a.scope.target, block: $0) }.flatMap { marks($0).map(\.id) }
            default: []
            }
            for s in subjects.prefix(max(0, 1000 - fills)) {
                fills += 1
                if let path = fillPath(a.to ?? "", s, "", max: maxPath) { add(path, a.prefetch) }
            }
        }
        return out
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
                matches(a.scope.target, block: b) && (a.kind != "submit" || allowed(a)) && usable(a, id)
            case "gesture" where a.scope.gesture == "drop":
                !targets(a, b).isEmpty
            case "gesture" where a.scope.gesture == "drag" || a.scope.gesture == "quote":
                !a.isFormAction && matches(a.scope.target, block: b) && allowed(a) && runs(a)
            default: false
            }
        }
    }

    /// The actions on mark id (spec 3.1, 6.2, 6.3): actions of level `mark`
    /// whose target matches the mark's block. A submit applies only when the
    /// mark's own class lists it. A mark the client ignores has none.
    public func markActions(_ id: ID) -> [Action] {
        guard let (b, m) = markOf[id] else { return [] }
        let listed = m.class.flatMap { page.classes?[$0]?.actions } ?? []
        return actions.filter { a in
            a.scope.level == "mark" && matches(a.scope.target, block: b) && (a.kind != "submit" || listed.contains(a.id))
                && usable(a, id)
        }
    }

    public func fieldActions(_ id: ID, _ field: ID) -> [Action] {
        guard let b = blocks[id] else { return [] }
        let editable = classOf(b)?.edit?.contains(field) ?? false
        return actions.filter { a in
            a.scope.level == "field" && a.scope.field == field && matches(a.scope.target, block: b)
                && editable && usable(a, id)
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

    private func fillPath(_ template: String, _ subject: ID, _ target: ID, max: Int = .max) -> String? {
        var out = ""
        // Gives up once the values alone pass max, so a long value is not copied again and again.
        var used = 0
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
            used += value.utf8.count
            if used > max { return nil }
            out += escape(value)
            rest = rest[rest.unicodeScalars.index(after: close)...]
        }
        return out + String(rest)
    }

    private func subjectProp(_ id: ID, _ prop: String) -> String {
        (blocks[id]?.props ?? markup[id]?.props)?[prop]?.stringValue ?? ""
    }

    /// The subject's version tokens for the fields an action of kind `submit`
    /// touches: of the subject block, or of the form for a form action (spec 6.5).
    /// With fields, only those fields: the input a change of an autosave
    /// action sends (spec 6.5.4).
    public func preconditions(_ a: Action, subject: ID, fields: [ID]? = nil) -> [ID: String] {
        let v = a.formID.map { markup[$0]?.v } ?? (blocks[subject]?.v ?? markup[subject]?.v)
        var out: [ID: String] = [:]
        guard a.kind == "submit" else { return out }
        for field in a.touches ?? [] where fields?.contains(field) ?? true { out[field] = v?[field] }
        return out
    }
}
