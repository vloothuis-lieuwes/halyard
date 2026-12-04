import { flatten, tree, type TreeNode } from "./tree.js";
import { clone, type Block, type Class, type Edit, type Markup, type Op, type Page } from "./types.js";

/** The caps name of a client that applies edit frames (spec 9.1). List it when frames go through `applyFrame`. */
export const EDIT_CAP = "edit@1";

class OpError extends Error {}

function nodeId(n: TreeNode): string {
  return n.block?.id ?? n.markup?.id ?? "";
}

/**
 * Finds nodes by id and their parents without a walk of the tree, so each
 * op costs O(siblings), not O(page).
 */
class TreeIndex {
  private readonly byId = new Map<string, TreeNode>();
  readonly parent = new Map<TreeNode, TreeNode>();

  constructor(root: TreeNode) {
    this.add(root);
  }

  /** Indexes the children of n and their subtrees. */
  add(n: TreeNode): void {
    for (const c of n.children) {
      this.byId.set(nodeId(c), c);
      this.parent.set(c, n);
      this.add(c);
    }
  }

  /** Removes n and its subtree from the index. */
  drop(n: TreeNode): void {
    this.byId.delete(nodeId(n));
    this.parent.delete(n);
    for (const c of n.children) this.drop(c);
  }

  /** Records that node now sits under parent. */
  set(node: TreeNode, parent: TreeNode): void {
    this.byId.set(nodeId(node), node);
    this.parent.set(node, parent);
  }

  /** Returns the node holding id and its parent, or null. */
  find(id: string): { node: TreeNode; parent: TreeNode } | null {
    const node = this.byId.get(id);
    if (!node) return null;
    return { node, parent: this.parent.get(node)! };
  }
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

/** Applies one op to the tree (spec 9.1) and keeps x up to date. Throws OpError when it does not apply. */
function applyOp(root: TreeNode, x: TreeIndex, op: Op): void {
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
      if (x.find(nodeId(node))) throw new OpError();
      break;
    }
    case "remove":
    case "move": {
      const f = op.id ? x.find(op.id) : null;
      if (!f) throw new OpError();
      if (op.op === "remove") {
        f.parent.children = f.parent.children.filter((c) => c !== f.node);
        x.drop(f.node);
        return;
      }
      node = f.node;
      break;
    }
    default:
      throw new OpError();
  }
  let into = root;
  if (op.into) {
    const f = x.find(op.into);
    if (!f?.node.markup) throw new OpError();
    into = f.node;
  }
  if (op.op === "move") {
    // A move into the node itself or its own subtree does not apply.
    for (let a: TreeNode | undefined = into; a; a = x.parent.get(a)) if (a === node) throw new OpError();
    const old = x.parent.get(node)!;
    old.children = old.children.filter((c) => c !== node);
  }
  let at = 0;
  if (op.after) {
    const i = into.children.findIndex((c) => nodeId(c) === op.after);
    if (i < 0) throw new OpError();
    at = i + 1;
  }
  into.children.splice(at, 0, node);
  x.set(node, into);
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
    const x = new TreeIndex(root);
    for (const op of e.ops ?? []) applyOp(root, x, op);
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
  const x = new TreeIndex(work);
  const emit = (op: Op): void => {
    ops.push(op);
    applyOp(work, x, op);
  };
  const removes = (n: TreeNode, skip: (c: TreeNode) => boolean, out: string[]): string[] => {
    for (const c of n.children) {
      if (skip(c)) out.push(nodeId(c));
      else removes(c, skip, out);
    }
    return out;
  };
  const withPlace = (op: Op, into: string, after: string): Op => {
    if (into) op.into = into;
    if (after) op.after = after;
    return op;
  };
  // Placement in new tree order. Under each markup node, the children that
  // are already there in the right relative order (a longest increasing
  // subsequence of their current indices) stay; the rest are moved or
  // inserted after their new predecessor. One moved block gives one op.
  const place = (n: TreeNode, into: string): void => {
    const intoNode = into ? x.find(into)!.node : work;
    const at = new Map<TreeNode, number>();
    intoNode.children.forEach((c, i) => at.set(c, i));
    const seq: number[] = [];
    for (const c of n.children) {
      const w = x.find(nodeId(c));
      if (w && w.parent === intoNode) seq.push(at.get(w.node)!);
    }
    const stay = new Set(longestIncreasing(seq));
    let after = "";
    for (const c of n.children) {
      const id = nodeId(c);
      const w = x.find(id);
      if (!w) {
        const op: Op = { op: "insert" };
        if (c.block) op.block = clone(c.block);
        else op.markup = stripStructure(clone(c.markup!));
        emit(withPlace(op, into, after));
      } else if (w.parent !== intoNode || !stay.has(at.get(w.node)!)) {
        emit(withPlace({ op: "move", id }, into, after));
      }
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

/** Returns the values of a longest strictly increasing subsequence of seq, in O(n log n). */
function longestIncreasing(seq: readonly number[]): number[] {
  const tails: number[] = []; // tails[k]: index in seq of the smallest tail of a run of length k+1
  const prev: number[] = new Array<number>(seq.length);
  seq.forEach((v, i) => {
    let lo = 0;
    let hi = tails.length;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (seq[tails[mid]!]! < v) lo = mid + 1;
      else hi = mid;
    }
    prev[i] = lo > 0 ? tails[lo - 1]! : -1;
    if (lo === tails.length) tails.push(i);
    else tails[lo] = i;
  });
  const out: number[] = new Array<number>(tails.length);
  for (let k = tails.length - 1, i = tails[k] ?? -1; k >= 0; k--) {
    out[k] = seq[i]!;
    i = prev[i]!;
  }
  return out;
}
