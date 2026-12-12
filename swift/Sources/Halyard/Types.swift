/// Core version this package implements.
public let halyardVersion = "2.1"

/// The data of a type, as its manifest declares. The core reads no key inside it.
public typealias Props = [String: JSONValue]

/// One screen's content (spec 2).
public struct Page: Codable, Equatable, Sendable {
    public var halyard: String
    public var path: String
    public var title: String
    public var subject: ID?
    public var position: String
    public var lens: String?
    public var props: Props?
    public var blocks: [Block]
    public var markup: [Markup]?
    public var links: [Link]?
    public var actions: [Action]?
    public var classes: [ID: BlockClass]?
    public var warnings: [Problem]?
    /// Short facts about the page, shown with the title (spec 2.2), as
    /// sent. `readFacts` gives the facts a client keeps. A value that is not
    /// a list reads as absent.
    public var facts: [JSONValue]?
    /// The regions of this screen (spec 10.2). Nil: the shell's. Empty: none.
    public var regions: [Region]?
    /// The path of this screen's menu page, in place of the shell's (spec
    /// 10.6). `menuOf` gives the menu a client uses.
    public var menu: String?
    /// Decorations of the page, drawn with its title where it heads the
    /// screen (spec 20.4). A list that does not decode reads as absent.
    public var decor: [Decoration]?

    public init(
        halyard: String = halyardVersion, path: String, title: String, position: String, blocks: [Block] = []
    ) {
        self.halyard = halyard
        self.path = path
        self.title = title
        self.position = position
        self.blocks = blocks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        halyard = try c.decodeIfPresent(String.self, forKey: .halyard) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        subject = try c.decodeIfPresent(ID.self, forKey: .subject)
        position = try c.decodeIfPresent(String.self, forKey: .position) ?? ""
        lens = try c.decodeIfPresent(String.self, forKey: .lens)
        props = try c.decodeIfPresent(Props.self, forKey: .props)
        blocks = try c.decodeIfPresent([Block].self, forKey: .blocks) ?? []
        markup = try c.decodeIfPresent([Markup].self, forKey: .markup)
        links = try c.decodeIfPresent([Link].self, forKey: .links)
        actions = try c.decodeIfPresent([Action].self, forKey: .actions)
        classes = try c.decodeIfPresent([ID: BlockClass].self, forKey: .classes)
        warnings = try c.decodeIfPresent([Problem].self, forKey: .warnings)
        facts = (try? c.decodeIfPresent(JSONValue.self, forKey: .facts))?.arrayValue
        regions = try c.decodeIfPresent([Region].self, forKey: .regions)
        menu = (try? c.decodeIfPresent(String.self, forKey: .menu)) ?? nil
        decor = (try? c.decodeIfPresent([Decoration].self, forKey: .decor)) ?? nil
    }
}

/// One item on a page (spec 3).
public struct Block: Codable, Equatable, Sendable, Identifiable {
    public var id: ID
    public var type: String
    public var label: String?
    /// Pairs the block with the same thing on another page (spec 4.5). Kept
    /// raw, so a value that is not a string reads as absent instead of failing.
    public var match: JSONValue?
    public var props: Props?
    public var `class`: ID?
    public var v: [ID: String]?
    public var decor: [Decoration]?
    /// Passages of the block's text (spec 3.1). Kept raw, so a malformed
    /// entry or a value that is not a list does not fail the page. Read
    /// them with `marks(_:)`.
    public var marks: JSONValue?

    public init(id: ID, type: String, label: String? = nil, props: Props? = nil) {
        self.id = id
        self.type = type
        self.label = label
        self.props = props
    }
}

/// A stand-off annotation over a range of blocks (spec 4).
public struct Markup: Codable, Equatable, Sendable, Identifiable {
    public var id: ID
    public var kind: String
    public var label: String?
    /// Pairs the markup with the same thing on another page (spec 4.5). Kept raw.
    public var match: JSONValue?
    public var parent: ID?
    public var start: ID?
    public var end: ID?
    public var at: ID?
    public var props: Props?
    /// Version tokens per field, for the preconditions of a form (spec 6.5).
    public var v: [ID: String]?
    public var decor: [Decoration]?

    public init(id: ID, kind: String, label: String? = nil) {
        self.id = id
        self.kind = kind
        self.label = label
    }
}

/// A presentation effect on a block or markup (spec 20). A client may always ignore one.
public struct Decoration: Codable, Equatable, Sendable {
    public var name: String
    public var props: Props?
}

/// A typed edge between two blocks (spec 5).
public struct Link: Codable, Equatable, Sendable, Identifiable {
    public var id: ID
    public var kind: String
    public var label: String?
    public var from: ID
    public var to: ID
    public var props: Props?
}

/// Where an action applies (spec 6.2).
public struct Scope: Codable, Equatable, Sendable {
    public var level: String
    /// One id or a selector object.
    public var target: JSONValue?
    public var field: ID?
    public var gesture: String?

    public init(level: String, target: JSONValue? = nil, field: ID? = nil, gesture: String? = nil) {
        self.level = level
        self.target = target
        self.field = field
        self.gesture = gesture
    }
}

/// Something the user may do (spec 6.1). `kind` says what it does; the
/// members after `key` belong to kinds, and a reader ignores those that do
/// not belong to the action's kind.
public struct Action: Codable, Equatable, Sendable, Identifiable {
    public var id: ID
    /// `open`, `submit`, `dismiss` or a vocabulary kind (spec 6.1.1). Absent: not offered.
    public var kind: String?
    public var label: String
    public var help: String?
    public var weight: String?
    public var scope: Scope
    public var key: String?
    /// Kind submit: a question asked before sending (spec 6.1.5).
    public var confirm: String?
    public var touches: [ID]?
    public var optimistic: String?
    /// Kind `submit`: `queue` (default) waits for the client's earlier submits; `any` is sent at once (spec 6.1).
    public var order: String?
    /// Kind `submit` on a form: `change` sends each kept change on its own,
    /// with no button (spec 6.5.4). Absent or any other value: a button.
    public var commit: String?
    /// Kinds `open` (required) and `dismiss`. Takes placeholders (spec 6.6).
    public var to: String?
    /// Kinds `open` and `dismiss`: how to open `to` (spec 10.1). Absent or unknown: `drill`.
    public var intent: String?
    /// Kind `dismiss`: the path to go back to. Takes placeholders.
    public var until: String?
    /// Kind `open`: the id of a region to open `to` in (spec 10.2.3).
    public var region: String?
    /// Kind `open`: the client may fetch the filled `to` early (spec 10.3). Absent: no prefetch.
    public var prefetch: PrefetchLevel?
    /// The member libraries v0.1 read instead of `kind`. Servers v0.2 still
    /// write it on actions of kind `submit` (spec 6.1). Kept as read, never used.
    public var submit: Bool?
    /// A bulk action: it may be submitted with `subjects` (spec 6.8). Needs `many@1`.
    public var many: Bool?
    /// Kinds `submit` and `open`: the id of a form on the same page whose
    /// inputs the action sends; the action is then a form action (spec 6.5).
    public var form: ID?
    public var props: Props?

    public init(id: ID, kind: String, label: String, scope: Scope, to: String? = nil) {
        self.id = id
        self.kind = kind
        self.label = label
        self.scope = scope
        self.to = to
    }

    /// The form this action names when it is a form action (spec 6.5): kind
    /// `submit` or `open` with a non-empty `form`. Nil for any other action.
    public var formID: ID? {
        guard kind == "submit" || kind == "open", let form, !form.isEmpty else { return nil }
        return form
    }

    /// Whether this is a form action (spec 6.5). It does not say whether it is offered.
    public var isFormAction: Bool { formID != nil }

    /// Whether this is a query form: an open form action (spec 6.5.1).
    public var isQueryForm: Bool { kind == "open" && isFormAction }
}

/// How early a client may fetch a path (spec 10.3). Any value other than
/// `intent` and `visible` means no prefetch; reading one never fails.
public struct PrefetchLevel: RawRepresentable, Codable, Hashable, Sendable {
    public static let intent = PrefetchLevel(rawValue: "intent")
    public static let visible = PrefetchLevel(rawValue: "visible")
    public var rawValue: String

    public init(rawValue: String) { self.rawValue = rawValue }

    public init(from decoder: any Decoder) throws {
        rawValue = (try? decoder.singleValueContainer().decode(String.self)) ?? ""
    }

    public func encode(to encoder: any Encoder) throws {
        var c = encoder.singleValueContainer()
        try c.encode(rawValue)
    }

    var rank: Int { self == .visible ? 2 : self == .intent ? 1 : 0 }
}

/// One option of a choice input.
public struct Choice: Codable, Equatable, Sendable {
    public var value: String
    public var label: String

    public init(value: String, label: String) {
        self.value = value
        self.label = label
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        value = try c.decode(String.self, forKey: .value)
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
    }
}

/// A shared set of capabilities (spec 6.3). The spec calls it a class.
public struct BlockClass: Codable, Equatable, Sendable {
    public var actions: [ID]?
    public var edit: [ID]?
    public var drop: [ID]?
    /// The group key for bulk selection (spec 6.3, 6.8).
    public var select: String?

    public init(actions: [ID]? = nil, edit: [ID]? = nil, drop: [ID]? = nil, select: String? = nil) {
        self.actions = actions
        self.edit = edit
        self.drop = drop
        self.select = select
    }
}

/// A refusal or a warning (spec 8).
public struct Problem: Codable, Equatable, Sendable {
    public var code: String
    public var path: String?
    public var subject: ID?
    public var detail: String?

    public init(code: String, detail: String? = nil) {
        self.code = code
        self.detail = detail
    }
}

/// A request to perform an action (spec 7).
public struct Submit: Codable, Equatable, Sendable {
    public var path: String
    public var position: String
    public var action: ID
    public var subject: ID?
    public var target: ID?
    public var field: ID?
    public var values: [String: JSONValue]?
    public var preconditions: [ID: String]?
    /// The client's stack, oldest first (spec 10.1). Kept raw: see `screens`.
    public var stack: JSONValue?
    /// For a bulk action: the block ids, instead of `subject` (spec 6.8).
    public var subjects: [ID]?
    /// For a bulk submit: each subject's preconditions (spec 6.8).
    public var subjectPreconditions: [ID: [String: String]]?

    public init(path: String, position: String, action: ID) {
        self.path = path
        self.position = position
        self.action = action
    }
}

/// The answer to a submit (spec 7.2).
public struct Outcome: Codable, Equatable, Sendable {
    public var outcome: String
    public var refused: [Problem]?
    public var warnings: [Problem]?
    public var frame: Frame?
    public var to: String?
    /// How to open `to` (spec 10.1).
    public var intent: String?
    /// Dismiss the screen the submit came from (spec 10.1).
    public var dismiss: Bool?
    /// With `dismiss`: the path to go back to.
    public var until: String?
    /// A block or markup id to select after applying `frame`.
    public var focus: ID?
    /// The item a create page made, for the relation input that opened it (spec 6.5.2).
    public var choice: Choice?

    public init(outcome: String, refused: [Problem]? = nil, frame: Frame? = nil) {
        self.outcome = outcome
        self.refused = refused
        self.frame = frame
    }
}

/// Brings a page up to date (spec 9). Exactly one of page, patch, reload and gone is set.
public struct Frame: Codable, Equatable, Sendable {
    public var position: String
    public var base: String?
    public var page: Page?
    public var patch: Patch?
    /// Structural changes (spec 9.1), kept raw: a malformed edit reloads instead of failing the stream.
    public var edit: JSONValue?
    public var reload: Bool?
    /// The page is no longer available; the client shows this and does not reconnect.
    public var gone: Problem?

    public init(
        position: String, base: String? = nil, page: Page? = nil, patch: Patch? = nil, edit: JSONValue? = nil,
        reload: Bool? = nil, gone: Problem? = nil
    ) {
        self.edit = edit
        self.position = position
        self.base = base
        self.page = page
        self.patch = patch
        self.reload = reload
        self.gone = gone
    }
}

/// In-place changes (spec 9).
public struct Patch: Codable, Equatable, Sendable {
    public var blocks: [Block]?
    public var markup: [Markup]?
    public var classes: [ID: BlockClass]?

    public init(blocks: [Block]? = nil, markup: [Markup]? = nil, classes: [ID: BlockClass]? = nil) {
        self.blocks = blocks
        self.markup = markup
        self.classes = classes
    }
}

/// What a client loads first (spec 10).
public struct Shell: Codable, Equatable, Sendable {
    public var halyard: String
    public var title: String
    public var home: String?
    /// The path of the menu page (spec 10.6). `menuOf` gives the menu a client uses.
    public var menu: String?
    /// The regions of screens whose page declares none (spec 10.2).
    public var regions: [Region]?
    /// The user's language, a BCP 47 tag (spec 10).
    public var lang: String?
    /// The user's time zone, an IANA name (spec 10).
    public var timeZone: String?
    /// The path of a page that finds items by text (spec 10.5).
    public var search: String?
}

/// A place beside the screen where the client shows live pages (spec 10.2.1).
/// Decoding is tolerant: a missing or non-string member reads as empty, so
/// `regionsOf` can drop the entry instead of failing the page.
public struct Region: Codable, Equatable, Sendable {
    public var id: String
    public var type: String
    /// The page shown while the region stack is empty.
    public var path: String?
    public var props: Props?

    public init(id: String, type: String, path: String? = nil, props: Props? = nil) {
        self.id = id
        self.type = type
        self.path = path
        self.props = props
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = (try? c.decodeIfPresent(String.self, forKey: .id)) ?? ""
        type = (try? c.decodeIfPresent(String.self, forKey: .type)) ?? ""
        path = try? c.decodeIfPresent(String.self, forKey: .path)
        props = try? c.decodeIfPresent(Props.self, forKey: .props)
    }
}

/// The label when it is not empty, else nil. An id is never a name (spec 3).
func nameOf(_ label: String?) -> String? {
    if let label, !label.isEmpty { label } else { nil }
}

extension Block {
    /// The block's name: its label, or nil when it has none. Never the id (spec 3).
    public var name: String? { nameOf(label) }
}

extension Markup {
    /// The markup's label, or nil for layout markup. Never the id (spec 3).
    public var name: String? { nameOf(label) }
    /// Layout markup has no label (spec 4): no outline line, no depth, no actions.
    public var isLayout: Bool { label?.isEmpty ?? true }
}

extension Link {
    /// The label, or the name part of the kind when the label is empty.
    public var name: String {
        if let label, !label.isEmpty { label } else { TypeName(kind)?.name ?? kind }
    }
}
