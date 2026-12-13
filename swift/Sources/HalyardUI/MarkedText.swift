import Halyard
import SwiftUI

/// A block's plain text with its marks drawn as a background (spec 3.1).
///
/// A tap on marked text runs the mark's only action. Where several marks
/// cover the tapped text, or a mark has several actions, it asks which
/// mark and action to run. The text itself is unchanged. The block's menu
/// lists every mark too, so no mark depends on the pointer.
public struct MarkedText: View {
    let text: String
    let marks: [Mark]
    @Environment(PageContext.self) private var context
    @State private var choice: [Mark]?
    @State private var title = ""

    /// text with marks, whose offsets count the code points of text.
    public init(text: String, marks: [Mark]) {
        self.text = text
        self.marks = marks
    }

    public var body: some View {
        if marks.isEmpty {
            Text(verbatim: text)
        } else {
            Text(attributed)
                .environment(\.openURL, OpenURLAction { url in
                    tapped(url)
                    return .handled
                })
                .confirmationDialog(
                    Text(verbatim: title), isPresented: Binding(get: { choice != nil }, set: { if !$0 { choice = nil } }),
                    titleVisibility: .visible
                ) {
                    ForEach(choice ?? []) { m in
                        ForEach(context.markActions(m.id)) { a in
                            Button(role: a.weight == "danger" ? .destructive : nil) {
                                context.perform(a, subject: m.id)
                            } label: {
                                Text(verbatim: "\(m.label): \(a.label)")
                            }
                        }
                    }
                }
        }
    }

    /// The text cut at every mark end, each piece with the indices of the
    /// marks that cover it, in mark order. One sweep over the sorted ends,
    /// so the work grows with the text plus the marks times the pieces
    /// they cover, never with every mark for every piece.
    var segments: [(text: String, covering: [Int])] {
        let scalars = Array(text.unicodeScalars)
        let n = scalars.count
        // Events per point: marks that start there and marks that end there.
        var starts: [Int: [Int]] = [:]
        var ends: [Int: [Int]] = [:]
        for (i, m) in marks.enumerated() where m.start >= 0 && m.end <= n && m.start < m.end {
            starts[m.start, default: []].append(i)
            ends[m.end, default: []].append(i)
        }
        let points = Set([0, n]).union(starts.keys).union(ends.keys).sorted()
        var active = Set<Int>()
        var out: [(text: String, covering: [Int])] = []
        for (a, b) in zip(points, points.dropFirst()) {
            for i in ends[a] ?? [] { active.remove(i) }
            for i in starts[a] ?? [] { active.insert(i) }
            var v = String.UnicodeScalarView()
            v.append(contentsOf: scalars[a..<b])
            out.append((String(v), active.sorted()))
        }
        return out
    }

    /// The label of a piece covered by marks: the first mark's label, plus
    /// how many more cover it, so the text stays short however many do.
    func runLabel(_ covering: [Int]) -> String {
        guard let first = covering.first, marks.indices.contains(first) else { return "" }
        let more = covering.count - 1
        return more > 0 ? "\(marks[first].label) +\(more) more" : marks[first].label
    }

    private var attributed: AttributedString {
        var out = AttributedString()
        for (k, s) in segments.enumerated() {
            var piece = AttributedString(s.text)
            if !s.covering.isEmpty {
                piece.backgroundColor = Color.yellow.opacity(0.35)
                // The piece's index: the link stays short however many marks cover it.
                piece.link = URL(string: "halyard-mark:\(k)")
                piece.underlineStyle = Text.LineStyle.single
            }
            out += piece
        }
        return out
    }

    private func tapped(_ url: URL) {
        let all = segments
        guard let k = Int(url.absoluteString.dropFirst("halyard-mark:".count)), all.indices.contains(k) else { return }
        title = runLabel(all[k].covering)
        let picked = all[k].covering.map { marks[$0] }
        let pairs = picked.flatMap { m in context.markActions(m.id).map { (m, $0) } }
        // A mark does not say what a vocabulary kind on it does, so the user picks that from the list (spec 6.1.4).
        if pairs.count == 1, pairs[0].1.kind.flatMap({ TypeName($0) }) == nil {
            context.perform(pairs[0].1, subject: pairs[0].0.id)
        } else if !pairs.isEmpty {
            choice = picked
        }
    }
}
