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
                lines.append(known ? "\(indent)# \(m.name)" : "\(indent)# ! \(m.kind): \(m.name)")
                walk(c, indent + "  ")
            } else if let b = c.block, TypeName.same(b.type, inputType), let input = FormInput(b) {
                let pairs = queryValues(input.type, input.initial) ?? []
                lines.append("\(indent)- \(b.name)" + (pairs.isEmpty ? "" : ": " + pairs.joined(separator: ", ")))
            } else if let b = c.block {
                guard TypeName.same(b.type, "halyard.entry@1"), let e = Baseline.EntryV1.decode(b.props) else {
                    lines.append("\(indent)- ! \(b.type): \(b.name)")
                    continue
                }
                lines.append("\(indent)- \(b.name)")
                for f in e.fields where !f.value.isEmpty { lines.append("\(indent)  \(f.label): \(f.value)") }
                if !e.text.isEmpty { lines.append("\(indent)  > \(e.text)") }
            }
        }
    }
    walk(try tree(page), "")
    let names = Dictionary(page.blocks.map { ($0.id, $0.name) }, uniquingKeysWith: { _, last in last })
    for l in page.links ?? [] {
        guard let from = names[l.from], let to = names[l.to] else { continue }
        let head = TypeName.same(l.kind, "halyard.related@1") ? "link \(l.name)" : "link ! \(l.kind)"
        lines.append("\(head): \(from) -> \(to)")
    }
    for f in readFacts(page).facts { lines.append("fact \(f.label): \(f.value)") }
    for w in page.warnings ?? [] { lines.append("warning \(w.code): \(w.detail ?? "")") }
    return lines.map { $0 + "\n" }.joined()
}
