/// Bounds of page facts (spec 2.2, 17). A server sends at most `budget`
/// facts and at most `budgetText` code points of label and value summed over
/// all facts. A client keeps at most `max` facts and cuts each label and
/// value to `maxText` code points.
public enum FactLimits {
    public static let budget = 4
    public static let budgetText = 120
    public static let max = 8
    public static let maxText = 256
}

/// The state a value is in, for emphasis (spec 17). An unknown tone reads
/// as `neutral`.
public enum Tone: String, Codable, Sendable, CaseIterable {
    case neutral, info, active, waiting, success, warning, danger
}

/// One short fact about a page, shown with its title (spec 2.2, 17): a
/// `halyard.field` without `field`, plus `tone` and `action`.
public struct Fact: Equatable, Sendable {
    public var label: String
    /// States the fact on its own. Never empty.
    public var value: String
    /// What `raw` holds: empty, `date`, `instant`, `number` or `money`.
    public var kind: String
    public var raw: String
    public var currency: String
    public var tone: Tone
    /// The id of a page action of scope level `page` that the fact runs. Nil: none.
    public var action: ID?

    public init(label: String, value: String, kind: String = "", raw: String = "", currency: String = "",
        tone: Tone = .neutral, action: ID? = nil)
    {
        self.label = label
        self.value = value
        self.kind = kind
        self.raw = raw
        self.currency = currency
        self.tone = tone
        self.action = action
    }
}

/// Problem codes of facts besides those of tolerant decoding (spec 19).
public enum FactProblem {
    /// The list had more than `FactLimits.max` entries, or a label or value was cut.
    public static let cut = "cut"
    /// The facts are over the server budget (spec 17). They are still shown.
    public static let budget = "budget"
}

/// The facts a client shows for page, in order, and the problems it reports
/// (spec 2.2, 19), sorted by path, then code. A client keeps the first
/// `FactLimits.max` entries. It decodes each against the baseline struct
/// `fact` and drops one that does not decode or whose cleaned value is empty
/// or whitespace only. An
/// unknown tone reads as neutral. An action that names no action of the
/// page with scope level `page` reads as none. Labels and values are cleaned
/// and cut (`cleanFactText`). Kept facts over the server budget are shown
/// and reported.
public func readFacts(_ page: Page) -> (facts: [Fact], problems: [DecodeProblem]) {
    guard let all = page.facts, !all.isEmpty else { return ([], []) }
    let pageActions = Set((page.actions ?? []).filter { $0.scope.level == "page" }.map(\.id))
    var facts: [Fact] = []
    var problems: [DecodeProblem] = []
    func add(_ path: String, _ code: String) { problems.append(DecodeProblem(path: path, code: code)) }
    var entries = all
    if entries.count > FactLimits.max {
        add("/facts", FactProblem.cut)
        entries = Array(entries.prefix(FactLimits.max))
    }
    var text = 0
    for (i, entry) in entries.enumerated() {
        let base = "/facts/\(i)"
        guard let r = decodeStruct(Baseline.manifest, "fact", entry) else { continue }
        for p in r.problems { add(base + p.path, p.code) }
        guard r.ok else { continue }
        let d = Baseline.Fact(r.value)
        let (value, valueCut) = cleanFactText(d.value)
        if value.unicodeScalars.allSatisfy(\.properties.isWhitespace) {
            add(base + "/value", "value")
            continue
        }
        text += d.label.unicodeScalars.count + d.value.unicodeScalars.count
        var action: ID? = d.action.isEmpty ? nil : ID(d.action)
        if let a = action, !pageActions.contains(a) {
            add(base + "/action", "value")
            action = nil
        }
        let (label, labelCut) = cleanFactText(d.label)
        if labelCut { add(base + "/label", FactProblem.cut) }
        if valueCut { add(base + "/value", FactProblem.cut) }
        facts.append(Fact(label: label, value: value, kind: d.kind.rawValue, raw: d.raw, currency: d.currency,
            tone: Tone(rawValue: d.tone.rawValue) ?? .neutral, action: action))
    }
    if facts.count > FactLimits.budget || text > FactLimits.budgetText { add("/facts", FactProblem.budget) }
    problems = problems.enumerated().sorted { a, b in
        if a.element.path != b.element.path { return byCodePoint(a.element.path, b.element.path) }
        if a.element.code != b.element.code { return byCodePoint(a.element.code, b.element.code) }
        return a.offset < b.offset
    }.map(\.element)
    return (facts, problems)
}

/// Prepares a fact's label or value for display (spec 2.2): replaces control
/// characters, bidi controls and line and paragraph separators with spaces,
/// as for notices (7.3), and cuts the text to `FactLimits.maxText` code
/// points. `cut` reports whether it cut.
public func cleanFactText(_ s: String) -> (clean: String, cut: Bool) {
    var out = String.UnicodeScalarView()
    for (n, u) in s.unicodeScalars.enumerated() {
        if n == FactLimits.maxText { return (String(out), true) }
        out.append(isUnsafeScalar(u) ? " " : u)
    }
    return (String(out), false)
}

private func isUnsafeScalar(_ u: Unicode.Scalar) -> Bool {
    switch u.value {
    case 0x200E, 0x200F, 0x202A...0x202E, 0x2066...0x2069, 0x2028, 0x2029: return true
    default: return u.properties.generalCategory == .control
    }
}
