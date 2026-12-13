import { tree, validate, type TreeNode } from "./tree.js";
import { baselineCatalog, type Catalog } from "./manifest.js";
import { isCoreWord, isTypeName } from "./typename.js";
import { initialValue, MAX_PATH, queryValues, submitValue, type ChangeResult, type FormValuesResult, type QueryResult } from "./query.js";
import { decodeInputV1, type InputV1 } from "./baseline.gen.js";
import { BASELINE_FORM, BASELINE_INPUT } from "./baseline.js";
import type { Action, Block, Class, Markup, Page, PrefetchLevel, Target } from "./types.js";
import { validPath } from "./nav.js";
import { isLayout } from "./types.js";
import { marks, type Mark } from "./marks.js";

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

/** Options of a {@link Resolver}: what the client knows of action kinds (spec 6.1.1). */
export interface ResolverOptions {
  /** The manifests the client has. Default: the baseline only. */
  catalog?: Catalog;
  /**
   * The vocabulary action kinds the client runs: its caps as a list of type
   * names, or a predicate on a canonical type name. Default: none.
   */
  caps?: readonly string[] | ((name: string) => boolean);
  /**
   * Whether the client has something to do for action a, whose vocabulary
   * kind it runs and whose props decode (spec 6.1.3). Asked once per action.
   * Default: it always has.
   */
  offers?: (a: Action) => boolean;
}

/** Answers which actions apply where on one page. Build it once per page. */
export class Resolver {
  readonly root: TreeNode;
  private readonly parent = new Map<string, string>();
  private readonly blocks = new Map<string, Block>();
  private readonly markup = new Map<string, Markup>();
  private readonly catalog: Catalog;
  private readonly hasCap: (name: string) => boolean;
  private readonly offers: ((a: Action) => boolean) | undefined;
  private readonly local = new WeakMap<Action, string | null>();
  private readonly nodes = new Map<string, TreeNode>();
  private readonly forms = new Map<string, FormInput[] | null>();
  /** The kept marks by id, with their blocks (spec 3.1). */
  private readonly marks = new Map<string, { mark: Mark; block: Block }>();

  /**
   * Resolves the page's tree. Throws InvalidPage on an invalid page. Without
   * opts, the client runs no vocabulary action kind.
   */
  constructor(
    readonly page: Page,
    opts: ResolverOptions = {},
  ) {
    const err = validate(page);
    if (err) throw err;
    this.catalog = opts.catalog ?? baselineCatalog();
    this.offers = opts.offers;
    const caps = opts.caps;
    if (typeof caps === "function") this.hasCap = caps;
    else {
      const set = new Set(caps ?? []);
      this.hasCap = (n) => set.has(n);
    }
    this.root = tree(page);
    const walk = (n: TreeNode, parent: string): void => {
      for (const c of n.children) {
        if (c.block) {
          this.parent.set(c.block.id, parent);
          this.blocks.set(c.block.id, c.block);
        } else if (c.markup) {
          this.parent.set(c.markup.id, parent);
          this.markup.set(c.markup.id, c.markup);
          this.nodes.set(c.markup.id, c);
          walk(c, c.markup.id);
        }
      }
    };
    walk(this.root, "");
    for (const block of page.blocks) for (const mark of marks(block)) this.marks.set(mark.id, { mark, block });
  }

  private get actions(): Action[] {
    return this.page.actions ?? [];
  }

  private matches(t: Target | null | undefined, id: string, members: Record<string, string | undefined>): boolean {
    if (t === undefined || t === null) return true;
    if (typeof t === "string") return t === id;
    return Object.entries(t).every(
      ([k, v]) => typeof v === "string" && k in members && (members[k] ?? "") === v,
    );
  }

  private matchMarkup(t: Target | null | undefined, m: Markup): boolean {
    if (isLayout(m)) return false;
    return this.matches(t, m.id, { kind: m.kind, parent: this.parent.get(m.id) });
  }

  private matchBlock(t: Target | null | undefined, b: Block): boolean {
    return this.matches(t, b.id, { type: b.type, class: b.class, parent: this.parent.get(b.id) });
  }

  private classOf(b: Block): Class | undefined {
    return b.class ? this.page.classes?.[b.class] : undefined;
  }

  /**
   * Reports whether the client runs action a (spec 6.1.1): kind `open` with
   * a `to`, kind `submit` or `dismiss`, or a vocabulary kind in the caps and
   * the catalog whose props decode and give it something to do. A gesture action runs only with kind
   * `open` or `submit`, and a quote gesture only with `submit` (spec 6.4).
   */
  runs(a: Action): boolean {
    return this.whyNotRun(a) === null;
  }

  /** Why the client does not run action a, as {@link Resolver.runs} decides, or null when it does. For developer tools. */
  whyNotRun(a: Action): string | null {
    const k: unknown = a.kind;
    if (typeof k !== "string") return "no kind";
    if (a.scope.level === "gesture" && k !== "open" && k !== "submit") return "a gesture runs only open or submit";
    if (a.scope.level === "gesture" && a.scope.gesture === "quote" && k !== "submit") return "a quote runs only submit";
    if (k === "open") return a.to ? null : "open without to";
    if (k === "submit" || k === "dismiss") return null;
    if (!isTypeName(k)) return isCoreWord(k) ? "unknown core kind" : "kind is neither a core word nor a type name";
    const name = k;
    if (!this.hasCap(name)) return "vocabulary kind not in the caps";
    if (this.catalog.kind(name) !== "action") return "vocabulary kind not in the catalog";
    let why = this.local.get(a);
    if (why === undefined) {
      if (!this.catalog.decode("action", name, a.props)?.ok) why = "props do not decode";
      else why = this.offers && !this.offers(a) ? "nothing to do for these props" : null;
      this.local.set(a, why);
    }
    return why;
  }

  private usable(a: Action, subject: string, target: string): boolean {
    return this.whyNotUsable(a, subject, target) === null;
  }

  /**
   * Why action a cannot be used on subject, or on drop target target, or
   * null when it can: it does not run, a placeholder has no value, or a
   * form cannot be sent (spec 6.5, 6.5.1, 6.6). The subject of a form
   * action is its form, and it is offered only at scope level `page` or
   * `markup`. It does not check scope target or class; the action lists
   * do. For developer tools.
   */
  whyNotUsable(a: Action, subject: string, target = ""): string | null {
    const no = this.whyNotRun(a);
    if (no) return no;
    const form = isFormAction(a);
    if (form) {
      if (a.scope.level !== "page" && a.scope.level !== "markup") return "form action not at level page or markup";
      subject = a.form!;
      if (!this.formInputs(subject)) return "form cannot be sent";
    }
    if (a.kind === "dismiss" && a.until && this.fillUntil(a, subject, target) === null) return "until has a placeholder with no value";
    if ((a.kind !== "open" && a.kind !== "dismiss") || !a.to) return null;
    const filled = this.fill(a, subject, target);
    if (filled === null) return "to has a placeholder with no value";
    if (!form) return null;
    // A query form (spec 6.5.1): no `#` in the filled `to`, no file input.
    if (filled.includes("#")) return "query form whose to has #";
    if (this.formInputs(subject)!.some((i) => i.props.input === "file")) return "query form with a file input";
    return null;
  }

  /** Reports whether id is form markup (spec 6.5). */
  isForm(id: string): boolean {
    return this.markup.get(id)?.kind === BASELINE_FORM;
  }

  /** Reports whether a is a form action (spec 6.5). It does not say whether it is offered. */
  isFormAction(a: Action): boolean {
    return isFormAction(a);
  }

  /** Reports whether a is a query form: an open form action (spec 6.5.1). */
  isQueryForm(a: Action): boolean {
    return isQueryForm(a);
  }

  /**
   * Returns the form that holds block or markup id: its nearest form
   * ancestor, or null (spec 6.5). A form that holds or lies in another form
   * offers no form action, so its inputs send nothing.
   */
  formOf(id: string): string | null {
    for (let p = this.parent.get(id); p; p = this.parent.get(p)) if (this.isForm(p)) return p;
    return null;
  }

  /** Reports whether markup below n is form markup. */
  private holdsForm(n: TreeNode): boolean {
    return n.children.some((c) => !!c.markup && (c.markup.kind === BASELINE_FORM || this.holdsForm(c)));
  }

  /**
   * Returns the form's actions (spec 6.5): the offered form actions that
   * name form, in action order, wherever their scope draws them. An action
   * scoped at level markup counts when it applies to at least one markup
   * entry that is not layout.
   */
  formActions(form: string): Action[] {
    if (!form) return [];
    return this.actions.filter((a) => {
      if (actionForm(a) !== form || !this.usable(a, form, "")) return false;
      if (a.scope.level === "page") return true;
      return (this.page.markup ?? []).some(({ id }) => {
        const m = this.markup.get(id);
        return !!m && this.matchMarkup(a.scope.target, m);
      });
    });
  }

  /**
   * Returns the action Enter in a one-line input of form runs (spec 6.5):
   * the form's one action of weight `main`, else its only action. Null when
   * there is none, or when the form has an autosave action, where Enter
   * keeps the input (spec 6.5.4).
   */
  enterAction(form: string): Action | null {
    if (this.autosaveAction(form)) return null;
    const acts = this.formActions(form);
    const main = acts.filter((a) => a.weight === "main");
    if (main.length === 1) return main[0]!;
    return acts.length === 1 ? acts[0]! : null;
  }

  /**
   * Returns the input blocks in the subtree of markup id, in block order,
   * whether or not it is a form that offers form actions (spec 6.5).
   */
  formBlocks(id: string): Block[] {
    const out: Block[] = [];
    const walk = (n: TreeNode | undefined): void => {
      for (const c of n?.children ?? []) {
        if (c.markup) walk(c);
        else if (c.block?.type === BASELINE_INPUT) out.push(c.block);
      }
    };
    walk(this.nodes.get(id));
    return out;
  }

  /**
   * Returns the inputs of form id in block order, with their decoded props,
   * or null when the form offers no form action (spec 6.5): it is not form
   * markup, has no label, holds or lies in another form, has an empty or
   * repeated input name, or an input whose props do not decode.
   */
  formInputs(id: string): FormInput[] | null {
    if (this.forms.has(id)) return this.forms.get(id)!;
    let out: FormInput[] | null = null;
    const m = this.markup.get(id);
    if (m && m.kind === BASELINE_FORM && m.label && this.formOf(id) === null && !this.holdsForm(this.nodes.get(id)!)) {
      out = [];
      const seen = new Set<string>();
      for (const block of this.formBlocks(id)) {
        const d = decodeInputV1(block.props);
        if (!d.ok || !d.value.name || seen.has(d.value.name)) {
          out = null;
          break;
        }
        seen.add(d.value.name);
        // A file input has no initial value and is never readonly (spec 6.5.2).
        const props = d.value.input === "file" ? { ...d.value, value: "", readonly: false } : d.value;
        out.push({ block, props });
      }
    }
    this.forms.set(id, out);
    return out;
  }

  /**
   * The paths a client may fetch early (spec 10.3), from the offered actions
   * of the page, each with its highest level. Only the first 16 actions that can count are
   * read, and no path or `to` over MAX_PATH bytes, which bounds the result.
   */
  prefetchPaths(): Record<string, PrefetchLevel> {
    const out = new Map<string, PrefetchLevel>();
    const add = (path: string | null, level: unknown): void => {
      if (path === null || encoder.encode(path).length > MAX_PATH || !validPath(path)) return;
      if (level === "visible" || (level === "intent" && !out.has(path))) out.set(path, level);
    };
    const marked = this.actions.filter(
      (a) =>
        (a.prefetch === "intent" || a.prefetch === "visible") &&
        a.kind === "open" &&
        !isFormAction(a) &&
        !!a.to &&
        encoder.encode(a.to).length <= MAX_PATH &&
        ["page", "markup", "block", "field", "mark"].includes(a.scope.level),
    );
    // At most 1000 paths are filled, subjects taken in page order.
    let fills = 0;
    const fill = (to: string, id: string, level: unknown): void => {
      if (fills < 1000) {
        fills++;
        add(this.fillPath(to, id, "", MAX_PATH), level);
      }
    };
    for (const a of marked.slice(0, 16)) {
      const { level, target } = a.scope;
      if (level === "page") fill(a.to!, this.page.subject ?? "", a.prefetch);
      else if (level === "markup") {
        for (const { id } of this.page.markup ?? []) {
          const m = this.markup.get(id);
          if (m && this.matchMarkup(target, m)) fill(a.to!, id, a.prefetch);
        }
      } else if (level === "block" || level === "field") {
        for (const { id } of this.page.blocks) {
          const b = this.blocks.get(id);
          if (b && this.matchBlock(target, b)) fill(a.to!, id, a.prefetch);
        }
      } else if (level === "mark") {
        for (const { id } of this.page.blocks) {
          const b = this.blocks.get(id);
          if (b && this.matchBlock(target, b)) for (const m of marks(b)) fill(a.to!, m.id, a.prefetch);
        }
      }
    }
    return Object.fromEntries(out);
  }

  /**
   * Reports whether action a is about item id by its scope alone: its level
   * fits the item and its target matches it (spec 6.2). Kind, class and
   * placeholders are not checked, so a may still not be offered. A block
   * fits levels `block`, `field` and `gesture` (every drop gesture fits, as
   * its targets decide), markup that is not layout fits `markup`, a kept
   * mark fits `mark`, and "" fits `page`. For developer tools.
   */
  applies(a: Action, id: string): boolean {
    const level = a.scope.level;
    if (id === "") return level === "page";
    const b = this.blocks.get(id);
    if (b) {
      if (level === "gesture" && a.scope.gesture === "drop") return true;
      if (level === "block" || level === "field") return this.matchBlock(a.scope.target, b);
      return level === "gesture" && (a.scope.gesture === "drag" || a.scope.gesture === "quote") && this.matchBlock(a.scope.target, b);
    }
    const m = this.markup.get(id);
    if (m) return level === "markup" && this.matchMarkup(a.scope.target, m);
    const found = this.marks.get(id);
    return !!found && level === "mark" && this.matchBlock(a.scope.target, found.block);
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
        if (a.kind === "submit" && !cls?.actions?.includes(a.id)) return false;
        return this.usable(a, id, "");
      }
      if (a.scope.level !== "gesture") return false;
      if (a.scope.gesture === "drop") return this.targetsFor(a, b).length > 0;
      // A form action at gesture level is not offered (spec 6.5).
      if (a.scope.gesture === "drag" || a.scope.gesture === "quote")
        return (
          this.matchBlock(a.scope.target, b) && !!cls?.actions?.includes(a.id) && this.runs(a) && !isFormAction(a)
        );
      return false;
    });
  }

  /**
   * Returns the actions on mark id: actions of level `mark` whose target
   * matches the mark's block. A submit applies only when the mark's own
   * class lists it (spec 3.1, 6.2, 6.3). A mark the client ignores has none.
   */
  markActions(id: string): Action[] {
    const found = this.marks.get(id);
    if (!found) return [];
    const { mark, block } = found;
    const cls = mark.class ? this.page.classes?.[mark.class] : undefined;
    return this.actions.filter((a) => {
      if (a.scope.level !== "mark" || !this.matchBlock(a.scope.target, block)) return false;
      if (a.kind === "submit" && !cls?.actions?.includes(a.id)) return false;
      return this.usable(a, id, "");
    });
  }

  /** Returns the kept marks of block id, in order (spec 3.1). */
  marksOf(id: string): Mark[] {
    const b = this.blocks.get(id);
    return b ? marks(b) : [];
  }

  /** Returns the actions on field of block id. */
  fieldActions(id: string, field: string): Action[] {
    const b = this.blocks.get(id);
    if (!b) return [];
    const cls = this.classOf(b);
    return this.actions.filter((a) => {
      if (a.scope.level !== "field" || a.scope.field !== field || !this.matchBlock(a.scope.target, b)) return false;
      if (!cls?.edit?.includes(field)) return false;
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

  /**
   * Resolves the placeholders of `a.to` (spec 6.6). Returns null when a
   * placeholder has no value. It does not look at `a.kind`.
   */
  fill(a: Action, subject: string, target = ""): string | null {
    return this.fillPath(a.to ?? "", subject, target);
  }

  /** Resolves the placeholders of `a.until` as {@link Resolver.fill} does for `to` (spec 6.6, 10.1). */
  fillUntil(a: Action, subject: string, target = ""): string | null {
    return this.fillPath(a.until ?? "", subject, target);
  }

  private fillPath(tmpl: string, subject: string, target: string, max = Infinity): string | null {
    let ok = true;
    // Gives up once the values alone pass max, so a long value is not copied again and again.
    let used = 0;
    const out = tmpl.replace(PLACEHOLDER, (_m, name: string) => {
      let v = "";
      if (name === "id") v = subject;
      else if (name === "subject") v = this.page.subject ?? "";
      else if (name === "target") v = target;
      else if (name.length > 6 && name.startsWith("props.")) v = this.subjectProp(subject, name.slice(6));
      if (v === "" || v === "." || v === "..") ok = false;
      used += v.length;
      if (used > max) ok = false;
      return used > max ? "" : escape(v);
    });
    return ok ? out : null;
  }

  /**
   * Builds the path query form a opens (spec 6.5.1); its form is `a.form`.
   * values holds what the user entered by input name. A name absent from
   * values takes the input's initial value; null clears it. A `readonly`
   * input always gives its initial value.
   */
  query(a: Action, values: Record<string, unknown> = {}): QueryResult {
    const subject = actionForm(a);
    if (!isQueryForm(a) || !this.formActions(subject).includes(a)) return { ok: false, reason: "not_offered" };
    const filled = this.fill(a, subject)!;
    // n is the byte length of the path so far. Pairs stop being encoded once
    // it passes MAX_PATH, so the work is bounded whatever the input size; an
    // escaped value is never shorter than the raw one.
    const bytes = (s: string): number => encoder.encode(s).length;
    const pairs: string[] = [];
    let n = bytes(filled);
    let missing = false;
    let tooLong = n > MAX_PATH;
    for (const { props: input } of this.formInputs(subject)!) {
      const vs = inputPairs(input, values);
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

  /**
   * Returns the `values` a submit form action on form id sends (spec 6.5),
   * keyed by input name: a boolean for `boolean`, a list for `multichoice`
   * and a string otherwise. values holds what the user entered, as for
   * {@link Resolver.query}.
   */
  formValues(id: string, values: Record<string, unknown> = {}): FormValuesResult {
    const inputs = this.formInputs(id);
    if (!inputs) return { ok: false, reason: "not_offered" };
    const out: Record<string, unknown> = {};
    let missing = false;
    for (const { props: input } of inputs) {
      const vs = inputPairs(input, values);
      if (vs === null) return { ok: false, reason: "not_offered" };
      if (input.required && vs.length === 0) missing = true;
      out[input.name] = submitValue(input.input, vs);
    }
    return missing ? { ok: false, reason: "required" } : { ok: true, values: out };
  }

  /**
   * Returns the autosave action of form id (spec 6.5.4): the one submit
   * among the form's actions with `commit: "change"`, whatever its scope.
   * Null when there is none or several, when that action has a `confirm`,
   * or when the form holds a `file` input.
   */
  autosaveAction(id: string): Action | null {
    const inputs = this.formInputs(id);
    if (!inputs || inputs.some((i) => i.props.input === "file")) return null;
    const auto = this.formActions(id).filter((a) => a.kind === "submit" && a.commit === "change");
    return auto.length === 1 && !auto[0]!.confirm ? auto[0]! : null;
  }

  /**
   * Returns what the change of autosave action a on form id sends when the
   * user keeps value in input name (spec 6.5.4): `values` with that one
   * input, and the form's token for its field when `touches` names it.
   * effective is the value of the input's last pending change, if any;
   * else its value on this page counts. `unchanged`: the value equals it.
   */
  changeSubmit(a: Action, id: string, name: string, value: unknown, effective?: unknown): ChangeResult {
    if (this.autosaveAction(id)?.id !== a.id) return { ok: false, reason: "not_offered" };
    const input = this.formInputs(id)!.find((i) => i.props.name === name)?.props;
    if (!input || input.readonly) return { ok: false, reason: "not_offered" };
    const vs = queryValues(input.input, value);
    const was = queryValues(input.input, effective === undefined ? initialValue(input) : effective);
    if (vs === null || was === null) return { ok: false, reason: "not_offered" };
    if (input.required && vs.length === 0) return { ok: false, reason: "required" };
    if (vs.length === was.length && vs.every((v, i) => v === was[i])) return { ok: false, reason: "unchanged" };
    return { ok: true, values: { [name]: submitValue(input.input, vs) }, preconditions: this.preconditions(a, id, [name]) };
  }

  private subjectProp(id: string, prop: string): string {
    const props = this.blocks.get(id)?.props ?? this.markup.get(id)?.props;
    const v = props?.[prop];
    return typeof v === "string" ? v : "";
  }

  /**
   * Returns the subject's version tokens for the fields a submit action
   * touches: of the subject block, or of the form for a form action, whatever
   * subject is (spec 6.5). With fields, only those fields: the inputs a
   * change of an autosave action sends (spec 6.5.4).
   */
  preconditions(a: Action, subject: string, fields?: readonly string[]): Record<string, string> {
    if (a.kind !== "submit") return {};
    const form = actionForm(a);
    const b = form ? this.markup.get(form) : this.blocks.get(subject);
    const out: Record<string, string> = {};
    for (const f of a.touches ?? []) {
      if (fields && !fields.includes(f)) continue;
      const t = b?.v?.[f];
      if (t !== undefined) out[f] = t;
    }
    return out;
  }
}

/**
 * Returns the form a names when a is a form action (spec 6.5): an action of
 * kind `submit` or `open` with a non-empty `form`. Returns "" for any other
 * action.
 */
export function actionForm(a: Action | null | undefined): string {
  if (!a || (a.kind !== "submit" && a.kind !== "open")) return "";
  return typeof a.form === "string" ? a.form : "";
}

/** Reports whether a is a form action (spec 6.5). It does not say whether it is offered. */
export function isFormAction(a: Action | null | undefined): boolean {
  return actionForm(a) !== "";
}

/** Reports whether a is a query form: an open form action (spec 6.5.1). */
export function isQueryForm(a: Action | null | undefined): boolean {
  return !!a && a.kind === "open" && isFormAction(a);
}

/** One input of a form: its block and decoded props (spec 6.5). */
export interface FormInput {
  block: Block;
  props: InputV1;
}

/** The pairs input gives with the user's values, or null for a value of the wrong shape (spec 6.5.1). */
function inputPairs(input: InputV1, values: Record<string, unknown>): string[] | null {
  const v = !input.readonly && Object.hasOwn(values, input.name) ? values[input.name] : initialValue(input);
  return queryValues(input.input, v);
}
