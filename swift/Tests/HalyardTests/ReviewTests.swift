#if DEBUG
import Foundation
import SwiftUI
import Testing

@testable import Halyard
@testable import HalyardUI

private func reviewPage() -> Page {
    var p = Page(path: "/p", title: "P", position: "p1", blocks: [
        Block(id: "a", type: "halyard.entry@1", label: "Alpha"),
        Block(id: "b", type: "halyard.entry@1", label: "Beta"),
    ])
    var outer = Markup(id: "s", kind: "halyard.section@1", label: "Today")
    outer.start = "a"
    outer.end = "b"
    var inner = Markup(id: "g", kind: "halyard.group@1", label: "Late")
    inner.parent = "s"
    inner.start = "b"
    inner.end = "b"
    p.markup = [outer, inner]
    return p
}

@Test func reviewTargetNamesBlockMarkupPageAndUnknown() throws {
    let page = reviewPage()
    let r = try Resolver(page)
    let open = Action(id: "open", kind: "open", label: "Open", scope: Scope(level: "block"), to: "/x")
    let acts: (ID?) -> [Action] = { $0 == nil ? [] : [open] }

    let (block, refs) = Review.target("b", page: page, resolver: r, actions: acts)
    #expect(block.kind == "block" && block.block?.label == "Beta" && block.actions == [open])
    #expect(refs.map(\.id) == ["s", "g"] && refs.map(\.type) == ["halyard.section@1", "halyard.group@1"])

    let (markup, mrefs) = Review.target("g", page: page, resolver: r, actions: acts)
    #expect(markup.kind == "markup" && markup.markup?.label == "Late" && mrefs.map(\.id) == ["s"])

    let (pg, prefs) = Review.target(nil, page: page, resolver: r, actions: acts)
    #expect(pg.kind == "page" && pg.id == nil && prefs.isEmpty)

    let (unknown, _) = Review.target("zz", page: page, resolver: r, actions: acts)
    #expect(unknown.kind == "unknown" && unknown.id == "zz")
}

@Test func reviewHitTakesTheSmallestTaggedRect() {
    let page = (rect: CGRect(x: 0, y: 0, width: 500, height: 500), tagged: false)
    let row = (rect: CGRect(x: 0, y: 100, width: 500, height: 50), tagged: true)
    let card = (rect: CGRect(x: 10, y: 110, width: 100, height: 20), tagged: true)
    #expect(Review.hit(CGPoint(x: 20, y: 115), [page, row, card]) == 2)
    #expect(Review.hit(CGPoint(x: 20, y: 115), [card, row, page]) == 0)
    #expect(Review.hit(CGPoint(x: 300, y: 120), [page, row, card]) == 1)
    // A tagged rect wins over the page even when larger.
    let wide = (rect: CGRect(x: -10, y: -10, width: 900, height: 900), tagged: true)
    #expect(Review.hit(CGPoint(x: 5, y: 5), [page, wide]) == 1)
    #expect(Review.hit(CGPoint(x: 5, y: 5), [page]) == 0)
    #expect(Review.hit(CGPoint(x: 600, y: 5), [page, row]) == nil)
}

@Test func reviewPixelsScaleAndClamp() {
    let size = CGSize(width: 100, height: 50)
    #expect(Review.pixels(CGRect(x: 10, y: 5, width: 20, height: 10), scale: 2, in: size)
        == ReviewRecord.Rect(x: 20, y: 10, width: 40, height: 20))
    #expect(Review.pixels(CGRect(x: 90, y: 40, width: 50, height: 50), scale: 2, in: size)
        == ReviewRecord.Rect(x: 180, y: 80, width: 20, height: 20))
    #expect(Review.pixels(CGRect(x: 200, y: 0, width: 5, height: 5), scale: 1, in: size).width == 0)
}

@Test func reviewWriteNamesByTimeAndCounts() throws {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        .appendingPathComponent("review")
    defer { try? FileManager.default.removeItem(at: dir.deletingLastPathComponent()) }
    let at = Date(timeIntervalSince1970: 1_796_638_272.345)  // 2026-12-07T10:11:12.345Z
    var names: [String] = []
    for _ in 0..<3 {
        names.append(try Review.write(["capture.json": Data("{}".utf8)], at: at, in: dir).lastPathComponent)
    }
    #expect(names == ["20261207T101112.345Z", "20261207T101112.345Z-2", "20261207T101112.345Z-3"])
    let fm = FileManager.default
    let file = dir.appendingPathComponent(names[0]).appendingPathComponent("capture.json")
    #expect((try fm.attributesOfItem(atPath: file.path)[.posixPermissions] as? Int) == 0o600)
    #expect((try fm.attributesOfItem(atPath: dir.path)[.posixPermissions] as? Int) == 0o700)
    #expect(try String(contentsOf: dir.appendingPathComponent(".gitignore"), encoding: .utf8) == "*\n")
    #expect(Review.timeString(at) == "2026-12-07T10:11:12.345Z")
}

@Test func reviewRecordJSON() throws {
    let page = reviewPage()
    let (target, refs) = Review.target("b", page: page, resolver: try Resolver(page), actions: { _ in [] })
    let rec = ReviewRecord(time: "t", note: "n",
        client: .init(platform: "macOS 15.0", window: .init(width: 800, height: 600, scale: 2),
            appearance: "dark", lang: "nl"),
        page: .init(path: "/p", title: "P", position: "p1", halyard: "2.1"),
        target: target, ancestors: refs, rect: .init(x: 1, y: 2, width: 3, height: 4))
    let json = try JSONSerialization.jsonObject(with: Review.json(rec)) as! [String: Any]
    #expect(json["format"] as? String == "halyard.review@1")
    #expect((json["client"] as? [String: Any])?["name"] as? String == "halyard-swift")
    let t = json["target"] as! [String: Any]
    #expect(t["kind"] as? String == "block" && t["id"] as? String == "b")
    #expect((t["block"] as? [String: Any])?["type"] as? String == "halyard.entry@1")
    #expect((json["rect"] as? [String: Any])?["unit"] as? String == "px")
    #expect((json["ancestors"] as? [[String: Any]])?.count == 2)
}

/// The Darwin toggle notification reaches the inspector.
@MainActor
@Test func reviewToggleNotificationArrives() async throws {
    guard Review.enabled else { return }  // needs HALYARD_REVIEW_DIR
    ReviewInspector.start()
    let before = ReviewInspector.shared.notified
    CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(),
        CFNotificationName(Review.toggleNotification as CFString), nil, nil, true)
    for _ in 0..<50 where ReviewInspector.shared.notified == before {
        try await Task.sleep(for: .milliseconds(20))
    }
    #expect(ReviewInspector.shared.notified == before + 1)
    #expect(!ReviewInspector.shared.inspecting)  // no window in a test run
}

#if os(macOS)
import AppKit

/// Tagged SwiftUI views in a real window map points to their ids.
@MainActor
@Test func reviewProbesMapPointsToTaggedViews() throws {
    guard Review.enabled else { return }  // needs HALYARD_REVIEW_DIR
    let view = VStack(spacing: 0) {
        Color.red.frame(width: 200, height: 100).reviewTarget("top")
        Color.blue.frame(width: 200, height: 100).reviewTarget("bottom")
    }
    let host = NSHostingView(rootView: view)
    let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 200, height: 200), styleMask: [.borderless],
        backing: .buffered, defer: false)
    w.isReleasedWhenClosed = false
    w.contentView = host
    host.frame = NSRect(x: 0, y: 0, width: 200, height: 200)
    host.layoutSubtreeIfNeeded()
    w.displayIfNeeded()
    RunLoop.current.run(until: Date().addingTimeInterval(0.2))
    // Window coordinates start at the bottom left.
    #expect(ReviewInspector.shared.probe(at: CGPoint(x: 50, y: 150), in: w)?.0?.id == "top")
    #expect(ReviewInspector.shared.probe(at: CGPoint(x: 50, y: 50), in: w)?.0?.id == "bottom")
    w.close()
}
#endif
#endif
