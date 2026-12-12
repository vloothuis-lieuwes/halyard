import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private func props(_ input: String, format: String? = nil) -> Baseline.InputV1 {
    var p: Props = ["name": .string("x"), "input": .string(input)]
    if let format { p["format"] = .string(format) }
    return Baseline.InputV1(p)
}

@Test func onlyTextAndLongtextFormatsMayBeReplaced() {
    #expect(inputKey("text", nil) == "text")
    #expect(inputKey("longtext", nil) == "longtext")
    #expect(inputKey("longtext", "markdown") == "longtext/markdown")
    #expect(inputKey("longtext", "x-acme") == "longtext/x-acme")
    #expect(inputKey("acme.color", nil) == "acme.color")
    for (t, f) in [("choice", nil), ("relation", nil), ("file", nil), ("boolean", nil), ("date", nil), ("number", nil),
                   ("multichoice", nil), ("longtext", "html"), ("longtext", "x-"), ("text", "markdown"), ("acme.color", "markdown")] as [(String, String?)] {
        #expect(inputKey(t, f) == nil, "\(t) \(f ?? "")")
    }
}

@MainActor @Test func controlsAreFoundByFormatWithFallbacks() {
    var r = Renderers()
    r.input("longtext", format: "markdown") { _ in EmptyView() }
    #expect(r.inputFor(props("longtext", format: "markdown")) != nil)
    // Plain longtext and an unregistered app format keep the core control.
    #expect(r.inputFor(props("longtext")) == nil)
    #expect(r.inputFor(props("longtext", format: "x-acme")) == nil)
    #expect(r.inputFor(props("text")) == nil)
    #expect(r.inputFor(props("choice")) == nil)
    r.input("longtext") { _ in EmptyView() }
    #expect(r.inputFor(props("longtext")) != nil)
    #expect(r.inputFor(props("longtext", format: "x-acme")) != nil)
    #expect(r.inputFor(props("longtext", format: "unknown")) != nil)
    #expect(r.caps.isEmpty)
}

@MainActor @Test func suggestFollowsTheCoreRules() async {
    let entries = [SuggestEntry(trigger: "@", source: "/pick/mention")]
    var asked: [String] = []
    let s = InputSuggest(entries: entries) { source, q in
        asked.append(source + "?" + q)
        return (0..<80).map { SuggestChoice(value: "v\($0)", label: "L\($0)", insert: "i\($0)") }
    }
    #expect(s.query("Hi @al") == SuggestQuery(trigger: "@", query: "al", start: 3))
    #expect(s.query("Hi al") == nil)
    let got = await s.choices(SuggestQuery(trigger: "@", query: "", start: 3))
    #expect(got?.count == 50)
    #expect(asked == ["/pick/mention?"])
    // A cancelled query answers nil and fetches nothing.
    let t = Task { await s.choices(SuggestQuery(trigger: "@", query: "b", start: 3)) }
    t.cancel()
    #expect(await t.value == nil)
    #expect(asked.count == 1)
}

private actor Keeper: SessionClient {
    let page: Page
    var submits: [Submit] = []
    init(_ page: Page) { self.page = page }
    func page(_ path: String) async throws -> Page { page }
    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return Outcome(outcome: "stored")
    }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

@MainActor @Test func aRegisteredControlKeepsOnLeavingAndIgnoresALoad() async throws {
    let client = Keeper(autosavePage())
    let session = PageSession(client: client, path: "/task")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers()) { _, _ in }
    let block = session.page!.blocks[0]
    let control = makeInputControl(c, block: block, input: FormInput(block)!, form: "f", autosave: true) { $0 }
    #expect(control.value.wrappedValue == "Fix")
    // The editor loading the shown text is not an edit.
    control.value.wrappedValue = "Fix"
    #expect(c.typed[block.id] == nil)
    control.focusChanged(true)
    control.value.wrappedValue = "Draft"
    #expect(control.dropDraft())
    #expect(control.value.wrappedValue == "Fix")
    control.value.wrappedValue = "Fix it"
    control.focusChanged(false)
    for _ in 0..<500 where await client.submits.isEmpty { try await Task.sleep(for: .milliseconds(2)) }
    #expect(await client.submits.map(\.values) == [["title": .string("Fix it")]])
    #expect(control.suggest == nil && control.preview == nil)
}

@MainActor @Test func aReadOnlyControlChangesNothing() async throws {
    let client = Keeper(autosavePage())
    let session = PageSession(client: client, path: "/task")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers()) { _, _ in }
    let block = session.page!.blocks[0]
    let control = makeInputControl(c, block: block, input: FormInput(block)!, form: "f", autosave: true, readonly: true) { $0 }
    #expect(control.readonly)
    control.focusChanged(true)
    control.value.wrappedValue = "Draft"
    #expect(c.typed[block.id] == nil)
    #expect(control.value.wrappedValue == "Fix")
    #expect(!control.dropDraft())
    control.focusChanged(false)
    control.keep()
    try await Task.sleep(for: .milliseconds(50))
    #expect(await client.submits.isEmpty)
}
