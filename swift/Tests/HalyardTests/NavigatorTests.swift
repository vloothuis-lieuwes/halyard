import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

@MainActor private func started(side: String? = "/_side") -> Navigator {
    let n = Navigator()
    var shell = Shell(halyard: "2.1", title: "T", home: "/home", nav: nil)
    shell.side = side
    n.start(shell)
    return n
}

@MainActor @Test func navigationActsOnlyFromTheTopScreen() {
    let n = started()
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.apply(Nav(to: "/b", intent: "task"), from: 1, path: "/a", gone: false)
    #expect(n.stack == [Screen(path: "/home"), Screen(path: "/a"), Screen(path: "/b", intent: "task")])
    #expect(n.sheetStart(after: 0) == 2)
    // A late outcome of a screen underneath does nothing.
    n.apply(Nav(to: "/c"), from: 1, path: "/a", gone: false)
    #expect(n.stack.count == 3)
    n.apply(Nav(dismiss: true), from: 2, path: "/b", gone: false)
    #expect(n.stack.map(\.path) == ["/home", "/a"])
    // A page that is gone is replaced, not kept underneath.
    n.apply(Nav(to: "/list"), from: 1, path: "/a", gone: true)
    #expect(n.stack.map(\.path) == ["/home", "/list"])
}

@MainActor @Test func aResetAsksBeforeDiscardingEdits() {
    let n = started()
    n.apply(Nav(to: "/form", intent: "task"), from: 0, path: "/home", gone: false)
    n.setDirty(true, at: 1)
    n.reset("/other")
    #expect(n.pendingReset == "/other")
    #expect(n.stack.count == 2)
    n.reset("/other", force: true)
    #expect(n.stack == [Screen(path: "/other")])
    #expect(n.pendingReset == nil)
    n.reset("//evil.example")
    #expect(n.stack == [Screen(path: "/other")])
}

@MainActor @Test func theSidePageFollowsTheTopScreen() {
    let n = started()
    #expect(n.side == "/_side")
    var p = Page(path: "/home", title: "H", position: "1")
    p.side = "/s/x/_side"
    n.shown(p, at: 0)
    #expect(n.side == "/s/x/_side")
    // A screen underneath does not choose the side page.
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    p.side = "/s/y/_side"
    n.shown(p, at: 0)
    #expect(n.side == "/s/x/_side")
    n.shown(Page(path: "/a", title: "A", position: "1"), at: 1)
    #expect(n.side == "/_side")
    p.side = "//evil"
    n.shown(p, at: 1)
    #expect(n.side == nil)
    #expect(n.currentPath == "/a")
}

@MainActor @Test func aGoneScreenUnderneathIsDismissed() {
    let n = started()
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.apply(Nav(to: "/b"), from: 1, path: "/a", gone: false)
    n.revealedGone(1, path: "/a")
    #expect(n.stack.map(\.path) == ["/home"])
    n.revealedGone(0, path: "/home")
    #expect(n.stack.map(\.path) == ["/home"])
}

@Test func linksLeadOnlyToPagesOrConfirmedSites() {
    #expect(linkTarget(URL(string: "/s/x/items/1")!) == .page("/s/x/items/1"))
    #expect(linkTarget(URL(string: "https://example.com/a")!) == .external(URL(string: "https://example.com/a")!))
    #expect(linkTarget(URL(string: "javascript:alert(1)")!) == nil)
    #expect(linkTarget(URL(string: "file:///etc/passwd")!) == nil)
    #expect(linkTarget(URL(string: "//evil.example/x")!) == nil)
    #expect(linkTarget(URL(string: "relative/path")!) == nil)
}

@Test func markdownSplitsIntoBlocks() {
    let md = "# Title\n\nSome *text*\nmore\n\n- one\n  - two\n1. first\n> quote\n```\n<b>code</b>\n```\n---"
    #expect(markdownBlocks(md) == [
        .heading(1, "Title"), .paragraph("Some *text*\nmore"), .item(marker: "•", depth: 0, "one"),
        .item(marker: "•", depth: 1, "two"), .item(marker: "1.", depth: 0, "first"), .quote("quote"),
        .code("<b>code</b>"), .rule,
    ])
}

@Test func markdownNeverRendersHTMLOrLoadsImages() {
    let html = inlineMarkdown("<script>x</script> <b>bold</b>")
    #expect(String(html.characters).contains("<script>"))
    let a = inlineMarkdown("[ok](/a) [bad](javascript:x) [web](https://e.com) ![pic](https://e.com/p.png) ![local](/f.png)")
    let links = a.runs.compactMap(\.link).map(\.absoluteString)
    #expect(links == ["/a", "https://e.com", "https://e.com/p.png"])
    #expect(a.runs.allSatisfy { $0.imageURL == nil })
}

@Test func relationPathsAreQueryForms() {
    #expect(relationPath("/people", query: "a b") == "/people?q=a%20b")
    #expect(relationPath("/people?team=1", query: "") == "/people?team=1")
    #expect(relationPath("//evil", query: "x") == nil)
}

@Test func actionsWithOneMenuGatherAtTheFirst() {
    func action(_ id: String, menu: String? = nil) -> Action {
        var a = Action(id: ID(id), kind: "submit", label: id, scope: Scope(level: "page"))
        if let menu { a.props = ["menu": .string(menu)] }
        return a
    }
    let groups = actionGroups([action("a"), action("b", menu: "Create"), action("c"), action("d", menu: "Create")])
    #expect(groups.map(\.menu) == [nil, "Create", nil])
    #expect(groups[1].actions.map(\.id) == ["b", "d"])
}
