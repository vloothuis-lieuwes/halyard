import { flatten, tree, type TreeNode } from "./tree.js";
import { clone, type Block, type Class, type Edit, type Markup, type Op, type Page } from "./types.js";

/** The caps name of a client that applies edit frames (spec 9.1). List it when frames go through `applyFrame`. */
export const EDIT_CAP = "edit@1";

class OpError extends Error {}

function nodeId(n: TreeNode): string {
  return n.block?.id ?? n.markup?.id ?? "";
}

/** Returns the node holding id and its parent, or null. */
function find(root: TreeNode, id: string): { node: TreeNode; parent: TreeNode } | null {
  for (const c of root.children) {
    if (nodeId(c) === id) return { node: c, parent: root };
    const f = find(c, id);
    if (f) return f;
  }
  return null;
}

const isString = (v: unknown): v is string => typeof v === "string";
const optString = (v: unknown): boolean => v === undefined || isString(v);
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** Reports whether edit has the JSON shape of spec 9.1, so a malformed edit reloads. */
function wellFormed(e: unknown): e is Edit {
  if (!isObject(e)) return false;
  if (e["ops"] !== undefined && !(Array.isArray(e["ops"]) && e["ops"].every(isObject))) return false;
  if (e["blocks"] !== undefined && !(Array.isArray(e["blocks"]) && e["blocks"].every((b) => isObject(b) && isString(b["id"]))))
    return false;
  if (e["markup"] !== undefined && !(Array.isArray(e["markup"]) && e["markup"].every((m) => isObject(m) && isString(m["id"]))))
    return false;
  if (e["classes"] !== undefined && !isObject(e["classes"])) return false;
  return true;
}

function stripStructure(m: Markup): Markup {
  const { parent: _p, start: _s, end: _e, at: _a, ...rest } = m;
  return rest;
}

/** Applies one op to the tree (spec 9.1). Throws OpError when it does not apply. */
function applyOp(root: TreeNode, op: Op): void {
  if (!isObject(op) || !optString(op.id) || !optString(op.into) || !optString(op.after)) throw new OpError();
  let node: TreeNode;
  switch (op.op) {
    case "insert": {
      const hasBlock = op.block !== undefined;
      const hasMarkup = op.markup !== undefined;
      if (hasBlock === hasMarkup) throw new OpError();
      if (hasBlock && !(isObject(op.block) && isString(op.block.id))) throw new OpError();
      if (hasMarkup && !(isObject(op.markup) && isString(op.markup.id))) throw new OpError();
      node = hasBlock ? { block: clone(op.block!), children: [] } : { markup: stripStructure(clone(op.markup!)), children: [] };
      if (find(root, nodeId(node))) throw new OpError();
      break;
    }
    case "remove":
    case "move": {
      const f = find(root, op.id ?? "");
      if (!op.id || !f) throw new OpError();
      f.parent.children = f.parent.children.filter((c) => c !== f.node);
      if (op.op === "remove") return;
      node = f.node;
      break;
    }
    default:
      throw new OpError();
  }
  let into = root;
  if (op.into) {
    const f = find(root, op.into);
    if (!f?.node.markup) throw new OpError();
    into = f.node;
  }
  let at = 0;
  if (op.after) {
    const i = into.children.findIndex((c) => nodeId(c) === op.after);
    if (i < 0) throw new OpError();
    at = i + 1;
  }
  into.children.splice(at, 0, node);
}

/** Applies replacements as a patch does (spec 9). Returns false when one does not apply. */
export function replace(out: Page, blocks: readonly Block[], markup: readonly Markup[], classes: Record<string, Class>): boolean {
  for (const nb of blocks) {
    const i = out.blocks.findIndex((b) => b.id === nb.id);
    if (i < 0) return false;
    out.blocks[i] = clone(nb);
  }
  const ms = out.markup ?? [];
  for (const nm of markup) {
    const i = ms.findIndex((m) => m.id === nm.id);
    if (i < 0 || !sameStructure(ms[i]!, nm)) return false;
    ms[i] = clone(nm);
  }
  if (Object.keys(classes).length > 0) out.classes = { ...out.classes, ...clone(classes) };
  return true;
}

export function sameStructure(a: Markup, b: Markup): boolean {
  return (["id", "parent", "start", "end", "at"] as const).every((k) => (a[k] ?? "") === (b[k] ?? ""));
}

/**
 * The most ops an edit on page may have (spec 9.1). Each op costs up to one
 * walk of the tree, so this bounds the work of one edit.
 */
export function maxOps(page: Page): number {
  return page.blocks.length + (page.markup?.length ?? 0) + 64;
}

/** Returns the page after edit e (spec 9.1), or null when the client must reload. */
export function applyEdit(page: Page, e: unknown, base: string | undefined, position: string): Page | null {
  if (!base || base !== page.position || !wellFormed(e)) return null;
  if ((e.ops?.length ?? 0) > maxOps(page)) return null;
  const out = clone(page);
  let root: TreeNode;
  try {
    root = tree(out);
    for (const op of e.ops ?? []) applyOp(root, op);
  } catch {
    return null;
  }
  setFlat(out, root);
  if (!replace(out, e.blocks ?? [], e.markup ?? [], e.classes ?? {})) return null;
  out.position = position;
  return out;
}

function setFlat(out: Page, root: TreeNode): void {
  const flat = flatten(root);
  out.blocks = flat.blocks;
  if (flat.markup.length) out.markup = flat.markup;
  else delete out.markup;
}

function canonical(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canonical);
  if (typeof v !== "object" || v === null) return v;
  const out: Record<string, unknown> = {};
  for (const k of Object.keys(v).sort()) {
    const x = (v as Record<string, unknown>)[k];
    if (x === undefined || (Array.isArray(x) && x.length === 0)) continue;
    if (typeof x === "object" && x !== null && !Array.isArray(x) && Object.keys(x).length === 0) continue;
    out[k] = canonical(x);
  }
  return out;
}

/** JSON-value equality with an absent member equal to an empty list or map (spec 9). */
export function jsonEqual(a: unknown, b: unknown): boolean {
  return JSON.stringify(canonical(a) ?? null) === JSON.stringify(canonical(b) ?? null);
}

/**
 * Finds the edit that turns old into next (spec 9.1, library algorithm in
 * spec/notes/structural-patches.md), or null when the pages need a page frame.
 * The caller has checked that everything outside blocks, markup and classes
 * is equal and no class was removed.
 */
export function findEdit(old: Page, next: Page): Edit | null {
  let work: TreeNode;
  let target: TreeNode;
  try {
    work = tree(clone(old));
    target = tree(next);
  } catch {
    return null;
  }
  const isBlock = new Map<string, boolean>();
  for (const b of next.blocks) isBlock.set(b.id, true);
  for (const m of next.markup ?? []) isBlock.set(m.id, false);
  if (old.blocks.some((b) => isBlock.get(b.id) === false)) return null;
  if ((old.markup ?? []).some((m) => isBlock.get(m.id) === true)) return null;
  const keep = (n: TreeNode): boolean => isBlock.has(nodeId(n));
  const holdsAny = (n: TreeNode): boolean => n.children.some((c) => keep(c) || holdsAny(c));

  const ops: Op[] = [];
  const emit = (op: Op): void => {
    ops.push(op);
    applyOp(work, op);
  };
  const removes = (n: TreeNode, skip: (c: TreeNode) => boolean, out: string[]): string[] => {
    for (const c of n.children) {
      if (skip(c)) out.push(nodeId(c));
      else removes(c, skip, out);
    }
    return out;
  };
  const placed = new Set<string>();
  const placedBefore = (parent: TreeNode, n: TreeNode): string => {
    for (let j = parent.children.indexOf(n) - 1; j >= 0; j--) {
      const id = nodeId(parent.children[j]!);
      if (placed.has(id)) return id;
    }
    return "";
  };
  const withPlace = (op: Op, into: string, after: string): Op => {
    if (into) op.into = into;
    if (after) op.after = after;
    return op;
  };
  const place = (n: TreeNode, into: string): void => {
    let after = "";
    for (const c of n.children) {
      const id = nodeId(c);
      const w = find(work, id);
      if (!w) {
        const op: Op = { op: "insert" };
        if (c.block) op.block = clone(c.block);
        else op.markup = stripStructure(clone(c.markup!));
        emit(withPlace(op, into, after));
      } else if (nodeId(w.parent) !== into || placedBefore(w.parent, w.node) !== after) {
        emit(withPlace({ op: "move", id }, into, after));
      }
      placed.add(id);
      if (c.markup) place(c, id);
      after = id;
    }
  };
  try {
    for (const id of removes(work, (c) => !keep(c) && !holdsAny(c), [])) emit({ op: "remove", id });
    place(target, "");
    for (const id of removes(work, (c) => !keep(c), [])) emit({ op: "remove", id });
  } catch {
    return null;
  }

  const e: Edit = {};
  if (ops.length) e.ops = ops;
  const flat = flatten(work);
  const blockById = new Map(flat.blocks.map((b) => [b.id, b]));
  const markupById = new Map(flat.markup.map((m) => [m.id, m]));
  const blocks = next.blocks.filter((b) => !jsonEqual(blockById.get(b.id), b));
  const markup = (next.markup ?? []).filter((m) => !jsonEqual(markupById.get(m.id), m));
  const classes = Object.entries(next.classes ?? {}).filter(([k, c]) => {
    const oc = old.classes?.[k];
    return oc === undefined || !jsonEqual(oc, c);
  });
  if (blocks.length) e.blocks = clone(blocks);
  if (markup.length) e.markup = clone(markup);
  if (classes.length) e.classes = clone(Object.fromEntries(classes));

  const got = applyEdit(old, e, old.position, next.position);
  if (
    !got ||
    !jsonEqual(got.blocks, next.blocks) ||
    !jsonEqual(got.markup, next.markup) ||
    !jsonEqual(got.classes, next.classes)
  )
    return null;
  return e;
}
