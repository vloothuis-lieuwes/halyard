import { isTypeName } from "./typename.js";
import { sha256 } from "./sha256.js";
import type { Action, Frame, Page } from "./types.js";

/** The longest caps list a server accepts, in bytes (spec 18.2.1). */
export const MAX_CAPS_BYTES = 4096;

/** The most names a caps list may hold (spec 18.2.1). */
export const MAX_CAPS_NAMES = 256;

/** The largest body of `POST {base}/caps`, in bytes (spec 18.2.2). */
export const MAX_CAPS_POST_BYTES = 64 * 1024;

/** The most names the body of `POST {base}/caps` may hold (spec 18.2.2). */
export const MAX_CAPS_POST_NAMES = 1024;

/** The core caps this library knows (spec 18.2.1). */
export const CORE_CAPS: readonly string[] = ["edit@1", "many@1", "nav@1", "upload@1"];

const CORE_CAP = /^[a-z][a-z0-9-]*@[1-9][0-9]{0,8}$/;
const TOKEN = /^[A-Za-z0-9_:-]{1,64}$/;
const known = new Set(CORE_CAPS);

/** Compares strings by code point. */
export function byCodePoint(a: string, b: string): number {
  const x = [...a].map((c) => c.codePointAt(0)!);
  const y = [...b].map((c) => c.codePointAt(0)!);
  for (let i = 0; i < Math.min(x.length, y.length); i++) if (x[i] !== y[i]) return x[i]! - y[i]!;
  return x.length - y.length;
}

function sorted(names: readonly string[]): string[] {
  return [...new Set(names)].sort(byCodePoint);
}

/** Reports whether s is a cap: a type name or a bare core cap `name@major` (spec 18.2.1). */
export function isCapName(s: string): boolean {
  return isTypeName(s) || CORE_CAP.test(s);
}

/** Returns the caps list for names: sorted by code point, without duplicates, joined by commas. */
export function formatCaps(names: readonly string[]): string {
  return sorted(names).join(",");
}

/**
 * Parses names as a server does (spec 18.2.1): it drops core caps it does
 * not know, sorts by code point and drops duplicates. Returns null when a
 * name is neither a type name nor a core cap.
 */
export function parseCapNames(names: readonly string[]): string[] | null {
  if (names.some((p) => !isCapName(p))) return null;
  return sorted(names.filter((p) => isTypeName(p) || known.has(p)));
}

/**
 * Parses a caps list (spec 18.2.1) into the names a server keeps, sorted,
 * without duplicates and without unknown core caps. The empty string is the
 * baseline only. Returns null for a value a server refuses with 400.
 */
export function parseCaps(s: string): string[] | null {
  if (s === "") return [];
  if (new TextEncoder().encode(s).length > MAX_CAPS_BYTES) return null;
  const parts = s.split(",");
  if (parts.length > MAX_CAPS_NAMES) return null;
  return parseCapNames(parts);
}

/** A parsed caps value: a list of names or an opaque token (spec 18.2). */
export type CapsValue = { kind: "list"; names: string[] } | { kind: "token"; token: string };

/**
 * Parses a caps query value (spec 18.2): a value with `@` is a list, any
 * other non-empty value is a token. Returns null for a value a server
 * refuses with 400.
 */
export function parseCapsValue(s: string): CapsValue | null {
  if (s === "" || s.includes("@")) {
    const names = parseCaps(s);
    return names ? { kind: "list", names } : null;
  }
  return TOKEN.test(s) ? { kind: "token", token: s } : null;
}

/** Reports whether s is a well-formed caps token (spec 18.2.2). */
export function isCapsToken(s: string): boolean {
  return TOKEN.test(s) && !s.includes("@");
}

function base64url(b: Uint8Array): string {
  const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
  let out = "";
  for (let i = 0; i < b.length; i += 3) {
    const n = (b[i]! << 16) | ((b[i + 1] ?? 0) << 8) | (b[i + 2] ?? 0);
    const left = b.length - i;
    out += abc[(n >> 18) & 63]! + abc[(n >> 12) & 63]!;
    if (left > 1) out += abc[(n >> 6) & 63]!;
    if (left > 2) out += abc[n & 63]!;
  }
  return out;
}

/**
 * Returns the caps hash of names (spec 18.2.2): `h:` and the base64url,
 * unpadded, of the first 16 bytes of the SHA-256 of the names sorted by
 * code point, without duplicates, joined by commas.
 */
export function capsHash(names: readonly string[]): string {
  return "h:" + base64url(sha256(new TextEncoder().encode(formatCaps(names))).subarray(0, 16));
}

/**
 * Returns the token a server in closed mode answers for a posted list
 * (spec 18.2.3): the hash of posted when a profile has that hash, else the
 * hash of the largest profile that is a subset of posted, ties to the hash
 * first in code-point order. The empty profile is always pinned. A server
 * function.
 */
export function capsSnap(profiles: readonly (readonly string[])[], posted: readonly string[]): string {
  const want = new Set(posted);
  const own = capsHash(posted);
  let best: { size: number; hash: string } = { size: 0, hash: capsHash([]) };
  for (const p of profiles) {
    const names = sorted(p);
    const hash = capsHash(names);
    if (hash === own) return own;
    if (!names.every((n) => want.has(n))) continue;
    if (names.length > best.size || (names.length === best.size && byCodePoint(hash, best.hash) < 0)) best = { size: names.length, hash };
  }
  return best.hash;
}

/**
 * Returns p without the actions of a vocabulary kind that caps does not
 * hold (spec 18.3), as a server sends it. caps holds the request's names,
 * as {@link parseCaps} returns them. There is no fallback. p is not changed.
 */
export function filterActionKinds(p: Page, caps: readonly string[]): Page {
  const has = new Set(caps);
  const keep = (a: Action): boolean => !(typeof a.kind === "string" && isTypeName(a.kind)) || has.has(a.kind);
  if (!p.actions || p.actions.every(keep)) return p;
  return { ...p, actions: p.actions.filter(keep) };
}

/** Applies {@link filterActionKinds} to a page frame. */
export function filterActionKindsFrame(f: Frame, caps: readonly string[]): Frame {
  return f.page ? { ...f, page: filterActionKinds(f.page, caps) } : f;
}
