import Halyard
import SwiftUI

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
@MainActor
struct ActionConfirm: Identifiable {
    let id = UUID()
    let action: Action
    private let yes: () -> Void
    private let no: () -> Void
    private let answered = Answered()

    init(action: Action, run: @escaping () -> Void, cancel: @escaping () -> Void = {}) {
        self.action = action
        yes = run
        no = cancel
    }

    /// Runs the action, unless the question was already answered.
    func run() { if answered.take() { yes() } }
    /// Gives up the action, unless the question was already answered.
    func cancel() { if answered.take() { no() } }

    private final class Answered {
        private var done = false
        func take() -> Bool {
            defer { done = true }
            return !done
        }
    }
}

/// A block that gets focus back after an overlay page closed (spec 10.2.3).
struct ReturnFocus: Equatable {
    let block: ID
    let token: Int
}

/// What a page needs from the screen that shows it.
struct ScreenHooks {
    /// The stack to send with a submit, oldest first; nil for a region page (spec 10.2.5).
    var stack: () -> [Screen]? = { nil }
    /// Follows the navigation of an action or outcome. The flag is true when the page is gone.
    var navigate: (Nav, Bool) -> Void
    /// Follows the navigation of an outcome that names a created item
    /// (spec 6.5.2); nil where a page offers no create.
    var navigateChoice: ((Nav, Bool, Choice) -> Void)? = nil
    /// Opens a create entry of a relation input as a task (spec 6.5.2); nil
    /// where a page offers no create, such as a region page.
    var openCreate: ((ID, String) -> Void)? = nil
    /// The new item of a create waiting for this screen's input.
    var choice: () -> DeliveredChoice? = { nil }
    /// This screen took its waiting choice.
    var tookChoice: () -> Void = {}
    /// Replaces the whole stack with path, as a menu entry does.
    var reset: (String) -> Void = { _ in }
    /// Called with every page the session shows.
    var shown: (Page) -> Void = { _ in }
    /// Marks the screen as holding unsaved edits, or not.
    var dirty: (Bool) -> Void = { _ in }
    /// Names the zoom source of the navigation that follows (spec 4.5).
    var move: (MoveID) -> Void = { _ in }
    /// Opens path in the region with id (spec 10.2.3), by the action with
    /// that id on that block, or nil for a query form. False when the screen
    /// has no such region; the page then opens path by intent.
    var openRegion: (_ id: String, _ path: String, _ by: (action: ID, block: ID)?) -> Bool = { _, _, _ in false }
    /// The opener whose control gets focus back after the user closed an
    /// overlay page (spec 10.2.3).
    var focusReturn: () -> FocusReturn? = { nil }
    /// Updates this region page in place with path, the same page with
    /// another query (spec 10.2.3). False when it is not in place, or this
    /// is not a region page.
    var inPlace: (_ path: String) -> Bool = { _ in false }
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
    /// What the user typed, per input block id (spec 6.5). A frame does not overwrite it.
    private(set) var typed: [ID: JSONValue] = [:]
    /// Input blocks whose file is being uploaded.
    var uploading: Set<ID> = []
    /// Labels of chosen relation values, per input block id.
    var relationLabels: [ID: String] = [:]
    /// Markdown inputs that show their preview.
    var preview: Set<ID> = []
    var targets: TargetRequest?
    var error: String?
    /// What the client itself has to tell, such as what was copied.
    var note: Note?
    /// Since when each action of a vocabulary kind is as it is (spec 6.1.4).
    @ObservationIgnored private var settled = Settled()
    /// The clock of `settled`. Tests replace it.
    @ObservationIgnored var now: () -> Date = Date.init
    var highlighted: ID?
    /// The block that gets focus back after an overlay page it opened closed
    /// (spec 10.2.3). The list scrolls to it and VoiceOver moves to it.
    private(set) var returning: ReturnFocus?
    /// An external link waiting for the user to confirm it.
    var external: URL?
    /// Bulk selection (spec 6.8).
    var selecting = false
    /// Set it with `setSelection`, which keeps one group key (spec 6.8).
    private(set) var selection: Set<ID> = []
    var bulkConfirm: BulkConfirm?
    /// Images of server paths by size and path, loading or loaded.
    @ObservationIgnored private var images: [String: Task<LoadedImage?, Never>] = [:]
    /// The bytes of the pixels in images.
    @ObservationIgnored private var imageBytes = 0
    /// The places for images that load, shared by all screens.
    private static let loading = Turns(LiveImages.parallel)
    /// How many SVG images in a row ran out of time.
    @ObservationIgnored private var slowSVG = 0
    /// The action asking its `confirm` question (spec 6.1.5). A question
    /// that another takes the place of is cancelled.
    var actionConfirm: ActionConfirm? {
        didSet { if let old = oldValue, let new = actionConfirm, old.id != new.id { old.cancel() } }
    }
    /// The autosave state of each input block (spec 6.5.4).
    private(set) var auto = Autosave()
    /// The input block that has keyboard focus, if any.
    @ObservationIgnored var focusedInput: ID?
    /// Changes of autosave actions waiting for their answer.
    @ObservationIgnored private var changing = 0
    /// Submits sent through perform whose outcome is not handled yet. A page
    /// gone meanwhile is dismissed only once it is 0 (spec 10.1).
    private(set) var delivering = 0
    /// How long a change waits before its input says it is being saved (spec 6.5.4).
    @ObservationIgnored var slowAfter: Duration = .seconds(2)
    /// The position of the page whose fact problems are in the log, so each
    /// page logs them once.
    @ObservationIgnored var factsLogged: String?

    @ObservationIgnored private var cache: (position: String, held: Bool, pending: Int, resolver: Resolver?, keys: MatchKeys)?

    /// The paths of the shown page that may be prefetched, from its own
    /// actions (spec 10.3).
    @ObservationIgnored private var allowed: (position: String, pending: Int, paths: [String: PrefetchLevel])?

    private func allowedPaths(_ r: Resolver) -> [String: PrefetchLevel] {
        let pending = session.pending.count
        if let a = allowed, a.position == r.page.position, a.pending == pending { return a.paths }
        let paths = r.prefetchPaths()
        allowed = (r.page.position, pending, paths)
        return paths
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

    /// The client's own texts, set by the view from the environment (spec 10).
    var strings = UIStrings.en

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
        let r = try? Resolver(page, catalog: renderers.catalog, caps: Array(renderers.actions.keys), idle: renderers.idle(page))
        settled.note(page, now: now())
        if r == nil { log.error("invalid page") }
        cache = (page.position, held, session.pending.count, r, MatchKeys(page))
        return r
    }

    /// True while a held page shows: it offers no actions and ignores input (spec 10.3).
    var held: Bool { session.held != nil }

    /// The resolver for what the page offers, or nil on a held page.
    private var offering: Resolver? { held ? nil : resolver }

    /// The page actions, a form's autosave action left out: it has no
    /// control (spec 6.5.4).
    var pageActions: [Action] { offering.map { r in r.pageActions().filter { !isAutosave($0, r) && !formActionHidden($0) } } ?? [] }
    /// The page actions for the toolbar: those the page's lens does not draw itself.
    var toolbarActions: [Action] {
        guard let page = session.page else { return pageActions }
        let claimed = renderers.claimed(page)
        return claimed.isEmpty ? pageActions : pageActions.filter { !claimed.contains($0.id) }
    }
    func blockActions(_ id: ID) -> [Action] {
        (offering?.blockActions(id) ?? []).filter { !formActionHidden($0) }
    }
    /// Whether the view of block id draws its controls itself, so nothing
    /// around the block offers its actions or marks (`Renderers.block`).
    func ownsControls(_ id: ID) -> Bool {
        guard !renderers.ownControls.isEmpty else { return false }
        return session.page?.blocks.first { $0.id == id }.map(renderers.ownsControls) ?? false
    }
    /// The actions offered around block id, by its row or its lens.
    func rowActions(_ id: ID) -> [Action] {
        let all = blockActions(id)
        return all.isEmpty || ownsControls(id) ? [] : all
    }
    /// The marks offered around block id, by its row or its lens.
    func rowMarks(_ id: ID) -> [Mark] {
        let all = marks(id)
        return all.isEmpty || ownsControls(id) ? [] : all
    }
    /// The markup actions of id, a form's autosave action left out (spec 6.5.4).
    func markupActions(_ id: ID) -> [Action] {
        offering.map { r in r.markupActions(id).filter { !isAutosave($0, r) && !formActionHidden($0) } } ?? []
    }

    /// Whether a local rule hides form action a for the current draft. A
    /// form with a refused value shows all its actions.
    func formActionHidden(_ a: Action) -> Bool {
        guard let present = renderers.formActionPresentation, let form = a.formID, let r = resolver else { return false }
        let actions = r.formActions(form)
        guard actions.allSatisfy({ $0.kind == "submit" }), autosaveAction(form) == nil, let fields = r.form(form) else { return false }
        let paths = fields.map { "/values/" + $0.name.replacing("~", with: "~0").replacing("/", with: "~1") }
        if session.problems.contains(where: { p in
            guard let path = p.path, p.subject == nil || p.subject == form else { return false }
            return paths.contains { path == $0 || path.hasPrefix($0 + "/") }
        }) { return false }
        for action in actions {
            guard let props = action.props else { continue }
            var draft: [String: JSONValue] = [:]
            for field in fields { draft[field.name] = typed[field.id] ?? field.initial }
            if let hidden = present(props, draft) { return hidden.contains(a.id.string) }
        }
        return false
    }

    /// Whether a is the autosave action of the form it names (spec 6.5.4).
    private func isAutosave(_ a: Action, _ r: Resolver) -> Bool {
        a.formID.map { r.autosaveAction($0)?.id == a.id } ?? false
    }
    func fieldActions(_ id: ID, _ field: ID) -> [Action] { offering?.fieldActions(id, field) ?? [] }
    func markActions(_ id: ID) -> [Action] { offering?.markActions(id) ?? [] }
    /// The kept marks of block id on the page (spec 3.1).
    func marks(_ id: ID) -> [Mark] { session.page?.blocks.first { $0.id == id }.map(Halyard.marks) ?? [] }

    /// The path an action of kind `open` leads to as a screen, when it may be
    /// prefetched. A region opens no screen, so it is not prefetched.
    func prefetchPath(_ action: Action, subject: ID) -> String? {
        guard action.kind == "open", let r = offering, !action.isQueryForm,
            !(action.region.map(hooks.hasRegion) ?? false),
            let path = r.fill(action, subject: subject), path != session.path,
            allowedPaths(r)[path] != nil
        else { return nil }
        return path
    }

    /// The path of the primary action of block row id, when it may be
    /// prefetched because the row is on screen (spec 10.3).
    func visiblePath(_ id: ID) -> String? {
        guard region == nil, let r = offering, let primary = primaryOpen(rowActions(id)),
            let path = prefetchPath(primary, subject: id)
        else { return nil }
        return allowedPaths(r)[path] == .visible ? path : nil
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

    /// Gives focus back to the block of f's opener when that opener is an
    /// action on this page and the block is still on it (spec 10.2.3, focus
    /// after a close). It is highlighted for a moment, as an outcome's focus is.
    func returnFocus(_ f: FocusReturn?) {
        guard let f, case .action(_, let block, let page) = f.opener, page.region == region,
            samePage(page.path, session.path), let shown = session.page,
            shown.blocks.contains(where: { $0.id == block }) || shown.markup?.contains(where: { $0.id == block }) == true
        else { return }
        returning = ReturnFocus(block: block, token: f.token)
        highlighted = block
        Task { [weak self] in
            try? await Task.sleep(for: .seconds(1.5))
            if self?.returning?.token == f.token { self?.returning = nil }
            if self?.highlighted == block { self?.highlighted = nil }
        }
    }

    /// The bulk actions with at least one applicable selected block, with those blocks (spec 6.8).
    var bulkEntries: [(action: Action, subjects: [ID])] {
        offering?.bulkActions(orderedSelection) ?? []
    }

    /// The label of a bulk action: "Label (n of m)" when not every selected block applies.
    func bulkLabel(_ label: String, _ n: Int) -> String {
        n == selection.count ? label : strings.partOf(label, n, selection.count)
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
            error = strings(.noLongerApplies)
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
            error = strings(.noLongerApplies)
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
                (z.target, bulkLabel(resolver.page.markup?.first { $0.id == z.target }?.name ?? strings(.item),
                    z.subjects.count))
            }
            targets = TargetRequest(action: action, subject: "", targets: list, subjects: subjects)
            return
        }
        send(action, Performance(target: target, subjects: subjects))
    }

    /// Sets what the user typed in input block id.
    func setTyped(_ id: ID, _ v: JSONValue) {
        typed[id] = v
        if let r = offering, let form = r.formOf(id), r.autosaveAction(form) != nil {
            // The draft's tokens are those of the page it started on (spec 6.5.4).
            auto.edit(id, read: session.read())
        }
        updateDirty()
    }

    /// Marks the screen dirty while a typed value is unsaved: any typed
    /// value of a form that sends on a button, and a draft of an autosave
    /// input that is not kept or whose change failed (spec 6.5.4).
    private func updateDirty() {
        let r = offering
        let on = typed.keys.contains { id in
            guard let r, let form = r.formOf(id), r.autosaveAction(form) != nil else { return true }
            return auto.unsaved(id)
        }
        hooks.dirty(on)
    }

    /// An autosave input that became readonly loses its draft and its problem (spec 6.5.4).
    func dropReadonlyDrafts() {
        guard let r = offering else { return }
        for id in auto.inputs.keys where typed[id] != nil || auto[id].status == .error {
            guard let form = r.formOf(id), let b = r.formInputs(form).first(where: { $0.id == id }),
                FormInput(b)?.readonly == true else { continue }
            typed[id] = nil
            auto.readonly(id)
        }
        updateDirty()
    }

    /// The form's actions of form id, wherever they are drawn (spec 6.5).
    func formActions(_ id: ID) -> [Action] { offering?.formActions(id) ?? [] }

    /// The autosave action of form id, which has no button (spec 6.5.4).
    func autosaveAction(_ form: ID) -> Action? { offering?.autosaveAction(form) }

    /// Whether input block id is in a form with an autosave action.
    func autosaves(_ id: ID) -> Bool {
        guard let r = offering, let form = r.formOf(id) else { return false }
        return r.autosaveAction(form) != nil
    }

    /// Whether the page ignores an outcome's `focus`: an autosave change is
    /// answered while an input has focus (spec 6.5.4).
    var ignoresFocus: Bool { changing > 0 && focusedInput != nil }

    /// Escape in input block id: drops its draft when it has one that is not
    /// kept (spec 6.5.4). Returns whether it did.
    @discardableResult
    func dropDraft(_ id: ID) -> Bool {
        guard autosaves(id), auto.drop(id, hasDraft: typed[id] != nil) else { return false }
        typed[id] = nil
        updateDirty()
        return true
    }

    /// The user keeps input block id of an autosave form (spec 6.5.4): its
    /// draft is sent as one change when it was edited since its last keep
    /// and differs from its effective value.
    func keep(_ id: ID) {
        guard let r = offering, let form = r.formOf(id), let action = r.autosaveAction(form),
            let input = r.form(form)?.first(where: { $0.id == id })
        else { return }
        switch auto.keep(id, form: form, draft: typed[id], resolver: r, strings: strings) {
        case .nothing:
            break
        case .clearDraft:
            typed[id] = nil
        case .send(let values):
            let value = values[input.name] ?? .null
            var perf = Performance(subject: form, values: values, read: auto[id].read)
            if region == nil { perf.stack = hooks.stack() }
            if let waiting = auto.sending(id, value) {
                let wait = slowAfter
                Task {
                    try? await Task.sleep(for: wait)
                    auto.slow(id, waiting: waiting)
                }
            }
            changing += 1
            Task { await sendChange(action, id, input.name, perf, value) }
        }
        updateDirty()
    }

    /// Sends one change of an autosave action and shows what came of it at its input (spec 6.5.4).
    private func sendChange(_ action: Action, _ id: ID, _ name: String, _ perf: Performance, _ value: JSONValue) async {
        var out: Outcome?
        var failure = strings(.notSent)
        do {
            out = try await session.submit(action, perf)
        } catch let dropped as SubmitDropped {
            failure = dropped.reason == .refused ? strings(.earlierRefused) : strings(.earlierFailed)
        } catch SessionError.timedOut {
            failure = strings(.noAnswer)
        } catch {}
        // A stored change does not pull the user out of the next input (spec 6.5.4).
        if focusedInput != nil { _ = session.takeFocus() }
        changing -= 1
        let effect = auto.finish(id, name: name, value: value, outcome: out, failure: failure, draft: typed[id])
        if effect.clearDraft { typed[id] = nil }
        if out?.outcome == "stored" { NotificationCenter.default.post(name: .halyardStored, object: nil) }
        if let to = effect.openTask, session.gone == nil { hooks.navigate(Nav(to: to, intent: "task"), false) }
        if effect.reload { Task { try? await session.load() } }
        updateDirty()
    }

    /// Whether form markup m only repeats the page title (trimmed, exact
    /// text) and has no actions besides form actions, as on a task page
    /// that holds one form (spec 6.5). The navigation title already shows
    /// it, so the form gets no header.
    func repeatsTitle(_ m: Markup) -> Bool {
        let label = (m.label ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard TypeName.same(m.kind, formType), !label.isEmpty,
              label == (session.page?.title ?? "").trimmingCharacters(in: .whitespacesAndNewlines) else { return false }
        return markupActions(m.id).allSatisfy(\.isFormAction)
    }

    /// Runs the form's Enter action: its one action of weight `main`, else
    /// its only action, as Enter in a one-line input does (spec 6.5).
    func submitMain(_ form: ID) {
        if let a = offering?.enterAction(form), !formActionHidden(a) { perform(a) }
    }

    /// Tracks the focus of input id; leaving it keeps it in an autosave form (spec 6.5.4).
    func inputFocus(_ id: ID, _ now: Bool, autosave: Bool) {
        if now {
            focusedInput = id
        } else {
            if focusedInput == id { focusedInput = nil }
            if autosave { keep(id) }
        }
    }

    /// Enter in a one-line input block id: keeps it in an autosave form,
    /// else runs the form's Enter action (spec 6.5, 6.5.4).
    func enter(_ id: ID, form: ID) {
        if autosaveAction(form) != nil { keep(id) } else { submitMain(form) }
    }

    /// The values form id sends, keyed by input name (spec 6.5), or nil
    /// with an error shown when a required input has no value or a file is
    /// still uploading.
    func presentation(_ form: ID) -> [String: InputPresentation] {
        guard let present = renderers.formPresentation, let r = resolver else { return [:] }
        let actions = r.formActions(form)
        guard actions.allSatisfy({ $0.kind == "submit" }), autosaveAction(form) == nil else { return [:] }
        for action in actions {
            guard let props = action.props, let fields = r.form(form) else { continue }
            var draft: [String: JSONValue] = [:]
            for field in fields { draft[field.name] = typed[field.id] ?? field.initial }
            if var states = present(props, draft) {
                for field in fields {
                    if states[field.name] == .hidden && (field.required || session.problems.contains(where: { $0.path == "/values/" + field.name })) ||
                        states[field.name] == .required && field.readonly { states[field.name] = nil }
                }
                return states
            }
        }
        return [:]
    }

    private func formValues(_ form: ID, _ r: Resolver) -> [String: JSONValue]? {
        guard let inputs = r.form(form) else { return nil }
        if inputs.contains(where: { uploading.contains($0.id) }) {
            error = strings(.waitForUpload)
            return nil
        }
        var out: [String: JSONValue] = [:]
        let states = presentation(form)
        for input in inputs {
            if states[input.name] == .hidden { continue }
            let v = input.value(typed[input.id])
            if (input.required || states[input.name] == .required) && (queryValues(input.type, v) ?? []).isEmpty {
                error = strings(.fillRequired)
                return nil
            }
            out[input.name] = v
        }
        return out
    }

    /// Runs an action: opens it, asks for its target, or submits it. A form
    /// action sends the values of its form (spec 6.5).
    /// values are inputs a gesture already chose, such as a drop's `before`.
    func perform(_ action: Action, subject: ID? = nil, target: ID? = nil, field: ID? = nil,
        values: [String: JSONValue] = [:], confirmed: Bool = false)
    {
        guard let resolver = offering, !formActionHidden(action) else { return }
        // A form action's subject is its form, wherever it is drawn (spec 6.5).
        let subject = action.formID ?? subject ?? resolver.page.subject ?? ""
        if action.isQueryForm {
            // A query form opens a path built from its values (spec 6.5.1).
            guard let v = formValues(subject, resolver) else { return }
            openQuery(action, Performance(subject: subject, values: v))
            return
        }
        if action.kind == "open" || action.kind == "dismiss" {
            follow(action, resolver, subject: subject, target: target ?? "")
            return
        }
        if let kind = action.kind, let local = renderers.actions[kind] {
            // Runs on this client only, and not just after it appeared or changed (spec 6.1.4).
            guard resolver.runs(action), settled.ready(action.id, now: now()) else { return }
            let env = KindEnv(
                strings: strings,
                show: { [weak self] in self?.note = Note(text: $0) },
                fetch: { [weak self] path in
                    guard let self else { throw URLError(.cancelled) }
                    return try await self.download(path)
                })
            local.run(action.props ?? [:], subject, field ?? action.scope.field, env)
            return
        }
        guard action.kind == "submit" else { return }
        if !confirmed, let q = action.confirm, !q.isEmpty {
            // Asked once, before the target is chosen (spec 6.1.5).
            actionConfirm = ActionConfirm(action: action) { [weak self] in
                self?.perform(action, subject: subject, target: target, field: field, values: values, confirmed: true)
            }
            return
        }
        if action.scope.level == "gesture", action.scope.gesture == "drop", target == nil {
            let list = resolver.dropTargets(action.id, subject).map { id in
                (id, resolver.page.markup?.first { $0.id == id }?.name ?? strings(.item))
            }
            targets = TargetRequest(action: action, subject: subject, targets: list)
            return
        }
        let field = field ?? action.scope.field
        var perf = Performance(subject: subject.isEmpty ? nil : subject, target: target, field: field)
        if action.isFormAction {
            guard let v = formValues(subject, resolver) else { return }
            perf.values = v
            send(action, perf, clear: resolver.formInputs(subject).map(\.id))
            return
        }
        // A gesture fills values of its own, such as a drop's `before` (spec 6.4).
        if !values.isEmpty { perf.values = values }
        send(action, perf)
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
        if !dismiss, let id = action.region, !id.isEmpty, let to {
            let by: (action: ID, block: ID)? = (action.id, subject)
            if hooks.openRegion(id, to, by) { return }
        }
        let fullPage = action.scope.level == "page" && renderers.fullPage?(action) == true
        if !dismiss, !fullPage, action.region?.isEmpty ?? true, let to, hooks.inPlace(to) { return }
        // Opening a path from an item with a match key zooms from that item.
        // A page action has no item to zoom from, and a task opens in a sheet.
        if to != nil, !dismiss, action.intent != "replace", action.intent != "task",
            subject != resolver.page.subject,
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
        switch resolver.query(action, values: perf.values ?? [:]) {
        case .success(let path):
            // A query form with `region` opens its path in the region (spec 10.2.3).
            // A query form is no toggle: sending it again shows new results.
            if let id = action.region, !id.isEmpty, hooks.openRegion(id, path, nil) { return }
            // On a region page, a same-page query updates that page in place.
            if action.region?.isEmpty ?? true, hooks.inPlace(path) { return }
            let samePage = base(path) == base(resolver.page.path)
            hooks.navigate(Nav(to: path, intent: samePage ? "replace" : action.intent), false)
        case .failure(.required): error = strings(.fillRequired)
        case .failure(.tooLong): error = strings(.searchTooLong)
        case .failure(.notOffered): error = strings(.actionNotAvailable)
        }
    }

    /// Sends a submit. clear names the input blocks whose typed values go
    /// once the submit is stored.
    func send(_ action: Action, _ perf: Performance, clear: [ID] = []) {
        Task { _ = await deliver(action, perf, clear: clear) }
    }

    /// Sends a submit and handles its outcome as send does. It returns the
    /// outcome, or nil when nothing was answered.
    private func deliver(_ action: Action, _ perf: Performance, clear: [ID]) async -> Outcome? {
        delivering += 1
        defer { delivering -= 1 }
        var perf = perf
        if region == nil { perf.stack = hooks.stack() }
        do {
            let out = try await session.submit(action, perf)
            if let to = needsInput(out) {
                // The server asks for more: open its page as a task (spec 7.2).
                if session.gone == nil { hooks.navigate(Nav(to: to, intent: "task"), false) }
                return out
            }
            if out.outcome == "stored" {
                for id in clear { typed[id] = nil }
                updateDirty()
                NotificationCenter.default.post(name: .halyardStored, object: nil)
                if let sent = perf.subjects {
                    // Keep the subjects the server warned about (spec 6.8).
                    let warned = Set((out.warnings ?? []).compactMap(\.subject))
                    selection.subtract(sent.filter { !warned.contains($0) })
                    if selection.isEmpty { selecting = false }
                }
                let nav = outcomeNav(out)
                if !(nav.to ?? "").isEmpty || nav.dismiss == true {
                    if let c = out.choice, !c.value.isEmpty, let go = hooks.navigateChoice {
                        go(nav, session.gone != nil, c)
                    } else {
                        hooks.navigate(nav, session.gone != nil)
                    }
                }
            }
            return out
        } catch let dropped as SubmitDropped {
            error = dropped.reason == .refused ? strings(.earlierRefused) : strings(.earlierFailed)
        } catch SessionError.timedOut {
            error = strings(.noAnswer)
        } catch SessionError.badSubjects {
            error = strings.selectAtMost(maxSubjects)
        } catch {
            self.error = strings(.notSent)
        }
        return nil
    }

    /// Submits action as perform does, with values a lens or block chose,
    /// and returns the outcome (spec 7). It asks the action's `confirm`
    /// question first. It returns nil when the action is not a submit, the
    /// user cancels, a drop has no target, or nothing was answered. The
    /// submit runs in its own task, so cancelling the caller does not cut
    /// it off.
    func submit(_ action: Action, subject: ID?, target: ID?, field: ID?,
        values: [String: JSONValue]) async -> Outcome?
    {
        guard let resolver = offering, action.kind == "submit", !formActionHidden(action) else { return nil }
        let subject = action.formID ?? subject ?? resolver.page.subject ?? ""
        if action.scope.level == "gesture", action.scope.gesture == "drop", target == nil { return nil }
        if let q = action.confirm, !q.isEmpty {
            let yes = await withCheckedContinuation { (c: CheckedContinuation<Bool, Never>) in
                actionConfirm = ActionConfirm(action: action, run: { c.resume(returning: true) },
                    cancel: { c.resume(returning: false) })
            }
            guard yes, let r = offering else { return nil }
            return await submitNow(action, r, subject: subject, target: target, field: field, values: values)
        }
        return await submitNow(action, resolver, subject: subject, target: target, field: field, values: values)
    }

    private func submitNow(_ action: Action, _ resolver: Resolver, subject: ID, target: ID?, field: ID?,
        values: [String: JSONValue]) async -> Outcome?
    {
        var perf = Performance(subject: subject.isEmpty ? nil : subject, target: target, field: field ?? action.scope.field)
        var clear: [ID] = []
        if action.isFormAction {
            // A form action sends its form's values, never others (spec 6.5).
            guard let v = formValues(subject, resolver) else { return nil }
            perf.values = v
            clear = resolver.formInputs(subject).map(\.id)
        } else if !values.isEmpty {
            perf.values = values
        }
        let perfSent = perf
        return await Task { await self.deliver(action, perfSent, clear: clear) }.value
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

    /// The decoded image at a server path, fetched once per screen and
    /// size (see ServerImage). nil when it does not load. scale is the
    /// display's, for an SVG, which has no pixels of its own. At most
    /// LiveImages.parallel load at once, and none once the images in memory
    /// take `most` bytes.
    func image(_ path: String, maxPixelSize: Int, scale: CGFloat = 1, most: Int = LiveImages.most) async -> LoadedImage? {
        let key = "\(maxPixelSize) \(scale) \(path)"
        if let t = images[key] { return await t.value }
        // A screen with very many or very large images keeps only the recent ones.
        if images.count >= 512 || imageBytes >= maxImageCache {
            images.removeAll()
            imageBytes = 0
        }
        let t = Task { [weak self] () -> LoadedImage? in
            await Self.loading.take()
            defer { Self.loading.give() }
            guard LiveImages.bytes < most else {
                // Not kept as a failure: there may be room later.
                self?.images[key] = nil
                return nil
            }
            guard let data = try? await self?.download(path).data else { return nil }
            let out = isSVG(data)
                ? await self?.svg(data, maxPixelSize: maxPixelSize, scale: scale)
                : await Task.detached { decodeThumbnail(data, maxPixelSize: maxPixelSize) }.value
                    .map { LoadedImage(pixels: $0, size: CGSize(width: $0.width, height: $0.height)) }
            if let out { self?.imageBytes += out.pixels.bytesPerRow * out.pixels.height }
            return out
        }
        images[key] = t
        return await t.value
    }

    /// Draws SVG, unless the screen is gone or its images keep running out of time.
    private func svg(_ data: Data, maxPixelSize: Int, scale: CGFloat) async -> LoadedImage? {
        let wanted = { [weak self] in (self?.slowSVG ?? SVGLimits.slow) < SVGLimits.slow }
        guard wanted() else { return nil }
        switch await SVGDrawing.draw(data, maxPixelSize: maxPixelSize, scale: scale, wanted: wanted) {
        case .image(let image):
            slowSVG = 0
            return image
        case .slow:
            slowSVG += 1
            return nil
        case .failed:
            return nil
        }
    }

    /// The blocks of the page a relation input lists (spec 6.5.2).
    /// Whether relation inputs on this page offer their create entries (spec 6.5.2).
    var canCreate: Bool { hooks.openCreate != nil && region == nil }

    /// Opens path, a create entry of relation input id, as a task (spec
    /// 6.5.2). In an autosave form the draft starts now (spec 6.5.4).
    func openCreate(_ id: ID, path: String) {
        if autosaves(id) { auto.edit(id, read: session.read()) }
        hooks.openCreate?(id, path)
    }

    /// Sets relation input id to the item a create page made (spec 6.5.2),
    /// as a pick: an autosave form keeps it. Nothing happens when the page
    /// on view no longer holds the input, or it is readonly.
    func applyChoice(_ id: ID, _ c: Choice) {
        guard let r = offering, let form = r.formOf(id), let input = r.form(form)?.first(where: { $0.id == id }),
            input.type == "relation", !input.readonly
        else { return }
        relationLabels[id] = c.label.isEmpty ? strings(.selectedItem) : c.label
        setTyped(id, .string(c.value))
        keep(id)
    }

    /// The suggestions of a Markdown input for query q (spec 6.5.2).
    func suggestions(_ source: String, query: String) async throws -> [SuggestChoice] {
        guard let client, let path = relationPath(source, query: query) else { return [] }
        return suggestChoices(try await client.page(path))
    }

    func relationChoices(_ source: String, query: String) async throws -> [(id: ID, label: String)] {
        guard let client, let path = relationPath(source, query: query) else { return [] }
        // Only labelled blocks are choices: an id is never shown (spec 3, 6.5.2).
        return Halyard.relationChoices(try await client.page(path)).map { (ID($0.value), $0.label) }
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
}

/// Where a Markdown link leads.
enum LinkTarget: Equatable {
    case page(String)
    case external(URL)
}

/// A relative path that passes spec 10.1 is a page; an http(s) URL is
/// external, unless it has a user name or password, which can pass for the
/// host. Anything else, such as `javascript:` or `file:`, leads nowhere.
func linkTarget(_ url: URL) -> LinkTarget? {
    switch url.scheme?.lowercased() {
    case nil:
        let path = url.relativeString
        return validPath(path) && !path.contains("#") ? .page(path) : nil
    case "http", "https":
        return url.host?.isEmpty == false && url.user == nil && url.password == nil ? .external(url) : nil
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
