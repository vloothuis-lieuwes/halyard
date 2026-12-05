/// A parsed type name `vocab.name@major` (spec 2.1).
public struct TypeName: Equatable, Sendable {
    public let vocabulary: String
    /// The name part: the text between `.` and `@`.
    public let name: String
    public let major: Int

    /// Parses a type name. Nil for anything else, such as `card@1` or `ui.card`.
    public init?(_ s: String) {
        guard let dot = s.utf8.firstIndex(of: UInt8(ascii: ".")) else { return nil }
        let vocab = s.utf8[..<dot]
        guard isWord(vocab), let short = ShortName(String(decoding: s.utf8[s.utf8.index(after: dot)...], as: UTF8.self))
        else { return nil }
        vocabulary = String(decoding: vocab, as: UTF8.self)
        name = short.name
        major = short.major
    }

    /// Reports whether a and b name the same type: byte equality.
    public static func same(_ a: String, _ b: String) -> Bool {
        a.utf8.elementsEqual(b.utf8)
    }
}

/// A name part and a major, `name@major`: a manifest key or a core cap.
public struct ShortName: Equatable, Sendable {
    public let name: String
    public let major: Int

    public init?(_ s: String) {
        let parts = s.utf8.split(separator: UInt8(ascii: "@"), omittingEmptySubsequences: false)
        guard parts.count == 2, isWord(parts[0]) else { return nil }
        let d = parts[1]
        let digit = UInt8(ascii: "0")...UInt8(ascii: "9")
        guard (1...9).contains(d.count), d.allSatisfy(digit.contains), d.first != UInt8(ascii: "0"),
            let n = Int(String(decoding: d, as: UTF8.self))
        else { return nil }
        name = String(decoding: parts[0], as: UTF8.self)
        major = n
    }
}

/// Reports whether s matches `[a-z][a-z0-9-]*`.
func isWord<S: Collection>(_ s: S) -> Bool where S.Element == UInt8 {
    let lower = UInt8(ascii: "a")...UInt8(ascii: "z")
    let digit = UInt8(ascii: "0")...UInt8(ascii: "9")
    guard let first = s.first, lower.contains(first) else { return false }
    return s.allSatisfy { lower.contains($0) || digit.contains($0) || $0 == UInt8(ascii: "-") }
}

/// Reports whether an action kind is a core word (spec 6.1.1).
public func isCoreKind(_ k: String) -> Bool { isWord(k.utf8) }
