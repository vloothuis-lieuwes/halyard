import Foundation
import Testing

@testable import Halyard
@testable import HalyardUI

/// A seeded generator, so a failure repeats.
private struct SplitMix: RandomNumberGenerator {
    var state: UInt64
    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }
}

/// Pieces random hostile strings are built from: path separators, scheme
/// and authority markers, percent escapes, controls, line separators, bidi
/// controls and Markdown syntax.
private let atoms = [
    "/", "//", "\\", "/\\", ":", "@", "?", "#", "%", "%2F", "%5C", "%00", ".", "..", "a", "0", " ",
    "\t", "\n", "\r", "\u{0}", "\u{1b}", "\u{7f}", "\u{85}", "\u{9b}", "\u{2028}", "\u{2029}",
    "\u{200e}", "\u{202e}", "\u{2066}", "\u{feff}", "\u{e9}", "\u{65e5}", "\u{1f600}",
    "http:", "https://", "javascript:", "file:", "data:", "evil.example", "mailto:",
    "[", "](", ")", "![", "<", ">", "<script>", "&", "&#x9b;", "*", "_", "`", "# ", "> ", "- ",
]

private func hostile(_ r: inout SplitMix, _ n: Int) -> String {
    (0..<Int.random(in: 0...n, using: &r)).map { _ in atoms.randomElement(using: &r)! }.joined()
}

private let runs = 5000

@Test func propertyValidPathStaysOnOrigin() {
    var r = SplitMix(state: 1)
    let base = URL(string: "https://h.example/app/")!
    for _ in 0..<runs {
        let p = hostile(&r, 8)
        guard validPath(p), let u = URL(string: p, relativeTo: base)?.absoluteURL else { continue }
        #expect(u.scheme == "https" && u.host == "h.example", "validPath(\(p.debugDescription)) resolves to \(u)")
    }
}

@Test func propertyLinkTargetsAreSafe() {
    var r = SplitMix(state: 2)
    for _ in 0..<runs {
        guard let url = URL(string: hostile(&r, 8)) else { continue }
        switch linkTarget(url) {
        case .page(let p)?:
            #expect(validPath(p) && !p.contains("#"), "page \(p.debugDescription)")
        case .external(let u)?:
            #expect(["http", "https"].contains(u.scheme?.lowercased() ?? "") && u.host?.isEmpty == false, "external \(u)")
        case nil:
            break
        }
    }
}

@Test func propertyInlineMarkdownHasOnlySafeLinksAndServerImages() {
    var r = SplitMix(state: 3)
    for _ in 0..<runs {
        let md = hostile(&r, 30)
        let out = inlineMarkdown(md)
        for run in out.runs {
            if let image = run.imageURL {
                guard case .page? = linkTarget(image) else { Issue.record("image in \(md.debugDescription)"); continue }
            }
            if let link = run.link {
                #expect(linkTarget(link) != nil, "link \(link) in \(md.debugDescription)")
            }
        }
    }
}

@Test func propertyMarkdownBlocksNeverTrap() {
    var r = SplitMix(state: 4)
    for _ in 0..<runs {
        _ = markdownBlocks(hostile(&r, 60))  // Must not trap.
    }
}
