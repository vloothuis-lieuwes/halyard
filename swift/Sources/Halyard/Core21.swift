/// The side path of a screen whose page is page (spec 10.2): the page's
/// `side`, else the shell's. Nil when there is none or when the path breaks
/// the path rules of spec 10.1; the client then shows no side page.
public func sidePath(_ page: Page?, _ shell: Shell?) -> String? {
    let side = [page?.side, shell?.side].compactMap { $0 }.first { !$0.isEmpty } ?? ""
    return !side.isEmpty && validPath(side) ? side : nil
}

/// The stack after navigation n from the side page (spec 10.2): a valid `to`
/// replaces the whole stack with one drill entry; `intent`, `dismiss` and
/// `until` have no effect. Ask the user before replacing unsaved edits.
public func sideNavigate(_ stack: [Screen], _ n: Nav) -> [Screen] {
    guard let to = n.to, !to.isEmpty, validPath(to) else { return stack }
    return [Screen(path: to)]
}

/// The path a `relation` input with source fetches for the typed text (spec
/// 6.5.2): source with `q=text` added as a query form adds it. Nil when
/// source is not a path a client may follow, holds `#`, or the result is
/// longer than 2048 bytes; the client then treats the input as `text`.
public func relationPath(_ source: String?, query text: String) -> String? {
    guard let source, validPath(source), !source.contains("#") else { return nil }
    if text.isEmpty { return source.utf8.count <= maxPath ? source : nil }
    if source.utf8.count + text.utf8.count + 3 > maxPath { return nil }
    let out = source + (source.contains("?") ? "&" : "?") + "q=" + escape(text)
    return out.utf8.count <= maxPath ? out : nil
}

/// The choices a relation input offers from its source page: each block's
/// id as value, its label (default the id) as text (spec 6.5.2).
public func relationChoices(_ page: Page) -> [Choice] {
    page.blocks.map { Choice(value: $0.id.string, label: $0.name) }
}

/// The header an upload carries, with the value `1` (spec 11.1).
public let uploadHeader = "Halyard-Upload"

/// Whether a is a bulk action: block level, submit and many (spec 6.8).
public func isBulk(_ a: Action) -> Bool {
    a.many == true && a.submit == true && a.scope.level == "block"
}

extension Resolver {
    /// The bulk actions that apply to every block in ids, in page order (spec 6.8). Empty for no ids.
    public func bulkActions(_ ids: [ID]) -> [Action] {
        guard let first = ids.first else { return [] }
        let rest = ids.dropFirst().map { Set(blockActions($0).map(\.id)) }
        return blockActions(first).filter { a in isBulk(a) && rest.allSatisfy { $0.contains(a.id) } }
    }
}

/// The result of `check`: the action, or the refusal.
public enum CheckResult: Equatable, Sendable {
    case action(Action)
    case problem(Problem)
}

/// Re-resolves a submit against the page as the server now builds it (spec
/// 7.1, rules 1 and 2), for a server written in Swift. A submit with
/// `subjects` is a bulk submit (spec 6.8): it is refused with `invalid` when
/// it breaks the shape rules, and with `unknown_action` naming the first
/// subject the bulk action does not apply to. Preconditions are not checked.
public func check(_ page: Page, _ s: Submit) -> CheckResult {
    guard let r = try? Resolver(page) else { return .problem(Problem(code: "invalid", detail: "The page is invalid.")) }
    let actions = page.actions ?? []
    func unknown(_ subject: ID?) -> CheckResult {
        var p = Problem(code: "unknown_action", detail: "This action is not available.")
        if let subject, !subject.isEmpty { p.subject = subject }
        return .problem(p)
    }
    if let ids = s.subjects, !ids.isEmpty {
        if let bad = bulkShape(s) { return .problem(Problem(code: "invalid", detail: bad)) }
        let a = actions.first { $0.id == s.action && isBulk($0) }
        for id in ids where a == nil || !r.blockActions(id).contains(where: { $0.id == a!.id }) { return unknown(id) }
        return .action(a!)
    }
    let subject = s.subject ?? ""
    var candidates: [Action]
    if let target = s.target, !target.isEmpty {
        candidates = r.dropTargets(s.action, subject).contains(target) ? Array(actions.filter { $0.id == s.action }.suffix(1)) : []
    } else if let field = s.field, !field.isEmpty {
        candidates = r.fieldActions(subject, field)
    } else {
        candidates = r.blockActions(subject) + r.markupActions(subject)
        if subject.isEmpty || subject == page.subject { candidates += r.pageActions() }
    }
    if let a = candidates.first(where: { $0.id == s.action && $0.submit == true }) { return .action(a) }
    return unknown(s.subject)
}

private func bulkShape(_ s: Submit) -> String? {
    let ids = s.subjects ?? []
    if ids.count > maxSubjects { return "Too many subjects." }
    if !(s.subject ?? "").isEmpty || !(s.target ?? "").isEmpty || !(s.field ?? "").isEmpty || !(s.preconditions ?? [:]).isEmpty {
        return "Subjects go without subject, target, field and preconditions."
    }
    var seen = Set<ID>()
    for id in ids {
        if id.isEmpty || !seen.insert(id).inserted { return "Subjects must be distinct block ids." }
    }
    return nil
}

private func has(_ caps: [String], _ name: String) -> Bool {
    caps.contains { TypeName.canonical($0) == name }
}

/// p as a server sends it to a client whose caps lack `nav@1` (spec 10.1).
public func navFallbackPage(_ p: Page) -> Page {
    guard (p.actions ?? []).contains(where: { $0.intent != nil || $0.dismiss != nil || $0.until != nil }) else { return p }
    var out = p
    out.actions = p.actions?.compactMap(navFallbackAction)
    return out
}

/// p as a server sends it for caps: without `nav@1` the nav fallback (10.1);
/// without `side@1` no `side` (10.2); without `many@1` no bulk actions
/// (6.8); without `upload@1` no actions with a `file` input (6.5.2).
public func capsFallbackPage(_ p: Page, _ caps: [String]) -> Page {
    var out = has(caps, navCap) ? p : navFallbackPage(p)
    if !has(caps, sideCap) { out.side = nil }
    let many = has(caps, manyCap)
    let upload = has(caps, uploadCap)
    if let actions = out.actions {
        let kept = actions.filter { a in
            !((!many && a.many == true) || (!upload && (a.form ?? []).contains { $0.type == "file" }))
        }
        if kept.count != actions.count { out.actions = kept }
    }
    return out
}

/// s as a server sends it for caps: without `side@1`, no `side` (spec 10.2).
public func capsFallbackShell(_ s: Shell, _ caps: [String]) -> Shell {
    var out = s
    if !has(caps, sideCap) { out.side = nil }
    return out
}
