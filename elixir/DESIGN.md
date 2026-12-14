# Halyard for Elixir: design

This document describes the Elixir package `halyard` before it is built. It
follows `spec/core.md` 2.1 and `spec/manifest.md` 1. The Go packages in
`go/` are the reference behaviour. Where this package differs from Go, the
difference is listed in section 7.

## 1. What the package offers

The package lets an Elixir server send Halyard pages. It also holds the
client-side core functions, so tests and tools can check pages the way a
client sees them.

- Structs for the wire format: shell, page, block, markup, link, action,
  frame, submit, outcome, problem and decorations.
- JSON encode and decode that match the wire format. Encoding leaves out
  the same empty members as Go. Decoding refuses the same wrong JSON types.
- Manifests: strict parsing, validation, tolerant decoding of props with
  problems, and the catalog of a set of manifests.
- Caps: lists and tokens with the limits of spec 18.2, the caps hash,
  formatting, and `Halyard.Caps.Store` for tokens (18.2.2, 18.2.3).
- The core functions: the markup tree, validation, flattening, action
  resolution, placeholders, frames and the diff rule, optimistic changes,
  the outline and the event-stream parser.
- Decorations: which decorations a client draws, and trimming a page to
  the caps.
- Type fallback (manifest.md 6): a server rewrites items whose types are
  outside the caps, with code fallbacks for declared steps.
- Server checks: the strict check of a page against the catalog and the
  caps (manifest.md 4.4), and the re-check of a submit (spec 7.1).
- A hub that wakes streams, with topics.
- `Halyard.Plug`: the HTTP binding (spec 11) as a Plug, and the
  `Halyard.Provider` behaviour that an application implements.

The package does not hold an HTTP client or the manifest compatibility
check (`halyard diff`). The Go tool covers both.

## 2. Dependencies

- Elixir 1.18 or later, for the built-in `JSON` module. Development uses
  Elixir 1.20 on OTP 29.
- The core has no dependencies. `Registry` and `Logger` come with Elixir.
- `plug` is an optional dependency. Only `Halyard.Plug` uses it. When the
  application does not depend on Plug, `Halyard.Plug` is not compiled and
  the rest of the package works.
- `phoenix_pubsub` is an optional dependency. Only `Halyard.Hub.PubSub`
  uses it, and it is compiled only when Phoenix.PubSub is present.
- No JSON library. The package uses `JSON` from the standard library.

## 3. Module layout

| Module | Contents | Go counterpart |
|---|---|---|
| `Halyard` | The version and the core functions, delegated to the modules below. `decode/2` and `encode!/1`. | package `halyard` |
| `Halyard.Page`, `Block`, `Markup`, `Link`, `Action`, `Scope`, `Class`, `Problem`, `Submit`, `Outcome` (with `needs_input/2`, spec 7.2), `Frame`, `Patch`, `Shell`, `Decoration` | Wire structs. Each has `from_map/1` and `to_map/1` and implements `JSON.Encoder`. | `types.go` |
| `Halyard.Wire` | The shared field codec behind the structs. Internal. | `encoding/json` tags |
| `Halyard.Tree` | `build/1`, `validate/1`, `flatten/1`, `find/2`. `Halyard.Tree.Node`. `Halyard.InvalidPage`. | `tree.go` |
| `Halyard.Resolver` | `new/1`, `page_actions/1`, `markup_actions/2`, `block_actions/2`, `field_actions/3`, `drop_targets/3`, `drop_action/3`, `fill/4`, `query/3` (the form is `a.form`), `form?/1`, `form_inputs/2`, `form_fields/2`, `form_of/1`, `form_action?/1`, `query_form?/1`, `form_actions/2`, `enter_action/2`, `preconditions/3`, `escape/1`. | `actions.go` |
| `Halyard.Form` | Input blocks and form markup (spec 6.5): `input?/1`, `decode/1`, `initial/1`. | `forms.go` |
| `Halyard.Query` | `values/2`, `parse/1` (also `Halyard.parse_query/1`), `max_path/0`. | `query.go` |
| `Halyard.Frames` | `apply_frame/2`, `diff/2`. | `frame.go` |
| `Halyard.Optimistic` | `move/3`, `set/5`, `optimistic/3`, `display/3`. | `frame.go` |
| `Halyard.Order` | `refresh_preconditions/2`, `frame_block/2`. | `order.go` |
| `Halyard.Outline` | `render/1`. | `frame.go` |
| `Halyard.SSE` | A parser that takes chunks and returns frames, and `encode/1` for one frame. | `sse.go` |
| `Halyard.Decor` | `decor_for/5`, `trim/3`. | `decor.go` |
| `Halyard.TypeName` | `parse/1` (`vocab.name@major`), `valid?/1`, `short?/1`, `name_part/1`, `same?/2` (byte equality). | `manifest/typename.go` |
| `Halyard.Caps` | `parse_value/1`, `parse/1`, `new/1`, `has?/2`, `names/1`, `to_string/1`, `format/1`, `hash/1`, `snap/2`, `profiles/1`. |
| `Halyard.Caps.Store` | `start_link/1`, `lookup/2`, `post/2`: pinned profiles and a bounded LRU in ETS; modes `:open` (default), `:mixed`, `:closed`. The `:halyard` application starts `Halyard.Caps.Store.Default` in `:open`, which `Halyard.Plug` uses unless `:caps_store` says otherwise (`nil`: closed). | `manifest/caps.go` |
| `Halyard.Manifest` | The manifest structs, `parse/1`, `parse!/1`, `validate/1`, `decode/4`, `names/1`, `defines?/2`. `Halyard.Manifest.Result` and `Halyard.Manifest.Problem`. | `manifest/manifest.go`, `decode.go`, `validate.go` |
| `Halyard.Manifest.Values` | Helpers for the code that `Halyard.Vocabulary` defines. | `manifest/values.go` |
| `Halyard.Vocabulary` | Defines typed structs for a manifest at compile time. See `DESIGN-vocabulary.md`. | `halyard gen` |
| `Halyard.Manifest.Fallback`, `Halyard.Manifest.Expr` | A fallback entry and its expressions: `eval/2`, `resolve/2`, `template/2`, `text/1`, `eval_step/2`. | `manifest/fallback.go`, `fallback_validate.go` |
| `Halyard.Catalog` | `new/1`, `baseline/0`, `types/1`, `lookup/2`, `decoration_applies?/4`, `decode/4`, `prop_types/2`, `candidates/3`, `declares?/4`, `catalog_json/1`, `manifests_json/1`. | `manifest/catalog.go`, `manifest/route.go` |
| `Halyard.Fallback` | `check/2`, `page/4`, `shell/4` (region entries of the shell), `frame/4`. A region entry with no route is removed, and reported only when a candidate failed. `Halyard.Fallback.Item` and `Halyard.Fallback.Problem`. | `fallback.go` |
| `Halyard.CapsFallback` | `page/2`, `shell/2`, `frame/2`: what a server leaves out for the caps, after the type fallback (spec 18.3). | `capsfallback.go` |
| `Halyard.Baseline` | The baseline manifest and typed structs for it, from `priv/halyard.json` by `Halyard.Vocabulary`. | `baseline` |
| `Halyard.Regions` | `regions_of/2` (the region entries of a screen), `open/4` (an action of kind `open` with `region`), `navigate/3` (navigation from a region page), `keep/3` (region stacks across a screen change), `problems/1` (the strict check) (spec 10.2). `Halyard.Region` is the entry struct. A page's `regions` is nil when absent and `[]` when empty; the encoder keeps the two apart. | `regions.go` |
| `Halyard.Menu` | `menu_of/2` (the menu of a screen), `entries/1`, `main_entries/1`, `keys/1` (spec 10.4), `open/4` (the user chooses an entry: `{:ok, stacks}`, `:task` or `:screen`), `stack/2` (the screen stack after an entry that does not open in a region), `current_entry/2` (the entry to mark as current), `too_many_main?/1` and `problems/1` (the strict check of a menu page), `valid_key?/1` (spec 10.6). `Halyard.Menu.Entry` is the entry struct. `Halyard.Plug` runs `problems/1` on the page served at the shell's `menu` (same part before `?`). | `domain/action/menu.go` |
| `Halyard.Bulk` | `cap/0`, `max_subjects/0`, `bulk?/1` (spec 6.8). `Halyard.Server.check/2` checks bulk submits. | `bulk.go` |
| `Halyard.Upload` | `cap/0`, `header/0`, `relation_path/2` (spec 6.5.2, 11.1). | `upload.go` |
| `Halyard.UploadTokens` | A GenServer for upload ids: `store/3`, `put/3`, `room/2`, `take/3`, `claim/4`, `sweep/1`; options `:per_owner`, `:total`, `:on_expire`, `:sweep_every` (spec 11.1). | `server.UploadTokens` |
| `Halyard.Server` | `check/2` (submit re-check), `check_page/3`, `check_shell/3`, `check_frame/3`, `trim_actions/2`. | `server/server.go` `Check`, `server/validate.go` |
| `Halyard.Hub` | A `Registry` with `subscribe/2`, `unsubscribe/1`, `notify/2`; the same functions take `{adapter, arg}`. `Halyard.Hub.Adapter` is the behaviour. | `server.Hub` |
| `Halyard.Hub.PubSub` | A hub on `Phoenix.PubSub`, for clusters. See `DESIGN-hub.md`. | none |
| `Halyard.Provider` | The behaviour an application implements. Optional callbacks `topics/2`, `upload/5` and `authorize_upload/1`. | `server.Provider`, `server.Topics`, `server.Uploader`, `server.UploadAuthorizer` |
| `Halyard.Plug` | The routes of spec 11. | `server.Handler` |

## 4. Mapping to the Go API

Data is immutable, so there is no `Clone`. Functions that fail in Go with
an `error` return `{:ok, value}` or `{:error, reason}` in Elixir.

- `Tree(p)` is `Halyard.Tree.build(page)`. It returns `{:ok, root}` or
  `{:error, %Halyard.InvalidPage{code: code, id: id}}`. `Validate(p)`
  returns `:ok` or the same error.
- `NewResolver(p)` is `Halyard.Resolver.new(page, opts)`. The options
  `catalog:` and `caps:` say which vocabulary action kinds the client runs;
  without them it runs none. Action lists return `%Halyard.Action{}`
  values in page order.
- `ApplyFrame` returns `{:ok, page}`, `:reload` or `:gone`. `Diff`
  returns a `%Halyard.Frame{}`.
- `PropTypes` is a function from a block type to `{:ok, map}` or `:error`.
  A `%Halyard.Catalog{}` may be passed instead. `nil` means the baseline.
- `Optimistic` returns `{:ok, page}` or `:error`. `Display` returns a page.
- `Outline` returns `{:ok, text}` or the tree error.
- `SSEDecoder` is `Halyard.SSE.new/0` and `Halyard.SSE.feed/2`, which
  returns `{:ok, frames, parser}` or `{:error, reason}`.
- `manifest.Parse` is `Halyard.Manifest.parse/1`. It takes a JSON binary
  or a decoded map and returns `{:ok, manifest}` or `{:error, message}`.
  The message joins every validation error with a newline, as Go's
  `errors.Join` does.
- `Catalog.Decode` returns `{:ok, %Halyard.Manifest.Result{}}` or
  `:error` when the catalog has no such type of that kind.
- `manifest.Kind` values are the atoms `:block`, `:markup`, `:link`,
  `:lens`, `:decoration` and `:action`. They become strings on the wire.
  Strings from input are never turned into atoms.
- `Caps` is `%Halyard.Caps{}`. `ParseCaps` returns `{:ok, caps}` or
  `{:error, :bad_caps}`. The error never holds the value.
- `server.Provider` is the behaviour `Halyard.Provider` with the callbacks
  `shell(conn)`, `page(conn, path, caps)` and `submit(conn, submit, caps)`.
  Each returns `{:ok, value}` or `{:error, reason}`. The reasons
  `:not_found` and `:forbidden` are `ErrNotFound` and `ErrForbidden`. The
  optional callback `topics(conn, path)` is the `Topics` extension. The
  provider gets the `Plug.Conn`, so it reads the `Authorization` header
  itself. `Halyard.Plug.authorization/1` is a helper for that.
- `server.Options` are the options of `Halyard.Plug`: `:provider`
  (required), `:catalog`, `:hub`, `:heartbeat` (milliseconds, default
  15000), `:max_body` (bytes, default 1 MiB), `:validate` and
  `:fallbacks`.
- `Fallback` is `Halyard.Fallback.page/4` and `frame/4` with the options
  `:code`, `:context`, `:report` and `:strict`. They return `{:ok, value}`
  or `{:error, :fallback}` for `ErrFallback`. A `CodeFallback` is
  `{from, to, fun}`; `fun.(context, item)` returns `{:ok, label, props}`
  or `{:error, reason}`. The plug passes the `Plug.Conn` as the context.
  `FallbackProblem` reasons are atoms such as `:no_route`.
- `server.Hub` is `Halyard.Hub`, a named `Registry` that the application
  starts in its supervision tree. The `:hub` option also takes
  `{adapter, arg}`, such as `{Halyard.Hub.PubSub, MyApp.PubSub}`.

Props are maps with string keys, as `JSON.decode/1` gives them. Code that
builds props by hand may use atom keys; the manifest decoder turns them
into strings before it reads them.

## 5. The Plug adapter

`Halyard.Plug` serves these routes under the path it is mounted on, such as
`forward "/halyard", to: Halyard.Plug, init_opts: [provider: MyProvider]`:

| Route | Answer |
|---|---|
| `GET /shell` | 200 with the shell. |
| `GET /catalog` | 200 with the catalog, computed once in `init/1`. |
| `GET /manifests` | 200 with the manifests, computed once in `init/1`. |
| `GET /page?path=&caps=` | 200 with the page. |
| `POST /submit?caps=` | 200 with the outcome, also when refused. |
| `POST /caps` with `{"caps": [names]}` | 200 with `{"caps": token}` (spec 18.2.2). |
| `GET /stream?path=&position=&caps=` | 200 `text/event-stream`, or 204 for a static page. |
| `POST /upload` | 200 with `{"id": ...}`, only for a provider with `upload/5` (spec 11.1). |

The status codes and Problem bodies are the Go server's:

| Case | Status | Body |
|---|---|---|
| Bad caps, or `caps` given twice | 400 | `{"code":"invalid","detail":"Malformed caps."}` |
| A caps token the server does not know | 409 | `{"code":"caps-unknown","detail":"Unknown caps token."}`, before the provider is called |
| Bad submit body, body over the limit, empty `path` or `action` | 400 | `{"code":"invalid","detail":"Malformed submit."}` |
| Provider returns `:not_found` | 404 | `{"code":"not_found","detail":"No such page."}` |
| Provider returns `:forbidden` | 403 | `{"code":"forbidden","detail":"You do not have access to this page."}` |
| Any other provider error, a raise, or a failed strict check | 500 | `{"code":"unavailable","detail":"The server failed."}` |

Every answer carries `Cache-Control: no-store`. JSON answers carry
`application/json; charset=utf-8`. Problem bodies and pages end with a
newline, as Go's `json.Encoder` writes them. An unknown route answers 404
and a known route with another method answers 405.

The submit flow follows Go. When the outcome has no frame, the adapter
fetches the page again and sends a `page` frame, or a `reload` frame when
that fails. After a `stored` outcome it notifies the hub with the
outcome's `topics`, or every stream when they are empty. `topics` is a
struct key that is never encoded or decoded, as Go's `Outcome.Topics`
with `json:"-"`. Without it, N open streams meant N page builds per
submit. The automatic notify stays for providers that implement
`topics/2`: skipping it would turn their submits into missed wake-ups.
Streams get no debounce. A subscriber holds one pending wake-up, so a
burst costs a stream at most two page builds.

The stream follows Go. It parses the caps once. It fetches the page, then
asks the provider for topics. When `topics/2` returns `{:error, :static}`
the stream answers 204 with no body. Otherwise it subscribes and sends a
`page` frame first only when the client's position differs. Right after
subscribing it fetches the page once more, as a wake-up does, so a change
made before the subscription is not lost. On a wake-up it fetches the
page: `:not_found` or `:forbidden` sends a `gone` frame and ends the
stream; `:reload` sends a `reload` frame, logs at debug level and ends it;
another error or a failed strict check sends a `reload` frame, logs an
error and ends it; an unchanged position sends nothing; otherwise it sends
the diff. `:reload` from the first fetch also sends a `reload` frame.
A comment `: hb` goes out every heartbeat. When a write fails, the client
is gone and the stream ends.

Wake-ups coalesce. Before it fetches the page, the stream drops every other
wake-up message for its subscription from the mailbox. On exit it
unsubscribes, cancels its heartbeat timer and drops its own leftover
messages. This matters on Bandit, which reuses the connection process for
the next request.

The adapter reads the request body itself with `Plug.Conn.read_body/2` and
a length limit. It must run before `Plug.Parsers`, or on a path that the
parsers skip. When a parser has already read the body, the adapter uses
`conn.body_params` instead, and the parser's own limit applies. The
upload route does not: it answers 500 and logs an error, because the
body was read before authorization.

## 6. Threat model

The adapter faces the network. The core functions also run on data from the
provider, which the application controls. The threats and mitigations are
the Go server's, with two additions for the BEAM (atoms and processes).

| Threat | Mitigation |
|---|---|
| A huge or crafted `caps` value costs memory or CPU. | `Halyard.Caps.parse/1` refuses a value over 4096 bytes or with more than 256 names before it splits the value. Each name must match the type-name grammar, anchored with `\A` and `\z`, so a trailing newline cannot pass. A `caps` parameter given twice is refused. |
| An error answer reflects attacker input (reflected content, log forging in clients). | No answer echoes input. The bad-caps and bad-submit bodies are fixed strings. The 404 and 403 bodies are fixed strings and do not name the path. |
| A strict-check failure leaks page content or internals. | With `:validate`, `Halyard.Server.check_page/3` returns a list of lines. The adapter logs them and answers the generic 500 body. The lines never reach the client. A provider error or a raise is handled the same way. |
| A large submit body exhausts memory. | The body is read with a limit, 1 MiB by default. A larger body gives 400. The JSON decoder never runs on more than the limit. |
| A stream holds resources forever. | A stream holds one process and one `Registry` entry. The heartbeat finds a closed connection on its next write and ends the stream. Wake-ups coalesce, so a burst of notifications costs one page fetch per stream. Limits on the number of streams belong to the HTTP server, as in Go. |
| Input creates atoms and exhausts the atom table. | Decoding never calls `String.to_atom/1`. JSON keys stay strings. Kind names map to atoms through a fixed table, and unknown kinds are refused. |
| Labels, details or props carry markup or script. | The package treats them as text only. It never renders HTML. The outline is plain text. Answers are JSON with an explicit content type. Clients must not interpret them (spec 15). |
| A client chooses an operation or bypasses classes. | A submit carries an action id only. `Halyard.Server.check/2` re-resolves the action against the page the server builds now, and refuses with `unknown_action`. Classes stay hints. |
| A client with an old page, or one that omits preconditions, overwrites a newer value. | `check_preconditions/2` compares tokens with the page the server builds now and refuses with `stale`. `require_preconditions/3` (opt-in) refuses a missing token for a touched field with `invalid`. Neither is atomic: the data source still compares in its write. |
| A shared cache serves one user's page to another. | Every answer carries `Cache-Control: no-store`. |
| `POST /caps` fills server memory with lists. | The body is at most 64 KiB and 1024 names. `Halyard.Caps.Store` keeps at most `:max` lists (LRU, default 4096 in `:open`, 256 in `:mixed`) besides the pinned profiles, and each list holds only names the catalog or the core defines; `:mixed` stops storing when full and `:closed` stores nothing. A list is stored only under the hash the store computes. A returned token stands for a subset of the posted names, so caps never fail open. Rate limiting is left to the application, like every endpoint without sign-in. Residual: one process serialises posts and LRU touches, so a flood of posts slows token posts (not lookups, which read ETS). |
| Caps change which data a user sees. | The provider gets the caps only to choose types. The behaviour docs say to authorize before mapping to types. |
| A placeholder value changes the shape of a path. | `Halyard.Resolver.fill/4` percent-encodes every byte outside the unreserved set and refuses `.` and `..`. |
| A query form value changes the shape of a path. | `Halyard.Resolver.query/3` percent-encodes names and values with the same rule. |
| A long `path` costs memory or CPU in the provider. | The page and stream endpoints refuse a `path` over 2048 bytes with 400 and a fixed body. |
| A user who may not upload makes the server read and store a large body. | The upload route checks exactly one `Halyard-Upload: 1` header, the media type and a declared `Content-Length` over `:max_upload` plus 1 MiB, then calls `authorize_upload/1`, and only then reads the body. `init/1` raises for a provider with `upload/5` but no `authorize_upload/1`. A body that a parser already read gets 500 and a log line. Residual: a proxy that buffers bodies reads the body first. |
| A body of many small parts costs time, memory or temporary files. | The body is streamed with `Plug.Conn.read_part_headers/2`: the first part must be the `file` part, it is written to one temporary file cut off at `:max_upload`, and any further part is refused. The temporary file is removed when `upload/5` returns. A worst-case test sends about 1 MiB of tiny parts. |
| Anonymous requests share upload ids. | `Halyard.UploadTokens` refuses an empty or nil owner. |
| Uploads that no submit uses fill memory or disk. | `Halyard.UploadTokens` caps pending ids per owner (50) and in total (10000); over a cap the route answers 429 `unavailable`. Ids expire after an hour; `:on_expire` lets the application delete the file. Sweeps pop expired ids from the front of a queue, so the cost is amortized constant, and a timer sweeps every minute. Residual: ids live in one process; after a restart or on another node they are lost, and the application deletes unclaimed files older than an hour itself. `:on_expire` runs in the store's process, so a slow callback delays it. |
| An upload id of another user is guessed or used up. | Ids have 128 random bits and are bound to the owner. `take/3` keeps a foreign id. `claim/4` gives the same `invalid` problem at `/values/<name>` for an unknown, expired, foreign or reused id. |
| A bulk submit or a relation value reveals which records exist, or acts on forbidden ones. | `Halyard.Server.check/2` checks the bulk shape (at most 500 distinct ids) and that the action applies to each subject, in linear time. Authorizing each subject and re-checking a relation value are provider obligations (spec 15); `test/halyard/access_test.exs` holds a reference provider that does both. |
| A region `path` or `to` leads off the server. | `Halyard.Regions.regions_of/2` drops an entry whose path breaks the path rules of spec 10.1; `open/4` and `navigate/3` ignore a bad `to`. |
| A provider reads repeated query names wrongly. | `Halyard.parse_query/1` keeps every pair in order. `Plug.Conn.Query.decode/1` keeps only the last. |

Authentication is out of scope, as in Go. The provider reads the token from
the conn and uses it for every read and write.

## 7. Differences from Go

These are deliberate. None changes a vector result.

- Go matches JSON member names without regard to case. Elixir matches them
  exactly, as the spec writes them.
- Go decodes the first JSON value of a submit body and ignores what
  follows. Elixir refuses trailing data.
- When a JSON object repeats a key, Go keeps the last value and Elixir's
  `JSON` keeps the first.
- Go writes `null` for a page whose `blocks` is nil. Elixir writes `[]`,
  which the schema requires.
- A selector member that is not a string is kept as given, so the page
  encodes back unchanged. Go replaces it with a sentinel. Both never match.
- A raise in a provider callback gives the generic 500 body. In Go a panic
  ends the connection.
- A float with no fraction becomes its integer text in an optimistic `set`,
  as Go writes it. Other floats use Elixir's shortest form, which can
  differ from Go's for very large or very small values.
- A code fallback has no context to cancel. An error, any other return,
  a raise, a throw or an exit fails the step, as an error or a panic does
  in Go.
- An integer in a fallback template is written in full below 1e21. Go
  writes a `number` member through a float, so an integer above 2^53 in
  a `number` member can differ.
- `to_map/1` keeps an empty `map` or `object` of a fallback expression.
  Go leaves them out, which turns `{"object": {}}` into an invalid
  expression.
- `Halyard.Vocabulary` refuses a manifest file with a repeated key or with
  data after the JSON value. `halyard gen` accepts both, and member names
  in another case.
- The hub is pluggable (`Halyard.Hub.Adapter`), with an adapter on
  Phoenix.PubSub for clusters. Go has one concrete in-process `Hub`. A
  failed notify after a stored submit is logged, and the submit is answered
  as usual.

## 8. Checked against the Go server

Before writing code, each Go server behaviour was checked against this
design:

- caps: byte and name limits, grammar, duplicate parameter, no echo,
  unknown tokens (409), `POST /caps`, store modes and LRU bound;
- the generic 500 for a failed strict check, on page, submit frame and
  stream, with the problems sent to the log only;
- the reload frame when the page after a submit cannot be built;
- the hub notify after a stored outcome only, with the outcome's topics;
- the stream: first frame only on a position change, gone on 403 and 404,
  reload on another error, diff otherwise, heartbeat comments;
- the body limit and the check for an empty `path` or `action`;
- `Cache-Control: no-store` on every answer;
- catalog and manifests computed once at start;
- a missing provider is an error at start (`init/1` raises).

No gaps were found that need a spec change.
