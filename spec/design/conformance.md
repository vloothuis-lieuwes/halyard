# Design: production-grade conformance

Status: built, revised after one design review. It changes no rule in
`spec/core.md`; where the spec is silent, a check warns instead of
failing (section 8 lists the gaps). It extends `halyard conform`, both
fixture providers, and the vectors.

## 1. Problem

`halyard conform` checks the happy path of a server: valid documents, caps
parsing, 404, `unknown_action` and a few stream cases. The vectors check
the pure client functions on small, friendly pages. An implementation can
pass both and still fail in production:

- A server that answers a malformed or huge submit with 500, hangs on it,
  or crashes.
- A server that echoes a 3 KB path, or that decodes a query value twice.
- A server whose SSE writer splits a frame when a label holds a newline.
- A server whose compression middleware buffers the stream.
- A server that stores two writes from the same precondition token.
- A server whose hub loses wake-ups when many streams are open.
- A server that sends edit frames to a client without `edit@1`, or `nav@1`
  members to a client without `nav@1`.
- A server that allows credentialed cross-origin requests from any origin.
- A client whose outline, validation or diff is quadratic, so a page of
  50 000 blocks freezes it.
- A client whose stream decoder corrupts a UTF-8 character split across
  two network chunks.

## 2. Scope

The "Client test scenarios" session builds `halyard scenarios`
(`spec/proposals/client-scenarios.md`): client behaviour over time, such as
reconnects, `gone`, reload, optimistic rollback, navigation and the
hostile-server pages. This design does not touch those. It covers:

1. **Server**: more checks in `halyard conform`, and fixture pages for
   them.
2. **Client**: more vectors for the pure functions, with edge cases and
   large inputs, and a check that work on large inputs grows about linearly.

## 3. Verdicts

A check now gives `ok`, `warn`, `FAIL` or `skip`. `FAIL` means a MUST is
broken, or a server fault: a 5xx for bad input, a hang or a crash. `warn`
means a SHOULD is broken, or a production concern the spec does not fix
(latency, cache headers, leaking internals, accepting trailing data).
Warnings do not change the exit code unless `-strict` is set.

The tables below are the plan as reviewed. Where they differ from the
code, section 9 says what changed and the README describes what is built.

## 4. Server checks

### 4.1 Without the fixture

These run against any server. They never store data: every submit names
an unknown action or does not parse.

| Check | Expected | Verdict |
|---|---|---|
| `path` of 2049 bytes on page, stream and in a submit body | 400, `invalid`, no echo (spec 11) | FAIL |
| `path` of 2048 bytes | not 400, not 5xx | FAIL |
| Submit without Content-Type, or as `text/plain`, form or multipart | 415, `invalid` (spec 11) | FAIL |
| Submit as `application/json; charset=utf-8` and `Application/JSON` | 200 | FAIL |
| Submit body that is not JSON, empty, `null`, an array, truncated, invalid UTF-8, nested 100 000 deep, members of the wrong type, missing `path` or `action` | 4xx within the timeout, never 5xx | FAIL |
| Submit body of 4 MiB | 4xx (400 or 413) within the timeout | FAIL |
| Submit with an unknown member | 200 with an outcome (spec 14) | FAIL |
| Query values with `%00`, `%FF`, CR LF, `..`, an empty or missing `path`, a position of 32 KiB | 4xx or a valid answer, never 5xx | FAIL |
| After the hostile requests | the shell still answers | FAIL |
| Stream with an unknown position | first frame is a page frame (spec 11) | FAIL |
| Stream with `Accept-Encoding: gzip` | first frame and a heartbeat within the timeout | FAIL |
| Page with no caps and with every catalog type | the same block ids (spec 15) | FAIL |
| Catalog and manifests fetched twice, and without the token | equal (spec 18.1) | FAIL |
| Preflight and GET from `Origin: https://evil.example` | no `Access-Control-Allow-Credentials: true` together with that origin or `*` (spec 15) | FAIL |
| Answers to shell, page, submit and stream | `Cache-Control` with `no-store` or `private` | warn |
| 5xx answers | no stack trace or exception text | warn |
| 32 parallel page requests, 16 parallel streams | all valid; p95 under `-budget` (default 1 s) | FAIL on errors, warn on time |

`-load N` turns on the load checks: 32×N parallel page requests, 16×N
parallel streams, and 64×N streams opened and dropped at once, after which
the shell and a stream must still answer. They are off by default,
so a run against a shared server stays light.

### 4.2 With the fixture

New fixture pages, served by both fixture providers:

| Path | Behaviour |
|---|---|
| `/conform/echo/...` | Any path under it gives a page whose `path` is the path asked for, byte for byte. Its stream answers 204. |
| `/conform/counter` | One block `n` with field `count`, token `v.count` and position both equal to the count. Block action `bump` (`touches: ["count"]`) adds one when the precondition matches, else refuses `stale` with path `/fields/count`. A stored bump wakes the page's streams. |
| `/conform/nav` | Page action `finish`: stored, with `to: /conform/live`, `intent: task`, `dismiss: true`. |
| `/conform/big` | 10 000 entries in 100 sections, fixed. |
| `/conform/weird` | Fixed entries whose labels hold CR, LF, `data:`, `:`, U+2028, U+2029, NUL, emoji, right-to-left text, combining marks, a zero-width joiner and `</script>`. The labels are listed in the README. |
| `/conform/grow` | Every build adds one block, so every change is structural. |
| `/conform/broken` | The build fails with an internal error. |

| Check | Expected | Verdict |
|---|---|---|
| Echo paths with `?&=#%`, `%2F`, a space, non-ASCII, and 2048 bytes | `path` equals what was sent: decoded once (spec 11) | FAIL |
| Bump with a stale token | refused `stale`, path `/fields/count`, subject `n` | FAIL |
| Bump with the current token and an old position | stored (spec 7.1 rule 4) | FAIL |
| A stored outcome's frame, if any | applies to the page (patch or page) | FAIL |
| A stream on the counter, then a bump | a frame within the timeout whose `base` is the stream's last position; applying it gives the new count | FAIL |
| 16 streams on the counter, then a bump | every stream gets the frame | FAIL |
| 20 parallel bumps with the same token | at most one stored, the rest refused `stale`, no 5xx | FAIL if more than one stored (rule 3) |
| `finish` without `nav@1` | no `intent`, `dismiss` or `until` (spec 10.1) | FAIL |
| `finish` with `nav@1` | keeps them | FAIL |
| Big page | valid, within `-budget`; the stream's first frame equals the page | FAIL, warn on time |
| Weird page | valid UTF-8; labels equal the list; the stream's first frame equals the page | FAIL |
| Grow stream without `edit@1` | no edit frame (spec 9.1) | FAIL |
| Grow stream with `edit@1` | the second frame applies to the first with `ApplyFrame` | FAIL |
| Broken page | 5xx with a Problem; no internals | FAIL, warn on internals |
| Broken stream | not a stream that hangs: a non-200 answer, or a reload frame and close | FAIL |

`TestConformFails` gets one broken server per new rule where a wrapper can
break it, so each check is shown to fail.

## 5. Client vectors

### 5.1 Edge cases

New cases in the existing files, written by hand in `tools/genvectors.py`:

- `outline`: labels with emoji, right-to-left text, combining marks and
  zero-width characters; an empty label; deep nesting.
- `sse`: one byte per chunk; a field line without a colon; `event: Frame`
  and `event: frame ` (not `frame`); `data:` with two spaces; a comment that
  looks like a field; an event with only empty data.
- `sse_bytes` (new op): chunks as base64, so a test can split a UTF-8
  character across chunks. The decoder must not decode text per chunk.
- `apply_frame`: unknown frame members; an empty patch; edit ops at the
  root; remove then insert the same id in one edit; an edit with exactly
  the op limit.
- `validate` and `tree`: blocks outside all markup; `at` on the first and
  last block; nested empty markup.

### 5.2 Scale

`spec/vectors/scale.json` holds cases with op `scale`. Each names a
generator and its size instead of a literal page, so the file stays small.
The generators are simple enough that each runner writes them in a few
lines:

| `gen` | Page |
|---|---|
| `flat` | `n` entries `b0`... labelled `Item 0`..., in one section `s`. |
| `sections` | `s` sections `s0`..., each with `k` entries. |
| `deep` | `d` nested sections, each the parent of the next, over one entry. |
| `links` | `n` entries and `n - 1` links `b(i) -> b(i+1)`. |
| `stream` | `m` frames of a page with `k` entries, cut into chunks of `c` bytes. |

Each case lists its tasks and expected results; `spec/vectors/README.md`
("Scale") defines them exactly. A runner times the tasks on the input and
on an eighth of it. Linear work gives a ratio of about 8 and quadratic work
about 64, so a ratio limit of 32 catches quadratic work on any machine.

## 6. Threat model

Assets: the server under test and its data; the developer's machine and
CI runner; the integrity of results.

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | Someone runs `halyard conform` against production. Hostile requests or load hurt it. | Without `-fixture`, nothing is stored: submits use an unknown action or do not parse. Bodies are at most 4 MiB plus a small JSON wrapper. Without `-fixture` and `-load`, no check sends parallel requests. `-load N` sends up to 64×N at once (the dropped-stream check). The fixture checks send up to 20 at once, only to fixture pages. | A server that crashes on hostile input crashes. That is the finding. |
| T2 | A fixture page reaches a real server. | The fixture providers live in test code (`conform_test.go`, `test/support`). They hold no user data. | None. |
| T3 | A hostile server makes the conform tool hang, use memory or write to the terminal. | Every request has a timeout. Bodies are read up to 16 MiB; stream lines and events up to 32 MiB, also after gzip. Streams are closed after each check. Redirects are not followed. Messages escape control characters, line separators, bidi controls and invalid UTF-8 before they are printed (`TestTerminalSafe`, `TestConformEscapesServerText`). | None known. |
| T4 | The CORS check sends a cross-origin request with credentials. | It sends only the `Origin` header and the token the user passed. | None. |
| T5 | Timing makes CI flaky. | Scale vectors compare two sizes in one process, best of three; times under 200 ms are not judged. Latency budgets only warn. | A noisy runner can still fail a ratio now and then. |
| T6 | A wrong check makes a broken server pass. | `TestConformFails` breaks a server for most new rules and expects `FAIL`; `TestConformWarns`, `TestConformLostWakeUp` and `TestConformEscapesServerText` cover more. | Rules with no broken-server case, among them trailing data, the 4 MiB submit, wrong methods, garbage queries, stable documents, the load checks and the big, weird and broken pages. |

## 7. Changes

- `go/cmd/halyard/conform.go`: the checks, `-strict`, `-load`, `-budget`.
- `go/cmd/halyard/conform_test.go` and
  `elixir/test/support/conform_fixture.ex`: the new pages.
- `tools/genvectors.py`, `spec/vectors/*.json`, `spec/vectors/README.md`:
  new cases, `sse_bytes`, `scale`.
- Vector runners in Go, TypeScript, Elixir and Swift: `sse_bytes` and `scale`.
- The libraries' edit diff and tree build, made linear where the scale
  vectors found quadratic work: `go/edit.go`, `go/tree.go`, `ts/src/edit.ts`,
  `ts/src/tree.ts`, `elixir/lib/halyard/edits.ex`, `elixir/lib/halyard/tree.ex`,
  `swift/Sources/Halyard/Edit.swift`.
- README: the new pages and flags.

## 8. Spec gaps

The checks found these places where `spec/core.md` is silent. Each check
warns for now. Each gap deserves its own proposal.

1. A malformed submit body: 400, or 200 refused with `invalid`.
2. Data after the JSON value of a submit, and duplicate member names.
3. Duplicate query parameters, such as `path=a&path=b`.
4. Whether `+` in a binding query value is a space (`parse_query` says yes
   for paths a client opens).
5. Unknown members in a submit: spec 14 only binds clients.
6. A limit on markup depth and on JSON nesting. Swift refuses markup nested
   deeper than 64 levels; the other libraries have no limit. The scale
   vectors nest 60 levels.
7. A frame with both `page` and `patch`, or with neither.
8. A Problem body on a 5xx answer.

## 9. Design review

One review. Changes made:

- FAIL now also covers server faults; checks with no rule behind them warn:
  a 4 MiB body read, `Application/JSON`, unknown submit members, a 5xx
  without a Problem, `*` with credentials, no edit frame for `edit@1`, a
  missing heartbeat (also in the existing race check), and parallel bumps
  stored twice (atomic writes are a SHOULD).
- A malformed submit may get 4xx or a refused outcome. An odd `stack` must
  be answered as usual (spec 10.1). A stream may start with `reload`.
  Echo paths send a space as `%20`.
- Stronger checks: a 2049-byte path of two-byte characters; a 2048-byte
  path whose encoding is longer; `+json` and prefix media types; deep
  nesting inside `values`; caps checks with `edit@1` and `nav@1`; nav
  fallback on page actions and page frames, with `until` and a dismiss
  that is left out; grow inserts into a section of 5000 blocks.
- New checks: trailing data, chunked submits, wrong methods, odd stacks,
  submit resolution (no subject, unknown subject, a class without the
  action, another page), a precondition on a field without a token, a
  missing precondition, page requests that must not change data.
- Counters and grow pages are per run (`/conform/counter/<run>`), so runs
  against one server do not interfere. The fan-out check waits for every
  stream's first frame before it bumps.
- Load checks are off unless `-load` is set.
- The runner does not follow redirects, bounds stream lines and events to
  32 MiB, and warns when a token goes over plain http to another host.
- Weird labels live in one file, `spec/conform/weird.json`.
- Scale timing compares the input with an eighth of it, so it does not
  depend on the machine; `HALYARD_BUDGET_SCALE` is gone. An edit with many
  ops has no ratio, because spec 9.1 allows O(ops × page).
- Not done: shadowing every stream with a client, randomised markers, and
  a `-hostile` switch. A server can still recognise the runner by its
  paths and markers.
