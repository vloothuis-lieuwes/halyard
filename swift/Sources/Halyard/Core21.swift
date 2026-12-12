/// The most entries a region list holds (spec 10.2.1).
public let maxRegions = 32

/// Region navigation rules of a region type (spec 10.2.5).
public let regionPush = "push"
public let regionReset = "reset"

/// Region id to its region stack: the paths opened in it, oldest first,
/// without the region's own path.
public typealias RegionStacks = [String: [String]]

/// Whether id matches `[a-z][a-z0-9-]*`.
public func validRegionID(_ id: String) -> Bool {
    guard let f = id.utf8.first, f >= 0x61, f <= 0x7a else { return false }
    return id.utf8.allSatisfy { ($0 >= 0x61 && $0 <= 0x7a) || ($0 >= 0x30 && $0 <= 0x39) || $0 == 0x2d }
}

/// The region entries of a screen whose page is page (spec 10.2.1): the
/// page's `regions`, else the shell's. Drops an entry with a bad or repeated
/// id, no type or a bad path, and keeps at most 32. An empty path reads as absent.
public func regionsOf(_ page: Page?, _ shell: Shell?) -> [Region] {
    var out: [Region] = []
    var seen = Set<String>()
    for var r in page?.regions ?? shell?.regions ?? [] {
        if out.count == maxRegions { break }
        if r.path == "" { r.path = nil }
        guard validRegionID(r.id), !seen.contains(r.id), !r.type.isEmpty, r.path.map(validPath) ?? true else { continue }
        seen.insert(r.id)
        out.append(r)
    }
    return out
}

/// The region stacks of every region after the user activates open action a
/// from region from (nil: the screen) (spec 10.2.3). depth is the index of
/// the page the action is on in from's region stack, -1 for the region's
/// own path, nil for the top; a depth below -1 leaves the stacks unchanged.
/// Nil when the client opens `to` as a screen instead. From a page in the region, a `to` with the same part before `?`
/// as that page replaces it in place and keeps the pages above it; another
/// `to` drops the pages above it and is pushed. A bad `to` leaves the
/// stacks unchanged.
public func regionOpen(_ regions: [Region], _ stacks: RegionStacks, from: String?, _ a: Action, depth: Int? = nil) -> RegionStacks? {
    guard let id = a.region, !id.isEmpty, let r = regions.first(where: { $0.id == id }) else { return nil }
    var out = RegionStacks()
    for x in regions { out[x.id] = stacks[x.id] ?? [] }
    guard let to = a.to, validPath(to), (depth ?? -1) >= -1 else { return out }
    guard from == id else {
        out[id] = [to]
        return out
    }
    var st = out[id] ?? []
    let at = min(depth ?? st.count - 1, st.count - 1)
    let shown = at >= 0 ? st[at] : r.path
    if let shown, samePage(shown, to) {
        if at >= 0 { st[at] = to } else { st = [to] }
    } else {
        st = Array(st.prefix(at + 1)) + [to]
    }
    out[id] = st
    return out
}

/// Whether paths a and b have the same part before `?` (spec 6.5.1, 10.2.3).
public func samePage(_ a: String, _ b: String) -> Bool {
    !a.isEmpty && !b.isEmpty && a.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false).first
        == b.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false).first
}

/// The region stacks after navigation to `to` from the page at depth in
/// region from (as for `regionOpen`), when `to` updates that page in place
/// (spec 10.2.3): it has the same part before `?` as that page. Nil
/// otherwise, or when there is no such region.
public func regionInPlace(_ regions: [Region], _ stacks: RegionStacks, from: String, to: String, depth: Int? = nil) -> RegionStacks? {
    guard let r = regions.first(where: { $0.id == from }), validPath(to), (depth ?? -1) >= -1 else { return nil }
    let st = stacks[from] ?? []
    let at = min(depth ?? st.count - 1, st.count - 1)
    guard let shown = at >= 0 ? st[at] : r.path, samePage(shown, to) else { return nil }
    var a = Action(id: "", kind: "open", label: "", scope: Scope(level: "page"), to: to)
    a.region = from
    return regionOpen(regions, stacks, from: from, a, depth: at)
}

/// The region stacks of every region after the user chooses menu entry e
/// (spec 10.6, choosing an entry). Nil when the client opens the entry as a
/// screen instead: its entry action names no region, the screen has no such
/// region, or task is true (the current entry of the screen stack is a task).
public func menuOpen(_ regions: [Region], _ stacks: RegionStacks, _ e: MenuEntry, task: Bool = false) -> RegionStacks? {
    guard !task, let id = e.action.region, !id.isEmpty else { return nil }
    var a = Action(id: e.action.id, kind: "open", label: e.label, scope: Scope(level: "page"), to: e.path)
    a.region = id
    return regionOpen(regions, stacks, from: nil, a)
}

/// The screen stack after the user chooses menu entry e and it does not
/// open in a region (spec 10.6, choosing an entry): intent `task` opens its
/// path as a task on stack; any other intent resets the stack to it.
public func menuStack(_ stack: [Screen], _ e: MenuEntry) -> [Screen] {
    guard validPath(e.path) else { return stack }
    return e.action.intent == "task" ? navigate(stack, Nav(to: e.path, intent: "task"), home: "") : [Screen(path: e.path)]
}

/// The screen stack after navigation n from a page in a region whose type
/// has rule (spec 10.2.5), and whether the region's top page closes. `push`
/// opens `to` by intent, as does intent `task` under any rule; any other
/// rule replaces the stack with one drill
/// entry. A bad `to` ignores the whole navigation.
public func regionNavigate(_ rule: String?, _ stack: [Screen], _ n: Nav) -> (stack: [Screen], close: Bool) {
    let to = n.to ?? ""
    if !to.isEmpty && !validPath(to) { return (stack, false) }
    var out = stack
    if !to.isEmpty {
        out = rule == regionPush || n.intent == "task" ? navigate(stack, Nav(to: to, intent: n.intent), home: "") : [Screen(path: to)]
    }
    return (out, n.dismiss == true)
}

/// The stacks of the entries of after when the screen changes from before
/// (spec 10.2.4): same id, type and path keeps its stack; others start empty.
public func regionKeep(_ before: [Region], _ after: [Region], _ stacks: RegionStacks) -> RegionStacks {
    var out = RegionStacks()
    for r in after {
        let o = before.first { $0.id == r.id }
        out[r.id] = o != nil && o!.type == r.type && (o!.path ?? "") == (r.path ?? "") ? stacks[r.id] ?? [] : []
    }
    return out
}

/// Whether k is a navigation key: one character from a-z or 0-9 (spec 10.4).
public func validNavKey(_ k: String?) -> Bool {
    guard let k, k.utf8.count == 1, let c = k.utf8.first else { return false }
    return (c >= 0x61 && c <= 0x7a) || (c >= 0x30 && c <= 0x39)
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

/// The choices a relation input offers from its source page: each labelled
/// block's id as value, its label as text (spec 6.5.2). A block without a
/// label is not offered (spec 3).
public func relationChoices(_ page: Page) -> [Choice] {
    page.blocks.compactMap { b in b.name.map { Choice(value: b.id.string, label: $0) } }
}

/// A create control of a relation input: its label and the path it opens (spec 6.5.2).
public struct CreateEntry: Codable, Equatable, Sendable {
    public var label: String
    public var path: String
}

/// The create controls of a relation input for the search text (spec
/// 6.5.2): each entry's `to` with the text as `q`, built as for `source`.
/// Entries with an empty label or a path the client may not follow are left
/// out.
public func createEntries(_ create: [(label: String, to: String)], query text: String) -> [CreateEntry] {
    create.compactMap { c in
        guard !c.label.isEmpty, let path = relationPath(c.to, query: text) else { return nil }
        return CreateEntry(label: c.label, path: path)
    }
}

/// A suggestion entry of a Markdown input (spec 6.5.2).
public struct SuggestEntry: Codable, Equatable, Sendable {
    public var trigger: String
    public var source: String

    public init(trigger: String, source: String) {
        self.trigger = trigger
        self.source = source
    }
}

/// The entries of a Markdown input's `suggest` a client uses (spec 6.5.2):
/// an ASCII punctuation trigger, once, and a usable source.
public func suggestEntries(_ suggest: [SuggestEntry]) -> [SuggestEntry] {
    var out: [SuggestEntry] = []
    for e in suggest {
        let u = Array(e.trigger.unicodeScalars)
        guard u.count == 1, let c = u.first, c.isASCII else { continue }
        let v = c.value
        guard (0x21...0x2F).contains(v) || (0x3A...0x40).contains(v) || (0x5B...0x60).contains(v) || (0x7B...0x7E).contains(v)
        else { continue }
        guard !out.contains(where: { $0.trigger == e.trigger }), relationPath(e.source, query: "") != nil else { continue }
        out.append(e)
    }
    return out
}

/// The longest query after a trigger, in code points (spec 6.5.2).
public let maxSuggestQuery = 64

/// The longest `insert` of a suggestion, in code points (spec 6.5.2).
public let maxSuggestInsert = 1024

/// The query before the caret: its entry's trigger, the query, and the code
/// point index of the trigger (spec 6.5.2).
public struct SuggestQuery: Codable, Equatable, Sendable {
    public var trigger: String
    public var query: String
    public var start: Int
}

/// The query before the caret, which counts code points (Unicode scalars),
/// in text (spec 6.5.2). entries are the ones `suggestEntries` keeps.
public func suggestQuery(_ entries: [SuggestEntry], text: String, caret: Int) -> SuggestQuery? {
    let cps = Array(text.unicodeScalars)
    guard caret >= 1, caret <= cps.count else { return nil }
    func space(_ c: Unicode.Scalar) -> Bool { c == " " || c == "\t" || c == "\n" || c == "\r" }
    // The word before the caret starts at i; the trigger is its first character.
    var i = caret
    while i > 0, !space(cps[i - 1]) {
        i -= 1
        if caret - i > maxSuggestQuery + 1 { return nil }
    }
    guard i < caret, let e = entries.first(where: { $0.trigger == String(cps[i]) }) else { return nil }
    var q = String.UnicodeScalarView()
    q.append(contentsOf: cps[(i + 1)..<caret])
    return SuggestQuery(trigger: e.trigger, query: String(q), start: i)
}

/// A suggestion: the block id, its label, and the text a pick inserts (spec 6.5.2).
public struct SuggestChoice: Codable, Equatable, Sendable {
    public var value: String
    public var label: String
    public var insert: String
}

/// The choices of a suggestion page (spec 6.5.2): blocks whose props hold a
/// string `insert`, without control characters, of 1 to 1024 code points.
public func suggestChoices(_ page: Page) -> [SuggestChoice] {
    page.blocks.compactMap { b in
        guard case .string(let raw)? = b.props?["insert"], let label = b.name else { return nil }
        var ins = String.UnicodeScalarView()
        ins.append(contentsOf: raw.unicodeScalars.filter { !($0.value <= 0x1F || (0x7F...0x9F).contains($0.value)) })
        guard !ins.isEmpty, ins.count <= maxSuggestInsert else { return nil }
        return SuggestChoice(value: b.id.string, label: label, insert: String(ins))
    }
}

/// The header an upload carries, with the value `1` (spec 11.1).
public let uploadHeader = "Halyard-Upload"

/// Whether a is a bulk action: kind submit with many, and block level or a
/// drop gesture (spec 6.8).
public func isBulk(_ a: Action) -> Bool {
    a.many == true && a.kind == "submit" && !a.isFormAction && (a.scope.level == "block" || isDropAction(a))
}

/// Whether a is a bulk drop (spec 6.4, 6.8).
public func isBulkDrop(_ a: Action) -> Bool { isBulk(a) && isDropAction(a) }

func isDropAction(_ a: Action) -> Bool { a.scope.level == "gesture" && a.scope.gesture == "drop" }

/// Whether s is a valid group key (spec 6.3): 1 to 64 of a-z, 0-9, `.`, `_`, `-`.
public func validSelectKey(_ s: String) -> Bool {
    (1...64).contains(s.utf8.count) && s.utf8.allSatisfy {
        ($0 >= 0x61 && $0 <= 0x7a) || ($0 >= 0x30 && $0 <= 0x39) || $0 == 0x2e || $0 == 0x5f || $0 == 0x2d
    }
}

extension Resolver {
    /// The group key of block id (spec 6.8); nil when no bulk action applies
    /// to it. An absent or malformed key reads as "".
    public func selectKey(_ id: ID) -> String? {
        guard blockActions(id).contains(where: isBulk) else { return nil }
        let key = page.blocks.first { $0.id == id }?.class.flatMap { page.classes?[$0]?.select } ?? ""
        return validSelectKey(key) ? key : ""
    }

    /// Each bulk action that applies to at least one block in ids, in page
    /// order, with those blocks in ids order (spec 6.8). A bulk drop applies
    /// to a block with a drop target.
    public func bulkActions(_ ids: [ID]) -> [(action: Action, subjects: [ID])] {
        (page.actions ?? []).compactMap { a in
            guard isBulk(a) else { return nil }
            let subs = applicableSubjects(a, ids)
            return subs.isEmpty ? nil : (a, subs)
        }
    }

    /// The blocks in ids that bulk action a applies to, in ids order. For a
    /// bulk drop with a target, the blocks that may drop on target.
    public func applicableSubjects(_ a: Action, _ ids: [ID], target: ID = "") -> [ID] {
        ids.filter { id in
            if isDropAction(a) {
                let ts = dropTargets(a.id, id)
                return target.isEmpty ? !ts.isEmpty : ts.contains(target)
            }
            return blockActions(id).contains { $0.id == a.id }
        }
    }

    /// The drop targets of drop action actionID that a block in ids may drop
    /// on, in markup order, with those blocks in ids order (spec 6.8).
    public func dropZones(_ actionID: ID, _ ids: [ID]) -> [(target: ID, subjects: [ID])] {
        var per: [ID: [ID]] = [:]
        for id in ids { for t in dropTargets(actionID, id) { per[t, default: []].append(id) } }
        return (page.markup ?? []).compactMap { m in per[m.id].map { (m.id, $0) } }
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
        let target = s.target ?? ""
        guard let a = actions.last(where: { $0.id == s.action && isBulk($0) }), isBulkDrop(a) == !target.isEmpty
        else { return unknown(ids[0]) }
        for id in ids where r.applicableSubjects(a, [id], target: target).isEmpty { return unknown(id) }
        return .action(a)
    }
    if !(s.subjectPreconditions ?? [:]).isEmpty {
        return .problem(Problem(code: "invalid", detail: "Subject preconditions go with subjects."))
    }
    let subject = s.subject ?? ""
    var candidates: [Action]
    if let target = s.target, !target.isEmpty {
        candidates = r.dropTargets(s.action, subject).contains(target) ? Array(actions.filter { $0.id == s.action }.suffix(1)) : []
    } else if let field = s.field, !field.isEmpty {
        candidates = r.fieldActions(subject, field)
    } else {
        candidates = r.blockActions(subject) + r.markupActions(subject) + r.markActions(subject)
        if subject.isEmpty || subject == page.subject { candidates += r.pageActions() }
        // A form action's subject is its form, wherever it is drawn (spec
        // 6.5): only the form's actions match it.
        candidates = candidates.filter { !$0.isFormAction } + r.formActions(subject)
    }
    guard let a = candidates.first(where: { $0.id == s.action && $0.kind == "submit" }) else { return unknown(s.subject) }
    if let bad = checkChange(r, a, s) { return .problem(bad) }
    if isQuote(a), let path = quoteProblem(s.values) {
        var p = Problem(code: "invalid", detail: "The quote is not valid.")
        p.path = path
        if !subject.isEmpty { p.subject = subject }
        return .problem(p)
    }
    return .action(a)
}

/// Refuses a submit of a form action with a value whose name is not an
/// input of the form, naming the first such name in code-point order (spec
/// 6.5), and a change of an autosave action with no values (spec 6.5.4). A
/// client that does not know `commit` sends the whole form, so several
/// inputs and readonly inputs pass; the data source never writes a readonly
/// input. Nil for any other submit.
private func checkChange(_ r: Resolver, _ a: Action, _ s: Submit) -> Problem? {
    guard let form = a.formID else { return nil }
    let names = (s.values ?? [:]).keys.sorted { Array($0.unicodeScalars.map(\.value)).lexicographicallyPrecedes($1.unicodeScalars.map(\.value)) }
    var p = Problem(code: "invalid", detail: "A change sends an input.")
    p.subject = form
    if names.isEmpty { return r.autosaveAction(form)?.id == a.id ? p : nil }
    let inputs = r.form(form) ?? []
    guard let bad = names.first(where: { n in !inputs.contains(where: { $0.name == n }) }) else { return nil }
    p.path = "/values/" + bad.map { $0 == "~" ? "~0" : $0 == "/" ? "~1" : String($0) }.joined()
    p.detail = "This form has no such input."
    return p
}

private func bulkShape(_ s: Submit) -> String? {
    let ids = s.subjects ?? []
    if ids.count > maxSubjects { return "Too many subjects." }
    if !(s.subject ?? "").isEmpty || !(s.field ?? "").isEmpty || !(s.preconditions ?? [:]).isEmpty {
        return "Subjects go without subject, field and preconditions."
    }
    var seen = Set<ID>()
    for id in ids {
        if id.isEmpty || !seen.insert(id).inserted { return "Subjects must be distinct block ids." }
    }
    for id in (s.subjectPreconditions ?? [:]).keys where !seen.contains(id) {
        return "Subject preconditions name a subject that is not sent."
    }
    return nil
}
