import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

@Test func matchKeysIgnoreDuplicatesEmptyAndLongKeys() {
    var p = Page(path: "/p", title: "P", position: "1")
    var a = Block(id: "a", type: "entry@1")
    a.match = .string("task:1")
    var b = Block(id: "b", type: "entry@1")
    b.match = .string("dup")
    var c = Block(id: "c", type: "entry@1")
    c.match = .string("dup")
    var d = Block(id: "d", type: "entry@1")
    d.match = .string(String(repeating: "x", count: 129))
    var e = Block(id: "e", type: "entry@1")
    e.match = .string("")
    var m = Markup(id: "m", kind: "section")
    m.match = .string("lane")
    p.blocks = [a, b, c, d, e]
    p.markup = [m]
    let keys = MatchKeys(p)
    #expect(keys.blocks == ["a": "task:1"])
    #expect(keys.markup == ["m": "lane"])
    #expect(keys.identity(TreeNode(block: a)) == "bk:task:1")
    #expect(keys.identity(TreeNode(block: b)) == "bi:b")
}

@MainActor @Test func theNavigatorRemembersWhichItemOpenedAScreen() throws {
    let nav = Navigator()
    nav.start(try JSONDecoder().decode(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","home":"/board"}"#.utf8)))
    nav.nextMove = "src"
    nav.apply(Nav(to: "/task/1"), from: 0, path: "/board", gone: false)
    #expect(nav.moves == [1: "src"])
    // A push without a source, a replace and back each keep or drop it correctly.
    nav.apply(Nav(to: "/task/1/notes"), from: 1, path: "/task/1", gone: false)
    #expect(nav.moves == [1: "src"])
    nav.truncate(to: 1)
    #expect(nav.moves.isEmpty)
    nav.nextMove = "src"
    nav.apply(Nav(to: "/other", intent: "replace"), from: 0, path: "/board", gone: false)
    #expect(nav.moves.isEmpty)
    #expect(nav.nextMove == nil)
}
