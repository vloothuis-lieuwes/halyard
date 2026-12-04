import {
  FIELD_LIST,
  isQueryForm,
  outcomeNav,
  PageSession,
  problemList,
  Resolver,
  type Action,
  type baseline,
  type Block,
  type Input,
  type Nav,
  type Page,
  type Performance,
  type Problem,
  type Screen,
} from "@sourcehaven/halyard";
import type { PerformOptions, Renderers } from "./renderers.js";

/** What a page context needs from the app. */
export interface ScreenHost {
  /** Applies navigation from the screen key. `warnings` go to the screen that becomes current when key leaves. */
  navigate(n: Nav, from: string, warnings?: Problem[]): void;
  isCurrent(key: string): boolean;
  stackFor(key: string): Screen[];
  /** Shows a notice outside the page, such as a refusal of a screen the user left. */
  notice(text: string, problems?: Problem[]): void;
  update(): void;
}

/** A form the user fills before a submit or a query. */
export interface FormRequest {
  action: Action;
  inputs: Input[];
  perf: Performance;
  /** Messages per input index, from the last check. */
  errors: Record<number, string>;
  /** Prefix of the element ids of this form. */
  id: string;
  /** Set while the submit of this form waits for its outcome. */
  busy?: boolean;
}

let formCounter = 0;

/** A choice of drop targets for the twin of a drop gesture (spec 6.4). */
export interface TargetRequest {
  action: Action;
  subject: string;
  targets: { id: string; label: string }[];
}

/** What the views of one screen share: the session, the resolver, the registry and open requests. */
export class PageContext {
  form: FormRequest | null = null;
  targets: TargetRequest | null = null;
  highlighted: string | null = null;
  /** The block being dragged, for drop targets. */
  dragging: string | null = null;
  /** Warnings of an outcome that dismissed or replaced the screen it came from, shown here (spec 10.1). */
  carried: Problem[] = [];
  /** Submits waiting for their outcome. The app selects `focus` only when none is left, so navigation can drop it first. */
  sending = 0;
  private cached: { page: Page; resolver: Resolver | null } | null = null;

  constructor(
    readonly key: string,
    readonly session: PageSession,
    readonly renderers: Renderers,
    private readonly host: ScreenHost,
  ) {}

  update(): void {
    this.host.update();
  }

  /** The resolver of the shown page, or null when the page is invalid. */
  get resolver(): Resolver | null {
    const page = this.session.page;
    if (!page) return null;
    if (this.cached?.page !== page) {
      let r: Resolver | null = null;
      try {
        r = new Resolver(page);
      } catch {
        console.warn("halyard: invalid page");
      }
      this.cached = { page, resolver: r };
    }
    return this.cached.resolver;
  }

  pageActions(): Action[] {
    return this.resolver?.pageActions() ?? [];
  }
  blockActions(id: string): Action[] {
    return this.resolver?.blockActions(id) ?? [];
  }
  markupActions(id: string): Action[] {
    return this.resolver?.markupActions(id) ?? [];
  }
  fieldActions(id: string, field: string): Action[] {
    return this.resolver?.fieldActions(id, field) ?? [];
  }

  /** Opens path on top of this screen. */
  open(path: string): void {
    this.host.navigate({ to: path }, this.key);
  }

  /** Runs an action: opens it, asks for its target or form, or submits it. */
  perform(action: Action, subject?: string, opts: PerformOptions = {}): void {
    const r = this.resolver;
    if (!r) return;
    const subj = subject ?? r.page.subject ?? "";
    const target = opts.target;
    if (isQueryForm(action)) {
      // A query form asks for its inputs, then opens a path built from them (spec 6.5.1).
      this.ask(action, action.form ?? [], { ...(subj ? { subject: subj } : {}), ...(target ? { target } : {}) });
      return;
    }
    if (!action.submit) {
      const to = action.to ? r.fill(action, subj, target ?? "") : undefined;
      if (to === null) return;
      this.go(action, to, subj, target);
      return;
    }
    if (action.scope.level === "gesture" && action.scope.gesture === "drop" && !target) {
      const markup = r.page.markup ?? [];
      const targets = r.dropTargets(action.id, subj).map((id) => {
        const m = markup.find((x) => x.id === id);
        return { id, label: m?.label || id };
      });
      this.targets = { action, subject: subj, targets };
      this.update();
      return;
    }
    const field = opts.field ?? action.scope.field;
    const perf: Performance = {};
    if (subj) perf.subject = subj;
    if (target) perf.target = target;
    if (field) perf.field = field;
    let inputs = (action.form ?? []).map((i) => ({ ...i }));
    if (action.scope.level === "field" && field) {
      // A field action sends the new value as `value` (spec 6.7). It starts as the current one.
      const entry = this.fieldEntry(subj, field);
      const current = entry?.value ?? "";
      if (inputs.length === 0) {
        inputs = [{ name: "value", label: entry?.label || field, type: "text", value: current }];
      } else {
        const i = inputs.find((x) => x.name === "value" && x.value === undefined);
        if (i) i.value = current;
      }
    }
    if (inputs.length === 0) void this.send(action, perf);
    else this.ask(action, inputs, perf);
  }

  /** Follows a navigation-only action to `to`, with its intent, dismiss and until (spec 6.1, 10.1). */
  private go(action: Action, to: string | undefined, subject: string, target: string | undefined): void {
    const until = action.until ? this.resolver?.fillUntil(action, subject, target ?? "") : undefined;
    if (until === null) return;
    const n: Nav = {};
    if (to) n.to = to;
    if (action.intent) n.intent = action.intent;
    if (action.dismiss === true) n.dismiss = true;
    if (until) n.until = until;
    this.host.navigate(n, this.key);
  }

  private ask(action: Action, inputs: Input[], perf: Performance): void {
    this.form = { action, inputs, perf, errors: {}, id: `hy-f${++formCounter}` };
    this.update();
  }

  /** Opens the path of a query form with the user's values. */
  openQuery(action: Action, perf: Performance): void {
    const r = this.resolver;
    if (!r) return;
    const q = r.query(action, perf.subject ?? "", perf.target ?? "", perf.values ?? {});
    if (q.ok) this.go(action, q.path, perf.subject ?? "", perf.target);
    else this.fail(q.reason === "required" ? "Fill in the required fields." : q.reason === "too_long" ? "The search is too long." : "This action is not available.");
  }

  /**
   * Submits action and follows the outcome's navigation (spec 7.3, 10.1).
   * With form, the form stays open until the outcome: a refusal that names
   * its inputs (`/values/<name>`) shows next to them, and anything else
   * closes it.
   */
  async send(action: Action, perf: Performance, form?: FormRequest): Promise<void> {
    if (form) {
      form.busy = true;
      this.update();
    }
    this.sending++;
    this.carried = [];
    let out;
    try {
      out = await this.session.submit(action, { ...perf, stack: this.host.stackFor(this.key) });
    } catch (e) {
      const timeout = e instanceof DOMException && e.name === "TimeoutError";
      this.fail(timeout ? "The server did not answer. The page was fetched again." : "The action could not be sent. Try again.");
      if (form) form.busy = false;
      return;
    } finally {
      this.sending--;
      this.update();
    }
    const current = this.host.isCurrent(this.key);
    // A closed screen's session no longer keeps the outcome's problems, so read them from the outcome.
    const refused = problemList(out.refused);
    const warnings = problemList(out.warnings);
    if (out.outcome !== "stored") {
      if (form && current && this.keepForm(form, refused)) return;
      this.closeForm(form);
      if (!current) this.host.notice("An action on a page you left was refused.", refused);
      return;
    }
    this.closeForm(form);
    if (!current && warnings.length) this.host.notice("An action on a page you left was stored with warnings.", warnings);
    const n = outcomeNav(out);
    if (!n.to && n.dismiss !== true) return;
    // A late outcome does not move a user who has moved on.
    if (!current) return;
    this.session.takeFocus();
    const leaves = n.dismiss === true || (n.intent === "replace" && !!n.to);
    this.host.navigate(n, this.key, leaves ? warnings : undefined);
  }

  /** Shows problems on the inputs they name. Returns false when none names an input (spec 8). */
  private keepForm(form: FormRequest, problems: Problem[]): boolean {
    const errors: Record<number, string> = {};
    for (const p of problems) {
      const m = /^\/values\/([^/]+)$/.exec(p.path ?? "");
      const i = m ? form.inputs.findIndex((x) => x.name === m[1]!.replace(/~1/g, "/").replace(/~0/g, "~")) : -1;
      if (i >= 0) errors[i] = p.detail || p.code;
    }
    if (Object.keys(errors).length === 0 || this.form !== form) return false;
    form.errors = errors;
    form.busy = false;
    this.update();
    return true;
  }

  private closeForm(form: FormRequest | undefined): void {
    if (form && this.form === form) {
      this.form = null;
      this.update();
    }
  }

  /** Tells the user that something went wrong. */
  fail(message: string): void {
    this.host.notice(message);
  }

  /** The baseline field of block id named field, from its field lists. */
  fieldEntry(id: string, field: string): baseline.Field | null {
    const b: Block | undefined = this.session.page?.blocks.find((x) => x.id === id);
    if (!b) return null;
    const types = this.renderers.catalog.propTypes(b.type);
    const props = this.renderers.catalog.decode("block", b.type, b.props ?? {})?.value as Record<string, unknown> | undefined;
    if (!types || !props) return null;
    for (const [name, t] of Object.entries(types)) {
      if (t !== FIELD_LIST) continue;
      for (const f of (props[name] as baseline.Field[] | undefined) ?? []) if (f.field === field) return f;
    }
    return null;
  }
}
