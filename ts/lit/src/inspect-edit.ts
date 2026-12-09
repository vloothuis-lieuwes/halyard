/**
 * Edit mode for the inspect toolbar (spec/design/inspector-edit.md). Import
 * it with the toolbar to let a developer change a picked item's label,
 * type, props and decorations, and the page's lens, and see the client
 * draw them. Edits stay in this tab: a page with edits sends no submit and
 * no upload, and a reload removes them.
 *
 * ```ts
 * if (import.meta.env.DEV) import("@sourcehaven/halyard-lit/inspect-edit");
 * ```
 */
import { EDITOR_STYLE, panelEditor } from "./editor.js";
import { inspectOverlay, type InspectEditor } from "./overlay.js";

export { inspectOverlay };

/** The edit mode this module adds to the toolbar. */
export const inspectEditor: InspectEditor = { panel: panelEditor, style: EDITOR_STYLE };

if (typeof document !== "undefined") {
  if (document.body) inspectOverlay().useEditor(inspectEditor);
  else addEventListener("DOMContentLoaded", () => inspectOverlay().useEditor(inspectEditor), { once: true });
}
