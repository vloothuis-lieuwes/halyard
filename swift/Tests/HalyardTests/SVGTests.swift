import CoreGraphics
import Foundation
import Network
import Testing

@testable import Halyard
@testable import HalyardUI

private func svg(_ body: String, size: String = "width='40' height='20'") -> Data {
    Data("<svg xmlns='http://www.w3.org/2000/svg' xmlns:xlink='http://www.w3.org/1999/xlink' \(size)>\(body)</svg>".utf8)
}

@MainActor private func drawn(_ data: Data, maxPixelSize: Int = 512) async -> LoadedImage? {
    guard case .image(let i) = await SVGDrawing.draw(data, maxPixelSize: maxPixelSize, scale: 2) else { return nil }
    return i
}

/// The red, green and blue at a place in image, 0 to 255; x and y are parts
/// of its width and height, from the bottom left.
private func color(_ image: LoadedImage, _ x: CGFloat = 0.5, _ y: CGFloat = 0.5) throws -> [Int] {
    let c = try #require(CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4,
        space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
    let (w, h) = (CGFloat(image.pixels.width), CGFloat(image.pixels.height))
    c.draw(image.pixels, in: CGRect(x: -(w * x).rounded(), y: -(h * y).rounded(), width: w, height: h))
    let p = try #require(c.data).assumingMemoryBound(to: UInt8.self)
    return [Int(p[0]), Int(p[1]), Int(p[2])]
}

/// A server on this machine that counts who comes.
private final class Trap: Sendable {
    private let listener: NWListener
    private let hits = Counter()
    actor Counter {
        var n = 0
        func add() { n += 1 }
    }

    init() throws {
        listener = try NWListener(using: .tcp, on: .any)
        listener.newConnectionHandler = { [hits] c in
            c.cancel()
            Task { await hits.add() }
        }
        listener.start(queue: .global())
    }
    var count: Int { get async { await hits.n } }
    func url() async throws -> String {
        for _ in 0..<200 where (listener.port?.rawValue ?? 0) == 0 { try await Task.sleep(for: .milliseconds(10)) }
        return "http://127.0.0.1:\(try #require(listener.port).rawValue)"
    }
    func stop() { listener.cancel() }
}

@MainActor @Test func anSVGIsDrawn() async throws {
    let image = try #require(await drawn(svg("<rect width='40' height='20' fill='#00ff00'/>")))
    #expect(image.size == CGSize(width: 40, height: 20))
    #expect(image.pixels.width >= 40 && image.pixels.width == 2 * image.pixels.height)
    let c = try color(image)
    #expect(c[1] > 200 && c[0] < 60 && c[2] < 60, "\(c)")
    // It fills the picture.
    let corner = try color(image, 0.95, 0.1)
    #expect(corner[1] > 200 && corner[0] < 60, "\(corner)")
    // Only a width: the height follows from the view box.
    let figure = try #require(await drawn(svg("<rect width='9' height='9'/>", size: "viewBox='0 0 400 200' width='440'")))
    #expect(figure.size == CGSize(width: 440, height: 220))
}

/// Script in an SVG does not run and nothing outside it loads, not even
/// from a server that answers.
@MainActor @Test func anSVGRunsNoScriptAndLoadsNothing() async throws {
    let trap = try Trap()
    defer { trap.stop() }
    let url = try await trap.url()
    // The trap works.
    _ = try? await URLSession.shared.data(from: URL(string: url)!)
    for _ in 0..<100 where await trap.count == 0 { try await Task.sleep(for: .milliseconds(10)) }
    let before = await trap.count
    #expect(before > 0)
    let red = "document.getElementById('r').setAttribute('fill','#ff0000')"
    let hostile = svg("""
        <style>@import url('\(url)/a.css'); rect { background: url('\(url)/b.png') }</style>
        <rect id='r' width='40' height='20' fill='#00ff00' onload="\(red)"/>
        <image href='\(url)/c.png' width='40' height='20'/><image xlink:href='\(url)/d.png' width='40' height='20'/>
        <use href='\(url)/e.svg#x'/>
        <foreignObject width='40' height='20'><iframe xmlns='http://www.w3.org/1999/xhtml' src='\(url)/f'/>\
        <img xmlns='http://www.w3.org/1999/xhtml' src='\(url)/g.png'/></foreignObject>
        <script>\(red); fetch('\(url)/h'); location = '\(url)/i'</script><script href='\(url)/j.js'/>
        """)
    let image = try #require(await drawn(hostile))
    let c = try color(image)
    #expect(c[1] > 200 && c[0] < 60, "\(c)")
    try await Task.sleep(for: .milliseconds(300))
    #expect(await trap.count == before)
}

@MainActor @Test func brokenAndTooLargeSVGIsNotDrawn() async throws {
    #expect(await drawn(Data("<svg broken".utf8)) == nil)
    #expect(await drawn(Data("<html><p>No image</p></html>".utf8)) == nil)
    #expect(await drawn(svg("<!--" + String(repeating: "x", count: SVGLimits.bytes) + "-->")) == nil)
    // A claim of a huge size gives a picture within the limit.
    let huge = try #require(await drawn(svg("<rect width='9' height='9'/>", size: "width='100000' height='50000'"), maxPixelSize: 100))
    #expect(huge.pixels.width <= 300 && huge.size.width == 100_000)
    #expect(svgSize(CGSize(width: 100_000, height: 10), pixels: 9_999_999, scale: 2) == CGSize(width: 2048, height: 1))
    for s in [CGSize.zero, CGSize(width: Double.nan, height: 4), CGSize(width: Double.infinity, height: 4)] {
        #expect(svgSize(s, pixels: 64, scale: 2) == nil)
    }
}

@MainActor @Test func anSVGThatTakesTooLongIsGivenUp() async {
    let data = svg("<rect width='9' height='9'/>")
    guard case .slow = await SVGDrawing.draw(data, maxPixelSize: 64, scale: 2, time: .zero) else {
        Issue.record("not given up")
        return
    }
    // Its place is free again: many more than fit at once are all drawn.
    for t in (0..<7).map({ _ in Task { await drawn(data) != nil } }) { #expect(await t.value) }
}

@Test func markdownSplitsAtServerImagesOnly() {
    func parts(_ s: String) -> [String] {
        inlineParts(inlineMarkdown(s)).map {
            switch $0 {
            case .text(let t): String(t.characters)
            case .image(let path, let alt): "[\(path)|\(alt)]"
            }
        }
    }
    #expect(parts("See ![a *figure*](/f/1.svg?v=2) and ![](/f/2.png)") == ["See", "[/f/1.svg?v=2|a figure]", "and", "[/f/2.png|]"])
    #expect(parts(" plain ") == [" plain "])
    for s in ["https://e.com/p.png", "data:image/png;base64,AA", "//e.com/p.png", "file:///p.png", "p.png", "/p.png#x"] {
        #expect(parts("![pic](\(s))") == ["pic"], "\(s)")
    }
}

/// The bytes of an image count until its last copy is gone.
@Test func imagesInMemoryAreCounted() throws {
    let c = try #require(CGContext(data: nil, width: 64, height: 64, bitsPerComponent: 8, bytesPerRow: 256,
        space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
    let image = LoadedImage(pixels: try #require(c.makeImage()), size: CGSize(width: 64, height: 64))
    #expect(LiveImages.bytes >= 64 * 256)
    withExtendedLifetime(image) {}
}

/// No more tasks go on at once than there are places.
@MainActor @Test func turnsLimitWhatRunsAtOnce() async {
    let turns = Turns(2)
    var (now, peak, done) = (0, 0, 0)
    let tasks = (0..<9).map { _ in
        Task { @MainActor in
            await turns.take()
            now += 1
            peak = max(peak, now)
            await Task.yield()
            now -= 1
            done += 1
            turns.give()
        }
    }
    for t in tasks { await t.value }
    #expect(peak == 2 && done == 9 && now == 0)
}
