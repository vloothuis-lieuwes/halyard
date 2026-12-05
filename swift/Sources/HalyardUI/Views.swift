import Halyard
import SwiftUI

/// One block: the registered view, the generic view or the unsupported
/// placeholder, inside its decorations, with its actions.
struct BlockRow: View {
    let block: Block
    @Environment(PageContext.self) private var context

    var body: some View {
        let actions = context.blockActions(block.id)
        let primary = actions.first { $0.kind == "open" && !($0.to ?? "").isEmpty }
        HStack(alignment: .top) {
            BlockContent(block: block)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .onTapGesture { if let primary { context.perform(primary, subject: block.id) } }
                .modifier(PrefetchIntent(
                    path: { primary.flatMap { context.prefetchPath($0, subject: block.id) } },
                    intent: context.hooks.intent, leave: context.hooks.leave))
            if !actions.isEmpty { ActionMenu(actions: actions, subject: block.id) }
            if primary != nil {
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
            }
        }
        .modifier(MoveSource(key: context.keys.blocks[block.id]))
        .contextMenu { ActionButtons(actions: actions, subject: block.id) }
        .listRowBackground(context.highlighted == block.id ? Color.accentColor.opacity(0.15) : nil)
        .selectionDisabled(!context.canSelect(block.id))
        .id(block.id)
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
        if let custom = r.blocks[TypeName.canonical(block.type)], let v = custom(block, context) {
            view = v
        } else if r.draws(.block, block.type),
            let decoded = r.catalog.decode(.block, block.type, block.props.map(JSONValue.object)), decoded.ok
        {
            view = AnyView(GenericBlock(block: block, catalog: r.catalog, props: decoded.value))
        } else {
            log.debug("unsupported block type \(TypeName.canonical(block.type), privacy: .public)")
            view = AnyView(Unsupported(label: block.name, type: block.type))
        }
        return r.decorate(view, .block, block.type, block.decor)
    }
}

/// Draws any block from its manifest: label, then every declared prop that
/// has a value. Field lists show their fields with their field actions.
struct GenericBlock: View {
    let block: Block
    let catalog: Catalog
    let props: Props
    @Environment(PageContext.self) private var context

    var body: some View {
        let types = catalog.propTypes(block.type) ?? [:]
        let names = types.keys.sorted { order($0) < order($1) }
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: block.name).font(.headline)
            ForEach(names, id: \.self) { name in
                if types[name] == fieldList {
                    ForEach(Array(props[name].list.enumerated()), id: \.offset) { _, entry in
                        FieldLine(subject: block.id, field: Baseline.Field(Optional(entry).object))
                    }
                } else if let text = describe(props[name]), !text.isEmpty {
                    if name == "text" {
                        Text(verbatim: text).font(.body).foregroundStyle(.secondary)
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

    /// One field of block subject. Use it in custom block views.
    public init(subject: ID, field: Baseline.Field) {
        self.subject = subject
        self.field = field
    }

    public var body: some View {
        let actions = field.field.isEmpty ? [] : context.fieldActions(subject, ID(field.field))
        LabeledContent {
            HStack(spacing: 4) {
                Text(verbatim: field.value)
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
    let label: String
    let type: String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: label).font(.headline)
            Text(verbatim: "Unsupported: \(TypeName.canonical(type))").font(.caption).foregroundStyle(.secondary)
        }
    }
}

/// A "more" menu with actions.
public struct ActionMenu: View {
    let actions: [Action]
    var subject: ID?

    /// A menu of the actions on subject: the page when nil.
    public init(actions: [Action], subject: ID? = nil) {
        self.actions = actions
        self.subject = subject
    }

    public var body: some View {
        Menu {
            ActionButtons(actions: actions, subject: subject)
        } label: {
            Image(systemName: "ellipsis.circle").accessibilityLabel("Actions")
        }
        .buttonStyle(.borderless)
    }
}

/// One button per action. The twin of a drop gesture lists its targets.
struct ActionButtons: View {
    let actions: [Action]
    var subject: ID?
    @Environment(PageContext.self) private var context

    var body: some View {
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
        if isDrop, (a.form ?? []).isEmpty, !targets.isEmpty {
            Menu {
                ForEach(targets, id: \.self) { t in
                    Button { context.perform(a, subject: subject, target: t) } label: {
                        Text(verbatim: context.session.page?.markup?.first { $0.id == t }?.name ?? t.string)
                    }
                }
            } label: {
                Text(verbatim: a.label)
            }
        } else {
            Button(role: a.weight == "decline" ? .destructive : nil) {
                context.perform(a, subject: subject)
            } label: {
                Text(verbatim: a.label)
            }
        }
    }
}

/// The text of a decoded prop, or nil when it is not shown.
func describe(_ value: JSONValue?) -> String? {
    switch value {
    case nil, .null?: nil
    case .string(let s)?: s
    case .bool(let b)?: b ? "Yes" : "No"
    case .number(let n)?: n == n.rounded() && abs(n) < 1e15 ? String(Int64(n)) : String(n)
    case .array(let a)?: a.compactMap(describe).filter { !$0.isEmpty }.joined(separator: ", ")
    case .object(let o)?:
        o.keys.sorted().compactMap { k in describe(o[k]).flatMap { $0.isEmpty ? nil : "\(humanize(k)): \($0)" } }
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

/// Reports intent to open a path, for a prefetch (spec 10.3): a touch down,
/// or a pointer that rests on the view.
struct PrefetchIntent: ViewModifier {
    let path: () -> String?
    let intent: (String) -> Void
    var leave: (String) -> Void = { _ in }

    func body(content: Content) -> some View {
        content
            // Never performs: it only reports the press, and the tap still works.
            .onLongPressGesture(minimumDuration: 3600, perform: {}, onPressingChanged: { down in
                if down, let p = path() { intent(p) }
            })
            .onHover { over in
                if let p = path() { over ? intent(p) : leave(p) }
            }
    }
}

/// A plain button that reports the press, for a prefetch.
struct PrefetchButtonStyle: ButtonStyle {
    let pressed: () -> Void

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .opacity(configuration.isPressed ? 0.5 : 1)
            .onChange(of: configuration.isPressed) { _, down in
                if down { pressed() }
            }
    }
}
