import Foundation


/// The most results a client shows from a search page (spec 10.5).
public let maxSearchResults = 20

/// One item a search page offers (spec 10.5).
public struct SearchResult: Codable, Equatable, Sendable {
    public var path: String
    public var label: String
    public var detail: String?

    public init(path: String, label: String, detail: String? = nil) {
        self.path = path
        self.label = label
        self.detail = detail
    }
}

/// The path a client fetches to search items for the typed text (spec
/// 10.5): the shell's `search` with the text, trimmed of ASCII white
/// space, as query `q`. Nil
/// when the shell has no usable search path, the trimmed text is empty, or
/// the path is longer than 2048 bytes.
public func searchPath(_ shell: Shell?, query text: String) -> String? {
    let t = text.trimmingCharacters(in: CharacterSet(charactersIn: "\t\n\u{0C}\r "))
    guard !t.isEmpty else { return nil }
    return relationPath(shell?.search, query: t)
}

extension Resolver {
    /// The results of a search page, in block order, at most
    /// `maxSearchResults` (spec 10.5). A block gives the filled `to` of its
    /// first block action of kind `open` whose filled `to` is a path a
    /// client may follow; a block without one gives no result.
    public func searchResults() -> [SearchResult] {
        var out: [SearchResult] = []
        // A block without a label gives no result: ids are never shown (spec 3).
        for b in page.blocks where out.count < maxSearchResults {
            guard let label = b.name else { continue }
            for a in blockActions(b.id) where a.kind == "open" && a.scope.level == "block" {
                guard let to = fill(a, subject: b.id), validPath(to) else { continue }
                var detail: String?
                if b.type == "halyard.entry@1", let t = b.props?["text"]?.stringValue, !t.isEmpty { detail = t }
                out.append(SearchResult(path: to, label: label, detail: detail))
                break
            }
        }
        return out
    }
}
