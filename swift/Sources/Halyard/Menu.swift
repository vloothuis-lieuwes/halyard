/// The most main entries a client honours (spec 10.6).
public let maxMainEntries = 3

/// One entry of a menu page (spec 10.6): a block with an entry action whose
/// filled `to` follows the path rules of 10.1.
public struct MenuEntry: Equatable, Sendable {
    /// The block's id.
    public var id: ID
    /// The block's label, else its id.
    public var label: String
    /// The filled `to` of the entry action.
    public var path: String
    /// The entry action: its `region`, `intent`, `weight`, `key` and `prefetch` apply.
    public var action: Action

    public init(id: ID, label: String, path: String, action: Action) {
        self.id = id
        self.label = label
        self.path = path
        self.action = action
    }

    /// Whether it is a main entry: weight `main`, no `region`, and an intent other than `task`.
    public var isMain: Bool {
        action.weight == "main" && (action.region ?? "").isEmpty && action.intent != "task"
    }
}

/// The menu of a screen whose page is page (spec 10.6): the page's `menu`,
/// else the shell's. A `menu` that breaks the path rules of 10.1 counts as
/// absent. Nil when the screen has no menu. Pass only the page of a screen:
/// a `menu` on a region page or a menu page is ignored.
public func menuOf(_ shell: Shell?, _ page: Page?) -> String? {
    if let m = page?.menu, validPath(m) { return m }
    if let m = shell?.menu, validPath(m) { return m }
    return nil
}

extension Resolver {
    /// The entries of a menu page, in block order (spec 10.6). The entry
    /// action of a block is its first offered block action of kind `open`;
    /// a block whose entry action's filled `to` breaks the path rules gives
    /// no entry, and no later action takes its place.
    public func menuEntries() -> [MenuEntry] {
        var out: [MenuEntry] = []
        for b in page.blocks {
            guard let a = blockActions(b.id).first(where: { $0.kind == "open" && $0.scope.level == "block" }),
                let to = fill(a, subject: b.id), validPath(to)
            else { continue }
            out.append(MenuEntry(id: b.id, label: b.name, path: to, action: a))
        }
        return out
    }

    /// The main entries a client honours (spec 10.6): at most
    /// `maxMainEntries`, in block order, each with a path no earlier one has.
    public func mainEntries() -> [MenuEntry] {
        var out: [MenuEntry] = []
        for e in menuEntries() where e.isMain && out.count < maxMainEntries && !out.contains(where: { $0.path == e.path }) {
            out.append(e)
        }
        return out
    }

    /// The usable navigation keys of a menu page, from key to entry path
    /// (spec 10.4): valid keys of entry actions, each from the first entry
    /// that carries it.
    public func menuKeys() -> [String: String] {
        var out: [String: String] = [:]
        for e in menuEntries() {
            if let k = e.action.key, validNavKey(k), out[k] == nil { out[k] = e.path }
        }
        return out
    }

    /// The problems a library's strict check reports for a menu page
    /// (spec 10.6): more than `maxMainEntries` main entries.
    public func menuProblems() -> [String] {
        let n = menuEntries().filter(\.isMain).count
        return n > maxMainEntries ? ["menu page has \(n) main entries; a client honours \(maxMainEntries)"] : []
    }
}
