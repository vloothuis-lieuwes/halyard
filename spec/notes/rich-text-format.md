# Rich text: should Markdown be built into Halyard?

Status: decided 2026-12-05. Jeroen chose option A, with Markdown pinned
to CommonMark 0.31.2 (GFM extensions optional) and a glamour preview in
the Go terminal client. A versioned format name (such as `markdown@2`) is
added only if a second dialect is ever needed; no capability is needed,
because an unknown format falls back to readable text.

## The question

halyard-components ships a Milkdown editor (`enhanceMarkdownInputs`). Its
root `package.json` does not declare the eight `@milkdown/*` packages, so
rela installs them itself. The narrow fix is to declare them. The wider
question is whether Markdown should be the rich-text format at all, and at
which level: the core protocol, the shared components, or the app.

## Where Markdown appears today

Core (this repo):

- `spec/core.md` 6.5.2: `format: "markdown"` on a `longtext` input. It is a
  hint. The client MAY offer an editor or preview. Unknown formats fall back
  to plain `longtext`. A client never renders raw HTML.
- `spec/core.md` 15: Markdown in a `longtext` value is text and is rendered
  without raw HTML.
- Schema and generated types: `format` enum with the single value
  `markdown` (`go/types.go` `FormatMarkdown`, the JSON schema, Elixir and
  test vectors).
- Go TUI (`go/client/tui/form.go`): a taller editor with the label "(Markdown)".
  It never renders Markdown; server text is drawn as is.
- Swift (`swift/DESIGN.md`): `MarkdownView` renders a small, safe subset
  as a preview. Raw HTML stays text, remote images are not loaded, unsafe
  link schemes are dropped.

halyard-components:

- `spec/vocabulary.md`: a `markdown` prop on `text@1`. Servers must also
  send `text`. Clients must not render raw HTML.
- Web: `markdown.ts` is an in-house parser for a small subset (paragraphs,
  headings, lists, code, quotes, bold, italic, safe links). `BlockCard` and
  `ItemLens` use it. The Milkdown editor is a separate opt-in helper for
  inputs, loaded by dynamic `import()`.
- TUI and Swift renderers: show the plain `text`, or the core preview.

So Markdown is in the core only as a hint on one input type. Display of
Markdown is a components vocabulary prop. The heavy editor is a web-only
extra.

## Why Markdown and not HTML

| Property | Markdown | HTML | Plain text |
|---|---|---|---|
| Readable without a renderer (TUI, logs, `text` fallback) | Yes | No | Yes |
| Users can type it in a plain text box | Yes | No | Yes |
| Safe by default | Yes, if raw HTML is off | No, needs a sanitiser on every client | Yes |
| Native rendering on Swift | Built-in subset (`AttributedString`) | Needs a web view or a parser | Trivial |
| Exact layout control | Low | High | None |
| Stable spec | CommonMark, with dialects | Large, open-ended | n/a |

HTML would force each client (web, TUI, iOS, macOS) to ship and maintain a
sanitiser, and the TUI cannot show it at all. A single sanitiser bug is an
XSS hole across every app. Markdown degrades to readable text, which is
the property the protocol needs. Other formats (AsciiDoc, a JSON document
tree such as ProseMirror) have fewer users or are unreadable as raw text.

## Options

### A. Keep Markdown as a hint, declare the dependencies (status quo plus fix)

Add the `@milkdown/*` packages to the components root `package.json`.

- Servers: no change.
- Clients: no change. The editor stays web only.
- Security: no change; the rules already forbid raw HTML.
- rela: drops its copies.

### B. Make Markdown the protocol's rich-text format

Define a Markdown subset in the core, with required rendering rules for
every client.

- Servers: can rely on formatting everywhere.
- Clients: each core client (Go, TS, Swift, Elixir test helpers) must
  render the subset identically, including the TUI. Much more spec and
  test work.
- Security: same rules, but now normative for every client.
- rela: little gain over A.

### C. A declared markup type with several formats

`format` becomes `markdown | html | plain | ...`, with a fallback rule.

- Servers: must know what each client supports (caps), or send several
  versions.
- Clients: HTML needs a sanitiser on every platform; the TUI can only show
  a stripped version.
- Security: the HTML branch is the main XSS risk in the whole protocol.
- rela: no current need for HTML.

The current spec already allows this growth: `format` is an open hint and
unknown values fall back to plain text. Nothing needs to change to add a
format later.

### D. Leave rich text to app-owned namespaced libraries

Remove `format: markdown` from the core and the `markdown` prop from
components. Apps that want rich text define their own types.

- Servers: rela must define and ship its own types.
- Clients: generic clients (TUI, Swift) lose even the preview.
- Security: each app writes its own rules; more places to get it wrong.
- rela: more work, no gain. The editor is an input enhancer, not a type, so
  namespacing does not help it.

## Recommendation

Choose **A**, and keep the current split:

1. Core keeps `format: "markdown"` as an optional hint with the
   "no raw HTML" rule. It costs clients nothing and degrades to text.
2. Components keeps the `markdown` display prop and its small safe parser.
3. Components declares the Milkdown packages, as `optionalDependencies` or
   `dependencies`, so the opt-in editor works without app setup.
4. Do not add HTML. If a need appears, add a new `format` value then; the
   fallback rule already covers it.

Open point for Jeroen: should the Milkdown editor live in components at
all, or in a small separate package such as `halyard-markdown-editor`? That
keeps components free of a heavy web dependency while staying generic.
