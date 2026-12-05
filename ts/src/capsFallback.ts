import { MANY_CAP } from "./bulk.js";
import { NAV_CAP, navFallbackPage } from "./nav.js";
import { canonical } from "./typename.js";
import type { Action, Frame, Page, Region, Shell } from "./types.js";
import { UPLOAD_CAP } from "./upload.js";

function has(caps: readonly string[], name: string): boolean {
  return caps.some((c) => canonical(c) === name);
}

const hasFile = (a: Action): boolean => (a.form ?? []).some((i) => i.type === "file");

/**
 * Returns p as a server sends it for caps (the names a client sent, as
 * `parseCaps` returns them). Without `nav@1` it applies
 * {@link navFallbackPage} (spec 10.1); it removes region entries whose
 * type is not in caps, and a list that becomes empty stays empty (10.2.2); without `many@1` it removes `many`, so the action stays a
 * single-block action (6.8); without
 * `upload@1` it leaves out actions with a `file` input (6.5.2). p is not
 * changed.
 */
export function capsFallbackPage(p: Page, caps: readonly string[]): Page {
  let out = has(caps, NAV_CAP) ? p : navFallbackPage(p);
  const many = has(caps, MANY_CAP);
  const upload = has(caps, UPLOAD_CAP);
  const drop = (a: Action): boolean => !upload && hasFile(a);
  const acts = out.actions ?? [];
  const regions = capsRegions(out.regions, caps);
  if (regions === out.regions && !acts.some((a) => drop(a) || (!many && a.many !== undefined))) return out;
  out = regions === out.regions ? { ...out } : { ...out, regions: regions! };
  if (out.actions) {
    const strip = ({ many: _m, ...a }: Action): Action => a;
    out = { ...out, actions: out.actions.filter((a) => !drop(a)).map((a) => (many ? a : strip(a))) };
  }
  return out;
}

/** Returns rs without entries whose type is not in caps, or rs itself when none is removed. */
function capsRegions(rs: Region[] | undefined, caps: readonly string[]): Region[] | undefined {
  if (!rs || rs.every((r) => has(caps, canonical(r.type)))) return rs;
  return rs.filter((r) => has(caps, canonical(r.type)));
}

/**
 * Returns s as a server sends it for caps: region entries whose type is not
 * in caps are removed, and an empty list is left out (spec 10.2.2).
 */
export function capsFallbackShell(s: Shell, caps: readonly string[]): Shell {
  const regions = capsRegions(s.regions, caps);
  if (regions === s.regions) return s;
  const { regions: _r, ...rest } = s;
  return regions!.length ? { ...rest, regions: regions! } : rest;
}

/** Applies {@link capsFallbackPage} to a page frame. */
export function capsFallbackFrame(f: Frame, caps: readonly string[]): Frame {
  return f.page ? { ...f, page: capsFallbackPage(f.page, caps) } : f;
}
