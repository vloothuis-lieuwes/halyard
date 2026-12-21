import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

/// A client that answers submits with a fixed outcome and records them.
private actor StubClient: SessionClient {
    var page: Page
    var outcome = Outcome(outcome: "stored")
    var gone = false
    private(set) var submits: [Submit] = []

    init(_ page: Page) { self.page = page }

    func set(outcome: Outcome, gone: Bool) {
        self.outcome = outcome
        self.gone = gone
    }

    func page(_ path: String) async throws -> Page {
        if gone { throw ProblemError(status: 404, problem: Problem(code: "not_found")) }
        return page
    }

    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return outcome
    }

    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

private func board() -> Page {
    var p = Page(path: "/board", title: "Board", position: "1")
    var a = Block(id: "A", type: "halyard.entry@1", label: "Alpha",
        props: ["fields": .array([.object(["field": .string("owner"), "label": .string("Owner"), "value": .string("Ann")])])])
    a.class = "c"
    let q = Block(id: "in:q", type: "halyard.input@1", label: "Query", props: ["name": .string("q"), "required": .bool(true)])
    let ro = Block(id: "in:ro", type: "halyard.input@1", label: "Mode", props: ["name": .string("mode"), "value": .string("all"), "readonly": .bool(true)])
    p.blocks = [a, q, ro]
    var form = Markup(id: "find", kind: "halyard.form@1", label: "Find")
    form.start = "in:q"
    form.end = "in:ro"
    form.v = ["q": "7"]
    var todo = Markup(id: "todo", kind: "halyard.section@1", label: "To do")
    todo.start = "A"
    todo.end = "A"
    p.markup = [todo, Markup(id: "done", kind: "halyard.section@1", label: "Done"), form]
    let open = Action(id: "open", kind: "open", label: "Open", scope: Scope(level: "block"), to: "/item/{id}")
    let move = Action(id: "move", kind: "submit", label: "Move",
        scope: Scope(level: "gesture", target: .object(["kind": .string("halyard.section@1")]), gesture: "drop"))
    let owner = Action(id: "owner", kind: "submit", label: "Owner", scope: Scope(level: "field", field: "owner"))
    let edit = Action(id: "edit", kind: "open", label: "Edit", scope: Scope(level: "field", field: "title"), to: "/e")
    var delete = Action(id: "delete", kind: "submit", label: "Delete", scope: Scope(level: "page"))
    delete.to = "/board"
    let markupScope = Scope(level: "markup", target: .string("find"))
    var search = Action(id: "search", kind: "open", label: "Search", scope: markupScope, to: "/search")
    search.form = "find"
    var save = Action(id: "save", kind: "submit", label: "Save", scope: markupScope)
    save.form = "find"
    save.touches = ["q"]
    save.weight = "main"
    p.actions = [open, move, owner, edit, delete, search, save]
    p.classes = ["c": BlockClass(edit: ["owner"], drop: ["*"])]
    return p
}

@MainActor
private func context(_ client: StubClient) async throws -> (PageContext, () -> [(String, Bool)]) {
    var opened: [(String, Bool)] = []
    let session = PageSession(client: client, path: "/board")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers()) { opened.append(($0, $1)) }
    return (c, { opened })
}

@MainActor private func action(_ c: PageContext, _ id: ID) throws -> Action {
    try #require(c.session.page?.actions?.first { $0.id == id })
}

@MainActor @Test func navigationOpensTheFilledPath() async throws {
    let (c, opened) = try await context(StubClient(board()))
    c.perform(try action(c, "open"), subject: "A")
    #expect(opened().map(\.0) == ["/item/A"])
}

@MainActor @Test func aDropTwinAsksForItsTargets() async throws {
    let client = StubClient(board())
    let (c, _) = try await context(client)
    c.perform(try action(c, "move"), subject: "A")
    #expect(c.targets?.targets.map(\.label) == ["To do", "Done"])
    c.perform(try action(c, "move"), subject: "A", target: "done")
    try await until { await client.submits.first != nil }
    #expect(await client.submits.first?.target == "done")
}

@MainActor @Test func fieldActionsNeedEditForEveryKind() async throws {
    let (c, _) = try await context(StubClient(board()))
    #expect(c.fieldActions("A", "owner").map(\.id) == ["owner"])
    #expect(c.fieldActions("A", "title").isEmpty)
}

@MainActor @Test func aFormSubmitSendsItsValues() async throws {
    let client = StubClient(board())
    let (c, _) = try await context(client)
    #expect(c.formActions("find").map(\.id) == ["search", "save"])
    c.submitMain("find")
    #expect(c.error != nil)
    c.error = nil
    c.setTyped("in:q", .string("bug"))
    c.setTyped("in:ro", .string("mine"))
    c.submitMain("find")
    try await until { c.typed.isEmpty }
    let sent = try #require(await client.submits.first)
    #expect(sent.subject == "find")
    #expect(sent.values == ["q": .string("bug"), "mode": .string("all")])
    #expect(sent.preconditions == ["q": "7"])
    #expect(c.typed.isEmpty)
}

@MainActor @Test func aPageFormActionSendsItsFormWithTheFormAsSubject() async throws {
    var p = board()
    // Only the page-scoped action names the form: it is the form's one action.
    p.actions = p.actions?.filter { $0.id != "search" && $0.id != "save" }
    var send = Action(id: "send", kind: "submit", label: "Send", scope: Scope(level: "page"))
    send.form = "find"
    send.touches = ["q"]
    // Scoped to the form without `form`: a plain markup action.
    let plain = Action(id: "plain", kind: "submit", label: "Plain", scope: Scope(level: "markup", target: .string("find")))
    p.actions? += [send, plain]
    let client = StubClient(p)
    let (c, _) = try await context(client)
    #expect(c.pageActions.map(\.id).contains("send"))
    #expect(c.formActions("find").map(\.id) == ["send"])
    #expect(c.markupActions("find").map(\.id) == ["plain"])
    c.setTyped("in:q", .string("bug"))
    // Enter runs the form's only action, wherever it is drawn.
    c.submitMain("find")
    try await until { await client.submits.first != nil }
    let sent = try #require(await client.submits.first)
    #expect(sent.action == "send")
    #expect(sent.subject == "find")
    #expect(sent.values == ["q": .string("bug"), "mode": .string("all")])
    #expect(sent.preconditions == ["q": "7"])
}

@MainActor @Test func needsInputOpensATask() async throws {
    let client = StubClient(board())
    var out = Outcome(outcome: "refused", refused: [Problem(code: "needs_input", detail: "Why?")])
    out.to = "/why"
    await client.set(outcome: out, gone: false)
    var navs: [Nav] = []
    let session = PageSession(client: client, path: "/board")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers(), hooks: ScreenHooks(navigate: { n, _ in navs.append(n) }))
    c.perform(try action(c, "move"), subject: "A", target: "done")
    try await until { !navs.isEmpty }
    #expect(navs == [Nav(to: "/why", intent: "task")])
    #expect(c.session.problems.isEmpty)
    #expect(c.error == nil)
}

@MainActor @Test func anOutcomeThatEndsItsPageReplacesIt() async throws {
    let client = StubClient(board())
    let (c, opened) = try await context(client)
    var out = Outcome(outcome: "stored")
    out.to = "/board"
    await client.set(outcome: out, gone: true)
    c.perform(try action(c, "delete"))
    try await until { c.session.gone != nil && !opened().isEmpty }
    #expect(c.session.gone?.code == "not_found")
    #expect(opened().first?.0 == "/board")
    #expect(opened().first?.1 == true)
    #expect(c.error == nil)
}

@Test func datesAreDays() {
    #expect(day(date("2026-02-28")!) == "2026-02-28")
    #expect(date("28-02") == nil)
    #expect(humanize("dueDate") == "Due date")
    #expect(describe(.array([.string("a"), .bool(true), .number(2)])) == "a, Yes, 2")
}

@MainActor @Test func aQueryFormOpensItsPath() async throws {
    let client = StubClient(board())
    let (c, opened) = try await context(client)
    c.perform(try action(c, "search"), subject: "find")
    #expect(c.error != nil)
    c.setTyped("in:q", .string("a b"))
    c.perform(try action(c, "search"), subject: "find")
    #expect(opened().map(\.0) == ["/search?q=a%20b&mode=all"])
    #expect(await client.submits.isEmpty)
}

@MainActor @Test func aLensOpensAQueryWithItsOwnValues() async throws {
    var page = board()
    let markupScope = Scope(level: "markup", target: .string("find"))
    var filter = Action(id: "filter", kind: "open", label: "Filter", scope: markupScope, to: "/board")
    filter.form = "find"
    page.actions?.append(filter)
    let client = StubClient(page)
    var navs: [Nav] = []
    let session = PageSession(client: client, path: "/board")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers(), hooks: ScreenHooks(navigate: { n, _ in navs.append(n) }))
    let lens = LensItem(page: page, props: (), root: TreeNode(), context: c)
    // Typed values do not count: the lens gives its own.
    c.setTyped("in:q", .string("typed"))
    lens.query(try action(c, "search"), values: ["q": .string("a b"), "mode": .string("mine")])
    lens.query(try action(c, "filter"), values: ["q": .string("x")])
    #expect(navs == [Nav(to: "/search?q=a%20b&mode=all"), Nav(to: "/board?q=x&mode=all", intent: "replace")])
    lens.query(try action(c, "filter"), values: ["q": .null])
    #expect(navs.count == 2)
    #expect(c.error != nil)
    c.error = nil
    lens.query(try action(c, "save"), values: ["q": .string("x")])
    #expect(navs.count == 2)
    #expect(c.error != nil)
    #expect(await client.submits.isEmpty)
}

@MainActor @Test func aLensDropsTheSelectionOnAZone() async throws {
    var page = board()
    var b = Block(id: "B", type: "halyard.entry@1", label: "Beta")
    b.class = "d"
    page.blocks.append(b)
    var bulk = Action(id: "bulk", kind: "submit", label: "Move",
        scope: Scope(level: "gesture", target: .object(["kind": .string("halyard.section@1")]), gesture: "drop"))
    bulk.many = true
    page.actions?.append(bulk)
    page.classes?["c"] = BlockClass(drop: ["*"])
    page.classes?["d"] = BlockClass(drop: ["todo"])
    let client = StubClient(page)
    let (c, _) = try await context(client)
    let lens = LensItem(page: page, props: (), root: TreeNode(), context: c)
    #expect(lens.bulkDropZones(for: "A").isEmpty)
    c.setSelection(["A", "B"])
    #expect(lens.bulkDropZones(for: "A").map(\.target) == ["todo", "done"])
    #expect(lens.bulkDropZones(for: "A").map(\.subjects) == [["A", "B"], ["A"]])
    #expect(lens.bulkDrop("A", on: "done"))
    try await until { await client.submits.first != nil }
    let s = await client.submits.first
    #expect(s?.target == "done")
    #expect(s?.subjects == ["A"])
}

@MainActor @Test func aFormLabelThatRepeatsThePageTitleGetsNoHeader() async throws {
    var p = board()
    p.title = "Find"
    let (c, _) = try await context(StubClient(p))
    let form = try #require(p.markup?.first { $0.id == "find" })
    #expect(c.repeatsTitle(form))
    var spaced = form
    spaced.label = " Find "
    #expect(c.repeatsTitle(spaced))
    var other = form
    other.label = "Search"
    #expect(!c.repeatsTitle(other))
    let section = try #require(p.markup?.first { $0.id == "todo" })
    var titled = section
    titled.label = "Find"
    #expect(!c.repeatsTitle(titled))

    // A form with an action of its own keeps its header for the menu.
    p.actions?.append(Action(id: "close", kind: "dismiss", label: "Close", scope: Scope(level: "markup", target: .string("find"))))
    let (d, _) = try await context(StubClient(p))
    #expect(!d.repeatsTitle(form))
}

/// Waits until condition holds, for at most about five seconds, instead of a fixed sleep a busy runner may outlast.
@MainActor private func until(_ condition: () async -> Bool) async throws {
    for _ in 0..<2500 {
        if await condition() { return }
        try await Task.sleep(for: .milliseconds(2))
    }
    Issue.record("condition not met")
}

private struct MoveFixture: Decodable {
    struct Step: Decodable { let action, subject, target: ID }
    struct Case: Decodable {
        let name, lane, detail: String
        let answer: Outcome
    }
    let page: Page
    let step: Step
    let cases: [Case]
}

@MainActor @Test func differentialMoves() async throws {
    let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../../spec/client-moves.json")
    let fixture = try JSONDecoder().decode(MoveFixture.self, from: Data(contentsOf: source))
    var rows: [[String]] = []
    for scenario in fixture.cases {
        let client = StubClient(fixture.page)
        await client.set(outcome: scenario.answer, gone: false)
        let (c, _) = try await context(client)
        let step = fixture.step
        let move = try action(c, step.action)
        c.perform(move, subject: step.subject)
        let target = try #require(c.targets?.targets.first { $0.id == step.target })
        c.perform(move, subject: step.subject, target: target.id)
        try await until { await client.submits.count == 1 && c.session.pending.isEmpty }
        let sent = try #require(await client.submits.first)
        let lane = try #require(c.session.page?.markup?.first { $0.start == sent.subject })
        let detail = c.session.problems.first?.detail ?? ""
        let label = try #require(c.session.page?.blocks.first?.label)
        let expected = scenario.answer.frame?.page?.blocks.first?.label ?? fixture.page.blocks[0].label
        let row = [scenario.name, sent.path, sent.position, sent.action.string, sent.subject?.string ?? "",
                   sent.target?.string ?? "", lane.id.string, detail, label]
        rows.append(row)
        #expect(row == [scenario.name, fixture.page.path, fixture.page.position, step.action.string, step.subject.string,
                        step.target.string, scenario.lane, scenario.detail, expected])
    }
    if let dir = ProcessInfo.processInfo.environment["HALYARD_DIFF_DIR"] {
        try JSONEncoder().encode(rows).write(to: URL(fileURLWithPath: dir).appendingPathComponent("swift.json"))
    }
}

@MainActor @Test func portableJourney() async throws {
    let path = ProcessInfo.processInfo.environment["HALYARD_JOURNEY"]
    let source = path.map { URL(fileURLWithPath: $0) } ?? URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().appendingPathComponent("../../../spec/client-journey.json")
    let journey = try JSONDecoder().decode(Journey.self, from: Data(contentsOf: source))
    var saved = Set<String>()
    try await journey.replay { event in
        if let sent = event.submit {
            let focus = try #require(event.step.focus)
            #expect(saved.insert(focus).inserted)
            let task = try #require(event.after.blocks.first { $0.id.string == focus })
            #expect(task.label == sent.values?["title"]?.stringValue)
        }
    }
    #expect(saved.count == 2)
    #if os(macOS)
    try await renderJourney(journey)
    #endif
}

#if os(macOS)
import SwiftUI
import AppKit

@MainActor private func renderJourney(_ journey: Journey) async throws {
    _ = NSApplication.shared
    var stack = [Screen(path: journey.start)]
    for event in journey.events {
        let client = StubClient(event.before)
        if let answer = event.outcome { await client.set(outcome: answer, gone: false) }
        let session = PageSession(client: client, path: event.before.path)
        defer { session.close() }
        _ = try await session.load()
        let context = PageContext(session: session, renderers: Renderers(),
            hooks: ScreenHooks(stack: { stack }, navigate: { nav, _ in
                stack = navigate(stack, nav, home: journey.home)
            }))
        let host = NSHostingView(rootView: PageContent(page: event.before).environment(context))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 720, height: 640),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { window.close() }
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        window.displayIfNeeded()
        func titleInput(_ view: NSView) -> NSTextField? {
            if let field = view as? NSTextField, field.isEditable { return field }
            for child in view.subviews {
                if let field = titleInput(child) { return field }
            }
            return nil
        }
        if let sent = event.submit {
            try await until { titleInput(host) != nil }
            let input = try #require(titleInput(host))
            #expect(input.bounds.height > 0)
            #expect(window.makeFirstResponder(input))
            guard case .perform(_, let performance, _) = event.step.operation else {
                Issue.record("Expected a form action")
                return
            }
            let title = try #require(performance.values?["title"]?.stringValue)
            let editor = try #require(input.currentEditor())
            editor.string = title
            NotificationCenter.default.post(name: NSControl.textDidChangeNotification, object: input)
            context.submitMain("form:new")
            try await until { await client.submits.count == 1 && session.pending.isEmpty && stack == event.stack }
            #expect(await client.submits == [sent])
        } else {
            context.perform(try action(context, "new"))
        }
        #expect(stack == event.stack)
    }
}
#endif

@MainActor @Test func portableRefusal() async throws {
    let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appendingPathComponent("../../../spec/client-refusal.json")
    let journey = try JSONDecoder().decode(Journey.self, from: Data(contentsOf: source))
    var labels: [String] = []
    try await journey.replay { labels.append($0.after.blocks[0].label ?? "") }
    #expect(labels == ["Alpha", "Alpha saved", "Alpha corrected"])
}

@MainActor @Test func portableApp() async throws {
    guard let path = ProcessInfo.processInfo.environment["HALYARD_APP_JOURNEY"] else { return }
    let journey = try JSONDecoder().decode(Journey.self, from: Data(contentsOf: URL(fileURLWithPath: path)))
    try await journey.replay { _ in }
}

@MainActor @Test func aFormActionPresentationHidesAFormAction() async throws {
    var p = board()
    p.actions?.removeAll { $0.id == "search" }
    if let i = p.actions?.firstIndex(where: { $0.id == "save" }) { p.actions?[i].props = ["test.hide": .bool(true)] }
    let client = StubClient(p)
    let session = PageSession(client: client, path: "/board")
    try await session.load()
    var r = Renderers()
    r.formActionPresentation = { _, draft in draft["q"] == .string("show") ? [] : ["save"] }
    let c = PageContext(session: session, renderers: r) { _, _ in }
    let save = try #require(p.actions?.first { $0.id == "save" })
    #expect(!c.markupActions("find").contains { $0.id == "save" })
    c.setTyped("in:q", .string("bug"))
    #expect(await c.submit(save, subject: nil, target: nil, field: nil, values: [:]) == nil)
    c.submitMain("find")
    c.perform(save)
    try await Task.sleep(for: .milliseconds(100))
    #expect(await client.submits.isEmpty)
    c.setTyped("in:q", .string("show"))
    #expect(c.markupActions("find").contains { $0.id == "save" })
    var refusal = Problem(code: "invalid")
    refusal.path = "/values/q"
    var refused = Outcome(outcome: "refused")
    refused.refused = [refusal]
    await client.set(outcome: refused, gone: false)
    c.submitMain("find")
    for _ in 0..<100 where session.problems.isEmpty { try await Task.sleep(for: .milliseconds(20)) }
    #expect(await client.submits.count == 1)
    c.setTyped("in:q", .string("bug"))
    #expect(c.markupActions("find").contains { $0.id == "save" })
}

@MainActor @Test func aFormActionPresentationHidesAPageScopedAction() async throws {
    var p = board()
    p.actions?.removeAll { $0.id == "search" }
    let i = try #require(p.actions?.firstIndex { $0.id == "save" })
    p.actions?[i].props = ["test.hide": .bool(true)]
    p.actions?[i].scope = Scope(level: "page")
    let session = PageSession(client: StubClient(p), path: "/board")
    try await session.load()
    var r = Renderers()
    r.formActionPresentation = { _, draft in draft["q"] == .string("show") ? [] : ["save"] }
    let c = PageContext(session: session, renderers: r) { _, _ in }
    #expect(!c.pageActions.contains { $0.id == "save" })
    c.setTyped("in:q", .string("show"))
    #expect(c.pageActions.contains { $0.id == "save" })
}
