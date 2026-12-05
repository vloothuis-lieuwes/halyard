private func has(_ caps: [String], _ name: String) -> Bool {
    caps.contains { $0 == name }
}

/// p as a server sends it to a client whose caps lack `nav@1` (spec 10.1).
public func navFallbackPage(_ p: Page) -> Page {
    guard (p.actions ?? []).contains(where: { $0.kind == "dismiss" || $0.intent != nil || $0.until != nil }) else { return p }
    var out = p
    out.actions = p.actions?.compactMap(navFallbackAction)
    return out
}

/// p as a server sends it for caps: without `nav@1` the nav fallback (10.1);
/// region entries whose type is not in caps removed, an emptied list stays empty (10.2.2); without `many@1` no `many`, so bulk
/// actions stay single-block actions (6.8); without `upload@1` no actions
/// on a form with a `file` input (6.5.2).
public func capsFallbackPage(_ p: Page, _ caps: [String]) -> Page {
    var out = has(caps, navCap) ? p : navFallbackPage(p)
    out.regions = out.regions.map { $0.filter { has(caps, $0.type) } }
    let many = has(caps, manyCap)
    let upload = has(caps, uploadCap)
    let r = upload ? nil : try? Resolver(p)
    if let actions = out.actions, (!many && actions.contains { $0.many != nil })
        || (r.map { r in actions.contains { r.targetsFileForm($0) } } ?? false) {
        out.actions = actions.compactMap { a in
            if r?.targetsFileForm(a) == true { return nil }
            var a = a
            if !many { a.many = nil }
            return a
        }
    }
    return out
}

/// s as a server sends it for caps: region entries whose type is not in
/// caps are removed (spec 10.2.2).
public func capsFallbackShell(_ s: Shell, _ caps: [String]) -> Shell {
    var out = s
    out.regions = s.regions.map { $0.filter { has(caps, $0.type) } }
    return out
}
