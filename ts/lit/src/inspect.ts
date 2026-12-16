import {
  FIELD_LIST,
  Resolver as BaseResolver,
  isLayout,
  isTypeName,
  menuEntries,
  menuKeys,
  outline,
  pageFacts,
  tree,
  validate,
  type Action,
  type Block,
  type Class,
  type DecodeProblem,
  type Decoration,
  type Link,
  type Markup,
  type Mark,
  type Page,
  type Problem,
  type Resolver,
  type ShownFact,
  type Target,
  type TreeNode,
} from "@sourcehaven/halyard";
import type { PageContext } from "./context.js";
import { diffOf, editsOf, lensDiff, type MemberDiff } from "./edit.js";
import type { Renderers } from "./renderers.js";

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
  /** A snapshot for DevTools. Never include submitted values. */
  "5 session"?: {
    stream: PageContext["session"]["stream"];
    isStatic: boolean;
    confirmedPosition?: string;
    overlaid: boolean;
    history?: readonly string[];
    pending: { action: string; subjects: string[]; fields: string[] }[];
  };
  /** The element belongs to a view that is leaving the screen. */
  leaving?: true;
  /** No Halyard view holds the element. */
  none?: true;
}

/** The item under an element, described in Halyard's terms. */
export interface Selected {
  kind: "block" | "markup" | "mark";
  id: string;
  /** The block type or markup kind, as sent. Empty for a mark. */
  type: string;
  /** The label as sent. A block without one is named by its id; markup without one is layout. */
  label?: string;
  /** Markup without a label (spec 4.6). */
  layout?: true;
  /** How this client draws the item. */
  render: Rendering;
  /** The app's view functions for the type, by role, with their names: the browser can show their source. */
  views?: ViewRef[];
  /** The props as sent, one row per member, with the manifest type where the catalog knows it. */
  props: PropRow[];
  /** The decoded `halyard.field` entries of the item's field lists (spec 17). */
  fields?: FieldRow[];
  /** The decorations as sent, outermost first, with whether this client draws each (spec 20.3). */
  decor?: DecorRow[];
  tree: Place;
  /** Every action of the page at this item's levels whose target matches it, offered or not. */
  actions: ActionRow[];
  /** The class the item names, with its capabilities (spec 6.3). */
  class?: ClassInfo;
  /** Version tokens per field (spec 3). */
  v?: Record<string, string>;
  /** The marks of a block that the client keeps (spec 3.1). */
  marks?: Mark[];
  /** The block a mark belongs to. */
  block?: string;
  links?: Link[];
  /** The inspector's local edits of the item, per changed member. */
  edited?: MemberDiff[];
  /** The item as drawn: as sent, with the inspector's edits when it has any. */
  item: Block | Markup | Mark;
}

/** An app's view function for a type: `kind` and `name` find it with {@link Renderers.viewOf}. */
export interface ViewRef {
  kind: "block" | "markup" | "place" | "link" | "lens" | "decoration";
  name: string;
  /** The function's own name, or "" for an anonymous one. */
  fn: string;
}

export interface Rendering {
  /**
   * `view`: a registered view drew it. `core`: the client's own view of a
   * baseline type drew it. `label`: markup whose view drew nothing shows
   * its label. `layout`: layout markup, which draws no header (spec 4.6).
   * `unsupported`: it shows as unsupported. `lens`: the page's lens drew
   * it by its own means, not through a registered view. `unknown`: the
   * last render did not record it, such as an item a registered layout
   * draws itself or one that is not on screen.
   */
  by: "view" | "core" | "label" | "layout" | "lens" | "unsupported" | "unknown";
  /** Why it is unsupported. */
  why?: "not a type name" | "unknown type" | "no view registered" | "props do not decode" | "the view drew nothing or failed";
  /** What decoding the props found (spec/manifest.md 4.1). */
  problems?: DecodeProblem[];
}

export interface PropRow {
  key: string;
  /** The member's manifest type, such as `string` or `list<halyard.field>`. */
  type?: string;
  value: unknown;
}

export interface FieldRow {
  /** The prop that holds the field list. */
  prop: string;
  field: string;
  label: string;
  value: string;
  kind?: string;
  raw?: string;
  currency?: string;
}

export interface DecorRow {
  name: string;
  props?: Record<string, unknown>;
  drawn: boolean;
  /** The app's view function of the decoration. */
  view?: ViewRef;
  why?: "not a type name" | "not drawn by this client" | "does not apply here" | "props do not decode";
}

/** Where the item sits in the tree (spec 4.3). */
export interface Place {
  /** Enclosing items, outermost first: markup, and for a mark its block. */
  parents: TreeRef[];
  /** The item's place among its parent's children, from 0; -1 for a mark. */
  index: number;
  /** How many children its parent has. */
  siblings: number;
  /** The children of markup, in tree order. */
  children: TreeRef[];
}

export interface TreeRef {
  id: string;
  kind: "block" | "markup";
  type: string;
  label?: string;
  layout?: true;
}

/** One action as it concerns an item or the page. */
export interface ActionRow {
  id: string;
  label: string;
  kind: string;
  level: string;
  target?: string | Record<string, unknown>;
  field?: string;
  gesture?: string;
  weight?: string;
  confirm?: string;
  key?: string;
  to?: string;
  /** `to` with its placeholders filled for this subject. */
  filled?: string;
  intent?: string;
  region?: string;
  /** The client offers it here now. */
  offered: boolean;
  /** Why it is not offered, or why it would not run now. */
  why?: string;
  /** A submit of it waits for its outcome. */
  running?: true;
  /** For a drop gesture: the markup ids the item may be dropped on. */
  drops?: string[];
  /** Offered only because of the inspector's edits: the page as sent does not offer it here. */
  byEdit?: true;
}

export interface ClassInfo extends Class {
  id: string;
  /** The page has no class of this id, so the item has no capabilities. */
  missing?: true;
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
  /** The core version the page names. */
  halyard?: string;
  subject?: string;
  lens?: string;
  /** What the last render drew the page with: its lens, a registered layout or the list (the outline's order). */
  drawnWith?: "lens" | "layout" | "list";
  /** The app's view function of the lens. */
  lensView?: ViewRef;
  /** The data-hy-screen key of the view. */
  screen: string;
  region?: string;
  /** The view is the menu page (spec 10.6). */
  menu?: true;
  /** The view shows a page that is not the live one, such as a held page while another loads. */
  stale?: true;
  /** The facts the client shows, cleaned and cut (spec 2.2). */
  facts?: ShownFact[];
  warnings?: Problem[];
  /** What the client reports about the page: facts it cut, refused submits, warnings of stored submits. */
  problems?: ReportedProblem[];
  /** The page-level actions, offered or not. */
  actions?: ActionRow[];
  /** What is wrong with the page as this client sees it. */
  health?: Finding[];
  /** How many items the inspector's edits change; the page shows local edits and sends no submit. */
  edited?: number;
  /** The inspector's edit of the page's lens. */
  lensEdit?: MemberDiff;
}

/** One problem of a page as this client sees it, for the toolbar's health badge. */
export interface Finding {
  level: "error" | "warning" | "info";
  code: "invalid" | "unsupported" | "reading" | "decoration" | "action-unused" | "facts" | "refused" | "drawn-by-lens" | "not-recorded" | "truncated";
  /** The block, markup entry or action it is about. */
  id?: string;
  message: string;
  /** On a `truncated` finding: the errors and warnings among the findings left out. */
  more?: { error: number; warning: number };
  /** About an item the inspector edited: it may come from the edit, so the toolbar's badge does not count it. */
  edited?: true;
}

/** The findings of one drawn view. */
export interface ViewHealth {
  screen: string;
  region?: string;
  path: string;
  findings: Finding[];
}

export interface ReportedProblem extends Problem {
  /** `facts`: reading the facts. `refused`: a refused submit. `stored`: a warning of a stored submit. */
  source: "facts" | "refused" | "stored";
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

/** A copy of each page, made once, for brief inspections. */
const copies = new WeakMap<Page, Page>();

/**
 * Builds the inspection of el, drawn in view. A brief one has only the
 * page's identity and JSON, for tools that look up many elements per
 * frame; its JSON is shared between calls and must not be changed.
 */
export function inspection(view: DrawnView, el: Element | null, brief = false): Inspection {
  const page = view.ctx.session.page;
  if (!page) return copy({ "1 page": info(view, null) });
  if (brief) {
    let json = copies.get(page);
    if (!json) {
      json = copy(page);
      copies.set(page, json);
    }
    return { "1 page": copy(base(view, page)), "4 json": json };
  }
  const out: Inspection = {};
  const sel = selected(view, page, el);
  if (sel) out["0 selected"] = sel;
  const entry = view.menu && sel?.kind === "block" ? entryInfo(view.ctx, (sel.item as Block).id) : null;
  if (entry) out["0 entry"] = entry;
  out["1 page"] = info(view, page);
  const bad = validate(page);
  out["2 outline"] = bad ? "" : outline(page);
  if (bad) out["3 invalid"] = `${bad.code} (${bad.id})`;
  out["4 json"] = page;
  const session = view.ctx.session;
  const history = session.history;
  out["5 session"] = {
    stream: session.stream,
    isStatic: session.isStatic,
    confirmedPosition: session.confirmed?.position,
    overlaid: session.overlaid,
    ...(history ? { history } : {}),
    pending: session.pending.map((s) => ({
      action: s.action,
      subjects: s.subjects ?? (s.subject ? [s.subject] : []),
      fields: [...new Set([s.preconditions, ...Object.values(s.subjectPreconditions ?? {})]
        .flatMap((pre) => Object.keys(pre ?? {})))],
    })),
  };
  return copy(out);
}

/** The page's identity and where it is drawn. */
function base(view: DrawnView, page: Page | null): PageInfo {
  const i: PageInfo = {
    title: page?.title ?? "",
    path: page?.path ?? view.ctx.session.path,
    position: page?.position ?? "",
    screen: view.key,
  };
  if (page?.halyard) i.halyard = page.halyard;
  if (page?.subject) i.subject = page.subject;
  if (page?.lens) {
    i.lens = page.lens;
    const v = viewRef(view.ctx.renderers, "lens", page.lens);
    if (v) i.lensView = v;
  }
  if (page && view.ctx.drawnWith) i.drawnWith = view.ctx.drawnWith;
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

function info(view: DrawnView, page: Page | null): PageInfo {
  const i = base(view, page);
  if (!page) return i;
  const { facts, problems: factProblems } = pageFacts(page);
  if (facts.length) i.facts = facts;
  if (Array.isArray(page.warnings) && page.warnings.length) i.warnings = page.warnings;
  const s = view.ctx.session;
  const reported: ReportedProblem[] = [
    ...factProblems.map((p): ReportedProblem => ({ source: "facts", code: p.code, path: p.path })),
    ...s.problems.map((p): ReportedProblem => ({ source: "refused", ...p })),
    ...s.warnings.map((p): ReportedProblem => ({ source: "stored", ...p })),
  ];
  if (reported.length) i.problems = reported;
  const r = view.ctx.resolver;
  if (r) {
    const rows = actionRows(view, r, page, "", new Set(r.pageActions().map((a) => a.id)), () => null, page.subject ?? "");
    if (rows.length) i.actions = rows;
  }
  const h = health(view);
  if (h.length) i.health = h;
  const edits = editsOf(s);
  if (edits) {
    i.edited = edits.items.size;
    const l = lensDiff(s);
    if (l) i.lensEdit = l;
  }
  return i;
}

/** The most findings one view reports; the rest are counted in one `truncated` finding. */
export const MAX_FINDINGS = 500;

/** Findings that depend on the page and the registered views, by page. */
const pageFindings = new WeakMap<Page, { renderers: Renderers; version: number; findings: Finding[] }>();
/** Findings that depend on how the page was drawn, by context, for one state of drawnAs. */
const drawFindings = new WeakMap<PageContext, { page: Page; version: number; findings: Finding[] }>();

/**
 * What is wrong with the page of view as this client sees it: items shown
 * as unsupported, tolerant-reading reports, ignored decorations, actions it
 * can never run, fact problems and refused submits. An invalid page gives
 * only that. Cached per page and per render, so a toolbar may ask often.
 */
export function health(view: DrawnView): Finding[] {
  const ctx = view.ctx;
  const page = ctx.session.page;
  if (!page) return [];
  const rs = ctx.renderers;
  let fixed = pageFindings.get(page);
  if (!fixed || fixed.renderers !== rs || fixed.version !== rs.version) {
    fixed = { renderers: rs, version: rs.version, findings: findingsOfPage(ctx, page) };
    pageFindings.set(page, fixed);
  }
  let drawn = drawFindings.get(ctx);
  if (!drawn || drawn.page !== page || drawn.version !== ctx.drawnAs.version) {
    drawn = { page, version: ctx.drawnAs.version, findings: findingsOfDraw(ctx, page) };
    drawFindings.set(ctx, drawn);
  }
  const edits = editsOf(ctx.session);
  const tag = (list: Finding[]): Finding[] => (edits ? list.map((f) => (f.id && edits.items.has(f.id) ? { ...f, edited: true } : f)) : list);
  const refused = ctx.session.problems.map((p): Finding => ({ level: "info", code: "refused", ...(p.subject ? { id: p.subject } : {}), message: `refused: ${p.code}${p.detail ? `: ${p.detail}` : ""}` }));
  const all = tag([...drawn.findings, ...fixed.findings, ...refused]);
  const rank = { error: 0, warning: 1, info: 2 };
  all.sort((a, b) => rank[a.level] - rank[b.level]);
  if (all.length <= MAX_FINDINGS) return all;
  const rest = all.slice(MAX_FINDINGS);
  const more = { error: rest.filter((f) => f.level === "error").length, warning: rest.filter((f) => f.level === "warning").length };
  return [...all.slice(0, MAX_FINDINGS), { level: "info", code: "truncated", message: `${rest.length} more findings not shown`, more }];
}

function findingsOfPage(ctx: PageContext, page: Page): Finding[] {
  const out: Finding[] = [];
  const bad = validate(page);
  if (bad) out.push({ level: "error", code: "invalid", id: bad.id, message: `page is invalid: ${bad.code}` });
  for (const p of pageFacts(page).problems) out.push({ level: "warning", code: "facts", message: `facts ${p.path}: ${p.code}` });
  if (bad) return out;
  const rs = ctx.renderers;
  const items: [("block" | "markup"), Block | Markup][] = [
    ...page.blocks.map((b): ["block", Block] => ["block", b]),
    ...(page.markup ?? []).map((m): ["markup", Markup] => ["markup", m]),
  ];
  for (const [k, item] of items) {
    const type = k === "block" ? (item as Block).type : (item as Markup).kind;
    if (isTypeName(type) && rs.catalog.kind(type) === k) {
      const d = rs.catalog.decode(k, type, item.props ?? {});
      for (const p of d?.ok ? d.problems : []) out.push({ level: "warning", code: "reading", id: item.id, message: `${type} prop ${p.path || "(props)"}: ${p.code}` });
    }
    for (const d of decorRows(rs, k, type, item.decor) ?? []) {
      if (!d.drawn) out.push({ level: "info", code: "decoration", id: item.id, message: `decoration ${d.name} ignored: ${d.why}` });
    }
  }
  const r = ctx.resolver;
  for (const a of Array.isArray(page.actions) ? page.actions : []) {
    const why = a && typeof a === "object" && a.scope && r ? r.whyNotRun(a) : null;
    if (why) out.push({ level: "warning", code: "action-unused", id: a.id, message: `action ${a.id} never offered: ${why}` });
  }
  return out;
}

function findingsOfDraw(ctx: PageContext, page: Page): Finding[] {
  if (validate(page)) return [];
  const out: Finding[] = [];
  let byLens = 0;
  let unrecorded = 0;
  const check = (k: "block" | "markup", item: Block | Markup): void => {
    const r = rendering(ctx, k, item);
    if (r.by === "unsupported") out.push({ level: "error", code: "unsupported", id: item.id, message: `${k === "block" ? (item as Block).type : (item as Markup).kind} shown as unsupported: ${r.why}` });
    else if (r.by === "lens") byLens++;
    else if (r.by === "unknown") unrecorded++;
  };
  for (const b of page.blocks) check("block", b);
  for (const m of page.markup ?? []) check("markup", m);
  // Neither is an error: the inspector shows the item's data either way.
  const n = (k: number): string => (k === 1 ? "1 item is" : `${k} items are`);
  if (byLens) out.push({ level: "info", code: "drawn-by-lens", message: `${n(byLens)} drawn by the lens itself, not by a registered view. This is normal for a lens and not an error.` });
  if (unrecorded) out.push({ level: "info", code: "not-recorded", message: `${n(unrecorded)} drawn by ${ctx.drawnWith === "layout" ? "the page layout itself" : "no registered view"}, or not on screen, so the inspector cannot say what drew ${unrecorded === 1 ? "it" : "them"}. This is not an error.` });
  return out;
}

/** The item el stands for, with what the client offers on it. */
function selected(view: DrawnView, page: Page, el: Element | null): Selected | null {
  const at = closestDeep(el, ITEM_SELECTOR);
  if (!at) return null;
  const id = at.getAttribute("data-hy-mark") || at.getAttribute("data-hy-id") || at.getAttribute("data-hy-input") || at.getAttribute("data-hy-form");
  if (!id) return null;
  const ctx = view.ctx;
  const r = ctx.resolver;
  const t = treeOf(page);
  const parents = (start: string): TreeRef[] => {
    const out: TreeRef[] = [];
    for (let p = t.parent.get(start); p; p = t.parent.get(p)) out.unshift(ref(t.nodes.get(p)!));
    return out;
  };
  const block = page.blocks.find((b) => b.id === id);
  if (block) {
    const cls = block.class ? page.classes?.[block.class] : undefined;
    const s: Selected = {
      kind: "block",
      id,
      type: block.type,
      render: rendering(ctx, "block", block),
      props: propRows(block.props, ctx.renderers.catalog.propTypes(block.type)),
      tree: place(t, id, parents(id)),
      actions: r ? blockRows(view, r, page, block) : [],
      item: block,
    };
    if (block.label !== undefined) s.label = block.label;
    const vs = viewRefs(ctx.renderers, ["block"], block.type);
    if (vs.length) s.views = vs;
    const fields = fieldRows(ctx.renderers, block);
    if (fields.length) s.fields = fields;
    const decor = decorRows(ctx.renderers, "block", block.type, block.decor);
    if (decor) s.decor = decor;
    if (block.class) s.class = classInfo(block.class, cls);
    if (block.v && Object.keys(block.v).length) s.v = block.v;
    const ms = r?.marksOf(id) ?? [];
    if (ms.length) s.marks = ms;
    const links = (Array.isArray(page.links) ? page.links : []).filter((l) => l && (l.from === id || l.to === id));
    if (links.length) s.links = links;
    markEdits(ctx, s);
    return s;
  }
  const m = (page.markup ?? []).find((x) => x.id === id);
  if (m) {
    const s: Selected = {
      kind: "markup",
      id,
      type: m.kind,
      render: rendering(ctx, "markup", m),
      props: propRows(m.props, null),
      tree: place(t, id, parents(id)),
      actions: r ? actionRows(view, r, page, m.id, new Set(r.markupActions(m.id).map((a) => a.id)), () => null) : [],
      item: m,
    };
    if (m.label !== undefined) s.label = m.label;
    const vs = viewRefs(ctx.renderers, ["markup", "place"], m.kind);
    if (vs.length) s.views = vs;
    if (isLayout(m)) s.layout = true;
    const decor = decorRows(ctx.renderers, "markup", m.kind, m.decor);
    if (decor) s.decor = decor;
    if (m.v && Object.keys(m.v).length) s.v = m.v;
    markEdits(ctx, s);
    return s;
  }
  for (const b of page.blocks) {
    const mark = r?.marksOf(b.id).find((x) => x.id === id);
    if (!mark) continue;
    const cls = mark.class ? page.classes?.[mark.class] : undefined;
    const s: Selected = {
      kind: "mark",
      id,
      type: "",
      label: mark.label,
      render: { by: "core" },
      props: [],
      tree: { parents: [...parents(b.id), ref(t.nodes.get(b.id) ?? { block: b, children: [] })], index: -1, siblings: 0, children: [] },
      actions: r ? markRows(view, r, page, mark) : [],
      block: b.id,
      item: mark,
    };
    if (mark.class) s.class = classInfo(mark.class, cls);
    return s;
  }
  return null;
}

/** The resolver of each base page, to tell which actions only an edit offers. */
const baseResolvers = new WeakMap<Page, Resolver | null>();

/** Adds the item's edits to s, and marks the actions offered only because of the page's edits. */
function markEdits(ctx: PageContext, s: Selected): void {
  const session = ctx.session;
  const diff = diffOf(session, s.id);
  if (diff.length) s.edited = diff;
  const base = session.overlaid ? session.base : null;
  if (!base) return;
  let r = baseResolvers.get(base);
  if (r === undefined) {
    try {
      r = new BaseResolver(base);
    } catch {
      r = null;
    }
    baseResolvers.set(base, r);
  }
  const offered = new Set<string>();
  if (r && s.kind === "block") {
    for (const a of r.blockActions(s.id)) offered.add(a.id);
    for (const a of Array.isArray(base.actions) ? base.actions : []) if (a?.scope?.level === "field") for (const f of r.fieldActions(s.id, a.scope.field ?? "")) offered.add(f.id);
  } else if (r) for (const a of r.markupActions(s.id)) offered.add(a.id);
  for (const a of s.actions) if (a.offered && !offered.has(a.id)) a.byEdit = true;
}

/**
 * How the client drew an item, from what its last render recorded, with
 * the reason when it shows as unsupported.
 */
function rendering(ctx: PageContext, k: "block" | "markup", item: Block | Markup): Rendering {
  const name = k === "block" ? (item as Block).type : (item as Markup).kind;
  const rs = ctx.renderers;
  const d = isTypeName(name) && rs.catalog.kind(name) === k ? rs.catalog.decode(k, name, item.props ?? {}) : null;
  const drawn = ctx.drawnAs.get(item.id);
  let out: Rendering;
  if (k === "markup" && isLayout(item as Markup) && !drawn) out = { by: "layout" };
  // The baseline's own views draw markup as its label: that is how the core draws it.
  else if (drawn === "view" || drawn === "label") out = { by: name.startsWith("halyard.") ? "core" : drawn };
  else if (!drawn) out = { by: ctx.drawnWith === "lens" ? "lens" : "unknown" };
  else if (!isTypeName(name)) out = { by: "unsupported", why: "not a type name" };
  else if (rs.catalog.kind(name) !== k) out = { by: "unsupported", why: "unknown type" };
  else if (!rs.draws(k, name)) out = { by: "unsupported", why: "no view registered" };
  else if (!d?.ok) out = { by: "unsupported", why: "props do not decode" };
  else out = { by: "unsupported", why: "the view drew nothing or failed" };
  if (d?.problems.length) out.problems = d.problems;
  return out;
}

function propRows(props: Record<string, unknown> | undefined, types: Record<string, string> | null): PropRow[] {
  return Object.entries(props ?? {}).map(([key, value]) => {
    const type = types?.[key];
    return type ? { key, type, value } : { key, value };
  });
}

/** The decoded entries of every field list of a block. */
function fieldRows(rs: Renderers, b: Block): FieldRow[] {
  const types = rs.catalog.propTypes(b.type);
  const props = rs.catalog.decode("block", b.type, b.props ?? {})?.value as Record<string, unknown> | undefined;
  if (!types || !props) return [];
  const out: FieldRow[] = [];
  for (const [prop, t] of Object.entries(types)) {
    if (t !== FIELD_LIST) continue;
    for (const f of (props[prop] as FieldRow[] | undefined) ?? []) {
      const row: FieldRow = { prop, field: f.field ?? "", label: f.label ?? "", value: f.value ?? "" };
      if (f.kind) row.kind = f.kind;
      if (f.kind && f.raw) row.raw = f.raw;
      if (f.kind === "money" && f.currency) row.currency = f.currency;
      out.push(row);
    }
  }
  return out;
}

/** The decorations as sent, with whether the client draws each and why not (spec 20.3). */
function decorRows(rs: Renderers, k: "block" | "markup", type: string, decor: readonly Decoration[] | undefined): DecorRow[] | null {
  if (!Array.isArray(decor) || !decor.length) return null;
  return decor.map((d): DecorRow => {
    const name = typeof d?.name === "string" ? d.name : String(d?.name);
    const out: DecorRow = { name, drawn: false };
    if (d?.props && typeof d.props === "object") out.props = d.props;
    if (!isTypeName(name)) out.why = "not a type name";
    else if (!rs.draws("decoration", name)) out.why = "not drawn by this client";
    else if (!rs.catalog.decorationApplies(name, k, type)) out.why = "does not apply here";
    else if (!rs.catalog.decode("decoration", name, d.props)?.ok) out.why = "props do not decode";
    else out.drawn = true;
    const v = viewRef(rs, "decoration", name);
    if (v) out.view = v;
    return out;
  });
}

function viewRef(rs: Renderers, kind: ViewRef["kind"], name: string): ViewRef | null {
  const fn = rs.viewOf(kind, name);
  return fn ? { kind, name, fn: fn.name } : null;
}

function viewRefs(rs: Renderers, kinds: ViewRef["kind"][], name: string): ViewRef[] {
  return kinds.map((k) => viewRef(rs, k, name)).filter((v): v is ViewRef => v !== null);
}

function classInfo(id: string, cls: Class | undefined): ClassInfo {
  return cls ? { id, ...cls } : { id, missing: true };
}

/**
 * Every action of the page that is about item id by scope, offered or with
 * the reason it is not: the kind, then the class, then placeholders and
 * forms (spec 6.1.1, 6.3, 6.5, 6.6). cls is the class of the item, or of a
 * mark's own class for a mark; offered holds what the resolver offers.
 */
function actionRows(view: DrawnView, r: Resolver, page: Page, id: string, offered: Set<string>, classWhy: (a: Action) => string | null, subject = id): ActionRow[] {
  const out: ActionRow[] = [];
  for (const a of Array.isArray(page.actions) ? page.actions : []) {
    if (!a || typeof a !== "object" || !a.scope || !r.applies(a, id)) continue;
    out.push(row(view, r, a, subject, offered.has(a.id), () => r.whyNotRun(a) ?? classWhy(a) ?? r.whyNotUsable(a, subject) ?? "not offered here"));
  }
  return out;
}

/** Why the class of block b keeps a out, or null. */
function blockClassWhy(page: Page, r: Resolver, b: Block, a: Action): string | null {
  const cls = b.class ? page.classes?.[b.class] : undefined;
  const missing = !b.class ? "block has no class" : !cls ? `class ${b.class} is not on the page` : null;
  const level = a.scope.level;
  const g = level === "gesture" ? a.scope.gesture : "";
  if (level === "block" && a.kind !== "submit") return null;
  if (missing) return missing;
  if (level === "field") return cls!.edit?.includes(a.scope.field ?? "") ? null : `class ${b.class} does not edit ${a.scope.field ?? ""}`;
  if (g === "drop") return r.dropTargets(a.id, b.id).length ? null : (cls!.drop?.length ? "no drop target matches" : `class ${b.class} lists no drop target`);
  return cls!.actions?.includes(a.id) ? null : `class ${b.class} does not list it`;
}

function blockRows(view: DrawnView, r: Resolver, page: Page, b: Block): ActionRow[] {
  const id = b.id;
  const offered = new Set(r.blockActions(id).map((a) => a.id));
  for (const f of new Set((Array.isArray(page.actions) ? page.actions : []).filter((a) => a?.scope?.level === "field").map((a) => a.scope.field ?? ""))) {
    for (const a of r.fieldActions(id, f)) offered.add(a.id);
  }
  const rows = actionRows(view, r, page, id, offered, (a) => blockClassWhy(page, r, b, a));
  for (const x of rows) if (x.level === "gesture" && x.gesture === "drop") x.drops = r.dropTargets(x.id, id);
  return rows;
}

function markRows(view: DrawnView, r: Resolver, page: Page, mark: Mark): ActionRow[] {
  const cls = mark.class ? page.classes?.[mark.class] : undefined;
  const why = (a: Action): string | null => {
    if (a.kind !== "submit") return null;
    if (!mark.class) return "mark has no class";
    if (!cls) return `class ${mark.class} is not on the page`;
    return cls.actions?.includes(a.id) ? null : `class ${mark.class} does not list it`;
  };
  return actionRows(view, r, page, mark.id, new Set(r.markActions(mark.id).map((a) => a.id)), why);
}

function row(view: DrawnView, r: Resolver, a: Action, subject: string, offered: boolean, why: () => string): ActionRow {
  const s = a.scope ?? { level: "" };
  const out: ActionRow = { id: a.id, label: a.label, kind: String(a.kind), level: String(s.level), offered };
  if (s.target !== undefined && s.target !== null) out.target = s.target as ActionRow["target"];
  if (s.field) out.field = s.field;
  if (s.gesture) out.gesture = s.gesture;
  if (a.weight) out.weight = a.weight;
  if (a.kind === "submit" && a.confirm) out.confirm = a.confirm;
  if (a.key) out.key = a.key;
  if ((a.kind === "open" || a.kind === "dismiss") && a.to) {
    out.to = a.to;
    const f = r.fill(a, subject);
    if (f && f !== a.to) out.filled = f;
  }
  if ((a.kind === "open" || a.kind === "dismiss") && a.intent) out.intent = a.intent;
  if (a.kind === "open" && a.region) out.region = a.region;
  if (!offered) out.why = why();
  else if (view.stale) out.why = "page is held while another loads";
  if (view.ctx.running.has(a.id)) out.running = true;
  return out;
}

interface Tree {
  parent: Map<string, string>;
  nodes: Map<string, TreeNode>;
  /** Children of each markup id, and of the root as "". */
  children: Map<string, TreeNode[]>;
}

const trees = new WeakMap<Page, Tree>();

/** The tree of a page, by id; empty on an invalid page. */
function treeOf(page: Page): Tree {
  let t = trees.get(page);
  if (t) return t;
  t = { parent: new Map(), nodes: new Map(), children: new Map() };
  trees.set(page, t);
  let root: TreeNode;
  try {
    root = tree(page);
  } catch {
    return t;
  }
  const out = t;
  const walk = (n: TreeNode, parent: string): void => {
    out.children.set(parent, n.children);
    for (const c of n.children) {
      const id = c.block?.id ?? c.markup!.id;
      out.nodes.set(id, c);
      if (parent) out.parent.set(id, parent);
      if (c.markup) walk(c, c.markup.id);
    }
  };
  walk(root, "");
  return t;
}

function ref(n: TreeNode): TreeRef {
  const out: TreeRef = n.block
    ? { id: n.block.id, kind: "block", type: n.block.type }
    : { id: n.markup!.id, kind: "markup", type: n.markup!.kind };
  const label = n.block?.label ?? n.markup?.label;
  if (label) out.label = label;
  if (n.markup && isLayout(n.markup)) out.layout = true;
  return out;
}

function place(t: Tree, id: string, parents: TreeRef[]): Place {
  const sibs = t.children.get(t.parent.get(id) ?? "") ?? [];
  return {
    parents,
    index: sibs.findIndex((c) => (c.block?.id ?? c.markup?.id) === id),
    siblings: sibs.length,
    children: (t.children.get(id) ?? []).map(ref),
  };
}

/** A deep copy with no live objects, so the viewer runs no getter and edits reach nothing. */
function copy<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}
