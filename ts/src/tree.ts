import { markIds } from "./marks.js";
import type { Block, Markup, Page } from "./types.js";

/** Validation error codes (spec 12). */
export type InvalidCode =
  | "duplicate_id"
  | "unknown_block"
  | "unknown_parent"
  | "parent_cycle"
  | "half_range"
  | "reversed_range"
  | "outside_parent"
  | "overlap"
  | "at_on_range";

/** Reports why a page's tree cannot be built. */
export class InvalidPage extends Error {
  readonly code: InvalidCode;
  readonly id: string;

  constructor(code: InvalidCode, id: string) {
    super(`invalid page: ${code} (${id})`);
    this.name = "InvalidPage";
    this.code = code;
    this.id = id;
  }
}

/** One node of the resolved tree. The root has neither markup nor block. */
export interface TreeNode {
  markup?: Markup;
  block?: Block;
  children: TreeNode[];
}

interface Span {
  lo: number;
  hi: number;
}

interface Item {
  node: TreeNode;
  first: number;
}

/** Reports whether markup covers no block. */
export function isEmptyMarkup(m: Markup): boolean {
  return !m.start && !m.end;
}

class Builder {
  readonly blockAt = new Map<string, number>();
  readonly markup = new Map<string, Markup>();
  readonly ranges = new Map<string, Span>();
  /** Markup by parent id ("" for the root), in markup order. */
  readonly children = new Map<string, Markup[]>();
  readonly list: Markup[];

  constructor(readonly page: Page) {
    this.list = page.markup ?? [];
  }

  index(): void {
    this.page.blocks.forEach((b, i) => {
      if (this.blockAt.has(b.id)) throw new InvalidPage("duplicate_id", b.id);
      this.blockAt.set(b.id, i);
    });
    const marks = new Set<string>();
    for (const b of this.page.blocks) {
      for (const id of markIds(b)) {
        if (this.blockAt.has(id) || marks.has(id)) throw new InvalidPage("duplicate_id", id);
        marks.add(id);
      }
    }
    for (const m of this.list) {
      if (this.blockAt.has(m.id) || this.markup.has(m.id) || marks.has(m.id)) throw new InvalidPage("duplicate_id", m.id);
      this.markup.set(m.id, m);
      const parent = m.parent ?? "";
      const siblings = this.children.get(parent);
      if (siblings) siblings.push(m);
      else this.children.set(parent, [m]);
    }
    for (const m of this.list) {
      if (!m.start !== !m.end) throw new InvalidPage("half_range", m.id);
      if (isEmptyMarkup(m)) {
        if (m.at && !this.blockAt.has(m.at)) throw new InvalidPage("unknown_block", m.id);
        continue;
      }
      if (m.at) throw new InvalidPage("at_on_range", m.id);
      const lo = this.blockAt.get(m.start ?? "");
      const hi = this.blockAt.get(m.end ?? "");
      if (lo === undefined || hi === undefined) throw new InvalidPage("unknown_block", m.id);
      if (hi < lo) throw new InvalidPage("reversed_range", m.id);
      this.ranges.set(m.id, { lo, hi });
    }
  }

  checkParents(): void {
    for (const m of this.list) {
      const seen = new Set([m.id]);
      for (let cur = m.parent ?? ""; cur !== ""; ) {
        const pm = this.markup.get(cur);
        if (!pm) throw new InvalidPage("unknown_parent", m.id);
        if (seen.has(cur)) throw new InvalidPage("parent_cycle", m.id);
        seen.add(cur);
        cur = pm.parent ?? "";
      }
    }
  }

  span(id: string): Span {
    return this.ranges.get(id) ?? { lo: 0, hi: -1 };
  }

  build(id: string, rng: Span): TreeNode {
    const node: TreeNode = { children: [] };
    const self = this.markup.get(id);
    if (self) node.markup = self;
    const ranged: Markup[] = [];
    const empty: Markup[] = [];
    for (const m of this.children.get(id) ?? []) {
      if (isEmptyMarkup(m)) {
        if (m.at) {
          const at = this.blockAt.get(m.at) ?? -1;
          if (at < rng.lo || at > rng.hi) throw new InvalidPage("outside_parent", m.id);
        }
        empty.push(m);
        continue;
      }
      const s = this.span(m.id);
      if (s.lo < rng.lo || s.hi > rng.hi) throw new InvalidPage("outside_parent", m.id);
      ranged.push(m);
    }
    ranged.sort((a, b) => this.span(a.id).lo - this.span(b.id).lo);
    for (let i = 1; i < ranged.length; i++) {
      if (this.span(ranged[i]!.id).lo <= this.span(ranged[i - 1]!.id).hi) {
        throw new InvalidPage("overlap", ranged[i]!.id);
      }
    }
    const items: Item[] = [];
    let k = 0;
    for (let b = rng.lo; b <= rng.hi; ) {
      const next = ranged[k];
      if (next && this.span(next.id).lo === b) {
        const s = this.span(next.id);
        items.push({ node: this.build(next.id, s), first: s.lo });
        b = s.hi + 1;
        k++;
        continue;
      }
      items.push({ node: { block: this.page.blocks[b]!, children: [] }, first: b });
      b++;
    }
    const before = new Map<number, Markup[]>();
    const tail: Markup[] = [];
    for (const m of empty) {
      if (!m.at) {
        tail.push(m);
        continue;
      }
      // Items are in block order and cover rng, so the item holding at is
      // the last one that starts at or before it.
      const at = this.blockAt.get(m.at) ?? -1;
      let lo = 0;
      let hi = items.length;
      while (lo < hi) {
        const mid = (lo + hi) >>> 1;
        if (items[mid]!.first > at) hi = mid;
        else lo = mid + 1;
      }
      let idx = lo - 1;
      if (idx < 0) idx = items.length - 1;
      const list = before.get(idx);
      if (list) list.push(m);
      else before.set(idx, [m]);
    }
    items.forEach((it, i) => {
      for (const m of before.get(i) ?? []) node.children.push(this.build(m.id, { lo: 0, hi: -1 }));
      node.children.push(it.node);
    });
    for (const m of tail) node.children.push(this.build(m.id, { lo: 0, hi: -1 }));
    return node;
  }
}

/** Resolves the page's blocks and markup into one tree (spec 4.3). Throws {@link InvalidPage}. */
export function tree(page: Page): TreeNode {
  const b = new Builder(page);
  b.index();
  b.checkParents();
  return b.build("", { lo: 0, hi: page.blocks.length - 1 });
}

/** Returns the first reason the page is invalid (spec 12), or null. */
export function validate(page: Page): InvalidPage | null {
  try {
    tree(page);
  } catch (e) {
    if (e instanceof InvalidPage) return e;
    throw e;
  }
  const seen = new Set<string>();
  for (const a of page.actions ?? []) {
    if (seen.has(a.id)) return new InvalidPage("duplicate_id", a.id);
    seen.add(a.id);
  }
  return null;
}

/** Turns a tree back into blocks and markup (spec 4.4). Markup parents come from the tree. */
export function flatten(root: TreeNode): { blocks: Block[]; markup: Markup[] } {
  const blocks: Block[] = [];
  const markup: Markup[] = [];
  const walk = (n: TreeNode, parent: string): void => {
    n.children.forEach((c, i) => {
      if (c.block) {
        blocks.push(c.block);
        return;
      }
      if (!c.markup) return;
      const { parent: _p, start: _s, end: _e, at: _a, ...rest } = c.markup;
      const m: Markup = parent ? { ...rest, parent } : rest;
      markup.push(m);
      const before = blocks.length;
      walk(c, m.id);
      if (blocks.length > before) {
        m.start = blocks[before]!.id;
        m.end = blocks[blocks.length - 1]!.id;
      } else {
        const at = firstBlock(n.children.slice(i + 1));
        if (at) m.at = at;
      }
    });
  };
  walk(root, "");
  return { blocks, markup };
}

function firstBlock(nodes: TreeNode[]): string {
  for (const n of nodes) {
    if (n.block) return n.block.id;
    const id = firstBlock(n.children);
    if (id) return id;
  }
  return "";
}

/** Returns the node holding id and its parent, or null. */
export function findNode(root: TreeNode, id: string): { node: TreeNode; parent: TreeNode } | null {
  for (const c of root.children) {
    if (c.block?.id === id || c.markup?.id === id) return { node: c, parent: root };
    const f = findNode(c, id);
    if (f) return f;
  }
  return null;
}
