import HalyardUI
import SwiftUI
import Testing

@testable import Halyard

@MainActor @Test func capsComeFromTheRegistry() {
    var r = Renderers(vocabularies: [Demo.self])
    // Blocks, markup and links have a generic view; lenses and decorations need one registered.
    #expect(r.caps == ["demo.card@1", "demo.lane@1", "demo.depends@1"])
    r.lens(Demo.BoardV1.self) { _ in EmptyView() }
    r.decoration(Demo.GlowV1.self) { content, _ in content }
    #expect(r.caps == ["demo.card@1", "demo.lane@1", "demo.depends@1", "demo.board@1", "demo.glow@1"])
    #expect(Renderers().caps.isEmpty)
}

@Test func appInputTypesAreNamespaced() {
    for t in ["acme.color", "halyard-components.datetime", "a1.b-2"] { #expect(appInputType(t), "\(t)") }
    for t in ["text", "date", "halyard.color", "a.b.c", "Acme.color", "acme.", ".color", "1a.b", "acme.color@1"] {
        #expect(!appInputType(t), "\(t)")
    }
}

@MainActor @Test func appInputControlsDoNotAddCaps() {
    var r = Renderers()
    r.input("acme.color") { c in Text(verbatim: c.value.wrappedValue) }
    #expect(r.caps.isEmpty)
}
