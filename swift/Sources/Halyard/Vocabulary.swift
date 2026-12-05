import Foundation

/// A set of types, as `halyard gen -swift` writes them.
public protocol Vocabulary {
    static var manifest: Manifest { get }
}

/// The typed props of one type version.
public protocol PropsType: Sendable {
    static var kind: Kind { get }
    static var typeName: String { get }
    static var vocabulary: Manifest { get }
    /// Takes decoded values, as `decodeProps` returns them.
    init(_ values: Props)
}

public protocol BlockProps: PropsType {}
public protocol MarkupProps: PropsType {}
public protocol LinkProps: PropsType {}
public protocol LensProps: PropsType {}
public protocol DecorationProps: PropsType {}
public protocol ActionProps: PropsType {}
public protocol RegionProps: PropsType {}

extension BlockProps { public static var kind: Kind { .block } }
extension MarkupProps { public static var kind: Kind { .markup } }
extension LinkProps { public static var kind: Kind { .link } }
extension LensProps { public static var kind: Kind { .lens } }
extension DecorationProps { public static var kind: Kind { .decoration } }
extension ActionProps { public static var kind: Kind { .action } }
extension RegionProps { public static var kind: Kind { .region } }

extension PropsType {
    /// The typed props, or nil when a core member is missing or bad.
    public static func decode(_ props: Props?) -> Self? {
        guard let r = decodeProps(vocabulary, kind, typeName, props.map(JSONValue.object)), r.ok else { return nil }
        return Self(r.value)
    }
}

extension Manifest {
    /// A manifest that is part of the program. Traps on bad JSON, so never use it on data.
    public init(embedded json: String) {
        do {
            self = try JSONDecoder().decode(Manifest.self, from: Data(json.utf8))
        } catch {
            preconditionFailure("halyard: bad embedded manifest: \(error)")
        }
    }
}

/// Reads decoded values in generated code.
extension Optional where Wrapped == JSONValue {
    public var string: String { self?.stringValue ?? "" }
    public var bool: Bool { self?.boolValue ?? false }
    public var double: Double { self?.numberValue ?? 0 }
    public var int: Int { Int(exactly: double) ?? 0 }
    public var list: [JSONValue] { self?.arrayValue ?? [] }
    public var object: Props { self?.objectValue ?? [:] }
}
