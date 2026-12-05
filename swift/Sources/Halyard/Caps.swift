import CryptoKit
import Foundation

/// The types a client renders (spec 18.2).
public enum Caps {
    /// The longest caps list a server accepts, in bytes.
    public static let maxBytes = 4096
    /// The most names a caps list may hold.
    public static let maxNames = 256
    /// The longest caps token, in characters.
    public static let maxToken = 64
    /// The core caps this library knows (spec 18.2.1).
    public static let core: Set<String> = [editCap, navCap, manyCap, uploadCap]

    /// A caps value: a list of names or a token.
    public enum Value: Equatable, Sendable {
        case list([String])
        case token(String)
    }

    /// The caps list for names: sorted by code point, without duplicates.
    public static func format(_ names: [String]) -> String {
        sorted(names).joined(separator: ",")
    }

    /// The caps hash of names (spec 18.2.2): `h:` and base64url of the
    /// first 16 bytes of the SHA-256 of the formatted list.
    public static func hash(_ names: [String]) -> String {
        let digest = SHA256.hash(data: Data(format(names).utf8))
        let b64 = Data(digest.prefix(16)).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
        return "h:" + b64
    }

    /// The names of a caps list as a server keeps them: sorted, without
    /// duplicates and unknown core caps. Nil for a list a server refuses.
    public static func parse(_ s: String) -> [String]? {
        if s.isEmpty { return [] }
        if s.utf8.count > maxBytes { return nil }
        let parts = s.split(separator: ",", omittingEmptySubsequences: false).map(String.init)
        if parts.count > maxNames { return nil }
        var keep: [String] = []
        for p in parts {
            if TypeName(p) != nil {
                keep.append(p)
            } else if ShortName(p) != nil {
                if core.contains(p) { keep.append(p) }
            } else {
                return nil
            }
        }
        return sorted(keep)
    }

    /// Reads a caps value (spec 18.2): with `@` a list, else a token. Nil when refused.
    public static func value(_ s: String) -> Value? {
        if s.isEmpty || s.contains("@") { return parse(s).map(Value.list) }
        return isToken(s) ? .token(s) : nil
    }

    /// Reports whether s is a token: 1 to 64 characters of `A-Za-z0-9-_:`.
    public static func isToken(_ s: String) -> Bool {
        (1...maxToken).contains(s.utf8.count) && s.utf8.allSatisfy { c in
            (c >= 0x41 && c <= 0x5A) || (c >= 0x61 && c <= 0x7A) || (c >= 0x30 && c <= 0x39)
                || c == UInt8(ascii: "-") || c == UInt8(ascii: "_") || c == UInt8(ascii: ":")
        }
    }

    private static func sorted(_ names: [String]) -> [String] {
        Set(names.map { ID($0) }).map(\.string).sorted(by: byCodePoint)
    }
}

/// The caps name of a client that offers bulk actions (spec 6.8).
public let manyCap = "many@1"

/// The caps name of a client that uploads files for `file` inputs (spec 11.1).
public let uploadCap = "upload@1"

/// The most subjects of one bulk submit (spec 6.8).
public let maxSubjects = 500
