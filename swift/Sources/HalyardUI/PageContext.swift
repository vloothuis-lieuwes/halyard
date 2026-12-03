import Halyard
import SwiftUI

/// A form the user is asked to fill before a submit.
struct FormRequest: Identifiable {
    let id = UUID()
    let action: Action
    let inputs: [Input]
    let performance: Performance
}

/// A choice of drop targets for the twin of a drop gesture (spec 6.4).
struct TargetRequest: Identifiable {
    let id = UUID()
    let action: Action
    let subject: ID
    let targets: [(id: ID, label: String)]
}

/// What the views of one page share: the session, the resolver, the registry
/// and the requests that need a sheet.
@MainActor @Observable
public final class PageContext {
    public let session: PageSession
    let renderers: Renderers
    let navigate: (String, Bool) -> Void
    var form: FormRequest?
    var targets: TargetRequest?
    var error: String?
    var highlighted: ID?

    @ObservationIgnored private var cache: (position: String, pending: Int, resolver: Resolver?)?

    init(session: PageSession, renderers: Renderers, navigate: @escaping (String, Bool) -> Void) {
        self.session = session
        self.renderers = renderers
        self.navigate = navigate
    }

    /// Opens a page path on top of this one.
    func open(_ path: String) { navigate(path, false) }

    /// The resolver of the shown page, or nil when the page is invalid.
    var resolver: Resolver? {
        guard let page = session.page else { return nil }
        if let cache, cache.position == page.position, cache.pending == session.pending.count {
            return cache.resolver
        }
        let r = try? Resolver(page)
        if r == nil { log.error("invalid page") }
        cache = (page.position, session.pending.count, r)
        return r
    }

    var pageActions: [Action] { resolver?.pageActions() ?? [] }
    func blockActions(_ id: ID) -> [Action] { resolver?.blockActions(id) ?? [] }
    func markupActions(_ id: ID) -> [Action] { resolver?.markupActions(id) ?? [] }
    func fieldActions(_ id: ID, _ field: ID) -> [Action] { resolver?.fieldActions(id, field) ?? [] }

    /// Runs an action: opens it, asks for its target or form, or submits it.
    func perform(_ action: Action, subject: ID? = nil, target: ID? = nil, field: ID? = nil) {
        guard let resolver else { return }
        let subject = subject ?? resolver.page.subject ?? ""
        if isQueryForm(action) {
            // A query form asks for its inputs, then opens a path built from them (spec 6.5.1).
            form = FormRequest(action: action, inputs: action.form ?? [],
                performance: Performance(subject: subject.isEmpty ? nil : subject, target: target))
            return
        }
        if action.kind == "open" {
            if let path = resolver.fill(action, subject: subject, target: target ?? "") { open(path) }
            return
        }
        // This client does not list nav@1 or vocabulary kinds in its caps, so
        // the resolver offers nothing else but submits.
        guard action.kind == "submit" else { return }
        if action.scope.level == "gesture", action.scope.gesture == "drop", target == nil {
            let list = resolver.dropTargets(action.id, subject).map { id in
                (id, resolver.page.markup?.first { $0.id == id }?.name ?? id.string)
            }
            targets = TargetRequest(action: action, subject: subject, targets: list)
            return
        }
        let field = field ?? action.scope.field
        let perf = Performance(subject: subject.isEmpty ? nil : subject, target: target, field: field)
        var inputs = action.form ?? []
        if action.scope.level == "field", let field {
            // A field action sends the new value as `value` (spec 6.7). It starts as the current one.
            let entry = fieldEntry(subject, field)
            let current = JSONValue.string(entry?.value ?? "")
            if inputs.isEmpty {
                inputs = [Input(name: "value", label: entry?.label ?? field.string, type: "text", value: current)]
            } else if let i = inputs.firstIndex(where: { $0.name == "value" && $0.value == nil }) {
                inputs[i].value = current
            }
        }
        if inputs.isEmpty {
            send(action, perf)
        } else {
            form = FormRequest(action: action, inputs: inputs, performance: perf)
        }
    }

    /// Opens the path of a query form with the user's values.
    func openQuery(_ action: Action, _ perf: Performance) {
        guard let resolver else { return }
        switch resolver.query(action, subject: perf.subject ?? "", target: perf.target ?? "", values: perf.values ?? [:]) {
        case .success(let path): open(path)
        case .failure(.required): error = "Fill in the required fields."
        case .failure(.tooLong): error = "The search is too long."
        case .failure(.notOffered): error = "This action is not available."
        }
    }

    func send(_ action: Action, _ perf: Performance) {
        Task {
            do {
                let out = try await session.submit(action, perf)
                // A page that is gone is replaced, so going back does not return to it.
                if out.outcome == "stored", let to = out.to, !to.isEmpty { navigate(to, session.gone != nil) }
            } catch {
                self.error = "The action could not be sent. Try again."
            }
        }
    }

    private func fieldEntry(_ id: ID, _ field: ID) -> Baseline.Field? {
        guard let block = session.page?.blocks.first(where: { $0.id == id }),
            let types = renderers.catalog.propTypes(block.type)
        else { return nil }
        let props = renderers.catalog.decode(.block, block.type, block.props.map(JSONValue.object))?.value ?? [:]
        for (name, type) in types where type == fieldList {
            for entry in props[name].list {
                let f = Baseline.Field(Optional(entry).object)
                if ID(f.field) == field { return f }
            }
        }
        return nil
    }
}
