import Foundation
import Halyard
import SwiftUI

/// Markdown as SwiftUI text, following the vocabulary rules: raw HTML is
/// shown as text and never rendered, relative links open as Halyard pages,
/// `http(s)` links open only after the user confirms and other links are
/// dropped. An image from a server path loads from the server; any other
/// image is never loaded, and its alt text shows as a link.
///
/// Use it only for props a manifest declares as Markdown.
public struct MarkdownView: View {
    let source: String

    public init(_ source: String) { self.source = source }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(markdownBlocks(source).enumerated()), id: \.offset) { _, block in
                view(block)
            }
        }
        .textSelection(.enabled)
    }

    @ViewBuilder
    private func view(_ block: MarkdownBlock) -> some View {
        switch block {
        case .heading(let level, let text):
            MarkdownInline(inlineMarkdown(text)).font(level <= 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
        case .paragraph(let text):
            MarkdownInline(inlineMarkdown(text))
        case .item(let marker, let depth, let text):
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: marker).foregroundStyle(.secondary)
                MarkdownInline(inlineMarkdown(text))
            }
            .padding(.leading, CGFloat(depth) * 16)
        case .quote(let text):
            MarkdownInline(inlineMarkdown(text))
                .foregroundStyle(.secondary)
                .padding(.leading, 10)
                .overlay(alignment: .leading) { Rectangle().fill(.tertiary).frame(width: 3) }
        case .code(let text):
            ScrollView(.horizontal) {
                Text(verbatim: text).font(.system(.callout, design: .monospaced)).padding(8)
            }
            .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 6))
        case .rule:
            Divider()
        }
    }
}

/// Inline Markdown with its images, each on a line of its own between the
/// text before and after it. An image is a run of text, its alt, whose
/// `imageURL` is a server path; with any other `imageURL` it stays text.
public struct MarkdownInline: View {
    let text: AttributedString

    public init(_ text: AttributedString) { self.text = text }

    public var body: some View {
        let parts = inlineParts(text)
        if parts.count == 1, case .text(let t) = parts[0] {
            Text(t)
        } else {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(parts.enumerated()), id: \.offset) { _, part in
                    switch part {
                    case .text(let t): Text(t)
                    case .image(let path, let alt): ServerPicture(path, alt: alt)
                    }
                }
            }
        }
    }
}

/// A part of inline Markdown: text, or an image from a server path.
enum InlinePart: Equatable {
    case text(AttributedString)
    case image(path: String, alt: String)
}

/// Splits text at its images. Space around an image goes, as do text parts
/// of space only. Text without images is one part, as it is.
func inlineParts(_ text: AttributedString) -> [InlinePart] {
    guard text.runs.contains(where: { $0.imageURL != nil }) else { return [.text(text)] }
    var out: [InlinePart] = []
    for (url, range) in text.runs[\.imageURL] {
        if let url, case .page(let path)? = linkTarget(url) {
            // An empty alt stands as an object replacement character.
            out.append(.image(path: path, alt: String(text[range].characters).replacingOccurrences(of: "\u{FFFC}", with: "")))
            continue
        }
        var part = text[range]
        while let c = part.characters.first, c.isWhitespace { part = part[part.characters.index(after: part.startIndex)...] }
        while let c = part.characters.last, c.isWhitespace { part = part[..<part.characters.index(before: part.endIndex)] }
        if !part.characters.isEmpty { out.append(.text(AttributedString(part))) }
    }
    return out
}

/// One block of Markdown, as `markdownBlocks` splits it.
enum MarkdownBlock: Equatable {
    case heading(Int, String)
    case paragraph(String)
    case item(marker: String, depth: Int, String)
    case quote(String)
    case code(String)
    case rule
}

/// Splits Markdown into blocks by lines: headings, list items, quotes,
/// fenced code, rules and paragraphs. HTML comments are left out
/// (`withoutComments`); tables and other HTML stay as paragraph text.
func markdownBlocks(_ source: String) -> [MarkdownBlock] {
    var out: [MarkdownBlock] = []
    var paragraph: [String] = []
    var code: [String]?
    func flush() {
        if !paragraph.isEmpty { out.append(.paragraph(paragraph.joined(separator: "\n"))) }
        paragraph = []
    }
    let source = withoutComments(source.replacingOccurrences(of: "\r\n", with: "\n"))
    for raw in source.split(separator: "\n", omittingEmptySubsequences: false) {
        let line = String(raw)
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        if code != nil {
            if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
                out.append(.code(code!.joined(separator: "\n")))
                code = nil
            } else {
                code!.append(line)
            }
            continue
        }
        if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
            flush()
            code = []
            continue
        }
        if trimmed.isEmpty {
            flush()
            continue
        }
        if let h = heading(trimmed) {
            flush()
            out.append(h)
        } else if trimmed.count >= 3, Set(trimmed.filter { $0 != " " }).count == 1, "-*_".contains(trimmed.first!),
            trimmed.filter({ $0 != " " }).count >= 3
        {
            flush()
            out.append(.rule)
        } else if trimmed.hasPrefix(">") {
            flush()
            out.append(.quote(String(trimmed.dropFirst()).trimmingCharacters(in: .whitespaces)))
        } else if let item = listItem(line) {
            flush()
            out.append(item)
        } else {
            paragraph.append(trimmed)
        }
    }
    if let code { out.append(.code(code.joined(separator: "\n"))) }
    flush()
    return out
}

/// Markdown without its closed HTML comments (`<!-- ... -->`): templates
/// use them as writing hints, not text. Comments inside fenced code (as
/// `markdownBlocks` finds it) and code spans stay, and so does an unclosed
/// `<!--`. It takes linear time.
func withoutComments(_ source: String) -> String {
    guard source.contains("<!--") else { return source }
    var out: [Substring] = []
    var run: [Substring] = []
    var fenced = false
    func flush() {
        guard !run.isEmpty else { return }
        out.append(contentsOf: stripComments(run.joined(separator: "\n")).split(separator: "\n", omittingEmptySubsequences: false))
        run = []
    }
    for line in source.split(separator: "\n", omittingEmptySubsequences: false) {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
            flush()
            fenced.toggle()
            out.append(line)
        } else if fenced {
            out.append(line)
        } else {
            run.append(line)
        }
    }
    flush()
    return out.joined(separator: "\n")
}

/// Removes closed HTML comments outside code spans. A code span opens at a
/// backtick run and closes at the next run of the same length. Each run
/// length keeps a cursor into its list of runs, so every run and every
/// comment is scanned once. The cuts fall on ASCII bytes, so the UTF-8
/// stays valid.
private func stripComments(_ text: String) -> String {
    let s = Array(text.utf8)
    let tick = UInt8(ascii: "`"), lt = UInt8(ascii: "<"), bang = UInt8(ascii: "!"), dash = UInt8(ascii: "-")
    let gt = UInt8(ascii: ">"), slash = UInt8(ascii: "\\")
    var runs: [Int: [Int]] = [:]  // run length: start of each backtick run
    var i = 0
    while i < s.count {
        guard s[i] == tick else { i += 1; continue }
        var j = i
        while j < s.count && s[j] == tick { j += 1 }
        runs[j - i, default: []].append(i)
        i = j
    }
    func opens(_ i: Int) -> Bool { i + 3 < s.count && s[i] == lt && s[i + 1] == bang && s[i + 2] == dash && s[i + 3] == dash }
    func closes(_ i: Int) -> Bool { i + 2 < s.count && s[i] == dash && s[i + 1] == dash && s[i + 2] == gt }
    var cursor: [Int: Int] = [:]
    var out: [UInt8] = []
    var last = 0
    i = 0
    scan: while i < s.count {
        if s[i] == slash {
            i += 2
        } else if s[i] == tick {
            var j = i
            while j < s.count && s[j] == tick { j += 1 }
            let n = j - i
            let starts = runs[n] ?? []
            var k = cursor[n] ?? 0
            while k < starts.count && starts[k] < j { k += 1 }
            cursor[n] = k
            i = k < starts.count ? starts[k] + n : j
        } else if opens(i) {
            var end = i + 4
            while end < s.count && !closes(end) { end += 1 }
            if end >= s.count { break scan }  // No closed comment follows.
            out.append(contentsOf: s[last..<i])
            i = end + 3
            last = i
        } else {
            i += 1
        }
    }
    out.append(contentsOf: s[last...])
    return String(decoding: out, as: UTF8.self)
}

private func heading(_ line: String) -> MarkdownBlock? {
    let hashes = line.prefix { $0 == "#" }.count
    guard (1...6).contains(hashes), line.dropFirst(hashes).first == " " else { return nil }
    return .heading(hashes, line.dropFirst(hashes + 1).trimmingCharacters(in: .whitespaces))
}

private func listItem(_ line: String) -> MarkdownBlock? {
    let indent = line.prefix { $0 == " " || $0 == "\t" }.count
    let rest = line.dropFirst(indent)
    let depth = min(indent / 2, 6)
    if let c = rest.first, "-*+".contains(c), rest.dropFirst().first == " " {
        var text = String(rest.dropFirst(2))
        var marker = "•"
        if text.hasPrefix("[ ] ") { marker = "☐"; text.removeFirst(4) }
        else if text.lowercased().hasPrefix("[x] ") { marker = "☑"; text.removeFirst(4) }
        return .item(marker: marker, depth: depth, text)
    }
    let digits = rest.prefix { $0.isASCII && $0.isNumber }
    if !digits.isEmpty, digits.count <= 9 {
        let after = rest.dropFirst(digits.count)
        if let c = after.first, c == "." || c == ")", after.dropFirst().first == " " {
            return .item(marker: digits + ".", depth: depth, String(after.dropFirst(2)))
        }
    }
    return nil
}

/// Inline Markdown as attributed text. Links that lead nowhere lose their
/// link. An image from a server path keeps its `imageURL`; any other one
/// becomes a link with its alt text, never loaded.
func inlineMarkdown(_ text: String) -> AttributedString {
    let options = AttributedString.MarkdownParsingOptions(
        allowsExtendedAttributes: false, interpretedSyntax: .inlineOnlyPreservingWhitespace,
        failurePolicy: .returnPartiallyParsedIfPossible)
    guard var out = try? AttributedString(markdown: text, options: options) else { return AttributedString(text) }
    for run in out.runs {
        if let image = run.imageURL {
            if case .page? = linkTarget(image) { continue }
            out[run.range].imageURL = nil
            // A remote image becomes a link the user confirms.
            if case .external? = linkTarget(image) { out[run.range].link = image }
            out[run.range].underlineStyle = .single
        }
        if let link = run.link, linkTarget(link) == nil {
            out[run.range].link = nil
        }
    }
    return out
}
