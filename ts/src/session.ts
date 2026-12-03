import { ProblemError } from "./client.js";
import { streamStatus } from "./sse.js";
import { applyFrame, display, GONE, RELOAD, type OptimisticKinds } from "./frame.js";
import type { PropTypes } from "./manifest.js";
import { Resolver } from "./resolver.js";
import type { Action, Frame, Outcome, Page, Problem, Submit } from "./types.js";

/** What {@link PageSession} needs from a client. {@link HalyardClient} fits. */
export interface SessionClient {
  page(path: string, signal?: AbortSignal): Promise<Page>;
  submit(s: Submit, signal?: AbortSignal): Promise<Outcome>;
  stream?(
    path: string,
    position: string,
    onFrame: (f: Frame) => void | Promise<void>,
    signal?: AbortSignal,
    onOpen?: () => void,
  ): Promise<"static" | void>;
}

/** Where an action is performed and with which form values. */
export interface Performance {
  subject?: string;
  target?: string;
  field?: string;
  values?: Record<string, unknown>;
}

/** Options for {@link PageSession}. */
export interface SessionOptions {
  /** Optimistic kinds of the page's vocabularies, beyond `move` and `set`. */
  kinds?: OptimisticKinds;
  /** The prop types of the block types the client knows, for `set`. Default: the baseline only. `Catalog.propTypes` fits. */
  types?: PropTypes;
  /** Milliseconds to wait before reconnect attempt n (from 0). Default: 500 ms doubling up to 30 s. */
  backoff?: (attempt: number) => number;
}

/** State of the stream in {@link PageSession.watch}. */
export type StreamState = "idle" | "connecting" | "live" | "reconnecting";

const defaultBackoff = (n: number): number => Math.min(30_000, 500 * 2 ** n);

/**
 * Holds one page and keeps it fresh (spec 7.3). It keeps the confirmed page
 * and the submits that have no outcome yet; `page` is the confirmed page
 * with their optimistic changes applied in order. `watch` follows the
 * stream and reconnects with backoff until the page is `gone` or the
 * server says it has no live updates.
 * Framework-agnostic: subscribe to be told about every change.
 */
export class PageSession {
  /** The page as the server last confirmed it. */
  confirmed: Page | null = null;
  /** The page to show: {@link PageSession.confirmed} with the pending changes. */
  page: Page | null = null;
  /** Problems of the last refused submit. */
  problems: Problem[] = [];
  /** Warnings of the last stored submit. */
  warnings: Problem[] = [];
  /** Set when the page is no longer available (spec 9); the session then neither streams nor submits. */
  gone: Problem | null = null;
  /** The id the last outcome asked to select, while it is on the page. See {@link PageSession.takeFocus}. */
  focus: string | null = null;
  /** State of the stream. */
  stream: StreamState = "idle";
  /** The last stream or reload error, cleared when the stream opens. */
  streamError: unknown = null;
  private readonly sent: Submit[] = [];
  private readonly listeners = new Set<(s: PageSession) => void>();
  private readonly kinds: OptimisticKinds;
  private readonly types: PropTypes | undefined;
  private readonly backoff: (attempt: number) => number;
  private queue: Promise<void> = Promise.resolve();
  private watching: AbortController | null = null;

  constructor(
    private readonly client: SessionClient,
    readonly path: string,
    opts: SessionOptions = {},
  ) {
    this.kinds = opts.kinds ?? {};
    this.types = opts.types;
    this.backoff = opts.backoff ?? defaultBackoff;
  }

  /** The submits sent without an outcome yet, in the order sent. */
  get pending(): readonly Submit[] {
    return [...this.sent];
  }

  /** Calls fn after every change; returns an unsubscribe function. */
  subscribe(fn: (s: PageSession) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** Returns {@link PageSession.focus} and clears it, so a UI selects each focus once. */
  takeFocus(): string | null {
    const f = this.focus;
    this.focus = null;
    return f;
  }

  private changed(): void {
    this.page = this.confirmed && display(this.confirmed, this.sent, { kinds: this.kinds, types: this.types });
    for (const fn of this.listeners) fn(this);
  }

  /** Fetches the page and replaces the confirmed page. */
  async load(signal?: AbortSignal): Promise<Page> {
    const p = await this.client.page(this.path, signal);
    this.confirmed = p;
    this.changed();
    return p;
  }

  /**
   * Applies a frame to the confirmed page. A reload frame or a patch the page
   * cannot take fetches the page again; a gone frame sets `gone`. Frames
   * apply one at a time, in the order given.
   */
  apply(frame: Frame): Promise<void> {
    const run = this.queue.then(() => this.applyNow(frame));
    this.queue = run.catch(() => {});
    return run;
  }

  private async applyNow(frame: Frame): Promise<void> {
    if (this.gone) return;
    const next = this.confirmed ? applyFrame(this.confirmed, frame) : RELOAD;
    if (next === GONE) {
      this.setGone(frame.gone ?? { code: "not_found" });
      return;
    }
    if (next === RELOAD) {
      await this.load();
      return;
    }
    this.confirmed = next;
    this.changed();
  }

  private setGone(p: Problem): void {
    this.gone = p;
    this.focus = null;
    this.watching?.abort();
    this.stream = "idle";
    this.changed();
  }

  private setStream(s: StreamState): void {
    if (this.stream === s) return;
    this.stream = s;
    this.changed();
  }

  /**
   * Loads the page if needed and applies stream frames until signal aborts,
   * {@link PageSession.close} is called or the page is gone. When the stream
   * ends or fails it reconnects from the confirmed position after a backoff.
   * A 403, 404 or 410 answer counts as gone. A 204 answer, which the
   * client reports as `"static"`, ends the watch without a reconnect and
   * keeps the page as fetched. Starting a second watch stops the first.
   */
  async watch(signal?: AbortSignal): Promise<void> {
    if (!this.client.stream) throw new Error("halyard session: client cannot stream");
    this.watching?.abort();
    const ctl = new AbortController();
    this.watching = ctl;
    const sig = signal ? AbortSignal.any([signal, ctl.signal]) : ctl.signal;
    let attempt = 0;
    const opened = (): void => {
      attempt = 0;
      this.streamError = null;
      this.setStream("live");
    };
    this.setStream("connecting");
    try {
      while (!sig.aborted && !this.gone) {
        try {
          const p = this.confirmed ?? (await this.load(sig));
          const end = await this.client.stream(this.path, p.position, (f) => (opened(), this.apply(f)), sig, opened);
          if (end === "static") {
            this.streamError = null;
            break;
          }
        } catch (e) {
          if (sig.aborted) break;
          if (e instanceof ProblemError && streamStatus(e.status) === "gone") {
            this.setGone(e.problem);
            break;
          }
          this.streamError = e;
        }
        if (sig.aborted || this.gone) break;
        this.setStream("reconnecting");
        await sleep(this.backoff(attempt++), sig);
      }
    } finally {
      if (this.watching === ctl) {
        this.watching = null;
        this.setStream("idle");
      }
    }
  }

  /** Stops {@link PageSession.watch}. */
  close(): void {
    this.watching?.abort();
  }

  /**
   * Submits action and shows its optimistic change while it is pending
   * (spec 7.3). Several submits may be pending at once. When the outcome
   * arrives its change is dropped and its frame applies to the confirmed
   * page; a stored outcome without a frame fetches the page. Then `focus`
   * is set when the outcome names an id on the page. A failed request
   * drops the change and rethrows.
   */
  async submit(action: Action, perf: Performance = {}): Promise<Outcome> {
    if (this.gone) throw new Error("halyard session: page is gone");
    const page = this.confirmed;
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
    this.sent.push(s);
    this.problems = [];
    this.focus = null;
    this.changed();
    let out: Outcome;
    try {
      out = await this.client.submit(s);
    } catch (e) {
      this.settle(s);
      this.changed();
      throw e;
    }
    this.settle(s);
    let frame = out.frame;
    if (out.outcome === "stored") {
      this.warnings = out.warnings ?? [];
      frame ??= { position: page.position, reload: true };
    } else {
      this.problems = out.refused ?? [];
      this.warnings = [];
    }
    if (frame) await this.apply(frame);
    else this.changed();
    if (out.focus && !this.gone && this.onPage(out.focus)) {
      this.focus = out.focus;
      this.changed();
    }
    return out;
  }

  private settle(s: Submit): void {
    const i = this.sent.indexOf(s);
    if (i >= 0) this.sent.splice(i, 1);
  }

  private onPage(id: string): boolean {
    const p = this.page;
    return !!p && (p.blocks.some((b) => b.id === id) || (p.markup ?? []).some((m) => m.id === id));
  }
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) return resolve();
    const done = (): void => {
      clearTimeout(t);
      signal.removeEventListener("abort", done);
      resolve();
    };
    const t = setTimeout(done, ms);
    signal.addEventListener("abort", done, { once: true });
  });
}
