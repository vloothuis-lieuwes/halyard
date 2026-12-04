import Halyard
import SwiftUI
import UniformTypeIdentifiers
#if os(iOS)
import PhotosUI
#endif

/// Asks for the inputs of an action's form (spec 6.5), then submits it.
struct FormSheet: View {
    let request: FormRequest
    @State private var values: [String: JSONValue] = [:]
    @State private var numbers: [String: String] = [:]
    @State private var initial: [String: JSONValue] = [:]
    /// Labels of chosen relation values, by input name.
    @State private var labels: [String: String] = [:]
    @State private var uploading: Set<String> = []
    @State private var preview: Set<String> = []
    @Environment(PageContext.self) private var context
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                if let help = request.action.help, !help.isEmpty {
                    Text(verbatim: help).foregroundStyle(.secondary)
                }
                ForEach(Array(request.inputs.enumerated()), id: \.offset) { _, input in
                    field(input)
                }
            }
            .navigationTitle(Text(verbatim: request.action.label))
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button { submit() } label: { Text(verbatim: request.action.submitLabel.flatMap { $0.isEmpty ? nil : $0 } ?? request.action.label) }.disabled(!complete)
                }
            }
        }
        .onAppear(perform: start)
        .onChange(of: values) { context.hooks.dirty(values != initial) }
        .onDisappear { context.hooks.dirty(false) }
        .interactiveDismissDisabled(values != initial)
    }

    private func start() {
        for input in request.inputs {
            let v = input.value ?? .null
            switch input.type {
            case "boolean": values[input.name] = .bool(v.boolValue ?? false)
            case "multichoice": values[input.name] = .array(v.arrayValue ?? [])
            case "number": numbers[input.name] = v.numberValue?.formatted(.number.grouping(.never)) ?? ""
            // A required date starts as today, so what is shown is what is sent.
            case "date": values[input.name] = v.stringValue.map(JSONValue.string) ?? (input.required == true ? .string(day(Date())) : nil)
            case "file": values[input.name] = nil
            case "relation":
                values[input.name] = v.stringValue.map(JSONValue.string)
                labels[input.name] = input.choices?.first { $0.value == v.stringValue }?.label
            default: values[input.name] = .string(v.stringValue ?? describe(v) ?? "")
            }
        }
        initial = values
    }

    private func value(_ input: Input) -> JSONValue? {
        if input.type == "number" {
            let text = numbers[input.name, default: ""].trimmingCharacters(in: .whitespaces)
            guard !text.isEmpty else { return nil }
            // The decimal pad types the locale's separator.
            let n = try? Double(text, format: .number)
            return n.flatMap { $0.isFinite ? JSONValue.number($0) : nil } ?? .null
        }
        let v = values[input.name]
        if case .string(let s)? = v, s.isEmpty { return nil }
        if case .array(let a)? = v, a.isEmpty { return nil }
        return v
    }

    private var complete: Bool {
        uploading.isEmpty && request.inputs.allSatisfy { input in
            let v = value(input)
            return v != .null && (input.required != true || v != nil)
        }
    }

    private func submit() {
        var out: [String: JSONValue] = [:]
        for input in request.inputs { out[input.name] = value(input) ?? (input.type == "number" ? nil : values[input.name]) }
        var perf = request.performance
        perf.values = out
        if isQueryForm(request.action) {
            context.openQuery(request.action, perf)
        } else {
            context.send(request.action, perf)
        }
        dismiss()
    }

    private func text(_ name: String) -> Binding<String> {
        Binding(get: { values[name]?.stringValue ?? "" }, set: { values[name] = .string($0) })
    }

    @ViewBuilder
    private func field(_ input: Input) -> some View {
        let label = Text(verbatim: input.label + (input.required == true ? " *" : ""))
        switch input.type == "relation" && relationPath(input.source, query: "") == nil ? "text" : input.type {
        case "longtext" where input.format == "markdown":
            Section {
                if preview.contains(input.name) {
                    MarkdownView(values[input.name]?.stringValue ?? "")
                } else {
                    TextField(text: text(input.name), prompt: Text(verbatim: input.label), axis: .vertical) { label }
                        .lineLimit(5...20)
                        .font(.system(.body, design: .monospaced))
                }
            } header: {
                HStack {
                    label
                    Spacer()
                    Toggle("Preview", isOn: Binding(get: { preview.contains(input.name) },
                        set: { if $0 { preview.insert(input.name) } else { preview.remove(input.name) } }))
                        .toggleStyle(.button).controlSize(.small)
                }
            }
        case "relation":
            NavigationLink {
                RelationPicker(input: input) { id, name in
                    values[input.name] = .string(id.string)
                    labels[input.name] = name
                }
            } label: {
                LabeledContent {
                    Text(verbatim: labels[input.name] ?? values[input.name]?.stringValue ?? "None")
                } label: {
                    label
                }
            }
        case "file":
            FileInput(label: label, name: input.name, value: Binding(get: { values[input.name] }, set: { values[input.name] = $0 }),
                uploading: Binding(get: { uploading.contains(input.name) },
                    set: { if $0 { uploading.insert(input.name) } else { uploading.remove(input.name) } }))
        case "longtext":
            Section {
                TextField(text: text(input.name), prompt: Text(verbatim: input.label), axis: .vertical) { label }
                    .lineLimit(3...10)
                    .frame(minHeight: 72, alignment: .topLeading)
            } header: {
                label
            }
        case "choice":
            Picker(selection: text(input.name)) {
                // An empty value needs its own row, or the picker shows the first choice as chosen.
                let choices = input.choices ?? []
                if !choices.contains(where: { $0.value.isEmpty }),
                    input.required != true || (values[input.name]?.stringValue ?? "").isEmpty
                {
                    Text(input.required == true ? "Choose" : "None").tag("")
                }
                ForEach(Array(choices.enumerated()), id: \.offset) { _, c in Text(verbatim: c.label).tag(c.value) }
            } label: {
                label
            }
        case "multichoice":
            Section {
                ForEach(Array((input.choices ?? []).enumerated()), id: \.offset) { _, c in
                    Toggle(isOn: Binding(
                        get: { values[input.name]?.arrayValue?.contains(.string(c.value)) ?? false },
                        set: { on in
                            var list = (values[input.name]?.arrayValue ?? []).filter { $0 != .string(c.value) }
                            if on { list.append(.string(c.value)) }
                            values[input.name] = .array(list)
                        })
                    ) { Text(verbatim: c.label) }
                }
            } header: {
                label
            }
        case "boolean":
            Toggle(isOn: Binding(get: { values[input.name]?.boolValue ?? false }, set: { values[input.name] = .bool($0) })) {
                label
            }
        case "date":
            if let set = values[input.name]?.stringValue {
                HStack {
                    DatePicker(selection: Binding(
                        get: { date(set) ?? Date() },
                        set: { values[input.name] = .string(day($0)) }), displayedComponents: .date) { label }
                    if input.required != true {
                        Button { values[input.name] = nil } label: {
                            Image(systemName: "xmark.circle.fill").accessibilityLabel("Clear")
                        }
                        .buttonStyle(.borderless).foregroundStyle(.secondary)
                    }
                }
            } else {
                LabeledContent {
                    Button("Add") { values[input.name] = .string(day(Date())) }
                } label: {
                    label
                }
            }
        case "number":
            TextField(text: Binding(get: { numbers[input.name, default: ""] }, set: { numbers[input.name] = $0 }),
                prompt: Text(verbatim: input.label)) { label }
                #if os(iOS)
                .keyboardType(.decimalPad)
                #endif
        default:
            TextField(text: text(input.name), prompt: Text(verbatim: input.label + (input.required == true ? " *" : ""))) {
                label
            }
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
    let input: Input
    let choose: (ID, String) -> Void
    @State private var query = ""
    @State private var choices: [(id: ID, label: String)] = []
    @State private var failed = false
    @Environment(PageContext.self) private var context
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        List {
            if input.required != true {
                Button("None") {
                    choose("", "None")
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
            if failed { Text("The choices could not be loaded.").foregroundStyle(.secondary) }
        }
        .searchable(text: $query)
        .navigationTitle(Text(verbatim: input.label))
        .task(id: query) {
            // Wait for a pause in typing before fetching.
            if !query.isEmpty { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled, let source = input.source else { return }
            do {
                choices = try await context.relationChoices(source, query: query)
                failed = false
            } catch {
                if !Task.isCancelled { failed = true }
            }
        }
    }
}

/// A file input: pick a file or photo, upload it (spec 11.1) and keep the upload id.
struct FileInput: View {
    let label: Text
    let name: String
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
                        Image(systemName: "xmark.circle.fill").accessibilityLabel("Remove")
                    }
                    .buttonStyle(.borderless).foregroundStyle(.secondary)
                } else {
                    Button("Choose file") { picking = true }
                    #if os(iOS)
                    PhotosPicker(selection: $photo, matching: .images) { Text("Photo") }
                    #endif
                }
            }
        } label: {
            label
            if failed { Text("The upload failed.").font(.caption).foregroundStyle(.red) }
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
