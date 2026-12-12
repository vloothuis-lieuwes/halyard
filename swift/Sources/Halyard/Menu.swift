/// The most main entries a client honours (spec 10.6).
public let maxMainEntries = 3

/// One entry of a menu page (spec 10.6): a block with an entry action whose
/// filled `to` follows the path rules of 10.1.
public struct MenuEntry: Equatable, Sendable {
    /// The block's id.
    public var id: ID
    /// The block's label; a block without one is no entry (spec 3).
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
                let to = fill(a, subject: b.id), validPath(to),
                // A block without a label is no entry: an id is never shown (spec 3).
                let label = b.name
            else { continue }
            out.append(MenuEntry(id: b.id, label: label, path: to, action: a))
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

    /// The blocks whose entry action's filled `to` breaks the path rules of
    /// 10.1 (spec 10.6): they give no entry, and a client reports them.
    public func badMenuEntries() -> [ID] {
        page.blocks.compactMap { b in
            guard let a = blockActions(b.id).first(where: { $0.kind == "open" && $0.scope.level == "block" }) else { return nil }
            return fill(a, subject: b.id).map(validPath) == true ? nil : b.id
        }
    }

    /// Whether the menu page has more than `maxMainEntries` entries that
    /// the main rule makes main, counted before the limit and before
    /// repeated paths are removed (spec 10.6). A strict check reports it.
    public func tooManyMainEntries() -> Bool {
        menuEntries().filter(\.isMain).count > maxMainEntries
    }

    /// The current entry for a screen at path (spec 10.6): the entry whose
    /// path without its query equals path without its query; else the one
    /// whose path, without its query, followed by `/` is the longest prefix
    /// of it; with a tie, the first. An entry whose entry action has
    /// `region` is never current. Pass the anchor's path (10.2.4).
    public func currentEntry(path: String) -> MenuEntry? {
        let at = pathPart(path)
        var best: (entry: MenuEntry, length: Int)?
        for e in menuEntries() where (e.action.region ?? "").isEmpty {
            let p = pathPart(e.path)
            if p == at { return e }
            if at.hasPrefix(p + "/"), p.count > (best?.length ?? -1) { best = (e, p.count) }
        }
        return best?.entry
    }

    /// The blocks of a menu page that would be entries but have no label
    /// (spec 3, 10.6). They are left out; a client reports them.
    public func unnamedMenuEntries() -> [ID] {
        page.blocks.compactMap { b in
            guard b.name == nil, let a = blockActions(b.id).first(where: { $0.kind == "open" && $0.scope.level == "block" }),
                let to = fill(a, subject: b.id), validPath(to)
            else { return nil }
            return b.id
        }
    }

    /// The problems a library's strict check reports for a menu page (spec
    /// 10.6): too many main entries, blocks whose entry action breaks the
    /// path rules, and entries without a label.
    public func menuProblems() -> [String] {
        var out: [String] = []
        if tooManyMainEntries() { out.append("menu page has more than \(maxMainEntries) main entries") }
        for id in badMenuEntries() { out.append("menu block \(id.string): entry action breaks the path rules") }
        for id in unnamedMenuEntries() { out.append("menu block \(id.string): entry has no label") }
        return out
    }
}

/// p without its query.
private func pathPart(_ p: String) -> String {
    p.firstIndex(of: "?").map { String(p[..<$0]) } ?? p
}
