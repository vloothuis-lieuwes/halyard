import Halyard
import HalyardUI
import SwiftUI

/// A custom view for tasks.task@1. Server text is shown verbatim.
struct TaskView: View {
    let item: BlockItem<Tasks.TaskV1>

    var body: some View {
        let task = item.props
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Image(systemName: icon(task.status)).foregroundStyle(color(task.status))
                Text(verbatim: (item.name ?? "")).font(.headline).strikethrough(task.status == .done)
                Spacer()
                if task.priority == .high {
                    Text("High").font(.caption.bold()).padding(.horizontal, 6).padding(.vertical, 2)
                        .background(.red.opacity(0.15), in: Capsule()).foregroundStyle(.red)
                }
            }
            if !task.due.isEmpty {
                Label { Text(verbatim: task.due) } icon: { Image(systemName: "calendar") }
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(task.fields.enumerated()), id: \.offset) { _, field in
                FieldLine(subject: item.id, field: field)
            }
        }
        .padding(.vertical, 2)
    }

    private func icon(_ s: Tasks.TaskV1.StatusValue) -> String {
        switch s {
        case .todo: "circle"
        case .doing: "circle.lefthalf.filled"
        case .done: "checkmark.circle.fill"
        }
    }

    private func color(_ s: Tasks.TaskV1.StatusValue) -> Color {
        switch s {
        case .todo: .secondary
        case .doing: .orange
        case .done: .green
        }
    }
}
