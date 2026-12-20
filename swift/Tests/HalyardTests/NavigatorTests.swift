import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

private let shellRegions = [Region(id: "nav", type: "halyard-ui.sidebar@1", path: "/_side"), Region(id: "detail", type: "halyard-ui.inspector@1")]

@MainActor private func started(regions: [Region]? = shellRegions) -> Navigator {
    let n = Navigator()
    n.rule = { $0 == "halyard-ui.inspector@1" ? regionPush : nil }
    var shell = Shell(halyard: "2.1", title: "T", home: "/home", menu: nil)
    shell.regions = regions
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

@MainActor @Test func aCreateHandsItsNewItemToTheInput() {
    let n = started()
    let jan = Choice(value: "P-9", label: "Jan")
    n.openCreate("/person/new?q=jan", input: "in:who", from: 0, path: "/home")
    #expect(n.stack.last == Screen(path: "/person/new?q=jan", intent: "task"))
    // A page that asks for input sits above the create entry; its outcome counts.
    n.apply(Nav(to: "/ask", intent: "task"), from: 1, path: "/person/new?q=jan", gone: false)
    n.apply(Nav(dismiss: true, until: "/home"), from: 2, path: "/ask", gone: false, choice: jan)
    #expect(n.stack.map(\.path) == ["/home"])
    #expect(n.choices[0] == DeliveredChoice(input: "in:who", choice: jan, token: 1))
    n.takeChoice(0)
    #expect(n.choices.isEmpty && n.creates.isEmpty)

    // An outcome that opens another page instead hands nothing over.
    n.openCreate("/person/new", input: "in:who", from: 0, path: "/home")
    n.apply(Nav(to: "/person/P-9", dismiss: true), from: 1, path: "/person/new", gone: false, choice: jan)
    #expect(n.stack.map(\.path) == ["/home", "/person/P-9"])
    #expect(n.choices.isEmpty)

    // Closing the create entry ends the pending create.
    n.reset("/home")
    n.openCreate("/person/new", input: "in:who", from: 0, path: "/home")
    n.truncate(to: 1)
    #expect(n.creates.isEmpty)
    n.apply(Nav(to: "/x"), from: 0, path: "/home", gone: false, choice: jan)
    #expect(n.choices.isEmpty)

    // A create page opens a create of its own: its item goes to the inner input.
    n.reset("/home")
    n.openCreate("/project/new", input: "in:project", from: 0, path: "/home")
    n.openCreate("/person/new", input: "in:lead", from: 1, path: "/project/new")
    n.apply(Nav(dismiss: true), from: 2, path: "/person/new", gone: false, choice: jan)
    #expect(n.stack.map(\.path) == ["/home", "/project/new"])
    #expect(n.choices[1]?.input == "in:lead" && n.choices[0] == nil)
    let prj = Choice(value: "PRJ-1", label: "Apollo")
    n.takeChoice(1)
    n.apply(Nav(dismiss: true), from: 1, path: "/project/new", gone: false, choice: prj)
    #expect(n.choices[0]?.input == "in:project" && n.choices[0]?.choice == prj)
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

@MainActor @Test func regionsFollowTheTopScreen() {
    let n = started()
    #expect(n.regions.map(\.id) == ["nav", "detail"])
    #expect(n.openRegion("detail", "/e/1", from: nil))
    var p = Page(path: "/home", title: "H", position: "1")
    p.regions = [Region(id: "nav", type: "halyard-ui.sidebar@1", path: "/s/x/_side"), Region(id: "detail", type: "halyard-ui.inspector@1")]
    n.shown(p, at: 0)
    // Same id, type and path keeps the stack; a new path starts again.
    #expect(n.regionStacks == ["nav": [], "detail": ["/e/1"]])
    #expect(n.regionPath(n.regions[0]) == "/s/x/_side")
    // A screen underneath does not choose the regions.
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.shown(p, at: 0)
    n.shown(Page(path: "/a", title: "A", position: "1"), at: 1)
    #expect(n.regions == shellRegions)
    // Back to the first screen takes its regions again.
    n.truncate(to: 1)
    #expect(n.regions.first?.path == "/s/x/_side")
    p.regions = []
    n.shown(p, at: 0)
    #expect(n.regions.isEmpty)
    #expect(!n.openRegion("detail", "/e/2", from: nil))
}

@MainActor @Test func regionPagesOpenCloseAndNavigate() {
    let n = started()
    #expect(n.openRegion("detail", "/e/1", from: nil))
    #expect(n.openRegion("detail", "/e/2", from: "detail"))
    #expect(n.regionStacks["detail"] == ["/e/1", "/e/2"])
    // Only the top page of the region acts.
    n.applyRegion(Nav(to: "/x"), region: "detail", depth: 0, path: "/e/1")
    #expect(n.stack.map(\.path) == ["/home"])
    // A dismiss closes the top page; inspector pushes `to` on the screen stack.
    n.applyRegion(Nav(to: "/x", dismiss: true), region: "detail", depth: 1, path: "/e/2")
    #expect(n.regionStacks["detail"] == ["/e/1"])
    #expect(n.stack.map(\.path) == ["/home", "/x"])
    // A task from a sidebar opens over the current page (spec 10.2.5).
    n.applyRegion(Nav(to: "/t", intent: "task"), region: "nav", depth: -1, path: "/_side")
    #expect(n.stack.map(\.path) == ["/home", "/x", "/t"])
    // Any other navigation from a sidebar resets the screen stack.
    n.applyRegion(Nav(to: "/y"), region: "nav", depth: -1, path: "/_side")
    #expect(n.stack == [Screen(path: "/y")])
    n.closeRegion("detail")
    #expect(n.regionStacks["detail"] == [])
    // A refused own path hides the region until the regions change.
    n.regionPageGone("nav", depth: -1, path: "/_side")
    #expect(n.regionPath(n.regions[0]) == nil)
}

@MainActor @Test func flyoutShowsTwoPagesUpdatesInPlaceAndCloses() {
    let n = started(regions: [Region(id: "peek", type: "x.flyout@1")])
    n.pages = { $0 == "x.flyout@1" ? 2 : 1 }
    n.transient = { $0 == "x.flyout@1" }
    let peek = n.regions[0]
    #expect(n.openRegion("peek", "/tasks", from: nil))
    #expect(n.openRegion("peek", "/e/1", from: "peek"))
    #expect(n.regionPages(peek).map(\.path) == ["/tasks", "/e/1"])
    #expect(n.regionPages(peek, wide: false).map(\.path) == ["/e/1"])
    // A row in the older page replaces the newer one; both pages act.
    #expect(n.openRegion("peek", "/e/2", from: "peek", depth: 0))
    #expect(n.regionStacks["peek"] == ["/tasks", "/e/2"])
    #expect(n.inPlace("peek", "/tasks?page=2", depth: 0))
    #expect(n.regionStacks["peek"] == ["/tasks?page=2", "/e/2"])
    #expect(!n.inPlace("peek", "/e/3", depth: 0))
    // A dismiss from the older page closes it and the page above it.
    n.applyRegion(Nav(dismiss: true), region: "peek", depth: 0, path: "/tasks?page=2")
    #expect(n.regionStacks["peek"] == [])
    // Escape closes the top page of the last overlay.
    _ = n.openRegion("peek", "/tasks", from: nil)
    _ = n.openRegion("peek", "/e/1", from: "peek")
    n.overlay = { $0 == "x.flyout@1" }
    #expect(n.closeOverlay())
    #expect(n.regionStacks["peek"] == ["/tasks"])
    // A same-page replace keeps the region; a drill and a task do not, and do.
    n.apply(Nav(to: "/home?q=1", intent: "replace"), from: 0, path: "/home", gone: false)
    #expect(n.regionStacks["peek"] == ["/tasks"])
    n.apply(Nav(to: "/t", intent: "task"), from: 0, path: "/home?q=1", gone: false)
    #expect(n.regionStacks["peek"] == ["/tasks"])
    n.truncate(to: 1)
    #expect(n.regionStacks["peek"] == ["/tasks"])
    n.apply(Nav(to: "/a"), from: 0, path: "/home?q=1", gone: false)
    #expect(n.regionStacks["peek"] == [])
}

/// A navigator with an overlay region "peek" that shows 2 pages, and a
/// clock the test moves.
@MainActor private func overlaid() -> (Navigator, () -> Void) {
    let n = started(regions: [Region(id: "peek", type: "x.flyout@1"), Region(id: "detail", type: "halyard-ui.inspector@1")])
    n.pages = { $0 == "x.flyout@1" ? 2 : 1 }
    n.overlay = { $0 == "x.flyout@1" }
    var t = ContinuousClock.now
    n.now = { t }
    return (n, { t = t.advanced(by: .seconds(1)) })
}

private let tasks = RegionOpener.menu(path: "/tasks")
private func row(_ block: ID, on path: String = "/tasks", region: String? = "peek") -> RegionOpener {
    .action(id: "show", block: block, page: OpenerPage(region: region, path: path))
}

@MainActor @Test func overlayPagesKeepTheirOpeners() {
    let (n, later) = overlaid()
    #expect(n.openEntry("/tasks", region: "peek"))
    later()
    #expect(n.openRegion("peek", "/e/1", from: "peek", depth: 0, opener: row("b1")))
    #expect(n.regionOpeners["peek"] == [tasks, row("b1")])
    // An update in place keeps the page's opener, as do the pages above it.
    later()
    #expect(n.inPlace("peek", "/tasks?page=2", depth: 0))
    #expect(n.regionStacks["peek"] == ["/tasks?page=2", "/e/1"])
    #expect(n.regionOpeners["peek"] == [tasks, row("b1")])
    // Another row of the older page replaces the newer page and its opener.
    #expect(n.openRegion("peek", "/e/2", from: "peek", depth: 0, opener: row("b2", on: "/tasks?page=2")))
    #expect(n.regionOpeners["peek"] == [tasks, row("b2", on: "/tasks?page=2")])
    // An open from the screen replaces the whole stack.
    later()
    #expect(n.openRegion("peek", "/e/3", from: nil, opener: row("b3", on: "/home", region: nil)))
    #expect(n.regionOpeners["peek"] == [row("b3", on: "/home", region: nil)])
    // A close drops the openers with their pages.
    n.closeRegion("peek")
    #expect(n.regionOpeners["peek"] == [])
}

@MainActor @Test func anOverlayOpenerTogglesItsPage() {
    let (n, later) = overlaid()
    _ = n.openEntry("/tasks", region: "peek")
    later()
    _ = n.openRegion("peek", "/e/1", from: "peek", depth: 0, opener: row("b1"))
    later()
    // The row's action again, from the page it is on after a paging update,
    // closes its page and gives focus back to it.
    _ = n.inPlace("peek", "/tasks?page=2", depth: 0)
    #expect(n.openRegion("peek", "/e/1", from: "peek", depth: 0, opener: row("b1", on: "/tasks?page=2")))
    #expect(n.regionStacks["peek"] == ["/tasks?page=2"])
    #expect(n.focusReturn?.opener == row("b1"))
    // Another block's action opens as usual.
    later()
    _ = n.openRegion("peek", "/e/2", from: "peek", depth: 0, opener: row("b2"))
    #expect(n.regionStacks["peek"] == ["/tasks?page=2", "/e/2"])
    // The menu entry closes its page and the pages above it.
    later()
    #expect(n.openEntry("/tasks", region: "peek"))
    #expect(n.regionStacks["peek"] == [])
    #expect(n.focusReturn?.opener == tasks)
    #expect(n.regionReloads["peek"] == nil)
    // It opens again on the next activation.
    later()
    _ = n.openEntry("/tasks", region: "peek")
    #expect(n.regionStacks["peek"] == ["/tasks"])
}

@MainActor @Test func theSecondClickOfADoubleClickIsNoToggle() {
    let (n, later) = overlaid()
    _ = n.openRegion("peek", "/e/1", from: nil, opener: row("b1", on: "/home", region: nil))
    #expect(n.openRegion("peek", "/e/1", from: nil, opener: row("b1", on: "/home", region: nil)))
    #expect(n.regionStacks["peek"] == ["/e/1"])
    later()
    _ = n.openRegion("peek", "/e/1", from: nil, opener: row("b1", on: "/home", region: nil))
    #expect(n.regionStacks["peek"] == [])
}

@MainActor @Test func aToggleAsksBeforeDiscardingEdits() {
    let (n, later) = overlaid()
    _ = n.openEntry("/tasks", region: "peek")
    later()
    _ = n.openRegion("peek", "/e/1/edit", from: "peek", depth: 0, opener: row("b1"))
    n.setRegionDirty(true, region: "peek")
    later()
    _ = n.openRegion("peek", "/e/1/edit", from: "peek", depth: 0, opener: row("b1"))
    #expect(n.regionStacks["peek"] == ["/tasks", "/e/1/edit"])
    #expect(n.focusReturn == nil)
    n.confirmPending()
    #expect(n.regionStacks["peek"] == ["/tasks"])
    #expect(n.focusReturn?.opener == row("b1"))
}

@MainActor @Test func focusReturnsOnlyAfterTheUserClosesAnOverlayPage() {
    let (n, later) = overlaid()
    _ = n.openEntry("/tasks", region: "peek")
    later()
    _ = n.openRegion("peek", "/e/1", from: "peek", depth: 0, opener: row("b1"))
    // A dismiss by the page itself is no close by the user.
    n.applyRegion(Nav(dismiss: true), region: "peek", depth: 1, path: "/e/1")
    #expect(n.focusReturn == nil)
    // Escape and a click outside close the top page of the last overlay.
    #expect(n.overlayHoldsPage)
    #expect(n.closeOverlay())
    #expect(n.focusReturn == FocusReturn(opener: tasks, token: 1))
    #expect(!n.overlayHoldsPage)
    #expect(!n.closeOverlay())
    // A close control of a region that is no overlay gives no focus back.
    _ = n.openRegion("detail", "/e/9", from: nil, opener: row("b9", on: "/home", region: nil))
    n.closeRegion("detail", returnFocus: true)
    #expect(n.focusReturn?.token == 1)
}

@MainActor @Test func aNavEntryReloadsItsPageOutsideAnOverlay() {
    let (n, _) = overlaid()
    #expect(n.openEntry("/x", region: "detail"))
    #expect(n.openEntry("/x", region: "detail"))
    #expect(n.regionStacks["detail"] == ["/x"])
    #expect(n.regionReloads["detail"] == 1)
    // An overlay that shows the entry's path opened by another opener fetches it again.
    _ = n.openRegion("peek", "/tasks", from: nil, opener: row("b1", on: "/home", region: nil))
    #expect(n.openEntry("/tasks", region: "peek"))
    #expect(n.regionStacks["peek"] == ["/tasks"])
    #expect(n.regionReloads["peek"] == 1)
}

@MainActor @Test func regionChangesAskBeforeDiscardingEdits() {
    let n = started()
    _ = n.openRegion("detail", "/e/1/edit", from: nil)
    n.setRegionDirty(true, region: "detail")
    _ = n.openRegion("detail", "/e/2", from: nil)
    #expect(n.pending == .regions(["nav": [], "detail": ["/e/2"]]))
    #expect(n.regionStacks["detail"] == ["/e/1/edit"])
    n.confirmPending()
    #expect(n.regionStacks["detail"] == ["/e/2"])
    #expect(n.pending == nil)
}

@MainActor @Test func undrawnRegionsAreDropped() {
    let n = Navigator()
    n.accepts = { $0.type == "halyard-ui.sidebar@1" }
    var shell = Shell(halyard: "2.1", title: "T", home: "/home", menu: nil)
    shell.regions = shellRegions
    n.start(shell)
    #expect(n.regions.map(\.id) == ["nav"])
}

@MainActor @Test func aGoneScreenIsDismissedOnceRevealed() {
    let n = started()
    // The view of the leaving screen dismisses itself, as back does.
    func leave() { if let i = n.leaving { n.truncate(to: i) } }
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.revealedGone(1, path: "/a")
    #expect(n.leaving == 1)
    leave()
    #expect(n.stack.map(\.path) == ["/home"])
    #expect(n.leaving == nil)
    n.revealedGone(0, path: "/home")
    #expect(n.stack.map(\.path) == ["/home"])
    #expect(n.leaving == nil)
    // A delete opens its undo task, then the page under it goes away: the
    // task stays, and closing it dismisses the gone page too.
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.apply(Nav(to: "/deleted", intent: "task"), from: 1, path: "/a", gone: false)
    n.revealedGone(1, path: "/a")
    #expect(n.stack.map(\.path) == ["/home", "/a", "/deleted"])
    #expect(n.leaving == nil)
    // Closing the task reveals it; it leaves once the sheet is gone.
    n.truncate(to: 2)
    #expect(n.leaving == nil)
    n.settleGone()
    #expect(n.leaving == 1)
    leave()
    #expect(n.stack.map(\.path) == ["/home"])
    // Undo replaces the page, which then stays.
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.apply(Nav(to: "/deleted", intent: "task"), from: 1, path: "/a", gone: false)
    n.revealedGone(1, path: "/a")
    n.apply(Nav(to: "/a", intent: "replace", dismiss: true), from: 2, path: "/deleted", gone: false)
    #expect(n.stack.map(\.path) == ["/home", "/a"])
    #expect(n.renewals[1] == 1)
    n.settleGone()
    #expect(n.leaving == nil)
    n.apply(Nav(to: "/b"), from: 1, path: "/a", gone: false)
    n.truncate(to: 2)
    #expect(n.stack.map(\.path) == ["/home", "/a"])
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

@Test func markdownNeverRendersHTMLOrLoadsImagesFromElsewhere() {
    let html = inlineMarkdown("<script>x</script> <b>bold</b>")
    #expect(String(html.characters).contains("<script>"))
    let a = inlineMarkdown("[ok](/a) [bad](javascript:x) [web](https://e.com) ![pic](https://e.com/p.png) ![data](data:image/png;base64,AA) ![local](/f.png)")
    let links = a.runs.compactMap(\.link).map(\.absoluteString)
    #expect(links == ["/a", "https://e.com", "https://e.com/p.png"])
    #expect(a.runs.compactMap(\.imageURL).map(\.absoluteString) == ["/f.png"])
}

@Test func markdownDropsCommentsOutsideCode() {
    #expect(withoutComments("plain") == "plain")
    #expect(withoutComments("a <!-- hint --> b") == "a  b")
    #expect(withoutComments("a <!-- open") == "a <!-- open")
    #expect(withoutComments("keep `<!-- c -->` and ``x ` <!-- d -->`` <!-- gone -->") == "keep `<!-- c -->` and ``x ` <!-- d -->`` ")
    #expect(withoutComments("a `b <!-- gone --> c") == "a `b  c")
    #expect(withoutComments("a \\`<!-- gone -->`") == "a \\``")
    #expect(withoutComments("é <!-- ü --> ß") == "é  ß")
    let md = "## Log\n\n<!--\nWat is er [gedaan](/p/x)?\n-->\n\nNotitie <!-- kort --> hier\n\n```\n<!-- code -->\n```\n<b>x</b> <!-- open"
    #expect(markdownBlocks(md) == [
        .heading(2, "Log"), .paragraph("Notitie  hier"), .code("<!-- code -->"), .paragraph("<b>x</b> <!-- open"),
    ])
    #expect(inlineMarkdown(withoutComments("a <!-- [x](/p/x) --> b")).runs.allSatisfy { $0.link == nil })
}

@Test func markdownCommentsWorstCaseIsFast() {
    let clock = ContinuousClock()
    var ticks = ""
    var i = 1
    while ticks.utf8.count < 200_000 {
        ticks += String(repeating: "`", count: i % 500) + " <!-- "
        i += 1
    }
    for src in [
        String(repeating: "<!--", count: 50_000), String(repeating: "<!--x-->\n", count: 20_000),
        "<!--" + String(repeating: "-", count: 200_000), ticks + "-->",
        String(repeating: "```\n<!-- -->\n", count: 10_000),
    ] {
        let took = clock.measure { _ = markdownBlocks(src) }
        #expect(took < .seconds(1))
    }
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

@MainActor @Test func menuEntryOpensInItsRegion() {
    let n = started()
    let mine = menuEntry("/mine", region: "detail")
    n.openMenuEntry(mine)
    #expect(n.regionStacks["detail"] == ["/mine"])
    #expect(n.stack.map(\.path) == ["/home"])
    // Choosing it again draws the region page anew and adds nothing.
    n.openMenuEntry(mine)
    #expect(n.regionStacks["detail"] == ["/mine"])
    #expect(n.regionReloads["detail"] == 1)
    // A region the screen lacks opens a screen.
    n.openMenuEntry(menuEntry("/other", region: "peek"))
    #expect(n.stack.map(\.path) == ["/other"])
}

@MainActor @Test func menuEntryOpensAScreenOverATask() {
    let n = started()
    n.apply(Nav(to: "/t", intent: "task"), from: 0, path: "/home", gone: false)
    n.openMenuEntry(menuEntry("/mine", region: "detail"))
    #expect(n.stack.map(\.path) == ["/mine"])
}

/// A loading delay that passes when the test says so.
@MainActor private final class Delay {
    private var waiting: [CheckedContinuation<Void, Never>] = []

    func attach(_ n: Navigator) {
        n.sleep = { _ in await withCheckedContinuation { self.waiting.append($0) } }
    }

    func pass() async {
        // The timer task starts on a later turn.
        for _ in 0..<100 where waiting.isEmpty { await Task.yield() }
        let w = waiting
        waiting = []
        for c in w { c.resume() }
        for _ in 0..<20 { await Task.yield() }
    }
}

@MainActor private func loading() -> (Navigator, Delay, () -> [String]) {
    let n = started(regions: nil)
    let delay = Delay()
    delay.attach(n)
    var loads: [String] = []
    n.preload = { _, path in loads.append(path) }
    return (n, delay, { loads })
}

@MainActor @Test func aQuickLoadKeepsThePageAndShowsNoSign() async {
    let (n, delay, loads) = loading()
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    // The page on view stays, inert, while the next one loads.
    #expect(n.stack.map(\.path) == ["/home", "/a"])
    #expect(n.onView.map(\.path) == ["/home"])
    #expect(loads() == ["/a"])
    #expect(n.isHeld(0))
    // It arrives before the delay: the screen shows, and no sign ever does.
    n.arrived(1, path: "/a")
    #expect(n.onView == n.stack)
    #expect(n.arriving == nil)
    #expect(!n.isHeld(1))
    await delay.pass()
    #expect(n.arriving == nil)
    #expect(n.onView == n.stack)
}

@MainActor @Test func aSlowPushShowsItsScreenAfterTheDelay() async {
    let (n, delay, _) = loading()
    n.apply(Nav(to: "/a", intent: "task"), from: 0, path: "/home", gone: false)
    #expect(n.onView.count == 1)
    #expect(n.sheetStart(after: 0) == 1)
    await delay.pass()
    // The sheet opens and its page shows a placeholder until it arrives.
    #expect(n.onView == n.stack)
    #expect(n.sheetStart(after: 0) == 1)
    #expect(n.arriving == nil)
    // A late arrival changes nothing.
    n.arrived(1, path: "/a")
    #expect(n.onView == n.stack)
}

@MainActor @Test func aSlowSwitchKeepsThePageWithAProgressBar() async {
    let (n, delay, _) = loading()
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.arrived(1, path: "/a")
    n.reset("/other")
    #expect(n.onView.map(\.path) == ["/home", "/a"])
    #expect(n.isHeld(1))
    #expect(n.arriving?.slow == false)
    await delay.pass()
    // The page stays until the new one arrives; the bar shows.
    #expect(n.onView.map(\.path) == ["/home", "/a"])
    #expect(n.arriving?.slow == true)
    // A page of a screen that is only kept on view chooses nothing.
    n.shown(Page(path: "/a", title: "A", position: "1"), at: 0, path: "/home")
    n.arrived(0, path: "/other")
    #expect(n.onView.map(\.path) == ["/other"])
    #expect(n.arriving == nil)
}

@MainActor @Test func backAndNewerChangesTakeOverAChangeOnHold() async {
    let (n, delay, loads) = loading()
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    n.arrived(1, path: "/a")
    n.apply(Nav(to: "/b"), from: 1, path: "/a", gone: false)
    // Back from the screen on view shows the screen under it at once.
    n.truncate(to: 1)
    #expect(n.onView.map(\.path) == ["/home"])
    #expect(n.arriving == nil)
    // A newer change replaces the one on hold; the old page's arrival does nothing.
    n.apply(Nav(to: "/c"), from: 0, path: "/home", gone: false)
    n.apply(Nav(to: "/d", intent: "replace"), from: 1, path: "/c", gone: false)
    #expect(loads() == ["/a", "/b", "/c", "/d"])
    n.arrived(1, path: "/c")
    #expect(n.onView.map(\.path) == ["/home"])
    // On view, the change still only adds a screen: it shows after the delay.
    await delay.pass()
    #expect(n.onView.map(\.path) == ["/home", "/d"])
    n.arrived(1, path: "/d")
    // A replace of a screen on view is no push: after the delay the page still stays.
    n.apply(Nav(to: "/e", intent: "replace"), from: 1, path: "/d", gone: false)
    await delay.pass()
    #expect(n.onView.map(\.path) == ["/home", "/d"])
    #expect(n.arriving?.slow == true)
    n.arrived(1, path: "/e")
    #expect(n.onView.map(\.path) == ["/home", "/e"])
}

@MainActor @Test func withoutPreloadScreensShowAtOnce() {
    let n = started(regions: nil)
    n.apply(Nav(to: "/a"), from: 0, path: "/home", gone: false)
    #expect(n.onView == n.stack)
    #expect(n.arriving == nil)
}

@Test func theLoadingSignWaitsTheRestOfTheDelay() {
    let start = ContinuousClock.now
    #expect(LoadingSign.wait(since: start, now: start) == .milliseconds(200))
    #expect(LoadingSign.wait(since: start, now: start.advanced(by: .milliseconds(150))) == .milliseconds(50))
    #expect(LoadingSign.wait(since: start, now: start.advanced(by: .milliseconds(500))) == .zero)
}

private func menuEntry(_ path: String, intent: String? = nil, region: String? = nil) -> MenuEntry {
    var a = Action(id: "go", kind: "open", label: "Go", scope: Scope(level: "block"), to: path)
    a.intent = intent
    a.region = region
    return MenuEntry(id: "e", label: "Go", path: path, action: a)
}

@MainActor @Test func theMenuFollowsTheTopScreen() {
    let n = Navigator()
    var shell = Shell(halyard: "2.1", title: "T", home: "/home", menu: "/_menu")
    n.start(shell)
    #expect(n.menuPath == "/_menu")
    var p = Page(path: "/home", title: "", position: "p")
    p.menu = "/s/x/_menu"
    n.shown(p, at: 0)
    #expect(n.menuPath == "/s/x/_menu")
    // A bad page menu counts as absent.
    n.open("/a")
    var q = Page(path: "/a", title: "", position: "p")
    q.menu = "//evil"
    n.shown(q, at: 1)
    #expect(n.menu == "/_menu")
    // Back to a screen whose page named its own menu.
    n.truncate(to: 1)
    #expect(n.menu == "/s/x/_menu")
    // An update in place lasts until the menu changes.
    #expect(n.menuInPlace("/s/x/_menu?open=1", from: "/s/x/_menu"))
    #expect(!n.menuInPlace("/other", from: "/s/x/_menu?open=1"))
    #expect(n.menuPath == "/s/x/_menu?open=1")
    n.shown(Page(path: "/home", title: "", position: "p2"), at: 0)
    #expect(n.menuPath == "/_menu")
    shell.menu = nil
    let m = Navigator()
    m.start(shell)
    #expect(m.menuPath == nil)
}

@MainActor @Test func aFailedMenuShowsItsProblemUntilRetried() {
    let n = Navigator()
    n.start(Shell(halyard: "2.1", title: "T", home: "/home", menu: "/_menu"))
    n.menuGone(Problem(code: "not_found"), path: "/old")
    #expect(n.menuProblem == nil)
    n.menuGone(Problem(code: "not_found"), path: "/_menu")
    #expect(n.menuProblem?.code == "not_found")
    n.retryMenu()
    #expect(n.menuProblem == nil)
    #expect(n.menuReloads == 1)
}

@MainActor @Test func choosingAMenuEntry() {
    let n = started(regions: [Region(id: "detail", type: "halyard-ui.inspector@1")])
    n.open("/a")
    // A task opens over the current screen.
    n.openMenuEntry(menuEntry("/new", intent: "task"))
    #expect(n.stack.map(\.path) == ["/home", "/a", "/new"])
    // With a task on top, a region entry opens as a screen.
    n.openMenuEntry(menuEntry("/e/1", region: "detail"))
    #expect(n.stack == [Screen(path: "/e/1")])
    #expect(n.regionStacks["detail"] == [])
    // Without one, it opens in its region.
    n.openMenuEntry(menuEntry("/e/2", region: "detail"))
    #expect(n.regionStacks["detail"] == ["/e/2"])
    #expect(n.stack == [Screen(path: "/e/1")])
    // The one screen of the stack is fetched again.
    n.openMenuEntry(menuEntry("/e/1"))
    #expect(n.stack == [Screen(path: "/e/1")])
    #expect(n.renewals[0] == 1)
    // Navigation from the menu page resets the stack, unless it is a task.
    n.start(Shell(halyard: "2.1", title: "T", home: "/home", menu: "/_menu"))
    n.applyMenu(Nav(to: "/b", intent: "drill"), path: "/_menu")
    #expect(n.stack == [Screen(path: "/b")])
    n.applyMenu(Nav(to: "/t", intent: "task"), path: "/_menu")
    #expect(n.stack.map(\.path) == ["/b", "/t"])
    n.applyMenu(Nav(to: "/c"), path: "/stale")
    #expect(n.stack.map(\.path) == ["/b", "/t"])
}

@MainActor @Test func aTaskOnTopKeepsTheMenuOfTheAnchor() {
    let n = Navigator()
    n.start(Shell(halyard: "2.1", title: "T", home: "/home", menu: "/_menu"))
    n.apply(Nav(to: "/t", intent: "task"), from: 0, path: "/home", gone: false)
    var t = Page(path: "/t", title: "", position: "p")
    t.menu = "/s/x/_menu"
    n.shown(t, at: 1)
    #expect(n.menu == "/_menu")
    #expect(n.anchorPath == "/home")
    // A page still loading keeps the menu shown.
    n.truncate(to: 1)
    n.open("/a")
    #expect(n.menu == "/_menu")
    var a = Page(path: "/a", title: "", position: "p")
    a.menu = "/s/x/_menu"
    n.shown(a, at: 1)
    #expect(n.menu == "/s/x/_menu")
}

@MainActor @Test func adjacentRowsRespectRegionAndBoundaries() {
    let n = started()
    var page = Page(path: "/home", title: "Home", position: "1")
    page.blocks = ["one", "two"].map { Block(id: $0, type: "halyard.entry@1") }
    var action = Action(id: "show", kind: "open", label: "Open", scope: Scope(level: "block"), to: "/e/{id}")
    action.region = "detail"
    page.actions = [action]
    n.shown(page, at: 0)
    let detail = n.regions[1]
    #expect(n.openRegion("detail", "/e/one", from: nil))
    #expect(n.adjacent(detail)?.next == "/e/two")
    #expect(n.adjacent(detail)?.previous == nil)
    #expect(n.openRegion("detail", "/e/two", from: nil))
    #expect(n.adjacent(detail)?.previous == "/e/one")
    #expect(n.adjacent(detail)?.next == nil)
}
