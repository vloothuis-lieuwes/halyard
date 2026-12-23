/// The caps name of a client that follows navigation (spec 10.1).
public let navCap = "nav@1"

/// The most stack entries a client sends and a server uses (spec 10.1).
public let maxStack = 32

/// One entry of a client's stack of screens (spec 10.1). Absent intent: `drill`.
public struct Screen: Codable, Equatable, Sendable {
    public var path: String
    public var intent: String?

    public init(path: String, intent: String? = nil) {
        self.path = path
        self.intent = intent
    }
}

/// The navigation of an action or outcome (spec 10.1).
public struct Nav: Codable, Equatable, Sendable {
    public var to: String?
    public var intent: String?
    public var dismiss: Bool?
    public var until: String?

    public init(to: String? = nil, intent: String? = nil, dismiss: Bool? = nil, until: String? = nil) {
        self.to = to
        self.intent = intent
        self.dismiss = dismiss
        self.until = until
    }
}

/// The navigation of an outcome. A refused outcome has none (spec 7.2);
/// see `needsInput` for its one exception.
public func outcomeNav(_ o: Outcome) -> Nav {
    o.outcome == "stored" ? Nav(to: o.to, intent: o.intent, dismiss: o.dismiss, until: o.until) : Nav()
}

/// The path a refused outcome asks the client to open as a task (spec 7.2):
/// exactly one problem of code `needs_input` and a `to` the client may
/// follow. Nil otherwise; the refusal then shows as usual.
public func needsInput(_ o: Outcome) -> String? {
    guard o.outcome == "refused", let problems = o.refused, problems.count == 1, problems[0].code == "needs_input",
        let to = o.to, validPath(to)
    else { return nil }
    return to
}

/// Whether a client may follow path p: it starts with `/`, not with `//` or
/// `/\`, and holds no ASCII control character (spec 10.1). It compares bytes:
/// a slash and a combining mark are one Character.
public func validPath(_ p: String) -> Bool {
    let b = p.utf8
    return b.starts(with: "/".utf8) && !b.starts(with: "//".utf8) && !b.starts(with: "/\\".utf8)
        && !b.contains { $0 < 0x20 || $0 == 0x7f }
}

/// Whether path could resolve outside the server base: it has a `.` or `..`
/// segment or a backslash, also when encoded (spec 6.1.3). Some servers
/// decode `%2f` to a slash, so it ends a segment too.
func leavesBase(_ path: String) -> Bool {
    // Only ASCII matters. Without the rest, no combining mark hides a slash.
    let p = String(decoding: path.utf8.map { $0 < 0x80 ? $0 : UInt8(ascii: "x") }, as: UTF8.self).lowercased()
    if p.contains("\\") || p.contains("%5c") { return true }
    let decoded = p.prefix { $0 != "?" }.replacingOccurrences(of: "%2e", with: ".").replacingOccurrences(of: "%2f", with: "/")
    return decoded.split(separator: "/").contains { $0 == "." || $0 == ".." }
}

/// The stack after navigation n (spec 10.1). home is the shell's home path.
/// A navigation with a path the client may not follow leaves the stack as it is.
public func navigate(_ stack: [Screen], _ n: Nav, home: String) -> [Screen] {
    var out = stack
    let to = n.to ?? ""
    let until = n.until ?? ""
    if (!to.isEmpty && !validPath(to)) || (n.dismiss == true && !until.isEmpty && !validPath(until)) { return out }
    if n.dismiss == true {
        out = dismiss(out, until)
        if out.isEmpty { out.append(Screen(path: home)) }
    }
    if to.isEmpty { return out }
    switch n.intent {
    case "task": out.append(Screen(path: to, intent: "task"))
    case "replace":
        if out.isEmpty { out.append(Screen(path: to)) } else { out[out.count - 1].path = to }
    default:
        if out.last.map({ !$0.path.utf8.elementsEqual(to.utf8) }) ?? true { out.append(Screen(path: to)) }
    }
    return out
}

private func dismiss(_ s: [Screen], _ until: String) -> [Screen] {
    if s.isEmpty { return s }
    if until.isEmpty { return Array(s.dropLast()) }
    for i in stride(from: s.count - 2, through: 0, by: -1) where s[i].path.utf8.elementsEqual(until.utf8) {
        return Array(s[...i])
    }
    var out = s
    out[out.count - 1] = Screen(path: until)
    return out
}

private func trimmed(_ s: ArraySlice<Screen>) -> [Screen] {
    s.map { Screen(path: $0.path, intent: $0.intent == "task" ? "task" : nil) }
}

/// The stack of a submit as a server may use it (spec 10.1): the newest
/// `maxStack` entries, with intents other than `task` read as `drill`. Empty
/// when the last entry is not the submit's path or the stack is malformed.
/// A hint only: never use it for authority, and do not store or log it.
public func screens(_ s: Submit) -> [Screen] {
    guard case .array(let raw)? = s.stack, !raw.isEmpty else { return [] }
    var list: [Screen] = []
    for e in raw {
        guard let o = e.objectValue, let path = o["path"]?.stringValue else { return [] }
        list.append(Screen(path: path, intent: o["intent"]?.stringValue))
    }
    guard list.last?.path.utf8.elementsEqual(s.path.utf8) == true else { return [] }
    return trimmed(list.suffix(maxStack))
}

/// The newest entries of stack a client sends with a submit.
public func stackToSend(_ stack: [Screen]) -> [Screen] { trimmed(stack.suffix(maxStack)) }

/// o as a server sends it to a client whose caps lack `nav@1` (spec 10.1).
public func navFallbackOutcome(_ o: Outcome) -> Outcome {
    if o.intent == nil && o.dismiss == nil && o.until == nil { return o }
    var out = o
    out.intent = nil
    out.dismiss = nil
    out.until = nil
    if o.dismiss == true, (o.to ?? "").isEmpty, let until = o.until, !until.isEmpty { out.to = until }
    return out
}

/// a as a server sends it to a client whose caps lack `nav@1` (spec 10.1),
/// or nil when it must be left out. An action of kind `dismiss` becomes kind
/// `open` with its `to`, else its `until`; without either it is left out.
/// `intent` and `until` are removed.
public func navFallbackAction(_ a: Action) -> Action? {
    if a.kind != "dismiss" && a.intent == nil && a.until == nil { return a }
    var out = a
    out.intent = nil
    out.until = nil
    if a.kind == "dismiss" {
        let to = (a.to ?? "").isEmpty ? (a.until ?? "") : (a.to ?? "")
        if to.isEmpty { return nil }
        out.kind = "open"
        out.prefetch = nil
        out.to = to
    }
    return out
}
