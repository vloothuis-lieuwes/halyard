import {
  FIELD_LIST,
  isLayout,
  isTypeName,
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
  type NavItem,
  type Page,
  type Problem,
  type Resolver,
  type ShownFact,
  type Target,
  type TreeNode,
} from "@sourcehaven/halyard";
import type { PageContext } from "./context.js";
import type { Renderers } from "./renderers.js";

/**
 * What {@link HalyardAppElement.inspect} returns for an element: the item
 * under it and the page it belongs to, as a plain JSON copy. The keys carry
 * a number because DevTools sorts property names, and the selection should
 * come first.
 */
export interface Inspection {
  "0 selected"?: Selected;
  /** The shell navigation entry under the element. */
  "0 nav"?: NavItem;
  "1 page"?: PageInfo;
  "2 outline"?: string;
  "3 invalid"?: string;
  "4 json"?: Page;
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
  /** The item as sent. */
  item: Block | Markup | Mark;
}

export interface Rendering {
  /**
   * `view`: a registered view draws it. `core`: the client draws it itself,
   * as a mark or a baseline type. `unsupported`: it shows as unsupported.
   */
  by: "view" | "core" | "unsupported";
  /** Why it is unsupported. */
  why?: "not a type name" | "unknown type" | "no view registered" | "props do not decode";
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
}

export interface ClassInfo extends Class {
  id: string;
  /** The page has no class of this id, so the item has no capabilities. */
  missing?: true;
}

export interface PageInfo {
  title: string;
  path: string;
  position: string;
  /** The core version the page names. */
  halyard?: string;
  subject?: string;
  lens?: string;
  /** Whether this client draws the lens; without it the client draws the outline. */
  lensDrawn?: boolean;
  /** The data-hy-screen key of the view. */
  screen: string;
  region?: string;
  /** The view shows a page that is not the live one, such as a held page while another loads. */
  stale?: true;
  /** The facts the client shows, cleaned and cut (spec 2.2). */
  facts?: ShownFact[];
  warnings?: Problem[];
  /** What the client reports about the page: facts it cut, refused submits, warnings of stored submits. */
  problems?: ReportedProblem[];
  /** The page-level actions, offered or not. */
  actions?: ActionRow[];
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
  stale?: boolean;
}

/** Selector of the elements that stand for one item on the page. */
export const ITEM_SELECTOR = "[data-hy-mark],[data-hy-id],[data-hy-input],[data-hy-form]";

/** Selector of the elements that stand for one shell navigation entry. */
export const NAV_SELECTOR = "[data-hy-nav]";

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
  const sel = selected(view, page, el);
  if (sel) out["0 selected"] = sel;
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
  if (page?.halyard) i.halyard = page.halyard;
  if (page?.subject) i.subject = page.subject;
  if (page?.lens) {
    i.lens = page.lens;
    i.lensDrawn = view.ctx.renderers.draws("lens", page.lens);
  }
  if (view.region) i.region = view.region;
  if (view.stale) i.stale = true;
  if (!page) return i;
  const { facts, problems: factProblems } = pageFacts(page);
  if (facts.length) i.facts = facts;
  if (page.warnings?.length) i.warnings = page.warnings;
  const s = view.ctx.session;
  const reported: ReportedProblem[] = [
    ...factProblems.map((p): ReportedProblem => ({ source: "facts", code: p.code, path: p.path })),
    ...s.problems.map((p): ReportedProblem => ({ source: "refused", ...p })),
    ...s.warnings.map((p): ReportedProblem => ({ source: "stored", ...p })),
  ];
  if (reported.length) i.problems = reported;
  const r = view.ctx.resolver;
  const offered = new Set((r?.pageActions() ?? []).map((a) => a.id));
  const rows = (page.actions ?? []).filter((a) => a.scope?.level === "page").map((a) => row(view, r, a, page.subject ?? "", offered.has(a.id), () => notOffered(r, a, page.subject ?? "")));
  if (rows.length) i.actions = rows;
  return i;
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
      render: rendering(ctx.renderers, "block", block.type, block.props),
      props: propRows(block.props, ctx.renderers.catalog.propTypes(block.type)),
      tree: place(t, id, parents(id)),
      actions: blockRows(view, r, page, block, cls),
      item: block,
    };
    if (block.label !== undefined) s.label = block.label;
    const fields = fieldRows(ctx.renderers, block);
    if (fields.length) s.fields = fields;
    const decor = decorRows(ctx.renderers, "block", block.type, block.decor);
    if (decor) s.decor = decor;
    if (block.class) s.class = classInfo(block.class, cls);
    if (block.v && Object.keys(block.v).length) s.v = block.v;
    const ms = r?.marksOf(id) ?? [];
    if (ms.length) s.marks = ms;
    const links = (page.links ?? []).filter((l) => l.from === id || l.to === id);
    if (links.length) s.links = links;
    return s;
  }
  const m = (page.markup ?? []).find((x) => x.id === id);
  if (m) {
    const s: Selected = {
      kind: "markup",
      id,
      type: m.kind,
      render: rendering(ctx.renderers, "markup", m.kind, m.props),
      props: propRows(m.props, null),
      tree: place(t, id, parents(id)),
      actions: markupRows(view, r, page, m),
      item: m,
    };
    if (m.label !== undefined) s.label = m.label;
    if (isLayout(m)) s.layout = true;
    const decor = decorRows(ctx.renderers, "markup", m.kind, m.decor);
    if (decor) s.decor = decor;
    if (m.v && Object.keys(m.v).length) s.v = m.v;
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
      actions: markRows(view, r, page, b, mark, cls),
      block: b.id,
      item: mark,
    };
    if (mark.class) s.class = classInfo(mark.class, cls);
    return s;
  }
  return null;
}

/** How the client draws an item of type name with props. */
function rendering(rs: Renderers, k: "block" | "markup", name: string, props: unknown): Rendering {
  if (!isTypeName(name)) return { by: "unsupported", why: "not a type name" };
  const cat = rs.catalog;
  if (cat.kind(name) !== k) return { by: "unsupported", why: "unknown type" };
  const d = cat.decode(k, name, props ?? {});
  const problems = d?.problems ?? [];
  const out: Rendering = !d?.ok
    ? { by: "unsupported", why: "props do not decode" }
    : !rs.draws(k, name) && !(k === "markup" && rs.views.place.has(name))
      ? { by: "unsupported", why: "no view registered" }
      : { by: name.startsWith("halyard.") ? "core" : "view" };
  if (problems.length) out.problems = problems;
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
    return out;
  });
}

function classInfo(id: string, cls: Class | undefined): ClassInfo {
  return cls ? { id, ...cls } : { id, missing: true };
}

/** Actions of level block, field and gesture that may concern block b. */
function blockRows(view: DrawnView, r: Resolver | null, page: Page, b: Block, cls: Class | undefined): ActionRow[] {
  const id = b.id;
  const offered = new Set((r?.blockActions(id) ?? []).map((a) => a.id));
  const fieldOffered = new Map<string, Set<string>>();
  const parent = parentOf(page, id);
  const out: ActionRow[] = [];
  for (const a of page.actions ?? []) {
    const level = a.scope?.level;
    if (level === "block") {
      if (!matchBlock(a.scope.target, b, parent)) continue;
      out.push(row(view, r, a, id, offered.has(a.id), () => {
        if (a.kind === "submit" && !cls?.actions?.includes(a.id)) return classWhy(b.class, cls);
        return notOffered(r, a, id);
      }));
    } else if (level === "field") {
      if (!matchBlock(a.scope.target, b, parent)) continue;
      const f = a.scope.field ?? "";
      let set = fieldOffered.get(f);
      if (!set) {
        set = new Set((r?.fieldActions(id, f) ?? []).map((x) => x.id));
        fieldOffered.set(f, set);
      }
      out.push(row(view, r, a, id, set.has(a.id), () => {
        if (!cls?.edit?.includes(f)) return b.class ? `class ${b.class} does not edit ${f}` : "block has no class";
        return notOffered(r, a, id);
      }));
    } else if (level === "gesture") {
      const g = a.scope.gesture;
      if (g === "drop") {
        const drops = r?.dropTargets(a.id, id) ?? [];
        const x = row(view, r, a, id, offered.has(a.id), () => {
          if (r && !r.runs(a)) return "kind not run by this client";
          if (!cls) return b.class ? classWhy(b.class, cls) : "block has no class";
          return "no drop target matches";
        });
        x.drops = drops;
        out.push(x);
      } else if (g === "drag" || g === "quote") {
        if (!matchBlock(a.scope.target, b, parent)) continue;
        out.push(row(view, r, a, id, offered.has(a.id), () => {
          if (r && !r.runs(a)) return "kind not run by this client";
          return classWhy(b.class, cls);
        }));
      }
    }
  }
  return out;
}

function markupRows(view: DrawnView, r: Resolver | null, page: Page, m: Markup): ActionRow[] {
  const offered = new Set((r?.markupActions(m.id) ?? []).map((a) => a.id));
  const parent = parentOf(page, m.id);
  const out: ActionRow[] = [];
  for (const a of page.actions ?? []) {
    if (a.scope?.level !== "markup" || !matches(a.scope.target, m.id, { kind: m.kind, parent })) continue;
    out.push(row(view, r, a, m.id, offered.has(a.id), () => (isLayout(m) ? "layout markup carries no actions" : notOffered(r, a, m.id))));
  }
  return out;
}

function markRows(view: DrawnView, r: Resolver | null, page: Page, b: Block, mark: Mark, cls: Class | undefined): ActionRow[] {
  const offered = new Set((r?.markActions(mark.id) ?? []).map((a) => a.id));
  const parent = parentOf(page, b.id);
  const out: ActionRow[] = [];
  for (const a of page.actions ?? []) {
    if (a.scope?.level !== "mark" || !matchBlock(a.scope.target, b, parent)) continue;
    out.push(row(view, r, a, mark.id, offered.has(a.id), () => {
      if (a.kind === "submit" && !cls?.actions?.includes(a.id)) return mark.class ? classWhy(mark.class, cls) : "mark has no class";
      return notOffered(r, a, mark.id);
    }));
  }
  return out;
}

function classWhy(name: string | undefined, cls: Class | undefined): string {
  if (!name) return "block has no class";
  if (!cls) return `class ${name} is not on the page`;
  return `class ${name} does not list it`;
}

/** Why the resolver leaves out an action whose level and target fit. */
function notOffered(r: Resolver | null, a: Action, subject: string): string {
  if (!r) return "page is invalid";
  if (!r.runs(a)) return typeof a.kind === "string" && a.kind === "open" && !a.to ? "open without to" : "kind not run by this client";
  if ((a.kind === "open" || a.kind === "dismiss") && a.to && r.fill(a, subject) === null) return "to has a placeholder with no value";
  if (a.kind === "dismiss" && a.until && r.fillUntil(a, subject) === null) return "until has a placeholder with no value";
  if (r.isFormAction(a, subject)) return "form cannot be sent here";
  return "not offered here";
}

function row(view: DrawnView, r: Resolver | null, a: Action, subject: string, offered: boolean, why: () => string): ActionRow {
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
    const f = r?.fill(a, subject);
    if (f && f !== a.to) out.filled = f;
  }
  if ((a.kind === "open" || a.kind === "dismiss") && a.intent) out.intent = a.intent;
  if (a.kind === "open" && a.region) out.region = a.region;
  if (!offered) out.why = why();
  else if (view.stale) out.why = "page is held while another loads";
  if (view.ctx.running.has(a.id)) out.running = true;
  return out;
}

/** Whether target t matches id with selector members (spec 6.2). */
function matches(t: Target | null | undefined, id: string, members: Record<string, string | undefined>): boolean {
  if (t === undefined || t === null) return true;
  if (typeof t === "string") return t === id;
  return Object.entries(t).every(([k, v]) => typeof v === "string" && k in members && (members[k] ?? "") === v);
}

function matchBlock(t: Target | null | undefined, b: Block, parent: string): boolean {
  return matches(t, b.id, { type: b.type, class: b.class, parent });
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

function parentOf(page: Page, id: string): string {
  return treeOf(page).parent.get(id) ?? "";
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
