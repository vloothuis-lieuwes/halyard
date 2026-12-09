import Halyard
import SwiftUI

/// The page's facts in a row under the navigation bar (spec 2.2, 2.7). The
/// row wraps and is never hidden, so it shows while the large title
/// collapses, in sheets and in region pages. A fact whose action the page
/// offers now is a button that runs it; any other fact is plain text, and so
/// is every fact of a page that is gone or held.
struct FactsRow: View {
    @Environment(PageContext.self) private var context
    /// The page is kept on view while the next one loads: its facts run nothing.
    var held = false

    var body: some View {
        let session = context.session
        if let page = session.page {
            let facts = context.shownFacts(page)
            if !facts.isEmpty {
                let offered = held || session.gone != nil ? [] : context.pageActions
                FlowLayout(spacing: 8, lineSpacing: 6) {
                    ForEach(Array(facts.enumerated()), id: \.offset) { _, f in
                        FactView(fact: f, action: f.action.flatMap { id in offered.first { $0.id == id } })
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal)
                .padding(.vertical, 6)
                .background(.bar)
            }
        }
    }
}

extension PageContext {
    /// The facts to show for page (`readFacts`). Their problems go to the
    /// log once per page position (spec 19).
    func shownFacts(_ page: Page) -> [Fact] {
        let (facts, problems) = readFacts(page)
        if !problems.isEmpty, factsLogged != page.position {
            factsLogged = page.position
            for p in problems {
                log.warning("page fact \(p.path, privacy: .public): \(p.code, privacy: .public)")
            }
        }
        return facts
    }
}

/// One fact. A toned fact shows its value in a tinted capsule; a neutral one
/// shows its label and value. Its accessible name is "label, value" either
/// way. Text is drawn verbatim: no Markdown, no links.
struct FactView: View {
    @Environment(PageContext.self) private var context
    let fact: Fact
    /// The offered page action the fact runs, if any.
    let action: Action?

    var body: some View {
        let name = "\(fact.label), \(fact.value)"
        if let action {
            Button { context.perform(action) } label: { content }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: name))
                .accessibilityHint(Text(verbatim: action.label))
                .help(Text(verbatim: "\(fact.label): \(action.label)"))
        } else {
            content
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: name))
                .help(Text(verbatim: fact.label))
        }
    }

    @ViewBuilder private var content: some View {
        if let tint = toneColor(fact.tone) {
            Text(verbatim: fact.value)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(tint)
                .padding(.horizontal, 10)
                .padding(.vertical, 3)
                .background(tint.opacity(0.15), in: Capsule())
                .overlay { if action != nil { Capsule().strokeBorder(tint.opacity(0.4)) } }
        } else {
            HStack(spacing: 4) {
                Text(verbatim: fact.label).foregroundStyle(.secondary)
                Text(verbatim: fact.value).foregroundStyle(action == nil ? Color.primary : Color.accentColor)
            }
            .font(.subheadline)
        }
    }
}

/// The tint of a tone, or nil for neutral.
func toneColor(_ tone: Tone) -> Color? {
    switch tone {
    case .neutral: nil
    case .info: .blue
    case .active: .teal
    case .waiting: .purple
    case .success: .green
    case .warning: .orange
    case .danger: .red
    }
}

/// Lays its children out in rows, left to right, wrapping to a new row when
/// the next child does not fit. A child wider than the row gets the row's
/// width.
struct FlowLayout: Layout {
    var spacing: CGFloat = 8
    var lineSpacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let rows = arrange(width: proposal.width ?? .infinity, subviews)
        let width = rows.map { $0.width }.max() ?? 0
        let height = rows.reduce(0) { $0 + $1.height } + lineSpacing * CGFloat(max(rows.count - 1, 0))
        return CGSize(width: proposal.width.map { min($0, width) } ?? width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for row in arrange(width: bounds.width, subviews) {
            var x = bounds.minX
            for (i, size) in zip(row.items, row.sizes) {
                subviews[i].place(at: CGPoint(x: x, y: y + (row.height - size.height) / 2),
                    proposal: ProposedViewSize(size))
                x += size.width + spacing
            }
            y += row.height + lineSpacing
        }
    }

    private struct Row {
        var items: [Int] = []
        var sizes: [CGSize] = []
        var width: CGFloat = 0
        var height: CGFloat = 0
    }

    private func arrange(width: CGFloat, _ subviews: Subviews) -> [Row] {
        var rows: [Row] = []
        var row = Row()
        for i in subviews.indices {
            var size = subviews[i].sizeThatFits(.unspecified)
            if size.width > width {
                size = subviews[i].sizeThatFits(ProposedViewSize(width: width, height: nil))
                size.width = min(size.width, width)
            }
            let next = row.items.isEmpty ? size.width : row.width + spacing + size.width
            if !row.items.isEmpty, next > width {
                rows.append(row)
                row = Row()
            }
            row.width = row.items.isEmpty ? size.width : row.width + spacing + size.width
            row.height = max(row.height, size.height)
            row.items.append(i)
            row.sizes.append(size)
        }
        if !row.items.isEmpty { rows.append(row) }
        return rows
    }
}
