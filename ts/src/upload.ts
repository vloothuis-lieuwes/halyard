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

/** The choices a relation input offers from its source page: each labelled block's id as value, its label as text (spec 6.5.2). A block without a label is not offered (spec 3). */
export function relationChoices(page: Page): Choice[] {
  return page.blocks.flatMap((b) => (b.label ? [{ value: b.id, label: b.label }] : []));
}

/** A create control of a relation input: its label and the path it opens (spec 6.5.2). */
export interface CreateEntry {
  label: string;
  path: string;
}

/**
 * The create controls of a relation input for the search text (spec 6.5.2):
 * each entry's `to` with the text as `q`, built as for `source`. Entries
 * with an empty label or a path the client may not follow are left out.
 */
export function createEntries(create: readonly { label: string; to: string }[], text: string): CreateEntry[] {
  const out: CreateEntry[] = [];
  for (const c of create) {
    const path = c.label ? relationPath(c.to, text) : null;
    if (path !== null) out.push({ label: c.label, path });
  }
  return out;
}

/** A suggestion entry of a Markdown input (spec 6.5.2). */
export interface SuggestEntry {
  trigger: string;
  source: string;
}

/** The entries of a Markdown input's `suggest` a client uses (spec 6.5.2): an ASCII punctuation trigger, once, and a usable source. */
export function suggestEntries(suggest: readonly SuggestEntry[]): SuggestEntry[] {
  const out: SuggestEntry[] = [];
  for (const e of suggest) {
    if (!/^[!-/:-@[-`{-~]$/.test(e.trigger) || out.some((o) => o.trigger === e.trigger)) continue;
    if (relationPath(e.source, "") === null) continue;
    out.push({ trigger: e.trigger, source: e.source });
  }
  return out;
}

/** The longest query after a trigger (spec 6.5.2), in code points. */
export const MAX_SUGGEST_QUERY = 64;

/** The longest `insert` of a suggestion (spec 6.5.2), in code points. */
export const MAX_SUGGEST_INSERT = 1024;

/** The query before the caret: its entry's trigger, the query, and the code point index of the trigger. */
export interface SuggestQuery {
  trigger: string;
  query: string;
  start: number;
}

const SUGGEST_SPACE = new Set([" ", "\t", "\n", "\r"]);

/**
 * The query before the caret (spec 6.5.2), or null. `caret` counts code
 * points. entries are the ones {@link suggestEntries} keeps.
 */
export function suggestQuery(entries: readonly SuggestEntry[], text: string, caret: number): SuggestQuery | null {
  const cps = Array.from(text);
  if (caret < 1 || caret > cps.length) return null;
  // The word before the caret starts at i; the trigger is its first character.
  let i = caret;
  while (i > 0 && !SUGGEST_SPACE.has(cps[i - 1]!)) {
    i--;
    if (caret - i > MAX_SUGGEST_QUERY + 1) return null;
  }
  if (i === caret) return null;
  const e = entries.find((x) => x.trigger === cps[i]);
  return e ? { trigger: e.trigger, query: cps.slice(i + 1, caret).join(""), start: i } : null;
}

/** A suggestion: the block id, its label, and the text a pick inserts (spec 6.5.2). */
export interface SuggestChoice {
  value: string;
  label: string;
  insert: string;
}

/** The choices of a suggestion page (spec 6.5.2): blocks whose props hold a string `insert`, without control characters, of 1 to 1024 code points. */
export function suggestChoices(page: Page): SuggestChoice[] {
  const out: SuggestChoice[] = [];
  for (const b of page.blocks) {
    const raw = (b.props as Record<string, unknown> | undefined)?.insert;
    if (typeof raw !== "string") continue;
    const insert = raw.replace(/[\u0000-\u001f\u007f-\u009f]/g, "");
    const n = Array.from(insert).length;
    if (n === 0 || n > MAX_SUGGEST_INSERT || !b.label) continue;
    out.push({ value: b.id, label: b.label, insert });
  }
  return out;
}
