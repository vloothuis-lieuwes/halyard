import { menuEntries, menuKeys, outline, tree, validate, type Action, type Block, type Link, type Markup, type Mark, type Page, type TreeNode } from "@sourcehaven/halyard";
import type { PageContext } from "./context.js";

/**
 * What {@link HalyardAppElement.inspect} returns for an element: the item
 * under it and the page it belongs to, as a plain JSON copy. The keys carry
 * a number because DevTools sorts property names, and the selection should
 * come first.
 */
export interface Inspection {
  "0 selected"?: Selected;
  /** The menu entry under the element, when it is on the menu page (spec 10.6). */
  "0 entry"?: EntryInfo;
  "1 page"?: PageInfo;
  "2 outline"?: string;
  "3 invalid"?: string;
  "4 json"?: Page;
  /** The element belongs to a view that is leaving the screen. */
  leaving?: true;
  /** No Halyard view holds the element. */
  none?: true;
}

export interface Selected {
  kind: "block" | "markup" | "mark";
  item: Block | Markup | Mark;
  /** The block a mark belongs to. */
  block?: string;
  actions: Action[];
  fieldActions?: Record<string, Action[]>;
  /** Drop action id to the markup ids the block may be dropped on. */
  dropTargets?: Record<string, string[]>;
  links?: Link[];
  /** Enclosing markup ids, outermost first. */
  within: string[];
}

/** A menu entry as the client reads it (spec 10.4, 10.6). */
export interface EntryInfo {
  id: string;
  label: string;
  path: string;
  /** The entry action's id. */
  action: string;
  region?: string;
  intent?: string;
  /** Its usable navigation key. */
  key?: string;
  /** It is marked as the current entry. */
  current?: true;
}

export interface PageInfo {
  title: string;
  path: string;
  position: string;
  lens?: string;
  /** The data-hy-screen key of the view. */
  screen: string;
  region?: string;
  /** The view is the menu page (spec 10.6). */
  menu?: true;
  /** The view shows a page that is not the live one, such as a held page while another loads. */
  stale?: true;
}

/** Where a view is drawn: its key, its context, and whether it is stale. */
export interface DrawnView {
  key: string;
  ctx: PageContext;
  region?: string;
  menu?: boolean;
  stale?: boolean;
}

/** Selector of the elements that stand for one item on the page. */
export const ITEM_SELECTOR = "[data-hy-mark],[data-hy-id],[data-hy-input],[data-hy-form]";

/** Selector of the menu page's area (spec 10.6). */
export const MENU_SELECTOR = "[data-hy-menu]";

/**
 * The nearest element at or above el that matches selector, walking out of
 * shadow roots, or null.
 */
export function closestDeep(el: Element | null, selector: string): Element | null {
  let n: Element | null = el;
  while (n) {
    const hit = n.closest(selector);
    if (hit) return hit;
    const root = n.getRootNode();
    n = root instanceof ShadowRoot ? root.host : null;
  }
  return null;
}

/** Builds the inspection of el, drawn in view. */
export function inspection(view: DrawnView, el: Element | null): Inspection {
  const page = view.ctx.session.page;
  if (!page) return copy({ "1 page": info(view, null) });
  const out: Inspection = {};
  const sel = selected(view.ctx, page, el);
  if (sel) out["0 selected"] = sel;
  const entry = view.menu && sel?.kind === "block" ? entryInfo(view.ctx, (sel.item as Block).id) : null;
  if (entry) out["0 entry"] = entry;
  out["1 page"] = info(view, page);
  const bad = validate(page);
  out["2 outline"] = bad ? "" : outline(page);
  if (bad) out["3 invalid"] = `${bad.code} (${bad.id})`;
  out["4 json"] = page;
  return copy(out);
}

function info(view: DrawnView, page: Page | null): PageInfo {
  const i: PageInfo = {
    title: page?.title ?? "",
    path: page?.path ?? view.ctx.session.path,
    position: page?.position ?? "",
    screen: view.key,
  };
  if (page?.lens) i.lens = page.lens;
  if (view.region) i.region = view.region;
  if (view.menu) i.menu = true;
  if (view.stale) i.stale = true;
  return i;
}

/** The menu entry of block id on the menu page ctx shows, or null when the block is no entry. */
function entryInfo(ctx: PageContext, id: string): EntryInfo | null {
  const r = ctx.resolver;
  if (!r) return null;
  const entries = menuEntries(r);
  const e = entries.find((x) => x.id === id);
  if (!e) return null;
  const out: EntryInfo = { id: e.id, label: e.label, path: e.path, action: e.action.id };
  if (e.action.region) out.region = e.action.region;
  if (e.action.intent) out.intent = e.action.intent;
  const key = [...menuKeys(entries)].find(([k, p]) => k === e.action.key && p === e.path)?.[0];
  if (key) out.key = key;
  if (ctx.currentEntry === id) out.current = true;
  return out;
}

/** The item el stands for, with what the client offers on it. */
function selected(ctx: PageContext, page: Page, el: Element | null): Selected | null {
  const at = closestDeep(el, ITEM_SELECTOR);
  if (!at) return null;
  const id = at.getAttribute("data-hy-mark") || at.getAttribute("data-hy-id") || at.getAttribute("data-hy-input") || at.getAttribute("data-hy-form");
  if (!id) return null;
  const r = ctx.resolver;
  const parents = parentsOf(page);
  const within = (start: string): string[] => {
    const out: string[] = [];
    for (let p = parents.get(start); p; p = parents.get(p)) out.unshift(p);
    return out;
  };
  const block = page.blocks.find((b) => b.id === id);
  if (block) {
    const actions = r?.blockActions(id) ?? [];
    const s: Selected = { kind: "block", item: block, actions, within: within(id) };
    const fields: Record<string, Action[]> = {};
    for (const f of (block.class ? page.classes?.[block.class]?.edit : undefined) ?? []) {
      const fa = r?.fieldActions(id, f) ?? [];
      if (fa.length) fields[f] = fa;
    }
    if (Object.keys(fields).length) s.fieldActions = fields;
    const drops: Record<string, string[]> = {};
    for (const a of actions) if (a.scope.level === "gesture" && a.scope.gesture === "drop") drops[a.id] = r?.dropTargets(a.id, id) ?? [];
    if (Object.keys(drops).length) s.dropTargets = drops;
    const links = (page.links ?? []).filter((l) => l.from === id || l.to === id);
    if (links.length) s.links = links;
    return s;
  }
  const m = (page.markup ?? []).find((x) => x.id === id);
  if (m) return { kind: "markup", item: m, actions: r?.markupActions(id) ?? [], within: within(id) };
  for (const b of page.blocks) {
    const mark = r?.marksOf(b.id).find((x) => x.id === id);
    if (!mark) continue;
    return { kind: "mark", item: mark, block: b.id, actions: r?.markActions(id) ?? [], within: [...within(b.id), b.id] };
  }
  return null;
}

/** The enclosing markup id of every block and markup entry, from the tree; empty on an invalid page. */
function parentsOf(page: Page): Map<string, string> {
  const out = new Map<string, string>();
  let root: TreeNode;
  try {
    root = tree(page);
  } catch {
    return out;
  }
  const walk = (n: TreeNode, parent: string): void => {
    for (const c of n.children) {
      const id = c.block?.id ?? c.markup!.id;
      if (parent) out.set(id, parent);
      if (c.markup) walk(c, c.markup.id);
    }
  };
  walk(root, "");
  return out;
}

/** A deep copy with no live objects, so the viewer runs no getter and edits reach nothing. */
function copy<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}
