/// Why an optimistic change does not apply.
public struct NotFound: Error, Equatable, Sendable {
    public let id: ID
}

/// Moves block id to the end of markup target and flattens (spec 6.7).
public func optimisticMove(_ page: Page, _ id: ID, _ target: ID) throws -> Page {
    var root = try tree(page)
    func take(_ n: inout TreeNode) -> TreeNode? {
        if let i = n.children.firstIndex(where: { $0.block?.id == id }) { return n.children.remove(at: i) }
        for i in n.children.indices {
            if let found = take(&n.children[i]) { return found }
        }
        return nil
    }
    func put(_ n: inout TreeNode, _ child: TreeNode) -> Bool {
        if n.markup?.id == target {
            n.children.append(child)
            return true
        }
        return n.children.indices.contains { put(&n.children[$0], child) }
    }
    guard let found = take(&root), put(&root, found) else { throw NotFound(id: id) }
    let flat = flatten(root)
    var out = page
    out.blocks = flat.blocks
    out.markup = flat.markup.isEmpty ? nil : flat.markup
    return out
}

/// Sets field of block id to value in each of its field lists (spec 6.7).
public func optimisticSet(_ page: Page, types: PropTypes = Catalog.baseline.propTypes, _ id: ID, _ field: ID,
    _ value: String) throws -> Page
{
    guard let (out, count) = setFields(page, types, id, [field: .string(value)]), count > 0 else {
        throw NotFound(id: id)
    }
    return out
}

/// The page with values set in the field lists of block id, and how many fields changed.
/// Nil when the block or its type is unknown.
private func setFields(_ page: Page, _ types: PropTypes, _ id: ID, _ values: [ID: JSONValue]) -> (Page, Int)? {
    var out = page
    guard let i = out.blocks.firstIndex(where: { $0.id == id }), let declared = types(out.blocks[i].type) else {
        return nil
    }
    var count = 0
    for name in declared.keys.sorted(by: byCodePoint) where declared[name] == fieldList {
        guard let list = out.blocks[i].props?[name]?.arrayValue else { continue }
        out.blocks[i].props?[name] = .array(
            list.map { entry in
                guard var object = entry.objectValue, let key = object["field"]?.stringValue, !key.isEmpty,
                    let value = values[ID(key)]
                else { return entry }
                object["value"] = .string(value.stringValue ?? value.text)
                for member in ["kind", "raw", "currency"] { object[member] = nil }
                count += 1
                return .object(object)
            })
    }
    return (out, count)
}

/// Computes a vocabulary's optimistic kind: the page with the submit's change, or nil when it does not apply.
public typealias OptimisticKind = @Sendable (Page, Submit, Action) -> Page?

/// What the client knows for optimistic changes.
public struct OptimisticOptions: Sendable {
    /// The prop types of the block types the client knows.
    public var types: PropTypes
    /// Optimistic kinds beyond `move` and `set`, by name.
    public var kinds: [String: OptimisticKind]

    public init(types: @escaping PropTypes = Catalog.baseline.propTypes, kinds: [String: OptimisticKind] = [:]) {
        self.types = types
        self.kinds = kinds
    }
}

/// The page with the optimistic change of submit s (spec 6.7), or nil when it has none.
public func optimistic(_ page: Page, _ s: Submit, _ options: OptimisticOptions = .init()) -> Page? {
    guard let a = page.actions?.first(where: { $0.id == s.action && $0.kind == "submit" }), let kind = a.optimistic,
        !kind.isEmpty, !isQuote(a), a.scope.level != "mark"
    else {
        // A quote action and a mark action have no optimistic change (spec 6.7).
        return nil
    }
    if let subjects = s.subjects, !subjects.isEmpty {
        // A bulk drop moves each subject; other bulk submits have no change (spec 6.8).
        guard kind == "move", isBulkDrop(a), let target = s.target, !target.isEmpty else { return nil }
        var out = page
        for id in subjects { guard let next = try? optimisticMove(out, id, target) else { return nil }; out = next }
        return out
    }
    switch kind {
    case "move":
        return try? optimisticMove(page, s.subject ?? "", s.target ?? "")
    case "set":
        var values: [ID: JSONValue] = [:]
        if a.scope.level == "field" {
            guard let value = s.values?["value"] else { return nil }
            let field = (s.field?.isEmpty == false ? s.field : a.scope.field) ?? ""
            values[field] = value
        } else {
            for (key, value) in s.values ?? [:] { values[ID(key)] = value }
        }
        return setFields(page, options.types, s.subject ?? "", values)?.0
    default:
        return options.kinds[kind]?(page, s, a)
    }
}

/// The confirmed page with each pending submit's change applied in order (spec 7.3).
public func display(_ confirmed: Page, _ pending: [Submit], _ options: OptimisticOptions = .init()) -> Page {
    pending.reduce(confirmed) { optimistic($0, $1, options) ?? $0 }
}
