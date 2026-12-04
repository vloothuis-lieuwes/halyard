/// An id or field name. It compares byte for byte, as in the other runtimes.
/// Swift's `String` treats two Unicode spellings of one letter as equal.
public struct ID: Hashable, Sendable, Codable, CodingKeyRepresentable, ExpressibleByStringInterpolation,
    CustomStringConvertible
{
    public let string: String

    public init(_ string: String) { self.string = string }
    public init(stringLiteral value: String) { string = value }

    public var description: String { string }
    public var isEmpty: Bool { string.isEmpty }

    public static func == (a: ID, b: ID) -> Bool { a.string.utf8.elementsEqual(b.string.utf8) }

    public func hash(into hasher: inout Hasher) {
        for byte in string.utf8 { hasher.combine(byte) }
    }

    public init(from decoder: Decoder) throws {
        string = try decoder.singleValueContainer().decode(String.self)
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        try c.encode(string)
    }

    public var codingKey: CodingKey { Key(stringValue: string) }
    public init?<T: CodingKey>(codingKey: T) { string = codingKey.stringValue }

    private struct Key: CodingKey {
        let stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }
}

/// Orders strings by code point, which is the order of their UTF-8 bytes.
func byCodePoint(_ a: String, _ b: String) -> Bool {
    a.utf8.lexicographicallyPrecedes(b.utf8)
}
