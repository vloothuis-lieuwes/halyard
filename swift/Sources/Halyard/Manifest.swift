/// The kinds of type a manifest declares, in catalog order.
public enum Kind: String, Codable, Sendable, CaseIterable {
    case block, markup, link, lens, decoration, action, region
}

/// One member of a type or struct (spec/manifest.md 2.4).
public struct Member: Codable, Equatable, Sendable {
    public var type: String
    public var role: String?
    public var `default`: JSONValue?
    public var values: [String]?
    public var doc: String?
}

/// A named record type (spec/manifest.md 2.3).
public struct StructDef: Codable, Equatable, Sendable {
    public var doc: String?
    public var members: [String: Member]?
    public var reserved: [String]?
}

/// A block type, markup kind, link kind, lens, decoration, action kind or region type (spec/manifest.md 2.2).
public struct TypeDef: Codable, Equatable, Sendable {
    public var doc: String?
    public var props: [String: Member]?
    public var reserved: [String]?
    public var blocks: [String]?
    public var markup: [String]?
    public var links: [String]?
    /// Decorations only: `block`, `markup` and type names. Absent: every block and markup.
    public var appliesTo: [String]?
}

/// A vocabulary manifest (spec/manifest.md 2).
public struct Manifest: Codable, Equatable, Sendable {
    public var halyardManifest: Int
    public var vocabulary: String
    /// The other vocabularies this one refers to (spec/manifest.md 2.7).
    public var requires: [String]?
    public var doc: String?
    public var structs: [String: StructDef]?
    public var blocks: [String: TypeDef]?
    public var markup: [String: TypeDef]?
    public var links: [String: TypeDef]?
    public var lenses: [String: TypeDef]?
    public var decorations: [String: TypeDef]?
    public var actions: [String: TypeDef]?
    public var regions: [String: TypeDef]?

    public func types(_ kind: Kind) -> [String: TypeDef] {
        switch kind {
        case .block: blocks ?? [:]
        case .markup: markup ?? [:]
        case .link: links ?? [:]
        case .lens: lenses ?? [:]
        case .decoration: decorations ?? [:]
        case .action: actions ?? [:]
        case .region: regions ?? [:]
        }
    }

    /// The full type name of a key: `vocabulary.key`.
    public func fullName(_ key: String) -> String { "\(vocabulary).\(key)" }

    /// The key of a full type name of this manifest, or nil.
    public func key(_ name: String) -> String? {
        guard let t = TypeName(name), t.vocabulary == vocabulary else { return nil }
        return "\(t.name)@\(t.major)"
    }

    /// Every full type name in catalog order: kinds in order, names sorted.
    public var typeRefs: [TypeRef] {
        Kind.allCases.flatMap { kind in
            types(kind).keys.sorted(by: byCodePoint).map { TypeRef(kind: kind, name: fullName($0)) }
        }
    }
}

/// One type of a catalog (spec 18.1).
public struct TypeRef: Codable, Equatable, Sendable {
    public var kind: Kind
    public var name: String
}

/// One finding of tolerant decoding (spec/manifest.md 4.1).
public struct DecodeProblem: Codable, Equatable, Sendable {
    public var path: String
    /// `missing`, `type` or `value`.
    public var code: String
}

/// The outcome of decoding props. `ok` is false when a core member is missing or bad.
public struct DecodeResult: Codable, Equatable, Sendable {
    public var value: Props
    public var problems: [DecodeProblem]
    public var ok: Bool
}

/// The member types of a block type's props, with struct names qualified by
/// vocabulary. Nil when the type is unknown.
public typealias PropTypes = @Sendable (String) -> [String: String]?

/// The manifest type of a field list (spec 6.7).
public let fieldList = "list<halyard.field>"

private let scalars: Set<String> = ["string", "integer", "number", "boolean", "enum"]

private func splitType(_ t: String) -> (list: Bool, base: String) {
    if t.hasPrefix("list<"), t.hasSuffix(">") { return (true, String(t.dropFirst(5).dropLast())) }
    return (false, t)
}

private struct PropsDecoder {
    /// Manifests by vocabulary, for qualified struct names.
    var others: [String: Manifest] = [:]
    var problems: [DecodeProblem] = []
    var depth = 0

    mutating func members(_ m: Manifest, _ ms: [String: Member], _ object: Props, _ path: String) -> (Props, Bool) {
        var out: Props = [:]
        var valid = true
        for name in ms.keys.sorted(by: byCodePoint) {
            guard let member = ms[name] else { continue }
            let pointer = name.replacingOccurrences(of: "~", with: "~0").replacingOccurrences(of: "/", with: "~1")
            let at = "\(path)/\(pointer)"
            var good: JSONValue?
            if let v = object[name] {
                good = value(m, member, v, at)
            } else if member.role == "core" {
                problems.append(.init(path: at, code: "missing"))
            }
            if let good {
                out[name] = good
            } else if member.role == "core" {
                valid = false
            } else if let fallback = member.default, scalars.contains(splitType(member.type).base) || splitType(member.type).list {
                // A struct member must have no default (2.4); following one could recurse without end.
                var quiet = PropsDecoder(others: others, depth: depth)
                out[name] = quiet.value(m, member, fallback, "")
            }
        }
        return (out, valid)
    }

    /// The decoded value, or nil when it is bad.
    mutating func value(_ m: Manifest, _ member: Member, _ v: JSONValue, _ path: String) -> JSONValue? {
        let t = splitType(member.type)
        if !t.list { return single(m, t.base, member.values, v, path) }
        guard let items = v.arrayValue else { return bad(path, "type") }
        return .array(items.enumerated().compactMap { i, item in
            single(m, t.base, member.values, item, "\(path)/\(i)")
        })
    }

    mutating func single(_ m: Manifest, _ base: String, _ values: [String]?, _ v: JSONValue, _ path: String)
        -> JSONValue?
    {
        switch (base, v) {
        case ("string", .string), ("boolean", .bool): return v
        case ("number", .number(let n)) where n.isFinite: return v
        case ("integer", .number(let n)) where n == n.rounded() && abs(n) <= 0x1p53: return v
        case ("string", _), ("boolean", _), ("number", _), ("integer", _): return bad(path, "type")
        case ("enum", .string(let s)):
            return values?.contains(where: { ID($0) == ID(s) }) == true ? v : bad(path, "value")
        case ("enum", _): return bad(path, "type")
        default: break
        }
        var owner: Manifest? = m
        var name = base
        if let dot = base.firstIndex(of: ".") {
            let vocab = String(base[..<dot])
            name = String(base[base.index(after: dot)...])
            owner = vocab == m.vocabulary ? m : vocab == Baseline.manifest.vocabulary ? Baseline.manifest : others[vocab]
        }
        // A manifest from a server may nest a struct in itself.
        guard let owner, let def = owner.structs?[name], let object = v.objectValue, depth < Limits.depth else {
            return bad(path, "type")
        }
        depth += 1
        defer { depth -= 1 }
        let (out, valid) = members(owner, def.members ?? [:], object, path)
        return valid ? .object(out) : nil
    }

    mutating func bad(_ path: String, _ code: String) -> JSONValue? {
        problems.append(.init(path: path, code: code))
        return nil
    }
}

/// Decodes props against the type of kind named name in manifest m
/// (spec/manifest.md 4). name is a full type name or a key of m. others
/// resolve structs of other vocabularies. Nil when m has no such type.
public func decodeProps(_ m: Manifest, _ kind: Kind, _ name: String, _ props: JSONValue?, others: [Manifest] = [])
    -> DecodeResult?
{
    guard let t = m.types(kind)[m.key(name) ?? name] else { return nil }
    var decoder = PropsDecoder()
    for o in others { decoder.others[o.vocabulary] = o }
    let (value, ok) = decoder.members(m, t.props ?? [:], props?.objectValue ?? [:], "")
    return DecodeResult(value: value, problems: decoder.problems, ok: ok)
}

/// Decodes v against the struct of m named name, as a member of that struct
/// type would decode (spec/manifest.md 4). Problem paths are relative to v.
/// `ok` is false when v is not an object or a core member is missing or bad.
/// Nil when m has no such struct.
public func decodeStruct(_ m: Manifest, _ name: String, _ v: JSONValue?, others: [Manifest] = []) -> DecodeResult? {
    guard let def = m.structs?[name] else { return nil }
    var decoder = PropsDecoder()
    for o in others { decoder.others[o.vocabulary] = o }
    guard let object = v?.objectValue else {
        return DecodeResult(value: [:], problems: [DecodeProblem(path: "", code: "type")], ok: false)
    }
    let (value, ok) = decoder.members(m, def.members ?? [:], object, "")
    return DecodeResult(value: value, problems: decoder.problems, ok: ok)
}

/// A vocabulary or type name given twice.
public struct CatalogError: Error, Equatable, Sendable {
    public let duplicate: String
}

/// The manifests a client uses, the baseline first (spec/manifest.md 3). It
/// trusts that they are valid: `halyard gen` and the server check them.
public struct Catalog: Sendable {
    public let manifests: [Manifest]
    private let owner: [String: (kind: Kind, manifest: Manifest, type: TypeDef)]

    /// The catalog of the baseline and extra manifests.
    public init(_ extra: [Manifest] = []) throws {
        let all = [Baseline.manifest]
            + extra.filter { $0.vocabulary != Baseline.manifest.vocabulary }.sorted { byCodePoint($0.vocabulary, $1.vocabulary) }
        var vocabularies: Set<String> = []
        var owner: [String: (kind: Kind, manifest: Manifest, type: TypeDef)] = [:]
        for m in all {
            if !vocabularies.insert(m.vocabulary).inserted { throw CatalogError(duplicate: m.vocabulary) }
            for ref in m.typeRefs {
                guard let key = m.key(ref.name), let t = m.types(ref.kind)[key] else { continue }
                if owner.updateValue((ref.kind, m, t), forKey: ref.name) != nil {
                    throw CatalogError(duplicate: ref.name)
                }
            }
        }
        manifests = all
        self.owner = owner
    }

    private init(baselineOnly m: Manifest) {
        manifests = [m]
        var owner: [String: (kind: Kind, manifest: Manifest, type: TypeDef)] = [:]
        for ref in m.typeRefs { owner[ref.name] = m.key(ref.name).flatMap { m.types(ref.kind)[$0] }.map { (ref.kind, m, $0) } }
        self.owner = owner
    }

    /// The catalog of the baseline only.
    public static let baseline = Catalog(baselineOnly: Baseline.manifest)

    /// Every type, in catalog order (spec 18.1).
    public var types: [TypeRef] { manifests.flatMap(\.typeRefs) }

    public func kind(_ name: String) -> Kind? { owner[name]?.kind }

    public func decode(_ kind: Kind, _ name: String, _ props: JSONValue?) -> DecodeResult? {
        guard let o = owner[name], o.kind == kind else { return nil }
        return decodeProps(o.manifest, kind, name, props, others: manifests)
    }

    /// Reports whether a decoration applies to an item of kind and type (spec 20).
    public func decorationApplies(_ name: String, _ kind: Kind, _ type: String) -> Bool {
        guard let o = owner[name], o.kind == .decoration, kind == .block || kind == .markup else {
            return false
        }
        guard let targets = o.type.appliesTo else { return true }
        return targets.contains { $0 == kind.rawValue || TypeName.same($0, type) }
    }

    /// Reports whether a decoration applies to a page (spec 20.4): only when
    /// its `appliesTo` names `page`.
    public func decorationAppliesToPage(_ name: String) -> Bool {
        guard let o = owner[name], o.kind == .decoration else { return false }
        return o.type.appliesTo?.contains("page") ?? false
    }

    public var propTypes: PropTypes {
        { blockType in
            guard let o = owner[blockType], o.kind == .block else { return nil }
            return (o.type.props ?? [:]).mapValues { member in
                let t = splitType(member.type)
                if scalars.contains(t.base) { return member.type }
                let q = t.base.contains(".") ? t.base : "\(o.manifest.vocabulary).\(t.base)"
                return t.list ? "list<\(q)>" : q
            }
        }
    }

    /// The names to send as caps: every type that is not in the baseline,
    /// of vocabularies whose `requires` the catalog has (spec 18.3).
    public var caps: [String] {
        let have = Set(manifests.map(\.vocabulary))
        return manifests.filter { m in
            m.vocabulary != Baseline.manifest.vocabulary && (m.requires ?? []).allSatisfy(have.contains)
        }.flatMap(\.typeRefs).map(\.name)
    }
}
