import { parseTypeName, canonical } from "./typename.js";
import type { Action, Frame, Page } from "./types.js";

/** The longest caps value a server accepts, in bytes (spec 18.2). */
export const MAX_CAPS_BYTES = 4096;

/** The most names a caps value may hold (spec 18.2). */
export const MAX_CAPS_NAMES = 256;

/** Returns the caps value for names: canonical, sorted, without duplicates. */
export function formatCaps(names: readonly string[]): string {
  return [...new Set(names.map(canonical))].sort().join(",");
}

/**
 * Parses a caps value into canonical names, sorted, without duplicates. The
 * empty string is the baseline only. Returns null for a value a server
 * refuses with 400.
 */
export function parseCaps(s: string): string[] | null {
  if (s === "") return [];
  if (new TextEncoder().encode(s).length > MAX_CAPS_BYTES) return null;
  const parts = s.split(",");
  if (parts.length > MAX_CAPS_NAMES) return null;
  if (parts.some((p) => parseTypeName(p) === null)) return null;
  return [...new Set(parts.map(canonical))].sort();
}

/**
 * Returns p without the actions of a vocabulary kind that caps does not
 * hold (spec 18.3), as a server sends it. caps holds the request's names,
 * as {@link parseCaps} returns them. There is no fallback. p is not changed.
 */
export function filterActionKinds(p: Page, caps: readonly string[]): Page {
  const has = new Set(caps.map(canonical));
  const keep = (a: Action): boolean => !(typeof a.kind === "string" && a.kind.includes("@")) || has.has(canonical(a.kind));
  if (!p.actions || p.actions.every(keep)) return p;
  return { ...p, actions: p.actions.filter(keep) };
}

/** Applies {@link filterActionKinds} to a page frame. */
export function filterActionKindsFrame(f: Frame, caps: readonly string[]): Frame {
  return f.page ? { ...f, page: filterActionKinds(f.page, caps) } : f;
}
