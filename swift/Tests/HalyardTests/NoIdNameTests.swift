import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

/// An id is never shown to the user (spec 3); only the outline text keeps it (spec 13).
@Suite struct NoIdNameTests {
    private func page() -> Page {
        var p = Page(path: "/_menu", title: "Menu", position: "1")
        p.blocks = [
            Block(id: "a", type: "halyard.entry@1", label: "Alpha"),
            Block(id: "zz-secret", type: "halyard.entry@1", props: ["insert": .string("x")]),
        ]
        p.actions = [Action(id: "go", kind: "open", label: "Go", scope: Scope(level: "block"), to: "/item/{id}")]
        return p
    }

    @Test func anUnlabelledBlockHasNoName() {
        #expect(Block(id: "x", type: "halyard.entry@1").name == nil)
        #expect(Block(id: "x", type: "halyard.entry@1", label: "").name == nil)
        #expect(Block(id: "x", type: "halyard.entry@1", label: "X").name == "X")
    }

    @Test func pickersAndMenusLeaveOutUnlabelledBlocks() throws {
        let r = try Resolver(page())
        #expect(r.menuEntries().map(\.label) == ["Alpha"])
        #expect(r.searchResults().map(\.label) == ["Alpha"])
        #expect(r.menuProblems() == ["menu block zz-secret: entry has no label"])
        #expect(relationChoices(page()).map(\.label) == ["Alpha"])
        #expect(suggestChoices(page()).isEmpty)
    }

    @Test func theOutlineTextKeepsTheId() throws {
        #expect(try outline(page()).contains("- zz-secret"))
    }

    @Test func theClientHasNeutralWords() {
        let nl = UIStrings(lang: "nl", timeZone: nil)
        #expect(UIStrings.en(.item) == "Item" && UIStrings.en(.field) == "Field" && UIStrings.en(.selectedItem) == "Selected item")
        #expect(nl(.field) == "Veld" && nl(.selectedItem) == "Gekozen item")
    }
}
