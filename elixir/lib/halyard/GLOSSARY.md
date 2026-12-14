---
owns:
  Action: []
  Baseline: []
  Block: []
  Caps: []
  Catalog: []
  Class: []
  Decoration: [decor]
  Fact: []
  Fallback: []
  Frame: []
  Hub: []
  Lens: []
  Link: []
  Manifest: []
  Mark: []
  Markup: []
  Member: []
  Menu: [menu page]
  Outcome: []
  Outline: []
  Page: []
  Position: []
  Problem: []
  Region: []
  Scope: []
  Shell: []
  Submit: []
  Type name: []
  Vocabulary: []
uses: [Action, Baseline, Block, Caps, Catalog, Fallback, Frame, Hub, Link, Manifest, Mark, Markup, Page, Region, Scope, Shell, Type name, Vocabulary]
avoid: []
---

All Elixir components share this folder, so they share this glossary.

## Pages, submits and the shell

**Action**: Something the user may do. Every action has a scope (core 6.1).

**Block**: One item on a page, such as a card or a row. Blocks are flat: no block holds another block (core 3).

**Catalog**: The set of manifests a server or client uses, the baseline first (manifest.md 3).

**Class**: A named set of capabilities that many blocks share, so they are sent once per page (core 6.3).

**Decoration**: A presentation effect on a block or markup, such as a card surface. A client may always ignore one (core 20).

**Fact**: A label and a value about the page as a whole, such as its status or owner, shown in the page header (core 2.2).

**Frame**: A message that brings a page up to date (core 9).

**Lens**: How a vocabulary draws a whole page, such as a board.

**Link**: A typed edge between two blocks (core 5).

**Mark**: A passage of a block's text that the server points out, such as text a comment is about (core 3.1).

**Markup**: A stand-off annotation over a range of blocks, such as a lane or a section. Markup nests and forms the page's structure (core 4).

**Outcome**: The server's answer to a submit: stored or refused, with the problems that stopped it (core 7.2).

**Outline**: The rendering every client can produce from the core and the baseline alone (core 13).

**Page**: One screen's content, as one JSON document (core 2).

**Position**: An opaque string that identifies a page state.

**Problem**: Why a submit was refused: a machine code, a path into the subject and text for people (core 8).

**Region**: A place beside the current screen where the client shows live pages (core 10.2).

**Scope**: Where an action applies: the page, markup, a block, a field of a block, a mark or a gesture (core 6.2).

**Shell**: What a client loads first: the app's title, home, menu and regions (core 10).

**Submit**: The message a client sends to run an action, with the page position the user saw (core 7).

## Halyard.Baseline

**Baseline**: The vocabulary halyard, which every client renders (core 17).

## Halyard.Caps

**Caps**: The type names a client renders, sent as a list or as a token for it (core 18.2).

## Halyard.Fallback

**Fallback**: The rule by which a server turns an item into an older or a baseline type that the client renders (manifest.md 6).

## Halyard.Hub

**Hub**: What wakes the streams of a topic when something changed.

## Halyard.Kernel

**Type name**: The name and major version of a block type, markup kind, link kind, lens or decoration, such as halyard-ui.card@2 (core 2.1).

## Halyard.Manifest

**Manifest**: The JSON document that describes one vocabulary (manifest.md 2).

**Member**: One named, typed prop of a type, or one field of a struct, in a manifest (manifest.md 2.4).

**Vocabulary**: A named set of block types, markup kinds, link kinds and lenses, with the props each one takes.

## Halyard.Menu

**Menu**: The page that lists where the user can go, grouped in sections (core 10.6).
