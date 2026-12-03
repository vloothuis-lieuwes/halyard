import Halyard
import SwiftUI

/// Asks for the inputs of an action's form (spec 6.5), then submits it.
struct FormSheet: View {
    let request: FormRequest
    @State private var values: [String: JSONValue] = [:]
    @State private var numbers: [String: String] = [:]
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
                    Button { submit() } label: { Text(verbatim: request.action.label) }.disabled(!complete)
                }
            }
        }
        .onAppear(perform: start)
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
            default: values[input.name] = .string(v.stringValue ?? describe(v) ?? "")
            }
        }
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
        request.inputs.allSatisfy { input in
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
        switch input.type {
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
