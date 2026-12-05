import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

@Test func matchKeysIgnoreDuplicatesEmptyAndLongKeys() {
    var p = Page(path: "/p", title: "P", position: "1")
    var a = Block(id: "a", type: "halyard.entry@1")
    a.match = .string("task:1")
    var b = Block(id: "b", type: "halyard.entry@1")
    b.match = .string("dup")
    var c = Block(id: "c", type: "halyard.entry@1")
    c.match = .string("dup")
    var d = Block(id: "d", type: "halyard.entry@1")
    d.match = .string(String(repeating: "x", count: 129))
    var e = Block(id: "e", type: "halyard.entry@1")
    e.match = .string("")
    var m = Markup(id: "m", kind: "halyard.section@1")
    m.match = .string("lane")
    p.blocks = [a, b, c, d, e]
    p.markup = [m]
    let keys = MatchKeys(p)
    #expect(keys.blocks == ["a": "task:1"])
    #expect(keys.markup == ["m": "lane"])
    #expect(keys.identity(TreeNode(block: a)) == RowID(kind: 0, id: "a", key: "task:1"))
    #expect(keys.identity(TreeNode(block: b)) == RowID(kind: 0, id: "b", key: nil))
}

/// Ids that Swift's String treats as equal stay two rows and two zoom sources.
@Test func identitiesCompareByteForByte() {
    var p = Page(path: "/p", title: "P", position: "1")
    p.blocks = [Block(id: "\u{e9}", type: "halyard.entry@1"), Block(id: "e\u{301}", type: "halyard.entry@1")]
    #expect(validate(p) == nil)
    let keys = MatchKeys(p)
    #expect(Set(p.blocks.map { keys.identity(TreeNode(block: $0)) }).count == 2)
    #expect(moveSourceID(path: "/\u{e9}", key: "k") != moveSourceID(path: "/e\u{301}", key: "k"))
}

/// A key that stays while the id changes gives a new row, so a menu or
/// focus never acts on another id (spec 4.5).
@Test func aRowWithANewIdIsANewRow() {
    var old = Block(id: "a", type: "halyard.entry@1")
    old.match = .string("task:1")
    var new = Block(id: "b", type: "halyard.entry@1")
    new.match = .string("task:1")
    var p1 = Page(path: "/p", title: "P", position: "1")
    p1.blocks = [old]
    var p2 = Page(path: "/p", title: "P", position: "2")
    p2.blocks = [new]
    #expect(MatchKeys(p1).identity(TreeNode(block: old)) != MatchKeys(p2).identity(TreeNode(block: new)))
}

/// Matching the largest page within the limits stays fast.
@Test func pairingTheLargestPageIsBounded() {
    let n = 100_000
    var old = Page(path: "/p", title: "P", position: "1")
    old.blocks = (0..<n).map { i in
        var b = Block(id: ID("b\(i)"), type: "halyard.entry@1")
        b.match = .string(String(repeating: "k", count: 120) + String(i))
        return b
    }
    var new = old
    new.blocks.reverse()
    let start = ContinuousClock.now
    let keys = MatchKeys(new)
    let rows = Set(new.blocks.map { keys.identity(TreeNode(block: $0)) })
    let pairs = pair(old, new, same: true)
    let elapsed = ContinuousClock.now - start
    #expect(rows.count == n && pairs.count == n)
    #expect(elapsed < .seconds(60), "took \(elapsed)")
    print("largest pairing: \(elapsed)")
}

@MainActor @Test func theNavigatorRemembersWhichItemOpenedAScreen() throws {
    let nav = Navigator()
    nav.start(try JSONDecoder().decode(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","home":"/board"}"#.utf8)))
    let src = moveSourceID(path: "/board", key: "task:1")
    nav.nextMove = src
    nav.apply(Nav(to: "/task/1"), from: 0, path: "/board", gone: false)
    #expect(nav.moves == [1: src])
    // A push without a source, a replace and back each keep or drop it correctly.
    nav.apply(Nav(to: "/task/1/notes"), from: 1, path: "/task/1", gone: false)
    #expect(nav.moves == [1: src])
    nav.truncate(to: 1)
    #expect(nav.moves.isEmpty)
    nav.nextMove = src
    nav.apply(Nav(to: "/other", intent: "replace"), from: 0, path: "/board", gone: false)
    #expect(nav.moves.isEmpty)
    #expect(nav.nextMove == nil)
}

/// A page that is gone or forbidden never zooms back into its row (spec 4.5).
@MainActor @Test func aGonePageLosesItsZoom() throws {
    let nav = Navigator()
    nav.start(try JSONDecoder().decode(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","home":"/board"}"#.utf8)))
    nav.nextMove = moveSourceID(path: "/board", key: "task:1")
    nav.apply(Nav(to: "/task/1"), from: 0, path: "/board", gone: false)
    nav.dropMove(1)
    #expect(nav.moves.isEmpty)
    nav.truncate(to: 1)
    nav.nextMove = moveSourceID(path: "/board", key: "task:1")
    nav.apply(Nav(to: "/task/2"), from: 0, path: "/board", gone: false)
    nav.revealedGone(1, path: "/task/2")
    #expect(nav.moves.isEmpty && nav.stack.count == 1)
}
