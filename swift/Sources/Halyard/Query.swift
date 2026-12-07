import Foundation

/// The longest path in bytes a client opens or a server accepts (spec 6.5.1, 11).
public let maxPath = 2048

/// Why a query form gives no path.
public enum QueryFailure: String, Error, Sendable {
    case notOffered = "not_offered"
    case required
    case tooLong = "too_long"
}

/// The block type of an input (spec 6.5).
public let inputType = "halyard.input@1"
/// The markup kind of a form (spec 6.5).
public let formType = "halyard.form@1"

private let inputTypes: Set<String> = ["text", "longtext", "choice", "multichoice", "date", "number", "boolean", "relation", "file"]

/// Whether type is an app input type (spec 6.5): `vocab.name`, where the
/// vocabulary is not `halyard`. A client draws one with an app control, or
/// else as `text`.
public func appInputType(_ type: String) -> Bool {
    let parts = type.split(separator: ".", omittingEmptySubsequences: false)
    func name(_ s: Substring) -> Bool {
        guard let first = s.unicodeScalars.first, ("a"..."z").contains(first) else { return false }
        return s.unicodeScalars.allSatisfy { ("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "-" }
    }
    return parts.count == 2 && name(parts[0]) && name(parts[1]) && parts[0] != "halyard"
}

/// One input block of a form (spec 6.5).
public struct FormInput: Equatable, Sendable {
    /// The input block's id.
    public let id: ID
    public let label: String
    public let props: Baseline.InputV1

    /// The input of block b, or nil when its props do not decode.
    public init?(_ b: Block) {
        guard TypeName.same(b.type, inputType), let props = Baseline.InputV1.decode(b.props) else { return nil }
        id = b.id
        label = b.name
        self.props = props
    }

    public var name: String { props.name }
    /// The input type; an unknown or empty type is `text`.
    public var type: String { inputTypes.contains(props.input) ? props.input : "text" }
    public var required: Bool { props.required }
    /// A file input is never readonly (spec 6.5.2).
    public var readonly: Bool { props.readonly && type != "file" }

    /// The initial value in the shape of a submit value (spec 6.5.1): a list
    /// for `multichoice`, a boolean for `boolean`, else a string.
    public var initial: JSONValue {
        switch type {
        case "multichoice": .array(props.values.map(JSONValue.string))
        case "boolean": .bool(props.value == "true")
        case "file": .string("")
        default: .string(props.value)
        }
    }

    /// The value sent for v, the user's value or nil when the user gave none.
    /// A readonly input sends its initial value.
    public func value(_ v: JSONValue?) -> JSONValue {
        readonly ? initial : v ?? initial
    }
}

/// The values an input gives, or nil when v has the wrong shape for the input type (spec 6.5.1).
public func queryValues(_ type: String, _ v: JSONValue?) -> [String]? {
    switch (type, v) {
    case (_, nil), (_, .null?): return []
    case ("boolean", .bool(let b)?): return b ? ["true"] : []
    case ("boolean", _): return nil
    case ("multichoice", .array(let a)?):
        let strings = a.compactMap(\.stringValue)
        return strings.count == a.count ? strings.filter { !$0.isEmpty } : nil
    case ("multichoice", _): return nil
    case (_, .string(let s)?): return s.isEmpty ? [] : [s]
    default: return nil
    }
}

private func unescapeQuery(_ s: Substring) -> String? {
    var bytes: [UInt8] = []
    var it = s.utf8.makeIterator()
    func hex(_ b: UInt8) -> UInt8? {
        switch b {
        case UInt8(ascii: "0")...UInt8(ascii: "9"): b - UInt8(ascii: "0")
        case UInt8(ascii: "a")...UInt8(ascii: "f"): b - UInt8(ascii: "a") + 10
        case UInt8(ascii: "A")...UInt8(ascii: "F"): b - UInt8(ascii: "A") + 10
        default: nil
        }
    }
    while let b = it.next() {
        switch b {
        case UInt8(ascii: "+"): bytes.append(0x20)
        case UInt8(ascii: "%"):
            guard let h = it.next().flatMap(hex), let l = it.next().flatMap(hex) else { return nil }
            bytes.append(h << 4 | l)
        default: bytes.append(b)
        }
    }
    return String(bytes: bytes, encoding: .utf8)
}

/// The query of path as ordered name and value pairs, keeping repeated names
/// (spec 6.5.1). The query starts after the first `?`. A pair with a bad
/// escape or invalid UTF-8 is left out.
public func parseQuery(_ path: String) -> [(name: String, value: String)] {
    guard let at = path.firstIndex(of: "?") else { return [] }
    return path[path.index(after: at)...].split(separator: "&", omittingEmptySubsequences: true).compactMap { part in
        let eq = part.firstIndex(of: "=")
        guard let name = unescapeQuery(part[..<(eq ?? part.endIndex)]),
            let value = unescapeQuery(eq.map { part[part.index(after: $0)...] } ?? "")
        else { return nil }
        return (name, value)
    }
}

extension Resolver {
    /// The path a query form opens (spec 6.5.1). values holds what the user
    /// entered by input name. A name absent from values takes the input's
    /// initial value; `.null` clears it.
    public func query(_ a: Action, subject: ID, target: ID = "", values: [String: JSONValue] = [:])
        -> Result<String, QueryFailure>
    {
        guard isQueryForm(a, subject), let inputs = form(subject), let filled = fill(a, subject: subject, target: target),
            !filled.utf8.contains(UInt8(ascii: "#")), !inputs.contains(where: { $0.type == "file" }),
            markupActions(subject).contains(where: { $0.id == a.id })
        else {
            return .failure(.notOffered)
        }
        // n is the byte length of the path so far. Pairs stop being encoded once
        // it passes maxPath, so the work is bounded whatever the input size.
        var pairs: [String] = []
        var n = filled.utf8.count
        var missing = false
        var tooLong = n > maxPath
        for input in inputs {
            let v: JSONValue? = input.readonly ? input.initial : values.keys.contains(input.name) ? values[input.name] : input.initial
            guard let vs = queryValues(input.type, v) else { return .failure(.notOffered) }
            if input.required == true && vs.isEmpty { missing = true }
            for s in vs {
                if tooLong || n + 2 + input.name.utf8.count + s.utf8.count > maxPath {
                    tooLong = true
                    continue
                }
                let p = escape(input.name) + "=" + escape(s)
                n += 1 + p.utf8.count
                tooLong = n > maxPath
                pairs.append(p)
            }
        }
        if missing { return .failure(.required) }
        if tooLong { return .failure(.tooLong) }
        if pairs.isEmpty { return .success(filled) }
        return .success(filled + (filled.contains("?") ? "&" : "?") + pairs.joined(separator: "&"))
    }
}


/// The `commit` of an autosave action (spec 6.5.4).
public let commitChange = "change"

/// Why a kept change of an autosave action sends nothing (spec 6.5.4).
public enum ChangeFailure: String, Error, Sendable {
    /// The action is not the form's autosave action, the name is not a
    /// non-readonly input of the form, or a value has the wrong shape.
    case notOffered = "not_offered"
    /// A required input has no value.
    case required
    /// The value equals the input's effective value.
    case unchanged
}

/// What one kept change of an autosave action sends (spec 6.5.4).
public struct ChangeSubmit: Equatable, Sendable {
    /// The one kept input by name, shaped as in 6.5.1.
    public var values: [String: JSONValue]
    /// The form's token for that input's field, when the action touches it.
    public var preconditions: [ID: String]
}

/// The value a submit sends for an input of type that gives values (spec 6.5).
func submitValue(_ type: String, _ values: [String]) -> JSONValue {
    switch type {
    case "boolean": .bool(!values.isEmpty)
    case "multichoice": .array(values.map(JSONValue.string))
    default: .string(values.first ?? "")
    }
}

extension Resolver {
    /// The autosave action of form id (spec 6.5.4): its one offered submit
    /// form action with `commit` `change`. Nil when it offers none or several,
    /// when that action has a `confirm`, or when the form holds a `file` input.
    public func autosaveAction(_ id: ID) -> Action? {
        guard let inputs = form(id), !inputs.contains(where: { $0.type == "file" }) else { return nil }
        let auto = markupActions(id).filter { $0.kind == "submit" && $0.commit == commitChange && isFormAction($0, id) }
        guard auto.count == 1, (auto[0].confirm ?? "").isEmpty else { return nil }
        return auto[0]
    }

    /// What the change of autosave action a on form id sends when the user
    /// keeps value in input name (spec 6.5.4): values with that one input,
    /// and the form's token for its field when `touches` names it. effective
    /// is the value of the input's last pending change, if any; else its
    /// value on this page counts.
    public func changeSubmit(_ a: Action, form id: ID, name: String, value: JSONValue?, effective: JSONValue? = nil)
        -> Result<ChangeSubmit, ChangeFailure>
    {
        guard let auto = autosaveAction(id), auto.id == a.id,
            let input = form(id)?.first(where: { $0.name == name }), !input.readonly
        else { return .failure(.notOffered) }
        guard let vs = queryValues(input.type, value), let was = queryValues(input.type, effective ?? input.initial) else {
            return .failure(.notOffered)
        }
        if input.required && vs.isEmpty { return .failure(.required) }
        if vs == was { return .failure(.unchanged) }
        return .success(ChangeSubmit(values: [name: submitValue(input.type, vs)],
            preconditions: preconditions(auto, subject: id, fields: [ID(name)])))
    }
}
