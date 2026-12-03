import Foundation

/// The longest path in bytes a client opens or a server accepts (spec 6.5.1, 11).
public let maxPath = 2048

/// Why a query form gives no path.
public enum QueryFailure: String, Error, Sendable {
    case notOffered = "not_offered"
    case required
    case tooLong = "too_long"
}

/// Reports whether a is a query form: it has `to`, a form and no submit (spec 6.5.1).
public func isQueryForm(_ a: Action) -> Bool {
    !(a.to ?? "").isEmpty && !(a.form ?? []).isEmpty && a.submit != true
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

/// Checks the parts of a query form that do not depend on the user's values:
/// no gesture, no `#` in the filled `to`, unique non-empty names and initial
/// values of the right shape.
func queryOK(_ a: Action, _ filled: String) -> Bool {
    if a.scope.level == "gesture" || filled.utf8.contains(UInt8(ascii: "#")) { return false }
    var seen: Set<ID> = []
    for input in a.form ?? [] {
        if input.name.isEmpty || !seen.insert(ID(input.name)).inserted { return false }
        if queryValues(input.type, input.value) == nil { return false }
    }
    return true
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
        guard isQueryForm(a), let filled = fill(a, subject: subject, target: target), queryOK(a, filled) else {
            return .failure(.notOffered)
        }
        // n is the byte length of the path so far. Pairs stop being encoded once
        // it passes maxPath, so the work is bounded whatever the input size.
        var pairs: [String] = []
        var n = filled.utf8.count
        var missing = false
        var tooLong = n > maxPath
        for input in a.form ?? [] {
            let v = values.keys.contains(input.name) ? values[input.name] : input.value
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

