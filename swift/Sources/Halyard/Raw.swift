import Foundation

/// The typed value of a field (spec 17). `currency` is empty unless `kind` is `money`.
public struct RawValue: Equatable, Sendable {
    public var kind: String
    public var raw: String
    public var currency: String
}

/// What `parseRaw` reads from a field's `kind`, `raw` and `currency`.
public enum RawResult: Equatable, Sendable {
    /// No raw value: an empty or unknown kind, or an empty raw.
    case none
    /// `raw` or `currency` is not well formed. Show `value` and report it (spec 19).
    case malformed
    case value(RawValue)
}

/// The most characters a raw value may have (spec 17).
public let maxRaw = 64

/// Reads the typed value of a field (spec 17).
public func parseRaw(kind: String, raw: String, currency: String = "") -> RawResult {
    if raw.isEmpty { return .none }
    let b = Array(raw.utf8)
    let good: Bool
    switch kind {
    case "date": good = b.count == 10 && isDate(b)
    case "instant": good = isInstant(b)
    case "number": good = isNumber(b[...])
    case "money": good = isNumber(b[...]) && isCurrency(currency)
    default: return .none
    }
    guard good, b.count <= maxRaw else { return .malformed }
    return .value(RawValue(kind: kind, raw: raw, currency: kind == "money" ? currency : ""))
}

private func digits(_ b: [UInt8], _ i: Int, _ n: Int) -> Int? {
    guard i + n <= b.count else { return nil }
    var v = 0
    for c in b[i..<i + n] {
        guard c >= 48, c <= 57 else { return nil }
        v = v * 10 + Int(c - 48)
    }
    return v
}

private func isDate(_ b: [UInt8]) -> Bool {
    guard let y = digits(b, 0, 4), let m = digits(b, 5, 2), let d = digits(b, 8, 2),
        b[4] == 45, b[7] == 45, (1...12).contains(m), d >= 1
    else { return false }
    let leap = y % 4 == 0 && (y % 100 != 0 || y % 400 == 0)
    let days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1]
    return d <= days
}

private func isInstant(_ b: [UInt8]) -> Bool {
    guard b.count >= 20, isDate(b), b[10] == 84, b[13] == 58, b[16] == 58,
        let h = digits(b, 11, 2), let mi = digits(b, 14, 2), let s = digits(b, 17, 2),
        h <= 23, mi <= 59, s <= 59
    else { return false }
    var i = 19
    if b[i] == 46 {
        var j = i + 1
        while j < b.count, b[j] >= 48, b[j] <= 57 { j += 1 }
        guard (1...9).contains(j - i - 1) else { return false }
        i = j
    }
    let rest = Array(b[i...])
    if rest == [90] { return true }
    guard rest.count == 6, rest[0] == 43 || rest[0] == 45, rest[3] == 58,
        let oh = digits(rest, 1, 2), let om = digits(rest, 4, 2), oh <= 23, om <= 59
    else { return false }
    return !(rest[0] == 45 && oh == 0 && om == 0)
}

private func isNumber(_ s: ArraySlice<UInt8>) -> Bool {
    var b = s
    let neg = b.first == 45
    if neg { b = b.dropFirst() }
    let intPart = b.prefix { $0 >= 48 && $0 <= 57 }
    guard !intPart.isEmpty, intPart.count == 1 || intPart.first != 48 else { return false }
    var nonzero = intPart != [48]
    b = b.dropFirst(intPart.count)
    if !b.isEmpty {
        guard b.first == 46 else { return false }
        let frac = b.dropFirst()
        guard !frac.isEmpty, frac.allSatisfy({ $0 >= 48 && $0 <= 57 }) else { return false }
        if frac.contains(where: { $0 != 48 }) { nonzero = true }
    }
    return !neg || nonzero
}

private func isCurrency(_ s: String) -> Bool {
    let b = Array(s.utf8)
    return b.count == 3 && b.allSatisfy { $0 >= 65 && $0 <= 90 }
}
