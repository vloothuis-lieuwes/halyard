import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private let choices = [("open", "Open"), ("wip", "In progress")].map {
    Baseline.Choice(["value": .string($0.0), "label": .string($0.1)])
}

private func input(_ decor: [String]) -> Block {
    var b = Block(id: "s", type: "halyard.input@1", label: "Status")
    b.decor = decor.map { Decoration(name: $0, props: ["tone": .string("warning")]) }
    return b
}

@MainActor @Test func decorationColoursTheChosenValue() {
    var r = Renderers(vocabularies: [Demo.self])
    r.choiceColor(Demo.GlowV1.self) { p, v in p.tone == .warning && v == "wip" ? .orange : .blue }
    // The decoration is claimed, but draws no box (spec 20.5).
    #expect(r.caps.contains("demo.glow@1"))
    #expect(r.choiceColor(input(["demo.glow@1"]), choices, "wip") == .orange)
    #expect(r.choiceColor(input(["demo.glow@1"]), choices, "open") == .blue)
    // A value that is not one of the choices, or an input without the decoration, has no colour.
    #expect(r.choiceColor(input(["demo.glow@1"]), choices, "gone") == nil)
    #expect(r.choiceColor(input([]), choices, "wip") == nil)
    // A decoration registered to draw a box no longer colours.
    r.decoration(Demo.GlowV1.self) { content, _ in content }
    #expect(r.choiceColor(input(["demo.glow@1"]), choices, "wip") == nil)
}

@MainActor @Test func choiceColourNeedsTheDecorationInCaps() {
    let r = Renderers(vocabularies: [Demo.self])
    #expect(!r.caps.contains("demo.glow@1"))
    #expect(r.choiceColor(input(["demo.glow@1"]), choices, "wip") == nil)
}
