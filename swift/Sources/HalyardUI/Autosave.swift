import Halyard

/// What the last change of an autosave input did, while it waits or failed (spec 6.5.4).
enum AutosaveStatus: Equatable, Sendable {
    case saving, error
}

/// The autosave state of one input block (spec 6.5.4).
struct AutosaveInput: Sendable {
    /// The page the draft started on: its tokens go with the change.
    var read: ReadPoint?
    /// Edited since its last keep.
    var edited = false
    /// The values of its changes that wait for their outcome, oldest first.
    var pending: [JSONValue] = []
    var status: AutosaveStatus?
    /// The problem shown at the input, with status `error`.
    var problem: String?
    /// Changes have waited long: only then the input says that it is saving.
    var slow = false
    /// Counts each time changes start to wait, so a late timer leaves newer ones alone.
    var waiting = 0
}

/// What a keep asks the page to do (spec 6.5.4).
enum AutosaveKeep: Equatable {
    /// Nothing to send.
    case nothing
    /// Nothing to send, and the draft goes: it equals the page's value, or the input became readonly.
    case clearDraft
    /// Send these values of the form's autosave action.
    case send(values: [String: JSONValue])
}

/// What the page does after the answer to a change (spec 6.5.4).
struct AutosaveEffect: Equatable {
    /// Remove the draft of the input.
    var clearDraft = false
    /// Fetch the page again: the change was stale.
    var reload = false
    /// Open this path as a task: the server asks for input (spec 7.2).
    var openTask: String?
}

/// The keep logic of autosave forms (spec 6.5.4), apart from the views: when
/// a keep sends, what it sends, and what an answer does to the input.
struct Autosave: Sendable {
    private(set) var inputs: [ID: AutosaveInput] = [:]

    subscript(_ id: ID) -> AutosaveInput { inputs[id] ?? AutosaveInput() }

    /// The user edited input id. The first edit of a draft records the read
    /// point, so a stream frame during the draft lends no token.
    mutating func edit(_ id: ID, read: @autoclosure () -> ReadPoint?) {
        var st = self[id]
        if !st.edited && st.read == nil { st.read = read() }
        st.edited = true
        inputs[id] = st
    }

    /// Escape: drops the draft of input id when it has one that is not kept.
    /// Returns whether it did; the caller then removes the typed value.
    mutating func drop(_ id: ID, hasDraft: Bool) -> Bool {
        var st = self[id]
        guard hasDraft, st.edited else { return false }
        st.edited = false
        st.read = nil
        if st.status == .error {
            st.status = nil
            st.problem = nil
        }
        inputs[id] = st
        return true
    }

    /// The user keeps input id of form, whose draft is draft (nil: none).
    /// It sends when the input was edited since its last keep and the draft
    /// differs from the effective value: the last pending change, else the
    /// value on the confirmed page.
    mutating func keep(_ id: ID, form: ID, draft: JSONValue?, resolver r: Resolver, strings: UIStrings) -> AutosaveKeep {
        var st = self[id]
        guard st.edited, let draft, let action = r.autosaveAction(form),
            let input = r.formInputs(form).first(where: { $0.id == id }).flatMap(FormInput.init)
        else { return .nothing }
        st.edited = false
        defer { inputs[id] = st }
        switch r.changeSubmit(action, form: form, name: input.name, value: draft, effective: st.pending.last) {
        case .success(let change):
            return .send(values: change.values)
        case .failure(.unchanged) where st.pending.isEmpty:
            st.read = nil
            if st.status == .error { st.status = nil; st.problem = nil }
            return .clearDraft
        case .failure(.unchanged):
            return .nothing
        case .failure(.required):
            st.status = .error
            st.problem = strings(.fillThisIn)
            st.edited = true
            return .nothing
        case .failure(.notOffered):
            if input.readonly {
                st.read = nil
                return .clearDraft
            }
            return .nothing
        }
    }

    /// A change of input id with value is sent. When no other waits, it
    /// returns what to pass to slow once the change has waited long.
    @discardableResult
    mutating func sending(_ id: ID, _ value: JSONValue) -> Int? {
        var st = self[id]
        let first = st.pending.isEmpty
        if first { st.waiting += 1 }
        st.pending.append(value)
        st.status = .saving
        st.problem = nil
        inputs[id] = st
        return first ? st.waiting : nil
    }

    /// The changes of input id that started to wait at waiting took long.
    mutating func slow(_ id: ID, waiting: Int) {
        guard var st = inputs[id], !st.pending.isEmpty, st.waiting == waiting else { return }
        st.slow = true
        inputs[id] = st
    }

    /// Input id became readonly: it loses its problem, as it does its draft.
    mutating func readonly(_ id: ID) {
        guard var st = inputs[id] else { return }
        st.edited = false
        st.read = nil
        if st.status == .error { st.status = nil }
        st.problem = nil
        inputs[id] = st
    }

    /// The answer to the change of input id named name with value. outcome
    /// is nil when the change failed or was dropped; failure is then what to
    /// show. draft is the input's draft now.
    mutating func finish(_ id: ID, name: String, value: JSONValue, outcome: Outcome?, failure: String,
        draft: JSONValue?) -> AutosaveEffect
    {
        var st = self[id]
        defer { inputs[id] = st }
        if let i = st.pending.firstIndex(of: value) { st.pending.remove(at: i) }
        if st.pending.isEmpty {
            st.slow = false
            if st.status == .saving { st.status = nil }
        }
        var effect = AutosaveEffect()
        guard let outcome else {
            // Dropped, timed out or unknown: never sent again without a new edit (spec 7.3, rule 5).
            st.status = .error
            st.problem = failure
            return effect
        }
        if outcome.outcome == "stored" {
            if !st.edited && draft == value {
                effect.clearDraft = true
                st.read = nil
            }
            return effect
        }
        if let to = needsInput(outcome) {
            effect.openTask = to
            return effect
        }
        let problems = outcome.refused ?? []
        let mine = problems.first { inputName(of: $0.path) == name } ?? problems.first
        st.status = .error
        st.problem = mine.map { $0.detail ?? $0.code } ?? failure
        if problems.contains(where: { $0.code == "stale" }) {
            // Someone else changed it: show their value (spec 6.5.4).
            effect.clearDraft = true
            effect.reload = true
            st.edited = false
            st.read = nil
        }
        return effect
    }

    /// Whether input id with a draft is unsaved: not kept, or its change failed.
    func unsaved(_ id: ID) -> Bool {
        guard let st = inputs[id] else { return true }
        return st.edited || st.status == .error
    }
}

/// The input name a problem path names in a change: `/values/<name>` or
/// `/fields/<name>`, unescaped as a JSON pointer (spec 8, 6.5.4).
func inputName(of path: String?) -> String? {
    guard let path else { return nil }
    for prefix in ["/values/", "/fields/"] where path.hasPrefix(prefix) {
        let rest = path.dropFirst(prefix.count)
        if rest.contains("/") { return nil }
        return rest.replacingOccurrences(of: "~1", with: "/").replacingOccurrences(of: "~0", with: "~")
    }
    return nil
}
