import Foundation
import SwiftUI
import WebKit
import os

/// An image to draw: its pixels and its size in points. An image of pixels
/// has a point per pixel, as a browser gives it a CSS pixel.
struct LoadedImage: @unchecked Sendable {  // A CGImage never changes.
    let pixels: CGImage
    let size: CGSize
    private let counted: LiveImages.Counted

    init(pixels: CGImage, size: CGSize) {
        self.pixels = pixels
        self.size = size
        counted = LiveImages.Counted(pixels.bytesPerRow * pixels.height)
    }

    /// The image at its own size, without a name for accessibility.
    var image: Image { Image(decorative: pixels, scale: CGFloat(pixels.width) / max(size.width, 1)) }
}

/// Counts the bytes of decoded images that a cache or a view still holds,
/// in the whole app.
enum LiveImages {
    /// Above this, no new image is loaded, and its alt shows.
    static let most = 256 << 20
    /// How many images load at the same time, in the whole app.
    static let parallel = 4
    private static let total = OSAllocatedUnfairLock(initialState: 0)
    static var bytes: Int { total.withLock { $0 } }

    /// The bytes of one image, counted until its last copy is gone.
    final class Counted: Sendable {
        let bytes: Int
        init(_ bytes: Int) {
            self.bytes = bytes
            total.withLock { $0 += bytes }
        }
        deinit { total.withLock { [bytes] in $0 -= bytes } }
    }
}

/// Lets at most `most` tasks go on at the same time; the others wait their turn.
@MainActor
final class Turns {
    private let most: Int
    private var running = 0
    private var waiting: [CheckedContinuation<Void, Never>] = []

    init(_ most: Int) { self.most = most }

    func take() async {
        if running < most { running += 1 } else { await withCheckedContinuation { waiting.append($0) } }
    }

    /// Gives the place to the next one that waits, or frees it.
    func give() {
        if waiting.isEmpty { running -= 1 } else { waiting.removeFirst().resume() }
    }
}

/// The bytes of decoded images a screen keeps before it starts anew.
let maxImageCache = 64 << 20

/// What bounds the drawing of SVG (threat model, DESIGN.md section 5).
enum SVGLimits {
    /// The largest source, in bytes.
    static let bytes = 1 << 20
    /// The most pixels on the longer side, whatever a caller asks.
    static let pixels = 4096
    /// The time for one image.
    static let time = Duration.seconds(5)
    /// How many are drawn at the same time, in the whole app.
    static let parallel = 2
    /// After so many images in a row ran out of time, a screen draws no more.
    static let slow = 3
}

/// Whether data is an SVG document: XML with an `svg` element near its start.
/// The content type is not needed: whatever data is, it is only drawn as an image.
func isSVG(_ data: Data) -> Bool {
    let head = String(decoding: data.prefix(4096), as: UTF8.self)
        .trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: "\u{FEFF}")))
    return head.hasPrefix("<") && head.contains("<svg")
}

/// The page that draws the image. Its only content is one `<img>` with the
/// data inside, in which WebKit runs no script and loads nothing. The policy
/// forbids both once more for the page itself. The viewport keeps iOS from
/// laying the page out wider than the web view and shrinking it.
func svgPage(_ data: Data) -> String {
    """
    <!doctype html><meta charset="utf-8">\
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">\
    <meta name="viewport" content="width=device-width,initial-scale=1,minimum-scale=1,maximum-scale=1,shrink-to-fit=no">\
    <style>html,body{margin:0;background:transparent;overflow:hidden}img{display:block}</style>\
    <img src="data:image/svg+xml;base64,\(data.base64EncodedString())">
    """
}

/// The size in points of an image of `natural` size whose longer side gets at
/// most `pixels` pixels at scale; nil for a size that is not one.
func svgSize(_ natural: CGSize, pixels: Int, scale: CGFloat) -> CGSize? {
    let (w, h) = (natural.width, natural.height)
    guard w.isFinite, h.isFinite, w >= 1, h >= 1 else { return nil }
    let most = CGFloat(max(1, min(pixels, SVGLimits.pixels))) / max(scale, 1)
    let k = min(1, most / max(w, h))
    return CGSize(width: max(1, (w * k).rounded()), height: max(1, (h * k).rounded()))
}

/// Draws SVG with WebKit, which is the only public way on iOS without a
/// dependency. Each image gets a web view of its own that holds no session,
/// cookie or token, and is thrown away after the snapshot.
@MainActor
final class SVGDrawing: NSObject, WKNavigationDelegate {
    enum Answer {
        case image(LoadedImage), failed, slow
    }

    private static let turns = Turns(SVGLimits.parallel)

    /// Draws data with at most maxPixelSize pixels on its longer side, or
    /// tells why not. wanted is asked when its turn comes.
    static func draw(_ data: Data, maxPixelSize: Int, scale: CGFloat, time: Duration = SVGLimits.time,
        wanted: () -> Bool = { true }) async -> Answer
    {
        guard data.count <= SVGLimits.bytes, isSVG(data) else { return .failed }
        await turns.take()
        defer { turns.give() }
        guard wanted() else { return .failed }
        return await SVGDrawing(pixels: maxPixelSize, scale: scale).run(svgPage(data), time)
    }

    let web: WKWebView
    private let pixels: Int
    private let scale: CGFloat
    private var done: CheckedContinuation<Answer, Never>?
    private var loaded = false
    private var deadline = ContinuousClock.now

    init(pixels: Int, scale: CGFloat) {
        self.pixels = pixels
        self.scale = scale
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent()
        c.defaultWebpagePreferences.allowsContentJavaScript = false
        c.preferences.javaScriptCanOpenWindowsAutomatically = false
        web = WKWebView(frame: CGRect(x: 0, y: 0, width: 100, height: 100), configuration: c)
        super.init()
        web.navigationDelegate = self
        #if os(iOS)
        // macOS has no public way to this, so there the image is on white.
        web.isOpaque = false
        web.backgroundColor = .clear
        web.scrollView.contentInsetAdjustmentBehavior = .never
        #endif
    }

    func run(_ html: String, _ time: Duration) async -> Answer {
        deadline = .now + time
        let timer = Task { [weak self] in
            try? await Task.sleep(for: time)
            if !Task.isCancelled { self?.finish(.slow) }
        }
        defer { timer.cancel() }
        return await withCheckedContinuation { c in
            done = c
            web.loadHTMLString(html, baseURL: nil)
        }
    }

    private func finish(_ a: Answer) {
        guard let c = done else { return }
        done = nil
        web.navigationDelegate = nil
        web.stopLoading()
        c.resume(returning: a)
    }

    /// Only the page itself loads.
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        defer { loaded = true }
        return !loaded && action.request.url?.absoluteString == "about:blank" ? .allow : .cancel
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if ContinuousClock.now < deadline { measure() } else { finish(.slow) }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) { finish(.failed) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) { finish(.failed) }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { finish(.failed) }

    // The steps below use callbacks with a weak self, not `await`: an image
    // that never answers must not keep its web view alive past the time limit.

    /// Asks the image's own size, 0 when it is broken. The scripts are the
    /// client's and run in a world of their own, away from the page.
    private func measure() {
        web.callAsyncJavaScript("const i = document.images[0]; return [i.naturalWidth, i.naturalHeight]",
            arguments: [:], in: nil, in: .defaultClient) { [weak self] r in
            guard let self else { return }
            guard let v = try? r.get() as? [Double], v.count == 2,
                let size = svgSize(CGSize(width: v[0], height: v[1]), pixels: pixels, scale: scale)
            else { return finish(.failed) }
            resize(to: size, natural: CGSize(width: v[0], height: v[1]))
        }
    }

    private func resize(to size: CGSize, natural: CGSize) {
        web.frame = CGRect(origin: .zero, size: size)
        web.callAsyncJavaScript("const s = document.images[0].style; s.width = w + 'px'; s.height = h + 'px'",
            arguments: ["w": size.width, "h": size.height], in: nil, in: .defaultClient) { [weak self] r in
            guard let self else { return }
            guard case .success = r else { return finish(.failed) }
            snapshot(size, natural)
        }
    }

    private func snapshot(_ size: CGSize, _ natural: CGSize) {
        let c = WKSnapshotConfiguration()
        c.rect = CGRect(origin: .zero, size: size)
        web.takeSnapshot(with: c) { [weak self] shot, _ in
            #if os(iOS)
            let cg = shot?.cgImage
            #else
            let cg = shot?.cgImage(forProposedRect: nil, context: nil, hints: nil)
            #endif
            self?.finish(cg.map { .image(LoadedImage(pixels: $0, size: natural)) } ?? .failed)
        }
    }
}
