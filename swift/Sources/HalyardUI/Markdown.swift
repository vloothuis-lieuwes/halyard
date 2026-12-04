import Foundation
import Halyard
import SwiftUI

/// Markdown as SwiftUI text, following the vocabulary rules: raw HTML is
/// shown as text and never rendered, relative links open as Halyard pages,
/// `http(s)` links open only after the user confirms, other links are
/// dropped, and images are never loaded (their alt text shows as a link).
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
            Text(inlineMarkdown(text)).font(level <= 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
        case .paragraph(let text):
            Text(inlineMarkdown(text))
        case .item(let marker, let depth, let text):
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: marker).foregroundStyle(.secondary)
                Text(inlineMarkdown(text))
            }
            .padding(.leading, CGFloat(depth) * 16)
        case .quote(let text):
            Text(inlineMarkdown(text))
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
/// fenced code, rules and paragraphs. Tables and HTML stay as paragraph text.
func markdownBlocks(_ source: String) -> [MarkdownBlock] {
    var out: [MarkdownBlock] = []
    var paragraph: [String] = []
    var code: [String]?
    func flush() {
        if !paragraph.isEmpty { out.append(.paragraph(paragraph.joined(separator: "\n"))) }
        paragraph = []
    }
    for raw in source.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false) {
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
/// link, and images become a link with their alt text, never loaded.
func inlineMarkdown(_ text: String) -> AttributedString {
    let options = AttributedString.MarkdownParsingOptions(
        allowsExtendedAttributes: false, interpretedSyntax: .inlineOnlyPreservingWhitespace,
        failurePolicy: .returnPartiallyParsedIfPossible)
    guard var out = try? AttributedString(markdown: text, options: options) else { return AttributedString(text) }
    for run in out.runs {
        if let image = run.imageURL {
            out[run.range].imageURL = nil
            // A remote image becomes a link the user confirms; a relative one is a file, not a page.
            if case .external? = linkTarget(image) { out[run.range].link = image }
            out[run.range].underlineStyle = .single
        }
        if let link = run.link, linkTarget(link) == nil {
            out[run.range].link = nil
        }
    }
    return out
}
