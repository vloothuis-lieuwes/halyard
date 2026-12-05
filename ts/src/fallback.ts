import { baselineCatalog, type Catalog, type FallbackEntry, type FallbackExpr, type Kind } from "./manifest.js";
import { BASELINE_ENTRY, BASELINE_RELATED, BASELINE_SECTION } from "./baseline.js";
import { namePart } from "./typename.js";
import { clone, type Action, type Decoration, type Frame, type Page, type Props, type Region, type Shell } from "./types.js";

/** The most steps of a fallback route (spec/manifest.md 6.4). */
export const MAX_ROUTE = 4;

/** The most entry applications per item (spec/manifest.md 6.4). */
export const MAX_APPLICATIONS = 8;

/** One step of a fallback route: the source type, the target type and the manifest entry. */
export interface FallbackStep {
  from: string;
  to: string;
  entry: FallbackEntry;
}

/** Why a fallback failed. See {@link FallbackProblem}. */
export type FallbackReason =
  | "no_route"
  | "source_does_not_decode"
  | "result_does_not_decode"
  | "label_not_string"
  | "budget"
  | "selector_unmatched"
  | "placeholder_unmatched";

/** A fallback failure, for logging. It holds no values. */
export interface FallbackProblem {
  /** The item id, or the action id for a selector or placeholder. */
  id: string;
  from: string;
  to: string;
  reason: FallbackReason;
}

/** Options of {@link applyFallback} and {@link fallbackFrame}. */
export interface FallbackOptions {
  /** Turns every problem into a thrown {@link FallbackError} (spec/manifest.md 4.4). */
  strict?: boolean;
  /** Receives each problem. */
  report?: (p: FallbackProblem) => void;
}

/** Thrown under strict checking when a fallback fails or makes a selector or placeholder unmatched. */
export class FallbackError extends Error {
  constructor(readonly problem: FallbackProblem) {
    super(`halyard: fallback failed: ${problem.reason}`);
    this.name = "FallbackError";
  }
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function has(o: object, k: string): boolean {
  return Object.hasOwn(o, k) && (o as Record<string, unknown>)[k] !== undefined;
}

type Result = { ok: true; v: unknown } | { ok: false };
const NOTHING: Result = { ok: false };

/**
 * Evaluates a fallback expression against in (spec/manifest.md 6.2). The
 * result's `ok` is false when the expression gives nothing.
 */
export function evalExpr(e: FallbackExpr, input: unknown): Result {
  if (has(e, "value")) return { ok: true, v: e.value };
  if (typeof e.from === "string") {
    const r = resolvePointer(input, e.from);
    if (!isObject(e.map)) return r;
    if (r.ok && typeof r.v === "string" && Object.hasOwn(e.map, r.v)) return { ok: true, v: e.map[r.v] };
    return has(e, "else") ? { ok: true, v: e.else } : NOTHING;
  }
  if (typeof e.template === "string") return { ok: true, v: fillTemplate(e.template, input).text };
  if (typeof e.each === "string") {
    const r = resolvePointer(input, e.each);
    if (!r.ok || !Array.isArray(r.v) || !isObject(e.to)) return NOTHING;
    const out: unknown[] = [];
    for (const item of r.v) {
      const x = evalExpr(e.to, item);
      if (x.ok) out.push(x.v);
    }
    return { ok: true, v: out };
  }
  if (isObject(e.object)) {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(e.object).sort()) {
      const x = evalExpr(e.object[k]!, input);
      if (x.ok) out[k] = x.v;
    }
    return { ok: true, v: out };
  }
  return NOTHING;
}

/**
 * Returns the value at JSON pointer ptr (RFC 6901) in v. The result's `ok`
 * is false when the pointer is malformed or does not resolve. An array
 * index is a decimal without leading zeros; `-` never resolves.
 */
export function resolvePointer(v: unknown, ptr: string): Result {
  if (ptr === "") return { ok: true, v };
  if (!ptr.startsWith("/")) return NOTHING;
  for (const raw of ptr.slice(1).split("/")) {
    const tok = unescapeToken(raw);
    if (tok === null) return NOTHING;
    if (Array.isArray(v)) {
      const i = arrayIndex(tok);
      if (i === null || i >= v.length) return NOTHING;
      v = v[i];
    } else if (isObject(v)) {
      if (!Object.hasOwn(v, tok)) return NOTHING;
      v = v[tok];
    } else return NOTHING;
  }
  return { ok: true, v };
}

function unescapeToken(tok: string): string | null {
  if (!tok.includes("~")) return tok;
  let out = "";
  for (let i = 0; i < tok.length; i++) {
    if (tok[i] !== "~") {
      out += tok[i];
      continue;
    }
    const next = tok[i + 1];
    if (next === "0") out += "~";
    else if (next === "1") out += "/";
    else return null;
    i++;
  }
  return out;
}

function arrayIndex(tok: string): number | null {
  if (!/^(0|[1-9][0-9]{0,8})$/.test(tok)) return null;
  return Number(tok);
}

/**
 * Fills template t from input (spec/manifest.md 6.2). `ok` is false when t
 * is malformed: an unmatched brace. The text is then the part filled so far.
 */
export function fillTemplate(t: string, input: unknown): { text: string; ok: boolean } {
  let out = "";
  for (let i = 0; i < t.length; i++) {
    const c = t[i];
    if ((c === "{" || c === "}") && t[i + 1] === c) {
      out += c;
      i++;
    } else if (c === "{") {
      const end = t.indexOf("}", i + 1);
      if (end < 0) return { text: out, ok: false };
      const r = resolvePointer(input, t.slice(i + 1, end));
      out += templateText(r.ok ? r.v : undefined);
      i = end;
    } else if (c === "}") {
      return { text: out, ok: false };
    } else out += c;
  }
  return { text: out, ok: true };
}

/**
 * Returns the text of v in a template: a string as is, a finite number as
 * ECMAScript Number::toString writes it (`-0` as `0`), a boolean as `true`
 * or `false`, and anything else as the empty string.
 */
export function templateText(v: unknown): string {
  if (typeof v === "string") return v;
  if (typeof v === "boolean") return String(v);
  if (typeof v === "number") return Number.isFinite(v) ? String(v === 0 ? 0 : v) : "";
  return "";
}

/** The renderable types of caps: the caps names and the baseline (spec/manifest.md 6.4). */
function renderable(caps: Iterable<string>): (name: string) => boolean {
  const names = new Set([...caps]);
  const base = baselineCatalog();
  return (name) => {
    const n = name;
    return names.has(n) || base.kind(n) !== null;
  };
}

/**
 * Returns the candidate routes of the type named name for caps, in the
 * order they are tried (spec/manifest.md 6.4). It is empty when caps render
 * the type or it has no fallback.
 */
export function fallbackCandidates(catalog: Catalog, name: string, caps: Iterable<string>): FallbackStep[][] {
  const renders = renderable(caps);
  const n = name;
  return renders(n) ? [] : candidates(catalog, n, renders, MAX_ROUTE, MAX_APPLICATIONS);
}

/**
 * Returns at most limit candidate routes of name within budget steps. A
 * server never tries more than MAX_APPLICATIONS routes, since each has at
 * least one step.
 */
function candidates(
  catalog: Catalog,
  name: string,
  renders: (n: string) => boolean,
  budget: number,
  limit: number,
): FallbackStep[][] {
  if (budget === 0 || limit === 0 || catalog.kind(name) === null) return [];
  const entries = catalog.fallbackOf(name);
  const out: FallbackStep[][] = [];
  for (const entry of entries) if (renders(entry.to) && out.length < limit) out.push([{ from: name, to: entry.to, entry }]);
  for (const entry of entries) {
    if (renders(entry.to) || out.length >= limit) continue;
    for (const rest of candidates(catalog, entry.to, renders, budget - 1, limit - out.length)) {
      out.push([{ from: name, to: entry.to, entry }, ...rest]);
    }
  }
  return out;
}

/** The last resort per kind. A region type has none: the entry is removed (spec/manifest.md 6.4). */
const LAST_RESORT: Record<ItemKind, string | null> = { block: BASELINE_ENTRY, markup: BASELINE_SECTION, link: BASELINE_RELATED, region: null };

type ItemKind = "block" | "markup" | "link" | "region";

/** The label an item shows when its label is absent: the id, or for a link the name part of its kind (core 3, 4, 5). */
function defaultLabel(k: ItemKind, id: string, typ: string): string {
  return k === "link" ? (namePart(typ) ?? typ) : id;
}

interface Item {
  kind: ItemKind;
  id: string;
  typ: string;
  label: string;
  props: Props | undefined;
  rewritten: boolean;
  newTyp: string;
  newLabel: string;
  newProps: Props | undefined;
  /** A region entry with no route (spec/manifest.md 6.4). */
  removed: boolean;
}

class Run {
  /** Candidate routes per source type, computed once per page. */
  readonly memo = new Map<string, FallbackStep[][]>();

  constructor(
    readonly catalog: Catalog,
    readonly renders: (name: string) => boolean,
    readonly opts: FallbackOptions,
  ) {}

  problem(p: FallbackProblem): void {
    this.opts.report?.(p);
    if (this.opts.strict) throw new FallbackError(p);
  }

  /** Applies the fallback to one item (spec/manifest.md 6.3, 6.4). */
  rewrite(it: Item): void {
    if (this.renders(it.typ)) return;
    it.rewritten = true;
    const effective = it.label || defaultLabel(it.kind, it.id, it.typ);
    const typ = it.typ;
    let budget = MAX_APPLICATIONS;
    let fail: { reason: FallbackReason; from: string; to: string } = { reason: "no_route", from: typ, to: "" };
    let routes = this.memo.get(typ);
    if (!routes) {
      routes = candidates(this.catalog, typ, this.renders, MAX_ROUTE, MAX_APPLICATIONS);
      this.memo.set(typ, routes);
    }
    candidates: for (const route of routes) {
      let label = effective;
      let props: unknown = it.props;
      for (const s of route) {
        if (budget === 0) {
          fail = { reason: "budget", from: s.from, to: s.to };
          break candidates;
        }
        budget--;
        const r = this.step(it.kind, s, label, props);
        if (!r.ok) {
          fail = { reason: r.reason, from: s.from, to: s.to };
          continue candidates;
        }
        ({ label, props } = r);
      }
      set(it, route[route.length - 1]!.to, label, props as Props);
      return;
    }
    const last = LAST_RESORT[it.kind];
    if (last === null) {
      it.removed = true;
      if (fail.reason === "no_route") return;
    } else set(it, last, effective, undefined);
    this.problem({ id: it.id, ...fail });
  }

  step(
    k: Kind,
    s: FallbackStep,
    label: string,
    props: unknown,
  ): { ok: true; label: string; props: Record<string, unknown> } | { ok: false; reason: FallbackReason } {
    const src = this.catalog.decode(k, s.from, props);
    if (!src?.ok) return { ok: false, reason: "source_does_not_decode" };
    const input = { label, props: src.value };
    const raw: Record<string, unknown> = {};
    const given = s.entry.props ?? {};
    for (const m of Object.keys(given).sort()) {
      const x = evalExpr(given[m]!, input);
      if (x.ok) raw[m] = x.v;
    }
    if (s.entry.label) {
      const x = evalExpr(s.entry.label, input);
      if (x.ok) {
        if (typeof x.v !== "string") return { ok: false, reason: "label_not_string" };
        label = x.v;
      }
    }
    const r = this.catalog.decode(k, s.to, raw);
    if (!r?.ok) return { ok: false, reason: "result_does_not_decode" };
    return { ok: true, label, props: r.value };
  }

  trimDecor(k: "block" | "markup", typ: string, ds: Decoration[] | undefined): Decoration[] | undefined {
    const out = (ds ?? []).filter((d) => this.catalog.decorationApplies(d.name, k, typ));
    return out.length ? out : undefined;
  }
}

/** Records the item's new type, label and props. An absent label stays absent when it equals the new type's default label. */
function set(it: Item, typ: string, label: string, props: Props | undefined): void {
  it.newTyp = typ;
  it.newProps = props;
  it.newLabel = it.label === "" && label === defaultLabel(it.kind, it.id, typ) ? "" : label;
}

function item(kind: ItemKind, id: string, typ: string, label: string | undefined, props: Props | undefined): Item {
  return { kind, id, typ, label: label ?? "", props, rewritten: false, newTyp: "", newLabel: "", newProps: undefined, removed: false };
}

/** Writes the new label and props onto x, leaving out an empty label and empty props. */
function apply(x: { label?: string; props?: Props }, it: Item): void {
  if (it.newLabel) x.label = it.newLabel;
  else delete x.label;
  if (it.newProps && Object.keys(it.newProps).length) x.props = it.newProps;
  else delete x.props;
}

/**
 * Returns page with every block, markup entry and link outside caps
 * rewritten by the catalog's fallbacks, and selectors and placeholders
 * adjusted (spec/manifest.md 6). caps are the type names the client
 * renders besides the baseline, such as the result of {@link parseCaps}. It
 * returns page itself when every item is renderable, and never changes
 * page. Under `strict`, it throws {@link FallbackError} on the first
 * problem.
 */
export function applyFallback(catalog: Catalog, caps: Iterable<string>, page: Page, opts: FallbackOptions = {}): Page {
  return pageFallback(new Run(catalog, renderable(caps), opts), page);
}

function pageFallback(run: Run, page: Page): Page {
  const blocks = page.blocks.map((b) => item("block", b.id, b.type, b.label, b.props));
  const markup = (page.markup ?? []).map((m) => item("markup", m.id, m.kind, m.label, m.props));
  const links = (page.links ?? []).map((l) => item("link", l.id, l.kind, l.label, l.props));
  const regions = regionItems(page.regions);
  let rewrote = false;
  for (const it of [...blocks, ...markup, ...links, ...regions]) {
    run.rewrite(it);
    rewrote ||= it.rewritten;
  }
  if (!rewrote) return page;
  const out = clone(page);
  blocks.forEach((it, i) => {
    if (!it.rewritten) return;
    const b = out.blocks[i]!;
    b.type = it.newTyp;
    apply(b, it);
    const decor = run.trimDecor("block", it.newTyp, b.decor);
    if (decor) b.decor = decor;
    else delete b.decor;
  });
  markup.forEach((it, i) => {
    if (!it.rewritten) return;
    const m = out.markup![i]!;
    m.kind = it.newTyp;
    apply(m, it);
    const decor = run.trimDecor("markup", it.newTyp, m.decor);
    if (decor) m.decor = decor;
    else delete m.decor;
  });
  links.forEach((it, i) => {
    if (!it.rewritten) return;
    const l = out.links![i]!;
    l.kind = it.newTyp;
    apply(l, it);
  });
  if (out.regions) out.regions = applyRegions(out.regions, regions);
  const actions = out.actions ?? [];
  for (const a of actions) {
    const sel = a.scope.target;
    const typeKept = isObject(sel) && matchKept(blocks, sel, "type");
    const kindKept = isObject(sel) && matchKept(markup, sel, "kind");
    if (isObject(sel) && (!typeKept || !kindKept)) {
      sel["unmatched"] = "fallback";
      run.problem({ id: a.id, from: "", to: "", reason: "selector_unmatched" });
    }
  }
  const changed = changedProps([...blocks, ...markup], actions);
  for (const a of actions) {
    const to = unmatchPlaceholders(a.to, changed);
    const until = unmatchPlaceholders(a.until, changed);
    if (to.hit || until.hit) {
      if (a.to !== undefined) a.to = to.text;
      if (a.until !== undefined) a.until = until.text;
      run.problem({ id: a.id, from: "", to: "", reason: "placeholder_unmatched" });
    }
  }
  return out;
}

function regionItems(rs: readonly Region[] | undefined): Item[] {
  return (rs ?? []).map((r) => item("region", r.id, r.type, undefined, r.props));
}

/** Writes the rewritten region entries and drops the removed ones. A list that becomes empty stays empty. */
function applyRegions(rs: Region[], items: readonly Item[]): Region[] {
  const out: Region[] = [];
  items.forEach((it, i) => {
    if (it.removed) return;
    const r = rs[i]!;
    if (it.rewritten) {
      r.type = it.newTyp;
      if (it.newProps && Object.keys(it.newProps).length) r.props = it.newProps;
      else delete r.props;
    }
    out.push(r);
  });
  return out;
}

/**
 * Returns shell with its region entries rewritten by the catalog's
 * fallbacks, or removed when they have no route (spec/manifest.md 6.7). It
 * returns shell itself when every entry is renderable, and never changes
 * shell. Apply {@link capsFallbackShell} after it.
 */
export function applyShellFallback(catalog: Catalog, caps: Iterable<string>, shell: Shell, opts: FallbackOptions = {}): Shell {
  const run = new Run(catalog, renderable(caps), opts);
  const items = regionItems(shell.regions);
  let rewrote = false;
  for (const it of items) {
    run.rewrite(it);
    rewrote ||= it.rewritten;
  }
  if (!rewrote) return shell;
  const out = clone(shell);
  out.regions = applyRegions(out.regions!, items);
  return out;
}

/**
 * Rewrites sel[member] and reports whether the selector still matches the
 * same items (spec/manifest.md 6.5).
 */
function matchKept(items: readonly Item[], sel: Record<string, unknown>, member: string): boolean {
  if (!Object.hasOwn(sel, member)) return true;
  const given = sel[member];
  if (typeof given !== "string") return true;
  const x = given;
  const final = (it: Item): string => (it.rewritten ? it.newTyp : it.typ);
  const before = new Set<string>();
  const types = new Set<string>();
  for (const it of items) {
    if (it.typ === x) {
      before.add(it.id);
      types.add(final(it));
    }
  }
  if (types.size > 1) return false;
  const value = types.size === 1 ? [...types][0]! : x;
  if (value !== x) sel[member] = value;
  let n = 0;
  for (const it of items) {
    if (final(it) === value) {
      if (!before.has(it.id)) return false;
      n++;
    }
  }
  return n === before.size;
}

const PLACEHOLDER = /\{([^{}]*)\}/g;

/** Reads prop name as a `{props.<name>}` placeholder does: a string, or "" for no value. */
function placeholderProp(props: Props | undefined, name: string): string {
  const v = props && Object.hasOwn(props, name) ? props[name] : undefined;
  return typeof v === "string" ? v : "";
}

/** Returns the prop names read by `{props.<name>}` placeholders whose value changed on a rewritten item. */
function changedProps(items: readonly Item[], actions: readonly Action[]): Set<string> {
  const out = new Set<string>();
  for (const a of actions) {
    for (const tmpl of [a.to ?? "", a.until ?? ""]) {
      for (const m of tmpl.matchAll(PLACEHOLDER)) {
        const ref = m[1]!;
        if (!ref.startsWith("props.")) continue;
        const name = ref.slice(6);
        if (name === "" || out.has(name)) continue;
        if (items.some((it) => it.rewritten && placeholderProp(it.props, name) !== placeholderProp(it.newProps, name))) out.add(name);
      }
    }
  }
  return out;
}

function unmatchPlaceholders(tmpl: string | undefined, changed: ReadonlySet<string>): { text: string; hit: boolean } {
  let hit = false;
  const text = (tmpl ?? "").replace(PLACEHOLDER, (m, ref: string) => {
    if (ref.startsWith("props.") && changed.has(ref.slice(6))) {
      hit = true;
      return "{unmatched}";
    }
    return m;
  });
  return { text, hit };
}

/**
 * Applies the fallback to a frame of an outcome (spec/manifest.md 6.7). A
 * page frame gets its page rewritten. A patch or edit frame that holds a
 * block or markup entry outside caps gives null: the client then needs the
 * page after the submit. It returns f itself when nothing changes.
 */
export function fallbackFrame(catalog: Catalog, caps: Iterable<string>, f: Frame, opts: FallbackOptions = {}): Frame | null {
  const renders = renderable(caps);
  if (f.page) {
    const p = pageFallback(new Run(catalog, renders, opts), f.page);
    return p === f.page ? f : { ...f, page: p };
  }
  const c = f.patch ?? f.edit;
  const blocks = [...(c?.blocks ?? [])];
  const markup = [...(c?.markup ?? [])];
  if (f.edit && !f.patch) {
    for (const op of f.edit.ops ?? []) {
      if (op.block) blocks.push(op.block);
      if (op.markup) markup.push(op.markup);
    }
  }
  if (blocks.some((b) => !renders(b.type)) || markup.some((m) => !renders(m.kind))) return null;
  return f;
}
