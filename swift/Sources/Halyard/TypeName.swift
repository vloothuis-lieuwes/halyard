/// A parsed type name (spec 2.1).
public struct TypeName: Equatable, Sendable {
    public let name: String
    public let major: Int

    /// Parses a type name. `name` alone means `name@1`. Nil for an invalid name.
    public init?(_ s: String) {
        let parts = s.utf8.split(separator: UInt8(ascii: "@"), omittingEmptySubsequences: false)
        let lower = UInt8(ascii: "a")...UInt8(ascii: "z")
        let digit = UInt8(ascii: "0")...UInt8(ascii: "9")
        guard parts.count <= 2, let first = parts[0].first, lower.contains(first),
            parts[0].allSatisfy({ lower.contains($0) || digit.contains($0) || $0 == UInt8(ascii: "-") })
        else { return nil }
        var major = 1
        if parts.count == 2 {
            let d = parts[1]
            guard (1...9).contains(d.count), d.allSatisfy(digit.contains), d.first != UInt8(ascii: "0"),
                let n = Int(String(decoding: d, as: UTF8.self))
            else { return nil }
            major = n
        }
        name = String(decoding: parts[0], as: UTF8.self)
        self.major = major
    }

    /// The form `name@major`, or s unchanged when it is not a valid type name.
    public static func canonical(_ s: String) -> String {
        TypeName(s).map { "\($0.name)@\($0.major)" } ?? s
    }

    /// Reports whether a and b name the same type.
    public static func same(_ a: String, _ b: String) -> Bool {
        canonical(a).utf8.elementsEqual(canonical(b).utf8)
    }
}
