/// A transcript from halyard explore -journey. Only fixture responses are used.
public struct Journey: Decodable, Sendable {
    public struct Step: Decodable, Sendable {
        public enum Operation: Sendable {
            case back, menu, refresh, stream
            case perform(ID, Performance, change: String?)
        }

        public let actor: Int
        public let operation: Operation
        public let from, result: String
        public let focus, choice, to: String?

        private enum Keys: String, CodingKey {
            case actor, op, action, subject, target, field, subjects, values, change
            case from, result, focus, choice, to
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: Keys.self)
            actor = try c.decodeIfPresent(Int.self, forKey: .actor) ?? 0
            guard actor >= 0 else {
                throw DecodingError.dataCorruptedError(forKey: .actor, in: c, debugDescription: "Negative actor")
            }
            from = try c.decode(String.self, forKey: .from)
            result = try c.decode(String.self, forKey: .result)
            focus = try c.decodeIfPresent(String.self, forKey: .focus)
            choice = try c.decodeIfPresent(String.self, forKey: .choice)
            to = try c.decodeIfPresent(String.self, forKey: .to)
            switch (try c.decodeIfPresent(String.self, forKey: .op), try c.decodeIfPresent(ID.self, forKey: .action)) {
            case ("back", nil): operation = .back
            case ("menu", nil): operation = .menu
            case ("refresh", nil): operation = .refresh
            case ("stream", nil): operation = .stream
            case (nil, let id?):
                let input = try Performance(subject: c.decodeIfPresent(ID.self, forKey: .subject),
                    target: c.decodeIfPresent(ID.self, forKey: .target),
                    field: c.decodeIfPresent(ID.self, forKey: .field),
                    values: c.decodeIfPresent([String: JSONValue].self, forKey: .values),
                    subjects: c.decodeIfPresent([ID].self, forKey: .subjects))
                operation = .perform(id, input, change: try c.decodeIfPresent(String.self, forKey: .change))
            default:
                throw DecodingError.dataCorruptedError(forKey: .op, in: c, debugDescription: "Expected one operation or action")
            }
        }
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
            let previous = actors[s.actor]
            let stack = previous?.stack ?? [Screen(path: start)]
            let p = event.before
            guard p.path == stack.last?.path, p.path == s.from, previous == nil || previous?.after == p else {
                throw failed("discontinuous page")
            }
            var nav = Nav()
            var sent: Submit?
            var page = p
            switch s.operation {
            case .back: nav.dismiss = true
            case .menu: nav.to = p.menu ?? menu
            case .refresh, .stream: page = event.after
            case .perform(let id, let input, let change):
                let resolver = try Resolver(p)
                guard let a = p.actions?.first(where: { $0.id == id }), resolver.runs(a) else {
                    throw failed("action unavailable")
                }
                let subject = (a.scope.level == "page" ? p.subject : input.subject) ?? ""
                if let ids = input.subjects {
                    guard resolver.applicableSubjects(a, ids, target: input.target ?? "") == ids else { throw failed("bulk subjects") }
                } else if a.scope.gesture == "drop", !resolver.dropTargets(a.id, subject).contains(input.target ?? "") {
                    throw failed("drop target")
                }
                if a.kind == "submit" {
                    guard let answer = event.outcome, ([answer.outcome] + (answer.refused ?? []).map(\.code)).joined(separator: "/") == s.result else { throw failed("answer") }
                    var values = input.values
                    if let change {
                        values = try resolver.changeSubmit(a, form: input.subject ?? "", name: change, value: values?[change]).get().values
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
                    var performance = input
                    performance.values = values
                    performance.stack = stack
                    let result = try await session.submit(a, performance)
                    sent = await fixture.sent
                    nav = needsInput(result).map { Nav(to: $0, intent: "task") } ?? outcomeNav(result)
                    if session.gone != nil && nav.to == nil && nav.dismiss != true { nav.dismiss = true }
                    guard session.pending.isEmpty else { throw failed("pending submit") }
                    page = session.confirmed ?? p
                } else if a.kind == "open", a.formID != nil {
                    nav = Nav(to: try resolver.query(a, values: input.values ?? [:]).get(), intent: a.intent)
                } else {
                    nav = Nav(to: resolver.fill(a, subject: subject, target: input.target ?? ""), intent: a.intent,
                        dismiss: a.kind == "dismiss", until: resolver.fillUntil(a, subject: subject, target: input.target ?? ""))
                }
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
            actors[s.actor] = actual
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
