/// The types a client renders (spec 18).
public enum Caps {
    /// The longest caps value a server accepts, in bytes.
    public static let maxBytes = 4096
    /// The most names a caps value may hold.
    public static let maxNames = 256

    /// The caps value for names: canonical, sorted, without duplicates.
    public static func format(_ names: [String]) -> String {
        sorted(names).joined(separator: ",")
    }

    /// The canonical names of a caps value. Nil for a value a server refuses.
    public static func parse(_ s: String) -> [String]? {
        if s.isEmpty { return [] }
        if s.utf8.count > maxBytes { return nil }
        let parts = s.split(separator: ",", omittingEmptySubsequences: false).map(String.init)
        if parts.count > maxNames || parts.contains(where: { TypeName($0) == nil }) { return nil }
        return sorted(parts)
    }

    private static func sorted(_ names: [String]) -> [String] {
        Set(names.map { ID(TypeName.canonical($0)) }).map(\.string).sorted(by: byCodePoint)
    }
}

/// The caps name of a client that shows side pages (spec 10.2).
public let sideCap = "side@1"

/// The caps name of a client that offers bulk actions (spec 6.8).
public let manyCap = "many@1"

/// The caps name of a client that uploads files for `file` inputs (spec 11.1).
public let uploadCap = "upload@1"

/// The most subjects of one bulk submit (spec 6.8).
public let maxSubjects = 500
