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
                .confirmationDialog("", isPresented: Binding(get: { choice != nil }, set: { if !$0 { choice = nil } })) {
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

    /// The text cut at every mark end, each piece with the marks that cover it.
    var segments: [(text: String, covering: [Int])] {
        let scalars = Array(text.unicodeScalars)
        var cuts = Set([0, scalars.count])
        for m in marks {
            cuts.insert(m.start)
            cuts.insert(m.end)
        }
        let points = cuts.filter { $0 >= 0 && $0 <= scalars.count }.sorted()
        return zip(points, points.dropFirst()).map { a, b in
            var v = String.UnicodeScalarView()
            v.append(contentsOf: scalars[a..<b])
            let covering = marks.indices.filter { marks[$0].start <= a && b <= marks[$0].end }
            return (String(v), covering)
        }
    }

    private var attributed: AttributedString {
        var out = AttributedString()
        for s in segments {
            var piece = AttributedString(s.text)
            if !s.covering.isEmpty {
                piece.backgroundColor = Color.yellow.opacity(0.35)
                piece.link = URL(string: "halyard-mark:" + s.covering.map(String.init).joined(separator: ","))
                piece.underlineStyle = Text.LineStyle.single
            }
            out += piece
        }
        return out
    }

    private func tapped(_ url: URL) {
        let picked = url.absoluteString.dropFirst("halyard-mark:".count).split(separator: ",")
            .compactMap { Int($0) }.filter { marks.indices.contains($0) }.map { marks[$0] }
        let pairs = picked.flatMap { m in context.markActions(m.id).map { (m, $0) } }
        if pairs.count == 1 {
            context.perform(pairs[0].1, subject: pairs[0].0.id)
        } else if pairs.count > 1 {
            choice = picked
        }
    }
}
