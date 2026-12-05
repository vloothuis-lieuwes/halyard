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

/** The result of {@link Resolver.query}. */
export type QueryResult =
  | { ok: true; path: string }
  | { ok: false; reason: "not_offered" | "required" | "too_long" };

/** Reports whether a is a query form: kind `open` with `to` and a form (spec 6.5.1). */
export function isQueryForm(a: Action): boolean {
  return a.kind === "open" && !!a.to && (a.form?.length ?? 0) > 0;
}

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
 * Checks the parts of a query form that do not depend on the user's
 * values: no gesture, no `#` in the filled `to`, unique non-empty names and
 * initial values of the right shape.
 */
export function queryOK(a: Action, filled: string): boolean {
  if (a.scope.level === "gesture" || filled.includes("#")) return false;
  const seen = new Set<string>();
  for (const input of a.form ?? []) {
    if (!input.name || seen.has(input.name)) return false;
    seen.add(input.name);
    if (queryValues(input.type, input.value) === null) return false;
  }
  return true;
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
