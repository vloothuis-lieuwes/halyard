import CryptoKit
import Foundation
import Testing

@testable import Halyard

// The scale vectors (spec/vectors/README.md, "Scale"). Mirrors go/vectors/scale_test.go.

private struct ScaleGen {
    let kind: String
    let n, s, k, d, frames, chunk, pairs: Int

    init(_ v: JSONValue?) {
        let o = v?.objectValue ?? [:]
        func int(_ key: String) -> Int { Int(o[key]?.numberValue ?? 0) }
        kind = o["kind"]?.stringValue ?? ""
        n = int("n"); s = int("s"); k = int("k"); d = int("d")
        frames = int("frames"); chunk = int("chunk"); pairs = int("pairs")
    }
}

/// A built input: a page, stream chunks or a path.
private struct ScaleInput {
    var page: Page?
    var chunks: [[UInt8]] = []
    var path = ""
}

private func blocksJSON(_ count: Int) -> String {
    (0..<count).map { #"{"id":"b\#($0)","type":"halyard.entry@1","label":"Item \#($0)"}"# }.joined(separator: ",")
}

private func pageJSON(blocks: Int, markup: [String], actions: [String] = []) -> String {
    #"{"halyard":"2.1","path":"/scale","title":"Scale","position":"1","blocks":[\#(blocksJSON(blocks))],"markup":[\#(markup.joined(separator: ","))],"actions":[\#(actions.joined(separator: ","))]}"#
}

private func flatJSON(_ n: Int) -> String {
    pageJSON(blocks: n, markup: [#"{"id":"s","kind":"halyard.section@1","label":"All","start":"b0","end":"b\#(n - 1)"}"#])
}

private func cut(_ text: String, _ size: Int) -> [[UInt8]] {
    let bytes = Array(text.utf8)
    return stride(from: 0, to: bytes.count, by: size).map { Array(bytes[$0..<min($0 + size, bytes.count)]) }
}

private func build(_ g: ScaleGen) throws -> ScaleInput {
    func page(_ json: String) throws -> ScaleInput {
        ScaleInput(page: try JSONDecoder().decode(Page.self, from: Data(json.utf8)))
    }
    switch g.kind {
    case "flat": return try page(flatJSON(g.n))
    case "sections":
        return try page(pageJSON(blocks: g.s * g.k, markup: (0..<g.s).map { j in
            #"{"id":"s\#(j)","kind":"halyard.section@1","label":"Section \#(j)","start":"b\#(j * g.k)","end":"b\#(j * g.k + g.k - 1)"}"#
        }))
    case "deep":
        return try page(pageJSON(blocks: 1, markup: (0..<g.d).map { j in
            let parent = j > 0 ? #","parent":"m\#(j - 1)""# : ""
            return #"{"id":"m\#(j)","kind":"halyard.section@1","label":"Level \#(j)","start":"b0","end":"b0"\#(parent)}"#
        }))
    case "actions":
        return try page(pageJSON(blocks: 1, markup: [#"{"id":"s","kind":"halyard.section@1","label":"All","start":"b0","end":"b0"}"#],
            actions: (0..<g.n).map { #"{"id":"a\#($0)","label":"Action \#($0)","scope":{"level":"page"},"submit":true}"# }))
    case "stream":
        let text = (0..<g.frames).map { "event: frame\ndata: {\"position\": \"\($0)\", \"reload\": true}\n\n" }.joined()
        return ScaleInput(chunks: cut(text, g.chunk))
    case "bigframe":
        return ScaleInput(chunks: cut("event: frame\ndata: {\"position\":\"1\",\"page\":\(flatJSON(g.n))}\n\n", g.chunk))
    case "query":
        return ScaleInput(path: "/b?" + (0..<g.pairs).map { "a\($0)=v\($0)" }.joined(separator: "&"))
    default:
        Issue.record("unknown generator \(g.kind)")
        return ScaleInput()
    }
}

private func digest(_ s: String) -> JSONValue {
    let hex = SHA256.hash(data: Data(s.utf8)).map { String(format: "%02x", $0) }.joined()
    return .object(["sha256": .string(hex), "bytes": .number(Double(s.utf8.count))])
}

private struct ScaleError: Error, CustomStringConvertible { let description: String }

private func diffApplied(_ old: Page, _ new: Page, _ f: Frame) throws -> JSONValue {
    guard case .page(let got) = applyFrame(old, f) else { throw ScaleError(description: "the diff does not apply") }
    guard got == new || JSONValue.of(got).canonical == JSONValue.of(new).canonical else {
        throw ScaleError(description: "applying the diff does not give the new page")
    }
    if f.page != nil { return .object(["kind": .string("page")]) }
    if f.edit != nil { return .object(["kind": .string("edit")]) }
    return .object(["kind": .string("patch"), "blocks": .array((f.patch?.blocks ?? []).map { .string($0.id.string) })])
}

private func task(_ input: ScaleInput, _ name: String) throws -> JSONValue {
    switch name {
    case "validate": return validate(input.page!).map { .string($0.code.rawValue) } ?? .null
    case "outline": return digest(try outline(input.page!))
    case "diff_patch":
        let old = input.page!
        var new = old
        new.position = "2"
        new.blocks[new.blocks.count - 1].label = "Changed"
        return try diffApplied(old, new, diff(old, new))
    case "diff_edit":
        let old = input.page!
        var new = old
        new.position = "2"
        let last = new.blocks.count - 1
        let first = new.blocks[0].id, moved = new.blocks[last].id, before = new.blocks[last - 1].id
        new.blocks.insert(new.blocks.removeLast(), at: 0)
        new.markup = new.markup?.map { m in
            var m = m
            if m.start == first { m.start = moved }
            if m.end == moved { m.end = before }
            return m
        }
        return try diffApplied(old, new, diffEdit(old, new))
    case "apply_reverse":
        let p = input.page!
        let ops = (1..<p.blocks.count).map { JSONValue.object(["op": .string("move"), "id": .string("b\($0)"), "into": .string("s")]) }
        let f = Frame(position: "2", base: "1", edit: .object(["ops": .array(ops)]))
        guard case .page(let out) = applyFrame(p, f) else { throw ScaleError(description: "the edit does not apply") }
        return digest(try outline(out))
    case "sse":
        var parser = SSEParser()
        var count = 0
        var last = ""
        for c in input.chunks {
            for f in try parser.push(c) {
                count += 1
                last = f.position
            }
        }
        return .object(["count": .number(Double(count)), "last": .string(last)])
    case "parse_query":
        let pairs = parseQuery(input.path)
        guard let l = pairs.last else { return .object(["count": .number(0)]) }
        return .object(["count": .number(Double(pairs.count)), "last": .array([.string(l.name), .string(l.value)])])
    default:
        throw ScaleError(description: "unknown task \(name)")
    }
}

let scaleCases = vectors().filter { $0.text("op") == "scale" }

@Test(arguments: scaleCases)
func scale(_ c: VectorCase) throws {
    let tasks = c.input["run"]?.arrayValue?.compactMap(\.stringValue) ?? []
    let expect = c.input["expect"]?.objectValue ?? [:]
    let big = try build(ScaleGen(c.input["gen"])), small = try build(ScaleGen(c.input["small"]))
    for t in tasks {
        let got = try task(big, t)
        let want = expect[t] ?? .null
        #expect(got.canonical == want.canonical, "\(t): got \(got.text)\nwant \(want.text)")
    }
    guard let ratio = c.input["ratio"]?.numberValue else { return }
    func timeAll(_ input: ScaleInput) throws -> Duration {
        var best = Duration.seconds(1_000_000)
        for _ in 0..<3 {
            let d = try ContinuousClock().measure { for t in tasks { _ = try task(input, t) } }
            best = min(best, d)
        }
        return best
    }
    _ = try timeAll(small)  // warm-up
    let ts = try timeAll(small), tb = try timeAll(big)
    let r = tb / ts
    #expect(tb < .milliseconds(200) || r <= ratio,
        "8 times the input took \(r) times as long (\(tb) against \(ts)), over \(ratio): the work grows faster than linear")
}
