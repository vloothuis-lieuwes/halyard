import { MANY_CAP } from "./bulk.js";
import { NAV_CAP, navFallbackPage } from "./nav.js";
import type { Action, Frame, Page, Region, Shell } from "./types.js";
import { UPLOAD_CAP } from "./upload.js";
import { BASELINE_FORM, BASELINE_INPUT } from "./baseline.js";
import { tree, type TreeNode } from "./tree.js";

function has(caps: readonly string[], name: string): boolean {
  return caps.some((c) => c === name);
}

/** Returns the ids of the forms of p that hold a `file` input (spec 6.5.2). */
function fileForms(p: Page): Set<string> {
  const out = new Set<string>();
  if (!p.markup?.some((m) => m.kind === BASELINE_FORM)) return out;
  const walk = (n: TreeNode, forms: string[]): void => {
    for (const c of n.children) {
      if (c.markup) walk(c, c.markup.kind === BASELINE_FORM ? [...forms, c.markup.id] : forms);
      else if (c.block?.type === BASELINE_INPUT && c.block.props?.["input"] === "file") for (const f of forms) out.add(f);
    }
  };
  walk(tree(p), []);
  return out;
}

/**
 * Reports whether a is a form action that may target a form in files. A
 * selector target counts when it may match form markup.
 */
function onFileForm(a: Action, files: Set<string>): boolean {
  if (files.size === 0 || a.scope.level !== "markup" || (a.kind !== "submit" && a.kind !== "open")) return false;
  const t = a.scope.target;
  if (typeof t === "string") return files.has(t);
  return !t || t.kind === undefined || t.kind === BASELINE_FORM;
}

/**
 * Returns p as a server sends it for caps (the names a client sent, as
 * `parseCaps` returns them). Without `nav@1` it applies
 * {@link navFallbackPage} (spec 10.1); it removes region entries whose
 * type is not in caps, and a list that becomes empty stays empty (10.2.2); without `many@1` it removes `many`, so the action stays a
 * single-block action (6.8); without
 * `upload@1` it leaves out the form actions of a form with a `file` input (6.5.2). p is not
 * changed.
 */
export function capsFallbackPage(p: Page, caps: readonly string[]): Page {
  let out = has(caps, NAV_CAP) ? p : navFallbackPage(p);
  const many = has(caps, MANY_CAP);
  const upload = has(caps, UPLOAD_CAP);
  const files = upload ? new Set<string>() : fileForms(out);
  const drop = (a: Action): boolean => onFileForm(a, files);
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
  if (!rs || rs.every((r) => has(caps, r.type))) return rs;
  return rs.filter((r) => has(caps, r.type));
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
