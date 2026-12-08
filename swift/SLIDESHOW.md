# Slideshow in the showcase demo: design

Status: built.

## 1. Goal

On a poster page, tapping the large picture moves it to full screen. The user
pages sideways through a few pictures of the same series. Dragging down or up,
or a close button, moves it back into the poster.

## 2. Scope

This is part of the demo and the example app only. It adds nothing to the
spec, the runtimes or HalyardUI.

## 3. Design

- `tasks.poster@1` gains `shots`: a list of `shot` structs, empty by default. A
  `shot` has `palette`, `symbol` (the same enum values as the poster) and
  `caption` (a string).
  Every member has a default, so `{}` draws the default art. The generator
  makes separate enums for `shot`, so the two lists of values are kept equal
  by hand.
- Regenerate `Tasks.swift`, `go/client/tui/example/tasks/tasks_gen.go` and
  `ts/lit/example/tasks.gen.ts`.
- The demo server sends three shots on the `hero` poster of a poster
  page. Cards in the Gallery send none.
- When `shots` is not empty, tapping the hero picture opens the slideshow. A
  "photos" badge is a button, and is the way in for VoiceOver.
- Either opens a `fullScreenCover`. It holds a horizontal paging scroll view (a paging `TabView` left white bars): first
  the hero picture, then the shots. The art is drawn by `PosterArt`, without
  parallax.
- The cover is presented without the system animation and with a clear
  background. The slideshow itself moves the picture from the hero's frame to
  the full screen, while the poster's titles fade out. Closing is the reverse;
  after paging, the selected picture cross-fades into the hero while it moves.
  The system zoom was built first and dropped: it grows the whole cover and
  cross-fades, so the picture does not move.
- Dismissal: a drag down or up moves the picture with the finger and closes
  past a threshold, and a close button shows while the picture is at rest.
- Reduced motion: opening and closing fade without moving. A drag still
  follows the finger.
- A live frame can change `shots`. The selected picture stays within the
  list. When `shots` becomes empty, the button and the cover both go.
- The cover belongs to a lazy list row. If the row is replaced or becomes
  unsupported, the cover may close. This is accepted.
- The pictures have accessibility labels (caption, else position), the
  button has a label, and VoiceOver should be able to page (not tested).
- Opening the cover is local to the app. It sends nothing to the server.

Not included: pinch to zoom, paging across Gallery posters, and a slideshow
type for other clients. Paging across posters would need a renderer to read
its sibling blocks, which HalyardUI does not offer.

## 4. Other clients

A client with `tasks.poster@1` in its caps but no custom view shows `shots` with its
generic view, as one run of text, with only a comma between shots. This is
accepted for a demo. A client without `tasks.poster@1` gets `halyard.entry@1`, as now, and no
shots.

## 5. Threat model

The server is trusted for content, not to run code or crash the app
(`DESIGN.md` section 5).

| Threat | Mitigation |
|---|---|
| Pictures track the user or load hostile content. | No URLs and no image data. Art is drawn from enums; an unknown value gives the default. |
| A very long `shots` list uses much memory or makes paging unusable. | The slideshow uses the first 20 shots. Residual risk: decoding and the generic view still read the whole list on the main actor, so a very long one can freeze the UI. |
| A caption is read as markup or a link. | `Text(verbatim:)`. A long caption is cut after three lines. |
| The cover hides that the page is gone or forbidden. | The cover belongs to the poster's row and closes with the page. Tried for 404, not for 403. |
| The user cannot get out of the cover. | A close button, a drag, and the VoiceOver escape gesture (not tested). A cancelled drag resets (not tested). |
| Motion harms sensitive users. | Opening and closing fade without moving. No automatic advance. |
| New write paths or new data leaving the device. | None. |

## 6. Checks before it is done

The showcase pages never change, so testing a page that goes away needs a
test switch in the demo server that returns 403 or 404.

In the Simulator: open, page, close by button and by drag, cancel a drag,
close after paging, reduced motion, and the page going away while the cover is
open. In tests: the demo page sends shots only on the hero.

Result (iPhone 18 Pro Simulator): open, paging, drag down after paging and
the move back work, seen in recordings. A page that goes away (404) closes the
cover; the screen then stays blank with a back button, with or without the
cover, so this is existing HalyardUI behaviour. The test switch is
`-vanish 403|404`, then `killall -HUP halyard-demo`. Drag up works. Not tested: a
cancelled drag, the close button on this version, 403, reduced motion,
VoiceOver and iOS 17.

## 7. Design review

| Question | Proposal |
|---|---|
| What does the slideshow page through? | The poster's own shots, not all Gallery posters. |
| App only, or a Halyard type? | App only, until a real vocabulary needs photos. |
| Drag up to dismiss? | Yes, as the drag is the app's own. |
| System zoom or own transition? | Own, decided after seeing the zoom. |
