import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

private func tab(_ id: String, _ prefix: String) -> PhoneTab {
    PhoneTab(id: id, label: id, symbol: "circle", prefix: prefix, path: prefix)
}

private func item(_ label: String, _ path: String, _ group: String? = nil) -> NavItem {
    NavItem(label: label, path: path, group: group)
}

@Test func fiveCandidatesAreAllTabs() {
    let r = PhoneTabs.rule(primary: [1, 2], candidates: [1, 2, 3, 4, 5], total: 5)
    #expect(r.tabs == [1, 2, 3, 4, 5])
    #expect(!r.more)
}

@Test func moreThanFiveGivesFourPrimaryTabsAndMore() {
    let r = PhoneTabs.rule(primary: [1, 2, 3, 4, 5], candidates: Array(1...9), total: 9)
    #expect(r.tabs == [1, 2, 3, 4])
    #expect(r.more)
}

@Test func anEntryThatCannotBeATabNeedsMore() {
    // Four candidates and one external link: the link stays reachable in More.
    let r = PhoneTabs.rule(primary: [1, 2, 3, 4], candidates: [1, 2, 3, 4], total: 5)
    #expect(r.tabs == [1, 2, 3, 4])
    #expect(r.more)
}

@Test func noPrimaryEntriesGiveNoTabs() {
    let r = PhoneTabs.rule(primary: [Int](), candidates: Array(1...8), total: 8)
    #expect(r.tabs.isEmpty)
}

@Test func theLongestPrefixOfTheBottomScreenSelects() {
    let tabs = [tab("a", "/s/x"), tab("b", "/s/x/tasks"), tab("c", "/s/y")]
    #expect(phoneSelection(tabs, bottom: "/s/x/tasks/7") == "b")
    #expect(phoneSelection(tabs, bottom: "/s/x") == "a")
    #expect(phoneSelection(tabs, bottom: "/s/xy") == nil)
    #expect(phoneSelection(tabs, bottom: "/other") == nil)
}

@Test func tabsDifferWhenTheirTargetDiffers() {
    #expect(tab("a", "/a") == tab("a", "/a"))
    #expect(tab("a", "/a") != tab("a", "/b"))
}

@MainActor @Test func shellNavGivesTabsFromItsFirstGroup() {
    var shell = Shell(halyard: "2.1", title: "T", home: "/a", nav: [
        item("A", "/a"), item("B", "/b"), item("C", "/c", "More"), item("D", "/d", "More"),
    ])
    var t = shellTabs(shell)
    #expect(t?.tabs.map(\.path) == ["/a", "/b", "/c", "/d"])
    #expect(t?.more == false)
    shell.nav = (1...7).map { item("E\($0)", "/e\($0)", $0 > 2 ? "Rest" : nil) } + [item("bad", "nope")]
    t = shellTabs(shell)
    #expect(t?.tabs.map(\.path) == ["/e1", "/e2"])
    #expect(t?.more == true)
    shell.nav = []
    #expect(shellTabs(shell) == nil)
}

@MainActor @Test func aShellTabOpensItsPathAndSelectsWithoutTheQuery() {
    let shell = Shell(halyard: "2.1", title: "T", home: "/a", nav: [item("A", "/a?x=1")])
    let t = shellTabs(shell)
    #expect(t?.tabs.first?.path == "/a?x=1")
    #expect(t?.tabs.first?.prefix == "/a")
}

@MainActor @Test func forgettingEditsLetsAResetGoThrough() {
    let n = Navigator()
    n.start(Shell(halyard: "2.1", title: "T", home: "/home", nav: nil))
    n.setDirty(true, at: 0)
    #expect(n.hasEdits)
    n.reset("/a")
    #expect(n.pendingReset == "/a")
    n.pending = nil
    n.forgetEdits()
    #expect(!n.hasEdits)
    n.reset("/a")
    #expect(n.stack == [Screen(path: "/a")])
}
