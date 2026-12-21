/// A transcript from halyard explore -journey. Only fixture responses are used.
public struct Journey: Decodable, Sendable {
    public struct Step: Decodable, Sendable {
        public let actor: Int?
        public let op: String?
        public let action, subject, target, field: ID?
        public let subjects: [ID]?
        public let values: [String: JSONValue]?
        public let change: String?
        public let from, result: String
        public let focus, choice, to: String?
    }

    public struct Interaction: Decodable, Sendable {
        public let step: Step
        public let before, after: Page
        public let submit: Submit?
        public let outcome: Outcome?
        public let stack: [Screen]
    }

    public let version: Int
    public let seed, home, start: String
    public let menu: String?
    public let events: [Interaction]

    public enum Failure: Error {
        case unsupportedVersion(Int)
        case divergence(seed: String, step: Int, reason: String)
    }

    /// The property runs once per settled step. Throw to stop replay.
    @MainActor public func replay(_ check: (Interaction) async throws -> Void) async throws {
        guard version == 1 else { throw Failure.unsupportedVersion(version) }
        var actors: [Int: Interaction] = [:]
        for (index, event) in events.enumerated() {
            func failed(_ reason: String) -> Failure {
                .divergence(seed: seed, step: index + 1, reason: reason)
            }
            let s = event.step
            let previous = actors[s.actor ?? 0]
            let stack = previous?.stack ?? [Screen(path: start)]
            let p = event.before
            guard p.path == stack.last?.path, p.path == s.from, previous == nil || previous?.after == p else {
                throw failed("discontinuous page")
            }
            var nav = Nav()
            var sent: Submit?
            var page = p
            switch s.op {
            case "back": nav.dismiss = true
            case "menu": nav.to = p.menu ?? menu
            case "refresh", "stream": page = event.after
            case nil:
                let resolver = try Resolver(p)
                guard let a = p.actions?.first(where: { $0.id == s.action }), resolver.runs(a) else {
                    throw failed("action unavailable")
                }
                let subject = (a.scope.level == "page" ? p.subject : s.subject) ?? ""
                if let ids = s.subjects {
                    guard resolver.applicableSubjects(a, ids, target: s.target ?? "") == ids else { throw failed("bulk subjects") }
                } else if a.scope.gesture == "drop", !resolver.dropTargets(a.id, subject).contains(s.target ?? "") {
                    throw failed("drop target")
                }
                if a.kind == "submit" {
                    guard let answer = event.outcome, ([answer.outcome] + (answer.refused ?? []).map(\.code)).joined(separator: "/") == s.result else { throw failed("answer") }
                    var values = s.values
                    if let change = s.change {
                        values = try resolver.changeSubmit(a, form: s.subject ?? "", name: change, value: values?[change]).get().values
                    } else if let id = a.formID {
                        guard resolver.formActions(id).contains(a) else { throw failed("form action") }
                        guard let inputs = resolver.form(id) else { throw failed("form") }
                        var fields: [String: JSONValue] = [:]
                        for input in inputs {
                            guard let vs = queryValues(input.type, input.value(values?[input.name])),
                                !input.required || !vs.isEmpty else { throw failed(input.name) }
                            fields[input.name] = submitValue(input.type, vs)
                        }
                        values = fields
                    }
                    let fixture = JourneyClient(event, answer)
                    let session = PageSession(client: fixture, path: p.path)
                    defer { session.close() }
                    _ = try await session.load()
                    let result = try await session.submit(a, Performance(subject: s.subject, target: s.target,
                        field: s.field, values: values, subjects: s.subjects, stack: stack))
                    sent = await fixture.sent
                    nav = needsInput(result).map { Nav(to: $0, intent: "task") } ?? outcomeNav(result)
                    if session.gone != nil && nav.to == nil && nav.dismiss != true { nav.dismiss = true }
                    guard session.pending.isEmpty else { throw failed("pending submit") }
                    page = session.confirmed ?? p
                } else if a.kind == "open", a.formID != nil {
                    nav = Nav(to: try resolver.query(a, values: s.values ?? [:]).get(), intent: a.intent)
                } else {
                    nav = Nav(to: resolver.fill(a, subject: subject, target: s.target ?? ""), intent: a.intent,
                        dismiss: a.kind == "dismiss", until: resolver.fillUntil(a, subject: subject, target: s.target ?? ""))
                }
            default: throw failed("unknown operation")
            }
            guard event.outcome != nil || s.result == "navigate",
                (event.outcome?.focus?.string ?? "") == (s.focus ?? ""),
                (event.outcome?.to ?? "") == (s.to ?? ""),
                (event.outcome?.choice?.value ?? "") == (s.choice ?? "") else { throw failed("observations") }
            guard sent == event.submit, (sent == nil) == (event.outcome == nil) else { throw failed("submit") }
            let next = navigate(stack, nav, home: home)
            guard next == event.stack, next.last?.path == event.after.path else { throw failed("navigation") }
            if nav.to?.isEmpty == false || nav.dismiss == true { page = event.after }
            guard page == event.after else { throw failed("settled page") }
            let actual = Interaction(step: s, before: p, after: page, submit: sent, outcome: event.outcome, stack: next)
            actors[s.actor ?? 0] = actual
            try await check(actual)
        }
    }
}

private actor JourneyClient: SessionClient {
    let event: Journey.Interaction
    let answer: Outcome
    private(set) var sent: Submit?

    init(_ event: Journey.Interaction, _ answer: Outcome) {
        self.event = event
        self.answer = answer
    }

    func page(_ path: String) async throws -> Page { sent == nil ? event.before : event.after }

    func submit(_ s: Submit) async throws -> Outcome {
        sent = s
        return answer
    }

    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}
