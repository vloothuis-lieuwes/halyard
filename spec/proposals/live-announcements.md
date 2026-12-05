# Proposal: live announcements and WCAG 2.2 AA

Status: proposed for discussion. No change to `spec/core.md` or
`spec/manifest.md` yet. Source: `spec/notes/a2ui-ideas.md`, candidate 5.
Related: `spec/proposals/outcome-notice.md`.

## 1. Problem

A stream frame (core 9, 9.1) can change a lane count or a status field
while the user reads the page. A `page` frame can add a warning. A sighted user sees
the change. A screen reader user hears nothing. The client cannot tell
which changes matter: a new `count` on a lane matters, a new tooltip text
does not.

This is one case of a wider question. Halyard renders through many
clients: web, native, terminal. The spec says little about accessibility
beyond `label` as the accessible name (core 3) and the gesture twin (core
6.4). A user should get WCAG 2.2 level AA from any conforming client, not
only from a careful one.

Terms used here:

- **Announce**: send a short text to assistive technology without moving
  focus, for example through a polite ARIA live region or the platform's
  accessibility notification.
- **Status message**: a change in content that tells the user something
  without taking focus (WCAG SC 4.1.3).

## 2. WCAG 2.2 AA across clients

### 2.1 What the protocol can and cannot ensure

Halyard does not draw pixels. Contrast (1.4.3, 1.4.11), reflow (1.4.10),
text spacing (1.4.12) and visible focus (2.4.7) and focus not obscured (2.4.11) belong to each
renderer. The protocol can do three things:

1. Carry the data a client needs to conform: names, roles, errors, change
   signals.
2. State client rules where the protocol creates the situation, such as
   frames that change content under the user, or outcomes that move focus.
3. Give tools to check both: vectors, scenarios, a checklist.

### 2.2 Audit of the core

| Area | WCAG SC | Core today | Gap | Where it belongs |
|---|---|---|---|---|
| Accessible names | 1.1.1, 2.4.6, 4.1.2 | `label` on blocks, markup, links, actions, inputs. Default: the id. | An id such as `TKT-1` is a poor name. Nothing says a server SHOULD send `label`. Decorations and icons have no text alternative rule. | Spec: server SHOULD send a `label` that names the thing; client MUST expose `label` as the accessible name. Conformance: `halyard conform` warns on pages where many labels are absent. |
| Roles | 4.1.2 | Types say what a thing is. Lenses say how it is laid out. | No guidance that a lens maps to platform roles (list, grid, tree). | Library hooks and renderer guidance, not spec rules. Manifests MAY carry a `role` hint per lens later. |
| Focus after frames | 2.4.3 | Core 4.5: focus never moves to another id because of a pair. | No rule for what happens when the focused block is removed by an edit or a `page` frame. Focus falls to the document start in many browsers. | Spec: when a frame removes the focused item, the client moves focus to the nearest remaining item in reading order (next, else previous, else its parent markup, else the page container). It never moves to a paired item with another id (core 4.5). Scenario: `focus-removed.json`. |
| Focus after outcomes | 2.4.3 | Core 7.3 rule 18 selects `focus` if present. | "Selects" is not "moves focus". No rule when `focus` is absent and the form closes. | Spec: "select" means move keyboard focus. Without `focus`, focus returns to the control that opened the form, or the subject block. Scenario. |
| Status messages | 4.1.3 | Nothing. | Frames, `warnings`, refused problems and outcomes change content without focus and without announcement. | Spec: this proposal (section 3) plus `outcome-notice.md`. Problems: see error identification. |
| Motion | 2.3.3 (AAA), 2.2.2 | Core 4.5 guidance: honour reduced motion. Content never depends on motion. | Guidance only. 2.2.2 applies when motion lasts over 5 seconds, which pairing does not. | Keep as guidance. Add to the checklist: reduced motion is honoured. No spec rule needed for AA. |
| Gestures | 2.1.1, 2.5.1, 2.5.7 | Core 6.4: every gesture has a non-gesture twin. | Good for AA. 2.5.7 (dragging) is covered by the twin. | Scenario: a client offers the twin. Checklist item. |
| Timing | 2.2.1 (beyond AA for kept values) | Submit timeout (7.3 rule 6) is a client wait, not a user limit. Side pages and query forms have no time limit. | None found in the core. A server session that expires is out of scope, Losing typed form values on a `gone` frame is not a time limit, but it is a real harm. | Spec: on `gone` or reload, a client keeps unsent form values the user typed, where it can, and offers them again. Scenario. |
| Error identification | 3.3.1, 3.3.3, 1.3.1, 4.1.2 | Core 8: problems shown next to the field `path` names. | Shown, but not tied to the input for assistive technology, and not announced. | Spec: a client MUST associate a field problem with its input (such as `aria-describedby`) and SHOULD announce refused problems. Scenario. |
| Redundant entry | 3.3.7 (within one process) | Forms keep entered values on refusal (core 8). | Query forms that reopen empty are beyond AA. | Library hook: prefill from the last values. Checklist item. |
| Target size | 2.5.8 | Renderer. | None for the protocol. | Checklist item. |

### 2.3 Where each part goes

- **Spec client rules.** Only where the protocol creates the situation:
  focus after frames and outcomes, status messages, error association,
  kept form values. These are short MUST and SHOULD rules in core 7.3, 8,
  9 and a new core section, "Accessibility", that lists them in one place.
- **Scenarios** (`spec/scenarios/`). Each rule above becomes a scenario
  with an expected effect, such as `announce` or `focus` events. The
  scenario format needs two new expected events: `announced` (text) and
  `focused` (id). A client harness records them.
- **Vectors.** Pure parts: which changes announce (section 3.5), the
  announcement text, coalescing.
- **Conformance checklist** (`spec/design/conformance.md` or a new
  `spec/a11y-checklist.md`). A table of every WCAG 2.2 AA criterion with
  "protocol", "library" or "renderer", and how to test it. Renderer rows
  are manual checks.
- **Library hooks.** The TypeScript and Go libraries expose an
  `onAnnounce(text, politeness)` hook and a `focusTarget` result from
  frame application, so every renderer gets the logic and only wires it
  to the platform.
- **Reference client audits.** Run the checklist on each reference client
  with a screen reader (VoiceOver, NVDA) and a keyboard only, once per
  minor version. Publish the result next to the client.

## 3. Live announcements

### 3.1 What we want

When a stream frame changes something that matters, the client announces
it once, politely, with the item's label. When it changes something that
does not matter, the client says nothing. A busy page must not flood the
user.

### 3.2 Three designs

**A. Per-item server flag.** A block, markup entry or warning carries
`live: "polite"`. The client announces the item's label when a frame
changes it.

- For: the server decides per page and per user. Simple to explain.
- Against: any change to the item announces, including changes nobody
  cares about. Every server must remember to set it on every page. It
  says nothing about what to say. It is noise on the wire for the common
  case.

**B. Manifest declaration per prop.** A manifest member gets
`"announce": true`. A frame that changes an announced prop of an item
announces it. Nothing on the wire.

```json
"lane@1": {"props": {
  "count": {"type": "integer", "default": -1, "announce": true,
            "doc": "Items in the lane. -1: unknown."}
}}
```

- For: liveness follows from the type, so all servers of a vocabulary
  behave the same. The vocabulary author knows which props carry meaning.
  The client knows what changed and can say it: "Ready: count 4".
  Testable with vectors.
- Against: a server cannot mute an item that changes often on one page,
  such as a timer. Types that fall back to `entry@1` lose the
  declaration.

**C. Mix.** B is the default. A per-item `live` member can only turn it
down: `live: "off"` mutes the item. No per-item opt in, except for
warnings, which always announce when new.

### 3.3 Recommendation: C

Liveness comes from the manifest (B). The server may mute an item with
`live: "off"`. The page's `warnings` announce when a new warning appears.
Only polite announcements exist; there is no `assertive`.

Why not opt in per item: an opt in lets a server make any change speak,
which is the flooding and spoofing risk (section 4). The manifest is
reviewed once, not on every page.

### 3.4 Wire and manifest changes

Manifest (section 2.4, members):

| Member | Meaning |
|---|---|
| `announce` | `true`: a change to this prop is announced (core section N). Default `false`. Allowed on members of block types and markup kinds, and on struct members. |

On a struct member, `announce` applies wherever the struct is used. `announce` is valid only on members of type `integer`, `number`,
`boolean`, `enum` or a struct; a manifest lint warns on it elsewhere. Adding
or removing `announce` is a compatible change (manifest section 5): it
changes no decoding.

`halyard.field.value` is free text and is not announced. Instead, the
`halyard.field` struct gains an optional `announce` boolean, default
`false`. A server, or a fallback expression, sets it on fields whose value
changes matter. A field is compared by its `field` key; an added, removed
or reordered field announces nothing.

Display text: an enum shows its value, a boolean "yes" or "no", a number
its decimal form. A vocabulary that uses a sentinel, such as `-1` for
unknown, documents it in the member `doc`; the library formatter shows
the raw value unless a renderer maps it.

Core: blocks and markup gain an optional `live` member, with the single
value `"off"`. Any other value reads as absent. It is added to the core 3
and 4 member tables, the page schema, and the members a fallback keeps
(manifest 6.5).

### 3.5 Which changes announce

A client computes announcements after it applies a stream frame:

1. Only `patch` and `edit` frames from the stream announce. A `page`
   frame, a fetch after `reload`, a reconnect fetch and an outcome frame
   announce nothing from props. The client may have missed many changes,
   or the user caused them (outcome notice covers that).
2. For each block or markup entry in `patch.blocks`, `patch.markup`,
   `edit.blocks` or `edit.markup` whose old version was on the page:
   compare each announced prop, decoded (core 19), old against new. Equal
   as in core 9. An item with `live: "off"` in the new version is
   skipped. Only items of a displayed page announce: the open screen's
   page and a shown side page (core 10.2). A side page's stream announces;
   that is a main case for live counts. An item scrolled out of view still
   announces.
3. An `insert` op announces nothing. A `remove` op announces nothing.
   Structural changes are not status messages in themselves; a vocabulary
   that needs them marks a count on the parent markup.
4. `warnings` change only through a `page` frame or a fetch (core 9,
   9.1). A new warning announces its `detail`. A warning is new when no
   warning with the same `code` and `detail` was on the last confirmed
   page, including across a reconnect. The first page load announces
   nothing. Warnings count against the caps in 3.6 and are coalesced like
   items.
5. Order within one step: an outcome `notice` first, then outcome
   `warnings`, then frame warnings, then props. A text equal to one
   already announced in the same step is dropped.

The text is the item's label, then for each changed announced prop the
prop's display text. For a field: `label: value`. A library provides a
default formatter; a renderer may localise it.

### 3.6 Flooding and rate limits

- **Coalesce per item.** Changes to one item within 2 seconds produce one
  announcement with the latest value.
- **Cap per window.** At most 3 announcements per 10 seconds. Beyond the
  cap, the client holds the rest and, when the window ends, announces one
  summary, "N more updates". The user can find the changes on the page.
- **Pause on input.** While the user is typing in a form, prop
  announcements wait until the input loses focus or 2 seconds pass with
  no keystroke. Warnings are held too.
- **User control.** A client SHOULD offer a setting to turn live
  announcements off. The numbers above are SHOULD defaults, not
  wire values; a server cannot raise them. Libraries take an injected
  clock, so vectors can test coalescing and caps.

### 3.7 Other users, reconnects and fallback

- **Other users' changes** are the main case. They arrive on the stream
  and announce under 3.5. The user's own changes arrive in outcome frames
  and do not announce props; the outcome notice speaks for them. A stream
  frame that echoes the user's own submit may arrive before or after the
  outcome (core 7.3 rule 10). From when the user submits until the
  outcome is applied, the client skips an announcement of a prop whose
  new value equals the value the user submitted for it. A different
  value is another user's change and announces. Scenario:
  `announce-echo-before-outcome.json`.
- **Reconnect and reload.** The client fetches the page. Rule 3.5.1 keeps
  it quiet, except for new warnings. A client MAY announce "Page updated"
  once after a reconnect, when the fetched page differs from the last
  confirmed page it kept.
- **Fallback to `entry@1`.** The manifest `fallback` maps props to
  `fields`. A fallback expression sets `announce: true` on a field built
  from an announced prop, so it still announces. Props not mapped this way
  lose their announcement, which is the fallback's normal loss. `live`
  survives fallback once it is in manifest 6.5.
- **Clients without manifests.** A client that renders a type knows its
  manifest. A client that shows an unsupported placeholder announces
  nothing for that item, except through `entry@1` fallback.

## 4. Threat model

Assets: the user's attention and trust in what the screen reader says;
data the user may not see; the server's CPU per stream.

| Threat | Actor | Mitigation |
|---|---|---|
| Flooding: a page that changes often makes the screen reader unusable. | Buggy or hostile server; busy shared page; page frames with changing warnings. | Client caps and coalescing (3.6) for items and warnings, user setting, polite only. The server cannot change the limits. |
| Spoofing: an announced value reads like a system message, such as "Session expired, enter password". | Another user who edits text that becomes a label or field value; a hostile server. | `announce` only on non-text types (3.4), so values are numbers, booleans or enum values. The label prefix is often user text and is no defence. Residual risk: a user-chosen label is spoken with a change. It is already visible on screen, so the channel is not new, but speech carries no visual context. Servers SHOULD set field `announce` only on fields with server-chosen values. |
| Interruption of work: announcements cut off the user mid-sentence or while typing. | Busy page. | Polite only; pause on input (3.6). |
| Leak of hidden data: announcing an item the user cannot see. | Client bug. | Announce only displayed items (3.5.2). Frames are already per user (core 15), so no extra data reaches the client. |
| Leak of activity: the user learns that someone else is active. | Any user on a shared page. | Same as the visible change today. No new information. |
| Server cost. | None. | Nothing on the wire beyond an optional `live: "off"`. |
| Stale announcement after navigation. | Timing. | The client drops queued announcements of a page when it closes it or changes user (core 7.3 rule 8). |

## 5. Recommendation

1. Add a core "Accessibility" section that gathers the client rules from
   2.2: accessible names, focus after frames and outcomes, error
   association, kept form values, status messages.
2. Adopt design C: `announce` on manifest members, `live: "off"` on
   blocks and markup, warnings always announce when new, polite only.
3. Add `announce` to the `halyard.field` struct, and mark counting props
   in the baseline as announced.
4. Add `announced` and `focused` expected events to the scenario format
   and write one scenario per rule.
5. Write the WCAG 2.2 AA checklist and audit the reference clients.
6. Ship the library `onAnnounce` hook with default coalescing and caps.

Open questions:

- Should `live` also allow `"polite"` as an opt in for one item, limited
  to markup? The recommendation says no until a case appears.
- Should the numbers in 3.6 be MUST limits rather than SHOULD defaults?

## Design review

An independent review found these issues. Each is fixed above.

1. Marking free-text `field.value` as announced broke the spoofing rule
   and flooded. Now fields opt in with a struct member `announce` (3.4).
2. Warnings change only by `page` frames or fetches, and were exempt from
   caps. Section 1 and 3.5.4 are corrected; warnings are capped and
   deduped across reconnects.
3. The echo rule muted other users and missed stream-before-outcome.
   Now it compares against the submitted value until the outcome (3.7).
4. "Displayed" was undefined. Now it means the open page or a shown side
   page (3.5.2).
5. `live` did not survive fallback. It is added to manifest 6.5 (3.4).
6. Manifest rules lacked valid types, compatibility, list comparison and
   display text (3.4).
7. A label prefix is no spoofing defence. The threat row states the
   residual risk.
8. Caps dropped data and needed a clock. Now a summary follows the window,
   and libraries take an injected clock (3.6).
9. Several WCAG citations were wrong (2.4.11, 3.2.6, 3.3.7, 2.2.1, error
   association). Corrected in 2.2.
10. Focus after removal named a "page heading" and ignored core 4.5. Fixed.
11. Notice and warnings could double-announce. Order and dedupe in 3.5.5.
12. "Page updated" after reconnect needed a baseline: the last confirmed
    page (3.7).
