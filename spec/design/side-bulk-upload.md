# Design: side page, bulk actions, relation and file inputs, uploads

Status: accepted. It records the design and the threat model of the core
2.1 additions for the rela port. The rules are in `spec/core.md` 6.5.2,
6.8, 10.2, 11.1 and 15. Go, TypeScript, Elixir and Swift implement them.
Regions (`regions.md`) replaced the side page. Section 4.1 keeps the old
decision for the record; threat rows T12 to T14 and T20 cover regions.

## 1. Problem

rela's web interface has parts that Halyard core 2.0 cannot express:

1. A **sidebar** that changes with the space and shows live counts, such
   as "Bugs 5". The shell `nav` is static and has no stream.
2. **Bulk actions** on a list: select rows and close them all at once.
3. Form inputs that pick a **related record** from a long list, take a
   **file**, or hold **Markdown**.

The port needs all of them on four clients (web, iOS, macOS, terminal),
without any rela knowledge in the clients.

## 2. Terms

- **Side page**: a page the client shows beside the current screen, with
  its own stream. Named by `side` on a page or on the shell.
- **Bulk action**: a block-level action with `submit` and `many`. The
  client may submit it for several blocks at once, with `subjects`.
- **Relation input**: a form input whose value is the id of a block on
  another page, the **source** page.
- **Upload id**: the random id the server returns for an uploaded file.
  The client sends it as the value of a `file` input.
- **Pending upload**: an upload id that no submit has used yet.
- **Provider**: the application code that builds pages and handles
  submits. The Halyard library calls it. It knows who may see and change
  what; the library does not.
- **Caps**: the types and features a client lists in its requests
  (spec 18). `many@1` and `upload@1` are new caps.

## 3. Goals and non-goals

Goals:

- Each feature works on every client from the core rules alone.
- A client without the new caps still gets a working page.
- No feature lets a user see or change more than before.
- The library enforces what it can, and gives the provider hooks for the
  rest.

Non-goals:

- Shared upload storage across server instances. Ids live in one
  process.
- A rich text model. Markdown is text with a hint.
- Resumable or chunked uploads.

## 4. Decisions

### 4.1 Side page (replaced by regions)

Regions (`regions.md`, core 10.2) replace this decision. A sidebar is now
a region of type `sidebar@1`.

- `side` is a path on a page or on the shell. The page's `side` wins. A
  page in space `x` names `/s/x/_side`, so the sidebar follows the space.
- The client keeps one side page and its stream while the side path stays
  the same.
- The side page is not a stack entry. A submit from it sends no `stack`.
  Navigation from it replaces the whole stack with one entry, like a shell
  `nav` entry. `dismiss` and `until` have no effect there.
- Before navigation from the side page replaces a stack with unsaved form
  edits, the client asks the user.
- Without `side@1`, the server sends no `side` and the client uses `nav`.

Rejected: badges in the shell (no stream); a fixed shell-only side page
(cannot follow the space); a side page at a fixed path by convention (not
discoverable).

### 4.2 Bulk actions (6.8)

- A bulk submit carries `subjects`, at most 500 distinct ids, and no
  `subject`, `target`, `field` or `preconditions`.
- The library checks the shape and that the action applies to every
  subject. It refuses with `invalid` or with `unknown_action` naming the
  subject.
- The provider authorizes each subject. It either refuses the whole submit
  (nothing stored) or stores some and warns about the skipped ones.
- A bulk submit has no preconditions and no optimistic change.
- Without `many@1`, the server removes `many`, so the client offers the
  action for one block.

### 4.3 Relation, file and Markdown inputs (6.5.2)

- A relation input names a `source` page. The client fetches it with the
  user's text as query `q` and offers its blocks as choices. The source is
  an ordinary page, built for the user.
- `format: "markdown"` on `longtext` is a hint. An unknown format reads as
  plain `longtext`.
- A `file` input sends an upload id. Without `upload@1`, the server leaves
  out the whole action, because text cannot stand in for a file.

### 4.4 Uploads (11.1)

- `POST {base}/upload` takes `multipart/form-data` with exactly one part,
  the `file` part with a file name, and exactly one header
  `Halyard-Upload: 1`. The server streams the body, writes the file part
  to a temporary file cut off at the limit, and refuses any other part.
  The temporary file is removed when the provider's `Upload` returns.
- The server checks the header, the media type, a declared
  `Content-Length` and the user's right to upload before it reads the
  body. The pre-authorization hook is required: Go's `Handler` returns an
  error for an `Uploader` that is not an `UploadAuthorizer`, and Elixir's
  `Halyard.Plug.init/1` raises for a provider with `upload/5` but no
  `authorize_upload/1`.
- Elixir refuses an upload whose body a parser already read (the plug was
  mounted after `Plug.Parsers`) with 500 and a log line, because the
  checks above did not run.
- The token store refuses an empty owner, so anonymous requests cannot
  share upload ids.
- Upload ids are random (128 bits), bound to the user and expire after one
  hour unused. A submit uses an id once. That is how the Go and Elixir
  token stores do it; core 11.1 only asks for an opaque, unguessable id, so
  a server with shared storage may sign its ids instead.
- Pending uploads are capped per user (default 50) and in total (default
  10000). Over a cap the server answers 429 with code `unavailable`. We
  chose 429 over 413 because the request is fine; the user only has to
  wait or submit.
- The token store sweeps expired ids from the front of a queue ordered by
  expiry, so each id costs constant time to remove. A periodic sweep runs
  too, so files are deleted even when no new uploads arrive.
- When an id expires unused, the store calls `OnExpire` (Go) or
  `:on_expire` (Elixir), so the provider deletes the stored file.
- `UploadTokens.Claim` (Go) and `UploadTokens.claim/4` (Elixir) take an id
  from a submit and give the same `invalid` problem at `/values/<name>`
  for an unknown, expired, foreign or reused id.

### 4.5 Caps fallback

Servers strip region entries whose type is not in the caps, `many` and
`file` actions for clients without the
caps. The caps fallback runs after the type fallback, on pages and on
outcome frames.

## 5. Provider obligations

The library cannot know who may see a record. These checks belong to the
provider. Spec 15 lists them as provider obligations. Each has a reference
provider test in Go (`go/server/upload_test.go`) and Elixir
(`elixir/test/halyard/access_test.exs`).

| Obligation | Library support | Reference test |
|---|---|---|
| Authorize each subject of a bulk submit | `Check` resolves the action per subject | One forbidden subject refuses the whole submit, names it, stores nothing |
| Check a relation value again on submit | None: the lookup is the provider's | Missing, hidden and forbidden targets get byte-identical answers, `invalid` at `/values/p` |
| Check an upload id on submit | `UploadTokens.Claim` | Foreign, unknown, reused and expired ids get `invalid` at `/values/f` |
| Authorize an upload before the body | Required pre-parse hook and `Content-Length` check | A refused user gets 403; the body is not read and `Upload` is not called |
| Delete unclaimed files | `OnExpire`, `Sweep`, `Run` | Each expired id reaches `OnExpire` once; taken ids never do |

## 6. Threat model

Assets: records and their existence, file contents, the user's credential,
the server's storage, memory and CPU.

Actors: the user, another user of the same server, a malicious client, a
malicious web site the user visits, and a server operator.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A user who may not upload sends a large body. | The server reads, parses and stores it before it refuses. | The server authorizes before it reads the body (11.1). A declared `Content-Length` over the limit is refused at once. The body is cut off at the limit while it is read. | A proxy that buffers whole bodies reads them before the server sees the request. The hook is required, so every provider has one. |
| T2 | A user fills the server's storage with uploads that no submit uses. | Disk full; memory of the token store grows. | Caps per user and in total, 429 over a cap. Ids expire after one hour and `OnExpire` deletes the file. | A user may upload up to the per-user cap every hour. Many accounts together reach the total cap and lock out uploads for others until ids expire. |
| T3 | The server restarts, or runs as several instances with in-memory tokens. | An upload on one instance cannot be used on another; files whose ids were lost are never reported to `OnExpire`. | Spec 11.1: the server deletes stored files older than one hour that no submit claimed. Documented on the token store. Route a user to one instance, or use a shared store with the same rules. | Orphaned files until the application's own cleanup runs. A submit on the wrong instance is refused as `invalid` and the user uploads again. |
| T4 | Another site makes the user's browser upload with the user's cookies (CSRF). | Files stored in the user's name. | The `Halyard-Upload: 1` header forces a CORS preflight. Exactly one header with the value `1` is accepted, in Go and Elixir alike. | A server that allows credentialed CORS from untrusted origins (spec 15 forbids this). |
| T5 | A user guesses or reuses another user's upload id. | The other user's file attached to the attacker's record. | 128 random bits; ids bound to the owner; one use; the same `invalid` for unknown, expired, foreign and reused ids. A foreign take does not remove the id. | None known. |
| T6 | An uploaded file is served as a page of the server's origin. | Stored XSS. | Downloads use `Content-Disposition: attachment`, `nosniff` and `Content-Security-Policy: sandbox`. Clients save downloads, never navigate to them. The server does not trust the client's name or media type. | A server that ignores spec 15. |
| T7 | A relation picker lists records the user may not see, or the submit accepts a hidden target. | The picker or the refusal reveals that a record exists (existence oracle). | The source page is built for the user. On submit the provider checks the id again and gives the same `invalid` for missing, hidden and forbidden targets. | A provider that forgets the second check. A timing difference between a missing and a hidden target. |
| T8 | A bulk submit with hidden ids reveals which exist. | Existence oracle through the problem code. | `unknown_action` for both missing and hidden blocks. The provider authorizes every subject before it stores any. | A provider that answers `forbidden` for a hidden block. Visible but forbidden blocks get `forbidden`, which reveals only what the user already sees. |
| T9 | A bulk submit costs too much work. | CPU exhaustion. | At most 500 subjects; the shape check is linear; `Check` of 500 subjects runs well under 50 ms (tested). | The provider's own per-subject work. |
| T10 | Wrong JSON types in `subjects`, `source` or `format`. | A crash or a type confusion. | Strict decoding: a wrong type is a 400 on a submit, a decode error on a page. `[null]` decodes as an empty id and is refused as `invalid`. Tested in Go and Elixir. | None known. |
| T11 | Line separators (U+2028, U+2029, U+0085) in relation text break a path or a log line. | A path or log of another shape. | The text is percent-encoded into the query, so it stays data. Tested. | None known. |
| T12 | A region page or navigation from it leads off the server. | Phishing through a trusted client. | Every region `path` and every `to` follow the path rules of 10.1; a client drops an entry or ignores an `open` that breaks them. Navigation from a region only pushes or replaces the screen stack with such a path. A region submit sends no stack. Only the user's activation of an `open` action fills a region; an outcome cannot name one. | A web client that maps paths to URLs must still check the origin (15). That a region submit sends no stack is tested in the Lit client only. |
| T13 | Navigation from a region, or opening a page in a region, drops unsaved form edits. | Data loss. | The client asks the user first (10.2.5). | None for conforming clients. |
| T14 | A region page shows counts over hidden records ("Bugs 5"). | Existence oracle. | Spec 15: counts are computed over what the user may see. Every region page is built for the user like any page. | A provider that counts over all records. |
| T15 | Markdown runs raw HTML, links lead off the server, or remote images leak the reader's address. | XSS, phishing, tracking. | Clients never render raw HTML from Markdown. Relative links navigate in the app; `http(s)` links open only after the user confirms the address; remote images are not loaded. | A client renderer bug. The vocabulary rules in `halyard-components` carry the client side. |
| T16 | Caps hide an action, and the user acts on it anyway. | Bypass of a check that only the client made. | Caps choose drawing only. The server checks every submit (7.1), whatever the caps. | None. |
| T17 | The token store's sweep blocks other requests. | Latency spikes. | Sweeping is amortized constant per id; compaction is bounded by twice the live ids; `OnExpire` runs outside the lock in Go. | In Elixir `on_expire` runs in the store's process, so a slow callback delays other calls. |
| T18 | A body of thousands of tiny parts, or a part before or after the file, costs parsing time, memory and temporary files. | Parser exhaustion. | The body is streamed; the first part must be the file part and the server stops at the second. Worst-case tests in Go and Elixir: about 1 MiB of tiny parts is refused within 200 ms, with under 2 to 4 MiB allocated and no temporary file left. | Header bytes of the first part, capped by the multipart reader. |
| T19 | An anonymous request uploads and another anonymous request uses the id. | Files cross between users who share an empty owner. | The token store refuses an empty owner; the upload answers 403. | A provider that maps different users to one owner string. |
| T20 | A screen with many regions, or a deep region stack, holds many streams. On HTTP/1.1 a browser allows six connections per origin across all tabs. | Connection exhaustion: pages in other tabs stop loading or stop updating. | At most 32 regions per screen. A client closes the streams of region pages it does not show (10.2.4). Static pages answer 204 and hold no stream. Core 11 advises HTTP/2, which carries about 100 streams on one connection. | Two tabs with a sidebar, a double flyout and an inspector each need ten streams, over the HTTP/1.1 limit. A server on HTTP/1.1 behind no HTTP/2 proxy stays exposed. Closing hidden streams is tested in the Lit client only. |

## 7. Changes

- `spec/core.md`: 6.5.2, 6.8, 10.2, 11.1 (pre-parse authorization, one
  header, one file part, an owner for every id, caps and 429, cleanup of
  unclaimed files) and 15 (provider obligations, upload risks).
- Go: the `Page`, `Shell`, `Action`, `Input` and `Submit` fields `side`,
  `many`, `source`, `format` and `subjects`; `SidePath`, `SideNavigate`,
  `IsBulk`, `Resolver.BulkActions`, `RelationPath` and the caps fallback.
  In `server`: `Check` for bulk submits, `Uploader` and the required
  `UploadAuthorizer`, `ErrTooLarge`, `ErrUploadRefused`,
  `ErrTooManyUploads`, and `UploadTokens` with `PerOwner`, `Total`,
  `OnExpire`, `Store`, `Put`, `Room`, `Take`, `Claim`, `Sweep` and `Run`.
  `client.Client.Upload` sends one file part.
- Elixir: the same struct fields; `Halyard.Side`, `Halyard.Bulk`,
  `Halyard.Upload`, `Halyard.CapsFallback`, bulk checks in
  `Halyard.Server.check/2`; the callbacks `upload/5` and the required
  `authorize_upload/1`; `Halyard.UploadTokens` as a GenServer with
  `store/3`, `put/3`, `room/2`, `take/3`, `claim/4`, `sweep/1` and the
  options `:per_owner`, `:total`, `:on_expire`, `:sweep_every`; the plug
  option `:upload_dir`.
- TypeScript: the same type fields; `sidePath`, `sideNavigate`,
  `SideTracker`, `isBulk`, `bulkActions`, `check`, `relationPath`,
  `relationChoices`, `capsFallbackPage`, `capsFallbackShell`,
  `capsFallbackFrame` and the cap constants; `HalyardClient.upload`, which
  sends one file part and one `Halyard-Upload: 1` header;
  `PageSession.submit` takes `subjects` and sends no optimistic change or
  preconditions for them, and a side session sends no `stack`.
- Swift: the same type fields; `sidePath`, `sideNavigate`, `isBulk`,
  `check`, `relationPath`, `relationChoices`, the caps fallback and the cap
  constants; `FileClient` with `HalyardClient.upload` (one file part, a
  file name without line breaks, one header set with `setValue`) and
  `download` (paths that pass 10.1 only); session submits with
  `subjects`; the client submit queue (7.3).
- TypeScript and Swift clients cannot send the upload header twice, so
  they need no change for the one-header rule.
