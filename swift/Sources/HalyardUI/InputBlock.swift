import Halyard
import SwiftUI
import UniformTypeIdentifiers
#if os(iOS)
import PhotosUI
#endif

/// An input block (spec 6.5): its control, its help line and any problem
/// the server gave for it. The value the user typed is kept per block id
/// in the page context. Outside a form, or with `readonly`, it only shows
/// its value. In a form with an autosave action, each kept change is sent
/// on its own and its state shows next to the input (spec 6.5.4).
struct InputBlock: View {
    @Environment(\.halyardStrings) private var s
    let block: Block
    let input: FormInput
    @Environment(PageContext.self) private var context
    @FocusState private var focused: Bool
    /// The open query of a Markdown input's suggestions (spec 6.5.2).
    @State private var sugQ: SuggestQuery?
    /// Whether the relation picker is open.
    @State private var picking = false
    /// A create entry chosen in the relation picker, opened once it closes.
    @State private var creating: String?

    private var presentation: InputPresentation? {
        guard let form = context.resolver?.formOf(block.id) else { return nil }
        return context.presentation(form)[input.name]
    }

    var body: some View {
        if presentation != .hidden || !problems(false).isEmpty { contents }
    }

    @ViewBuilder private var contents: some View {
        let form = context.resolver?.formOf(block.id)
        let readonly = input.readonly || form == nil || context.held
        let autosave = !readonly && form.map { context.autosaveAction($0) != nil } == true
        VStack(alignment: .leading, spacing: 4) {
            // `input.type` is "text" for an app type; the app type is props.input.
            if readonly, appInputType(input.props.input), let custom = context.renderers.inputFor(input.props) {
                // An app type's value is the control's to show, also read-only (spec 6.5).
                custom(makeInputControl(context, block: block, input: input, form: form, autosave: false, readonly: true) { $0 })
            } else if readonly {
                LabeledContent {
                    HStack(spacing: 6) {
                        if input.type == "choice", let c = choiceColor { ChoiceDot(color: c) }
                        Text(verbatim: shown)
                    }
                } label: {
                    Text(verbatim: name)
                }
            } else if autosave {
                field(form, autosave: true)
                // Under the field, so the field keeps its width.
                AutosaveMark(state: context.auto[block.id])
            } else {
                field(form, autosave: false)
            }
            if !input.props.help.isEmpty {
                Text(verbatim: input.props.help).font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(problems(autosave).enumerated()), id: \.offset) { _, p in
                Text(verbatim: p).font(.caption).foregroundStyle(.red)
            }
        }
        .onChange(of: focused) { _, now in focusChanged(now, autosave: autosave) }
    }

    /// Tracks the input's focus; leaving it keeps it in an autosave form (spec 6.5.4).
    private func focusChanged(_ now: Bool, autosave: Bool) {
        context.inputFocus(block.id, now, autosave: autosave)
    }

    /// The problems shown at this input: of its last autosave change, or of
    /// the last refused submit at its name.
    private func problems(_ autosave: Bool) -> [String] {
        if autosave {
            let st = context.auto[block.id]
            return st.status == .error ? st.problem.map { [$0] } ?? [] : []
        }
        return context.session.problems.filter { $0.path == "/values/" + input.name }.map { $0.detail ?? $0.code }
    }

    /// The input's label, or the neutral word when it has none; never its
    /// id or name (spec 3).
    private var name: String { input.label.isEmpty ? s(.field) : input.label }

    /// The text of relation value id: its known label, else a neutral text,
    /// never the id (spec 3, 6.5.2).
    private func relationText(_ id: String) -> String {
        if let l = context.relationLabels[block.id], !l.isEmpty { return l }
        if let l = input.props.choices.first(where: { $0.value == id })?.label, !l.isEmpty { return l }
        return s(.selectedItem)
    }

    /// The server value as text, for a read-only input.
    private var shown: String {
        let v = queryValues(input.type, input.initial) ?? []
        if input.type == "relation", relationPath(input.props.source, query: "") != nil {
            return v.first.map(relationText) ?? ""
        }
        if input.type == "choice" || input.type == "multichoice" {
            return v.map { s in input.props.choices.first { $0.value == s }?.label ?? s }.joined(separator: ", ")
        }
        return v.joined(separator: ", ")
    }

    private var value: JSONValue { context.typed[block.id] ?? input.initial }

    /// The core picker of a choice input.
    private func choicePicker(_ label: Text) -> some View {
        Picker(selection: Binding(get: { value.stringValue ?? "" }, set: { pick(.string($0)) })) {
            // An empty value needs its own row, or the picker shows the first choice as chosen.
            let choices = input.props.choices
            if !choices.contains(where: { $0.value.isEmpty }), !(input.required || presentation == .required) || (value.stringValue ?? "").isEmpty {
                Text(verbatim: (input.required || presentation == .required) ? s(.choose) : s(.none)).tag("")
            }
            ForEach(Array(choices.enumerated()), id: \.offset) { _, c in Text(verbatim: c.label).tag(c.value) }
        } label: {
            label
        }
    }

    /// The colour a decoration gives the chosen value of a choice (spec 20.5), or nil.
    private var choiceColor: Color? {
        guard input.type == "choice" else { return nil }
        return context.renderers.choiceColor(block, input.props.choices, value.stringValue ?? "")
    }

    private func set(_ v: JSONValue?) { context.setTyped(block.id, v ?? .string("")) }

    /// Sets a value the user picked; in an autosave form the pick keeps it (spec 6.5.4).
    private func pick(_ v: JSONValue?) {
        set(v)
        context.keep(block.id)
    }

    private var text: Binding<String> {
        Binding(get: { value.stringValue ?? "" }, set: { set(.string($0)) })
    }

    /// Whether the relation input offers its create entries: on a screen of
    /// the stack, not in a query form (spec 6.5.2).
    private func createOffered(_ form: ID?) -> Bool {
        guard context.canCreate, let form else { return false }
        return !context.formActions(form).contains(where: \.isQueryForm)
    }

    /// The text of a Markdown input with suggestions (spec 6.5.2). SwiftUI
    /// gives no caret here, so the end of the text is the caret: one
    /// character typed at the end opens the list when it ends a query.
    private var suggestText: Binding<String> {
        Binding(get: { value.stringValue ?? "" }, set: { new in
            let old = value.stringValue ?? ""
            set(.string(new))
            let entries = suggestEntries(input.props.suggest.map { SuggestEntry(trigger: $0.trigger, source: $0.source) })
            guard !entries.isEmpty else { return }
            let q = suggestQuery(entries, text: new, caret: new.unicodeScalars.count)
            if let open = sugQ {
                sugQ = q.flatMap { $0.trigger == open.trigger && $0.start == open.start ? $0 : nil }
            } else if new.count == old.count + 1, new.hasPrefix(old) {
                sugQ = q
            }
        })
    }

    /// Replaces the trigger and the query at the end of the text with insert.
    private func insertSuggestion(_ insert: String) {
        guard let q = sugQ else { return }
        sugQ = nil
        var scalars = Array((value.stringValue ?? "").unicodeScalars)
        scalars = Array(scalars.prefix(q.start))
        var out = String.UnicodeScalarView()
        out.append(contentsOf: scalars)
        set(.string(String(out) + insert))
    }

    @ViewBuilder
    private func field(_ form: ID?, autosave: Bool) -> some View {
        if let custom = context.renderers.inputFor(input.props) {
            custom(control(form, autosave: autosave))
        } else {
            builtIn(form, autosave: autosave)
        }
    }

    /// What a registered control gets (spec 6.5).
    private func control(_ form: ID?, autosave: Bool) -> InputControl {
        let id = block.id
        let context = context
        return makeInputControl(context, block: block, input: input, form: form, autosave: autosave) {
            AnyView($0.onSubmit { if let form { context.enter(id, form: form) } }
                .modifier(Typing(id: id, autosave: autosave, focused: $focused)))
        }
    }

    /// A one-line field with its label above it when a placeholder takes the
    /// label's place: iOS draws no label for a text field, only its prompt.
    @ViewBuilder
    private func lineField(_ label: Text, @ViewBuilder field: () -> some View) -> some View {
        #if os(iOS)
        if !input.props.placeholder.isEmpty && !labelHidden {
            VStack(alignment: .leading) {
                label.accessibilityHidden(true)
                field()
            }
        } else {
            field()
        }
        #else
        field()
        #endif
    }

    /// The form's label above says the same (spec 6.5).
    private var labelHidden: Bool { repeatsFormLabel(context, block: block, required: (input.required || presentation == .required)) }

    @ViewBuilder
    private func builtIn(_ form: ID?, autosave: Bool) -> some View {
        let label = Text(verbatim: name + ((input.required || presentation == .required) ? " *" : ""))
        // The placeholder is example text inside the empty field; never a value (spec 6.5).
        let prompt = Text(verbatim: input.props.placeholder.isEmpty ? name : input.props.placeholder)
        switch input.type == "relation" && relationPath(input.props.source, query: "") == nil ? "text" : input.type {
        case "longtext" where input.props.format == "markdown":
            VStack(alignment: .leading) {
                HStack {
                    if !labelHidden { label }
                    Spacer()
                    Toggle(s(.preview), isOn: Binding(get: { context.preview.contains(block.id) },
                        set: { if $0 { context.preview.insert(block.id) } else { context.preview.remove(block.id) } }))
                        .toggleStyle(.button).controlSize(.small)
                }
                if context.preview.contains(block.id) {
                    MarkdownView(value.stringValue ?? "")
                } else {
                    TextField(text: suggestText, prompt: prompt, axis: .vertical) { label }
                        .lineLimit(5...20)
                        .font(.system(.body, design: .monospaced))
                        .modifier(Typing(id: block.id, autosave: autosave, focused: $focused))
                        .onKeyPress(.escape) {
                            guard sugQ != nil else { return .ignored }
                            sugQ = nil
                            return .handled
                        }
                    if let q = sugQ { SuggestionList(entries: suggestEntries(input.props.suggest.map { SuggestEntry(trigger: $0.trigger, source: $0.source) }), query: q) { insertSuggestion($0) } }
                }
            }
        case "relation":
            // A sheet, not a navigation link: a region has no navigation
            // stack, and a screen's stack follows the navigator's path.
            Button { picking = true } label: {
                LabeledContent {
                    let id = value.stringValue ?? ""
                    HStack(spacing: 4) {
                        // The value is an id: without a known label it shows a neutral text (spec 3, 6.5.2).
                        Text(verbatim: id.isEmpty ? s(.none) : relationText(id))
                        Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
                    }
                } label: {
                    label
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .sheet(isPresented: $picking, onDismiss: {
                // A create opens after the picker is gone (spec 6.5.2).
                if let path = creating {
                    creating = nil
                    context.openCreate(block.id, path: path)
                }
            }) {
                NavigationStack {
                    RelationPicker(input: input, create: createOffered(form) ? input.props.create.map { ($0.label, $0.to) } : []) { id, name in
                        context.relationLabels[block.id] = name
                        pick(.string(id.string))
                    } onCreate: { path in
                        creating = path
                    }
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) { Button(s(.cancel)) { picking = false } }
                    }
                }
                .environment(context)
                #if os(macOS)
                .frame(minWidth: 360, minHeight: 420)
                #endif
            }
        case "file":
            FileInput(label: label, value: Binding(get: { context.typed[block.id] }, set: { set($0) }),
                uploading: Binding(get: { context.uploading.contains(block.id) },
                    set: { if $0 { context.uploading.insert(block.id) } else { context.uploading.remove(block.id) } }))
        case "longtext":
            VStack(alignment: .leading) {
                if !labelHidden { label }
                TextField(text: text, prompt: prompt, axis: .vertical) { label }
                    .lineLimit(3...10)
                    .frame(minHeight: 72, alignment: .topLeading)
                    .modifier(Typing(id: block.id, autosave: autosave, focused: $focused))
            }
        case "choice":
            // A decoration may colour the chosen value; the picker stays the core one (spec 20.5).
            #if os(macOS)
            HStack(spacing: 8) {
                choicePicker(label)
                if let c = choiceColor { ChoiceDot(color: c) }
            }
            #else
            choicePicker(label).tint(choiceColor)
            #endif
        case "multichoice":
            VStack(alignment: .leading) {
                if !labelHidden { label }
                ForEach(Array(input.props.choices.enumerated()), id: \.offset) { _, c in
                    Toggle(isOn: Binding(
                        get: { value.arrayValue?.contains(.string(c.value)) ?? false },
                        set: { on in
                            var list = (value.arrayValue ?? []).filter { $0 != .string(c.value) }
                            if on { list.append(.string(c.value)) }
                            pick(.array(list))
                        })
                    ) { Text(verbatim: c.label) }
                }
            }
        case "boolean":
            Toggle(isOn: Binding(get: { value.boolValue ?? false }, set: { pick(.bool($0)) })) { label }
        case "date":
            if let chosen = value.stringValue, !chosen.isEmpty {
                HStack {
                    DatePicker(selection: Binding(
                        get: { date(chosen) ?? Date() },
                        set: { pick(.string(day($0))) }), displayedComponents: .date) { label }
                    if !(input.required || presentation == .required) {
                        Button { pick(.string("")) } label: {
                            Image(systemName: "xmark.circle.fill").accessibilityLabel(s(.clear))
                        }
                        .buttonStyle(.borderless).foregroundStyle(.secondary)
                    }
                }
            } else {
                LabeledContent {
                    Button(s(.add)) { pick(.string(day(Date()))) }
                } label: {
                    label
                }
            }
        case "number":
            // Number values are strings as the user entered them (spec 6.5.1).
            lineField(label) {
                TextField(text: text, prompt: prompt) { label }
                    #if os(iOS)
                    .keyboardType(.decimalPad)
                    #endif
                    .onSubmit { if let form { context.enter(block.id, form: form) } }
                    .modifier(Typing(id: block.id, autosave: autosave, focused: $focused))
            }
        default:
            lineField(label) {
                TextField(text: text, prompt: prompt) { label }
                    .onSubmit { if let form { context.enter(block.id, form: form) } }
                    .modifier(Typing(id: block.id, autosave: autosave, focused: $focused))
            }
        }
    }
}

/// Whether the label of an input block equals the label of its form, which
/// is drawn above it (spec 6.5). A required input keeps its label, for its mark.
@MainActor func repeatsFormLabel(_ context: PageContext, block: Block, required: Bool) -> Bool {
    guard !required, let form = context.resolver?.formOf(block.id) else { return false }
    let label = (block.label ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    let above = context.session.page?.markup?.first { $0.id == form }?.label ?? ""
    return !label.isEmpty && label == above.trimmingCharacters(in: .whitespacesAndNewlines)
}

/// The control a registered view gets for input block of context (spec
/// 6.5). apply makes a view the control's text field.
@MainActor
func makeInputControl(_ context: PageContext, block: Block, input: FormInput, form: ID?, autosave: Bool, readonly: Bool = false,
    apply: @escaping (AnyView) -> AnyView) -> InputControl
{
    let id = block.id
    let required = input.required || form.map { context.presentation($0)[input.name] == .required } == true
    let page = input.initial.stringValue ?? ""
    let markdown = input.type == "longtext" && input.props.format == "markdown"
    let entries = markdown ? suggestEntries(input.props.suggest.map { SuggestEntry(trigger: $0.trigger, source: $0.source) }) : []
    return InputControl(
        label: input.label.isEmpty ? context.strings(.field) : input.label,
        labelHidden: repeatsFormLabel(context, block: block, required: required && !readonly), required: required, readonly: readonly,
        props: input.props,
        value: Binding(get: { ((readonly ? nil : context.typed[id]) ?? input.initial).stringValue ?? "" }, set: { v in
            // A read-only input takes no edit; loading or reformatting the shown text is not one either.
            if readonly || (context.typed[id] == nil && v == page) { return }
            context.setTyped(id, .string(v))
        }),
        keep: { if !readonly { context.keep(id) } },
        enter: { if !readonly, let form { context.enter(id, form: form) } },
        focusChanged: { if !readonly { context.inputFocus(id, $0, autosave: autosave) } },
        dropDraft: { readonly ? false : context.dropDraft(id) },
        suggest: entries.isEmpty ? nil : InputSuggest(entries: entries) { try await context.suggestions($0, query: $1) },
        preview: markdown ? Binding(get: { context.preview.contains(id) },
            set: { if $0 { context.preview.insert(id) } else { context.preview.remove(id) } }) : nil,
        openLink: { context.openExternal($0) },
        decor: context.renderers.controlDecor(block),
        apply: apply)
}

/// What a registered input control gets (spec 6.5): a control for an app
/// input type, or one that replaces the core control of `text` or
/// `longtext` with a format (see `Renderers.input(_:format:_:)`). Server
/// text, such as the label and the value, must be shown verbatim.
///
/// A control built on `TextField` passes it through `textField(_:)`, which
/// does focus, Enter and Escape. Any other control, such as a wrapped
/// `UITextView` or `NSTextView`, reports focus with `focusChanged`, calls
/// `enter` and `dropDraft` from its own key handling, and writes its last
/// edit to `value` before it reports losing focus.
@MainActor
public struct InputControl {
    /// The input block's label.
    public let label: String
    /// Leave out the visible label: the form's label above says the same
    /// (spec 6.5). Keep `label` as the accessible name.
    public let labelHidden: Bool
    public let required: Bool
    /// True for a read-only input of an app type (spec 6.5): show the value
    /// and let the user change nothing. Setting `value`, `keep`, `enter` and
    /// `dropDraft` then do nothing. A read-only input of a core type keeps
    /// the core display, so its control never sees true.
    public let readonly: Bool
    /// The decoded props of the input block.
    public let props: Baseline.InputV1
    /// The draft, else the server value. It changes when the draft is dropped
    /// (Escape), cleared after a save, or the page changes: replace the
    /// editor's content only when it differs from the text you last set, so
    /// the caret and undo history survive. Set it only for changes the user
    /// made, never when the editor loads or reformats the text; setting the
    /// shown text with no draft does nothing.
    public let value: Binding<String>
    /// Keeps the input in an autosave form, as a pick does (spec 6.5.4).
    /// Call it after a pick sets `value`.
    public let keep: () -> Void
    /// What Enter does in a one-line input (spec 6.5.4): keeps the input in
    /// an autosave form, else sends the form's main action when it has
    /// exactly one. Call it on Enter
    /// for `text`, and on Command-Return for `longtext`.
    public let enter: () -> Void
    /// Reports the control gaining (true) or losing (false) focus. Losing it
    /// keeps the input in an autosave form (spec 6.5.4). Do not report
    /// losing it while focus is in the control's own list or popover.
    public let focusChanged: (Bool) -> Void
    /// Drops the draft in an autosave form, as Escape does (spec 6.5.4).
    /// True when there was one. Call it on Escape unless Escape closed the
    /// control's own list.
    public let dropDraft: () -> Bool
    /// The suggestions of a Markdown input (spec 6.5.2), or nil when it has none.
    public let suggest: InputSuggest?
    /// The state of the core Preview toggle of a Markdown input, or nil for
    /// other inputs. A control that shows a preview draws `MarkdownView` while
    /// it is on; a rich editor may leave it out.
    public let preview: Binding<Bool>?
    /// Opens a link from the text: an http(s) URL or a path on the server,
    /// after asking the user; anything else is ignored (spec 6.5.2). A
    /// control that shows Markdown must open links only through it, and must
    /// not load remote images or show raw HTML.
    public let openLink: (String) -> Void
    /// The input block's decorations that this client draws (spec 20.3), in
    /// order, with props decoded, so a control can draw one its vocabulary
    /// defines for its type (spec 6.5).
    public let decor: [Decorated]
    let apply: (AnyView) -> AnyView

    /// Makes view the control's text field: Enter runs or keeps the form,
    /// leaving keeps it and Escape drops the draft, as for a text input.
    public func textField<V: View>(_ view: V) -> some View { apply(AnyView(view)) }
}

/// The suggestions of a Markdown input (spec 6.5.2), for a control that
/// replaces the core one. The control draws the list and inserts the pick.
@MainActor
public struct InputSuggest {
    /// The usable entries, in order (spec 6.5.2).
    public let entries: [SuggestEntry]
    let fetch: (String, String) async throws -> [SuggestChoice]

    /// The pause in typing before a non-empty query is fetched.
    public static let pause = Duration.milliseconds(250)

    init(entries: [SuggestEntry], fetch: @escaping (String, String) async throws -> [SuggestChoice]) {
        self.entries = entries
        self.fetch = fetch
    }

    /// The query at the caret: before is the text from the start of the
    /// caret's text block (a paragraph, or the whole text in a plain editor)
    /// up to the caret. `start` counts Unicode scalars in before: replace
    /// from there to the caret with the pick's `insert`, parsed as inline
    /// Markdown.
    public func query(_ before: String) -> SuggestQuery? {
        suggestQuery(entries, text: before, caret: before.unicodeScalars.count)
    }

    /// The choices for q, after the pause for a non-empty query: at most 50,
    /// empty when the fetch failed, nil when the task was cancelled. Call it
    /// from a task that a newer query cancels, such as `.task(id: query)`.
    public func choices(_ q: SuggestQuery) async -> [SuggestChoice]? {
        if !q.query.isEmpty { try? await Task.sleep(for: Self.pause) }
        guard !Task.isCancelled, let e = entries.first(where: { $0.trigger == q.trigger }) else { return Task.isCancelled ? nil : [] }
        let got = (try? await fetch(e.source, q.query)) ?? []
        return Task.isCancelled ? nil : Array(got.prefix(50))
    }
}

/// A text control of an input: it tracks focus, and in an autosave form
/// Escape drops the draft (spec 6.5.4). Where the device has hover (macOS),
/// an autosave field is drawn bare until the pointer is over it or it has
/// focus; it keeps its label and its place in the keyboard order.
private struct Typing: ViewModifier {
    let id: ID
    let autosave: Bool
    var focused: FocusState<Bool>.Binding
    @Environment(PageContext.self) private var context
    @State private var hovering = false

    func body(content: Content) -> some View {
        content
            .focused(focused)
            .onKeyPress(.escape) { context.dropDraft(id) ? .handled : .ignored }
            #if os(macOS)
            .modifier(Bare(on: autosave, framed: hovering || focused.wrappedValue))
            .onHover { hovering = $0 }
            #endif
    }
}

#if os(macOS)
/// Draws a text field plain, with a frame only while framed. The field
/// stays the same view either way, so it keeps focus.
private struct Bare: ViewModifier {
    let on: Bool
    let framed: Bool

    func body(content: Content) -> some View {
        if on {
            content
                .textFieldStyle(.plain)
                .padding(.horizontal, 4)
                .padding(.vertical, 2)
                .background(
                    RoundedRectangle(cornerRadius: 4)
                        .strokeBorder(Color.secondary.opacity(framed ? 0.6 : 0), lineWidth: 1))
        } else {
            content
        }
    }
}
#endif

/// The state of an input's last autosave change, when it takes long or
/// failed without a problem to show (spec 6.5.4).
struct AutosaveMark: View {
    @Environment(\.halyardStrings) private var s
    let state: AutosaveInput

    var body: some View {
        if state.status == .error {
            if state.problem == nil {
                Label { Text(verbatim: s(.notSaved)) } icon: { Image(systemName: "exclamationmark.circle") }
                    .font(.caption).foregroundStyle(.red)
            }
        } else if state.slow {
            HStack(spacing: 6) {
                ProgressView().controlSize(.mini)
                Text(verbatim: s(.saving))
            }
            .font(.caption).foregroundStyle(.secondary)
            .accessibilityElement(children: .combine)
        }
    }
}

/// Parses `YYYY-MM-DD` as a day in the user's calendar.
func date(_ s: String) -> Date? {
    let parts = s.split(separator: "-").compactMap { Int($0) }
    guard parts.count == 3 else { return nil }
    return Calendar(identifier: .gregorian).date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
}

/// The day of d as `YYYY-MM-DD`.
func day(_ d: Date) -> String {
    let c = Calendar(identifier: .gregorian).dateComponents([.year, .month, .day], from: d)
    return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
}

/// The suggestions of a Markdown input for the open query (spec 6.5.2).
struct SuggestionList: View {
    @Environment(\.halyardStrings) private var s
    @Environment(PageContext.self) private var context
    let entries: [SuggestEntry]
    let query: SuggestQuery
    let pick: (String) -> Void
    @State private var choices: [SuggestChoice] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            ForEach(choices, id: \.value) { c in
                Button { pick(c.insert) } label: {
                    Text(verbatim: c.label).frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
            }
            if choices.isEmpty { Text(verbatim: s(.nothingFound)).foregroundStyle(.secondary) }
        }
        .padding(6)
        .background(.quaternary, in: RoundedRectangle(cornerRadius: 6))
        .task(id: query) {
            if !query.query.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled, let e = entries.first(where: { $0.trigger == query.trigger }) else { return }
            choices = Array(((try? await context.suggestions(e.source, query: query.query)) ?? []).prefix(50))
        }
    }
}

/// A searchable list of the blocks of a relation input's source page (spec 6.5.2).
struct RelationPicker: View {
    @Environment(\.halyardStrings) private var s
    let input: FormInput
    /// The input's create entries, when offered (spec 6.5.2).
    var create: [(label: String, to: String)] = []
    let choose: (ID, String) -> Void
    var onCreate: (String) -> Void = { _ in }
    @State private var query = ""
    @State private var choices: [(id: ID, label: String)] = []
    @State private var failed = false
    @Environment(PageContext.self) private var context
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        List {
            if !input.required {
                Button(s(.none)) {
                    choose("", s(.none))
                    dismiss()
                }
            }
            ForEach(choices, id: \.id) { c in
                Button {
                    choose(c.id, c.label)
                    dismiss()
                } label: {
                    Text(verbatim: c.label).frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            if failed { Text(verbatim: s(.choicesFailed)).foregroundStyle(.secondary) }
            // Create a new item when the one sought is missing (spec 6.5.2).
            ForEach(createEntries(create, query: query), id: \.path) { c in
                Button {
                    dismiss()
                    onCreate(c.path)
                } label: {
                    Label { Text(verbatim: c.label) } icon: { Image(systemName: "plus") }
                }
            }
        }
        .searchable(text: $query)
        .navigationTitle(Text(verbatim: input.label.isEmpty ? s(.field) : input.label))
        .task(id: query) {
            // Wait for a pause in typing before fetching.
            if !query.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled, !input.props.source.isEmpty else { return }
            do {
                choices = try await context.relationChoices(input.props.source, query: query)
                failed = false
            } catch {
                if !Task.isCancelled { failed = true }
            }
        }
    }
}

/// A file input: pick a file or photo, upload it (spec 11.1) and keep the upload id.
struct FileInput: View {
    @Environment(\.halyardStrings) private var s
    let label: Text
    @Binding var value: JSONValue?
    @Binding var uploading: Bool
    @State private var picking = false
    @State private var filename: String?
    @State private var failed = false
    #if os(iOS)
    @State private var photo: PhotosPickerItem?
    #endif
    @Environment(PageContext.self) private var context

    var body: some View {
        LabeledContent {
            HStack {
                if uploading {
                    ProgressView()
                } else if let filename, value != nil {
                    Text(verbatim: filename).lineLimit(1)
                    Button { value = nil; self.filename = nil } label: {
                        Image(systemName: "xmark.circle.fill").accessibilityLabel(s(.remove))
                    }
                    .buttonStyle(.borderless).foregroundStyle(.secondary)
                } else {
                    Button(s(.chooseFile)) { picking = true }
                    #if os(iOS)
                    let photoLabel = s(.photo)
                    PhotosPicker(selection: $photo, matching: .images) { Text(verbatim: photoLabel) }
                    #endif
                }
            }
        } label: {
            label
            if failed { Text(verbatim: s(.uploadFailed)).font(.caption).foregroundStyle(.red) }
        }
        .fileImporter(isPresented: $picking, allowedContentTypes: [.item]) { result in
            guard case .success(let url) = result else { return }
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            guard let data = try? Data(contentsOf: url) else { failed = true; return }
            let type = UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
            send(data, url.lastPathComponent, type)
        }
        #if os(iOS)
        .onChange(of: photo) {
            guard let item = photo else { return }
            Task {
                guard let data = try? await item.loadTransferable(type: Data.self) else { failed = true; return }
                let type = item.supportedContentTypes.first
                send(data, "photo." + (type?.preferredFilenameExtension ?? "jpg"), type?.preferredMIMEType ?? "image/jpeg")
            }
        }
        #endif
    }

    private func send(_ data: Data, _ name: String, _ type: String) {
        uploading = true
        failed = false
        Task {
            defer { uploading = false }
            do {
                value = .string(try await context.upload(data, filename: name, mimeType: type))
                filename = name
            } catch {
                failed = true
            }
        }
    }
}

/// A dot in the colour of a chosen value (spec 20.5). The label beside it
/// says the value, so assistive technology skips the dot.
struct ChoiceDot: View {
    let color: Color

    var body: some View {
        Circle().fill(color).frame(width: 10, height: 10).accessibilityHidden(true)
    }
}
