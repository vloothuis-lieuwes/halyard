import { parseTypeName, canonical } from "./typename.js";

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
