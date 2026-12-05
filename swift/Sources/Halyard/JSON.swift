import Foundation

/// Any JSON value.
public enum JSONValue: Sendable, Equatable, Codable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let v = try? c.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? c.decode(Double.self) {
            self = .number(v)
        } else if let v = try? c.decode(String.self) {
            self = .string(v)
        } else if let v = try? c.decode([JSONValue].self) {
            self = .array(v)
        } else {
            self = .object(try c.decode([String: JSONValue].self))
        }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let v): try c.encode(v)
        case .number(let v): try c.encode(v)
        case .string(let v): try c.encode(v)
        case .array(let v): try c.encode(v)
        case .object(let v): try c.encode(v)
        }
    }

    public static func == (a: JSONValue, b: JSONValue) -> Bool {
        switch (a, b) {
        case (.null, .null): true
        case (.bool(let x), .bool(let y)): x == y
        case (.number(let x), .number(let y)): x == y
        case (.string(let x), .string(let y)): x.utf8.elementsEqual(y.utf8)
        case (.array(let x), .array(let y)): x == y
        case (.object(let x), .object(let y)): x == y
        default: false
        }
    }

    public var stringValue: String? { if case .string(let v) = self { v } else { nil } }
    public var boolValue: Bool? { if case .bool(let v) = self { v } else { nil } }
    public var numberValue: Double? { if case .number(let v) = self { v } else { nil } }
    public var arrayValue: [JSONValue]? { if case .array(let v) = self { v } else { nil } }
    public var objectValue: [String: JSONValue]? { if case .object(let v) = self { v } else { nil } }

    /// The value without empty lists and objects inside objects: absent equals empty.
    var canonical: JSONValue {
        switch self {
        case .array(let a): .array(a.map(\.canonical))
        case .object(let o):
            .object(o.filter { $0.value != .array([]) && $0.value != .object([:]) }.mapValues(\.canonical))
        default: self
        }
    }

    /// The compact JSON text, with sorted keys.
    var text: String {
        if case .number(let n) = self, n == n.rounded(), abs(n) <= 0x1p53 { return String(Int64(n)) }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return (try? encoder.encode(self)).map { String(decoding: $0, as: UTF8.self) } ?? "null"
    }

    /// The JSON form of an encodable value.
    static func of(_ value: some Encodable) -> JSONValue {
        (try? JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(value))) ?? .null
    }
}

/// Limits on data from a server (DESIGN.md, threat model).
public enum Limits {
    /// The largest response body or stream event, in bytes.
    public static let bytes = 8 << 20
    /// The deepest nesting of JSON, and of markup.
    public static let depth = 64
}

/// Why data from a server was refused.
public enum DataError: Error, Equatable {
    case tooLarge
    case tooDeep
    case badFrame
    /// The server answered a caps token that breaks the token rules (spec 18.2.2).
    case badCapsToken
}

/// Decodes JSON from a server, refusing data over the limits.
public func decodeJSON<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
    guard data.count <= Limits.bytes else { throw DataError.tooLarge }
    var depth = 0
    var inString = false
    var escaped = false
    for byte in data {
        if inString {
            if escaped {
                escaped = false
            } else if byte == UInt8(ascii: "\\") {
                escaped = true
            } else if byte == UInt8(ascii: "\"") {
                inString = false
            }
            continue
        }
        switch byte {
        case UInt8(ascii: "\""): inString = true
        case UInt8(ascii: "{"), UInt8(ascii: "["):
            depth += 1
            if depth > Limits.depth { throw DataError.tooDeep }
        case UInt8(ascii: "}"), UInt8(ascii: "]"): depth -= 1
        default: break
        }
    }
    return try JSONDecoder().decode(type, from: data)
}
