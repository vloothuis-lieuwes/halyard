import Foundation
import Testing

@testable import Halyard

let repository = URL(filePath: #filePath).appending(path: "../../../../").standardized

struct VectorCase: Sendable, CustomTestStringConvertible {
    let file: String
    let name: String
    let input: [String: JSONValue]

    var testDescription: String { "\(file): \(name)" }

    func get<T: Decodable>(_ key: String, as type: T.Type = T.self) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONEncoder().encode(input[key] ?? .null))
    }

    func text(_ key: String) -> String { input[key]?.stringValue ?? "" }
    func id(_ key: String) -> ID { ID(text(key)) }
}

func vectors() -> [VectorCase] {
    let dir = repository.appending(path: "spec/vectors")
    let files = (try! FileManager.default.contentsOfDirectory(atPath: dir.path)).filter { $0.hasSuffix(".json") }
    return files.sorted().flatMap { file in
        let doc = try! JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: dir.appending(path: file)))
        return (doc.objectValue?["cases"]?.arrayValue ?? []).map { c in
            VectorCase(file: file, name: c.objectValue?["name"]?.stringValue ?? "", input: c.objectValue ?? [:])
        }
    }
}

private func treeJSON(_ n: TreeNode) -> JSONValue {
    .array(n.children.map { c in
        if let b = c.block { .string(b.id.string) } else { .object(["m": .string(c.markup!.id.string), "c": treeJSON(c)]) }
    })
}

private func ids(_ list: [ID]) -> JSONValue { .array(list.map { .string($0.string) }) }

private func run(_ c: VectorCase) throws -> JSONValue {
    func page(_ key: String = "page") throws -> Page { try c.get(key) }
    func resolver() throws -> Resolver {
        try Resolver(page(), catalog: catalog(), caps: Caps.parse(c.input["caps"] == nil ? "" : c.text("caps")) ?? [])
    }
    func catalog() throws -> Catalog { try Catalog(c.input["manifests"] == nil ? [] : c.get("manifests")) }
    func action() throws -> Action { try #require(page().actions?.first { $0.id == c.id("action") }) }
    func options() throws -> OptimisticOptions { try OptimisticOptions(types: catalog().propTypes) }
    switch c.text("op") {
    case "tree": return treeJSON(try tree(page()))
    case "validate": return try validate(page()).map { .string($0.code.rawValue) } ?? .null
    case "outline": return .string(try outline(page()))
    case "page_actions": return ids(try resolver().pageActions().map(\.id))
    case "markup_actions": return ids(try resolver().markupActions(c.id("id")).map(\.id))
    case "form_inputs": return ids(try resolver().formInputs(c.id("id")).map(\.id))
    case "form_actions": return ids(try resolver().formActions(c.id("id")).map(\.id))
    case "form_enter": return try resolver().enterAction(c.id("id")).map { .string($0.id.string) } ?? .null
    case "block_actions": return ids(try resolver().blockActions(c.id("id")).map(\.id))
    case "mark_actions": return ids(try resolver().markActions(c.id("id")).map(\.id))
    case "marks":
        let b = try page().blocks.first { $0.id == c.id("id") }
        return .array(b.map(marks)?.map { m in
            var o: [String: JSONValue] = [
                "id": .string(m.id.string), "start": .number(Double(m.start)), "end": .number(Double(m.end)),
                "label": .string(m.label),
            ]
            if let cls = m.class { o["class"] = .string(cls.string) }
            return .object(o)
        } ?? [])
    case "field_actions": return ids(try resolver().fieldActions(c.id("id"), c.id("field")).map(\.id))
    case "drop_targets": return ids(try resolver().dropTargets(c.id("action"), c.id("id")))
    case "preconditions": return .of(try resolver().preconditions(action(), subject: c.id("id")))
    case "fill":
        return try resolver().fill(action(), subject: c.id("subject"), target: c.id("target")).map { .string($0) } ?? .null
    case "apply_frame":
        switch try applyFrame(page(), c.get("frame")) {
        case .page(let p): return .of(p)
        case .reload: return .string("reload")
        case .gone: return .string("gone")
        }
    case "diff":
        let old = try page()
        let new = try page("new")
        let f = c.input["edit"]?.boolValue == true ? diffEdit(old, new) : diff(old, new)
        if f.page != nil { return .object(["kind": .string("page")]) }
        guard case .page(let got) = applyFrame(old, f) else {
            Issue.record("the frame does not apply")
            return .null
        }
        #expect(JSONValue.of(got).canonical == JSONValue.of(new).canonical, "applying the diff")
        if let raw = f.edit {
            let e = try JSONDecoder().decode(Edit.self, from: JSONEncoder().encode(raw))
            return .object([
                "kind": .string("edit"),
                "ops": .of(e.ops ?? []),
                "blocks": ids(e.blocks?.map(\.id) ?? []),
                "markup": ids(e.markup?.map(\.id) ?? []),
                "classes": ids((e.classes.map { Array($0.keys) } ?? []).sorted { $0.string < $1.string }),
            ])
        }
        return .object([
            "kind": .string("patch"),
            "blocks": ids(f.patch?.blocks?.map(\.id) ?? []),
            "markup": ids(f.patch?.markup?.map(\.id) ?? []),
            "classes": ids((f.patch?.classes.map { Array($0.keys) } ?? []).sorted { $0.string < $1.string }),
        ])
    case "move": return .of(try optimisticMove(page(), c.id("id"), c.id("target")))
    case "set":
        return .of(try optimisticSet(page(), types: catalog().propTypes, c.id("id"), c.id("field"), c.text("value")))
    case "flatten":
        var p = try page()
        let flat = flatten(try tree(p))
        p.blocks = flat.blocks
        p.markup = flat.markup
        return .of(p)
    case "optimistic": return try optimistic(page(), c.get("submit"), options()).map { .of($0) } ?? .null
    case "display": return .of(try display(page(), c.get("pending"), options()))
    case "decode":
        let kind = try #require(Kind(rawValue: c.text("kind")))
        return try catalog().decode(kind, c.text("type"), c.input["props"]).map { .of($0) } ?? .null
    case "caps": return Caps.parse(c.text("caps")).map { .array($0.map { .string($0) }) } ?? .null
    case "format_caps": return .string(Caps.format(try c.get("names")))
    case "caps_hash": return .string(Caps.hash(try c.get("names")))
    case "caps_value":
        switch Caps.value(c.text("caps")) {
        case .list(let names)?: return .object(["kind": .string("list"), "names": .array(names.map { .string($0) })])
        case .token(let t)?: return .object(["kind": .string("token"), "token": .string(t)])
        case nil: return .null
        }
    case "decor":
        let caps = Set(Caps.parse(c.text("caps")) ?? [])
        if c.text("kind") == "page" {
            return .of(try pageDecorFor(catalog(), renders: { caps.contains($0) },
                c.input["decor"] == nil ? nil : c.get("decor")))
        }
        let kind = try #require(Kind(rawValue: c.text("kind")))
        return .of(try decorFor(catalog(), renders: { caps.contains($0) }, kind, c.text("type"),
            c.input["decor"] == nil ? nil : c.get("decor")))
    case "sse":
        var parser = SSEParser()
        let chunks: [String] = try c.get("chunks")
        return .of(try chunks.flatMap { try parser.push($0) })
    case "sse_bytes":
        var parser = SSEParser()
        let chunks: [String] = try c.get("chunks_b64")
        return .of(try chunks.flatMap { try parser.push(Array(try #require(Data(base64Encoded: $0)))) })
    case "query":
        let values: [String: JSONValue] = c.input["values"]?.objectValue ?? [:]
        switch try resolver().query(action(), values: values) {
        case .success(let path): return .string(path)
        case .failure(.notOffered): return .null
        case .failure(let f): return .string(f.rawValue)
        }
    case "commit":
        let r = try resolver()
        guard let a = r.autosaveAction(c.id("id")) else { return .null }
        switch r.changeSubmit(a, form: c.id("id"), name: c.text("input"), value: c.input["kept"], effective: c.input["effective"]) {
        case .success(let ch):
            return .object(["action": .string(a.id.string), "values": .object(ch.values), "preconditions": .of(ch.preconditions)])
        case .failure(.notOffered): return .null
        case .failure(let f): return .string(f.rawValue)
        }
    case "parse_query":
        return .array(parseQuery(c.text("path")).map { .array([.string($0.name), .string($0.value)]) })
    case "fill_until":
        return try resolver().fillUntil(action(), subject: c.id("subject"), target: c.id("target")).map { .string($0) } ?? .null
    case "navigate":
        return .of(navigate(try c.get("stack"), try c.get("nav"), home: c.text("home")))
    case "screens": return .of(screens(try c.get("submit")))
    case "nav_fallback_outcome": return .of(navFallbackOutcome(try c.get("item")))
    case "nav_fallback_action": return try navFallbackAction(c.get("item")).map { .of($0) } ?? .null
    case "prefetch_paths":
        return .object(try resolver().prefetchPaths().mapValues { .string($0.rawValue) })
    case "menu_entries":
        return .array(try resolver().menuEntries().map {
            .object(["id": .string($0.id.string), "label": .string($0.label), "path": .string($0.path)])
        })
    case "menu_main": return ids(try resolver().mainEntries().map(\.id))
    case "menu_keys": return .object(try resolver().menuKeys().mapValues { .string($0) })
    case "current_entry": return try resolver().currentEntry(path: c.text("path")).map { .string($0.id.string) } ?? .null
    case "menu_too_many_main": return .bool(try resolver().tooManyMainEntries())
    case "menu_of": return menuOf(try c.get("shell"), try page()).map { .string($0) } ?? .null
    case "regions_of":
        let shell: Shell? = c.input["shell"].flatMap { $0 == .null ? nil : $0 } == nil ? nil : try c.get("shell")
        let p: Page? = c.input["page"].flatMap { $0 == .null ? nil : $0 } == nil ? nil : try page()
        return .of(regionsOf(p, shell))
    case "region_open":
        let stacks: RegionStacks = c.input["stacks"].flatMap { $0 == .null ? nil : $0 } == nil ? [:] : try c.get("stacks")
        return try regionOpen(c.get("regions"), stacks, from: c.input["from"]?.stringValue, c.get("open"), depth: c.input["from_depth"].flatMap { if case .number(let d) = $0 { Int(d) } else { nil } }).map { .of($0) } ?? .null
    case "region_in_place":
        let stacks: RegionStacks = c.input["stacks"].flatMap { $0 == .null ? nil : $0 } == nil ? [:] : try c.get("stacks")
        return try regionInPlace(c.get("regions"), stacks, from: c.text("from"), to: c.text("to"), depth: c.input["from_depth"].flatMap { if case .number(let d) = $0 { Int(d) } else { nil } }).map { .of($0) } ?? .null
    case "menu_open":
        let stacks: RegionStacks = c.input["stacks"].flatMap { $0 == .null ? nil : $0 } == nil ? [:] : try c.get("stacks")
        let a: Action = try c.get("action")
        let entry = MenuEntry(id: "e", label: a.label, path: c.text("path"), action: a)
        return menuOpen(try c.get("regions"), stacks, entry, task: c.input["task"] == .bool(true)).map { .of($0) } ?? .null
    case "menu_stack":
        let a: Action = try c.get("action")
        return .of(menuStack(try c.get("stack"), MenuEntry(id: "e", label: a.label, path: c.text("path"), action: a)))
    case "region_navigate":
        let got = regionNavigate(c.input["rule"]?.stringValue, try c.get("stack"), try c.get("nav"))
        return .object(["stack": .of(got.stack), "close": .bool(got.close)])
    case "region_keep":
        let stacks: RegionStacks = c.input["stacks"].flatMap { $0 == .null ? nil : $0 } == nil ? [:] : try c.get("stacks")
        return .of(regionKeep(try c.get("before"), try c.get("after"), stacks))
    case "search_path":
        return searchPath(try c.get("shell"), query: c.text("text")).map { .string($0) } ?? .null
    case "search_results":
        return .of(try resolver().searchResults())
    case "relation_path":
        return relationPath(c.input["source"]?.stringValue, query: c.text("text")).map { .string($0) } ?? .null
    case "create_entries":
        let create: [CreateEntryInput] = try c.get("create")
        return .of(createEntries(create.map { ($0.label, $0.to) }, query: c.text("text")))
    case "suggest_entries":
        return .of(suggestEntries(try c.get("suggest")))
    case "suggest_query":
        let caret: Int = try c.get("caret")
        return suggestQuery(suggestEntries(try c.get("suggest")), text: c.text("text"), caret: caret).map { .of($0) } ?? .null
    case "suggest_choices":
        return .of(suggestChoices(try page()))
    case "check":
        switch check(try page(), try c.get("submit")) {
        case .action(let a): return .object(["action": .string(a.id.string)])
        case .problem(let p):
            var o: [String: JSONValue] = ["code": .string(p.code)]
            if let s = p.subject { o["subject"] = .string(s.string) }
            if let path = p.path { o["path"] = .string(path) }
            return .object(o)
        }
    case "select_key": return try resolver().selectKey(c.id("id")).map { .string($0) } ?? .null
    case "bulk_actions":
        return .array(try resolver().bulkActions(c.get("ids")).map {
            .object(["action": .string($0.action.id.string), "subjects": ids($0.subjects)])
        })
    case "drop_zones":
        return .array(try resolver().dropZones(c.id("action"), c.get("ids")).map {
            .object(["target": .string($0.target.string), "subjects": ids($0.subjects)])
        })
    case "caps_fallback": return .of(capsFallbackPage(try page(), Caps.parse(c.text("caps")) ?? []))
    case "caps_fallback_shell": return .of(capsFallbackShell(try c.get("shell"), Caps.parse(c.text("caps")) ?? []))
    case "refresh_preconditions":
        return .of(refreshPreconditions(try c.get("submit"), try c.get("answers")) ?? [:])
    case "pair":
        let got = pair(try page(), try page("new"), same: c.input["same"]?.boolValue == true)
        return .array(got.map { .array([.string($0.old.string), .string($0.new.string)]) })
    case "field_raw":
        switch parseRaw(kind: c.text("kind"), raw: c.text("raw"), currency: c.text("currency")) {
        case .none: return .null
        case .malformed: return .string("malformed")
        case .value(let v):
            return .object(["kind": .string(v.kind), "raw": .string(v.raw), "currency": .string(v.currency)])
        }
    case "facts":
        let (facts, problems) = readFacts(try page())
        return .object([
            "facts": .array(facts.map { f in
                .object([
                    "label": .string(f.label), "value": .string(f.value), "kind": .string(f.kind),
                    "raw": .string(f.raw), "currency": .string(f.currency), "tone": .string(f.tone.rawValue),
                    "action": .string(f.action?.string ?? ""),
                ])
            }),
            "problems": .of(problems),
        ])
    case "stream_status":
        return .string(StreamAnswer(status: Int(c.input["status"]?.numberValue ?? 0)).rawValue)
    default:
        Issue.record("unknown op \(c.text("op"))")
        return .null
    }
}

/// Ops that only a server runs. The Swift package is a client.
let serverOnlyOps: Set<String> = ["fallback", "caps_snap"]

/// Scale vectors run in ScaleTests.swift, with their timing.
@Test(arguments: vectors().filter { !serverOnlyOps.contains($0.text("op")) && $0.text("op") != "scale" })
func vector(_ c: VectorCase) throws {
    let got = try run(c)
    let want = c.input["expect"] ?? .null
    #expect(got.canonical == want.canonical, "got \(got.text)\nwant \(want.text)")
}

@Test func baselineManifestMatchesSpec() throws {
    let spec = try Data(contentsOf: repository.appending(path: "spec/manifests/halyard.json"))
    #expect(JSONValue.of(try JSONDecoder().decode(Manifest.self, from: spec)).canonical == JSONValue.of(Baseline.manifest).canonical)
}

@Test func idsCompareByBytes() {
    #expect(ID("\u{e9}") != ID("e\u{301}"))
    var p = Page(path: "/p", title: "P", position: "1")
    p.blocks = [Block(id: "\u{e9}", type: "halyard.entry@1"), Block(id: "e\u{301}", type: "halyard.entry@1")]
    #expect(validate(p) == nil)
}

@Test func deepDataIsRefused() {
    let deep = Data((String(repeating: "[", count: 100_000)).utf8)
    #expect(throws: DataError.tooDeep) { try decodeJSON(JSONValue.self, from: deep) }
    var p = Page(path: "/p", title: "P", position: "1")
    p.markup = (0..<10_000).map { i in
        var m = Markup(id: ID("m\(i)"), kind: "halyard.section@1")
        m.parent = i == 0 ? nil : ID("m\(i - 1)")
        return m
    }
    #expect(validate(p)?.code == .tooDeep)
}

@Test(.timeLimit(.minutes(1))) func structDefaultsDoNotRecurse() throws {
    let json = #"""
        {"halyardManifest": 1, "vocabulary": "x",
         "structs": {"s": {"members": {"a": {"type": "s", "default": {}}, "b": {"type": "s", "default": {}}}}},
         "blocks": {"t@1": {"props": {"p": {"type": "s", "default": {}}}}}}
        """#
    let m = try JSONDecoder().decode(Manifest.self, from: Data(json.utf8))
    #expect(decodeProps(m, .block, "x.t@1", nil)?.value == [:])
}

@Test func streamStartMayHaveAByteOrderMark() throws {
    var parser = SSEParser()
    #expect(try parser.push("\u{FEFF}event: frame\ndata: {\"position\": \"a\"}\n\n").map(\.position) == ["a"])
}

@Test func generatedTypesDecode() throws {
    let props: Props = [
        "owner": .string("ann"), "tone": .string("warning"), "count": .number(3),
        "span": .object(["start": .string("2026-01-01")]),
        "tags": .array([.string("b"), .string("z")]),
        "facts": .array([.object(["label": .string("L"), "value": .string("v")])]),
    ]
    let card = try #require(Demo.CardV1.decode(props))
    #expect(card.owner == "ann" && card.tone == .warning && card.count == 3 && card.ratio == 0.5)
    #expect(card.span?.start == "2026-01-01" && card.span?.end == "")
    #expect(card.tags == [.b])
    #expect(card.facts == [Baseline.Field(["label": .string("L"), "value": .string("v")])])
    #expect(Demo.CardV1.decode(["tone": .string("warning")]) == nil)
    #expect(Demo.CardV1.decode(["owner": .string("x")])?.tone == .neutral)
    #expect(Demo.LaneV1.decode(nil)?.count == -1)
}

@Test func bulkSubjectPreconditionsRefresh() throws {
    var s = Submit(path: "/b", position: "p1", action: "close")
    s.subjects = ["A", "B"]
    s.subjectPreconditions = ["A": ["status": "1"], "B": ["status": "1"]]
    var earlier = Submit(path: "/b", position: "p1", action: "close")
    earlier.subjects = ["A"]
    var block = Block(id: "A", type: "entry@1")
    block.v = ["status": "2"]
    var frame = Frame(position: "p2")
    frame.patch = Patch(blocks: [block])
    var outcome = Outcome(outcome: "stored")
    outcome.frame = frame
    let got = refreshSubjectPreconditions(s, [OwnAnswer(submit: earlier, touches: ["status"], outcome: outcome)])
    #expect(got == ["A": ["status": "2"], "B": ["status": "1"]])
}

private struct CreateEntryInput: Decodable {
    var label: String
    var to: String
}

@Test func factTextCleansSeparatorsAndCountsCodePoints() {
    #expect(cleanFactText("a\u{2028}b\u{2029}c\u{85}d") == ("a b c d", false))
    let flags = String(repeating: "\u{1F1F3}\u{1F1F1}", count: 200)
    let (clean, cut) = cleanFactText(flags)
    #expect(cut && clean.unicodeScalars.count == FactLimits.maxText)
}
