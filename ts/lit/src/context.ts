import {
  applicableSubjects,
  bulkActions,
  isBulkDrop,
  selectKey,
  type Applicable,
  FIELD_LIST,
  isBulk,
  MAX_SUBJECTS,
  isQueryForm,
  queryIntent,
  outcomeNav,
  PageSession,
  problemList,
  Resolver,
  type Action,
  type baseline,
  type Block,
  type Input,
  type Nav,
  type Outcome,
  type Page,
  type Performance,
  type Problem,
  type Screen,
} from "@sourcehaven/halyard";
import type { FileTransport } from "./files.js";
import type { PerformOptions, Renderers } from "./renderers.js";

/** How a path opens: on top of the stack, in place of the current screen, or as a new stack, as a shell entry does. */
export type OpenMode = "drill" | "replace" | "reset";

/** What a page context needs from the app. */
export interface ScreenHost {
  /** Applies navigation from the screen key. `warnings` go to the screen that becomes current when key leaves. */
  navigate(n: Nav, from: string, warnings?: Problem[]): void;
  isCurrent(key: string): boolean;
  stackFor(key: string): Screen[];
  /** Shows a notice outside the page, such as a refusal of a screen the user left. */
  notice(text: string, problems?: Problem[]): void;
  update(): void;
  /** Starts a new stack at path, as a shell entry does. Asks first when a form has unsaved edits. */
  reset(path: string): void;
  /** The URL of a page path for a real link, or null when there is none. */
  href(path: string): string | null;
  /** The path of the current screen. */
  current(): string;
  /** How files move, or null when the app has no uploads or downloads. */
  files: FileTransport | null;
  /** The URL of a server path for an image, or null. */
  asset(path: string): string | null;
  /** Fetches a page without showing it, for relation inputs. */
  fetchPage(path: string, signal?: AbortSignal): Promise<Page>;
  /** Marks form id as having unsaved edits, or not. */
  dirty(id: string, on: boolean): void;
  /**
   * Opens to, the filled `to` of an action of kind `open` with `region`, in
   * that region (spec 10.2.3). Returns false when the current screen has no
   * such region; the action then opens to as a screen.
   */
  openRegion?(action: Action, to: string, from: string): boolean;
  /** Whether the screen key is presented, or null when it cannot be. */
  presenting?(key: string): boolean | null;
  present?(key: string): void;
  /** Called after any stored outcome, so pages no stream keeps fresh can be fetched again (spec 10.2.5). */
  stored?(): void;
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
  /** Set when the submit has waited long enough to say "Saving…". */
  saving?: boolean;
  /** Set once the user changed an input. */
  edited?: boolean;
  /** The pending apply of a filter, while the user types. */
  timer?: ReturnType<typeof setTimeout> | undefined;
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
  /** A submit action asking its `confirm` question; run sends it on yes (spec 6.1.5). */
  confirming: { action: Action; run: () => void } | null = null;
  highlighted: string | null = null;
  /** The current step of a deck lens. */
  readonly deck = { id: "", at: 0 };
  /** The block being dragged, for drop targets. */
  dragging: string | null = null;
  /** Warnings of an outcome that dismissed or replaced the screen it came from, shown here (spec 10.1). */
  carried: Problem[] = [];
  /** Submits waiting for their outcome. The app selects `focus` only when none is left, so navigation can drop it first. */
  sending = 0;
  /** The selected block or markup id (vocabulary selection rules), or "". */
  selection = "";
  /** The blocks chosen for a bulk action (spec 6.8), in the order chosen. */
  chosen: string[] = [];
  /** Ids of the actions whose submit waits for its outcome. */
  readonly running = new Map<string, number>();
  /** Subjects whose submit waits for its outcome; "" is the page. */
  readonly busy = new Map<string, number>();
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

  presenting(): boolean | null {
    return this.host.presenting?.(this.key) ?? null;
  }
  present(): void {
    this.host.present?.(this.key);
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

  /** Opens path: on top of this screen, in its place, or as a new stack. */
  open(path: string, mode: OpenMode = "drill"): void {
    if (mode === "reset") this.host.reset(path);
    else this.host.navigate(mode === "replace" ? { to: path, intent: "replace" } : { to: path }, this.key);
  }

  /** The URL of a page path for a real link, or null. */
  href(path: string): string | null {
    return this.host.href(path);
  }

  /** The URL a navigation action leads to, for a real link, or null when it has none or is not plain navigation. */
  actionHref(action: Action, subject: string): string | null {
    if (action.kind !== "open" || !action.to || isQueryForm(action)) return null;
    const to = this.resolver?.fill(action, subject);
    return to ? this.host.href(to) : null;
  }

  /** The bulk actions of the page (spec 6.8). */
  manyActions(): Action[] {
    return (this.session.page?.actions ?? []).filter(isBulk);
  }

  /** The bulk actions, except bulk drops, that apply to at least one chosen block, with those blocks (spec 6.8). */
  chosenActions(): Applicable[] {
    const r = this.resolver;
    return r ? bulkActions(r, this.chosen).filter((x) => !isBulkDrop(x.action)) : [];
  }

  /** The group key of block id, or null when it is not selectable (spec 6.8). */
  selectKey(id: string): string | null {
    const r = this.resolver;
    return r ? selectKey(r, id) : null;
  }

  /** Adds id to the bulk choice, or removes it. A block of another key than the chosen ones is not added (spec 6.8). */
  choose(id: string, on: boolean): void {
    const has = this.chosen.includes(id);
    const key = this.selectKey(id);
    const fits = key !== null && (this.chosen.length === 0 || this.selectKey(this.chosen[0]!) === key);
    if (on && !has && fits && this.chosen.length < MAX_SUBJECTS) this.chosen = [...this.chosen, id];
    else if (!on && has) this.chosen = this.chosen.filter((x) => x !== id);
    this.update();
  }

  /** Drops chosen ids that left the page, are no longer selectable, or have another key than the first kept one (spec 6.8). */
  pruneChosen(): void {
    let key: string | null = null;
    const kept = this.chosen.filter((id) => {
      const k = this.selectKey(id);
      if (k === null) return false;
      key ??= k;
      return k === key;
    });
    if (kept.length !== this.chosen.length) this.chosen = kept;
  }

  /** Runs a bulk action for the chosen blocks it applies to. No optimistic change is shown; it waits for the outcome (spec 6.8). */
  performMany(action: Action, confirmed = false): void {
    const r = this.resolver;
    if (!r || !isBulk(action) || isBulkDrop(action)) return;
    if (!confirmed && this.askConfirm(action, () => this.performMany(action, true))) return;
    const ids = applicableSubjects(r, action, this.chosen).slice(0, MAX_SUBJECTS);
    if (!ids.length) return;
    const perf: Performance = { subjects: ids };
    if (action.form?.length) {
      this.ask(action, action.form.map((i) => ({ ...i })), perf);
      return;
    }
    void this.send(action, perf);
  }

  /** Submits action and resolves to its outcome, or null when it failed. Lenses use it for composers and quick add. */
  submit(action: Action, perf: Performance): Promise<Outcome | null> {
    return this.send(action, perf);
  }

  /** Whether a submit of the action, or for the subject, waits for its outcome. */
  isRunning(actionId: string): boolean {
    return (this.running.get(actionId) ?? 0) > 0;
  }
  isBusy(subject: string): boolean {
    return (this.busy.get(subject) ?? 0) > 0;
  }

  /** The path of the current screen, for active menu entries. */
  current(): string {
    return this.host.current();
  }

  /** How files move, or null. */
  get files(): FileTransport | null {
    return this.host.files;
  }

  /** The URL of a server path for an image, or null. */
  asset(path: string): string | null {
    return this.host.asset(path);
  }

  /** Fetches a page without showing it, for relation inputs. */
  fetchPage(path: string, signal?: AbortSignal): Promise<Page> {
    return this.host.fetchPage(path, signal);
  }

  /** Marks form id as having unsaved edits, or not. */
  dirty(id: string, on: boolean): void {
    this.host.dirty(id, on);
  }

  private confirmed = false;

  /** Asks action's `confirm` question, if any, and runs run on yes. Returns whether it asked. */
  private askConfirm(action: Action, run: () => void): boolean {
    if (!action.confirm) return false;
    this.confirming = { action, run };
    this.update();
    return true;
  }

  private withConfirmed(f: () => void): void {
    this.confirmed = true;
    try {
      f();
    } finally {
      this.confirmed = false;
    }
  }

  /** Runs an action: asks its confirm question, opens it, asks for its target or form, or submits it. */
  perform(action: Action, subject?: string, opts: PerformOptions = {}): void {
    const r = this.resolver;
    if (!r) return;
    const subj = subject ?? r.page.subject ?? "";
    const target = opts.target;
    if (isQueryForm(action)) {
      // A query form with a file input is not offered (spec 6.5.2).
      if (action.form?.some((i) => i.type === "file")) return;
      // A query form asks for its inputs, then opens a path built from them (spec 6.5.1).
      this.ask(action, action.form ?? [], { ...(subj ? { subject: subj } : {}), ...(target ? { target } : {}) });
      return;
    }
    if (action.kind === "open" || action.kind === "dismiss") {
      const to = action.to ? r.fill(action, subj, target ?? "") : undefined;
      if (to === null) return;
      this.go(action, to, subj, target);
      return;
    }
    // This client runs no vocabulary kinds, so the resolver offers no other kind.
    if (action.kind !== "submit") return;
    // The question comes first, before a target or a form (spec 6.1.5).
    if (!this.confirmed && this.askConfirm(action, () => this.withConfirmed(() => this.perform(action, subject, opts)))) return;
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
    else {
      // The form's values come from this page: its tokens go with them (spec 7.3, rule 11).
      const read = this.session.read();
      this.ask(action, inputs, read ? { ...perf, read } : perf);
    }
  }

  /** Follows an action of kind `open` or `dismiss`, with its `to`, intent and until (spec 6.1, 10.1). */
  private go(action: Action, to: string | undefined, subject: string, target: string | undefined, intent = action.intent): void {
    const dismiss = action.kind === "dismiss";
    const until = dismiss && action.until ? this.resolver?.fillUntil(action, subject, target ?? "") : undefined;
    if (until === null) return;
    if (!dismiss && action.region && to && this.host.openRegion?.(action, to, this.key)) return;
    const n: Nav = {};
    if (to) n.to = to;
    if (intent) n.intent = intent;
    if (dismiss) n.dismiss = true;
    if (until) n.until = until;
    this.host.navigate(n, this.key);
  }

  private ask(action: Action, inputs: Input[], perf: Performance): void {
    this.form = this.request(action, inputs, perf);
    this.update();
  }

  /** A new form request with its own element ids. */
  request(action: Action, inputs: Input[], perf: Performance): FormRequest {
    return { action, inputs, perf, errors: {}, id: `hy-f${++formCounter}` };
  }

  private filters = new Map<string, FormRequest>();

  /**
   * The request of a query form in the filter bar. Its inputs start from the
   * page, which shows the current filter (spec 6.5.1). The request keeps its
   * id across pages, so the bar's elements, focus and caret stay. keep holds
   * the inputs while the user types in the bar, so text typed while a filter
   * loads is not overwritten.
   */
  filterRequest(action: Action, keep = false): FormRequest {
    const old = this.filters.get(action.id);
    if (old && (old.action === action || keep)) {
      old.action = action;
      return old;
    }
    const subject = this.session.page?.subject;
    const req = this.request(action, (action.form ?? []).map((i) => ({ ...i })), subject ? { subject } : {});
    if (old) req.id = old.id;
    this.filters.set(action.id, req);
    return req;
  }

  /** Takes over the filter bar of the screen this one replaced, so typing goes on in the same elements. */
  adoptFilters(from: PageContext): void {
    this.filters = from.filters;
  }

  /** Opens the path of a query form with the user's values. */
  openQuery(action: Action, perf: Performance): void {
    const r = this.resolver;
    if (!r) return;
    const q = r.query(action, perf.subject ?? "", perf.target ?? "", perf.values ?? {});
    // A query form on its own page replaces the screen in place (spec 6.5.1).
    if (q.ok) this.go(action, q.path, perf.subject ?? "", perf.target, queryIntent(action, this.session.page?.path ?? "", q.path));
    else this.fail(q.reason === "required" ? "Fill in the required fields." : q.reason === "too_long" ? "The search is too long." : "This action is not available.");
  }

  /**
   * Submits action and follows the outcome's navigation (spec 7.3, 10.1).
   * With form, the form stays open until the outcome: a refusal that names
   * its inputs (`/values/<name>`) shows next to them, and anything else
   * closes it.
   */
  async send(action: Action, perf: Performance, form?: FormRequest): Promise<Outcome | null> {
    if (form) {
      form.busy = true;
      this.update();
    }
    const subject = perf.subject ?? "";
    const bump = (m: Map<string, number>, k: string, d: number): void => {
      const n = (m.get(k) ?? 0) + d;
      if (n > 0) m.set(k, n);
      else m.delete(k);
    };
    this.sending++;
    bump(this.running, action.id, 1);
    bump(this.busy, subject, 1);
    this.carried = [];
    if (perf.subjects) {
      // Blocks that left the page while a bulk form was open are not sent (spec 6.8).
      const ids = new Set(this.session.page?.blocks.map((b) => b.id) ?? []);
      perf = { ...perf, subjects: perf.subjects.filter((id) => ids.has(id)) };
      if (perf.subjects!.length === 0) {
        this.sending--;
        bump(this.running, action.id, -1);
        bump(this.busy, subject, -1);
        this.closeForm(form, false);
        this.fail("The chosen items are no longer on the page.");
        return null;
      }
    }
    let out: Outcome;
    try {
      const stack = this.host.stackFor(this.key);
      out = await this.session.submit(action, stack.length ? { ...perf, stack } : perf);
    } catch (e) {
      const timeout = e instanceof DOMException && e.name === "TimeoutError";
      this.fail(timeout ? "The server did not answer. The page was fetched again." : "The action could not be sent. Try again.");
      if (form) form.busy = form.saving = false;
      return null;
    } finally {
      this.sending--;
      bump(this.running, action.id, -1);
      bump(this.busy, subject, -1);
      this.update();
    }
    const current = this.host.isCurrent(this.key);
    // A closed screen's session no longer keeps the outcome's problems, so read them from the outcome.
    const refused = problemList(out.refused);
    const warnings = problemList(out.warnings);
    if (out.outcome !== "stored") {
      if (form && current && this.keepForm(form, refused)) return out;
      this.closeForm(form, false);
      if (!current) this.host.notice("An action on a page you left was refused.", refused);
      return out;
    }
    this.closeForm(form);
    this.host.stored?.();
    // A stored bulk action unchooses each sent block without a warning, with or without a form (spec 6.8).
    if (perf.subjects?.length && this.chosen.length) {
      const done = new Set(perf.subjects.filter((id) => !warnings.some((w) => w.subject === id)));
      this.chosen = this.chosen.filter((id) => !done.has(id));
      this.update();
    }
    if (!current && warnings.length) this.host.notice("An action on a page you left was stored with warnings.", warnings);
    const n = outcomeNav(out);
    if (!n.to && n.dismiss !== true) return out;
    // A late outcome does not move a user who has moved on.
    if (!current) return out;
    this.session.takeFocus();
    const leaves = n.dismiss === true || (n.intent === "replace" && !!n.to);
    this.host.navigate(n, this.key, leaves ? warnings : undefined);
    return out;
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

  /** Ends a form after its outcome: a dialog closes; the form of a form page starts again, empty, after a stored submit. */
  private closeForm(form: FormRequest | undefined, stored = true): void {
    if (!form) return;
    form.busy = false;
    form.saving = false;
    if (this.form === form) this.form = null;
    else {
      this.update();
      return;
    }
    this.host.dirty(form.id, false);
    this.update();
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
