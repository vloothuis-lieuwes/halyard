# Design: regions

Status: accepted (2026-12-04). It records the design review of
`spec/notes/regions.md` against the action kinds of core 6.1, and the
decisions taken with it. The rules are in `spec/core.md` 6.1, 10, 10.2, 11,
15 and 18, and in `manifest.md` 2. The threat model is in
`side-bulk-upload.md` section 6, rows T12 to T14 and T20.

## 1. Summary

Regions replace the side page of core 2.1. A page or the shell declares
`regions`: places beside the current screen where the client shows live
pages. Core gives every region the same rules for streams, safety, opening
and fallback. A region type, a vocabulary type like a lens, says what a
region is for, how it looks and what navigation from it does. An action of
kind `open` may carry `region` to open its page there.

## 2. Review findings

Each finding names the gap in the note and the rule the spec now has.

| # | Gap | Decision |
|---|---|---|
| R1 | An `open` with a `form` is a query form (6.5.1). The note did not say whether it may carry `region`. | It may. The client builds the path as 6.5.1 says, then opens it in the region. |
| R2 | The note gave `dismiss` and `until` no effect in a region. A Save that closes an inspector form then needs a `to`. | A dismiss in a region, of an action or an outcome, closes the top page of the region stack, as the client's close control does. `until` has no effect. A `to` then follows the region type's navigation rule. |
| R3 | The note did not say whether a push from a region keeps the action's `intent`. | A region type that pushes opens `to` by `intent`, as 10.1 step 2 says, so an Edit with intent `task` stays a task. A region type that resets ignores `intent`. |
| R4 | 10.1 applies a late outcome's navigation only while its screen is current. The note had no such rule for regions. | An outcome's navigation and `focus` apply only while the region page the submit came from is still the top of its region stack. |
| R5 | The note did not say what a client does with a bad entry. | The client drops an entry with a bad id, a duplicate id, a bad path or props that do not decode, and uses at most the first 32 entries. It reports each to developers. A library's validation refuses such a page. |
| R6 | An entry whose props change but whose id, type and path stay the same. | It keeps its region stack and takes the new props. |
| R7 | A region with a declared path shows that page when its stack is empty. Closing it would show it again. | The client need not offer to close a region that shows only its declared page. |
| R8 | Opening a page in a region can replace a region page with unsaved edits. | The client asks the user first, as before navigation (10.2.5). |
| R9 | The catalog, the manifest maps and the type fallback did not know region types. | The catalog gains kind `region`, the manifest gains the map `regions`, and region types may have a `fallback` like blocks. `side` is no longer a reserved cap name. |
| R10 | Selection (note 8.1). | A client MAY mark the block whose action filled a region as selected while the page that action opened is in the region. No wire change. |
| R11 | Names (note 8.2). | `sidebar@1`, `flyout@1` and `inspector@1`, defined in `halyard-components`. |

## 3. Rejected

- A core cap for regions. A client that lists a region type handles
  regions, and a client without it opens `to` as a screen.
- An outcome that opens a region. Only the user's own activation fills a
  region (threat T13).
- Navigation rules in core. The stack is a hint (10.1), so the region type
  can choose.

## 4. Changes

- Spec: `core.md` 6.1, 10, 10.2, 11, 14, 15, 18; `manifest.md` 2, 3, 6;
  schemas, vectors `regions.json` and `caps-fallback.json`.
- Go: `Region`, `Page.Regions`, `Shell.Regions`, `Action.Region`;
  `RegionsOf`, `RegionNavigate` and `RegionTracker`; the type fallback and
  validation of region entries; the TUI draws each region with its own
  region stack.
- TypeScript: the same types; `regionsOf`, `regionNavigate` and
  `RegionTracker`; the Lit app draws regions.
- Elixir: `Halyard.Region`, struct fields, `Halyard.Regions`, the type
  fallback and validation.
- Swift: `Region`, `regionsOf`, `regionNavigate`; the `Navigator` keeps
  region stacks; `HalyardApp` draws regions.
