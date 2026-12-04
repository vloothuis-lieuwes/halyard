import { MANY_CAP } from "./bulk.js";
import { NAV_CAP, navFallbackPage } from "./nav.js";
import { SIDE_CAP } from "./side.js";
import { canonical } from "./typename.js";
import type { Action, Frame, Page, Shell } from "./types.js";
import { UPLOAD_CAP } from "./upload.js";

function has(caps: readonly string[], name: string): boolean {
  return caps.some((c) => canonical(c) === name);
}

const hasFile = (a: Action): boolean => (a.form ?? []).some((i) => i.type === "file");

/**
 * Returns p as a server sends it for caps (the names a client sent, as
 * `parseCaps` returns them). Without `nav@1` it applies
 * {@link navFallbackPage} (spec 10.1); without `side@1` it removes `side`
 * (10.2); without `many@1` it removes `many`, so the action stays a
 * single-block action (6.8); without
 * `upload@1` it leaves out actions with a `file` input (6.5.2). p is not
 * changed.
 */
export function capsFallbackPage(p: Page, caps: readonly string[]): Page {
  let out = has(caps, NAV_CAP) ? p : navFallbackPage(p);
  const side = has(caps, SIDE_CAP);
  const many = has(caps, MANY_CAP);
  const upload = has(caps, UPLOAD_CAP);
  const drop = (a: Action): boolean => !upload && hasFile(a);
  const acts = out.actions ?? [];
  if ((side || out.side === undefined) && !acts.some((a) => drop(a) || (!many && a.many !== undefined))) return out;
  const { side: s, ...rest } = out;
  out = side && s !== undefined ? { ...rest, side: s } : rest;
  if (out.actions) {
    const strip = ({ many: _m, ...a }: Action): Action => a;
    out = { ...out, actions: out.actions.filter((a) => !drop(a)).map((a) => (many ? a : strip(a))) };
  }
  return out;
}

/** Returns s as a server sends it for caps: without `side@1`, `side` is removed (spec 10.2). */
export function capsFallbackShell(s: Shell, caps: readonly string[]): Shell {
  if (s.side === undefined || has(caps, SIDE_CAP)) return s;
  const { side: _s, ...rest } = s;
  return rest;
}

/** Applies {@link capsFallbackPage} to a page frame. */
export function capsFallbackFrame(f: Frame, caps: readonly string[]): Frame {
  return f.page ? { ...f, page: capsFallbackPage(f.page, caps) } : f;
}
