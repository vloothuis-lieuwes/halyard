import type { Action, Block } from "./types.js";

/** How many entries of a block's `marks` a client reads (spec 3.1). */
export const MAX_MARKS = 256;
/** The longest mark label, in code points (spec 3.1). */
export const MAX_MARK_LABEL = 256;
/** The longest quote, in code points (spec 6.4). */
export const MAX_QUOTE = 1000;
/** The longest prefix or suffix of a quote, in code points (spec 6.4). */
export const MAX_CONTEXT = 32;

/** A passage of a block's text that a client keeps (spec 3.1). Offsets are code points of the `text` prop. */
export interface Mark {
  id: string;
  start: number;
  end: number;
  label: string;
  class?: string;
}

/** Counts the code points of s. A lone surrogate counts as one. */
export function codePoints(s: string): number {
  let n = 0;
  for (const _ of s) n++;
  return n;
}

/** Returns code points start up to end of s. */
export function codePointSlice(s: string, start: number, end: number): string {
  return Array.from(s).slice(start, end).join("");
}

function integer(v: unknown): v is number {
  return typeof v === "number" && Number.isInteger(v) && Math.abs(v) <= 2 ** 53;
}

/**
 * Returns the marks a client keeps for block b, in order (spec 3.1): only
 * the first 256 entries, each an object with a non-empty string id,
 * integer offsets inside the block's `text` prop with end after start, a
 * label of 1 to 256 code points and a string class if any. Empty when the
 * `text` prop is absent or not a string, or `marks` is not a list.
 */
export function marks(b: Block): Mark[] {
  const text = b.props?.["text"];
  const list: unknown = b.marks;
  if (typeof text !== "string" || !Array.isArray(list)) return [];
  const n = codePoints(text);
  const out: Mark[] = [];
  for (const e of list.slice(0, MAX_MARKS)) {
    if (typeof e !== "object" || e === null || Array.isArray(e)) continue;
    const m = e as Record<string, unknown>;
    const { id, start, end, label } = m;
    const cls = m["class"];
    if (typeof id !== "string" || id === "" || !integer(start) || !integer(end)) continue;
    if (typeof label !== "string" || (cls !== undefined && typeof cls !== "string")) continue;
    const l = codePoints(label);
    if (start < 0 || end <= start || end > n || l < 1 || l > MAX_MARK_LABEL) continue;
    out.push(cls === undefined ? { id, start, end, label } : { id, start, end, label, class: cls });
  }
  return out;
}

/** The ids of b's marks that count for duplicate_id: every entry's non-empty string id, kept or not (spec 3.1, 12). */
export function markIds(b: Block): string[] {
  const list: unknown = b.marks;
  if (!Array.isArray(list)) return [];
  const out: string[] = [];
  for (const e of list) {
    const id = typeof e === "object" && e !== null ? (e as Record<string, unknown>)["id"] : undefined;
    if (typeof id === "string" && id !== "") out.push(id);
  }
  return out;
}

/** Reports whether a is a quote gesture action (spec 6.4). */
export function isQuote(a: Action): boolean {
  return a.scope.level === "gesture" && a.scope.gesture === "quote";
}

/**
 * Checks the values of a quote submit (spec 6.4): none at all, or a string
 * quote of 1 to 1000 code points with string prefix and suffix of at most
 * 32. Other names are the type's to define. Returns the JSON pointer of the
 * first bad value, or "".
 */
export function quoteProblem(values: Record<string, unknown> | undefined): string {
  if (!values || Object.keys(values).length === 0) return "";
  const q = values["quote"];
  if (typeof q !== "string" || codePoints(q) < 1 || codePoints(q) > MAX_QUOTE) return "/values/quote";
  for (const name of ["prefix", "suffix"]) {
    if (!Object.hasOwn(values, name)) continue;
    const v = values[name];
    if (typeof v !== "string" || codePoints(v) > MAX_CONTEXT) return "/values/" + name;
  }
  return "";
}

/** The text selection values a quote submit sends (spec 6.4). */
export type QuoteValues = {
  quote: string;
  prefix: string;
  suffix: string;
};

/**
 * Builds the values of a quote submit from a block's displayed text and
 * the selected range in it, as UTF-16 offsets (spec 6.4). White space at
 * either end of the selection is left out. Returns null when the trimmed
 * selection is empty or longer than 1000 code points.
 */
export function quoteValues(text: string, from: number, to: number): QuoteValues | null {
  let a = Math.max(0, Math.min(from, to));
  let b = Math.min(text.length, Math.max(from, to));
  while (a < b && /\s/.test(text[a]!)) a++;
  while (b > a && /\s/.test(text[b - 1]!)) b--;
  const quote = text.slice(a, b);
  const n = codePoints(quote);
  if (n < 1 || n > MAX_QUOTE) return null;
  const before = Array.from(text.slice(0, a));
  const after = Array.from(text.slice(b));
  return {
    quote,
    prefix: before.slice(Math.max(0, before.length - MAX_CONTEXT)).join(""),
    suffix: after.slice(0, MAX_CONTEXT).join(""),
  };
}

/** A run of text and the marks that cover it, in mark order (spec 3.1). */
export interface MarkSegment {
  text: string;
  marks: Mark[];
}

/**
 * Splits text at every boundary of the kept marks, so a renderer can draw
 * each run with the marks that cover it, in mark order. The text of the
 * runs joins back to text. One sweep over the sorted boundaries: the work
 * grows with the text plus the runs times the marks that cover each.
 */
export function markSegments(text: string, kept: readonly Mark[]): MarkSegment[] {
  const cps = Array.from(text);
  const n = cps.length;
  // Events at each offset: marks that start and marks that end there.
  const starts = new Map<number, number[]>();
  const ends = new Map<number, number[]>();
  const push = (m: Map<number, number[]>, at: number, i: number): void => {
    const list = m.get(at);
    if (list) list.push(i);
    else m.set(at, [i]);
  };
  kept.forEach((m, i) => {
    const s = Math.min(m.start, n);
    const e = Math.min(m.end, n);
    if (e <= s) return;
    push(starts, s, i);
    push(ends, e, i);
  });
  const cuts = [...new Set([0, n, ...starts.keys(), ...ends.keys()])].sort((x, y) => x - y);
  const active = new Set<number>();
  const out: MarkSegment[] = [];
  for (let c = 0; c + 1 < cuts.length; c++) {
    const at = cuts[c]!;
    for (const i of ends.get(at) ?? []) active.delete(i);
    for (const i of starts.get(at) ?? []) active.add(i);
    const next = cuts[c + 1]!;
    out.push({ text: cps.slice(at, next).join(""), marks: [...active].sort((x, y) => x - y).map((i) => kept[i]!) });
  }
  return out;
}
