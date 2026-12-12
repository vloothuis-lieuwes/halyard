/// The page's canonical outline over the baseline (spec 13). Types outside
/// the baseline show as unsupported. Throws `InvalidPage` on an invalid page.
public func outline(_ page: Page) throws -> String {
    var lines: [String] = []
    func walk(_ n: TreeNode, _ indent: String) {
        for c in n.children {
            if let m = c.markup, m.isLayout {
                walk(c, indent)
            } else if let m = c.markup {
                let known = TypeName.same(m.kind, "halyard.section@1") || TypeName.same(m.kind, formType)
                lines.append(known ? "\(indent)# \(outlineName(m.id, m.label))" : "\(indent)# ! \(m.kind): \(outlineName(m.id, m.label))")
                walk(c, indent + "  ")
            } else if let b = c.block, TypeName.same(b.type, inputType), let input = FormInput(b) {
                let pairs = queryValues(input.type, input.initial) ?? []
                lines.append("\(indent)- \(outlineName(b.id, b.label))" + (pairs.isEmpty ? "" : ": " + pairs.joined(separator: ", ")))
            } else if let b = c.block {
                guard TypeName.same(b.type, "halyard.entry@1"), let e = Baseline.EntryV1.decode(b.props) else {
                    lines.append("\(indent)- ! \(b.type): \(outlineName(b.id, b.label))")
                    continue
                }
                lines.append("\(indent)- \(outlineName(b.id, b.label))")
                for f in e.fields where !f.value.isEmpty { lines.append("\(indent)  \(f.label): \(f.value)") }
                if !e.text.isEmpty { lines.append("\(indent)  > \(e.text)") }
            }
        }
    }
    walk(try tree(page), "")
    let names = Dictionary(page.blocks.map { ($0.id, outlineName($0.id, $0.label)) }, uniquingKeysWith: { _, last in last })
    for l in page.links ?? [] {
        guard let from = names[l.from], let to = names[l.to] else { continue }
        let head = TypeName.same(l.kind, "halyard.related@1") ? "link \(l.name)" : "link ! \(l.kind)"
        lines.append("\(head): \(from) -> \(to)")
    }
    for f in readFacts(page).facts { lines.append("fact \(f.label): \(f.value)") }
    for w in page.warnings ?? [] { lines.append("warning \(w.code): \(w.detail ?? "")") }
    return lines.map { $0 + "\n" }.joined()
}

/// The label of an item in the outline text: its label, or its id when the
/// label is empty. Only the outline does this; it is for tests, agents and
/// developer tools, never shown to the user (spec 3, 13).
func outlineName(_ id: ID, _ label: String?) -> String {
    nameOf(label) ?? id.string
}
