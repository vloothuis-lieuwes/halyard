/// Bounds of marks (spec 3.1) and quote values (spec 6.4), in code points
/// except `maxMarks`.
public let maxMarks = 256
public let maxMarkLabel = 256
public let maxQuote = 1000
public let maxQuoteContext = 32

/// A passage of a block's text (spec 3.1). `start` and `end` are code point
/// offsets into the block's string prop `text`.
public struct Mark: Codable, Equatable, Sendable, Identifiable {
    public var id: ID
    public var start: Int
    public var end: Int
    public var label: String
    public var `class`: ID?

    public init(id: ID, start: Int, end: Int, label: String, class cls: ID? = nil) {
        self.id = id
        self.start = start
        self.end = end
        self.label = label
        self.class = cls
    }

    /// The covered text of `text`, by code points. Empty when the offsets do not fit.
    public func covered(in text: String) -> String {
        let scalars = Array(text.unicodeScalars)
        guard start >= 0, end <= scalars.count, start < end else { return "" }
        var s = String.UnicodeScalarView()
        s.append(contentsOf: scalars[start..<end])
        return String(s)
    }
}

private func integer(_ v: JSONValue?) -> Int? {
    guard let d = v?.numberValue, d == d.rounded(.towardZero), abs(d) <= 9_007_199_254_740_992 else { return nil }
    return Int(d)
}

/// The marks a client keeps for b, in order (spec 3.1). Empty when b's
/// `text` prop is absent or not a string, or `marks` is not a list.
public func marks(_ b: Block) -> [Mark] {
    guard let text = b.props?["text"]?.stringValue, let list = b.marks?.arrayValue else { return [] }
    let n = text.unicodeScalars.count
    var out: [Mark] = []
    for entry in list.prefix(maxMarks) {
        guard let o = entry.objectValue, let id = o["id"]?.stringValue, !id.isEmpty,
            let start = integer(o["start"]), let end = integer(o["end"]),
            let label = o["label"]?.stringValue
        else { continue }
        let cls: ID?
        switch o["class"] {
        case nil: cls = nil
        case .string(let s)?: cls = ID(s)
        default: continue
        }
        let l = label.unicodeScalars.count
        guard start >= 0, end > start, end <= n, l >= 1, l <= maxMarkLabel else { continue }
        out.append(Mark(id: ID(id), start: start, end: end, label: label, class: cls))
    }
    return out
}

/// The ids that count for `duplicate_id`: every entry's id that is a
/// non-empty string, kept or not (spec 3.1, 12).
func markIDs(_ b: Block) -> [ID] {
    (b.marks?.arrayValue ?? []).compactMap { e in
        guard let id = e.objectValue?["id"]?.stringValue, !id.isEmpty else { return nil }
        return ID(id)
    }
}

/// Reports whether a is a quote gesture action (spec 6.4).
public func isQuote(_ a: Action) -> Bool { a.scope.level == "gesture" && a.scope.gesture == "quote" }

/// Checks the values of a quote submit (spec 6.4): none at all, or a string
/// `quote` of 1 to 1000 code points with string `prefix` and `suffix` of at
/// most 32. Other names are the type's to define. Returns the JSON pointer
/// of the first bad value, or nil.
public func quoteProblem(_ values: [String: JSONValue]?) -> String? {
    guard let values, !values.isEmpty else { return nil }
    guard let q = values["quote"]?.stringValue, (1...maxQuote).contains(q.unicodeScalars.count) else {
        return "/values/quote"
    }
    for name in ["prefix", "suffix"] {
        guard let v = values[name] else { continue }
        guard let s = v.stringValue, s.unicodeScalars.count <= maxQuoteContext else { return "/values/" + name }
    }
    return nil
}

/// The values of a quote submit for a text selection (spec 6.4): the
/// selected text without white space at either end, and up to 32 code
/// points of displayed text before and after it. Nil when the trimmed
/// quote is empty or longer than 1000 code points. `before` and `after`
/// are the displayed text of the block around the selection.
public func quoteValues(_ selected: String, before: String, after: String) -> [String: JSONValue]? {
    let scalars = Array(selected.unicodeScalars)
    let ws = { (u: Unicode.Scalar) in u.properties.isWhitespace }
    guard let first = scalars.firstIndex(where: { !ws($0) }), let last = scalars.lastIndex(where: { !ws($0) }) else {
        return nil
    }
    let quote = scalars[first...last]
    guard quote.count <= maxQuote else { return nil }
    let pre = Array(before.unicodeScalars) + scalars[..<first]
    let post = Array(scalars[(last + 1)...]) + Array(after.unicodeScalars)
    func str<S: Sequence<Unicode.Scalar>>(_ s: S) -> String {
        var v = String.UnicodeScalarView()
        v.append(contentsOf: s)
        return String(v)
    }
    return [
        "quote": .string(str(quote)),
        "prefix": .string(str(pre.suffix(maxQuoteContext))),
        "suffix": .string(str(post.prefix(maxQuoteContext))),
    ]
}
