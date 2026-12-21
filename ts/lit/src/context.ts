import { present, type FormAdvice, type InputPresentation } from "./presentation.js";
import { msg } from "./i18n.js";
import {
  actionForm,
  isTypeName,
  applicableSubjects,
  bulkActions,
  isBulkDrop,
  selectKey,
  type Applicable,
  FIELD_LIST,
  isBulk,
  MAX_SUBJECTS,
  initialValue,
  isQuote,
  needsInput,
  queryIntent,
  outcomeNav,
  PageSession,
  problemList,
  Resolver,
  type Action,
  type baseline,
  type Block,
  type Nav,
  type Outcome,
  type Page,
  type Performance,
  type Choice,
  type Problem,
  type QuoteValues,
  type ReadPoint,
  type Screen,
  SubmitDropped,
} from "@sourcehaven/halyard";
import type { FileTransport } from "./files.js";
import { checkInputs, SAVING_MS } from "./form.js";
import type { MarkItem, MenuHead, PerformOptions, Renderers } from "./renderers.js";
import { Settled, userActs } from "./kinds.js";
import { quotes } from "./quote.js";

/**
 * How the client drew an item: its registered view, its label only (markup
 * whose view drew nothing), or as unsupported.
 */
export type DrawnAs = "view" | "label" | "unsupported";

/** How each item was drawn, with a version that changes on every write, so developer tools can cache by it. */
export class DrawnMap extends Map<string, DrawnAs> {
  version = 0;
  override set(k: string, v: DrawnAs): this {
    this.version++;
    return super.set(k, v);
  }
  override clear(): void {
    this.version++;
    super.clear();
  }
}

/** How a path opens: on top of the stack, in place of the current screen, or as a new stack, as a shell entry does. */
export type OpenMode = "drill" | "replace" | "reset";

/** What a page context needs from the app. */
export interface ScreenHost {
  area?(ctx: PageContext, block: Block): import("./renderers.js").View | undefined;
  /** Applies navigation from the screen key. `warnings` go to the screen that becomes current when key leaves. */
  navigate(n: Nav, from: string, warnings?: Problem[], choice?: Choice): void;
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
   * such region; the action then opens to as a screen. subject is the
   * block the action acts on, or "", and null for a query form, which
   * has no opener to toggle (spec 10.2.3).
   */
  openRegion?(action: Action, to: string, from: string, subject: string | null): boolean;
  /**
   * Updates the region page this context shows in place with to, the same
   * page with another query (spec 10.2.3). Returns false when to is not in
   * place, or the context is not a region page.
   */
  inPlace?(to: string): boolean;
  /** Whether the screen key is presented, or null when it cannot be. */
  presenting?(key: string): boolean | null;
  present?(key: string): void;
  /**
   * Opens path, a create entry of relation input id on the screen from, as
   * a task, and remembers it as the screen's pending create (spec 6.5.2).
   * Absent where a page offers no create, such as on a region page.
   */
  openCreate?(from: string, id: string, path: string): void;
  /** Called after any stored outcome, so pages no stream keeps fresh can be fetched again (spec 10.2.5). */
  stored?(): void;
  /**
   * Counts a `needs_input` outcome the client follows, or, with reset, a
   * user action (spec 7.2). Returns whether the client may follow one more.
   * Absent: it always may.
   */
}

/** The state of one form on a page (spec 6.5). What the user typed is kept per input block in {@link PageContext.typed}. */
export interface FormState {
  showEmpty?: boolean;
  /** Messages per input block id, from the last check or refusal. */
  errors: Record<string, string>;
  refused?: Set<string>;
  /** Set while a submit of this form waits for its outcome. */
  busy?: boolean;
  /** Set when the submit has waited long enough to say "Saving…". */
  saving?: boolean;
  /** The id of the action whose submit waits. */
  action?: string;
  /** The pending apply of a query form, while the user types. */
  timer?: ReturnType<typeof setTimeout> | undefined;
  /** The drawn form element, for a form action drawn away from it: its uploads and relation inputs. */
  el?: HTMLFormElement | undefined;
}

/** The autosave state of one input block (spec 6.5.4). */
export interface AutoState {
  /** The page the draft started on: its tokens go with the change. */
  read?: ReadPoint | null;
  /** Edited since its last keep. */
  edited: boolean;
  /** The values of its changes that wait for their outcome, oldest first. */
  pending: unknown[];
  /** What the last change did, while it waits or failed. */
  status?: "saving" | "error";
  /** Changes have waited {@link SLOW_SAVE_MS}: only then the input says so. */
  slow?: boolean;
  timer?: ReturnType<typeof setTimeout>;
}

/** Milliseconds a change waits before its input says it is being saved (spec 6.5.4). */
export const SLOW_SAVE_MS = 2000;

const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

let inputCounter = 0;

/** A choice of drop targets for the twin of a drop gesture (spec 6.4). */
export interface TargetRequest {
  action: Action;
  subject: string;
  targets: { id: string; label: string }[];
}

/** What the views of one screen share: the session, the resolver, the registry and open requests. */
export class PageContext {
  area(block: Block) {
    return this.host.area?.(this, block);
  }

  /** The label of a relation input's value the user picked or created, per input block id (spec 6.5.2). */
  relationLabels = new Map<string, string>();
  /** What the user typed, per input block id, until the form is submitted or the page closes (spec 6.5). */
  typed = new Map<string, unknown>();
  /** The state of each form, by form markup id. */
  forms = new Map<string, FormState>();
  /** The autosave state of each input block, by block id (spec 6.5.4). */
  auto = new Map<string, AutoState>();
  private ids = new Map<string, string>();
  /** The app's file transport, wrapped to refuse uploads while inspector edits are shown. */
  private guarded: { from: FileTransport; files: FileTransport } | null = null;
  targets: TargetRequest | null = null;
  /** Marks the user activated, to pick one and an action (spec 3.1). */
  markChoice: MarkItem[] | null = null;
  /** A submit action asking its `confirm` question; run sends it on yes, cancel gives it up (spec 6.1.5). */
  confirming: { action: Action; run: () => void; cancel?: () => void } | null = null;
  highlighted: string | null = null;
  /** The block of the current menu entry, marked with `aria-current` (spec 10.6). Only the menu page has one. */
  currentEntry: string | null = null;
  /** Whether the app draws a head of the menu above this page (spec 10.6). Only the menu page's context, in the app. */
  menuHead = false;
  /** Where the app draws this page as the menu page, or null for any other page. See {@link Host.menuPlacement}. */
  menuPlacement: "side" | "top" | "narrow" | null = null;
  /** What the lens offered, in its last draw, to show in place of the app's name. */
  head: MenuHead | null = null;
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
  /** How the last render drew each block and markup entry, by id, for developer tools. */
  readonly drawnAs = new DrawnMap();
  /** What the last render drew the page with: its lens, a registered layout or the list. */
  drawnWith: "lens" | "layout" | "list" | null = null;

  constructor(
    readonly key: string,
    readonly session: PageSession,
    readonly renderers: Renderers,
    private readonly host: ScreenHost,
  ) {
    // When inspector edits end, by any route, drafts typed under them go: they may fit only the edited inputs.
    let overlaid = session.overlaid;
    session.subscribe?.((s) => {
      if (overlaid && !s.overlaid) this.forgetDrafts();
      overlaid = s.overlaid;
      this.dropReadonlyDrafts();
    });
  }

  /** An autosave input that became readonly loses its draft and its problem (spec 6.5.4). */
  private dropReadonlyDrafts(): void {
    for (const [id, st] of this.auto) {
      if (!this.typed.has(id) && st.status !== "error") continue;
      const r = this.resolver;
      const form = r?.formOf(id);
      if (!r || !form || !r.formInputs(form)?.find((i) => i.block.id === id)?.props.readonly) continue;
      this.typed.delete(id);
      st.edited = false;
      st.read = undefined;
      if (st.status === "error") st.status = undefined;
      const { [id]: _drop, ...rest } = this.formState(form).errors;
      this.formState(form).errors = rest;
      this.autoDirty(form);
    }
  }

  /** Whether a change of an autosave action waits for its outcome. */
  get keeping(): boolean {
    return [...this.auto.values()].some((st) => st.pending.length > 0);
  }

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
        r = new Resolver(page, {
          catalog: this.renderers.catalog,
          caps: (n) => this.renderers.draws("action", n),
          offers: (a) => this.offersKind(a),
        });
      } catch {
        console.warn("halyard: invalid page");
      }
      this.settled.note(page);
      this.cached = { page, resolver: r };
      this.presentation.clear();
    }
    return this.cached.resolver;
  }

  /** Since when each action of a vocabulary kind is as it is (spec 6.1.4). */
  private readonly settled = new Settled();

  /** Whether the code of a's vocabulary kind has something to do for its props. One that throws has not. */
  private offersKind(a: Action): boolean {
    try {
      return this.renderers.views.action.get(a.kind)?.offers(a.props ?? {}, { href: (p) => this.href(p) }) ?? false;
    } catch (e) {
      console.warn(`halyard: action kind ${a.kind} failed: ${e instanceof Error ? e.name : typeof e}`);
      return false;
    }
  }

  /** Runs an action of a vocabulary kind: only as the user acts, and not just after it appeared or changed (spec 6.1.4). */
  private runKind(a: Action, subject: string): void {
    if (!this.resolver?.runs(a) || !this.settled.ready(a.id) || !userActs()) return;
    try {
      this.renderers.views.action.get(a.kind)?.run(a.props ?? {}, subject, a.scope.field, {
        href: (p) => this.href(p),
        notice: (text) => this.host.notice(text),
        download: (path, name) => {
          const files = this.files;
          return files ? files.download(path, name) : Promise.reject(new Error("halyard: no file transport"));
        },
      });
    } catch (e) {
      console.warn(`halyard: action kind ${a.kind} failed: ${e instanceof Error ? e.name : typeof e}`);
    }
  }

  pageActions(): Action[] {
    return (this.resolver?.pageActions() ?? []).filter((a) => !this.isAutosave(a) && !this.formActionHidden(a));
  }
  blockActions(id: string): Action[] {
    return (this.resolver?.blockActions(id) ?? []).filter((a) => !this.formActionHidden(a));
  }
  markupActions(id: string): Action[] {
    return (this.resolver?.markupActions(id) ?? []).filter((a) => !this.isAutosave(a) && !this.formActionHidden(a));
  }

  /** Whether a is the autosave action of its form, which draws no control wherever its scope places it (spec 6.5.4). */
  private isAutosave(a: Action): boolean {
    const form = actionForm(a);
    return !!form && this.resolver?.autosaveAction(form) === a;
  }
  fieldActions(id: string, field: string): Action[] {
    return this.resolver?.fieldActions(id, field) ?? [];
  }
  markActions(id: string): Action[] {
    return this.resolver?.markActions(id) ?? [];
  }

  /** The kept marks of block id with their actions, in mark order (spec 3.1). */
  marks(id: string): MarkItem[] {
    return (this.resolver?.marksOf(id) ?? []).map((mark) => ({ mark, actions: this.markActions(mark.id) }));
  }

  /** Activates drawn marks: runs the only core action of the only mark, else lets the user pick (spec 3.1). */
  openMarks(ids: readonly string[]): void {
    const items: MarkItem[] = [];
    for (const b of this.session.page?.blocks ?? []) for (const m of this.marks(b.id)) if (ids.includes(m.mark.id)) items.push(m);
    if (items.length === 0) return;
    // A mark does not say what a vocabulary kind on it does, so the user picks that from the list (spec 6.1.4).
    if (items.length === 1 && items[0]!.actions.length === 1 && !isTypeName(items[0]!.actions[0]!.kind)) {
      this.perform(items[0]!.actions[0]!, items[0]!.mark.id);
      return;
    }
    this.markChoice = items;
    this.update();
  }

  /** Sends the quote submit of block id with values; null when it has none, the user cancelled, or it failed (spec 6.4). */
  quote(id: string, values: QuoteValues): Promise<Outcome | null> {
    const a = this.blockActions(id).find(isQuote);
    return a ? this.submit(a, { subject: id, values: { ...values } }) : Promise.resolve(null);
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
    if (action.kind !== "open" || !action.to || this.resolver?.isQueryForm(action)) return null;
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
    void this.send(action, { subjects: ids });
  }

  /**
   * Submits action and resolves to its outcome, or null when the user
   * cancelled its `confirm` question or it failed. Lenses use it for
   * composers, quick add, inline edits and ticks.
   */
  submit(action: Action, perf: Performance): Promise<Outcome | null> {
    if (this.formActionHidden(action)) return Promise.resolve(null);
    if (!action.confirm) return this.send(action, perf);
    return new Promise((resolve) => {
      this.askConfirm(
        action,
        () => resolve(this.send(action, perf)),
        () => resolve(null),
      );
    });
  }

  /** Whether a submit of the action, or for the subject, waits for its outcome. */
  isRunning(actionId: string): boolean {
    return (this.running.get(actionId) ?? 0) > 0;
  }
  isBusy(subject: string): boolean {
    return (this.busy.get(subject) ?? 0) > 0;
  }

  isCurrent(): boolean {
    return this.host.isCurrent(this.key);
  }

  /** The path of the current screen, for active menu entries. */
  current(): string {
    return this.host.current();
  }

  /** How files move, or null. */
  get files(): FileTransport | null {
    const f = this.host.files;
    if (!f) return f;
    if (this.guarded?.from === f) return this.guarded.files;
    // While inspector edits are shown, nothing built from them may reach the server: an edit can make an input a file input.
    // Checked at each upload, since a control keeps the transport it was drawn with.
    const files: FileTransport = { ...f, upload: (file, signal) => (this.session.overlaid ? Promise.reject(new Error(msg("sandboxed"))) : f.upload(file, signal)) };
    this.guarded = { from: f, files };
    return files;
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

  /** Asks action's `confirm` question, if any, and runs run on yes. A question that another takes the place of is cancelled. Returns whether it asked. */
  private askConfirm(action: Action, run: () => void, cancel?: () => void): boolean {
    if (!action.confirm) return false;
    this.confirming?.cancel?.();
    this.confirming = { action, run, ...(cancel ? { cancel } : {}) };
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

  /** Runs an action: asks its confirm question, opens it, asks for its target, runs it on its form, or submits it. */
  perform(action: Action, subject?: string, opts: PerformOptions = {}): void {
    const r = this.resolver;
    if (!r) return;
    const subj = subject ?? r.page.subject ?? "";
    const target = opts.target;
    // A form action sends its form, wherever it is drawn (spec 6.5).
    if (r.isFormAction(action)) {
      this.performForm(action, actionForm(action));
      return;
    }
    if (action.kind === "open" || action.kind === "dismiss") {
      const to = action.to ? r.fill(action, subj, target ?? "") : undefined;
      if (to === null) return;
      this.go(action, to, subj, target);
      return;
    }
    if (isTypeName(action.kind)) {
      this.runKind(action, subj);
      return;
    }
    if (action.kind !== "submit") return;
    // The question comes first, before a target (spec 6.1.5).
    if (!this.confirmed && this.askConfirm(action, () => this.withConfirmed(() => this.perform(action, subject, opts)))) return;
    if (action.scope.level === "gesture" && action.scope.gesture === "drop" && !target) {
      const markup = r.page.markup ?? [];
      const targets = r.dropTargets(action.id, subj).map((id) => {
        const m = markup.find((x) => x.id === id);
        return { id, label: m?.label || msg("item") };
      });
      this.targets = { action, subject: subj, targets };
      this.update();
      return;
    }
    // A submit carries no values of its own; a server that needs some answers `needs_input` (spec 6.4, 7.2).
    // A quote takes the user's text selection in the block, if any.
    const field = opts.field ?? action.scope.field;
    const perf: Performance = {};
    const values = isQuote(action) ? (opts.values ?? quotes.take(this, subj)) : null;
    if (values) perf.values = { ...values };
    if (subj) perf.subject = subj;
    if (target) perf.target = target;
    if (field) perf.field = field;
    void this.send(action, perf);
  }

  /** The state of form id, made on first use. */
  formState(id: string): FormState {
    let st = this.forms.get(id);
    if (!st) {
      st = { errors: {} };
      this.forms.set(id, st);
    }
    return st;
  }

  /** A stable element id for the control of input block id. */
  elementId(id: string): string {
    let e = this.ids.get(id);
    if (!e) {
      e = `hy-in${++inputCounter}`;
      this.ids.set(id, e);
    }
    return e;
  }

  private readonly presentation = new Map<string, FormAdvice | null>();

  /** Effective presentation of an input. An input named in a refusal must
   * remain reachable even if the local rule disagrees with the server. */
  inputPresentation(id: string): InputPresentation | undefined {
    if (!this.renderers.presentations.size) return;
    const r = this.resolver;
    const form = r?.formOf(id);
    if (!r || !form) return;
    const state = this.advice(form)?.inputs.get(id);
    if (state === "hidden") {
      if (this.formState(form).refused?.has(id)) return;
      // Never hide a pending autosave, an unsent edit or a refused change.
      if (r.autosaveAction(form) && (this.typed.has(id) || this.auto.get(id)?.status === "error")) return;
    }
    return state;
  }

  /** The presentation advice for form, computed once per draft revision. */
  private advice(form: string): FormAdvice | null {
    const r = this.resolver;
    if (!r) return null;
    if (!this.presentation.has(form)) {
      this.presentation.set(form, present(this.renderers.presentations, r, form, this.typed, this.renderers.actionPresentations));
    }
    return this.presentation.get(form) ?? null;
  }

  /**
   * Whether a local rule hides form action a for the current draft. A hidden
   * action is not drawn, and Enter and its key do not run it. It shows again
   * while its form shows a refusal, so the user can correct and resend.
   */
  formActionHidden(a: Action): boolean {
    const form = actionForm(a);
    if (!this.renderers.actionPresentations.size || !form) return false;
    const st = this.forms.get(form);
    if (st?.refused?.size || st?.busy) return false;
    return this.advice(form)?.actions.has(a.id) ?? false;
  }

  /** Records what the user typed in input block id, and marks its form as having unsaved edits. */
  setTyped(id: string, v: unknown): void {
    this.typed.set(id, v);
    const form = this.resolver?.formOf(id);
    if (form && this.resolver?.autosaveAction(form)) {
      // The draft's tokens are those of the page it started on (spec 6.5.4).
      const st = this.autoState(id);
      if (!st.edited && !st.read) st.read = this.session.read();
      st.edited = true;
    }
    if (form) {
      const st = this.formState(form);
      if (st.errors[id]) {
        const { [id]: _drop, ...rest } = st.errors;
        st.errors = rest;
        this.update();
      }
      // Keep a field revealed by the server reachable throughout correction.
      if (this.presentation.get(form)) {
        this.presentation.delete(form);
        this.update();
      }
      this.host.dirty(this.dirtyId(form), true);
    }
  }

  /** Whether this screen offers the create entries of relation inputs (spec 6.5.2). */
  get canCreate(): boolean {
    return !!this.host.openCreate;
  }

  /** Opens path, a create entry of relation input id, as a task (spec 6.5.2). In an autosave form the draft starts now (6.5.4). */
  openCreate(id: string, path: string): void {
    const form = this.resolver?.formOf(id);
    if (form && this.resolver?.autosaveAction(form)) {
      const st = this.autoState(id);
      if (!st.edited) st.read = this.session.read();
    }
    this.host.openCreate?.(this.key, id, path);
  }

  /**
   * Sets relation input id to the item a create page made (spec 6.5.2), as
   * a pick: an autosave form keeps it. Nothing happens when the page on
   * view no longer holds the input, or it is readonly.
   */
  applyChoice(id: string, choice: Choice): void {
    const r = this.resolver;
    const form = r?.formOf(id);
    const input = form ? r!.formInputs(form)?.find((i) => i.block.id === id) : undefined;
    if (!form || !input || input.props.input !== "relation" || input.props.readonly) return;
    this.relationLabels.set(id, choice.label);
    this.setTyped(id, choice.value);
    if (r!.autosaveAction(form)) this.keep(id, null);
    this.update();
  }

  /** The key of form id in the app's set of forms with unsaved edits. */
  dirtyId(form: string): string {
    return `${this.key}\u0000${form}`;
  }

  /** The autosave state of input block id, made on first use. */
  autoState(id: string): AutoState {
    let st = this.auto.get(id);
    if (!st) {
      st = { edited: false, pending: [] };
      this.auto.set(id, st);
    }
    return st;
  }

  /** Marks autosave form id as having unsaved edits while an input has a draft that is not kept, or failed. */
  private autoDirty(form: string): void {
    // A draft may have been dropped, accepted or superseded by a frame.
    this.presentation.delete(form);
    const on = (this.resolver?.formInputs(form) ?? []).some((i) => {
      const st = this.auto.get(i.block.id);
      return this.typed.has(i.block.id) && (!st || st.edited || st.status === "error");
    });
    this.host.dirty(this.dirtyId(form), on);
  }

  /** Drops the draft of input block id in an autosave form (spec 6.5.4). Returns whether it had one. */
  dropDraft(id: string): boolean {
    const st = this.auto.get(id);
    const had = this.typed.has(id) && (st?.edited ?? true);
    if (!had) return false;
    this.typed.delete(id);
    if (st) {
      st.edited = false;
      st.read = undefined;
    }
    const form = this.resolver?.formOf(id);
    if (form) {
      const { [id]: _drop, ...rest } = this.formState(form).errors;
      this.formState(form).errors = rest;
      this.autoDirty(form);
    }
    this.update();
    return true;
  }

  /**
   * Keeps input block id of an autosave form (spec 6.5.4): sends its draft
   * as one change when it was edited since its last keep and differs from
   * its effective value. el finds controls, for hints and relation text.
   */
  keep(id: string, el?: HTMLFormElement | null): void {
    const r = this.resolver;
    const form = r?.formOf(id);
    const a = form ? r!.autosaveAction(form) : null;
    const st = this.auto.get(id);
    if (!r || !form || !a || !st?.edited || !this.typed.has(id)) return;
    st.edited = false;
    const input = r.formInputs(form)!.find((i) => i.block.id === id);
    if (!input) return;
    const fs = this.formState(form);
    const find = (x: string): Element | null => el?.querySelector(`[data-hy-input="${CSS.escape(x)}"]`) ?? null;
    const active = this.inputPresentation(id) === "required" ? { ...input, props: { ...input.props, required: true } } : input;
    const local = checkInputs([active], () => this.typed.get(id), find)[id];
    const res = local ? null : r.changeSubmit(a, form, input.props.name, this.typed.get(id), st.pending.length ? st.pending.at(-1) : undefined);
    if (!res || !res.ok) {
      if (res?.reason === "unchanged" && !st.pending.length) {
        // Back at the page's value: nothing to keep.
        this.typed.delete(id);
        st.read = undefined;
      } else if (res?.reason === "not_offered" && input.props.readonly) {
        this.typed.delete(id);
      } else if (local || res?.reason === "required") {
        fs.errors = { ...fs.errors, [id]: local ?? msg("fillThisIn") };
        st.status = "error";
      }
      this.autoDirty(form);
      this.update();
      return;
    }
    const perf: Performance = { subject: form, values: res.values };
    if (st.read) perf.read = st.read;
    const sent = this.sendChange(a, form, id, perf, this.typed.get(id));
    this.changes.add(sent);
    void sent.finally(() => this.changes.delete(sent));
  }

  private readonly changes = new Set<Promise<void>>();

  /** Wait for already submitted changes. Do not leave after a refusal or a new edit. */
  async savedChanges(): Promise<boolean> {
    await Promise.all(this.changes);
    return this.isCurrent() && !this.keeping && ![...this.auto.values()].some((state) => state.edited || state.status === "error");
  }

  /** Sends one change of an autosave action and shows what came of it at its input (spec 6.5.4). */
  private async sendChange(a: Action, form: string, id: string, perf: Performance, value: unknown): Promise<void> {
    const st = this.autoState(id);
    const fs = this.formState(form);
    st.pending.push(value);
    st.status = "saving";
    // From the oldest waiting change on, so a later one does not restart the wait.
    st.timer ??= setTimeout(() => {
      st.slow = true;
      this.update();
    }, SLOW_SAVE_MS);
    const { [id]: _drop, ...rest } = fs.errors;
    fs.errors = rest;
    this.autoDirty(form);
    this.sending++;
    this.update();
    let out: Outcome | null = null;
    let failed = "";
    try {
      out = await this.session.submit(a, perf);
    } catch (e) {
      // Dropped, timed out or unknown: never sent again without a new edit (spec 7.3, rule 5).
      failed = e instanceof DOMException && e.name === "TimeoutError" ? msg("noAnswer") : sandboxed(e) ? msg("sandboxed") : msg("notSent");
    } finally {
      this.sending--;
      const i = st.pending.findIndex((v) => same(v, value));
      if (i >= 0) st.pending.splice(i, 1);
      if (!st.pending.length) {
        if (st.timer) clearTimeout(st.timer);
        st.timer = undefined;
        st.slow = false;
        if (st.status === "saving") st.status = undefined;
      }
    }
    const current = this.host.isCurrent(this.key);
    if (out?.outcome === "stored") {
      // A stored change keeps no navigation, and does not pull the user out of the next input (spec 6.5.4).
      if (globalThis.document?.activeElement?.closest?.("[data-hy-input]")) this.session.takeFocus();
      this.host.stored?.();
      if (!st.edited && same(this.typed.get(id), value)) {
        this.typed.delete(id);
        st.read = undefined;
      }
    } else if (out) {
      const ask = needsInput(out);
      if (ask !== null && current) {
        this.host.navigate({ to: ask, intent: "task" }, this.key);
      } else {
        const problems = problemList(out.refused);
        if (!current) this.host.notice(msg("leftRefused"), problems);
        const name = this.resolver?.formInputs(form)?.find((i) => i.block.id === id)?.props.name;
        const at = (p: Problem): boolean => {
          const m = /^\/(values|fields)\/([^/]+)$/.exec(p.path ?? "");
          return !!m && m[2]!.replace(/~1/g, "/").replace(/~0/g, "~") === name;
        };
        const mine = problems.find(at) ?? problems[0];
        fs.errors = { ...fs.errors, [id]: mine ? mine.detail || mine.code : msg("notSent") };
        st.status = "error";
        if (problems.some((p) => p.code === "stale")) {
          // Someone else changed it: show their value (spec 6.5.4).
          this.typed.delete(id);
          st.edited = false;
          st.read = undefined;
          void this.session.load().catch(() => undefined);
        }
      }
    } else {
      fs.errors = { ...fs.errors, [id]: failed };
      st.status = "error";
      if (!current) this.host.notice(failed);
    }
    this.autoDirty(form);
    this.update();
  }

  /** The keys of this screen's forms with unsaved edits, for the app. */
  dirtyIds(): string[] {
    return [...this.forms.keys()].map((f) => this.dirtyId(f));
  }

  /**
   * Forgets every draft of the page: what the user typed, autosave states,
   * relation labels, and an open confirm question, drop target list or
   * mark choice, which hold values from when they opened. It runs when
   * inspector edits end, so nothing made under an edit is sent.
   */
  forgetDrafts(): void {
    const ask = this.confirming;
    this.confirming = null;
    ask?.cancel?.();
    this.targets = null;
    this.markChoice = null;
    this.clearTyped();
    for (const st of this.auto.values()) if (st.timer) clearTimeout(st.timer);
    this.auto.clear();
    this.relationLabels.clear();
    this.update();
  }

  /** Forgets what the user typed in form id, or in every form. */
  clearTyped(form?: string): void {
    this.presentation.clear();
    if (form === undefined) {
      this.typed.clear();
      for (const f of this.forms.keys()) this.host.dirty(this.dirtyId(f), false);
      this.forms.clear();
      return;
    }
    for (const i of this.resolver?.formInputs(form) ?? []) this.typed.delete(i.block.id);
    this.formState(form).errors = {};
    this.formState(form).refused?.clear();
    this.host.dirty(this.dirtyId(form), false);
  }

  /** What the user typed in the inputs of form id, by input name. */
  typedValues(form: string): Record<string, unknown> {
    const out: Record<string, unknown> = {};
    for (const i of this.resolver?.formInputs(form) ?? []) if (this.typed.has(i.block.id)) out[i.props.name] = this.typed.get(i.block.id);
    return out;
  }

  /**
   * Runs form action on form id with the form's values (spec 6.5): checks
   * them, then opens the query of a query form or sends the submit with the
   * form as subject. el is the form element, for uploads and relation
   * inputs; absent, the form's drawn element.
   */
  performForm(action: Action, form: string, el?: HTMLFormElement | null, confirmed = false, afterStore?: () => void): void {
    const r = this.resolver;
    const inputs = r?.formInputs(form);
    if (!r || !inputs || actionForm(action) !== form || !r.formActions(form).includes(action)) return;
    if (this.formActionHidden(action)) return;
    const st = this.formState(form);
    el ??= st.el?.isConnected ? st.el : null;
    if (st.busy) return;
    if (st.timer) clearTimeout(st.timer);
    st.timer = undefined;
    const find = (id: string): Element | null => el?.querySelector(`[data-hy-input="${CSS.escape(id)}"]`) ?? null;
    const values = this.typedValues(form);
    const active = inputs.flatMap((i) => {
      const state = this.inputPresentation(i.block.id);
      if (state === "hidden") {
        // Keep the draft locally. Send the original value, never a hidden
        // edit or a request to erase a stored value.
        delete values[i.props.name];
        return [];
      }
      return state === "required" ? [{ ...i, props: { ...i.props, required: true } }] : [i];
    });
    const errors = checkInputs(active, (i) => (this.typed.has(i.block.id) ? this.typed.get(i.block.id) : initialValue(i.props)), find);
    st.errors = errors;
    if (Object.keys(errors).length) {
      this.update();
      return;
    }
    if (action.kind === "open") {
      this.openQuery(action, form, values);
      return;
    }
    if (!confirmed && this.askConfirm(action, () => this.performForm(action, form, el, true, afterStore))) return;
    const res = r.formValues(form, values);
    if (!res.ok) {
      this.fail(res.reason === "required" ? msg("fillRequired") : msg("notAvailableAction"));
      return;
    }
    // The form's values come from this page: its tokens go with them (spec 7.3, rule 11).
    const read = this.session.read();
    const perf: Performance = { subject: form, values: res.values };
    if (read) perf.read = read;
    st.saving = false;
    st.action = action.id;
    setTimeout(() => {
      if (st.busy) {
        st.saving = true;
        this.update();
      }
    }, SAVING_MS);
    void this.send(action, perf, form).then((out) => {
      if (!afterStore || out?.outcome !== "stored" || !this.host.isCurrent(this.key)) return;
      const nav = outcomeNav(out);
      if (!nav.to && !nav.dismiss && !problemList(out.warnings).length) afterStore();
    });
  }

  /** Follows an action of kind `open` or `dismiss`, with its `to`, intent and until (spec 6.1, 10.1). */
  private go(action: Action, to: string | undefined, subject: string, target: string | undefined, intent = action.intent, query = false): void {
    const dismiss = action.kind === "dismiss";
    const until = dismiss && action.until ? this.resolver?.fillUntil(action, subject, target ?? "") : undefined;
    if (until === null) return;
    if (!dismiss && action.region && to && this.host.openRegion?.(action, to, this.key, query ? null : subject)) return;
    if (!dismiss && !action.region && to && this.host.inPlace?.(to)) return;
    const n: Nav = {};
    if (to) n.to = to;
    if (intent) n.intent = intent;
    if (dismiss) n.dismiss = true;
    if (until) n.until = until;
    this.host.navigate(n, this.key);
  }

  /** Takes over what the user typed on the screen this one replaced, so typing goes on in the same elements (spec 6.5.1). */
  adoptTyped(from: PageContext): void {
    // Values typed under inspector edits may fit only the edited inputs.
    if (from.session.overlaid) return;
    this.presentation.clear();
    this.typed = from.typed;
    this.forms = from.forms;
    this.ids = from.ids;
  }

  /** Opens the path of query form action on form with the user's values (spec 6.5.1). */
  openQuery(action: Action, form: string, values: Record<string, unknown>): void {
    const r = this.resolver;
    if (!r) return;
    const q = r.query(action, values);
    // A query form on its own page replaces the screen in place (spec 6.5.1).
    if (q.ok) this.go(action, q.path, form, undefined, queryIntent(action, this.session.page?.path ?? "", q.path), true);
    else this.fail(q.reason === "required" ? msg("fillRequired") : q.reason === "too_long" ? msg("tooLong") : msg("notAvailableAction"));
  }

  /**
   * Submits action and follows the outcome's navigation (spec 7.3, 10.1).
   * With form, the id of the form whose values it sends: a refusal that names
   * its inputs (`/values/<name>`) shows next to them, and the values stay; a
   * stored outcome clears what the user typed in it. A refusal that asks for
   * input opens its page as a task (spec 7.2).
   */
  async send(action: Action, perf: Performance, form?: string): Promise<Outcome | null> {
    const st = form !== undefined ? this.formState(form) : undefined;
    if (st) {
      st.busy = true;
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
      // Blocks that left the page before the submit are not sent (spec 6.8).
      const ids = new Set(this.session.page?.blocks.map((b) => b.id) ?? []);
      perf = { ...perf, subjects: perf.subjects.filter((id) => ids.has(id)) };
      if (perf.subjects!.length === 0) {
        this.sending--;
        bump(this.running, action.id, -1);
        bump(this.busy, subject, -1);
        this.fail(msg("chosenGone"));
        return null;
      }
    }
    let out: Outcome;
    try {
      const stack = this.host.stackFor(this.key);
      out = await this.session.submit(action, stack.length ? { ...perf, stack } : perf);
    } catch (e) {
      const timeout = e instanceof DOMException && e.name === "TimeoutError";
      this.fail(timeout ? msg("noAnswer") : sandboxed(e) ? msg("sandboxed") : msg("notSent"));
      return null;
    } finally {
      this.sending--;
      bump(this.running, action.id, -1);
      bump(this.busy, subject, -1);
      if (st) st.busy = st.saving = false;
      this.update();
    }
    const current = this.host.isCurrent(this.key);
    // A closed screen's session no longer keeps the outcome's problems, so read them from the outcome.
    const refused = problemList(out.refused);
    const warnings = problemList(out.warnings);
    if (out.outcome !== "stored") {
      const ask = needsInput(out);
      if (ask !== null && current) {
        // The server asks for more: its page opens as a task; the refusal is no error (spec 7.2).
        this.host.navigate({ to: ask, intent: "task" }, this.key);
        return out;
      }
      if (form !== undefined && current) this.keepForm(form, refused);
      if (!current) this.host.notice(msg("leftRefused"), refused);
      return out;
    }
    if (form !== undefined) this.clearTyped(form);
    this.host.stored?.();
    // A stored bulk action unchooses each sent block without a warning (spec 6.8).
    if (perf.subjects?.length && this.chosen.length) {
      const done = new Set(perf.subjects.filter((id) => !warnings.some((w) => w.subject === id)));
      this.chosen = this.chosen.filter((id) => !done.has(id));
      this.update();
    }
    if (!current && warnings.length) this.host.notice(msg("leftWarnings"), warnings);
    const n = outcomeNav(out);
    if (!n.to && n.dismiss !== true) return out;
    // A late outcome does not move a user who has moved on.
    if (!current) return out;
    this.session.takeFocus();
    const leaves = n.dismiss === true || (n.intent === "replace" && !!n.to);
    const choice = out.choice && typeof out.choice.value === "string" && out.choice.value !== "" ? out.choice : undefined;
    this.host.navigate(n, this.key, leaves ? warnings : undefined, choice);
    return out;
  }

  /** Shows problems next to the inputs of form they name (spec 8). */
  private keepForm(form: string, problems: Problem[]): void {
    const inputs = this.resolver?.formInputs(form) ?? [];
    const errors: Record<string, string> = {};
    for (const p of problems) {
      const m = /^\/values\/([^/]+)$/.exec(p.path ?? "");
      const name = m ? m[1]!.replace(/~1/g, "/").replace(/~0/g, "~") : null;
      const i = inputs.find((x) => x.props.name === name);
      if (i) errors[i.block.id] = p.detail || p.code;
    }
    this.formState(form).errors = errors;
    this.formState(form).refused = new Set(Object.keys(errors));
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

/** Whether e is a submit the session refused because inspector edits are shown. */
function sandboxed(e: unknown): boolean {
  return e instanceof SubmitDropped && e.reason === "sandboxed";
}
