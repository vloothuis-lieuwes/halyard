# Proposal: outcome notice

Status: proposed for core 2.1-draft. Design review pending. Source:
`spec/notes/a2ui-ideas.md`, candidate 4.

## 1. Problem

After a stored submit, the client applies the frame and the screen
changes. A sighted user sees what happened. A screen reader user hears
nothing, unless the client writes a sentence. The client knows only the
action label, such as "Move". The server knows the result: "Moved TKT-1
to Done", "Created TKT-9", "3 tickets closed, 1 skipped".

Terminal clients and logs have the same gap. Queued submits outlive their
page (core 7.3), so the result of a submit on a closed page has no screen
to show it at all.

A2UI events carry a `userMessage` for the chat transcript. Halyard needs
the reverse: a line from the server about the result.

## 2. Decision

A `stored` outcome MAY carry `notice`: one line of plain text that says
what the write did, in the user's language.

```json
{"outcome": "stored", "frame": {}, "focus": "TKT-9", "notice": "Created TKT-9."}
```

Client rules:

- A client SHOULD announce `notice` to assistive technology, for example
  through a polite live region, after it applies the frame or the fetch.
- A client MAY also show it visibly, such as a short toast, and MAY write
  it to a log.
- For a submit whose page is closed, a client that reports the answer
  (core 7.3) uses `notice` in that report.
- A refused outcome has no notice. A client ignores `notice` on it.
  Problems already explain a refusal (core 8).
- A client shows one notice per outcome, and MAY drop a notice when
  newer notices replace it before it is read.
- `notice` is not a substitute for content. What the user must know
  after the write MUST be on the page the frame or `to` leads to.

## 3. Spec changes

### 3.1 Core 7.2, outcome table

Add a row:

| `notice` | Plain text: what the write did, for announcement and logs. Stored outcomes only. |

Add to the paragraph after the table: "The client also ignores `notice`
on a refused outcome."

### 3.2 Core 7.3

Add after rule 18:

> 19. After rule 18, a client SHOULD announce a stored outcome's
>     `notice` to assistive technology, and MAY show it. For a closed
>     page, it uses `notice` when it reports the answer.

### 3.3 Core 15

Extend the item on text: "`detail`, labels, `notice` and props are text."

### 3.4 Schema and vectors

- `halyard.schema.json`: `notice` is a string on an outcome.
- Client scenarios (`spec/scenarios/`): a stored outcome with `notice`
  announces it; a refused one does not.

### 3.5 Libraries

Server handlers return an optional notice with a stored result. Clients
expose it through an announcement hook, so each platform picks its live
region or toast.

## 4. Threat model

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | A server writes a notice that phishes, such as "Session expired, call this number". | Same trust as other page text. Plain text, never a link (core 15). | As for labels and warnings. |
| T2 | A server sends a notice with every frame to flood a screen reader. | Notices exist only on outcomes, so only on the user's own submits. One per outcome; a client may drop stale ones. | A bulk action that the user submits many times. |
| T3 | A notice claims success that the page does not show. | Notices only exist on stored outcomes; the page is the record. Rule: what the user must know is on the page. | Author error. |
| T4 | A notice on a closed page names data from that page after the user lost access. | The server built the notice for this user at submit time, with the same authority as the frame. | The user hears a line about data they saw a moment ago. Acceptable. |

## 5. Decided questions

1. **Stored only.** Refusals already have problems tied to fields and
   subjects. A second channel would duplicate them.
2. **On outcomes, not on frames.** A frame from the stream reflects
   other people's changes. Announcing them is the job of live hints,
   which are not part of this proposal.
3. **Name `notice`.** `message` is too generic, and `said` reads oddly.
4. **No cap.** A client that does not know `notice` ignores it (core 14).
