/// A decoration a client draws: its canonical name and its decoded props.
public struct Decorated: Codable, Equatable, Sendable {
    public var name: String
    public var props: Props
}

/// The decorations a client draws on a page's title, outermost first (spec
/// 20.3, 20.4).
public func pageDecorFor(_ catalog: Catalog, renders: (String) -> Bool, _ decor: [Decoration]?) -> [Decorated] {
    (decor ?? []).compactMap { d in
        guard renders(d.name), catalog.decorationAppliesToPage(d.name),
            let r = catalog.decode(.decoration, d.name, d.props.map(JSONValue.object)), r.ok
        else { return nil }
        return Decorated(name: d.name, props: r.value)
    }
}

/// The decorations a client draws on an item, outermost first (spec 20.3).
public func decorFor(_ catalog: Catalog, renders: (String) -> Bool, _ kind: Kind, _ type: String,
    _ decor: [Decoration]?) -> [Decorated]
{
    (decor ?? []).compactMap { d in
        guard renders(d.name), catalog.decorationApplies(d.name, kind, type),
            let r = catalog.decode(.decoration, d.name, d.props.map(JSONValue.object)), r.ok
        else { return nil }
        return Decorated(name: d.name, props: r.value)
    }
}
