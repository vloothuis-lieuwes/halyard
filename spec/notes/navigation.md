# Navigation: intent, dismiss and the stack

Status: accepted after one design review (see the end). Target: core 2.x,
additive.

## Problem

An action can open a path with `to`, and an outcome can name a path to open
next. Nothing says what kind of step that is. A client cannot tell whether
to push a screen, show a sheet, or swap the current screen. After a stored
submit the server cannot say "this screen is done, go back", and it cannot
say how far back.

The classification must be client agnostic. A phone, a desktop browser and
a terminal show the same step in different ways.

## Goals

- The server says what a step means. The client chooses how it looks.
- The server can close the current screen, or go back to a named screen.
- The server can see which screens are open, so it can choose where to go.
- 2.0 clients and servers keep working as today.

Non-goals:

- Presentation words such as sheet, modal or fullscreen. A later version may
  negotiate them as caps (section 18), with `intent` as the fallback.
- Steps inside one screen, such as a wizard. A wizard is one page drawn by a
  paged lens. Its steps are markup.
- Tabs, split views and windows. Each window has its own stack.

## Design

### Negotiation

The core reserves the name `nav@1`, as it reserves `edit@1`. A client that
follows this note lists `nav@1` in its caps. A server sends `intent`,
`dismiss` and `until` only when the caps of the request hold `nav@1`.
Without it, the server falls back:

- An outcome with `dismiss`, `until` and no `to` gets `to` = `until`.
- An action with `dismiss`, no `to` and no `submit` gets `to` = `until`.
  Without `until`, the action is left out: an old client would show a
  button that does nothing.
- `intent`, `dismiss` and `until` are then removed.

A 2.0 client does not send `nav@1`, so it sees `to` as today. A 2.0 server
ignores the name (18.2) and sends no navigation fields.

### The stack

A client keeps a **stack** of screens for each window and server: one entry
per screen, oldest first. The last entry is the current screen. An entry
has:

| Member | Meaning |
|---|---|
| `path` | The path of the screen, as the client fetched it: `to` after placeholders (6.6), a shell path, or the deep link. |
| `intent` | `drill` or `task`: how the screen was opened. Absent means `drill`. |

A screen opened from the shell, or as a deep link, is the bottom entry. A
client with no history, such as the outline client, has a stack of one
entry.

Two entries with the same path are still two entries. The client tells
entries apart by identity, not by path.

### Paths

`to` and `until` are paths on the same server. A client follows one only
when it starts with `/`, does not start with `//` or `/\`, and holds no
ASCII control character. Browsers drop tabs and line breaks from a URL, so
a tab between two slashes would make `//`. Otherwise
the client ignores the whole navigation of that action or outcome and
reports it to developers. This keeps a path from becoming a URL of another
origin in a browser.

Paths compare as strings, exactly. The server picks `until` from the stack
it receives with a submit, so it can send a path exactly as the client has
it.

### Intent

`intent` says how to open `to`.

| Value | Meaning | Stack |
|---|---|---|
| `drill` | Go deeper. Back returns. The default. | Push `{to}`. When `to` equals the path of the last entry, push nothing and fetch that page again. |
| `task` | Do something, then finish or cancel. | Push `{to, task}`. |
| `replace` | Show this instead of the current screen. | Set the path of the last entry to `to`. It keeps its intent. |

The client maps intents to its own presentation. A phone may push a drill
and show a task as a sheet. A desktop may show a task as a dialog. A
terminal may treat every intent alike.

A client treats an unknown or absent intent as `drill`.

### Dismiss

`dismiss: true` undoes how the current screen was opened. The client knows
whether that was a push or a sheet; the server does not need to.

| Fields | Stack |
|---|---|
| `dismiss` | Remove the last entry. |
| `dismiss`, `until` | Search the entries below the last one, nearest first, for path `until`. If one is found, remove every entry above it. Otherwise set the last entry to `{until}` (intent `drill`). |

Both always leave the current screen. When the stack would become empty, it
becomes one entry: the shell's `home`.

### Order

An action or outcome may carry `dismiss`, `until`, `to` and `intent`
together. The client applies them in this order:

1. Dismiss, if `dismiss` is true.
2. Then open `to`, if present, with `intent`.

So `dismiss` with `to` closes a task and then opens the created item from
the screen underneath. `until` without `dismiss` has no effect.

### Fields

Action (6.1), new members:

| Field | Meaning |
|---|---|
| `intent` | How to open `to`. Default `drill`. |
| `dismiss` | `true`: the action dismisses the current screen. |
| `until` | With `dismiss`: the path to go back to. Takes placeholders as `to` does (6.6). |

An action with `submit: true` ignores its own `intent`, `dismiss` and
`until`: its outcome decides. An action without `submit` and with `to` or
`dismiss` is navigation only, such as a Done button.

Outcome (7.2), new members:

| Field | Meaning |
|---|---|
| `intent` | How to open `to`. Default `drill`. |
| `dismiss` | `true`: dismiss the screen the submit came from. |
| `until` | With `dismiss`: the path to go back to. |

A refused outcome has no navigation. The client ignores `to`, `intent`,
`dismiss` and `until` on it.

Submit (7), new member:

| Field | Meaning |
|---|---|
| `stack` | The client's stack, oldest first, as a list of `{"path", "intent"}`. The last entry is the screen the submit came from. |

- A client sends at most the newest 32 entries.
- A client that keeps no stack leaves `stack` out.
- A server uses at most the last 32 entries. It ignores the whole stack
  when the last entry's path is not the submit's `path`. It reads an
  unknown intent as `drill`.

### Client rules

1. **Late outcomes.** The client applies an outcome's navigation and
   `focus` only when the entry the submit came from is still the current
   entry. Otherwise the user has moved on, and the outcome does not move
   them. The submit-order note (rule 3.4.8) owns this rule. This note adds
   only that "the page is still open" means the submit's stack entry is
   the current entry, and that the rule covers `dismiss` and `until` too.
   When both notes land, core 7.3 states the rule once and 10.1 refers to
   it.
2. **Problems are never lost.** The client shows `refused` problems and
   `warnings` even when the submit's screen is no longer current, for
   example as a notice.
3. **Leaving the screen.** When navigation dismisses or replaces the
   submit's screen, the client drops the outcome's `frame` and `focus`. The
   new current screen fetches its page again and shows the outcome's
   `warnings`. When navigation only pushes, the frame still applies to the
   submit's screen, which is now underneath, and `focus` is dropped.
4. **Unwinding.** When a revealed screen's page answers 404 or 410, or
   its stream sends `gone` with code `not_found`, the client dismisses it as
   well. This also holds when the user goes back. A 403 or another problem
   is shown in place. When `home` is gone, the client shows the problem.
5. **A way out.** A client MUST always offer a way to leave a screen: back,
   cancel or close. A server cannot trap the user in a task.
6. **Web clients.** A dismiss replaces browser history entries rather than
   adding one, so forward does not re-enter a dismissed task. After a
   reload the stack is what the client can restore, at least the current
   screen.

### Server rules

- The stack is a hint from the client. A server MAY use it to choose
  navigation. It MUST NOT use it for authority or validation, and MUST NOT
  assume the user saw or may see the pages it names.
- A server MUST NOT store the stack beyond the request, and SHOULD NOT log
  it. Its paths may hold search terms and ids.
- A page does not depend on the stack. The stack is sent only on a submit,
  so caches and streams are unchanged.

## Examples

Create from a list, in a task:

```text
stack:   [{"path": "/project/7"}, {"path": "/ticket/new", "intent": "task"}]
outcome: {"outcome": "stored", "dismiss": true, "to": "/ticket/42"}
result:  [{"path": "/project/7"}, {"path": "/ticket/42"}]
```

Delete a folder, back to the project:

```text
stack:   [{"path": "/home"}, {"path": "/project/7"}, {"path": "/folder/3"}, {"path": "/folder/9"}]
outcome: {"outcome": "stored", "dismiss": true, "until": "/project/7"}
result:  [{"path": "/home"}, {"path": "/project/7"}]
```

The same, opened as a deep link:

```text
stack:   [{"path": "/folder/9"}]
outcome: {"outcome": "stored", "dismiss": true, "until": "/project/7"}
result:  [{"path": "/project/7"}]
```

A filter that swaps the screen:

```json
{"id": "open", "label": "Open only", "scope": {"level": "page"}, "to": "/tickets?state=open", "intent": "replace"}
```

## Threat model

Assets: the user's sense of where they are and what they act on; the
privacy of what the user opened; the server's capacity.

Actors: the user, a malicious or buggy server, a malicious client, an
attacker who can read server logs, and a server author who misuses
navigation.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A malicious client sends a forged stack. | The server makes a wrong navigation choice for that client. | The stack is a hint for navigation only. MUST NOT be used for authority or validation. | None beyond that client's own navigation. |
| T2 | The stack reveals which pages the user opened. | The server learns the user's navigation. | Only paths of the same server go in it; the server served them already. Sent only on a submit. | The server sees the order of the screens. |
| T3 | A client sends one server's paths to another server. | Leak across servers. | One stack per server and window. | A client bug. |
| T4 | A server traps the user in a task screen. | The user cannot leave. | A client MUST always offer back, cancel or close. | None for conforming clients. |
| T5 | A late outcome dismisses or opens a screen after the user moved on. | The user acts on a screen they did not expect. | Navigation applies only while the submit's entry is current, compared by identity. | None known. |
| T6 | A late refused outcome is hidden because its screen was dismissed. | The user believes a change was stored. | Problems and warnings are always shown. | The client must show them outside the screen. |
| T7 | `to` or `until` is a URL of another origin, such as `//evil.example`. | Phishing through a trusted client. | A path must start with exactly one `/` and hold no control character, else the navigation is ignored. Pages load through `page?path=` (11). | A web client that maps paths into browser URLs must still resolve them against its base and check the origin; the spec says so (15). |
| T8 | A huge stack. | Memory or CPU on the server. | The server keeps at most 32 entries. It still parses the whole stack, so the submit body limit (1 MiB by default) is the bound. | None new. |
| T9 | Unwinding gone screens fetches many pages. | Load on the server. | One fetch per gone screen, bounded by the client's stack. | A few extra fetches after a large delete. |
| T10 | A transient 403, such as an expired token, unwinds the stack. | The user loses their place. | Only 404, 410 and `not_found` unwind. | None known. |
| T11 | The stack is logged with the submit body. | Search terms and ids end up in logs. | MUST NOT store, SHOULD NOT log. | Server author error. |
| T12 | A page differs by stack, and a cache serves it in another context. | Wrong content. | Pages do not depend on the stack. | None. |
| T13 | An old client gets `dismiss` and stays on a deleted screen, or shows a dead button. | Confusion. | `nav@1` cap and the server fallback. | An outcome with `dismiss` and neither `until` nor `to` has no fallback: an old client stays on the screen, and a deleted item shows as not found. The server cannot use the stack to find the screen below, because an old client sends none. A server author SHOULD give `until` or `to` when the screen may be gone. |

## With action kinds

The user chose typed actions (`spec/notes/action-kinds.md`, branch
`jv/zen-lehmann-10ed83`). `Action.kind` replaces `submit: bool`. When that
note lands, this design changes as follows. The outcome side does not
change.

- `intent` belongs to actions of kind `open` and to the outcome only.
- `dismiss` becomes a core kind, gated by `nav@1`, as action-kinds
  requires for a new core word. It takes `until`, and an optional `to`
  with `intent`, applied as "dismiss, then open". Other kinds have no
  `dismiss` or `until` members.
- The sentence "An action with `submit: true` ignores its own `intent`,
  `dismiss` and `until`" goes away: a client ignores members that do not
  belong to an action's kind.
- Fallback without `nav@1`: a `dismiss` action with `until` or `to`
  becomes `{"kind": "open", "to": ...}`, taking `to` first, else `until`.
  Without either, it is left out. The outcome fallback stays as it is.
- Code: the `Action` types lose `dismiss` and `until` as general members;
  the resolver fills `until` for `dismiss` actions only; `nav_fallback_action`
  turns a `dismiss` action into an `open` action. `navigate`, `screens`
  and the stack do not change.

The code on this branch implements the design before action kinds, with
`submit: bool`. It is adapted when the action-kinds code lands.

## Changes

- Spec: 6.1, 6.6, 7, 7.2, 7.3, a new section 10.1 on navigation, 15, 18.2.
- Schema: action, outcome, submit.
- Vectors: ops `navigate`, `screens` and `nav_fallback`.
- Go, TypeScript and Elixir: types, `navigate`, `screens`, `nav_fallback`,
  and `until` placeholders in the resolver.

## Design review

One review. Changes made:

- Added the `nav@1` cap and the server fallback, so old clients never get
  `dismiss` (T13).
- Refused problems and warnings are shown even after the screen is left
  (T6).
- "Still current" compares entries by identity, not by path.
- Only 404, 410 and `not_found` unwind; 403 stays in place (T10).
- `until` searches below the current entry, nearest first, and always
  leaves the current screen. When not found, it replaces the current entry
  instead of clearing the stack.
- A bad `stack` no longer gives 400: the server ignores what it cannot use.
- `frame` and `focus` are dropped when navigation leaves the screen.
- Paths must start with exactly one `/` (T7). A later PR check added: no
  control characters, since browsers drop tabs and line breaks.
- The stack is not stored and should not be logged (T11).
- A drill to the current path does not push a duplicate.

Not taken: dropping the stack from the first version. The server's choice
of where to go is the reason for this design.
