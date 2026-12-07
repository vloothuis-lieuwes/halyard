import type { InputV1 } from "./baseline.gen.js";
import type { Action } from "./types.js";

/** The longest path in bytes a client opens or a server accepts (spec 6.5.1, 11). */
export const MAX_PATH = 2048;

/** Milliseconds a query form waits after the last key before it opens its path (spec 6.5.1). */
export const QUERY_DEBOUNCE_MS = 250;

/**
 * The intent a query form opens path with from the page at from (spec
 * 6.5.1): `replace` when only the query changes, so the screen updates in
 * place, and otherwise the action's own intent.
 */
export function queryIntent(a: Action, from: string, path: string): string | undefined {
  const base = (p: string): string => p.split("?")[0]!;
  return base(path) === base(from) ? "replace" : a.intent;
}

const APP_INPUT = /^[a-z][a-z0-9-]*\.[a-z][a-z0-9-]*$/;

/**
 * Whether type is an app input type (spec 6.5): `vocab.name`, where the
 * vocabulary is not `halyard`. A client draws one with an app control, or
 * else as `text`.
 */
export function appInputType(type: string): boolean {
  return APP_INPUT.test(type) && !type.startsWith("halyard.");
}

/** The result of {@link Resolver.query}. */
export type QueryResult =
  | { ok: true; path: string }
  | { ok: false; reason: "not_offered" | "required" | "too_long" };

/** The result of {@link Resolver.formValues}. */
export type FormValuesResult =
  | { ok: true; values: Record<string, unknown> }
  | { ok: false; reason: "not_offered" | "required" };

/**
 * The submit of one kept change of an autosave action (spec 6.5.4): the
 * changed values and their preconditions; or why nothing is sent.
 * `unchanged`: every value equals the input's value on the page.
 */
export type ChangeResult =
  | { ok: true; values: Record<string, unknown>; preconditions: Record<string, string> }
  | { ok: false; reason: "not_offered" | "required" | "unchanged" };

const LONE_SURROGATE = /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/;

function wellFormed(s: string): boolean {
  return !LONE_SURROGATE.test(s);
}

/**
 * Returns the values an input gives, or null when v has the wrong shape for
 * the input type (spec 6.5.1).
 */
export function queryValues(type: string, v: unknown): string[] | null {
  if (v === undefined || v === null) return [];
  if (type === "boolean") {
    if (typeof v !== "boolean") return null;
    return v ? ["true"] : [];
  }
  if (type === "multichoice") {
    if (!Array.isArray(v) || !v.every((x) => typeof x === "string" && wellFormed(x))) return null;
    return (v as string[]).filter((x) => x !== "");
  }
  if (typeof v !== "string" || !wellFormed(v)) return null;
  return v === "" ? [] : [v];
}

/**
 * Returns the initial value of an input from its props (spec 6.5.1):
 * `values` for `multichoice`, `value == "true"` for `boolean`, and `value`
 * for any other type.
 */
export function initialValue(i: InputV1): unknown {
  if (i.input === "multichoice") return i.values;
  if (i.input === "boolean") return i.value === "true";
  return i.value;
}

/**
 * Returns the value a submit sends for an input of type that gives the
 * pairs vs (spec 6.5): a boolean for `boolean`, a list for `multichoice`
 * and a string for any other type.
 */
export function submitValue(type: string, vs: readonly string[]): unknown {
  if (type === "boolean") return vs.length > 0;
  if (type === "multichoice") return [...vs];
  return vs[0] ?? "";
}

const decoder = new TextDecoder("utf-8", { fatal: true });

function unescapeQuery(s: string): string | null {
  const bytes: number[] = [];
  const enc = new TextEncoder();
  for (let i = 0; i < s.length; i++) {
    const c = s[i]!;
    if (c === "+") bytes.push(0x20);
    else if (c === "%") {
      const hex = s.slice(i + 1, i + 3);
      if (!/^[0-9A-Fa-f]{2}$/.test(hex)) return null;
      bytes.push(parseInt(hex, 16));
      i += 2;
    } else {
      const cp = s.codePointAt(i)!;
      if (cp >= 0xd800 && cp <= 0xdfff) return null;
      const ch = String.fromCodePoint(cp);
      bytes.push(...enc.encode(ch));
      i += ch.length - 1;
    }
  }
  try {
    return decoder.decode(new Uint8Array(bytes));
  } catch {
    return null;
  }
}

/**
 * Returns the query of path as ordered name and value pairs, keeping
 * repeated names (spec 6.5.1). The query starts after the first `?`. A pair
 * with a bad escape or invalid UTF-8 is left out.
 */
export function parseQuery(path: string): [string, string][] {
  const at = path.indexOf("?");
  if (at < 0) return [];
  const out: [string, string][] = [];
  for (const part of path.slice(at + 1).split("&")) {
    if (!part) continue;
    const eq = part.indexOf("=");
    const name = unescapeQuery(eq < 0 ? part : part.slice(0, eq));
    const value = unescapeQuery(eq < 0 ? "" : part.slice(eq + 1));
    if (name !== null && value !== null) out.push([name, value]);
  }
  return out;
}
