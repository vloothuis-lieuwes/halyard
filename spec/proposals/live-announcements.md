# Proposal: live announcements and WCAG 2.2 AA

Status: proposed for discussion. No change to `spec/core.md` or
`spec/manifest.md` yet. Source: `spec/notes/a2ui-ideas.md`, candidate 5.
Related: `spec/proposals/outcome-notice.md`.

## 1. Problem

A stream frame (core 9, 9.1) can change a lane count, a status field or
the page's `warnings` while the user reads the page. A sighted user sees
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
text spacing (1.4.12) and visible focus (2.4.7, 2.4.11) belong to each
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
| Focus after frames | 2.4.3, 3.2.1 | Core 4.5: focus never moves to another id because of a pair. | No rule for what happens when the focused block is removed by an edit or a `page` frame. Focus falls to the document start in many browsers. | Spec: when a frame removes the focused item, the client moves focus to the nearest remaining item in reading order (next, else previous, else its parent markup, else the page heading). Scenario: `focus-removed.json`. |
| Focus after outcomes | 2.4.3 | Core 7.3 rule 18 selects `focus` if present. | "Selects" is not "moves focus". No rule when `focus` is absent and the form closes. | Spec: "select" means move keyboard focus. Without `focus`, focus returns to the control that opened the form, or the subject block. Scenario. |
| Status messages | 4.1.3 | Nothing. | Frames, `warnings`, refused problems and outcomes change content without focus and without announcement. | Spec: this proposal (section 3) plus `outcome-notice.md`. Problems: see error identification. |
| Motion | 2.3.3 (AAA), 2.2.2 | Core 4.5 guidance: honour reduced motion. Content never depends on motion. | Guidance only. 2.2.2 applies when motion lasts over 5 seconds, which pairing does not. | Keep as guidance. Add to the checklist: reduced motion is honoured. No spec rule needed for AA. |
| Gestures | 2.1.1, 2.5.1, 2.5.7 | Core 6.4: every gesture has a non-gesture twin. | Good for AA. 2.5.7 (dragging) is covered by the twin. | Scenario: a client offers the twin. Checklist item. |
| Timing | 2.2.1 | Submit timeout (7.3 rule 6) is a client wait, not a user limit. Side pages and query forms have no time limit. | None found in the core. A server session that expires is out of scope, but losing typed form values on a `gone` frame is close to it. | Spec: on `gone` or reload, a client keeps unsent form values the user typed, where it can, and offers them again. Scenario. |
| Error identification | 3.3.1, 3.3.3 | Core 8: problems shown next to the field `path` names. | Shown, but not tied to the input for assistive technology, and not announced. | Spec: a client MUST associate a field problem with its input (such as `aria-describedby`) and SHOULD announce refused problems. Scenario. |
| Consistent help, redundant entry | 3.2.6, 3.3.7 | Forms keep entered values on refusal (core 8). | Query forms reopen empty in some clients. | Library hook: prefill from the last values. Checklist item. |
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

On a struct member, `announce` applies wherever the struct is used. For
`list<halyard.field>`, the baseline marks `field.value` as announced, so
a change of a field's value announces (see 3.7).

Core: blocks and markup gain an optional `live` member, with the single
value `"off"`. Any other value reads as absent.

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
   skipped. An item that is not displayed (for example, filtered out by
   the lens, or on a collapsed side page) is skipped.
3. An `insert` op announces nothing. A `remove` op announces nothing.
   Structural changes are not status messages in themselves; a vocabulary
   that needs them marks a count on the parent markup.
4. A new warning in `warnings` announces its `detail`. A warning is new
   when no warning with the same `code` and `detail` was on the old page.
   This applies to every frame kind except the first page load, because
   a warning is always a status message.

The text is the item's label, then for each changed announced prop the
prop's display text. For a field: `label: value`. A library provides a
default formatter; a renderer may localise it.

### 3.6 Flooding and rate limits

- **Coalesce per item.** Changes to one item within 2 seconds produce one
  announcement with the latest value.
- **Cap per window.** At most 3 announcements per 10 seconds. Beyond the
  cap, the client announces one summary, "N updates", and then nothing
  until the window ends.
- **Pause on input.** While the user is typing in a form, prop
  announcements wait until the input loses focus or 2 seconds pass with
  no keystroke. Warnings are not held.
- **User control.** A client SHOULD offer a setting to turn live
  announcements off. The numbers above are SHOULD defaults, not wire
  values; a server cannot raise them.

### 3.7 Other users, reconnects and fallback

- **Other users' changes** are the main case. They arrive on the stream
  and announce under 3.5. The user's own changes arrive in outcome frames
  and do not announce props; the outcome notice speaks for them. A stream
  frame that echoes the user's own submit may still arrive. The client
  skips an announcement for an item that has a pending change or whose
  last outcome frame already set the same value.
- **Reconnect and reload.** The client fetches the page. Rule 3.5.1 keeps
  it quiet, except for new warnings. A client MAY announce "Page updated"
  once after a reconnect that changed the page.
- **Fallback to `entry@1`.** The manifest `fallback` maps props to
  `fields`. The baseline marks `halyard.field.value` as announced, so a
  mapped prop still announces as a field value. A fallback that keeps the
  old prop names as field labels gives the same text. Props not mapped
  into `fields` lose their announcement, which is the fallback's normal
  loss. `live: "off"` is a core member and survives fallback.
- **Clients without manifests.** A client that renders a type knows its
  manifest. A client that shows an unsupported placeholder announces
  nothing for that item, except through `entry@1` fallback.

## 4. Threat model

Assets: the user's attention and trust in what the screen reader says;
data the user may not see; the server's CPU per stream.

| Threat | Actor | Mitigation |
|---|---|---|
| Flooding: a page that changes often makes the screen reader unusable. | Buggy or hostile server; busy shared page. | Client caps and coalescing (3.6), user setting, polite only. The server cannot change the limits. |
| Spoofing: an announced value reads like a system message, such as "Session expired, enter password". | Another user who edits text that becomes a field value; a hostile server. | Announcements always start with the item's label. Only props the vocabulary author marked announce. Same text is already visible on screen, so this adds no new channel, but `announce` SHOULD NOT be set on free text props. Manifest lint warns on `announce` for `string` props without `values`. |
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
3. Mark `halyard.field.value` and `lane@1.count` (or the baseline's
   counting props) as announced in the baseline.
4. Add `announced` and `focused` expected events to the scenario format
   and write one scenario per rule.
5. Write the WCAG 2.2 AA checklist and audit the reference clients.
6. Ship the library `onAnnounce` hook with default coalescing and caps.

Open questions:

- Should `live` also allow `"polite"` as an opt in for one item, limited
  to markup? The recommendation says no until a case appears.
- Should the numbers in 3.6 be MUST limits rather than SHOULD defaults?
