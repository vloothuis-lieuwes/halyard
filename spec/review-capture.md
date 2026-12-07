# Review capture

A debugging aid, not part of the protocol. A reviewer points at a block
in a client and saves a record of it with a note. The record names the
block exactly, so whoever reads it (a developer or an agent) does not have
to guess from a screenshot. Clients share the format below, so a web
version can write the same records later.

## Turning it on

Capture works only when the environment variable `HALYARD_REVIEW_DIR` names
a folder. Records go there. The client creates the folder if it is missing.

- Swift: debug builds only. Release builds hold no capture code. For an app
  in the iOS Simulator, set `SIMCTL_CHILD_HALYARD_REVIEW_DIR`, for example
  `SIMCTL_CHILD_HALYARD_REVIEW_DIR=/tmp/review xcrun simctl launch booted <bundle id>`.
  A sandboxed macOS app can write only inside its container. On an iOS
  device the folder is inside the app's sandbox, out of reach of a
  reader on the Mac, so use the Simulator.
- Go TUI: Go has no debug build, so the variable alone turns it on.

Without the variable the code does nothing: no gesture, no overlay, no
files.

## Gestures

| Client | Start | Pick | Note |
|---|---|---|---|
| macOS | Cmd+Opt+I toggles inspect mode | the block under the pointer is outlined; click it | a one-line field under the page: Enter saves, Escape cancels |
| iOS | shake (Simulator: Device > Shake, Ctrl+Cmd+Z), three-finger long press, or Cmd+Opt+I on a hardware keyboard | tap a block; a pink frame shows inspect mode | an alert with a text field: Save or Return saves, Cancel or Escape cancels |
| TUI | – | `ctrl+o` captures the selected row of the focused pane, or the selected nav entry | a one-line field in the status line: Enter saves, Esc cancels |

On macOS the note is a sheet with a text field. Escape in inspect mode
ends it without a capture. Inspect mode ends after each pick. A click
outside any tagged view captures the page itself. The Simulator cannot
make a three-finger touch, so use shake there.

Swift apps also toggle inspect mode in their key window on the Darwin
notification `dev.halyard.review.toggle`, for hosts with no gesture to
spare. Name the device: with several simulators booted, `booted` may
pick another one.

    xcrun simctl spawn <udid> notifyutil -p dev.halyard.review.toggle   # iOS Simulator
    xcrun simctl spawn <udid> notifyutil -p com.apple.UIKit.SimulatorShake   # shake
    notifyutil -p dev.halyard.review.toggle   # macOS app

A Swift app logs `review capture on, folder …` (subsystem `halyard`) when
capture is on.

## Record

One folder per capture, named by the UTC time of the pick,
`20261207T101112.345Z`, with `-2`, `-3` and so on added when the name
exists. It holds:

| File | Client | Contents |
|---|---|---|
| `capture.json` | all | the record below |
| `window.png` | Swift | the whole window, as drawn at the pick (macOS: the hover outline may show; vibrancy materials such as the sidebar can come out flat) |
| `target.png` | Swift | the picked block, cut from `window.png` |
| `screen.txt` | TUI | the screen as plain text |
| `screen.ansi` | TUI | the screen with its ANSI styles |

`capture.json`:

```json
{
  "format": "halyard.review@1",
  "time": "2026-12-07T10:11:12.345Z",
  "note": "Label is cut off",
  "client": {
    "name": "halyard-swift",
    "version": "1.4 (52)",
    "platform": "macOS 15.2",
    "window": {"width": 1280, "height": 800, "scale": 2},
    "appearance": "dark",
    "lang": "nl"
  },
  "page": {"path": "/tasks/1", "title": "Task", "position": "p42", "halyard": "2.1", "lens": "acme.board@1"},
  "target": {
    "kind": "block",
    "id": "b1",
    "block": {"id": "b1", "type": "acme.task@1", "label": "Write", "class": "task", "props": {}},
    "actions": [{"id": "open", "label": "Open", "kind": "open", "to": "/tasks/1"}]
  },
  "ancestors": [{"kind": "markup", "id": "m1", "type": "halyard.section@1", "label": "Today"}],
  "rect": {"x": 300, "y": 120, "width": 900, "height": 88, "unit": "px"}
}
```

- `client.name`: `halyard-swift` or `halyard-tui`. `version`: the app's
  version as the build knows it (Swift: the bundle's short version and
  build; Go: the module version and VCS revision), or absent. `platform`:
  the OS and its version; the TUI adds the terminal (`TERM`).
  `window`: points and the pixel scale (Swift), or columns and rows
  (TUI, scale 1). `appearance`: `light`, `dark`, or absent when unknown.
  `lang`: the language the client writes in.
- `page`: the page the target is on, as the client last showed it.
  `position` and `halyard` identify the frame. Absent when no page shows.
- `target.kind`: `block`, `markup`, `page` (no tagged view at the point,
  or nothing selected), `nav` (a shell nav entry in the TUI; `id` is
  its path) or `action` (a form action row in the TUI; the form is the
  last ancestor). `block` or `markup` is the entry as the page holds it, props
  included. `actions` are the actions the client offers on it, as JSON.
  A tagged id that is not on the page keeps `kind` `unknown` with its id.
- `ancestors`: the markup entries the target sits in, outermost first.
- `rect`: where the target is in the image: pixels of `window.png`, or
  cells of `screen.txt` counted from 0. Absent when the client does not
  know: a TUI lens that does not report its lines, or a TUI menu or form
  box drawn over the page.
- What the user typed into a form is not recorded, only the page as the
  server sent it.

Readers ignore unknown fields. A change that breaks readers bumps the
format to `halyard.review@2`.

## Privacy

A record holds what the page showed, which may be personal data. Keep the
folder out of git and out of shared storage. Each client writes a
`.gitignore` holding `*` into the folder, creates it readable by the
user only, and sends nothing over the network.

## Lenses

A lens that draws a block's view itself, instead of through the host's
block view, tags it so a pick inside names the block:

- Swift: `.reviewTarget(block.id)` on the view. The host's block view,
  `LensItem.view(for:)` and `content(for:)` are already tagged; the
  smallest tagged view under the pointer wins. In a release build the
  modifier does nothing.
- TUI: a lens may implement `tui.LensLines`, returning the lines of its
  selected item in its last `View` output, so the record has a `rect`.
