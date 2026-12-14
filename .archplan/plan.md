# Change plan: vloothuis-lieuwes/halyard

**Intent:** (not stated)

**Base:** `vloothuis-lieuwes/halyard@73fd496` (as-is extraction). **Target:** `arch/target.archmodel.json`. **Tasks:** 39.

## Planned refactors

1. **Move Halyard.InvalidPage out of tree.ex into its own file**: elixir/lib/halyard/tree.ex defines three modules: Halyard.InvalidPage (line 1), Halyard.Tree.Node and Halyard.Tree. InvalidPage is the error of the whole page check (spec 12) and belongs to the Halyard component, so the file is split across two components and boundaries.misplaced_file-6ff786e7f3c9 reports it. Moving InvalidPage to elixir/lib/halyard/invalid_page.ex gives tree.ex one owner. No behaviour changes. (thread th-ae3eb281, done)
2. **Cut the back-edges into Halyard so its helpers stop forming a tangle**: Halyard and 6 sibling components form one tangle (structure.tangle-267e0a457145: 13 cycles). The back-edges are single references to leaf helpers that live in the catch-all Halyard component: caps.ex:104 calls Halyard.TypeName, fallback.ex:231 uses Halyard.Catalog, baseline.ex:6 uses the Halyard.Vocabulary macro. Give TypeName, Vocabulary and Wire a leaf home that depends on nothing in Halyard (for example Halyard.Kernel), so Caps, Fallback and Baseline depend on it instead of on Halyard. Traces confirm Caps -> Halyard runs in 57 sequences, so the moves need the full test suite. (thread th-5d409d5b, done)

## Open questions

- **glossary**: Please draft glossaries for the components with the most code. Read the candidates with get_vocabulary_candidates, keep the real domain concepts, write a one-line definition for each, decide owners and uses/avoid from the cross-component counts, and send them with propose_glossary. (latest, agent: Drafted 30 concepts in three suggestions: the page model (sg-409aa3fc), submits and the shell (sg-5de84e09), and vocabularies and caps (sg-60171c77). Please accept them in that order, because each one extends the `uses` lists of the one before.

- Definitions follow `spec/core.md` and `spec/manifest.md`, which already define most terms.
- Protocol terms are owned by Halyard (Elixir), since the server issues them. The Swift components list them under `uses`.
- The counts cover Elixir and Swift only. The candidate tool returned no terms for Go, so the Go components have no glossary yet.
- I set no `avoid` terms; the counts showed no clear misuse.)
- **suggest**: The model changed and has 15 new findings.

Please propose up to 3 refactors. Call get_refactor_brief, read the code around the top opportunities, and send each as propose_refactor: small, one concern each, with ops on the target, the finding ids it fixes, effort and risk. Pass this thread's id as thread. Do not repeat ideas under rejected_before. Then reply here with a short list. (latest, agent: One proposal: **Give the page types and the catalog their own components** (sg-9f257a59). It cuts Tree -> Halyard and Fallback -> Halyard.

The 15 new findings are all "repeated orchestration" and come from the new Go test traces. Every entry point in them is a test, so I labelled them "test setup" and propose no refactor.

Also waiting: sg-16b8309f, a cleanup of the target. After the regrouping, the rebase left old component names in 109 recorded sequences, which show as "Change ... flow" tasks. Accepting it removes them; it changes no design.)
- **suggest**: No refactor suggestion is pending any more.

Please propose up to 3 refactors. Call get_refactor_brief, read the code around the top opportunities, and send each as propose_refactor: small, one concern each, with ops on the target, the finding ids it fixes, effort and risk. Pass this thread's id as thread. Do not repeat ideas under rejected_before. Then reply here with a short list.

## Tasks

### T1. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Action owned by Halyard. Concept Block owned by Halyard. Concept Catalog owned by Halyard. Concept Class owned by Halyard. Concept Decoration owned by Halyard. Concept Fact owned by Halyard. Concept Frame owned by Halyard. Concept Lens owned by Halyard. Concept Link owned by Halyard. Concept Mark owned by Halyard. Concept Markup owned by Halyard. Concept Outcome owned by Halyard. Concept Outline owned by Halyard. Concept Page owned by Halyard. Concept Position owned by Halyard. Concept Problem owned by Halyard. Concept Region owned by Halyard. Concept Scope owned by Halyard. Concept Shell owned by Halyard. Concept Submit owned by Halyard. Halyard uses: + Baseline, + Caps, + Fallback, + Hub, + Manifest, + Type name, + Vocabulary.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Action: []
    Block: []
    Catalog: []
    Class: []
    Decoration: [decor]
    Fact: []
    Frame: []
    Lens: []
    Link: []
    Mark: []
    Markup: []
    Outcome: []
    Outline: []
    Page: []
    Position: []
    Problem: []
    Region: []
    Scope: []
    Shell: []
    Submit: []
  uses: [Baseline, Caps, Fallback, Hub, Manifest, Type name, Vocabulary]
  avoid: []
  ---
  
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
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T2. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Baseline owned by Halyard.Baseline. Halyard.Baseline uses: + Manifest, + Vocabulary.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Baseline: []
  uses: [Manifest, Vocabulary]
  avoid: []
  ---
  
  **Baseline**: The vocabulary halyard, which every client renders (core 17).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T3. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Caps owned by Halyard.Caps. Halyard.Caps uses: + Baseline, + Manifest, + Type name.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Caps: []
  uses: [Baseline, Manifest, Type name]
  avoid: []
  ---
  
  **Caps**: The type names a client renders, sent as a list or as a token for it (core 18.2).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T4. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Fallback owned by Halyard.Fallback. Halyard.Fallback uses: + Action, + Block, + Caps, + Catalog, + Frame, + Link, + Manifest, + Markup, + Page, + Scope, + Shell, + Type name.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Fallback: []
  uses: [Action, Block, Caps, Catalog, Frame, Link, Manifest, Markup, Page, Scope, Shell, Type name]
  avoid: []
  ---
  
  **Fallback**: The rule by which a server turns an item into an older or a baseline type that the client renders (manifest.md 6).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T5. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Hub owned by Halyard.Hub.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Hub: []
  uses: []
  avoid: []
  ---
  
  **Hub**: What wakes the streams of a topic when something changed.
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T6. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Manifest owned by Halyard.Manifest. Concept Member owned by Halyard.Manifest. Concept Vocabulary owned by Halyard.Manifest. Halyard.Manifest uses: + Baseline, + Fallback, + Type name.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Manifest: []
    Member: []
    Vocabulary: []
  uses: [Baseline, Fallback, Type name]
  avoid: []
  ---
  
  **Manifest**: The JSON document that describes one vocabulary (manifest.md 2).
  
  **Member**: One named, typed prop of a type, or one field of a struct, in a manifest (manifest.md 2.4).
  
  **Vocabulary**: A named set of block types, markup kinds, link kinds and lenses, with the props each one takes.
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T7. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Menu owned by Halyard.Menu. Halyard.Menu uses: + Action, + Block, + Page, + Region, + Scope, + Shell.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Menu: [menu page]
  uses: [Action, Block, Page, Region, Scope, Shell]
  avoid: []
  ---
  
  **Menu**: The page that lists where the user can go, grouped in sections (core 10.6).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T8. Update swift/Sources/HalyardUI/GLOSSARY.md

**Why:** Concept Navigator owned by HalyardUI. HalyardUI uses: + Action, + Block, + Class, + Fact, + Frame, + Lens, + Link, + Mark, + Markup, + Menu, + Outcome, + Page, + Problem, + Region, + Scope, + Shell, + Submit.

**Depends on:** none

**Files:** `swift/Sources/HalyardUI/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `swift/Sources/HalyardUI/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Navigator: []
  uses: [Action, Block, Class, Fact, Frame, Lens, Link, Mark, Markup, Menu, Outcome, Page, Problem, Region, Scope, Shell, Submit]
  avoid: []
  ---
  
  **Navigator**: The screen stack and the regions of one window (core 10.1 and 10.2).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `swift/Sources/HalyardUI/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T9. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Concept Type name owned by Halyard.Kernel.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns:
    Type name: []
  uses: []
  avoid: []
  ---
  
  **Type name**: The name and major version of a block type, markup kind, link kind, lens or decoration, such as halyard-ui.card@2 (core 2.1).
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T10. Update elixir/lib/halyard/GLOSSARY.md

**Why:** Halyard.Tree uses: + Block, + Mark, + Markup, + Page.

**Depends on:** none

**Files:** `elixir/lib/halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `elixir/lib/halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns: {}
  uses: [Block, Mark, Markup, Page]
  avoid: []
  ---
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `elixir/lib/halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T11. Update swift/Sources/Halyard/GLOSSARY.md

**Why:** Halyard uses: + Action, + Block, + Caps, + Catalog, + Class, + Decoration, + Fact, + Fallback, + Frame, + Lens, + Link, + Manifest, + Mark, + Markup, + Menu, + Outcome, + Outline, + Page, + Position, + Problem, + Region, + Scope, + Shell, + Submit, + Type name.

**Depends on:** none

**Files:** `swift/Sources/Halyard/GLOSSARY.md (new)`

**Steps:**

- [ ] Write `swift/Sources/Halyard/GLOSSARY.md` with this content:

  ```markdown
  ---
  owns: {}
  uses: [Action, Block, Caps, Catalog, Class, Decoration, Fact, Fallback, Frame, Lens, Link, Manifest, Mark, Markup, Menu, Outcome, Outline, Page, Position, Problem, Region, Scope, Shell, Submit, Type name]
  avoid: []
  ---
  
  ```

- [ ] Keep the definitions short; they are what reviewers and agents read when naming things in this component.

**Acceptance:**

- [ ] `swift/Sources/Halyard/GLOSSARY.md` matches the content above.
- [ ] Re-extraction reports the same owns, uses and avoid lists.

### T12. Refactor Halyard.Page.Halyard.Action → Halyard.Page.Action

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:142`

**Steps:**

- [ ] Rename `Halyard.Action` to `Action` with `gopls rename`; references in `Halyard.Menu.Entry`, `Halyard.Page.Page`, `Halyard.Resolver`.

**Blast radius (as-is):** Halyard.Menu.Entry; Halyard.Page.Page; Halyard.Resolver

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Action` remain.
- [ ] `cd elixir && mix test` passes.

### T13. Refactor Halyard.Page.Halyard.Block → Halyard.Page.Block

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:9`

**Steps:**

- [ ] Rename `Halyard.Block` to `Block` with `gopls rename`; references in `Halyard.Page.Halyard.Edit`, `Halyard.Page.Halyard.Op`, `Halyard.Page.Page`, `Halyard.Page.Halyard.Patch`, `Halyard.Resolver`, `Halyard.Tree.Node`.

**Blast radius (as-is):** Halyard.Page.Halyard.Edit; Halyard.Page.Halyard.Op; Halyard.Page.Page; Halyard.Page.Halyard.Patch; Halyard.Resolver; Halyard.Tree.Node

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Block` remain.
- [ ] `cd elixir && mix test` passes.

### T14. Refactor Halyard.Page.Halyard.Choice → Halyard.Page.Choice

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:251`

**Steps:**

- [ ] Rename `Halyard.Choice` to `Choice` with `gopls rename`; references in `Halyard.Page.Halyard.Outcome`.

**Blast radius (as-is):** Halyard.Page.Halyard.Outcome

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Choice` remain.
- [ ] `cd elixir && mix test` passes.

### T15. Refactor Halyard.Page.Halyard.Class → Halyard.Page.Class

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:214`

**Steps:**

- [ ] Rename `Halyard.Class` to `Class` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Class` remain.
- [ ] `cd elixir && mix test` passes.

### T16. Refactor Halyard.Page.Halyard.Decoration → Halyard.Page.Decoration

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:1`

**Steps:**

- [ ] Rename `Halyard.Decoration` to `Decoration` with `gopls rename`; references in `Halyard.Page.Halyard.Block`, `Halyard.Page.Halyard.Markup`, `Halyard.Page.Page`.

**Blast radius (as-is):** Halyard.Page.Halyard.Block; Halyard.Page.Halyard.Markup; Halyard.Page.Page

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Decoration` remain.
- [ ] `cd elixir && mix test` passes.

### T17. Refactor Halyard.Page.Halyard.Edit → Halyard.Page.Edit

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:376`

**Steps:**

- [ ] Rename `Halyard.Edit` to `Edit` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Edit` remain.
- [ ] `cd elixir && mix test` passes.

### T18. Refactor Halyard.Page.Halyard.Fact → Halyard.Page.Fact

**Depends on:** none

**Files:** `elixir/lib/halyard/facts.ex:1`

**Steps:**

- [ ] Rename `Halyard.Fact` to `Fact` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Fact` remain.
- [ ] `cd elixir && mix test` passes.

### T19. Refactor Halyard.Page.Halyard.FactsBudgetError → Halyard.Page.FactsBudgetError

**Depends on:** none

**Files:** `elixir/lib/halyard/facts.ex:58`

**Steps:**

- [ ] Rename `Halyard.FactsBudgetError` to `FactsBudgetError` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.FactsBudgetError` remain.
- [ ] `cd elixir && mix test` passes.

### T20. Refactor Halyard.Page.Halyard.Frame → Halyard.Page.Frame

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:394`

**Steps:**

- [ ] Rename `Halyard.Frame` to `Frame` with `gopls rename`; references in `Halyard.Page.Halyard.Outcome`, `Halyard.SSE`.

**Blast radius (as-is):** Halyard.Page.Halyard.Outcome; Halyard.SSE

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Frame` remain.
- [ ] `cd elixir && mix test` passes.

### T21. Refactor Halyard.Page.Halyard.InvalidPage → Halyard.Page.InvalidPage

**Depends on:** none

**Files:** `elixir/lib/halyard/invalid_page.ex:1`

**Steps:**

- [ ] Rename `Halyard.InvalidPage` to `InvalidPage` with `gopls rename`; references in `Halyard.Resolver`.

**Blast radius (as-is):** Halyard.Resolver

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.InvalidPage` remain.
- [ ] `cd elixir && mix test` passes.

### T22. Refactor Halyard.Page.Halyard.Link → Halyard.Page.Link

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:88`

**Steps:**

- [ ] Rename `Halyard.Link` to `Link` with `gopls rename`; references in `Halyard.Page.Page`.

**Blast radius (as-is):** Halyard.Page.Page

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Link` remain.
- [ ] `cd elixir && mix test` passes.

### T23. Refactor Halyard.Page.Halyard.Markup → Halyard.Page.Markup

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:47`

**Steps:**

- [ ] Rename `Halyard.Markup` to `Markup` with `gopls rename`; references in `Halyard.Page.Halyard.Edit`, `Halyard.Page.Halyard.Op`, `Halyard.Page.Page`, `Halyard.Page.Halyard.Patch`, `Halyard.Resolver`, `Halyard.Tree.Node`.

**Blast radius (as-is):** Halyard.Page.Halyard.Edit; Halyard.Page.Halyard.Op; Halyard.Page.Page; Halyard.Page.Halyard.Patch; Halyard.Resolver; Halyard.Tree.Node

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Markup` remain.
- [ ] `cd elixir && mix test` passes.

### T24. Refactor Halyard.Page.Halyard.Op → Halyard.Page.Op

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:354`

**Steps:**

- [ ] Rename `Halyard.Op` to `Op` with `gopls rename`; references in `Halyard.Page.Halyard.Edit`.

**Blast radius (as-is):** Halyard.Page.Halyard.Edit

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Op` remain.
- [ ] `cd elixir && mix test` passes.

### T25. Refactor Halyard.Page.Halyard.Outcome → Halyard.Page.Outcome

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:458`

**Steps:**

- [ ] Rename `Halyard.Outcome` to `Outcome` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Outcome` remain.
- [ ] `cd elixir && mix test` passes.

### T26. Refactor Halyard.Page.Halyard.Patch → Halyard.Page.Patch

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:338`

**Steps:**

- [ ] Rename `Halyard.Patch` to `Patch` with `gopls rename`; references in `Halyard.Page.Halyard.Frame`.

**Blast radius (as-is):** Halyard.Page.Halyard.Frame

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Patch` remain.
- [ ] `cd elixir && mix test` passes.

### T27. Refactor Halyard.Page.Halyard.Problem → Halyard.Page.Problem

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:233`

**Steps:**

- [ ] Rename `Halyard.Problem` to `Problem` with `gopls rename`; references in `Halyard.Page.Halyard.Frame`, `Halyard.Page.Halyard.Outcome`, `Halyard.Page.Page`.

**Blast radius (as-is):** Halyard.Page.Halyard.Frame; Halyard.Page.Halyard.Outcome; Halyard.Page.Page

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Problem` remain.
- [ ] `cd elixir && mix test` passes.

### T28. Refactor Halyard.Page.Halyard.Region → Halyard.Page.Region

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:265`

**Steps:**

- [ ] Rename `Halyard.Region` to `Region` with `gopls rename`; references in `Halyard.Page.Page`, `Halyard.Page.Halyard.Shell`.

**Blast radius (as-is):** Halyard.Page.Page; Halyard.Page.Halyard.Shell

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Region` remain.
- [ ] `cd elixir && mix test` passes.

### T29. Refactor Halyard.Page.Halyard.Scope → Halyard.Page.Scope

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:121`

**Steps:**

- [ ] Rename `Halyard.Scope` to `Scope` with `gopls rename`; references in `Halyard.Page.Halyard.Action`.

**Blast radius (as-is):** Halyard.Page.Halyard.Action

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Scope` remain.
- [ ] `cd elixir && mix test` passes.

### T30. Refactor Halyard.Page.Halyard.Shell → Halyard.Page.Shell

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:532`

**Steps:**

- [ ] Rename `Halyard.Shell` to `Shell` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Shell` remain.
- [ ] `cd elixir && mix test` passes.

### T31. Refactor Halyard.Page.Halyard.Submit → Halyard.Page.Submit

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:422`

**Steps:**

- [ ] Rename `Halyard.Submit` to `Submit` with `gopls rename`.

**Acceptance:**

- [ ] No references to `Halyard.Page.Halyard.Submit` remain.
- [ ] `cd elixir && mix test` passes.

### T32. Change vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings flow

**Depends on:** none

**Files:** `elixir/lib/halyard/manifest.ex:117`, `elixir/lib/halyard/types.ex:283`

**Steps:**

- [ ] Add call `test → Halyard.Halyard.Page.from_map/1` first.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Page.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Block.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Block.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Link.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Link.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Action.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Scope.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Problem.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Problem.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.read/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Fact.read/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.build/1`.
- [ ] Add call `Halyard → Halyard.Baseline.Halyard.Baseline.manifest/0` after `Halyard.Marks.ids/1`.
- [ ] Add call `Halyard → Manifest.Halyard.Manifest.struct_owner/2` after `Halyard.Baseline.manifest/0`.
- [ ] Add call `Halyard → Manifest.Halyard.Manifest.Decoder.decode_struct/3` after `Halyard.Manifest.struct_owner/2`.
- [ ] Add call `Manifest → Halyard.JSON.Encoder.Halyard.Fact.encode/2` after `Halyard.Manifest.Decoder.decode_struct/3`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode_json/3` after `JSON.Encoder.Halyard.Fact.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.TypeName.parse/1` after `Halyard.TypeName.same?/2`.
- [ ] Remove call `test → Page.Halyard.Page.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Block.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Link.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Problem.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.read/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard → Page.Halyard.Facts.facts/1`.
- [ ] Remove call `Page → Halyard.Baseline.Halyard.Baseline.manifest/0`.
- [ ] Remove call `Page → Manifest.Halyard.Manifest.struct_owner/2`.
- [ ] Remove call `Page → Manifest.Halyard.Manifest.Decoder.decode_struct/3`.
- [ ] Remove call `Manifest → Page.JSON.Encoder.Halyard.Fact.encode/2`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode_json/3`.
- [ ] Remove call `Page → Halyard.Halyard.Notice.clean_text/2`.
- [ ] Remove call `Page → Manifest.Halyard.Manifest.Decoder.decode_struct/3`.
- [ ] Remove call `Manifest → Page.JSON.Encoder.Halyard.Fact.encode/2`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode_json/3`.
- [ ] Remove call `Page → Halyard.Halyard.Notice.clean_text/2`.
- [ ] Remove call `Manifest → Halyard.Kernel.Halyard.Wire.escape/1`.
- [ ] Remove call `Halyard → Page.Halyard.Link.name/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.TypeName.parse/1`.
- [ ] Reorder calls in `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` to: 1. Halyard.Halyard.Page.from_map/1, 2. Halyard.Kernel.Halyard.Wire.decode/4, 3. Halyard.Halyard.Block.from_map/1, 4. Halyard.Kernel.Halyard.Wire.decode/4, 5. Halyard.Halyard.Link.from_map/1, 6. Halyard.Kernel.Halyard.Wire.decode/4, 7. Halyard.Halyard.Action.from_map/1, 8. Halyard.Kernel.Halyard.Wire.decode/4, 9. Halyard.Halyard.Scope.from_map/1, 10. Halyard.Kernel.Halyard.Wire.decode/4, 11. Halyard.Halyard.Problem.from_map/1, 12. Halyard.Kernel.Halyard.Wire.decode/4, 13. Halyard.Halyard.Fact.read/1, 14. Halyard.Kernel.Halyard.Wire.decode/4, 15. Halyard.Halyard.Outline.render/1, 16. Halyard.Tree.Halyard.Tree.build/1, 17. Halyard.Halyard.Marks.ids/1, 18. Halyard.Baseline.Halyard.Baseline.manifest/0, 19. Manifest.Halyard.Manifest.struct_owner/2, 20. Manifest.Halyard.Manifest.Decoder.decode_struct/3, 21. Halyard.JSON.Encoder.Halyard.Fact.encode/2, 22. Halyard.Kernel.Halyard.Wire.encode_json/3, 23. Halyard.Kernel.Halyard.Wire.escape/1, 24. Halyard.Baseline.Halyard.Baseline.InputV1.type_name/0, 25. Halyard.Kernel.Halyard.TypeName.same?/2, 26. Halyard.Baseline.Halyard.Baseline.EntryV1.type_name/0, 27. Halyard.Kernel.Halyard.TypeName.same?/2, 28. Halyard.Baseline.Halyard.Baseline.EntryV1.decode/1, 29. Manifest.Halyard.Manifest.Values.decode/5, 30. Halyard.Kernel.Halyard.Wire.escape/1, 31. Halyard.Kernel.Halyard.TypeName.name?/1, 32. Halyard.Kernel.Halyard.Wire.escape/1, 33. Halyard.Baseline.Halyard.Baseline.InputV1.type_name/0, 34. Halyard.Kernel.Halyard.TypeName.same?/2, 35. Halyard.Baseline.Halyard.Baseline.EntryV1.type_name/0, 36. Halyard.Kernel.Halyard.TypeName.same?/2, 37. Halyard.Baseline.Halyard.Baseline.EntryV1.decode/1, 38. Manifest.Halyard.Manifest.Values.decode/5, 39. Halyard.Kernel.Halyard.Wire.escape/1, 40. Halyard.Kernel.Halyard.TypeName.name?/1, 41. Halyard.Kernel.Halyard.Wire.escape/1, 42. Halyard.Baseline.Halyard.Baseline.RelatedV1.type_name/0, 43. Halyard.Kernel.Halyard.TypeName.same?/2, 44. Halyard.Kernel.Halyard.TypeName.parse/1.

**Acceptance:**

- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Link.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Problem.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Halyard.Marks.ids/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Baseline.Halyard.Baseline.manifest/0`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Manifest.Halyard.Manifest.struct_owner/2`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Manifest.Halyard.Manifest.Decoder.decode_struct/3`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.JSON.Encoder.Halyard.Fact.encode/2`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Kernel.Halyard.Wire.encode_json/3`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace contains span `Halyard.Kernel.Halyard.TypeName.parse/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Link.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Problem.from_map/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Marks.ids/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Facts.facts/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Baseline.Halyard.Baseline.manifest/0`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Manifest.Halyard.Manifest.struct_owner/2`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Manifest.Halyard.Manifest.Decoder.decode_struct/3`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.JSON.Encoder.Halyard.Fact.encode/2`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Kernel.Halyard.Wire.encode_json/3`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Halyard.Notice.clean_text/2`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Kernel.Halyard.Wire.escape/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Page.Halyard.Link.name/1`.
- [ ] The `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace no longer contains `Halyard.Kernel.Halyard.TypeName.parse/1`.
- [ ] Span order in the `vectors-facts-16-outline-the-outline-prints-facts-after-links-and-before-warnings` trace matches the target.

### T33. Change vectors-facts-22-diff-removed-facts-are-a-page flow

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:283`

**Steps:**

- [ ] Add call `test → Halyard.Halyard.Page.from_map/1` first.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Page.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Block.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Block.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Action.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Scope.from_map/1`.
- [ ] Add call `test → Halyard.Halyard.Page.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Page.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Block.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Block.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Action.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Scope.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.read/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Fact.read/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Frames.diff/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Action.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.legacy_submit/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.to_map/1` after `Halyard.Action.legacy_submit/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Scope.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Fact.to_map/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Action.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.legacy_submit/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.to_map/1` after `Halyard.Action.legacy_submit/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Scope.to_map/1`.
- [ ] Remove call `test → Page.Halyard.Page.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Block.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `test → Page.Halyard.Page.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Block.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.read/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard → Page.Halyard.Page.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.legacy_submit/1`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard → Page.Halyard.Page.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.legacy_submit/1`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.

**Acceptance:**

- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace contains span `Halyard.Halyard.Fact.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Page.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-22-diff-removed-facts-are-a-page` trace no longer contains `Page.Halyard.Fact.to_map/1`.

### T34. Change vectors-facts-25-diff-an-actions-change-is-a-page flow

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:283`

**Steps:**

- [ ] Add call `test → Halyard.Halyard.Page.from_map/1` first.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Page.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Block.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Block.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Action.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Scope.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.read/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Fact.read/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Frames.diff/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Action.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.legacy_submit/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.to_map/1` after `Halyard.Action.legacy_submit/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Scope.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Fact.to_map/1`.
- [ ] Remove call `test → Page.Halyard.Page.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Block.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.read/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard → Page.Halyard.Page.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.legacy_submit/1`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.

**Acceptance:**

- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace contains span `Halyard.Halyard.Fact.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Page.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-25-diff-an-actions-change-is-a-page` trace no longer contains `Page.Halyard.Fact.to_map/1`.

### T35. Change vectors-facts-26-diff-a-subject-change-is-a-page flow

**Depends on:** none

**Files:** `elixir/lib/halyard/types.ex:283`

**Steps:**

- [ ] Add call `test → Halyard.Halyard.Page.from_map/1` first.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Page.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Block.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Block.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Action.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.from_map/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Scope.from_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.read/1` after `Halyard.Wire.decode/4`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.decode/4` after `Halyard.Fact.read/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Frames.diff/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Action.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Action.legacy_submit/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Scope.to_map/1` after `Halyard.Action.legacy_submit/1`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Scope.to_map/1`.
- [ ] Add call `Halyard.Kernel → Halyard.Halyard.Fact.to_map/1` after `Halyard.Wire.encode/2`.
- [ ] Add call `Halyard → Halyard.Kernel.Halyard.Wire.encode/2` after `Halyard.Fact.to_map/1`.
- [ ] Remove call `test → Page.Halyard.Page.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Block.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.from_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.read/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] Remove call `Halyard → Page.Halyard.Page.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Action.legacy_submit/1`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Scope.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] Remove call `Halyard.Kernel → Page.Halyard.Fact.to_map/1`.
- [ ] Remove call `Page → Halyard.Kernel.Halyard.Wire.encode/2`.

**Acceptance:**

- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace contains span `Halyard.Halyard.Fact.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Page.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.decode/4`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Block.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Action.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Scope.from_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Fact.read/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Page.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Halyard.Kernel.Halyard.Wire.encode/2`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Action.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Action.legacy_submit/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Scope.to_map/1`.
- [ ] The `vectors-facts-26-diff-a-subject-change-is-a-page` trace no longer contains `Page.Halyard.Fact.to_map/1`.

### T36. Change vectors-scale-20000-sibling-sections flow

**Depends on:** none

**Steps:**

- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.validate/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Markup.empty?/1` after `Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Markup.empty?/1`.

**Acceptance:**

- [ ] The `vectors-scale-20000-sibling-sections` trace contains span `Halyard.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-20000-sibling-sections` trace contains span `Halyard.Halyard.Markup.empty?/1`.
- [ ] The `vectors-scale-20000-sibling-sections` trace no longer contains `Page.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-20000-sibling-sections` trace no longer contains `Page.Halyard.Markup.empty?/1`.

### T37. Change vectors-scale-400-sections-of-100-entries flow

**Depends on:** none

**Steps:**

- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.validate/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Markup.empty?/1` after `Halyard.Marks.ids/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.build/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Markup.empty?/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.

**Acceptance:**

- [ ] The `vectors-scale-400-sections-of-100-entries` trace contains span `Halyard.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-400-sections-of-100-entries` trace contains span `Halyard.Halyard.Markup.empty?/1`.
- [ ] The `vectors-scale-400-sections-of-100-entries` trace no longer contains `Page.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-400-sections-of-100-entries` trace no longer contains `Page.Halyard.Markup.empty?/1`.

### T38. Change vectors-scale-an-edit-of-4999-moves flow

**Depends on:** none

**Steps:**

- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.build/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Markup.empty?/1` after `Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Markup.empty?/1`.

**Acceptance:**

- [ ] The `vectors-scale-an-edit-of-4999-moves` trace contains span `Halyard.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-an-edit-of-4999-moves` trace contains span `Halyard.Halyard.Markup.empty?/1`.
- [ ] The `vectors-scale-an-edit-of-4999-moves` trace no longer contains `Page.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-an-edit-of-4999-moves` trace no longer contains `Page.Halyard.Markup.empty?/1`.

### T39. Change vectors-scale-one-section-of-40000-entries flow

**Depends on:** none

**Steps:**

- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.validate/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Markup.empty?/1` after `Halyard.Marks.ids/1`.
- [ ] Add call `Halyard.Tree → Halyard.Halyard.Marks.ids/1` after `Halyard.Tree.build/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Markup.empty?/1`.
- [ ] Remove call `Halyard.Tree → Page.Halyard.Marks.ids/1`.

**Acceptance:**

- [ ] The `vectors-scale-one-section-of-40000-entries` trace contains span `Halyard.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-one-section-of-40000-entries` trace contains span `Halyard.Halyard.Markup.empty?/1`.
- [ ] The `vectors-scale-one-section-of-40000-entries` trace no longer contains `Page.Halyard.Marks.ids/1`.
- [ ] The `vectors-scale-one-section-of-40000-entries` trace no longer contains `Page.Halyard.Markup.empty?/1`.

## Verification

After the last task, run `archplan verify arch/target.archmodel.json`. It re-extracts the model from the code and must report zero remaining differences.
