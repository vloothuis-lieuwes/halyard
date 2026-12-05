# Slideshow in the showcase demo: design

Status: built.

## 1. Goal

On a poster page, tapping the large picture opens it full screen. The picture
zooms out of the page. The user pages sideways through a few pictures of the
same series. Dragging down, or a close button, zooms back into the poster.

## 2. Scope

This is part of the demo and the example app only. It adds nothing to the
spec, the runtimes or HalyardUI.

## 3. Design

- `poster@1` gains `shots`: a list of `shot` structs, empty by default. A
  `shot` has `palette`, `symbol` (the same enum values as the poster) and
  `caption` (a string).
  Every member has a default, so `{}` draws the default art. The generator
  makes separate enums for `shot`, so the two lists of values are kept equal
  by hand.
- Regenerate `Tasks.swift`, `go/tui/example/tasks/tasks_gen.go` and
  `ts/lit/example/tasks.gen.ts`.
- The demo server sends two to four shots on the `hero` poster of a poster
  page. Cards in the Gallery send none.
- `PosterView` makes the hero picture a button when `shots` is not empty. A
  small "photos" badge shows that it can be tapped.
- The button opens a `fullScreenCover`. It holds a horizontal paging scroll view (a paging `TabView` left white bars): first
  the hero picture, then the shots. The art is drawn by `PosterArt`, without
  parallax.
- The cover uses the system zoom (`matchedTransitionSource` and
  `navigationTransition(.zoom)`, iOS 18) with a namespace owned by
  `PosterView`. iOS 17 gets the usual cover.
- Dismissal: the system's drag down on the zoom, and a close button that is
  always visible. Drag up is left out, because the system zoom is not known
  to offer it and a custom gesture would compete with it.
- The picture always zooms back into the hero, also after paging, because the
  hero is the only source.
- A live frame can change `shots`. The selected picture stays within the
  list. When `shots` becomes empty, the button and the cover both go.
- The cover belongs to a lazy list row. If the row is replaced or becomes
  unsupported, the cover may close. This is accepted.
- The pictures have accessibility labels (caption, else position), the
  button has a label, and VoiceOver can page.
- Opening the cover is local to the app. It sends nothing to the server.

Not included: pinch to zoom, paging across Gallery posters, and a slideshow
type for other clients. Paging across posters would need a renderer to read
its sibling blocks, which HalyardUI does not offer.

## 4. Other clients

A client with `poster@1` in its caps but no custom view shows `shots` with its
generic view, as one run of text with nothing between the shots. This is
accepted for a demo. A client without `poster@1` gets `entry@1`, as now, and no
shots.

## 5. Threat model

The server is trusted for content, not to run code or crash the app
(`DESIGN.md` section 5).

| Threat | Mitigation |
|---|---|
| Pictures track the user or load hostile content. | No URLs and no image data. Art is drawn from enums; an unknown value gives the default. |
| A very long `shots` list uses much memory or makes paging unusable. | The slideshow uses the first 20 shots. Residual risk: decoding and the generic view still read the whole list on the main actor, so a very long one can freeze the UI. |
| A caption is read as markup or a link. | `Text(verbatim:)`. A long caption is cut after three lines. |
| The cover hides that the page is gone or forbidden. | The cover belongs to the poster's row, so it should close when the row or page goes. To be tested for 403 and 404. |
| The user cannot get out of the cover. | A close button on every iOS version, and the VoiceOver escape gesture. |
| Motion harms sensitive users. | The system turns the zoom into a cross-fade. No automatic advance. |
| New write paths or new data leaving the device. | None. |

## 6. Checks before it is done

First, a spike of the nesting: the cover adds a second zoom source inside a
row that is already one, on a page that was itself zoomed in. Drag down must
close only the cover, the later zoom back must still work, and a long press
must still open the context menu. If this fails, the design is revisited.

The showcase pages never change, so testing a page that goes away needs a
test switch in the demo server that returns 403 or 404.

In the Simulator: open, page, close by button and by drag, cancel a drag,
close after paging, reduced motion, and the page going away while the cover is
open. In tests: the demo page sends shots only on the hero.

Spike result (iPhone 18 Pro Simulator, local branch `jv/slideshow-spike`):
the cover opens, pages, closes by the button, and closes by a slow drag down
after paging, back to the poster page. A later swipe back reaches the Gallery.
One fast drag down did not close it, and one earlier, slower swipe back did not
register; both need a check by hand. The hero has no actions, so there is no
context menu to keep. The art left white bars at the top and bottom; the build fixed this. Not tested: the zoom animation itself (only still
screenshots), a cancelled drag, reduced motion and a page that goes away.

Build result: the picture fills the screen and pages. When the page goes
away (404) the cover closes. The screen then stays blank with a back button,
with or without the cover, so this is existing HalyardUI behaviour and is not
fixed here. The test switch is `-vanish 403|404`, then `killall -HUP
halyard-demo`. Not tested: 403, reduced motion, VoiceOver, a cancelled drag
and iOS 17.

## 7. Design review

| Question | Proposal |
|---|---|
| What does the slideshow page through? | The poster's own shots, not all Gallery posters. |
| App only, or a Halyard type? | App only, until a real vocabulary needs photos. |
| Drag up to dismiss? | No. |
