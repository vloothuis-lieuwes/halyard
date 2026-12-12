import { navigate, validNavKey, validPath } from "./nav.js";
import { regionOpen, type RegionStacks } from "./regions.js";
import type { Resolver } from "./resolver.js";
import { type Action, type Page, type Region, type Screen, type Shell } from "./types.js";

/** The most main entries a client honours (spec 10.6). */
export const MAX_MAIN_ENTRIES = 3;

/** One entry of a menu page (spec 10.6). */
export interface MenuEntry {
  /** The id of the block. */
  id: string;
  /** The block label; a block without one is no entry (spec 3). */
  label: string;
  /** The filled `to` of the entry action. */
  path: string;
  /** The entry action: the first offered open action of level `block` on the block. */
  action: Action;
}

/**
 * The menu of a screen whose page is page (spec 10.6): the page's `menu`,
 * else the shell's. A `menu` that breaks the path rules of 10.1 counts as
 * absent. Null when the screen has no menu. Pass only the page of a screen:
 * a `menu` on a region page or a menu page is ignored.
 */
export function menuOf(shell: Shell | null | undefined, page: Page | null | undefined): string | null {
  for (const m of [page?.menu, shell?.menu]) if (typeof m === "string" && validPath(m)) return m;
  return null;
}

/**
 * Lists what is wrong with the `menu` of a shell or a screen's page, for a
 * strict check (spec 10.6). It holds no values.
 */
export function menuPathProblems(x: { menu?: unknown } | null | undefined): string[] {
  const m = x?.menu;
  if (m === undefined) return [];
  return typeof m === "string" && validPath(m) ? [] : ["menu: the path breaks the path rules"];
}

/**
 * The entry action of block id on the menu page of r (spec 10.6): the first
 * action of the page that is offered on the block, has kind `open`, is not
 * a query form and has scope level `block`. Null when there is none.
 */
function entryAction(r: Resolver, id: string): Action | null {
  for (const a of r.blockActions(id)) {
    if (a.kind === "open" && a.scope.level === "block" && !r.isQueryForm(a)) return a;
  }
  return null;
}

/**
 * The entries of the menu page of r, in block order (spec 10.6). A block
 * whose entry action has a filled `to` that breaks the path rules of 10.1
 * gives no entry; it does not fall back to a later action.
 */
export function menuEntries(r: Resolver): MenuEntry[] {
  const out: MenuEntry[] = [];
  for (const b of r.page.blocks) {
    const a = entryAction(r, b.id);
    if (!a) continue;
    const path = r.fill(a, b.id);
    if (path === null || !validPath(path) || !b.label) continue;
    out.push({ id: b.id, label: b.label, path, action: a });
  }
  return out;
}

/** Whether e is a main entry before the limit: weight `main`, no region, intent other than `task` (spec 10.6). */
function isMain(e: MenuEntry): boolean {
  return e.action.weight === "main" && !e.action.region && e.action.intent !== "task";
}

/**
 * The main entries a client honours (spec 10.6): at most
 * {@link MAX_MAIN_ENTRIES} main entries, in block order, each with a path
 * no earlier one has. Takes the menu page's resolver or its entries.
 */
export function mainEntries(src: Resolver | readonly MenuEntry[]): MenuEntry[] {
  const entries = Array.isArray(src) ? (src as readonly MenuEntry[]) : menuEntries(src as Resolver);
  const out: MenuEntry[] = [];
  const seen = new Set<string>();
  for (const e of entries) {
    if (out.length === MAX_MAIN_ENTRIES) break;
    if (!isMain(e) || seen.has(e.path)) continue;
    seen.add(e.path);
    out.push(e);
  }
  return out;
}

/**
 * The usable navigation keys of a menu page, from key to path (spec 10.4):
 * the valid `key` of each entry action, taken from the first entry in
 * block order that carries it. Takes the menu page's resolver or its
 * entries.
 */
export function menuKeys(src: Resolver | readonly MenuEntry[]): Map<string, string> {
  const entries = Array.isArray(src) ? (src as readonly MenuEntry[]) : menuEntries(src as Resolver);
  const out = new Map<string, string>();
  for (const e of entries) if (validNavKey(e.action.key) && !out.has(e.action.key)) out.set(e.action.key, e.path);
  return out;
}

/**
 * Lists what is wrong with a menu page, for a strict check (spec 10.6): a
 * block whose entry action breaks the path rules, and more than
 * {@link MAX_MAIN_ENTRIES} main entries. It holds no values.
 */
export function menuProblems(r: Resolver): string[] {
  const out: string[] = [];
  for (const b of r.page.blocks) {
    const a = entryAction(r, b.id);
    if (!a) continue;
    const path = r.fill(a, b.id);
    if (path !== null && !validPath(path)) out.push("menu: an entry path breaks the path rules");
    else if (path !== null && !b.label) out.push("menu: an entry has no label");
  }
  if (tooManyMainEntries(r)) out.push("menu: more than 3 main entries");
  return out;
}

/**
 * Whether a menu page has more than {@link MAX_MAIN_ENTRIES} main entries,
 * counted before the limit and before repeated paths are removed (spec
 * 10.6). Takes the menu page's resolver or its entries.
 */
export function tooManyMainEntries(src: Resolver | readonly MenuEntry[]): boolean {
  const entries = Array.isArray(src) ? (src as readonly MenuEntry[]) : menuEntries(src as Resolver);
  return entries.filter(isMain).length > MAX_MAIN_ENTRIES;
}

/**
 * The entry a client marks as current for the screen at path (spec 10.6):
 * the entry whose path, without its query, equals path without its query,
 * else the one whose path is the longest prefix of it followed by `/`. With
 * a tie, the first. An entry whose action has `region` is never current.
 */
export function currentEntry(entries: readonly MenuEntry[], path: string): MenuEntry | null {
  const here = path.split("?")[0]!;
  let best: MenuEntry | null = null;
  let len = -1;
  for (const e of entries) {
    if (e.action.region) continue;
    const p = e.path.split("?")[0]!;
    const n = p === here ? Infinity : here.startsWith(p + "/") ? p.length : -1;
    if (n > len) {
      best = e;
      len = n;
    }
  }
  return best;
}

/**
 * Applies the user's activation of menu entry e to the regions of the
 * current screen (spec 10.6, "Choosing an entry"). Returns the new stacks
 * of every region in regions, or null when the entry opens as a screen
 * instead (see {@link menuNavigate}): its action names no region of the
 * screen, or task is true (the current entry of the screen stack is a
 * task). stacks is not changed.
 */
export function menuOpen(regions: readonly Region[], stacks: RegionStacks, e: Pick<MenuEntry, "path" | "action">, task = false): RegionStacks | null {
  const region = e.action.region;
  if (task || !region) return null;
  return regionOpen(regions, stacks, null, { id: "", kind: "open", label: "", scope: { level: "page" }, to: e.path, region });
}

/**
 * The screen stack after the user chooses menu entry e as a screen (spec
 * 10.6): with intent `task` it opens the path as a task on stack;
 * otherwise the stack becomes one entry, the path. stack is not changed.
 */
export function menuNavigate(stack: readonly Screen[], e: Pick<MenuEntry, "path" | "action">): Screen[] {
  if (e.action.intent === "task") return navigate(stack, { to: e.path, intent: "task" }, "");
  return [{ path: e.path }];
}
