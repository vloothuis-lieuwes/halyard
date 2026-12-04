import { validPath } from "./nav.js";
import { MAX_PATH } from "./query.js";
import { escape } from "./resolver.js";
import type { Choice, Page } from "./types.js";

/** The caps name of a client that uploads files for `file` inputs (spec 6.5.2, 11.1). */
export const UPLOAD_CAP = "upload@1";

/** The header an upload carries, with the value `1` (spec 11.1). */
export const UPLOAD_HEADER = "Halyard-Upload";

/** The multipart part that holds the file (spec 11.1). */
export const UPLOAD_PART = "file";

/**
 * The path a relation input with `source` fetches for the typed text (spec
 * 6.5.2): `source` with the query `q=text` added as a query form adds it.
 * Null when `source` is not a path a client may follow, holds `#`, or the
 * result is longer than 2048 bytes; the client then treats the input as
 * `text`.
 */
export function relationPath(source: string | undefined, text: string): string | null {
  if (!source || !validPath(source) || source.includes("#") || !isWellFormed(text)) return null;
  if (text === "") return new TextEncoder().encode(source).length <= MAX_PATH ? source : null;
  if (source.length + text.length + 3 > MAX_PATH) return null;
  const out = source + (source.includes("?") ? "&" : "?") + "q=" + escape(text);
  return new TextEncoder().encode(out).length <= MAX_PATH ? out : null;
}

function isWellFormed(s: string): boolean {
  return !/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(s);
}

/** The choices a relation input offers from its source page: each block's id as value, its label (default the id) as text (spec 6.5.2). */
export function relationChoices(page: Page): Choice[] {
  return page.blocks.map((b) => ({ value: b.id, label: b.label || b.id }));
}
