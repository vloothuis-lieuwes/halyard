import HalyardUI
import SwiftUI
import Testing

@testable import Halyard

@MainActor @Test func capsComeFromTheRegistry() {
    var r = Renderers(vocabularies: [Demo.self])
    // Blocks, markup and links have a generic view; lenses and decorations need one registered.
    #expect(r.caps == ["card@1", "lane@1", "depends@1"])
    r.lens(Demo.BoardV1.self) { _ in EmptyView() }
    r.decoration(Demo.GlowV1.self) { content, _ in content }
    #expect(r.caps == ["card@1", "lane@1", "depends@1", "board@1", "glow@1"])
    #expect(Renderers().caps.isEmpty)
}
