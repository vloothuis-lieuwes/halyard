# Proposal: coloured choice values

Status: accepted (Jeroen, 2026-12-07): option A, chosen value only. The
palette scheme is left to halyard-components and discussed there: Jeroen
wants the server to say how many colours a set needs without naming them,
so a client can follow the user's preferences (colour blindness, high
contrast). The core hook returns a token or colour whatever scheme
components picks. A design review ran on the first draft; its findings
are folded in (section 9).

## 1. Problem

Finding 004-1 of the rela demo review: the "Status" select on an item page
shows its value as plain text. The same values show as coloured tags in
field views, through the components prop `fieldColors`. Rela knows each
value's colour (`Values.Color`) and could send it with the choices.

Core blocks this in two places:

- The `choice` struct (core 17) has only `value` and `label`. A reader
  ignores undeclared members (`manifest.md` 4.2), so a server cannot add a
  colour.
- A decoration draws around a block's box (core 20.4). Nothing lets it
  reach inside the core `choice` control, and an app control may not
  replace that control (core 6.5).

## 2. Options

**A. A components decoration plus a core colour hook (recommended).**
halyard-components adds `halyard-components.choice-colors@1`, a decoration
on `halyard.input@1`, with a new struct `choicecolor` of `value` and
`color`. `color` is the named palette enum of `fieldcolor`:

```json
{"id": "in:status", "type": "halyard.input@1", "label": "Status",
 "props": {"name": "status", "input": "choice", "value": "open",
           "choices": [{"value": "open", "label": "Open"}, {"value": "done", "label": "Done"}]},
 "decor": [{"name": "halyard-components.choice-colors@1",
            "props": {"colors": [{"value": "open", "color": "blue"}, {"value": "done", "color": "green"}]}}]}
```

The server sends it only when it is in the client's caps (core 20.2).
Core gets one spec rule and one client hook per library. The palette stays
in components.

**B. A `color` member on the core `choice` struct.** Simpler on the wire,
and as Halyard is pre-v1 the new member costs nothing. It is not
recommended because it puts a palette into core: core would name colours,
map them in each client and keep the list in step with components. Core
has no colour anywhere today.

## 3. Scope: colour the chosen value only

The finding is about the chosen value. This proposal colours only that
value, in the closed control. The open list stays the platform's own
list. The native `<select>`, the SwiftUI `Picker` and the TUI row stay,
with their keyboard, phone pickers, screen reader support, keeping and
`required` unchanged.

A custom listbox that colours every option is deferred until a real need
appears. Section 8 lists what it would need.

Only `choice`. `multichoice` is out of scope.

## 4. Core spec change

A new section **20.5 Colours inside a control**:

> A decoration on an input block whose `input` is `choice` MAY give a
> colour to the chosen value. The client draws the chosen value of the
> core control in that colour. Nothing else changes:
>
> - the label is drawn as text, in full;
> - the control, its list, its keys, keeping (6.5.4), `required`,
>   `readonly`, problems and the accessible name stay those of the core
>   control;
> - a client that does not draw the decoration draws the control as
>   without it;
> - a colour for a value the choices do not have is ignored;
> - when several such decorations are on one input, the first in `decor`
>   that the client draws counts.
>
> Such a decoration has no box: the ordering rule of 20.3 does not apply
> to it.

Core 6.5 gets one sentence: "A decoration that colours the chosen value
(20.5) does not replace the control."

## 5. Client hooks

The hook returns a colour token, not markup, CSS text or a view. Core
owns the element, the class and the properties. A hook cannot hide or
change the label.

Registering the hook adds the decoration name to the caps. In `decorate`
it is an identity wrap, so it adds no box.

**Web (Lit).**

```ts
renderers.choiceColor("halyard-components.choice-colors@1", decodeChoiceColors,
  (props, value) => tokenOf(props, value));   // a token such as "hyc-green", or null
```

- A token matches `[a-z][a-z0-9-]*`; others are dropped. Core sets, with
  `style.setProperty`, `--hy-choice-bg: var(--<token>-bg)` and
  `--hy-choice-fg: var(--<token>-fg)` on the `<select>` and adds the class
  `hy-choice-colored`. The vocabulary's stylesheet defines the two
  properties per token, for light and dark.
- Core CSS draws the closed select as a tag: background, text colour and
  a border from those properties. Options reset to `Canvas` and
  `CanvasText`, so the open list stays plain. Safari draws its own menu
  and ignores option styles; that is fine.
- The colour follows the draft: it changes when the user picks another
  value, before any keep.
- Readonly: the disabled select keeps the colour.
- Forced colours: the properties are ignored and the border is
  `CanvasText`, so the control looks as without a colour.
- Later, `appearance: base-select` (customizable select) could colour
  each option without a custom listbox. Not part of this proposal.

**Swift (iOS and macOS).**

```swift
renderers.choiceColor(ChoiceColors.self) { props, value in props.color(for: value) }  // -> Color?
```

- iOS: `.tint(color)` on the menu `Picker`. It colours the shown value.
  The menu, its checkmark and VoiceOver's selected trait stay.
- macOS: a filled circle in the colour before the pop-up button, as a
  view beside the `Picker`. It is hidden from VoiceOver.
- Both build in CI; how they look is checked in the components gallery
  when the palette lands.
- The components package maps palette names to adaptive `Color`s.

**TUI (Go).**

```go
tui.ChoiceColor(r, "halyard-components.choice-colors@1", func(props map[string]any, value string) (tui.TagColor, bool) { ... })
```

- The TUI draws a choice as one row of labels, the chosen one in brackets
  and bold (`go/client/tui/form.go`). The chosen label also gets the colour as a
  background, with a foreground the hook chooses for contrast.
- Both colours of `tui.TagColor` are checked like the swatch colour of app input types
  (`swatchColor`); a string that fails the check is dropped. No raw escape
  reaches the terminal.
- With `NO_COLOR` or a monochrome terminal the colour is dropped. Brackets
  and bold stay.
- The TUI has no decoration registry yet. This adds a small one, so caps
  list the decoration only when the hook is registered.

**Servers.** No core library change. halyard-components adds the
decoration, the `choicecolor` struct and a builder. Rela sends it from
`choicesOf` in `internal/halyardui/pages/entity_fields.go`.

## 6. Accessibility

- Colour is never the only signal: the label is always drawn as text.
- Each client has a test that the text of every palette token meets
  4.5:1 contrast on its background, in light and dark. The palette is the
  client's own, so the test sits in each client.
- Keys, screen readers and phone pickers are those of the platform
  control, because the control does not change.
- Forced colours and `NO_COLOR` drop the colour and keep everything else.

## 7. Threat model

Assets: the value the user sends, the integrity of what the user sees,
the page's CSS and the terminal.

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | A hostile server uses colour to mislead, such as a green "Delete all" choice. | Same trust as labels: the server writes every label. The label is always shown. | As for labels. |
| T2 | A colour value injects CSS (`red; background:url(...)`). | `color` is a manifest enum; unknown names read as `gray` (core 19). The hook returns a token checked against `[a-z][a-z0-9-]*`; core builds the `var()` and sets it with `setProperty`. Only a token of that form, which may come from a prop, reaches a style, and only as part of a property name inside `var()`. | None known. |
| T3 | Terminal escape injection through a colour. | The TUI hook returns a `tui.TagColor`, two strings that must each match `^#[0-9a-fA-F]{6}$`, else the colour is dropped; lipgloss builds the escape from the parsed colour. Labels go through `Line` as today. A hook that panics colours nothing. | None known. |
| T4 | A hook hides or changes the label, such as with a class that sets `display:none` or text the same colour as its background. | The hook returns a token only; core owns the class. Equal colours are caught by the contrast test. The hook is compiled-in, trusted code, as lenses are. | A buggy app palette until its test runs. |
| T5 | A colour for a value not in `choices` adds an option. | Lit and Swift ask the hook about the chosen value only, and only when it is one of the choices. The TUI asks it about each choice, so a pick redraws without a new page. The colours only style labels that are already drawn. | None. |
| T6 | The colour shows a value other than the one that will be sent. | The colour is computed from the draft, the same value the control sends. | None known. |

No new network, storage or authentication paths. The server still checks
every value it receives (core 15).

## 8. Deferred: a custom listbox

If coloured options in the open list are wanted later, a core listbox
needs at least:

- an explicit choice between the ARIA select-only combobox keys (arrows
  open the list) and Windows `<select>` keys (arrows change the value);
- a `div tabindex=0` with `role="combobox"`, `aria-labelledby` the label,
  `aria-required`, `aria-activedescendant`, `Highlight` in forced colours;
- events that the autosave code can tell apart: `change` for a pick in
  the open list, a keyed marker for a change with the list closed, `input`
  for live query forms (today `form.ts` tests `HTMLSelectElement` and
  `hyKeyed`);
- Escape with the list open closes it and keeps the draft
  (`preventDefault`);
- a pointer pick that does not blur and close the list first;
- a custom SwiftUI `Menu`, which loses the picker's checkmark and selected
  trait.

## 9. Design review

A fresh reviewer read the first draft, which drew a custom listbox and
let a hook return CSS classes and variables. Its findings and what
changed:

1. A smaller design fixes the finding: colour the closed value, keep the
   native controls. Adopted (section 3).
2. Styling inside a control contradicts 20.4 ("the block's box"). Now a
   separate section 20.5 with its own rules, including "first wins".
3. A returned class or free CSS variable could hide the label or carry
   `url(...)`. The hook now returns a checked token; core owns the class.
4. The draft claimed to match the `place` hook of halyard#94, whose
   variables are numbers only. Claim removed; no server string reaches a
   style.
5. Caps plumbing was missing, and the TUI has no decoration registry.
   Added (section 5).
6. The keyboard table claimed ARIA but followed Windows. Moot now; kept
   as a note for the deferred listbox (section 8), with the review's ARIA
   points.
7. Autosave depends on `HTMLSelectElement`. Moot now; in section 8.
8. Swift `.menu` pickers cannot take a custom closed label. Now `.tint` on
   iOS and a dot on macOS, to be checked on a build.
9. The TUI section described a list it does not have. Rewritten for the
   inline row.
10. Smaller points: `multichoice` dropped; new `choicecolor` struct named;
    contrast test moved to each client; option B's real cost stated.

## 10. Tests

Done in this change:

- Caps include the decoration only when the hook is registered, and not
  after it is removed (Lit, Swift, TUI).
- The first colouring decoration counts; an input without it, or a value
  not in `choices`, gets no colour (Lit, Swift, TUI).
- The colour follows a pick before any keep (Lit).
- A token or colour of the wrong form is dropped (Lit, TUI); a prop of the
  wrong type reads as its default, and a hook that throws or panics
  colours nothing (Lit, TUI).
- The TUI keeps the brackets around the coloured label.

Planned, with the components palette:

- Contrast of every palette token, light and dark, in each client.
- Lit forced colours and readonly; a patch frame that changes `decor`.
- How iOS and macOS look, in the components gallery.

## 11. Decisions

1. Option A: a components decoration and a core hook.
2. Colour only the chosen value; coloured options in the list are
   deferred (section 8).
3. The palette scheme is a components question, settled later.
