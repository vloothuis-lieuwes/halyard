/// What a frame does to a page.
public enum FrameResult: Equatable, Sendable {
    case page(Page)
    /// The client must fetch the page again.
    case reload
    /// Show `frame.gone` and do not reconnect.
    case gone
}

/// The page after frame f (spec 9).
public func applyFrame(_ page: Page, _ f: Frame) -> FrameResult {
    if f.gone != nil { return .gone }
    if let next = f.page { return .page(next) }
    if let edit = f.edit, f.reload != true {
        return applyEdit(page, edit, base: f.base, position: f.position).map(FrameResult.page) ?? .reload
    }
    guard f.reload != true, let patch = f.patch, (f.base ?? "").utf8.elementsEqual(page.position.utf8) else {
        return .reload
    }
    var out = page
    guard replace(&out, patch.blocks ?? [], patch.markup ?? [], patch.classes ?? [:]) else { return .reload }
    out.position = f.position
    return .page(out)
}

/// The frame that turns old into new for a client whose caps hold `edit@1`
/// (spec 9, 9.1): a patch when the structure is unchanged, an edit when one is
/// verified to give new, else the whole page.
public func diffEdit(_ old: Page, _ new: Page) -> Frame {
    let f = diff(old, new)
    guard f.page != nil, onlyPatchable(old, new), let edit = findEdit(old, new), (edit.ops?.count ?? 0) <= maxOps(old)
    else { return f }
    return Frame(position: new.position, base: old.position, edit: .of(edit))
}

/// The frame that turns old into new (spec 9): a patch when the structure is unchanged, else the whole page.
public func diff(_ old: Page, _ new: Page) -> Frame {
    guard samePageStructure(old, new), onlyPatchable(old, new) else {
        return Frame(position: new.position, page: new)
    }
    var patch = Patch()
    let blocks = zip(old.blocks, new.blocks).filter { !jsonEqual($0, $1) }.map(\.1)
    let markup = zip(old.markup ?? [], new.markup ?? []).filter { !jsonEqual($0, $1) }.map(\.1)
    let classes = (new.classes ?? [:]).filter { key, value in
        old.classes?[key].map { !jsonEqual($0, value) } ?? true
    }
    if !blocks.isEmpty { patch.blocks = blocks }
    if !markup.isEmpty { patch.markup = markup }
    if !classes.isEmpty { patch.classes = classes }
    return Frame(position: new.position, base: old.position, patch: patch)
}

private func samePageStructure(_ a: Page, _ b: Page) -> Bool {
    let am = a.markup ?? []
    let bm = b.markup ?? []
    return a.blocks.map(\.id) == b.blocks.map(\.id) && am.count == bm.count && zip(am, bm).allSatisfy(sameStructure)
}

private func onlyPatchable(_ a: Page, _ b: Page) -> Bool {
    func rest(_ p: Page) -> Page {
        var out = p
        out.blocks = []
        out.markup = nil
        out.classes = nil
        out.position = ""
        return out
    }
    return jsonEqual(rest(a), rest(b)) && (a.classes ?? [:]).keys.allSatisfy { b.classes?[$0] != nil }
}
