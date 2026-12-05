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
    /// For a bulk drop: the subjects shown when the zones were listed (spec 6.8).
    var subjects: [ID]? = nil
}

/// A bulk action whose applicable subjects changed since the bar showed it,
/// waiting for the user to confirm again (spec 6.8).
struct BulkConfirm: Identifiable {
    let id = UUID()
    let action: Action
    let subjects: [ID]
    let target: ID?
}

/// An action whose `confirm` question waits for the user's answer (spec 6.1.5).
struct ActionConfirm: Identifiable {
    let id = UUID()
    let action: Action
    let run: () -> Void
}

/// What a page needs from the screen that shows it.
struct ScreenHooks {
    /// The stack to send with a submit, oldest first; nil for a region page (spec 10.2.5).
    var stack: () -> [Screen]? = { nil }
    /// Follows the navigation of an action or outcome. The flag is true when the page is gone.
    var navigate: (Nav, Bool) -> Void
    /// Replaces the whole stack with path, as a shell `nav` entry does.
    var reset: (String) -> Void = { _ in }
    /// Called with every page the session shows.
    var shown: (Page) -> Void = { _ in }
    /// Marks the screen as holding unsaved edits, or not.
    var dirty: (Bool) -> Void = { _ in }
    /// Names the zoom source of the navigation that follows (spec 4.5).
    var move: (MoveID) -> Void = { _ in }
    /// Opens path in the region with id (spec 10.2.3). False when the screen
    /// has no such region; the page then opens path by intent.
    var openRegion: (_ id: String, _ path: String) -> Bool = { _, _ in false }
    /// The shell, whose nav entries may allow a prefetch.
    var shell: () -> Shell? = { nil }
    /// Whether the screen has a region with this id.
    var hasRegion: (String) -> Bool = { _ in false }
    /// The user shows intent to open a path that may be prefetched (spec 10.3).
    var intent: (String) -> Void = { _ in }
    /// The user moved away from a path.
    var leave: (String) -> Void = { _ in }
    /// Set when this screen prefetches rows that are on screen: it sends the
    /// request for one such path, unless the screen's budget is spent.
    var visible: ((String) -> Void)?
    /// False once the screen's budget for rows on screen is spent.
    var visibleLeft: () -> Bool = { true }
}

/// What the views of one page share: the session, the resolver, the registry
/// and the requests that need a sheet.
@MainActor @Observable
public final class PageContext {
    public let session: PageSession
    let renderers: Renderers
    let client: (any SessionClient)?
    let hooks: ScreenHooks
    /// The id of the region the page is in, or nil on a screen. A region page
    /// sends no stack, and the Navigator applies its navigation by region rules.
    let region: String?
    var form: FormRequest?
    var targets: TargetRequest?
    var error: String?
    var highlighted: ID?
    /// An external link waiting for the user to confirm it.
    var external: URL?
    /// Bulk selection (spec 6.8).
    var selecting = false
    /// Set it with `setSelection`, which keeps one group key (spec 6.8).
    private(set) var selection: Set<ID> = []
    var bulkConfirm: BulkConfirm?
    /// The action asking its `confirm` question (spec 6.1.5).
    var actionConfirm: ActionConfirm?

    @ObservationIgnored private var cache: (position: String, held: Bool, pending: Int, resolver: Resolver?, keys: MatchKeys)?

    /// The paths of the shown page that may be prefetched: with the shell's
    /// nav, and from the page's actions alone.
    @ObservationIgnored private var allowed:
        (position: String, pending: Int, shell: Shell?, all: [String: PrefetchLevel], page: [String: PrefetchLevel])?

    private func allowedPaths(_ r: Resolver) -> (all: [String: PrefetchLevel], page: [String: PrefetchLevel]) {
        let shell = hooks.shell()
        let pending = session.pending.count
        if let a = allowed, a.position == r.page.position, a.pending == pending, a.shell == shell {
            return (a.all, a.page)
        }
        let all = r.prefetchPaths(shell), page = r.prefetchPaths()
        allowed = (r.page.position, pending, shell, all, page)
        return (all, page)
    }
    #if os(iOS)
    /// The block rows that report whether they are on screen.
    @ObservationIgnored let rows = RowTracker()
    #endif

    /// The usable match keys of the shown page.
    var keys: MatchKeys {
        _ = resolver
        return cache?.keys ?? MatchKeys(nil)
    }

    init(session: PageSession, renderers: Renderers, client: (any SessionClient)? = nil, region: String? = nil,
        hooks: ScreenHooks)
    {
        self.session = session
        self.renderers = renderers
        self.client = client
        self.region = region
        self.hooks = hooks
    }

    /// For tests and simple hosts: navigation reports the path and whether the page is gone.
    convenience init(session: PageSession, renderers: Renderers, navigate: @escaping (String, Bool) -> Void) {
        self.init(session: session, renderers: renderers, hooks: ScreenHooks(navigate: { n, gone in
            if let to = n.to, !to.isEmpty { navigate(to, gone) }
        }))
    }

    /// Opens a page path on top of this one.
    func open(_ path: String) {
        guard !held else { return }
        hooks.navigate(Nav(to: path), false)
    }

    /// Opens path as the new bottom of the stack.
    func reset(_ path: String) {
        guard validPath(path), !held else { return }
        hooks.reset(path)
    }

    /// The resolver of the shown page, or nil when the page is invalid.
    var resolver: Resolver? {
        guard let page = session.page else { return nil }
        if let cache, cache.position == page.position, cache.held == held, cache.pending == session.pending.count {
            return cache.resolver
        }
        let r = try? Resolver(page)
        if r == nil { log.error("invalid page") }
        cache = (page.position, held, session.pending.count, r, MatchKeys(page))
        return r
    }

    /// True while a held page shows: it offers no actions and ignores input (spec 10.3).
    var held: Bool { session.held != nil }

    /// The resolver for what the page offers, or nil on a held page.
    private var offering: Resolver? { held ? nil : resolver }

    var pageActions: [Action] { offering?.pageActions() ?? [] }
    func blockActions(_ id: ID) -> [Action] { offering?.blockActions(id) ?? [] }
    func markupActions(_ id: ID) -> [Action] { offering?.markupActions(id) ?? [] }
    func fieldActions(_ id: ID, _ field: ID) -> [Action] { offering?.fieldActions(id, field) ?? [] }

    /// The path an action of kind `open` leads to as a screen, when it may be
    /// prefetched. A region opens no screen, so it is not prefetched.
    func prefetchPath(_ action: Action, subject: ID) -> String? {
        guard action.kind == "open", !isQueryForm(action), let r = offering,
            !(action.region.map(hooks.hasRegion) ?? false),
            let path = r.fill(action, subject: subject), path != session.path,
            allowedPaths(r).all[path] != nil
        else { return nil }
        return path
    }

    /// The path of the primary action of block row id, when it may be
    /// prefetched because the row is on screen (spec 10.3).
    func visiblePath(_ id: ID) -> String? {
        guard region == nil, let r = offering, let primary = primaryOpen(blockActions(id)),
            let path = prefetchPath(primary, subject: id)
        else { return nil }
        return allowedPaths(r).page[path] == .visible ? path : nil
    }

    /// Block-level bulk actions (spec 6.8).
    var bulkActions: [Action] { held ? [] : (session.page?.actions ?? []).filter(isBulk) }

    /// The selection in page order.
    var orderedSelection: [ID] {
        (session.page?.blocks ?? []).map(\.id).filter(selection.contains)
    }

    /// The group key of the selection: the key of its first block in page order.
    private var selectionKey: String? {
        guard let resolver else { return nil }
        return orderedSelection.lazy.compactMap { resolver.selectKey($0) }.first
    }

    /// Whether block id may join the selection (spec 6.8): it is selectable
    /// and has the selection's group key.
    func canSelect(_ id: ID) -> Bool {
        guard let key = resolver?.selectKey(id) else { return false }
        if selection.contains(id) { return true }
        return selectionKey.map { $0 == key } ?? true
    }

    /// Sets the selection. Blocks that are not selectable, or whose group key
    /// differs from the selection's, are not added (spec 6.8).
    func setSelection(_ new: Set<ID>) {
        guard let resolver else { selection = []; return }
        let kept = selection.intersection(new)
        var key = (session.page?.blocks ?? []).lazy.filter { kept.contains($0.id) }
            .compactMap { resolver.selectKey($0.id) }.first
        var out = kept
        for b in resolver.page.blocks where new.contains(b.id) && !kept.contains(b.id) {
            guard let k = resolver.selectKey(b.id) else { continue }
            if key == nil { key = k }
            if k == key { out.insert(b.id) }
        }
        selection = out
    }

    /// Drops blocks that left the page, are no longer selectable or now have
    /// another group key. Runs after each frame (spec 6.8).
    func pruneSelection() {
        guard !selection.isEmpty else { return }
        let before = selection
        selection = []
        setSelection(before)
    }

    /// The bulk actions with at least one applicable selected block, with those blocks (spec 6.8).
    var bulkEntries: [(action: Action, subjects: [ID])] {
        offering?.bulkActions(orderedSelection) ?? []
    }

    /// The label of a bulk action: "Label (n of m)" when not every selected block applies.
    func bulkLabel(_ label: String, _ n: Int) -> String {
        n == selection.count ? label : "\(label) (\(n) of \(selection.count))"
    }

    /// Runs a bulk action on its applicable selected blocks. shown is the
    /// set the bar showed; when it changed, the user confirms again (spec 6.8).
    func performBulk(_ action: Action, shown: [ID], confirmed: Bool = false) {
        guard !held, let resolver else { return }
        if !confirmed, let q = action.confirm, !q.isEmpty {
            actionConfirm = ActionConfirm(action: action) { [weak self] in self?.performBulk(action, shown: shown, confirmed: true) }
            return
        }
        let now = resolver.applicableSubjects(action, orderedSelection)
        guard !now.isEmpty else {
            error = "This action no longer applies to the selection."
            return
        }
        if now != shown {
            bulkConfirm = BulkConfirm(action: action, subjects: now, target: nil)
            return
        }
        runBulk(action, now)
    }

    /// Runs a bulk drop on target with the subjects shown for its zone.
    func performBulkDrop(_ action: Action, target: ID, shown: [ID]) {
        guard !held, let resolver else { return }
        let now = resolver.applicableSubjects(action, orderedSelection, target: target)
        guard !now.isEmpty else {
            error = "This action no longer applies to the selection."
            return
        }
        if now != shown {
            bulkConfirm = BulkConfirm(action: action, subjects: now, target: target)
            return
        }
        runBulk(action, now, target: target)
    }

    /// Runs a bulk action the user confirmed after its subjects changed.
    func confirmBulk(_ c: BulkConfirm) {
        runBulk(c.action, c.subjects, target: c.target)
    }

    private func runBulk(_ action: Action, _ subjects: [ID], target: ID? = nil) {
        guard !held, let resolver else { return }
        if isBulkDrop(action), target == nil {
            let list = resolver.dropZones(action.id, subjects).map { z in
                (z.target, bulkLabel(resolver.page.markup?.first { $0.id == z.target }?.name ?? z.target.string,
                    z.subjects.count))
            }
            targets = TargetRequest(action: action, subject: "", targets: list, subjects: subjects)
            return
        }
        let perf = Performance(target: target, subjects: subjects)
        if let inputs = action.form, !inputs.isEmpty {
            form = FormRequest(action: action, inputs: inputs, performance: perf)
        } else {
            send(action, perf)
        }
    }

    /// Runs an action: opens it, asks for its target or form, or submits it.
    /// values are inputs a gesture already chose, such as a drop's `before`.
    func perform(_ action: Action, subject: ID? = nil, target: ID? = nil, field: ID? = nil,
        values: [String: JSONValue] = [:], confirmed: Bool = false)
    {
        guard let resolver = offering else { return }
        let subject = subject ?? resolver.page.subject ?? ""
        if isQueryForm(action) {
            // A query form asks for its inputs, then opens a path built from them (spec 6.5.1).
            form = FormRequest(action: action, inputs: action.form ?? [],
                performance: Performance(subject: subject.isEmpty ? nil : subject, target: target))
            return
        }
        if action.kind == "open" || action.kind == "dismiss" {
            follow(action, resolver, subject: subject, target: target ?? "")
            return
        }
        // This client runs no vocabulary kinds, so the resolver offers no
        // other kind.
        guard action.kind == "submit" else { return }
        if !confirmed, let q = action.confirm, !q.isEmpty {
            // Asked once, before the target or the form (spec 6.1.5).
            actionConfirm = ActionConfirm(action: action) { [weak self] in
                self?.perform(action, subject: subject, target: target, field: field, values: values, confirmed: true)
            }
            return
        }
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
        for i in inputs.indices { if let v = values[inputs[i].name] { inputs[i].value = v } }
        let open = inputs.filter { values[$0.name] == nil }
        if open.isEmpty {
            var p = perf
            if !values.isEmpty { p.values = values }
            send(action, p)
        } else {
            form = FormRequest(action: action, inputs: inputs, performance: perf)
        }
    }

    /// Follows a navigation action (spec 10.1).
    private func follow(_ action: Action, _ resolver: Resolver, subject: ID, target: ID) {
        var to: String?
        if let t = action.to, !t.isEmpty {
            guard let filled = resolver.fill(action, subject: subject, target: target) else { return }
            to = filled
        }
        let dismiss = action.kind == "dismiss"
        var until: String?
        if dismiss, let u = action.until, !u.isEmpty {
            guard let filled = resolver.fillUntil(action, subject: subject, target: target) else { return }
            until = filled
        }
        guard to != nil || dismiss else { return }
        if !dismiss, let id = action.region, !id.isEmpty, let to, hooks.openRegion(id, to) { return }
        // Opening a path from an item with a match key zooms from that item.
        if to != nil, !dismiss, action.intent != "replace",
            let key = keys.blocks[subject] ?? keys.markup[subject]
        {
            hooks.move(moveSourceID(path: session.path, key: key))
        }
        hooks.navigate(Nav(to: to, intent: action.intent, dismiss: dismiss ? true : nil, until: until), false)
    }

    /// Opens the path of a query form with the user's values. A path on the
    /// same page replaces the screen, so a filter bar does not grow the history.
    func openQuery(_ action: Action, _ perf: Performance) {
        guard let resolver = offering else { return }
        switch resolver.query(action, subject: perf.subject ?? "", target: perf.target ?? "", values: perf.values ?? [:]) {
        case .success(let path):
            // A query form with `region` opens its path in the region (spec 10.2.3).
            if let id = action.region, !id.isEmpty, hooks.openRegion(id, path) { return }
            let samePage = base(path) == base(resolver.page.path)
            hooks.navigate(Nav(to: path, intent: samePage ? "replace" : action.intent), false)
        case .failure(.required): error = "Fill in the required fields."
        case .failure(.tooLong): error = "The search is too long."
        case .failure(.notOffered): error = "This action is not available."
        }
    }

    func send(_ action: Action, _ perf: Performance) {
        var perf = perf
        if region == nil { perf.stack = hooks.stack() }
        Task {
            do {
                let out = try await session.submit(action, perf)
                if out.outcome == "stored" {
                    NotificationCenter.default.post(name: .halyardStored, object: nil)
                    if let sent = perf.subjects {
                        // Keep the subjects the server warned about (spec 6.8).
                        let warned = Set((out.warnings ?? []).compactMap(\.subject))
                        selection.subtract(sent.filter { !warned.contains($0) })
                        if selection.isEmpty { selecting = false }
                    }
                    let nav = outcomeNav(out)
                    if !(nav.to ?? "").isEmpty || nav.dismiss == true { hooks.navigate(nav, session.gone != nil) }
                }
            } catch let dropped as SubmitDropped {
                self.error = dropped.reason == .refused
                    ? "Not sent: an earlier change to this item was refused."
                    : "Not sent: an earlier change failed. The page was reloaded."
            } catch SessionError.timedOut {
                self.error = "No answer from the server. The change may or may not be saved; the page was reloaded."
            } catch SessionError.badSubjects {
                self.error = "Select at most \(maxSubjects) items."
            } catch {
                self.error = "The action could not be sent. Try again."
            }
        }
    }

    /// Uploads a file for a `file` input (spec 11.1).
    func upload(_ data: Data, filename: String, mimeType: String) async throws -> String {
        guard let files = client as? any FileClient else { throw URLError(.unsupportedURL) }
        return try await files.upload(data, filename: filename, mimeType: mimeType)
    }

    /// Fetches a file under the server base with the user's credentials.
    func download(_ path: String) async throws -> (data: Data, name: String?) {
        guard let files = client as? any FileClient else { throw URLError(.unsupportedURL) }
        return try await files.download(path)
    }

    /// The blocks of the page a relation input lists (spec 6.5.2).
    func relationChoices(_ source: String, query: String) async throws -> [(id: ID, label: String)] {
        guard let client, let path = relationPath(source, query: query) else { return [] }
        return try await client.page(path).blocks.map { ($0.id, $0.name) }
    }

    /// Asks the user before opening an external address in the browser:
    /// an http(s) URL, or an absolute path on the server's origin. Anything
    /// else is ignored.
    func openExternal(_ href: String) {
        if href.hasPrefix("/") {
            guard validPath(href), let origin = (client as? HalyardClient)?.origin,
                let url = URL(string: origin + href)
            else { return }
            external = url
        } else if let url = URL(string: href), case .external? = linkTarget(url) {
            external = url
        }
    }

    /// Handles a link tapped in Markdown: a relative path navigates, an http(s)
    /// URL waits for the user to confirm, anything else is dropped.
    func openLink(_ url: URL) {
        switch linkTarget(url) {
        case .page(let path): open(path)
        case .external(let u): external = u
        case nil: break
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

/// Where a Markdown link leads.
enum LinkTarget: Equatable {
    case page(String)
    case external(URL)
}

/// A relative path that passes spec 10.1 is a page; an http(s) URL is
/// external. Anything else, such as `javascript:` or `file:`, leads nowhere.
func linkTarget(_ url: URL) -> LinkTarget? {
    switch url.scheme?.lowercased() {
    case nil:
        let path = url.relativeString
        return validPath(path) && !path.contains("#") ? .page(path) : nil
    case "http", "https":
        return url.host?.isEmpty == false ? .external(url) : nil
    default:
        return nil
    }
}

/// The path without its query.
func base(_ path: String) -> String {
    path.firstIndex(of: "?").map { String(path[..<$0]) } ?? path
}

extension Notification.Name {
    /// Posted after every stored outcome, so static region pages fetch again (spec 10.2.5).
    static let halyardStored = Notification.Name("halyard.stored")
}
