import Halyard
import SwiftUI
import UniformTypeIdentifiers
#if os(iOS)
import PhotosUI
#endif

/// An input block (spec 6.5): its control, its help line and any problem
/// the server gave for it. The value the user typed is kept per block id
/// in the page context. Outside a form, or with `readonly`, it only shows
/// its value.
struct InputBlock: View {
    @Environment(\.halyardStrings) private var s
    let block: Block
    let input: FormInput
    @Environment(PageContext.self) private var context

    var body: some View {
        let form = context.resolver?.formOf(block.id)
        let readonly = input.readonly || form == nil || context.held
        VStack(alignment: .leading, spacing: 4) {
            if readonly {
                LabeledContent {
                    Text(verbatim: shown)
                } label: {
                    Text(verbatim: input.label)
                }
            } else {
                field(form)
            }
            if !input.props.help.isEmpty {
                Text(verbatim: input.props.help).font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(problems.enumerated()), id: \.offset) { _, p in
                Text(verbatim: p.detail ?? p.code).font(.caption).foregroundStyle(.red)
            }
        }
    }

    /// The problems of the last refused submit at this input's name.
    private var problems: [Problem] {
        context.session.problems.filter { $0.path == "/values/" + input.name }
    }

    /// The server value as text, for a read-only input.
    private var shown: String {
        let v = queryValues(input.type, input.initial) ?? []
        if input.type == "choice" || input.type == "multichoice" {
            return v.map { s in input.props.choices.first { $0.value == s }?.label ?? s }.joined(separator: ", ")
        }
        return v.joined(separator: ", ")
    }

    private var value: JSONValue { context.typed[block.id] ?? input.initial }

    private func set(_ v: JSONValue?) { context.setTyped(block.id, v ?? .string("")) }

    private var text: Binding<String> {
        Binding(get: { value.stringValue ?? "" }, set: { set(.string($0)) })
    }

    @ViewBuilder
    private func field(_ form: ID?) -> some View {
        let label = Text(verbatim: input.label + (input.required ? " *" : ""))
        let prompt = Text(verbatim: input.label)
        switch input.type == "relation" && relationPath(input.props.source, query: "") == nil ? "text" : input.type {
        case "longtext" where input.props.format == "markdown":
            VStack(alignment: .leading) {
                HStack {
                    label
                    Spacer()
                    Toggle(s(.preview), isOn: Binding(get: { context.preview.contains(block.id) },
                        set: { if $0 { context.preview.insert(block.id) } else { context.preview.remove(block.id) } }))
                        .toggleStyle(.button).controlSize(.small)
                }
                if context.preview.contains(block.id) {
                    MarkdownView(value.stringValue ?? "")
                } else {
                    TextField(text: text, prompt: prompt, axis: .vertical) { label }
                        .lineLimit(5...20)
                        .font(.system(.body, design: .monospaced))
                }
            }
        case "relation":
            NavigationLink {
                RelationPicker(input: input) { id, name in
                    set(.string(id.string))
                    context.relationLabels[block.id] = name
                }
            } label: {
                LabeledContent {
                    let id = value.stringValue ?? ""
                    Text(verbatim: context.relationLabels[block.id]
                        ?? input.props.choices.first { $0.value == id }?.label ?? (id.isEmpty ? s(.none) : id))
                } label: {
                    label
                }
            }
        case "file":
            FileInput(label: label, value: Binding(get: { context.typed[block.id] }, set: { set($0) }),
                uploading: Binding(get: { context.uploading.contains(block.id) },
                    set: { if $0 { context.uploading.insert(block.id) } else { context.uploading.remove(block.id) } }))
        case "longtext":
            VStack(alignment: .leading) {
                label
                TextField(text: text, prompt: prompt, axis: .vertical) { label }
                    .lineLimit(3...10)
                    .frame(minHeight: 72, alignment: .topLeading)
            }
        case "choice":
            Picker(selection: text) {
                // An empty value needs its own row, or the picker shows the first choice as chosen.
                let choices = input.props.choices
                if !choices.contains(where: { $0.value.isEmpty }), !input.required || (value.stringValue ?? "").isEmpty {
                    Text(verbatim: input.required ? s(.choose) : s(.none)).tag("")
                }
                ForEach(Array(choices.enumerated()), id: \.offset) { _, c in Text(verbatim: c.label).tag(c.value) }
            } label: {
                label
            }
        case "multichoice":
            VStack(alignment: .leading) {
                label
                ForEach(Array(input.props.choices.enumerated()), id: \.offset) { _, c in
                    Toggle(isOn: Binding(
                        get: { value.arrayValue?.contains(.string(c.value)) ?? false },
                        set: { on in
                            var list = (value.arrayValue ?? []).filter { $0 != .string(c.value) }
                            if on { list.append(.string(c.value)) }
                            set(.array(list))
                        })
                    ) { Text(verbatim: c.label) }
                }
            }
        case "boolean":
            Toggle(isOn: Binding(get: { value.boolValue ?? false }, set: { set(.bool($0)) })) { label }
        case "date":
            if let chosen = value.stringValue, !chosen.isEmpty {
                HStack {
                    DatePicker(selection: Binding(
                        get: { date(chosen) ?? Date() },
                        set: { set(.string(day($0))) }), displayedComponents: .date) { label }
                    if !input.required {
                        Button { set(.string("")) } label: {
                            Image(systemName: "xmark.circle.fill").accessibilityLabel(s(.clear))
                        }
                        .buttonStyle(.borderless).foregroundStyle(.secondary)
                    }
                }
            } else {
                LabeledContent {
                    Button(s(.add)) { set(.string(day(Date()))) }
                } label: {
                    label
                }
            }
        case "number":
            // Number values are strings as the user entered them (spec 6.5.1).
            TextField(text: text, prompt: prompt) { label }
                #if os(iOS)
                .keyboardType(.decimalPad)
                #endif
                .onSubmit { if let form { context.submitMain(form) } }
        default:
            TextField(text: text, prompt: prompt) { label }
                .onSubmit { if let form { context.submitMain(form) } }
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

/// A searchable list of the blocks of a relation input's source page (spec 6.5.2).
struct RelationPicker: View {
    @Environment(\.halyardStrings) private var s
    let input: FormInput
    let choose: (ID, String) -> Void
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
        }
        .searchable(text: $query)
        .navigationTitle(Text(verbatim: input.label))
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
