import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

private func tab(_ path: String) -> PhoneTab {
    PhoneTab(id: path, label: path, symbol: "circle", path: path)
}

private let shell = Shell(halyard: "2.1", title: "T", home: "/home", menu: nil)

@Test func atMostThreeDistinctValidMainEntriesAreHonoured() {
    let t = PhoneTabs(main: [tab("/a"), tab("nope"), tab("/a"), tab("//x"), tab("/b"), tab("/c"), tab("/d")]).honoured
    #expect(t.main.map(\.path) == ["/a", "/b", "/c"])
}

@Test func atMostThreeValidQuickActionsAreHonoured() {
    let a = ["/1", "bad", "/2", "/3", "/4"].map { PhoneAction(id: $0, label: $0, path: $0) }
    #expect(PhoneTabs(main: [], actions: a).honoured.actions.map(\.path) == ["/1", "/2", "/3"])
}

@Test func switcherOptionsAreCappedAndChecked() {
    let o = (0..<60).map { PhoneOption(label: "\($0)", path: $0 == 1 ? "x" : "/s/\($0)", selected: false) }
    let t = PhoneTabs(main: [], switcher: PhoneSwitcher(options: o)).honoured
    #expect(t.switcher?.options.count == 49)
    #expect(t.switcher?.options.contains { $0.path == "x" } == false)
}

@MainActor @Test func followingAnotherMenuStartsTheMenuAndMainTabsAfresh() {
    let stacks = PhoneStacks { Navigator(rooted: $0) }
    stacks.follow("/_menu")
    let menu = stacks.navigator("menu:/_menu", shell: shell, home: "/_menu")
    let a = stacks.navigator(PhoneStacks.mainKey("/a"), shell: shell, home: "/a")
    let search = stacks.navigator(PhoneStacks.search, shell: shell, home: nil, rooted: true)
    stacks.menuShown(Page(path: "/other", title: "", position: "p"), path: "/other")
    #expect(stacks.menuPage == nil)
    stacks.menuShown(Page(path: "/_menu", title: "", position: "p"), path: "/_menu")
    #expect(stacks.menuPage != nil)
    a.setDirty(true, at: 0)
    #expect(stacks.menuTabsHoldEdits)
    _ = menu
    stacks.follow("/s/x/_menu")
    #expect(stacks.menu == "/s/x/_menu")
    #expect(stacks.menuPage == nil)
    #expect(stacks.existing("menu:/_menu") == nil)
    #expect(stacks.existing(PhoneStacks.mainKey("/a")) == nil)
    #expect(stacks.existing(PhoneStacks.search) === search)
    #expect(!stacks.menuTabsHoldEdits)
}

@MainActor @Test func aTabStartsAtItsOwnHome() {
    let n = Navigator()
    n.start(shell, home: "/s/x/tasks")
    #expect(n.stack == [Screen(path: "/s/x/tasks")])
    let m = Navigator()
    m.start(shell, home: "bad")
    #expect(m.stack == [Screen(path: "/home")])
}

@MainActor @Test func aRootedStackOpensOverItsRootAndEmpties() {
    let n = Navigator(rooted: true)
    n.start(shell)
    #expect(n.stack.isEmpty)
    n.open("/a")
    n.open("/b")
    n.open("nope")
    #expect(n.stack.map(\.path) == ["/a", "/b"])
    n.truncate(to: 0)
    #expect(n.stack.isEmpty)
}

@MainActor @Test func popToRootKeepsTheBottomScreen() {
    let n = Navigator()
    n.start(shell)
    n.open("/a")
    n.open("/b")
    n.popToRoot()
    #expect(n.stack == [Screen(path: "/home")])
}

@MainActor @Test func popToRootAsksBeforeDroppingEdits() {
    let n = Navigator(rooted: true)
    n.start(shell)
    n.open("/a")
    n.setDirty(true, at: 0)
    n.popToRoot()
    #expect(n.pending == .root)
    #expect(n.stack.count == 1)
    n.confirmPending()
    #expect(n.stack.isEmpty)
    #expect(n.pending == nil)
}

@MainActor @Test func clearingTheStacksForgetsThemAndSelectsHome() {
    let stacks = PhoneStacks { Navigator(rooted: $0) }
    let a = stacks.navigator(PhoneStacks.mainKey("/a"), shell: shell, home: "/a")
    #expect(a.stack == [Screen(path: "/a")])
    #expect(stacks.navigator(PhoneStacks.mainKey("/a"), shell: shell, home: "/a") === a)
    #expect(stacks.navigator(PhoneStacks.search, shell: shell, home: nil, rooted: true).stack.isEmpty)
    stacks.selected = PhoneStacks.search
    stacks.clear()
    #expect(stacks.all.isEmpty)
    #expect(stacks.existing(PhoneStacks.mainKey("/a")) == nil)
    #expect(stacks.selected == PhoneStacks.home)
}

@MainActor @Test func forgettingEditsLetsAResetGoThrough() {
    let n = Navigator()
    n.start(shell)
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

@MainActor @Test func keepingLiveTabsDropsTheOthersUnlessTheyHoldEdits() {
    let stacks = PhoneStacks { Navigator(rooted: $0) }
    let a = stacks.navigator(PhoneStacks.mainKey("/a"), shell: shell, home: "/a")
    _ = stacks.navigator(PhoneStacks.mainKey("/b"), shell: shell, home: "/b")
    let c = stacks.navigator(PhoneStacks.mainKey("/c"), shell: shell, home: "/c")
    c.setDirty(true, at: 0)
    stacks.keep([PhoneStacks.mainKey("/a")])
    #expect(stacks.existing(PhoneStacks.mainKey("/a")) === a)
    #expect(stacks.existing(PhoneStacks.mainKey("/b")) == nil)
    #expect(stacks.existing(PhoneStacks.mainKey("/c")) === c)
}

@MainActor @Test func aSpaceSwitchStartsTheViewsAfresh() {
    let stacks = PhoneStacks { Navigator(rooted: $0) }
    let g = stacks.generation
    stacks.clear()
    #expect(stacks.generation == g + 1)
}

@MainActor @Test func startingAgainMovesTheRootToTheNewPlace() {
    let n = Navigator()
    n.start(shell)
    n.reset("/s/b", force: true)
    n.start(shell, home: "/s/b")
    n.open("/s/b/x")
    n.truncate(to: 0)
    #expect(n.stack == [Screen(path: "/s/b")])
}
