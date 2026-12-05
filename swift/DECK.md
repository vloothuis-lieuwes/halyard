# Deck: a full-screen mode for pages

Status: draft for review. Replaces the earlier workshop design: one person on
one device, who may share their screen.

## 1. Goal

A page can be shown full screen, one step at a time, with a bit of
interactivity: the user types or chooses, and the page reacts. It suits
slideshows, presentations and guided flows. App builders decide what to make
with it.

## 2. Model

- A lens, `deck@1`. Each top-level `section@1` (or a kind that falls back to
  it) is a step, holding ordinary blocks.
- The client keeps the current step and offers next, back and full screen.
- Interactivity is what Halyard already has: actions, forms and live updates.
  The server decides what a submit changes.
- Without the lens a client draws the outline.

## 3. Full screen

The lens does not present its own cover. A spike (iPhone 18 Pro Simulator)
showed that a form then stays hidden until the cover is closed. Instead the
runtime would hide its own navigation around the page, so the page view keeps
its forms, confirmations and alerts. Tried in Swift (iPhone 18 Pro Simulator): with only the navigation bar
hidden, the block menu and the form sheet work and exit restores the bar. The
spike's server refuses the submit, and the lens showed nothing: a deck lens
must draw `problems` itself (core 7.3). The status bar stayed visible. Not
tried: alerts, confirmations, iPad's sidebar, and Lit.

Open: whether a form may be drawn on the step itself instead of in a sheet.
Query forms (core 6.5.1) are a candidate for "type and the page reacts"; not
checked for this use.

## 4. Not included

Several users, a shared pace, roles, slide editing, timers, presenter notes
and moves between steps (later).

## 5. Threat model

The server is trusted for content, not to run code. The network is untrusted.

| Threat | Mitigation |
|---|---|
| The page traps the user in full screen. | Only the user enters it. A visible exit and the Escape key or gesture always work; the page cannot remove them. |
| Full screen hides where the user is, so a page imitates a system or sign-in screen. | The exit control stays visible. Server text stays plain text. The browser's own full-screen notice is not suppressed. |
| A screen-share audience sees more than intended. | The runtime's navigation and menus are hidden. Operating system notifications are not under our control (residual risk). |
| A live update moves the user or discards typing. | The current step is kept by step id. If it disappears, the nearest step shows. An open form behaves as outside full screen. |
| The page goes away or access ends. | `gone` or 403 leaves full screen and shows the problem. |
| A very large deck stalls the client. | Only the current step and its neighbours are drawn. Decoding the page is still bounded only by the page size limit (residual risk). |
| Motion harms sensitive users. | Reduced motion switches steps without animation. No automatic advance. |
| New write paths. | None: submits are ordinary actions, checked by the server. |

## 6. Order

1. Spike: hide the navigation in Swift and confirm that a form and an alert
   show.
2. `deck@1` in Lit, then Swift.

The renderers belong in `halyard-components`; its conventions are not yet
applied.

## 7. Design review (Lit)

An independent review found these. They replace the text above where they differ.

- The runtime must change. It needs a "presenting" state that makes the
  sidebar and header inert, disables the command palette, and draws the exit
  control above the lens.
- Presenting works without the browser's Fullscreen API. Native full screen is
  an extra, applied to the whole app so that dialogs and toasts stay visible.
- Presenting ends on `gone`, 403, a lens error or navigation.
- A client ignores kind fallbacks, so every labelled top-level markup is a
  step. Loose blocks and links get their own steps. With no steps, the page is
  drawn without the lens.
- The lens draws page actions, problems and the bulk bar on every step. A
  focus on another step switches to that step.
- The current step is kept by the runtime, so going back returns to it.
- Left, Right, Page Up and Page Down move between steps, except while typing or
  with a dialog open.
- Further risks: the tab title and URL stay visible without native full screen,
  and a page must have no way to start presenting.
- The type is `tasks.deck@1` in the demo until it moves to
  `halyard-components`.

## 8. Decisions

- The deck does not use the browser's full screen. It fills the app's window,
  covering the sidebar and header. This replaces the native full screen option
  in section 7.
- A dialog opened from a step stays within the deck. Going to another page
  leaves it.
- Forms open in a dialog. Inputs on the step come later.
- The type is `tasks.deck@1` in the demo.

## 9. Result

The Lit deck is built on `jv/deck-lit`. All links form one final step. Query
forms are hidden while presenting. Known gap: if the lens fails, the page
actions it claimed are missing from the header. Not tried: narrow screens, dark
mode, trailing regions, and a page that goes away while presenting. The Swift
deck is not built, and the Swift example was not compiled after regeneration.
