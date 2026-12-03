import Foundation
import Testing

@testable import Halyard

/// n root blocks and an edit of k moves, each moving block i after block i-1.
private func boundPage(_ n: Int, _ k: Int) -> (Page, Frame) {
    var page = Page(path: "/b", title: "B", position: "p1")
    page.blocks = (0..<n).map { Block(id: ID("b\($0)"), type: "entry@1") }
    let ops: [JSONValue] = (0..<k).map { i in
        let j = i % n
        var op: [String: JSONValue] = ["op": .string("move"), "id": .string("b\(j)")]
        if j > 0 { op["after"] = .string("b\(j - 1)") }
        return .object(op)
    }
    return (page, Frame(position: "p2", base: "p1", edit: .object(["ops": .array(ops)])))
}

@Test func anEditOverTheCapReloads() {
    let (p, f) = boundPage(10, 0)
    let (_, over) = boundPage(10, maxOps(p) + 1)
    #expect(applyFrame(p, f) != .reload)
    #expect(applyFrame(p, over) == .reload)
}

@Test func anEditAtTheCapAppliesInBoundedTime() {
    let n = 5000
    let (p, f) = boundPage(n, n + 64)
    let start = ContinuousClock.now
    #expect(applyFrame(p, f) != .reload)
    #expect(ContinuousClock.now - start < .seconds(10))
}

/// Markup nested by inserts deeper than the limit reloads, and never
/// overflows the stack.
@Test func deeplyNestedInsertsReload() {
    var page = Page(path: "/b", title: "B", position: "p1")
    page.blocks = [Block(id: "b", type: "entry@1")]
    func nest(_ levels: Int) -> Frame {
        let ops: [JSONValue] = (0..<levels).map { i in
            var op: [String: JSONValue] = [
                "op": .string("insert"), "markup": .object(["id": .string("m\(i)"), "kind": .string("section")]),
            ]
            if i > 0 { op["into"] = .string("m\(i - 1)") }
            return .object(op)
        }
        return Frame(position: "p2", base: "p1", edit: .object(["ops": .array(ops)]))
    }
    guard case .page(let ok) = applyFrame(page, nest(Limits.depth)) else {
        Issue.record("an edit at the depth limit reloads")
        return
    }
    #expect(validate(ok) == nil)
    #expect(applyFrame(page, nest(Limits.depth + 1)) == .reload)
    #expect(applyFrame(page, nest(1000)) == .reload)
}
