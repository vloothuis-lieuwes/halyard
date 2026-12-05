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
    p.blocks = [a]
    var todo = Markup(id: "todo", kind: "halyard.section@1", label: "To do")
    todo.start = "A"
    todo.end = "A"
    p.markup = [todo, Markup(id: "done", kind: "halyard.section@1", label: "Done")]
    let open = Action(id: "open", kind: "open", label: "Open", scope: Scope(level: "block"), to: "/item/{id}")
    let move = Action(id: "move", kind: "submit", label: "Move", scope: Scope(level: "gesture", gesture: "drop"))
    let owner = Action(id: "owner", kind: "submit", label: "Owner", scope: Scope(level: "field", field: "owner"))
    var choose = Action(id: "choose", kind: "submit", label: "Choose", scope: Scope(level: "field", field: "owner"))
    choose.form = [Input(name: "value", label: "Owner", type: "choice", choices: [Choice(value: "Bo", label: "Bo")])]
    var delete = Action(id: "delete", kind: "submit", label: "Delete", scope: Scope(level: "page"))
    delete.to = "/board"
    var search = Action(id: "search", kind: "open", label: "Search", scope: Scope(level: "page"), to: "/search")
    search.form = [Input(name: "q", label: "Query", type: "text", required: true)]
    p.actions = [open, move, owner, choose, delete, search]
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
    try await Task.sleep(for: .milliseconds(50))
    #expect(await client.submits.first?.target == "done")
}

@MainActor @Test func fieldActionsStartFromTheCurrentValue() async throws {
    let (c, _) = try await context(StubClient(board()))
    c.perform(try action(c, "owner"), subject: "A", field: "owner")
    #expect(c.form?.inputs.map(\.name) == ["value"])
    #expect(c.form?.inputs.first?.value == .string("Ann"))
    c.perform(try action(c, "choose"), subject: "A", field: "owner")
    #expect(c.form?.inputs.first?.type == "choice")
    #expect(c.form?.inputs.first?.value == .string("Ann"))
}

@MainActor @Test func anOutcomeThatEndsItsPageReplacesIt() async throws {
    let client = StubClient(board())
    let (c, opened) = try await context(client)
    var out = Outcome(outcome: "stored")
    out.to = "/board"
    await client.set(outcome: out, gone: true)
    c.perform(try action(c, "delete"))
    try await Task.sleep(for: .milliseconds(100))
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
    c.perform(try action(c, "search"))
    let request = try #require(c.form)
    c.openQuery(request.action, Performance(values: ["q": .string("a b")]))
    #expect(opened().map(\.0) == ["/search?q=a%20b"])
    c.openQuery(request.action, Performance())
    #expect(c.error != nil)
    #expect(await client.submits.isEmpty)
}

@MainActor @Test func aLensDropsTheSelectionOnAZone() async throws {
    var page = board()
    var b = Block(id: "B", type: "halyard.entry@1", label: "Beta")
    b.class = "d"
    page.blocks.append(b)
    var bulk = Action(id: "bulk", kind: "submit", label: "Move", scope: Scope(level: "gesture", gesture: "drop"))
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
    try await Task.sleep(for: .milliseconds(50))
    let s = await client.submits.first
    #expect(s?.target == "done")
    #expect(s?.subjects == ["A"])
}
