# Proposal: outcome notice

Status: implemented in core 2.1-draft. Source: `spec/notes/a2ui-ideas.md`,
candidate 4.

## 1. Problem

After a stored submit, the client applies the frame and the screen
changes. A sighted user sees what happened. A screen reader user hears
nothing, unless the client writes a sentence. The client knows only the
action label, such as "Move". The server knows the result: "Moved TKT-1
to Done", "Created TKT-9", "Closed 3 tickets".

Terminal clients and logs have the same gap. Queued submits outlive their
page (core 7.3), so the result of a submit on a closed page has no screen
to show it at all.

A2UI events carry a `userMessage` for the chat transcript. Halyard needs
the reverse: a line from the server about the result.

## 2. Decision

A `stored` outcome MAY carry `notice`: one line of plain text that says
what the write did. It is text like labels and `detail`, in the same
language. The core has no language or direction rule for any text yet;
`notice` follows whatever rule it gets.

```json
{"outcome": "stored", "frame": {}, "focus": "TKT-9", "notice": "Created TKT-9."}
```

Server rules:

- A notice is at most 256 characters (Unicode code points) and holds no
  control characters.
- A notice does not replace content. A server MUST NOT put in `notice`
  what the page the outcome leads to does not show.
- A notice does not replace `warnings`. A problem the write was stored
  with goes in `warnings`, not in `notice`.

Client rules:

- Only a parsed `stored` outcome has a notice. A refused outcome, an
  unknown result and any other answer (7.3 rules 5, 12 and 17) have none.
  A client ignores `notice` on a refused outcome.
- A client SHOULD announce `notice` to assistive technology, for example
  through a polite live region, once the screen the outcome leads to is
  shown: after the frame or fetch (7.3 rules 13 and 14), or after the
  navigation of 10.1 opens or reveals its screen. It does not wait for a
  frame that navigation drops.
- When `focus` also applies, a client announces the notice after the
  focus move, so that the two are not read over each other.
- A client MAY also show the notice, such as in a short toast, and MAY
  write it to a local log. It does not send notices to remote logs or
  telemetry, because they name the user's records.
- Like `warnings`, the notice is announced even when the submit's screen
  is no longer current (10.1).
- When a client reports the answer of a submit whose page is closed (7.3),
  it SHOULD use the notice in that report, with the warnings.
- A client announces the notice before the warnings.
- A client announces each notice at most once. It MAY drop or merge a
  notice that has not been announced yet when a newer outcome's notice
  arrives.
- Before it shows, announces or logs a notice, a client replaces control
  characters and bidi controls (U+200E, U+200F, U+202A to U+202E, U+2066
  to U+2069) with spaces, and cuts the text to 256 characters. It never
  renders the notice as markup and does not turn ids or URLs in it into
  links.

## 3. Spec changes

### 3.1 Core 7.2

Add a row to the outcome table:

| `notice` | Plain text: what the write did, for announcement and logs. Stored outcomes only. |

Add to the paragraph after the table: "A client also ignores `notice` on
a refused outcome." Add the server rules of section 2 after the paragraph
on frames.

### 3.2 Core 7.3

Add rule 19 after rule 18, with the client rules of section 2. Add to the
paragraph on closed pages that the report uses the notice.

### 3.3 Core 10.1

Reword "for example as a notice" to "for example in a status line", and
add the notice to the bullet on `refused` and `warnings`.

### 3.4 Core 14

Add `notice` to the list of 2.1 additions. A 2.0 client ignores it.

### 3.5 Core 15

Add an item: a notice is text, never a link, and is cleaned of control
characters before a client shows, announces or logs it.

### 3.6 Schema and scenarios

- `spec/schema/halyard.schema.json`: `notice` is a string of at most 256
  characters on an outcome.
- Client scenarios (`spec/scenarios/`): a stored outcome with `notice`
  and `focus` announces it once (`outcome-notice`); a refused outcome with
  `notice` does not (`outcome-notice-refused`); control and bidi
  characters become spaces (`outcome-notice-clean`). The scenario server
  gains the `do` step and an `announced` checkpoint member. A scenario
  for `to` waits until the harness keeps a stack.

### 3.7 Libraries

Server handlers return an optional notice with a stored outcome. The Go
and Elixir servers drop it from a refused outcome and clean it. The Go
session and the TypeScript `PageSession` take an `OnNotice` / `onNotice`
hook, so each platform picks its live region or toast. Go, TypeScript and
Elixir clean a notice with `CleanNotice`, `cleanNotice` and
`Halyard.Notice.clean`. Elixir has no client session.

## 4. Threat model

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | A server writes a notice that phishes, such as "Session expired, call this number". | Same trust as other page text. Plain text, never a link, ids and URLs are not linkified (core 15). | As for labels and warnings. |
| T2 | A server sends a notice with every frame to flood a screen reader. | Notices exist only on stored outcomes, so only on the user's own submits. One per outcome, at most 256 characters; a client may drop stale ones. | A bulk action that the user submits many times. |
| T3 | A notice claims success that the page does not show. | Notices only exist on stored outcomes; the page is the record. Server rule: the notice holds nothing the page does not show. | Author error. |
| T4 | A notice on a closed page names data from that page after the user lost access. | No new exposure: the server built the notice at submit time with the frame's authority. | The user hears a line about data they saw a moment ago. |
| T5 | A notice carries terminal escapes, newlines or bidi overrides to forge log lines or spoof text. | Clients replace control and bidi characters and cut the length before any use. Servers do not send them. | None beyond T1. |
| T6 | Notices leak record names to remote logging. | Clients log notices locally only. | A client that ignores the rule. |
| T7 | A server sends `notice` on a refused outcome to add text beside the problems. | Clients ignore it; libraries drop it. | None. |

## 5. Decided questions

1. **Stored only.** Refusals already have problems tied to fields and
   subjects. A second channel would duplicate them.
2. **On outcomes, not on frames.** A frame from the stream reflects
   other people's changes. Announcing them is the job of live hints,
   which are not part of this proposal.
3. **Name `notice`.** `message` is too generic, and `said` reads oddly.
   Core 10.1 no longer uses "notice" for a presentation.
4. **256 characters.** Long enough for one sentence in any language,
   short enough to read aloud. Clients cut longer text instead of
   dropping it.

## 6. Design review

An independent review found these problems in the first draft. All are
fixed above.

- The announcement hung on rule 18, which does not run when navigation
  drops the frame or `focus`. The main case, `to` a created item, had no
  timing.
- A late outcome on a page that is open but not current had no rule.
  The notice now follows `warnings` in 10.1.
- The closed-page rule had no keyword and read as if reporting were
  optional.
- Core 10.1 used "notice" for a presentation.
- The relation to `warnings` was undefined.
- There was no length limit and no rule on control or bidi characters,
  which open log and terminal injection.
- Language and direction were not stated.
- A notice and a focus move could be read over each other.
- "One notice per outcome" did not say what to do with bursts.
- Unknown results and other answers were not said to have no notice.
- The threat model lacked log injection, remote logging and refused
  notices.
- Core 14 did not list the addition.
- Smaller points: linkified ids, the schema path, more scenarios, and a
  server rule placed among client rules.
