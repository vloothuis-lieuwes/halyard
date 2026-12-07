import { navigate, validPath, type Nav } from "./nav.js";
import type { SubmitQueue } from "./queue.js";
import { PageSession, type SessionOptions } from "./session.js";
import type { Action, NavItem, Page, Region, Screen, Shell } from "./types.js";

/** The most region entries a list holds (spec 10.2.1). */
export const MAX_REGIONS = 32;

/** The navigation rule of a region type (spec 10.2.5). A client that knows no rule resets. */
export type RegionRule = "push" | "reset";

/** Maps a region id to its region stack: the paths opened in it, oldest first, without the region's own path. */
export type RegionStacks = Record<string, string[]>;

/** Reports whether id matches `[a-z][a-z0-9-]*`. */
export function validRegionId(id: unknown): boolean {
  return typeof id === "string" && /^[a-z][a-z0-9-]*$/.test(id);
}

/**
 * The region entries of a screen whose page is page (spec 10.2.1): the
 * page's `regions`, else the shell's. It drops an entry with a bad or
 * repeated id, no type or a bad path, removes an empty path and keeps at
 * most {@link MAX_REGIONS}. It does not decode props.
 */
export function regionsOf(page: Page | null | undefined, shell: Shell | null | undefined): Region[] {
  const raw: unknown = page?.regions ?? shell?.regions ?? [];
  const list: unknown[] = Array.isArray(raw) ? raw : [];
  const out: Region[] = [];
  const seen = new Set<string>();
  for (const item of list) {
    if (out.length === MAX_REGIONS) break;
    if (typeof item !== "object" || item === null || Array.isArray(item)) continue;
    const r = item as Region;
    if (typeof r.id !== "string" || !validRegionId(r.id) || seen.has(r.id) || typeof r.type !== "string" || r.type === "") continue;
    if (r.path !== undefined && r.path !== null && typeof r.path !== "string") continue;
    if (r.path && !validPath(r.path)) continue;
    seen.add(r.id);
    const { path, ...rest } = r;
    out.push(path ? { ...rest, path } : rest);
  }
  return out;
}

/** Lists what is wrong with a list of region entries, for a strict check (spec 10.2.1). It holds no values. */
export function regionProblems(rs: readonly Region[]): string[] {
  const out: string[] = [];
  if (rs.length > MAX_REGIONS) out.push("regions: more than 32 entries");
  const seen = new Set<string>();
  for (const r of rs) {
    if (!validRegionId(r.id)) out.push("regions: an id breaks the grammar");
    else if (seen.has(r.id)) out.push("regions: an id is repeated");
    seen.add(r.id);
    if (!r.type) out.push("regions: an entry has no type");
    if (r.path && !validPath(r.path)) out.push("regions: a path breaks the path rules");
  }
  return out;
}

/** Reports whether paths a and b have the same part before `?` (spec 6.5.1, 10.2.3). */
export function samePage(a: string, b: string): boolean {
  return a.split("?")[0] === b.split("?")[0];
}

/**
 * Applies the user's activation of an action of kind `open` (spec 10.2.3).
 * regions are the current screen's entries, from is the region id of the
 * page the action is on (null for the screen), and depth that page's index
 * in from's region stack: -1 for the region's own path, undefined for the
 * top. Returns the new stacks of every region, or null when the client
 * opens `to` as a screen by intent (10.1). From a page in the region, a
 * `to` with the same part before `?` as that page replaces it in place and
 * keeps the pages above it; another `to` drops the pages above it and is
 * pushed. A bad `to` leaves the stacks unchanged. stacks is not changed.
 */
export function regionOpen(regions: readonly Region[], stacks: RegionStacks, from: string | null, a: Action, depth?: number): RegionStacks | null {
  const r = a.region ? regions.find((x) => x.id === a.region) : undefined;
  if (!r) return null;
  const out: RegionStacks = {};
  for (const x of regions) out[x.id] = [...(stacks[x.id] ?? [])];
  if (!a.to || !validPath(a.to)) return out;
  if (from !== r.id) {
    out[r.id] = [a.to];
    return out;
  }
  const st = out[r.id]!;
  const at = Math.min(depth ?? st.length - 1, st.length - 1);
  const shown = at >= 0 ? st[at] : r.path;
  if (shown && samePage(shown, a.to)) {
    if (at >= 0) st[at] = a.to;
    else out[r.id] = [a.to];
  } else {
    out[r.id] = [...st.slice(0, at + 1), a.to];
  }
  return out;
}

/**
 * The stacks after navigation to `to` from the page at depth in region
 * from (as for {@link regionOpen}), when `to` updates that page in place
 * (spec 10.2.3): it has the same part before `?` as that page. Null
 * otherwise, or when there is no such region. stacks is not changed.
 */
export function regionInPlace(regions: readonly Region[], stacks: RegionStacks, from: string, to: string, depth?: number): RegionStacks | null {
  const r = regions.find((x) => x.id === from);
  const st = stacks[from] ?? [];
  const at = Math.min(depth ?? st.length - 1, st.length - 1);
  const shown = at >= 0 ? st[at] : r?.path;
  if (!r || !shown || !validPath(to) || !samePage(shown, to)) return null;
  return regionOpen(regions, stacks, from, { id: "", kind: "open", label: "", scope: { level: "page" }, to, region: from }, at);
}

/**
 * Applies the user's activation of shell nav entry e (spec 10.2.3, nav
 * entries). Returns the new stacks of every region in regions, or null when
 * the client resets the screen stack to the entry's path instead: the entry
 * names no region of the screen, or task is true (the current entry of the
 * screen stack is a task). stacks is not changed.
 */
export function navOpen(regions: readonly Region[], stacks: RegionStacks, e: NavItem, task = false): RegionStacks | null {
  if (task || !e.region) return null;
  return regionOpen(regions, stacks, null, { id: "", kind: "open", label: e.label, scope: { level: "page" }, to: e.path, region: e.region });
}

/**
 * Applies navigation n from a page in a region whose type has rule rule
 * (spec 10.2.5). Returns the new screen stack and whether the region's top
 * page closes. A dismiss closes it; `until` has no effect. A `to` opens by
 * intent under `push` or for intent `task`, and otherwise replaces the stack with one drill
 * entry. A bad `to` ignores the whole navigation. stack is not changed.
 */
export function regionNavigate(rule: RegionRule | null | undefined, stack: readonly Screen[], n: Nav): { stack: Screen[]; close: boolean } {
  let out = stack.map((e) => ({ ...e }));
  if (n.to && !validPath(n.to)) return { stack: out, close: false };
  if (n.to) {
    out = rule === "push" || n.intent === "task" ? navigate(out, n.intent ? { to: n.to, intent: n.intent } : { to: n.to }, "") : [{ path: n.to }];
  }
  return { stack: out, close: n.dismiss === true };
}

/**
 * Returns the stacks of the entries of after when the screen changes from
 * before (spec 10.2.4): a region with the same id, type and path keeps its
 * stack; every other starts empty. stacks is not changed.
 */
export function regionKeep(before: readonly Region[], after: readonly Region[], stacks: RegionStacks): RegionStacks {
  const old = new Map(before.map((r) => [r.id, r]));
  const out: RegionStacks = {};
  for (const r of after) {
    const o = old.get(r.id);
    out[r.id] = o && o.type === r.type && (o.path ?? "") === (r.path ?? "") ? [...(stacks[r.id] ?? [])] : [];
  }
  return out;
}

/** One region as {@link RegionTracker} keeps it. */
export interface RegionState {
  region: Region;
  /** The region stack: paths opened in it, oldest first. */
  stack: string[];
  /** The path shown: the top of the stack, else the region's path, else null. */
  shown: string | null;
  /** The session of the shown page, or null. Submit from it without a `stack`. */
  session: PageSession | null;
  /** True when the region's own path was gone; it stays empty until the regions change (spec 10.2.6). */
  pathGone: boolean;
}

/**
 * Keeps the regions of the current screen, their region stacks and the
 * session of each region's shown page (spec 10.2.4). It closes the session
 * of a page it no longer shows. Subscribe to sessions yourself; call
 * {@link RegionTracker.gone} when a shown page is gone.
 */
export class RegionTracker {
  private list: RegionState[] = [];

  constructor(
    private readonly queue: SubmitQueue,
    private readonly opts: SessionOptions = {},
  ) {}

  /** The current regions in display order. */
  get regions(): readonly RegionState[] {
    return this.list;
  }

  /** The state of region id, or undefined. */
  get(id: string): RegionState | undefined {
    return this.list.find((s) => s.region.id === id);
  }

  /** The current region stacks. */
  stacks(): RegionStacks {
    return Object.fromEntries(this.list.map((s) => [s.region.id, [...s.stack]]));
  }

  /**
   * Call with the page of each new current screen and the shell. A page
   * that is still loading (null) keeps the regions. accept filters the
   * entries, for example to the region types the client renders.
   */
  follow(page: Page | null, shell: Shell | null, accept: (r: Region) => boolean = () => true): void {
    if (!page) return;
    const after = regionsOf(page, shell).filter(accept);
    const before = this.list.map((s) => s.region);
    const kept = regionKeep(before, after, this.stacks());
    const next = after.map((r): RegionState => {
      const old = this.get(r.id);
      const same = old && old.region.type === r.type && (old.region.path ?? "") === (r.path ?? "");
      if (old && same) return { ...old, region: r };
      return { region: r, stack: kept[r.id] ?? [], shown: null, session: null, pathGone: false };
    });
    this.swap(next);
  }

  /**
   * Opens action a (kind `open`) from the region from (null for the
   * screen). Returns false when the client should open `to` as a screen.
   */
  open(a: Action, from: string | null): boolean {
    const s = regionOpen(this.list.map((x) => x.region), this.stacks(), from, a);
    if (!s) return false;
    this.setStacks(s);
    return true;
  }

  /** Closes the top page of region id's stack. */
  closeTop(id: string): void {
    const st = this.get(id);
    if (!st || !st.stack.length) return;
    this.setStacks({ ...this.stacks(), [id]: st.stack.slice(0, -1) });
  }

  /** Removes the shown page of region id after a 403, 404, 410 or `gone` (spec 10.2.6). */
  gone(id: string): void {
    const st = this.get(id);
    if (!st) return;
    if (st.stack.length) {
      this.closeTop(id);
      return;
    }
    this.swap(this.list.map((x) => (x === st ? { ...x, pathGone: true } : x)));
  }

  /** Closes every region session. */
  close(): void {
    for (const s of this.list) s.session?.close();
    this.list = [];
  }

  private setStacks(stacks: RegionStacks): void {
    this.swap(this.list.map((s) => ({ ...s, stack: stacks[s.region.id] ?? [] })));
  }

  /**
   * Installs next and opens or closes sessions so each region has the
   * session of its shown path. next is installed before old sessions
   * close: a listener that a close calls sees the new regions, not the
   * closing session, and does not swap again.
   */
  private swap(next: RegionState[]): void {
    const keep = new Set<PageSession>();
    for (const s of next) {
      const shown = s.stack.length ? s.stack[s.stack.length - 1]! : s.pathGone ? null : (s.region.path ?? null);
      if (shown !== s.shown || (shown && !s.session)) {
        s.shown = shown;
        s.session = shown ? new PageSession(this.queue, shown, this.opts) : null;
      }
      if (s.session) keep.add(s.session);
    }
    const old = this.list;
    this.list = next;
    for (const s of old) if (s.session && !keep.has(s.session)) s.session.close();
  }
}
