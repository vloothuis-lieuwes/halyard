import CoreGraphics
import Foundation
import ImageIO
import SwiftUI
import Testing
import UniformTypeIdentifiers

@testable import Halyard
@testable import HalyardUI

/// A client that answers every submit as stored and records it.
private actor RecordingClient: SessionClient {
    let page: Page
    private(set) var submits: [Submit] = []

    init(_ page: Page) { self.page = page }

    func page(_ path: String) async throws -> Page { page }

    func submit(_ s: Submit) async throws -> Outcome {
        submits.append(s)
        return Outcome(outcome: "stored")
    }

    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
}

private func tasks() -> Page {
    var p = Page(path: "/t", title: "Tasks", position: "1")
    var a = Block(id: "A", type: "halyard.entry@1", label: "Alpha",
        props: ["fields": .array([.object(["field": .string("hours"), "label": .string("Hours"), "value": .string("1")])])])
    a.class = "c"
    p.blocks = [a]
    let hours = Action(id: "hours", kind: "submit", label: "Hours", scope: Scope(level: "field", field: "hours"))
    var tick = Action(id: "tick", kind: "submit", label: "Tick", scope: Scope(level: "block"))
    tick.confirm = "Tick it?"
    let prev = Action(id: "prev", kind: "open", label: "Previous", scope: Scope(level: "page"), to: "/t?w=1")
    let add = Action(id: "add", kind: "open", label: "Add", scope: Scope(level: "page"), to: "/new")
    p.actions = [hours, tick, prev, add]
    p.classes = ["c": BlockClass(edit: ["hours"])]
    return p
}

@MainActor
private func context(_ client: RecordingClient, renderers: Renderers = Renderers()) async throws -> PageContext {
    let session = PageSession(client: client, path: "/t")
    try await session.load()
    return PageContext(session: session, renderers: renderers) { _, _ in }
}

@MainActor private func action(_ c: PageContext, _ id: ID) throws -> Action {
    try #require(c.session.page?.actions?.first { $0.id == id })
}

@MainActor @Test func aLensSubmitReturnsTheOutcome() async throws {
    let client = RecordingClient(tasks())
    let c = try await context(client)
    let lens = LensItem(page: tasks(), props: (), root: TreeNode(), context: c)
    let out = await lens.submit(try action(c, "hours"), subject: "A", values: ["value": .string("2")])
    #expect(out?.outcome == "stored")
    let sent = try #require(await client.submits.first)
    #expect(sent.action == "hours")
    #expect(sent.subject == "A")
    #expect(sent.field == "hours")
    #expect(sent.values == ["value": .string("2")])
}

@MainActor @Test func aBlockSubmitAsksItsQuestionFirst() async throws {
    let client = RecordingClient(tasks())
    let c = try await context(client)
    let block = BlockItem(block: tasks().blocks[0], props: (), context: c)
    let tick = try action(c, "tick")
    // Cancelled: nil, nothing sent.
    let cancelled = Task { await block.submit(tick, values: ["task": .string("0")]) }
    try await until { c.actionConfirm != nil }
    c.actionConfirm?.cancel()
    #expect(await cancelled.value == nil)
    // A question that another takes the place of is cancelled.
    let replaced = Task { await block.submit(tick, values: ["task": .string("0")]) }
    try await until { c.actionConfirm != nil && c.actionConfirm?.id != nil }
    let first = c.actionConfirm?.id
    let second = Task { await block.submit(tick, values: ["task": .string("1")]) }
    try await until { c.actionConfirm?.id != first }
    #expect(await replaced.value == nil)
    #expect(await client.submits.isEmpty)
    // Yes sends it; a late cancel changes nothing.
    let yes = c.actionConfirm
    yes?.run()
    yes?.cancel()
    #expect(await second.value?.outcome == "stored")
    #expect(await client.submits.map(\.values) == [["task": .string("1")]])
}

@MainActor @Test func aLensHidesThePageActionsItClaims() async throws {
    var r = Renderers(vocabularies: [Demo.self])
    r.lens(Demo.BoardV1.self, claims: { page in Set((page.actions ?? []).filter { $0.id == "prev" }.map(\.id)) }) { _ in
        EmptyView()
    }
    var page = tasks()
    page.lens = "demo.board@1"
    page.props = ["columns": .array([])]
    let c = try await context(RecordingClient(page), renderers: r)
    #expect(c.pageActions.map(\.id) == ["prev", "add"])
    #expect(c.toolbarActions.map(\.id) == ["add"])
    // Without the lens, nothing is claimed.
    let plain = try await context(RecordingClient(tasks()), renderers: r)
    #expect(plain.toolbarActions.map(\.id) == ["prev", "add"])
}

@MainActor @Test func aLensHeadTakesThePlaceOfTheAppNameOnlyForItsOwnPages() async throws {
    var r = Renderers(vocabularies: [Demo.self])
    r.lens(Demo.BoardV1.self, head: { item in
        item.page.blocks.isEmpty ? nil : MenuHead(title: AnyView(Text(verbatim: "Space")), after: AnyView(EmptyView()))
    }) { _ in EmptyView() }
    @MainActor func head(_ page: Page) async throws -> MenuHead? {
        let c = try await context(RecordingClient(page), renderers: r)
        let shown = try #require(c.session.page)
        return r.menuHead(shown, c)
    }
    var page = tasks()
    page.lens = "demo.board@1"
    page.props = ["columns": .array([])]
    #expect(try await head(page)?.after != nil)
    // A page without the lens keeps the app's name.
    #expect(try await head(tasks()) == nil)
    // The lens decides: nil keeps the name.
    var empty = page
    empty.blocks = []
    #expect(try await head(empty) == nil)
}

@Test func thumbnailsAreBoundedAndOnlyImages() throws {
    #expect(decodeThumbnail(Data("not an image".utf8), maxPixelSize: 64) == nil)
    let png = try pngData(width: 300, height: 100)
    let img = try #require(decodeThumbnail(png, maxPixelSize: 64))
    #expect(max(img.width, img.height) == 64)
    // A small file whose header claims 100,000 by 100,000 pixels is refused.
    var huge = [UInt8](png)
    // IHDR width and height follow the 8-byte signature, length and type.
    for (at, v) in [(16, UInt32(100_000)), (20, UInt32(100_000))] {
        withUnsafeBytes(of: v.bigEndian) { for (i, b) in $0.enumerated() { huge[at + i] = b } }
    }
    #expect(decodeThumbnail(Data(huge), maxPixelSize: 64) == nil)
}

@MainActor @Test func anImageNeedsAFileClient() async throws {
    let c = try await context(RecordingClient(tasks()))
    #expect(await c.image("/files/a.png", maxPixelSize: 32) == nil)
}

private struct PictureClient: SessionClient, FileClient {
    let page: Page
    let data: Data
    func page(_ path: String) async throws -> Page { page }
    func submit(_ s: Submit) async throws -> Outcome { Outcome(outcome: "stored") }
    func stream(path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void) async throws -> StreamEnd { .static }
    func upload(_ data: Data, filename: String, mimeType: String) async throws -> String { "" }
    func download(_ path: String) async throws -> (data: Data, name: String?) { (data, nil) }
}

/// With no room in memory an image does not load, and later it can.
@MainActor @Test func anImageNeedsRoomInMemory() async throws {
    let client = PictureClient(page: tasks(), data: try pngData(width: 30, height: 10))
    let session = PageSession(client: client, path: "/t")
    try await session.load()
    let c = PageContext(session: session, renderers: Renderers(), client: client, hooks: ScreenHooks(navigate: { _, _ in }))
    #expect(await c.image("/files/a.png", maxPixelSize: 32, most: 0) == nil)
    #expect(await c.image("/files/a.png", maxPixelSize: 32) != nil)
}

private func pngData(width: Int, height: Int) throws -> Data {
    let ctx = try #require(CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
        space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
    ctx.setFillColor(CGColor(red: 1, green: 0, blue: 0, alpha: 1))
    ctx.fill(CGRect(x: 0, y: 0, width: width, height: height))
    let image = try #require(ctx.makeImage())
    let out = NSMutableData()
    let dest = try #require(CGImageDestinationCreateWithData(out, UTType.png.identifier as CFString, 1, nil))
    CGImageDestinationAddImage(dest, image, nil)
    #expect(CGImageDestinationFinalize(dest))
    return out as Data
}

@MainActor private func until(_ condition: () async -> Bool) async throws {
    for _ in 0..<2500 {
        if await condition() { return }
        try await Task.sleep(for: .milliseconds(2))
    }
    Issue.record("condition not met")
}
