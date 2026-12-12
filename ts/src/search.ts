import { validPath } from "./nav.js";
import type { Resolver } from "./resolver.js";
import type { Shell } from "./types.js";
import { relationPath } from "./upload.js";

/** The most results a client shows from a search page (spec 10.5). */
export const MAX_SEARCH_RESULTS = 20;

/** The pause in typing a client waits for before it searches (spec 10.5). */
export const SEARCH_DEBOUNCE_MS = 200;

/** One item a search page offers (spec 10.5). */
export interface SearchResult {
  path: string;
  label: string;
  detail?: string;
}

/**
 * The path a client fetches to search items for the typed text (spec
 * 10.5): the shell's `search` with the text, trimmed of ASCII white
 * space, as query `q`. Null
 * when the shell has no usable search path, the trimmed text is empty, or
 * the path is longer than 2048 bytes.
 */
export function searchPath(shell: Shell | null | undefined, text: string): string | null {
  const t = text.replace(/^[\t\n\f\r ]+|[\t\n\f\r ]+$/g, "");
  if (!shell?.search || typeof shell.search !== "string" || !t) return null;
  return relationPath(shell.search, t);
}

/**
 * The results of a search page, in block order, at most
 * MAX_SEARCH_RESULTS (spec 10.5). A block gives the filled `to` of its
 * first block action of kind `open` whose filled `to` is a path a client
 * may follow; a block without one gives no result.
 */
export function searchResults(r: Resolver): SearchResult[] {
  const out: SearchResult[] = [];
  for (const b of r.page.blocks) {
    if (out.length === MAX_SEARCH_RESULTS) break;
    // A block without a label gives no result: ids are never shown (spec 3).
    if (!b.label) continue;
    for (const a of r.blockActions(b.id)) {
      if (a.kind !== "open" || a.scope.level !== "block") continue;
      const to = r.fill(a, b.id);
      if (to === null || !validPath(to)) continue;
      const res: SearchResult = { path: to, label: b.label };
      const text = b.type === "halyard.entry@1" ? (b.props as Record<string, unknown> | undefined)?.text : undefined;
      if (typeof text === "string" && text) res.detail = text;
      out.push(res);
      break;
    }
  }
  return out;
}
