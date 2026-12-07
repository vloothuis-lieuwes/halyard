import { applyEdit, findEdit, jsonEqual, maxOps, replace, sameStructure } from "./edit.js";
import { findNode, flatten, tree } from "./tree.js";
import { baselineCatalog, FIELD_LIST, type PropTypes } from "./manifest.js";
import { clone, type Action, type Block, type Frame, type Page, type Patch, type Submit } from "./types.js";

export { EDIT_CAP } from "./edit.js";

/** The result of {@link applyFrame} when the client must fetch the page again. */
export const RELOAD = "reload";

/** The result of {@link applyFrame} for a `gone` frame: show `frame.gone` and do not reconnect. */
export const GONE = "gone";

/**
 * Returns the page after frame f (spec 9, 9.1). It returns {@link RELOAD}
 * for a reload frame or a patch or edit the page cannot take, and {@link GONE} for a gone
 * frame, whose problem is `f.gone`.
 */
export function applyFrame(page: Page, f: Frame): Page | typeof RELOAD | typeof GONE {
  if (f.gone) return GONE;
  if (f.page) return clone(f.page);
  if (f.edit !== undefined && !f.reload) return applyEdit(page, f.edit, f.base, f.position) ?? RELOAD;
  if (f.reload || !f.patch || (f.base ?? "") !== page.position) return RELOAD;
  const out = clone(page);
  if (!replace(out, f.patch.blocks ?? [], f.patch.markup ?? [], f.patch.classes ?? {})) return RELOAD;
  out.position = f.position;
  return out;
}

/** Returns the frame that turns old into new by the diff rule (spec 9): a patch when the structure is unchanged, else the whole page. */
export function diff(old: Page, next: Page): Frame {
  if (!samePageStructure(old, next) || !onlyPatchable(old, next)) {
    return { position: next.position, page: clone(next) };
  }
  const patch: Patch = {};
  const blocks = next.blocks.filter((b, i) => !jsonEqual(old.blocks[i], b));
  const oldMarkup = old.markup ?? [];
  const markup = (next.markup ?? []).filter((m, i) => !jsonEqual(oldMarkup[i], m));
  const classes = Object.entries(next.classes ?? {}).filter(([k, c]) => {
    const oc = old.classes?.[k];
    return oc === undefined || !jsonEqual(oc, c);
  });
  if (blocks.length) patch.blocks = clone(blocks);
  if (markup.length) patch.markup = clone(markup);
  if (classes.length) patch.classes = clone(Object.fromEntries(classes));
  return { position: next.position, base: old.position, patch };
}

/**
 * Returns the frame that turns old into new for a client whose caps hold
 * `edit@1` (spec 9, 9.1): a patch when the structure is unchanged, an edit
 * when one is verified to give new, else the whole page.
 */
export function diffEdit(old: Page, next: Page): Frame {
  const f = diff(old, next);
  if (!f.page || !onlyPatchable(old, next)) return f;
  const edit = findEdit(old, next);
  return edit && (edit.ops?.length ?? 0) <= maxOps(old) ? { position: next.position, base: old.position, edit } : f;
}

function samePageStructure(a: Page, b: Page): boolean {
  const am = a.markup ?? [];
  const bm = b.markup ?? [];
  return (
    a.blocks.length === b.blocks.length &&
    am.length === bm.length &&
    a.blocks.every((x, i) => x.id === b.blocks[i]!.id) &&
    am.every((x, i) => sameStructure(x, bm[i]!))
  );
}

function onlyPatchable(a: Page, b: Page): boolean {
  const rest = ({ blocks: _b, markup: _m, classes: _c, position: _p, ...r }: Page) => r;
  if (!jsonEqual(rest(a), rest(b))) return false;
  return Object.keys(a.classes ?? {}).every((k) => b.classes?.[k] !== undefined);
}

/** Moves block id to the end of markup target and flattens (spec 6.7). Throws when either is missing. */
export function optimisticMove(page: Page, id: string, target: string): Page {
  const out = clone(page);
  const root = tree(out);
  const found = findNode(root, id);
  const dest = findNode(root, target);
  if (!found?.node.block || !dest?.node.markup) throw new Error(`halyard: move ${id} to ${target}: not found`);
  found.parent.children = found.parent.children.filter((n) => n !== found.node);
  dest.node.children.push(found.node);
  const flat = flatten(root);
  out.blocks = flat.blocks;
  if (flat.markup.length) out.markup = flat.markup;
  else delete out.markup;
  return clone(out);
}

/** Sets field of block id to value in each of its field lists (spec 6.7). Throws when the block or field is missing. */
export function optimisticSet(page: Page, types: PropTypes | undefined, id: string, field: string, value: string): Page {
  const out = clone(page);
  const b = out.blocks.find((x) => x.id === id);
  if (!b) throw new Error(`halyard: set ${id}: no block`);
  const lists = fieldLists(types ?? baselineCatalog().propTypes, b);
  if (!lists || setFields(lists, { [field]: value }) === 0) throw new Error(`halyard: set ${id}: no field ${field}`);
  return out;
}

function fieldLists(types: PropTypes, b: Block): unknown[][] | null {
  const props = types(b.type);
  if (!props) return null;
  return Object.keys(props)
    .sort()
    .filter((name) => props[name] === FIELD_LIST && Array.isArray(b.props?.[name]))
    .map((name) => b.props![name] as unknown[]);
}

/** Members a set removes, so a stale raw value never shows (spec 6.7). */
const RAW_MEMBERS = ["kind", "raw", "currency"];

function setFields(lists: unknown[][], values: Record<string, unknown>): number {
  let n = 0;
  for (const f of lists.flat()) {
    if (typeof f !== "object" || f === null || Array.isArray(f)) continue;
    const entry = f as Record<string, unknown>;
    const key = entry["field"];
    if (typeof key === "string" && key !== "" && Object.hasOwn(values, key)) {
      entry["value"] = valueText(values[key]);
      for (const m of RAW_MEMBERS) delete entry[m];
      n++;
    }
  }
  return n;
}

/** Computes a vocabulary's optimistic kind: the page with the submit's change, or null when it does not apply. */
export type OptimisticKind = (page: Page, submit: Submit, action: Action) => Page | null;

/** Optimistic kinds a vocabulary adds to `move` and `set`, by name. */
export type OptimisticKinds = Readonly<Record<string, OptimisticKind>>;

/** What the client knows for optimistic changes. */
export interface OptimisticOptions {
  /** The prop types of the block types the client knows. Default: the baseline only. */
  types?: PropTypes;
  /** Optimistic kinds beyond `move` and `set`. */
  kinds?: OptimisticKinds;
}

/**
 * Returns the page with the optimistic change of submit s (spec 6.7), or null
 * when the action has no known kind, the subject block's type is unknown to
 * `types`, or the change does not apply. Kinds other than `move` and `set`
 * are looked up in `kinds`. A bulk drop with `move` moves each subject in
 * `subjects` order, as one change; other bulk submits have none (spec 6.8).
 */
export function optimistic(page: Page, s: Submit, opts: OptimisticOptions = {}): Page | null {
  const a = page.actions?.find((x) => x.id === s.action && x.kind === "submit");
  if (!a?.optimistic) return null;
  // A quote action and an action on a mark have no optimistic change (spec 6.7).
  if (a.scope.level === "mark" || (a.scope.level === "gesture" && a.scope.gesture === "quote")) return null;
  if (s.subjects?.length) {
    const bulkDrop = a.many === true && a.scope.level === "gesture" && a.scope.gesture === "drop";
    if (!bulkDrop || a.optimistic !== "move" || !s.target) return null;
    try {
      return s.subjects.reduce((p, id) => optimisticMove(p, id, s.target!), page);
    } catch {
      return null;
    }
  }
  switch (a.optimistic) {
    case "move":
      try {
        return optimisticMove(page, s.subject ?? "", s.target ?? "");
      } catch {
        return null;
      }
    case "set":
      return setValues(page, a, s, opts.types ?? baselineCatalog().propTypes);
  }
  const kinds = opts.kinds ?? {};
  const kind = Object.hasOwn(kinds, a.optimistic) ? kinds[a.optimistic] : undefined;
  return kind ? kind(page, s, a) : null;
}

/** Returns the page shown to the user: confirmed with each pending submit's change applied in order, skipping those that do not apply (spec 7.3). */
export function display(confirmed: Page, pending: readonly Submit[], opts: OptimisticOptions = {}): Page {
  let cur = confirmed;
  for (const s of pending) cur = optimistic(cur, s, opts) ?? cur;
  return clone(cur);
}

function setValues(page: Page, a: Action, s: Submit, types: PropTypes): Page | null {
  let values: Record<string, unknown> = s.values ?? {};
  if (a.scope.level === "field") {
    if (!Object.hasOwn(values, "value")) return null;
    values = { [s.field || a.scope.field || ""]: values["value"] };
  }
  const out = clone(page);
  const b = out.blocks.find((x) => x.id === (s.subject ?? ""));
  const lists = b && fieldLists(types, b);
  if (!lists) return null;
  setFields(lists, values);
  return out;
}

function valueText(v: unknown): string {
  return typeof v === "string" ? v : (JSON.stringify(v) ?? String(v));
}
