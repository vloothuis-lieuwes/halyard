import { tree, validate, type TreeNode } from "./tree.js";
import { canonical } from "./typename.js";
import { isQueryForm, MAX_PATH, queryOK, queryValues, type QueryResult } from "./query.js";
import type { Action, Block, Class, Markup, Page, Target } from "./types.js";

const UNRESERVED = /[A-Za-z0-9\-._~]/;
const encoder = new TextEncoder();

/** Percent-encodes every UTF-8 byte except the unreserved characters, with upper-case hex (spec 6.6). */
export function escape(s: string): string {
  let out = "";
  for (const byte of encoder.encode(s)) {
    const c = String.fromCharCode(byte);
    out += byte < 0x80 && UNRESERVED.test(c) ? c : "%" + byte.toString(16).toUpperCase().padStart(2, "0");
  }
  return out;
}

const PLACEHOLDER = /\{([^{}]*)\}/g;

/** Answers which actions apply where on one page. Build it once per page. */
export class Resolver {
  readonly root: TreeNode;
  private readonly parent = new Map<string, string>();
  private readonly blocks = new Map<string, Block>();
  private readonly markup = new Map<string, Markup>();

  /** Resolves the page's tree. Throws InvalidPage on an invalid page. */
  constructor(readonly page: Page) {
    const err = validate(page);
    if (err) throw err;
    this.root = tree(page);
    const walk = (n: TreeNode, parent: string): void => {
      for (const c of n.children) {
        if (c.block) {
          this.parent.set(c.block.id, parent);
          this.blocks.set(c.block.id, c.block);
        } else if (c.markup) {
          this.parent.set(c.markup.id, parent);
          this.markup.set(c.markup.id, c.markup);
          walk(c, c.markup.id);
        }
      }
    };
    walk(this.root, "");
  }

  private get actions(): Action[] {
    return this.page.actions ?? [];
  }

  private matches(t: Target | null | undefined, id: string, members: Record<string, string | undefined>): boolean {
    if (t === undefined || t === null) return true;
    if (typeof t === "string") return t === id;
    return Object.entries(t).every(
      ([k, v]) => typeof v === "string" && k in members && norm(k, members[k] ?? "") === norm(k, v),
    );
  }

  private matchMarkup(t: Target | null | undefined, m: Markup): boolean {
    return this.matches(t, m.id, { kind: m.kind, parent: this.parent.get(m.id) });
  }

  private matchBlock(t: Target | null | undefined, b: Block): boolean {
    return this.matches(t, b.id, { type: b.type, class: b.class, parent: this.parent.get(b.id) });
  }

  private classOf(b: Block): Class | undefined {
    return b.class ? this.page.classes?.[b.class] : undefined;
  }

  private usable(a: Action, subject: string, target: string): boolean {
    if (a.until && this.fillUntil(a, subject, target) === null) return false;
    if (!a.to) return true;
    const filled = this.fill(a, subject, target);
    return filled !== null && (!isQueryForm(a) || queryOK(a, filled));
  }

  /** Returns the page-level actions. */
  pageActions(): Action[] {
    return this.actions.filter((a) => a.scope.level === "page" && this.usable(a, this.page.subject ?? "", ""));
  }

  /** Returns the actions on markup id. */
  markupActions(id: string): Action[] {
    const m = this.markup.get(id);
    if (!m) return [];
    return this.actions.filter(
      (a) => a.scope.level === "markup" && this.matchMarkup(a.scope.target, m) && this.usable(a, id, ""),
    );
  }

  /** Returns the block-level actions on block id, including the twins of gesture actions (spec 6.4). */
  blockActions(id: string): Action[] {
    const b = this.blocks.get(id);
    if (!b) return [];
    const cls = this.classOf(b);
    return this.actions.filter((a) => {
      if (a.scope.level === "block") {
        if (!this.matchBlock(a.scope.target, b)) return false;
        if (a.submit && !cls?.actions?.includes(a.id)) return false;
        return this.usable(a, id, "");
      }
      if (a.scope.level !== "gesture") return false;
      if (a.scope.gesture === "drop") return this.targetsFor(a, b).length > 0;
      if (a.scope.gesture === "drag")
        return this.matchBlock(a.scope.target, b) && !!cls?.actions?.includes(a.id) && !isQueryForm(a);
      return false;
    });
  }

  /** Returns the actions on field of block id. */
  fieldActions(id: string, field: string): Action[] {
    const b = this.blocks.get(id);
    if (!b) return [];
    const cls = this.classOf(b);
    return this.actions.filter((a) => {
      if (a.scope.level !== "field" || a.scope.field !== field || !this.matchBlock(a.scope.target, b)) return false;
      if (a.submit && !cls?.edit?.includes(field)) return false;
      return this.usable(a, id, "");
    });
  }

  private targetsFor(a: Action, b: Block): string[] {
    const cls = this.classOf(b);
    if (!cls) return [];
    const drop = cls.drop ?? [];
    const out: string[] = [];
    for (const entry of this.page.markup ?? []) {
      const m = this.markup.get(entry.id);
      if (!m || !this.matchMarkup(a.scope.target, m)) continue;
      if (!drop.includes("*") && !drop.includes(m.id)) continue;
      if (!this.usable(a, b.id, m.id)) continue;
      out.push(m.id);
    }
    return out;
  }

  /** Returns the markup ids block id may be dropped on with drop action actionId, in markup order. */
  dropTargets(actionId: string, id: string): string[] {
    const b = this.blocks.get(id);
    const a = this.actions.find((x) => x.id === actionId && x.scope.level === "gesture" && x.scope.gesture === "drop");
    return b && a ? this.targetsFor(a, b) : [];
  }

  /** Returns the first drop action that lets block id land on markup target, or null. */
  dropAction(id: string, target: string): Action | null {
    const b = this.blocks.get(id);
    if (!b) return null;
    return (
      this.actions.find(
        (a) => a.scope.level === "gesture" && a.scope.gesture === "drop" && this.targetsFor(a, b).includes(target),
      ) ?? null
    );
  }

  /** Resolves the placeholders of `a.to` (spec 6.6). Returns null when a placeholder has no value. */
  fill(a: Action, subject: string, target = ""): string | null {
    return this.fillPath(a.to ?? "", subject, target);
  }

  /** Resolves the placeholders of `a.until` as {@link Resolver.fill} does for `to` (spec 6.6, 10.1). */
  fillUntil(a: Action, subject: string, target = ""): string | null {
    return this.fillPath(a.until ?? "", subject, target);
  }

  private fillPath(tmpl: string, subject: string, target: string): string | null {
    let ok = true;
    const out = tmpl.replace(PLACEHOLDER, (_m, name: string) => {
      let v = "";
      if (name === "id") v = subject;
      else if (name === "subject") v = this.page.subject ?? "";
      else if (name === "target") v = target;
      else if (name.length > 6 && name.startsWith("props.")) v = this.subjectProp(subject, name.slice(6));
      if (v === "" || v === "." || v === "..") ok = false;
      return escape(v);
    });
    return ok ? out : null;
  }

  /**
   * Builds the path a query form opens (spec 6.5.1). values holds what the
   * user entered by input name. A name absent from values takes the
   * input's initial value; null clears it.
   */
  query(a: Action, subject: string, target = "", values: Record<string, unknown> = {}): QueryResult {
    if (!isQueryForm(a)) return { ok: false, reason: "not_offered" };
    const filled = this.fill(a, subject, target);
    if (filled === null || !queryOK(a, filled)) return { ok: false, reason: "not_offered" };
    // n is the byte length of the path so far. Pairs stop being encoded once
    // it passes MAX_PATH, so the work is bounded whatever the input size; an
    // escaped value is never shorter than the raw one.
    const bytes = (s: string): number => encoder.encode(s).length;
    const pairs: string[] = [];
    let n = bytes(filled);
    let missing = false;
    let tooLong = n > MAX_PATH;
    for (const input of a.form ?? []) {
      const v = Object.hasOwn(values, input.name) ? values[input.name] : input.value;
      const vs = queryValues(input.type, v);
      if (vs === null) return { ok: false, reason: "not_offered" };
      if (input.required && vs.length === 0) missing = true;
      for (const s of vs) {
        if (tooLong || n + 2 + input.name.length + s.length > MAX_PATH) {
          tooLong = true;
          continue;
        }
        const p = escape(input.name) + "=" + escape(s);
        n += 1 + p.length;
        tooLong = n > MAX_PATH;
        pairs.push(p);
      }
    }
    if (missing) return { ok: false, reason: "required" };
    if (tooLong) return { ok: false, reason: "too_long" };
    const path = pairs.length ? filled + (filled.includes("?") ? "&" : "?") + pairs.join("&") : filled;
    return { ok: true, path };
  }

  private subjectProp(id: string, prop: string): string {
    const props = this.blocks.get(id)?.props ?? this.markup.get(id)?.props;
    const v = props?.[prop];
    return typeof v === "string" ? v : "";
  }

  /** Returns the subject block's version tokens for the fields the action touches. */
  preconditions(a: Action, subject: string): Record<string, string> {
    const b = this.blocks.get(subject);
    const out: Record<string, string> = {};
    for (const f of a.touches ?? []) {
      const t = b?.v?.[f];
      if (t !== undefined) out[f] = t;
    }
    return out;
  }
}

function norm(key: string, v: string): string {
  return key === "type" || key === "kind" ? canonical(v) : v;
}
