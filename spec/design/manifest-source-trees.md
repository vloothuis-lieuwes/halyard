# Manifest source trees

Status: accepted after one design review (see the end). Target: manifest
format 1 tooling. The manifest document and the wire do not change.

## 1. Problem

A manifest is one JSON file. A change to one type is a change to the file
that holds every type, so reviews, blame and history mix unrelated types.
Ownership per type (for example in CODEOWNERS) is not possible. The problem
grows with the vocabulary.

## 2. Goals

- An author keeps each type of a vocabulary in its own file.
- A change to one type shows as a change to one file.
- Servers, clients and the wire still see one manifest document per
  vocabulary (core 16, `GET {base}/manifests`).
- One implementation reads source trees. Runtimes in other languages keep
  reading documents.

Non-goals: comments, YAML, includes across vocabularies, and backward
compatibility with single-file sources (Halyard is pre-v1).

## 3. Design

### 3.1 Terms

- **Manifest document**: the JSON document `manifest.md` defines. Servers
  serve it. Runtimes embed it.
- **Source tree**: a directory from which a tool builds a manifest
  document. Authors edit it.
- **Bundle**: a manifest document a tool built from a source tree.

### 3.2 Layout

```
<vocabulary>/
  vocabulary.json          {"halyardManifest": 1, "vocabulary": "...", "doc": "..."}
  structs/<name>.json      a struct
  blocks/<type>.json       a block type, such as entry@1.json
  markup/<type>.json
  links/<type>.json
  lenses/<type>.json
  decorations/<type>.json
```

Rules:

1. `vocabulary.json` is required. It holds only the top-level members
   `halyardManifest`, `vocabulary` and `doc`.
2. The six kind directories are optional. An empty or missing directory is
   an empty map.
3. A file's name, without `.json`, is the map key. Its content is the
   value: the object that would sit under that key in the document.
4. A key MUST be in canonical form. A type name is `name@major`; a struct
   name matches `[a-z][a-z0-9-]*`. `Entry@1.json` and `entry.json` are
   errors, not aliases. This keeps a tree identical on case-insensitive
   file systems.
5. Every other entry is an error: unknown files, unknown directories, files
   without `.json`, nested directories, symbolic links, and other
   non-regular files. Entries whose name starts with `.` are skipped, so
   `.DS_Store` and `.gitkeep` do not break a build.
6. Each file is decoded strictly, as a document is: it is valid UTF-8,
   holds exactly one JSON value, and has no unknown members. The files
   together are at most 1 MiB, as a document is. The `$schema` member is
   not allowed.
7. The manifest is then validated as a whole. This checks the names of
   rule 4 and the rules across types, such as a name used once across
   kinds, struct cycles and fallbacks. A read error names the file, such
   as `blocks/x@1.json`; a validation error names the kind and type, such
   as `block Entry@1`.

### 3.3 Bundles

A bundle is deterministic JSON: two-space indent, members in the order the
Go model declares them, map keys sorted, HTML characters not escaped, and a
final newline. Default values and expressions keep the author's spelling,
so `1.0` stays `1.0`. The same tree always gives the same bytes, so a
check can compare a stored bundle with a fresh one. Empty optional
members, such as `"props": {}`, are left out; every reader treats absence
the same (`manifest.md` 4).

### 3.4 Tools

- `halyard bundle [-check] TREE OUT` writes the bundle of `TREE` to `OUT`,
  through a temporary file and a rename. With `-check`, it fails when
  `OUT` differs.
- `halyard gen` and `halyard diff` accept a source tree or a document
  wherever they take a manifest. `diff` can compare a released bundle with
  the current tree.
- The CLI opens a tree with `os.OpenRoot`, so no path can leave it.
- The Go package gets `manifest.ParseFS(fsys fs.FS) (*Manifest, error)`
  and `(*Manifest).Bundle() ([]byte, error)`. `ParseFS` checks the type of
  every entry before it opens it. Its caller must pass a file system that
  does not follow links out of the tree. `JSON()` stays the compact wire
  form.
- There is no `split` command. The baseline moves to a tree once, in the
  change that adds trees.

### 3.5 The baseline

- `spec/manifests/halyard/` is the source tree of the baseline.
- `spec/manifests/halyard.json` is its bundle. `go/domain/manifest/halyard.json`
  and `elixir/priv/halyard.json` stay byte copies of it.
- `.gitattributes` marks the three bundles `linguist-generated`, so GitHub
  folds them in reviews.
- A Go test fails when the spec bundle is not the bundle of the tree. The
  existing tests that compare the copies stay.
- Elixir, Swift and TypeScript are unchanged: they read documents.

Other vocabularies follow the same pattern: a tree in the repository, a
bundle built by `halyard bundle`, checked in CI with `-check`.

### 3.6 Spec

`manifest.md` gets a section on source trees. It is a tool convention: a
reader of manifests MUST accept documents and MAY accept trees. Schemas
for single files are left for later.

`.gitattributes` sets `eol=lf` for JSON, so a checkout on Windows keeps
the bundle bytes.

## 4. Threat model

Assets: the integrity of the manifest a server serves and runtimes embed,
because it decides how every client decodes props; files on the machine
that runs the tools; CI capacity.

Actors: a vocabulary author, a contributor whose pull request changes a
tree, a reviewer, and CI running the tools on a pull request.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A symbolic link in the tree points outside it, for example to `~/.ssh/id_ed25519` or a CI secret file, or is swapped in after the listing. | The file's content is read and may show in an error message or the bundle. | Symbolic links and non-regular files are errors (3.2, rule 5). The CLI reads through `os.OpenRoot`, which refuses paths that leave the tree. No file outside the tree is read, so its content cannot reach an error message or the bundle. Tests cover the type check and the root. | A FIFO swapped in after the listing blocks the read. A hard link is a regular file, so its content is read; git cannot create one. |
| T2 | Two files map to the same key on a case-insensitive file system, or a name differs only in Unicode form. | Which file wins depends on the machine, so reviewers and CI see different manifests. | Keys must be canonical ASCII names; anything else is an error (3.2, rule 4). | Relies on CI running on a case-sensitive file system. Struct names such as `con` or `nul` cannot exist on Windows. |
| T2a | A file holds invalid UTF-8 or a second JSON value, for example after a bad merge. | Go silently repairs or drops it, so the bundle differs from what the reviewer read, or other runtimes reject it. | Invalid UTF-8 and trailing content are errors, in documents too (3.2, rule 6). | Duplicate keys inside one file are last-wins, as in documents. |
| T3 | A stray or misplaced file, such as `block/card@1.json` or `card@1.json.bak`, is silently ignored. | The reviewer believes a type changed; the bundle does not have it. | Unknown entries are errors. Only dot-files are skipped (3.2, rule 5). | A dot-file that the author meant as a type. It is not a valid name anyway. |
| T4 | The checked-in bundle differs from the tree. Reviewers read the tree; runtimes embed the bundle. | A change ships that nobody reviewed. | A test and `bundle -check` fail on any difference. The bundles are folded in review but still in the diff. `eol=lf` keeps the bytes on Windows. | A repository without the check. The spec tells authors to add it. |
| T5 | A tree with very many or very large files. | Slow or failed CI. | The files of a tree together are capped at 1 MiB, like a document. `halyard bundle` refuses a bundle over 1 MiB, which no reader would accept. A test reads the worst case, about 520,000 files of `{}`, in about 3 seconds. | Directory listings are not capped. |
| T6 | `halyard bundle` writes through a symbolic link at `OUT`, or leaves half a file. | Another file is changed, or a broken bundle is embedded. | A temporary file in the same directory, then a rename, which replaces a link instead of following it. | None known. |
| T7 | `halyard bundle` is pointed at an output path inside the tree. | The next run reads the bundle as an unknown file and fails. | Rule 5 makes this an error, not silent corruption. | None. |
| T8 | A file name or member name holds ESC, U+0085 or U+2028. | Error messages inject terminal escapes into a developer's terminal or CI log. | Error text writes every non-printing character as a `\u` escape, for trees and documents. Tested. | None known. |
| T9 | A manifest path, or the file a `-check` compares, is a FIFO or device such as `/dev/zero`. | The tool blocks or reads without end. | The CLI reads only regular files, at most 1 MiB. Tested with a FIFO. | A FIFO swapped in between the check and the open. |

## 5. Alternatives

- **One file per kind** (`blocks.json` and so on). Fewer files, but a
  change to one block type is still in a file with all others.
- **Every runtime reads trees.** Four loaders to keep in step, and each
  runtime must handle T1 to T3. Rejected for one Go loader and bundles.
- **A `$include` member in the document.** Changes the format every reader
  must understand. Rejected.

## 6. Design review

One review. Changes made:

- The CLI reads trees through `os.OpenRoot`, and `ParseFS` checks every
  entry's type before it opens it (T1).
- Invalid UTF-8 and content after the first JSON value are errors, in
  documents too (T2a).
- The bundle uses an encoder without HTML escaping; `MarshalIndent`
  escapes `<` in `list<field>` and in defaults.
- "Canonical" became "deterministic": defaults keep their spelling.
- `eol=lf` in `.gitattributes` (T4).
- A size cap of 1 MiB per file (T5).

A second check, against the PR guidance, added:

- A cap of 1 MiB on a whole tree and on a bundle, and a worst-case test
  (T5).
- Escaping of non-printing characters in error text (T8).
- Reads of regular files only, bounded, for documents and `-check`
  (T9).
- Tests for the root and the residual risks of T1.
- `bundle` writes through a temporary file and a rename (T6).
- No second name check in the loader: `Validate` rejects keys that are
  not canonical. Writing the tests showed that it accepted `Card@1`; that
  is fixed for documents too. Read errors name the file.
- `split` was dropped: one vocabulary moves once.
- Schemas for single files were dropped for now: editors cannot point a
  file pattern at a `$defs` entry, and `$schema` would need a special case.

Not taken: rejecting Windows device names such as `con` for structs. It is
listed as a residual risk under T2.
