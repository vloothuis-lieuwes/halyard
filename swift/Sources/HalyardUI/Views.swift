import Halyard
import SwiftUI

/// One block: the registered view, the generic view or the unsupported
/// placeholder, inside its decorations, with its actions.
struct BlockRow: View {
    let block: Block
    @Environment(PageContext.self) private var context
    /// VoiceOver focus, which comes back to the row after an overlay page its action opened closed.
    @AccessibilityFocusState private var spoken: Bool
    /// The current entry when the page is a menu page (spec 10.6).
    @Environment(\.halyardCurrentEntry) private var current

    var body: some View {
        // None for a block that draws its own controls.
        let actions = context.rowActions(block.id)
        let marks = context.rowMarks(block.id)
        let primary = primaryOpen(actions)
        // The row itself opens the primary action, so the menu leaves it out.
        let more = actions.filter { $0.id != primary?.id }
        HStack(alignment: .top) {
            BlockContent(block: block)
                .frame(maxWidth: .infinity, alignment: .leading)
                .modifier(PrimaryTap(block: block.id, primary: primary))
            if !more.isEmpty || !marks.isEmpty { ActionMenu(actions: more, subject: block.id, marks: marks) }
            if primary != nil {
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
        }
        .modifier(MoveSource(key: context.keys.blocks[block.id]))
        .modifier(VisibleRow(block: block.id))
        .modifier(RowMenu(block: block.id, actions: actions, marks: marks, off: context.renderers.ownsControls(block)))
        .listRowBackground(context.highlighted == block.id || current == block.id ? Color.accentColor.opacity(0.15) : nil)
        .accessibilityAddTraits(current == block.id ? .isSelected : [])
        .selectionDisabled(!context.canSelect(block.id))
        .accessibilityFocused($spoken)
        // A row drawn only after the list scrolled to it takes focus as it appears.
        .onChange(of: context.returning, initial: true) { _, now in if now?.block == block.id { spoken = true } }
        .id(block.id)
    }

}

/// The context menu of a block row. A block that draws its own controls has none.
private struct RowMenu: ViewModifier {
    let block: ID
    let actions: [Action]
    let marks: [Mark]
    let off: Bool

    func body(content: Content) -> some View {
        if off {
            content
        } else {
            content.contextMenu { ActionButtons(actions: actions, subject: block, marks: marks) }
        }
    }
}

/// A tap on a block with a primary `open` action runs it, and a resting
/// touch reports intent to open (spec 10.3). A block without one gets no
/// gesture: a tap gesture on a list row takes the tap from the buttons and
/// links inside it, such as those of an input.
private struct PrimaryTap: ViewModifier {
    let block: ID
    let primary: Action?
    @Environment(PageContext.self) private var context

    func body(content: Content) -> some View {
        if let primary {
            content
                .contentShape(Rectangle())
                .onTapGesture { context.perform(primary, subject: block) }
                .modifier(PrefetchIntent(
                    path: { context.prefetchPath(primary, subject: block) },
                    intent: context.hooks.intent, leave: context.hooks.leave))
        } else {
            content
        }
    }
}

/// The registered view, the generic view or the unsupported placeholder of
/// a block, inside its decorations.
struct BlockContent: View {
    let block: Block
    @Environment(PageContext.self) private var context

    var body: some View { content }

    private var content: AnyView {
        let r = context.renderers
        let view: AnyView
        if let custom = r.blocks[block.type], let v = custom(block, context) {
            view = v
        } else if r.draws(.block, block.type),
            let decoded = r.catalog.decode(.block, block.type, block.props.map(JSONValue.object)), decoded.ok
        {
            view = AnyView(GenericBlock(block: block, catalog: r.catalog, props: decoded.value))
        } else {
            log.debug("unsupported block type \(block.type, privacy: .public)")
            view = AnyView(Unsupported(label: block.name, type: block.type))
        }
        return AnyView(r.decorate(view, .block, block.type, block.decor).reviewTarget(block.id))
    }
}

/// Draws any block from its manifest: label, then every declared prop that
/// has a value. Field lists show their fields with their field actions.
struct GenericBlock: View {
    @Environment(\.halyardStrings) private var s
    let block: Block
    let catalog: Catalog
    let props: Props
    @Environment(PageContext.self) private var context

    var body: some View {
        let types = catalog.propTypes(block.type) ?? [:]
        let names = types.keys.sorted { order($0) < order($1) }
        VStack(alignment: .leading, spacing: 4) {
            if let name = block.name { Text(verbatim: name).font(.headline) }
            ForEach(names, id: \.self) { name in
                if types[name] == fieldList {
                    ForEach(Array(props[name].list.enumerated()), id: \.offset) { _, entry in
                        FieldLine(subject: block.id, field: Baseline.Field(Optional(entry).object))
                    }
                } else if let text = describe(props[name], s), !text.isEmpty {
                    if name == "text" {
                        MarkedText(text: text, marks: context.marks(block.id)).font(.body).foregroundStyle(.secondary)
                    } else {
                        LabeledContent { Text(verbatim: text) } label: { Text(verbatim: humanize(name)) }
                            .font(.subheadline)
                    }
                }
            }
        }
    }

    /// Text first, field lists last, the rest by name.
    private func order(_ name: String) -> (Int, String) {
        (name == "text" ? 0 : catalog.propTypes(block.type)?[name] == fieldList ? 2 : 1, name)
    }
}

/// One field of a block, with a menu of its field actions.
public struct FieldLine: View {
    let subject: ID
    let field: Baseline.Field
    @Environment(PageContext.self) private var context
    @Environment(\.halyardStrings) private var s

    /// One field of block subject. Use it in custom block views.
    public init(subject: ID, field: Baseline.Field) {
        self.subject = subject
        self.field = field
    }

    public var body: some View {
        let actions = field.field.isEmpty ? [] : context.fieldActions(subject, ID(field.field))
        LabeledContent {
            HStack(spacing: 4) {
                Text(verbatim: s.shown(field))
                if !actions.isEmpty {
                    Menu {
                        ForEach(actions) { a in
                            Button { context.perform(a, subject: subject, field: ID(field.field)) } label: {
                                Text(verbatim: a.label)
                            }
                        }
                    } label: {
                        Image(systemName: "pencil.circle").accessibilityLabel(Text(verbatim: field.label))
                    }
                    .buttonStyle(.borderless)
                }
            }
        } label: {
            Text(verbatim: field.label)
        }
        .font(.subheadline)
    }
}

/// A block or markup the client cannot draw (spec 18.4).
struct Unsupported: View {
    @Environment(\.halyardStrings) private var s
    /// The label, when the item has one; never the id (spec 3, 18.4).
    let label: String?
    let type: String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let label { Text(verbatim: label).font(.headline) }
            Text(verbatim: "\(s(.unsupported)): \(type)").font(.caption).foregroundStyle(.secondary)
        }
    }
}

/// A "more" menu with actions.
public struct ActionMenu: View {
    @Environment(\.halyardStrings) private var s
    let actions: [Action]
    var subject: ID?
    var marks: [Mark] = []

    /// A menu of the actions on subject: the page when nil. With marks,
    /// it also lists each mark with its actions (spec 3.1).
    public init(actions: [Action], subject: ID? = nil, marks: [Mark] = []) {
        self.actions = actions
        self.subject = subject
        self.marks = marks
    }

    public var body: some View {
        Menu {
            ActionButtons(actions: actions, subject: subject, marks: marks)
        } label: {
            Image(systemName: "ellipsis.circle").accessibilityLabel(s(.actions))
        }
        .buttonStyle(.borderless)
    }
}

/// One button per action. The twin of a drop gesture lists its targets.
/// Then each mark of the block, by label in mark order, as a menu of its
/// actions, or as a disabled item when it has none (spec 3.1).
struct ActionButtons: View {
    @Environment(\.halyardStrings) private var s
    let actions: [Action]
    var subject: ID?
    var marks: [Mark] = []
    @Environment(PageContext.self) private var context

    var body: some View {
        groups
        if !marks.isEmpty {
            Section {
                ForEach(marks) { m in
                    let acts = context.markActions(m.id)
                    if acts.isEmpty {
                        Button {} label: { Text(verbatim: m.label) }.disabled(true)
                    } else {
                        Menu {
                            ForEach(acts) { a in
                                Button(role: isDanger(a) ? .destructive : nil) {
                                    context.perform(a, subject: m.id)
                                } label: {
                                    Text(verbatim: a.label)
                                }
                            }
                        } label: {
                            Text(verbatim: m.label)
                        }
                    }
                }
            }
        }
    }

    private var groups: some View {
        ForEach(actionGroups(actions)) { g in
            if let menu = g.menu {
                Menu {
                    ForEach(g.actions) { a in button(a) }
                } label: {
                    Text(verbatim: menu)
                }
            } else if let a = g.actions.first {
                button(a)
            }
        }
    }

    @ViewBuilder
    private func button(_ a: Action) -> some View {
        let isDrop = a.scope.level == "gesture" && a.scope.gesture == "drop"
        let targets = isDrop ? context.resolver?.dropTargets(a.id, subject ?? "") ?? [] : []
        if isDrop, !targets.isEmpty {
            Menu {
                ForEach(targets, id: \.self) { t in
                    Button { context.perform(a, subject: subject, target: t) } label: {
                        Text(verbatim: context.session.page?.markup?.first { $0.id == t }?.name ?? s(.item))
                    }
                }
            } label: {
                Text(verbatim: a.label)
            }
        } else {
            Button(role: isDanger(a) ? .destructive : nil) {
                context.perform(a, subject: subject)
            } label: {
                Text(verbatim: a.label)
            }
        }
    }
}

/// Whether an action is drawn as destructive: weight `danger` (spec 6.1.5).
func isDanger(_ a: Action) -> Bool { a.weight == "danger" }

/// The text of a decoded prop, or nil when it is not shown.
func describe(_ value: JSONValue?, _ s: UIStrings = .en) -> String? {
    switch value {
    case nil, .null?: nil
    case .string(let s)?: s
    case .bool(let b)?: b ? s(.yes) : s(.no)
    case .number(let n)?: n == n.rounded() && abs(n) < 1e15 ? String(Int64(n)) : String(n)
    case .array(let a)?: a.compactMap { describe($0, s) }.filter { !$0.isEmpty }.joined(separator: ", ")
    case .object(let o)?:
        o.keys.sorted().compactMap { k in describe(o[k], s).flatMap { $0.isEmpty ? nil : "\(humanize(k)): \($0)" } }
            .joined(separator: ", ")
    }
}

/// `dueDate` → `Due date`.
func humanize(_ name: String) -> String {
    var out = ""
    for c in name {
        if c.isUppercase, !out.isEmpty {
            out += " " + c.lowercased()
        } else {
            out.append(out.isEmpty ? Character(c.uppercased()) : c)
        }
    }
    return out
}

/// Actions in page order, those that share `props.menu` gathered into one
/// group at the place of the first of them. `props.menu` is a
/// halyard-components rule (vocabulary section 15); the core reads no
/// other action prop.
public struct ActionGroup: Identifiable {
    /// The menu label, or nil for a single action.
    public let menu: String?
    public let actions: [Action]
    public var id: String { menu.map { "menu:" + $0 } ?? "action:" + (actions.first?.id.string ?? "") }
}

public func actionGroups(_ actions: [Action]) -> [ActionGroup] {
    var out: [ActionGroup] = []
    var at: [String: Int] = [:]
    for a in actions {
        if let menu = a.props?["menu"]?.stringValue, !menu.isEmpty {
            if let i = at[menu] {
                out[i] = ActionGroup(menu: menu, actions: out[i].actions + [a])
            } else {
                at[menu] = out.count
                out.append(ActionGroup(menu: menu, actions: [a]))
            }
        } else {
            out.append(ActionGroup(menu: nil, actions: [a]))
        }
    }
    return out
}

/// The action a tap on a block row runs.
func primaryOpen(_ actions: [Action]) -> Action? {
    actions.first { $0.kind == "open" && !($0.to ?? "").isEmpty }
}
