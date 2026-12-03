import { applyFrame, optimisticMove, optimisticSet, RELOAD } from "./frame.js";
import { Resolver } from "./resolver.js";
import type { Action, Frame, Outcome, Page, Problem, Submit } from "./types.js";

/** What {@link PageSession} needs from a client. */
export interface SessionClient {
  page(path: string, signal?: AbortSignal): Promise<Page>;
  submit(s: Submit, signal?: AbortSignal): Promise<Outcome>;
  stream?(path: string, position: string, onFrame: (f: Frame) => void | Promise<void>, signal?: AbortSignal): Promise<void>;
}

/** Where an action is performed and with which form values. */
export interface Performance {
  subject?: string;
  target?: string;
  field?: string;
  values?: Record<string, unknown>;
}

type Optimism = (p: Page) => Page;

/**
 * Holds one page, keeps it fresh from frames and submits actions with
 * optimistic changes and rollback (spec 7.3). Framework-agnostic: subscribe
 * to be told when `page`, `problems` or `warnings` change.
 */
export class PageSession {
  /** The page as the server last confirmed it. */
  base: Page | null = null;
  /** Problems of the last refused submit. */
  problems: Problem[] = [];
  /** Warnings of the last stored submit. */
  warnings: Problem[] = [];
  private optimism: Optimism | null = null;
  private readonly listeners = new Set<(s: PageSession) => void>();

  constructor(
    private readonly client: SessionClient,
    readonly path: string,
  ) {}

  /** The page to show: the confirmed page with any pending optimistic change. */
  page: Page | null = null;

  /** Calls fn after every change; returns an unsubscribe function. */
  subscribe(fn: (s: PageSession) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private changed(): void {
    this.page = this.base;
    if (this.base && this.optimism) {
      try {
        this.page = this.optimism(this.base);
      } catch {
        this.page = this.base;
      }
    }
    for (const fn of this.listeners) fn(this);
  }

  /** Fetches the page and replaces the confirmed page. */
  async load(signal?: AbortSignal): Promise<Page> {
    const p = await this.client.page(this.path, signal);
    this.base = p;
    this.changed();
    return p;
  }

  /** Applies a frame to the confirmed page; a reload frame or an unappliable patch refetches. */
  async apply(frame: Frame): Promise<void> {
    const next = this.base ? applyFrame(this.base, frame) : RELOAD;
    if (next === RELOAD) {
      await this.load();
      return;
    }
    this.base = next;
    this.changed();
  }

  /** Loads the page if needed, then applies stream frames until the stream ends or signal aborts. */
  async watch(signal?: AbortSignal): Promise<void> {
    if (!this.client.stream) throw new Error("halyard session: client cannot stream");
    const p = this.base ?? (await this.load(signal));
    await this.client.stream(this.path, p.position, (f) => this.apply(f), signal);
  }

  /** Submits action, showing its optimistic change until the outcome arrives (spec 7.3). */
  async submit(action: Action, perf: Performance = {}): Promise<Outcome> {
    const page = this.base;
    if (!page) throw new Error("halyard session: no page loaded");
    if (!action.submit) throw new Error(`halyard session: action ${action.id} is not a submit`);
    const s: Submit = { path: page.path, position: page.position, action: action.id };
    if (perf.subject) s.subject = perf.subject;
    if (perf.target) s.target = perf.target;
    if (perf.field) s.field = perf.field;
    if (perf.values) s.values = perf.values;
    if (perf.subject && action.touches?.length) {
      const pre = new Resolver(page).preconditions(action, perf.subject);
      if (Object.keys(pre).length) s.preconditions = pre;
    }
    const optimism = optimismFor(action, perf);
    this.optimism = optimism;
    this.problems = [];
    this.changed();
    let out: Outcome;
    try {
      out = await this.client.submit(s);
    } catch (e) {
      this.settle(optimism);
      this.changed();
      throw e;
    }
    this.settle(optimism);
    if (out.outcome === "stored") {
      this.warnings = out.warnings ?? [];
      await this.apply(out.frame ?? { position: page.position, reload: true });
      return out;
    }
    this.problems = out.refused ?? [];
    this.warnings = [];
    if (out.frame) await this.apply(out.frame);
    else this.changed();
    return out;
  }

  private settle(optimism: Optimism | null): void {
    if (this.optimism === optimism) this.optimism = null;
  }
}

function optimismFor(action: Action, perf: Performance): Optimism | null {
  const { subject, target, field } = perf;
  const value = perf.values?.["value"];
  if (action.optimistic === "move" && subject && target) return (p) => optimisticMove(p, subject, target);
  if (action.optimistic === "set" && subject && field && typeof value === "string") {
    return (p) => optimisticSet(p, subject, field, value);
  }
  return null;
}
