import { ProblemError } from "./client.js";
import { streamStatus } from "./sse.js";
import { applyFrame, display, GONE, RELOAD, type OptimisticKinds } from "./frame.js";
import type { PropTypes } from "./manifest.js";
import { QueuedSubmit, SubmitDropped, type SessionClient, type SubmitQueue, type SubmitResult } from "./queue.js";
import { Resolver } from "./resolver.js";
import type { Action, Frame, Outcome, Page, Problem, Screen, Submit } from "./types.js";
import { needsInput, stackToSend } from "./nav.js";
import { noticeOf } from "./notice.js";

export type { SessionClient } from "./queue.js";

/** Where an action is performed and with which form values. */
export interface Performance {
  subject?: string;
  target?: string;
  field?: string;
  values?: Record<string, unknown>;
  /** The client's stack of screens, oldest first, ending with this page (spec 10.1). The newest 32 are sent. Leave it out on a region page (spec 10.2.5). */
  stack?: readonly Screen[];
  /** The block ids of a bulk action, instead of `subject` (spec 6.8). `target` is kept for a bulk drop. Each subject's preconditions are sent in `subjectPreconditions`. */
  subjects?: readonly string[];
  /** The page the user's inputs came from, from {@link PageSession.read} when a form opened. Preconditions come from it, so a stream frame that arrives while the form is open does not lend its tokens to the form's old values (spec 7.3, rule 11). Default: the confirmed page at submit. */
  read?: ReadPoint;
}

/** A confirmed page and its read point, taken by {@link PageSession.read}. */
export interface ReadPoint {
  readonly page: Page;
  readonly seq: number;
}

/** Options for {@link PageSession}. */
export interface SessionOptions {
  /** Optimistic kinds of the page's vocabularies, beyond `move` and `set`. */
  kinds?: OptimisticKinds;
  /** The prop types of the block types the client knows, for `set`. Default: the baseline only. `Catalog.propTypes` fits. */
  types?: PropTypes;
  /** Milliseconds to wait before reconnect attempt n (from 0). Default: 500 ms doubling up to 30 s with up to 20% downward jitter. */
  backoff?: (attempt: number) => number;
  /**
   * Called with the cleaned notice of a stored outcome (spec 7.3 rule 19),
   * once its frame is applied or its page fetched and after `focus` is set.
   * A UI announces it to assistive technology, for example in a polite live
   * region. Submits of a closed page are not announced here; whoever reports
   * them uses {@link noticeOf}.
   */
  onNotice?: (notice: string) => void;
}

/** State of the stream in {@link PageSession.watch}. */
export type StreamState = "idle" | "connecting" | "live" | "reconnecting";

const defaultBackoff = (n: number): number => Math.min(30_000, 500 * 2 ** n) * (1 - Math.random() * 0.2);

/** A step's follow-up: a fetch it requested, awaited outside the serial order. */
type Step = { wait: Promise<void> } | null;

/** The most stream frames a session holds (see {@link PageSession.hold}); past it the page is fetched again on release. */
export const MAX_HELD_FRAMES = 256;

/**
 * Holds one page and keeps it fresh (spec 7.3). It keeps the confirmed page
 * and the submits that are not confirmed yet; `page` is the confirmed page
 * with their optimistic changes applied in the order made. Submits go
 * through the client's {@link SubmitQueue}, in order. `watch` follows the
 * stream and reconnects with backoff until the page is `gone` or the
 * server says it has no live updates. Frames and fetches run one at a
 * time, in the order they arrive.
 * Framework-agnostic: subscribe to be told about every change.
 */
export class PageSession {
  private events: string[] | undefined;

  /** Start recording up to 100 session events. Disabling clears the history. */
  recordHistory(enabled: boolean): void {
    if (enabled) this.events ??= [];
    else this.events = undefined;
  }

  get history(): readonly string[] | undefined {
    return this.events?.slice();
  }

  private record(event: string): void {
    if (!this.events) return;
    if (this.events.length === 100) this.events.shift();
    this.events.push(event);
  }

  /** The page as the server last confirmed it. */
  confirmed: Page | null = null;
  /** The page to show: {@link PageSession.confirmed} with the pending changes. */
  page: Page | null = null;
  private basePage: Page | null = null;
  /** Stream frames held while {@link PageSession.hold} is on, in arrival order; null when not holding. */
  private heldFrames: Frame[] | null = null;
  /** More frames arrived while holding than {@link MAX_HELD_FRAMES}: the page is fetched again on release. */
  private heldOver = false;
  /** Counts pages installed from a fetch or an outcome; a release replays held frames only when none came in since they were held. */
  private installs = 0;
  private installsAtHold = 0;
  private overlay: ((base: Page) => Page) | null = null;
  /** Set when the page is no longer available (spec 9); the session then neither streams nor submits. */
  gone: Problem | null = null;
  /** The id the last outcome asked to select, while it is on the page. See {@link PageSession.takeFocus}. */
  focus: string | null = null;
  /** State of the stream. */
  stream: StreamState = "idle";
  /** Set when the last watch ended because the stream answered 204: no stream shows changes to the page. */
  isStatic = false;
  /** The last stream or fetch error, cleared when the stream opens. */
  streamError: unknown = null;
  /**
   * The stream failed with an error and has not opened since. A normal end
   * that reconnects, a static page and a gone page leave it false.
   */
  connectionLost = false;
  /** Cuts short the backoff wait of the current watch; see {@link PageSession.retry}. */
  private waking: AbortController | null = null;
  private entries: QueuedSubmit[] = [];
  private readonly problemsBy = new Map<string, Problem[]>();
  private readonly warningsBy = new Map<string, Problem[]>();
  private readonly listeners = new Set<(s: PageSession) => void>();
  private readonly client: SessionClient;
  private readonly kinds: OptimisticKinds;
  private readonly types: PropTypes | undefined;
  private readonly backoff: (attempt: number) => number;
  private chain: Promise<unknown> = Promise.resolve();
  private fetchWaiting: { settle: QueuedSubmit[]; forPage: boolean; promise: Promise<void> } | null = null;
  /** A {@link SubmitQueue.tick} no later than the data of the confirmed page: see {@link PageSession.install}. */
  private readSeq = 0;
  /** The latest {@link SubmitQueue.tick} of what the confirmed page holds: a stream frame or fetch when installed, an outcome when answered. */
  private newestSeq = 0;
  private made = 0;
  private readonly madeOf = new WeakMap<QueuedSubmit, number>();
  private watching: AbortController | null = null;
  private readonly onNotice?: (notice: string) => void;

  constructor(
    private readonly queue: SubmitQueue,
    readonly path: string,
    opts: SessionOptions = {},
  ) {
    this.client = queue.client;
    this.kinds = opts.kinds ?? {};
    this.types = opts.types;
    this.backoff = opts.backoff ?? defaultBackoff;
    this.onNotice = opts.onNotice;
  }

  /** The submits of this page that are not confirmed yet, in the order made. */
  get pending(): readonly Submit[] {
    return this.entries.map((e) => e.submit);
  }

  /** Problems of refused submits, per subject, until a new submit on that subject (spec 7.3). */
  get problems(): Problem[] {
    return [...this.problemsBy.values()].flat();
  }

  /** Warnings of stored submits, per subject, until a new submit on that subject. */
  get warnings(): Problem[] {
    return [...this.warningsBy.values()].flat();
  }

  /** Calls fn after every change; returns an unsubscribe function. */
  subscribe(fn: (s: PageSession) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /** The confirmed page and its read point, for {@link Performance.read}, or null when no page is loaded. */
  read(): ReadPoint | null {
    return this.confirmed ? { page: this.confirmed, seq: this.readSeq } : null;
  }

  /** Returns {@link PageSession.focus} and clears it, so a UI selects each focus once. */
  takeFocus(): string | null {
    const f = this.focus;
    this.focus = null;
    return f;
  }

  private changed(): void {
    this.basePage = this.confirmed && display(this.confirmed, this.pending, { kinds: this.kinds, types: this.types });
    this.page = this.basePage && this.overlay ? this.overlay(this.basePage) : this.basePage;
    this.notify();
  }

  /** Tells the listeners about a change that leaves the page as it is, such as a held frame. */
  private notify(): void {
    for (const fn of this.listeners) this.observe(() => fn(this));
  }

  // As in SubmitQueue, report observer failures outside the protocol operation.
  private observe(fn: () => void): void {
    try {
      fn();
    } catch (err) {
      queueMicrotask(() => { throw err; });
    }
  }

  /**
   * Sets a function that turns the base page into the page to show, or
   * null to show the base page. Development tools use it to show local
   * edits. While one is set the session sends no submit: {@link
   * PageSession.submit} throws {@link SubmitDropped} with reason
   * `sandboxed`. Preconditions and {@link PageSession.read} never see it.
   */
  setOverlay(fn: ((base: Page) => Page) | null): void {
    this.overlay = fn;
    this.changed();
  }

  /**
   * Holds stream frames instead of applying them, or applies the held
   * frames in order and stops holding. Development tools hold frames while
   * the user edits the page locally, so the page does not change under the
   * edit. A `gone` frame is never held. Past {@link MAX_HELD_FRAMES} held
   * frames, the page is fetched again on release instead.
   */
  async hold(on: boolean): Promise<void> {
    if (on) {
      if (!this.heldFrames) {
        this.heldFrames = [];
        this.installsAtHold = this.installs;
        this.notify();
      }
      return;
    }
    await this.release(false);
  }

  /** Applies the held frames in order and keeps holding. */
  async flush(): Promise<void> {
    await this.release(true);
  }

  /** Applies the held frames, then holds again when keep is set. */
  private async release(keep: boolean): Promise<void> {
    const frames = this.heldFrames;
    if (!frames) return;
    // A fetch or an outcome installed a newer page while frames were held: replaying older frames on it could roll it back.
    const any = this.heldOver || frames.length > 0;
    const over = this.heldOver || this.installs !== this.installsAtHold;
    this.heldFrames = null;
    this.heldOver = false;
    // apply enters its serial queue at once, so the held frames keep their order ahead of new ones.
    const run = over ? (this.confirmed && any ? [this.apply({ position: this.confirmed.position, reload: true })] : []) : frames.map((f) => this.apply(f));
    if (keep) {
      this.heldFrames = [];
      this.installsAtHold = this.installs;
    }
    this.notify();
    try {
      await Promise.all(run);
    } catch (e) {
      // As the stream loop does with a frame it could not apply.
      this.streamError = e;
      this.notify();
    }
  }

  /** How many stream frames wait while held, or null when the session does not hold frames. More than {@link MAX_HELD_FRAMES} counts as that number plus one. */
  get held(): number | null {
    if (!this.heldFrames) return null;
    return this.heldOver ? MAX_HELD_FRAMES + 1 : this.heldFrames.length;
  }

  /** Whether an overlay is set: see {@link PageSession.setOverlay}. */
  get overlaid(): boolean {
    return this.overlay !== null;
  }

  /** The page before the overlay: the confirmed page with the pending changes. Equal to `page` when no overlay is set. */
  get base(): Page | null {
    return this.basePage;
  }

  /** Runs fn after every earlier frame, fetch and outcome of this page. */
  private serial<T>(fn: () => T | Promise<T>): Promise<T> {
    const run = this.chain.then(fn);
    this.chain = run.catch(() => {});
    return run;
  }

  /**
   * Installs a new confirmed page and drops the changes it confirms, in one
   * step. src says where the page came from: a fetch requested at a tick,
   * the outcome frame of a submit, or the stream. The read point moves only
   * to a tick no later than the page's data (spec 7.3, rule 10): a fetch's
   * request, a submit's sending. A stream frame may show the page from
   * before an answer that arrived first, so it does not move it.
   */
  private install(p: Page, settle: readonly QueuedSubmit[], src: { fetched: number } | { from: QueuedSubmit } | "stream"): void {
    this.confirmed = p;
    if (src !== "stream") this.installs++;
    const now = this.queue.tick();
    if (src === "stream") this.newestSeq = Math.max(this.newestSeq, now);
    else if ("fetched" in src) {
      this.readSeq = Math.max(this.readSeq, src.fetched);
      this.newestSeq = Math.max(this.newestSeq, now);
    } else {
      this.readSeq = Math.max(this.readSeq, src.from.sentSeq);
      this.newestSeq = Math.max(this.newestSeq, src.from.answerSeq);
    }
    this.remove(settle);
    const ids = new Set([...p.blocks.map((b) => b.id), ...(p.markup ?? []).map((m) => m.id), p.subject ?? ""]);
    for (const m of [this.problemsBy, this.warningsBy]) for (const k of m.keys()) if (!ids.has(k)) m.delete(k);
    this.changed();
  }

  private remove(settle: readonly QueuedSubmit[]): void {
    if (settle.length) this.entries = this.entries.filter((e) => !settle.includes(e));
  }

  /** Fetches the page and replaces the confirmed page. */
  load(signal?: AbortSignal): Promise<Page> {
    return this.serial(async () => {
      const fetched = this.queue.tick();
      const p = await this.client.page(this.path, signal);
      this.install(p, [], { fetched });
      return p;
    });
  }

  /**
   * Fetches the page after the steps already in order (spec 7.3). At most
   * one fetch waits: a request while one waits joins it. A fetch that
   * already runs is never joined, because it may miss a write. settle are
   * submits whose changes the fetched page confirms; a failed fetch drops
   * them too.
   */
  private requestFetch(reason: string, settle: readonly QueuedSubmit[] = []): Promise<void> {
    this.record("reload: " + reason);
    const w = this.fetchWaiting;
    if (w) {
      if (!settle.length) w.forPage = true;
      w.settle.push(...settle);
      return w.promise;
    }
    const nw = { settle: [...settle], forPage: settle.length === 0, promise: Promise.resolve() };
    this.fetchWaiting = nw;
    nw.promise = this.serial(async () => {
      if (this.fetchWaiting === nw) this.fetchWaiting = null;
      // A fetch only for the outcomes of a closed page is not made (spec 7.3).
      const onlyDetached = !nw.forPage && nw.settle.every((e) => e.detached);
      if (this.gone || onlyDetached) {
        this.remove(nw.settle);
        this.changed();
        return;
      }
      const fetched = this.queue.tick();
      let p: Page;
      try {
        p = await this.client.page(this.path);
      } catch (err) {
        this.remove(nw.settle);
        // A page that is no longer there is gone, as on a stream (spec 9, 11).
        // A submit that deletes its own page then still returns its outcome.
        if (err instanceof ProblemError && streamStatus(err.status) === "gone") {
          this.setGone(err.problem ?? { code: "not_found" });
          return;
        }
        this.changed();
        throw err;
      }
      this.install(p, nw.settle, { fetched });
    });
    return nw.promise;
  }

  /**
   * Applies a stream frame to the confirmed page (spec 9). A frame at the
   * confirmed position changes nothing. A reload frame or a frame the page
   * cannot take fetches the page again; a gone frame sets `gone`. A frame
   * that arrives while a fetch waits is covered by that fetch.
   */
  async apply(frame: Frame): Promise<void> {
    // A gone frame is never held: the page is no longer the user's to see.
    if (this.heldFrames && !frame.gone) {
      if (this.heldFrames.length < MAX_HELD_FRAMES && !this.heldOver) this.heldFrames.push(frame);
      else {
        this.heldOver = true;
        this.heldFrames = [];
      }
      this.notify();
      return;
    }
    const step = await this.serial((): Step => {
      if (this.gone) return null;
      this.record(frame.gone ? "stream: gone" : frame.reload ? "stream: reload" : frame.page ? "stream: page" : frame.edit ? "stream: edit" : "stream: patch");
      const conf = this.confirmed;
      if (!conf || frame.reload) return { wait: this.requestFetch(conf ? "stream requested" : "missing page") };
      if (frame.gone) {
        this.setGone(frame.gone);
        return null;
      }
      if (this.fetchWaiting || frame.position === conf.position) return null;
      return this.take(conf, frame, []);
    });
    if (step) await step.wait;
  }

  /** Applies frame to conf, or fetches when it does not apply. */
  private take(conf: Page, frame: Frame, settle: readonly QueuedSubmit[], from?: QueuedSubmit): Step {
    const next = applyFrame(conf, frame);
    if (next === GONE) {
      this.remove(settle);
      this.setGone(frame.gone ?? { code: "not_found" });
      return null;
    }
    if (next === RELOAD) return { wait: this.requestFetch("frame mismatch", settle) };
    this.install(next, settle, from ? { from } : "stream");
    return null;
  }

  private setGone(p: Problem): void {
    this.gone = p;
    this.focus = null;
    this.connectionLost = false;
    this.watching?.abort();
    this.stream = "idle";
    this.queue.dropPath(this.path, "gone");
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
    this.waking = null;
    const ctl = new AbortController();
    this.watching = ctl;
    const sig = signal ? AbortSignal.any([signal, ctl.signal]) : ctl.signal;
    let attempt = 0;
    let openedAt: number | undefined;
    const opened = (): void => {
      openedAt ??= performance.now();
      this.streamError = null;
      this.connectionLost = false;
      this.setStream("live");
    };
    this.isStatic = false;
    this.setStream("connecting");
    try {
      while (!sig.aborted && !this.gone) {
        openedAt = undefined;
        try {
          const p = this.confirmed ?? (await this.load(sig));
          const end = await this.client.stream(this.path, p.position, (f) => (opened(), this.apply(f)), sig, opened);
          if (end === "static") {
            this.streamError = null;
            this.connectionLost = false;
            this.isStatic = true;
            break;
          }
          this.connectionLost = false;
        } catch (e) {
          if (sig.aborted) break;
          if (e instanceof ProblemError && streamStatus(e.status) === "gone") {
            this.setGone(e.problem ?? { code: "not_found" });
            break;
          }
          this.streamError = e;
          this.connectionLost = true;
        }
        if (sig.aborted || this.gone) break;
        if (openedAt !== undefined && performance.now() - openedAt >= 10_000) attempt = 0;
        this.setStream("reconnecting");
        const wake = new AbortController();
        this.waking = wake;
        await sleep(this.backoff(attempt++), AbortSignal.any([sig, wake.signal]));
        if (this.waking === wake) this.waking = null;
      }
    } finally {
      if (this.watching === ctl) {
        this.watching = null;
        this.connectionLost = false;
        this.setStream("idle");
      }
    }
  }

  /**
   * Reconnects at once when the stream waits to reconnect, and returns
   * true. The backoff keeps growing, so taps cannot flood the server.
   * Returns false when no reconnect waits.
   */
  retry(): boolean {
    const wake = this.waking;
    if (!wake) return false;
    this.waking = null;
    wake.abort();
    return true;
  }

  /**
   * Stops {@link PageSession.watch}, clears problems and warnings, and
   * detaches the page from its submits. The queue still sends them and
   * reports their answers (spec 7.3); their changes are no longer shown and
   * their frames are not applied. The session can be used again afterwards.
   */
  close(): void {
    this.recordHistory(false);
    this.watching?.abort();
    for (const e of this.entries) e.detached = true;
    this.entries = [];
    this.problemsBy.clear();
    this.warningsBy.clear();
    this.changed();
  }

  /**
   * Submits action and shows its optimistic change until the server
   * confirms or refuses it (spec 7.3). The submit goes through the queue:
   * it is sent after every queued submit made before it, unless the action
   * has `order: "any"` and no `touches`. The call resolves to the outcome
   * once it is handled: its frame applied, or the page fetched again. Then
   * `focus` is set when the outcome names an id on the page and this was
   * the page's latest submit. A refused outcome's problems are kept with
   * its subject until a new submit on that subject.
   *
   * It throws {@link SubmitDropped} when the submit is not sent: an earlier
   * queued submit on the same subject was refused or cancelled, an earlier
   * result was unknown, the page is gone, or the queue was closed. signal
   * cancels the submit, with the later queued submits on the same subject,
   * while it is not sent; the call then throws signal's reason. Once sent,
   * signal is ignored. When the result is unknown (a timeout, network
   * failure or server error), the call throws that error and the page is
   * fetched again in the background; a failed fetch is kept in
   * {@link PageSession.streamError}. An answer of 403, 404 or 410 sets
   * `gone` and throws a {@link ProblemError}.
   */
  async submit(action: Action, perf: Performance = {}, signal?: AbortSignal): Promise<Outcome> {
    if (this.gone) throw new Error("halyard session: page is gone");
    const page = this.confirmed;
    if (!page) throw new Error("halyard session: no page loaded");
    if (action.kind !== "submit") throw new Error(`halyard session: action ${action.id} is not of kind submit`);
    const s: Submit = { path: page.path, position: page.position, action: action.id };
    // Local edits are shown: nothing built from them may reach the server.
    if (this.overlay) throw new SubmitDropped("sandboxed", s);
    if (perf.subjects?.length) {
      s.subjects = [...perf.subjects];
      if (perf.target) s.target = perf.target;
      if (action.touches?.length) {
        const r = new Resolver(perf.read?.page ?? page);
        const all: Record<string, Record<string, string>> = {};
        for (const id of s.subjects) {
          const pre = r.preconditions(action, id);
          if (Object.keys(pre).length) all[id] = pre;
        }
        if (Object.keys(all).length) s.subjectPreconditions = all;
      }
    } else {
      if (perf.subject) s.subject = perf.subject;
      if (perf.target) s.target = perf.target;
      if (perf.field) s.field = perf.field;
    }
    if (perf.values) s.values = perf.values;
    if (perf.stack?.length) s.stack = stackToSend(perf.stack);
    // A change of an autosave action touches only its input's field, and its
    // subject is the form and the input (spec 6.5.4).
    const changed = !s.subjects && perf.subject && new Resolver(page).autosaveAction(perf.subject)?.id === action.id
      ? Object.keys(perf.values ?? {})
      : undefined;
    if (!s.subjects && perf.subject && action.touches?.length) {
      const pre = new Resolver(perf.read?.page ?? page).preconditions(action, perf.subject, changed);
      if (Object.keys(pre).length) s.preconditions = pre;
    }
    const touches = changed ? (action.touches ?? []).filter((f) => changed.includes(f)) : (action.touches ?? []);
    // A bulk submit has no subject; it counts as having the page's (spec 7.3).
    const subject = (s.subjects ? undefined : perf.subject) ?? page.subject ?? "";
    const e = this.queue.add({
      submit: s,
      touches,
      queued: changed !== undefined || touches.length > 0 || action.order !== "any",
      key: changed ? `${page.path}\n${subject}\n${changed.join("\n")}` : `${page.path}\n${subject}`,
      readSeq: perf.read ? Math.min(perf.read.seq, this.readSeq) : this.readSeq,
      ...(signal ? { signal } : {}),
    });
    this.madeOf.set(e, ++this.made);
    this.entries.push(e);
    this.record("queue: added");
    this.problemsBy.delete(subject);
    this.warningsBy.delete(subject);
    this.focus = null;
    this.changed();
    const r = await e.result;
    if (!e.detached) this.record("queue: " + (r.kind === "outcome" ? (r.outcome.outcome === "stored" ? "stored" : "refused") : r.kind));
    return this.handle(e, r, subject, signal);
  }

  /** Handles a submit's result (spec 7.3). */
  private async handle(e: QueuedSubmit, r: SubmitResult, subject: string, signal?: AbortSignal): Promise<Outcome> {
    if (r.kind === "dropped") {
      this.remove([e]);
      if (!e.detached) this.changed();
      if (r.reason === "cancelled" && signal?.aborted) throw signal.reason;
      throw new SubmitDropped(r.reason, e.submit);
    }
    if (r.kind === "gone") {
      this.remove([e]);
      if (e.detached) {
        // nothing to show
      } else if (this.gone) this.changed();
      else this.setGone(r.problem);
      throw new ProblemError(r.status, r.problem);
    }
    if (r.kind === "unknown") {
      if (!e.detached) {
        this.requestFetch("unknown outcome", [e]).catch((err) => {
          this.streamError = err;
          this.changed();
        });
      }
      throw r.error;
    }
    const out = r.outcome;
    if (e.detached) return out;
    // An outcome comes from the server: keep only well-formed problems.
    const warnings = problemList(out.warnings);
    const refused = problemList(out.refused);
    if (out.outcome === "stored") {
      if (warnings.length) this.warningsBy.set(subject, warnings);
    } else if (refused.length && needsInput(out) === null) {
      // A refusal that asks for input is not shown as an error (spec 7.2).
      this.problemsBy.set(subject, refused);
    }
    let frame = out.frame;
    if (out.outcome === "stored") frame ??= { position: e.submit.position, reload: true };
    if (!frame) {
      this.remove([e]);
      this.changed();
    } else {
      const f = frame;
      if (out.frame) this.record("outcome: frame");
      const step = await this.serial((): Step => {
        if (this.gone || e.detached) {
          this.remove([e]);
          this.changed();
          return null;
        }
        const conf = this.confirmed;
        if (!conf || f.reload) return { wait: this.requestFetch(out.frame ? "outcome reload" : "missing frame", [e]) };
        if (f.gone) {
          this.remove([e]);
          this.setGone(f.gone);
          return null;
        }
        if (f.position === conf.position) {
          this.remove([e]);
          this.changed();
          return null;
        }
        // The frame may be older than the page when the page took a stream
        // frame, a fetch or a later answer after this submit was sent.
        if (this.fetchWaiting || this.newestSeq > e.sentSeq) return { wait: this.requestFetch("outcome superseded", [e]) };
        return this.take(conf, f, [e], e);
      });
      if (step) {
        // The write is stored even when the fetch after it fails; keep the
        // error where stream errors go, so a caller does not send it again.
        try {
          await step.wait;
        } catch (err) {
          this.streamError = err;
          this.changed();
        }
      }
    }
    if (typeof out.focus === "string" && out.focus && !this.gone && !e.detached && this.madeOf.get(e) === this.made && this.onPage(out.focus)) {
      this.focus = out.focus;
      this.changed();
    }
    const notice = noticeOf(out);
    if (notice && !e.detached) this.observe(() => this.onNotice?.(notice));
    return out;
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

/**
 * Returns the problems in v that have a string code, dropping anything else.
 * An outcome comes from the server, so a field of the wrong type must not
 * reach a UI that iterates it.
 */
export function problemList(v: unknown): Problem[] {
  if (!Array.isArray(v)) return [];
  return v.filter((p): p is Problem => typeof p === "object" && p !== null && typeof (p as Problem).code === "string");
}
