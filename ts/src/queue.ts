import { ProblemError } from "./client.js";
import { refreshPreconditions, type OwnAnswer } from "./order.js";
import type { Frame, Outcome, Page, Problem, Submit } from "./types.js";

/** What a {@link SubmitQueue} and its sessions need from a client. {@link HalyardClient} fits. */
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

/** Options for {@link SubmitQueue}. */
export interface QueueOptions {
  /** Milliseconds to wait for an answer, from when the submit is sent. Default: 30 s. 0 waits forever. A negative or non-finite value gets the default. */
  timeout?: number;
  /** The most unsent queued submits. Default: 100. A value that is not a positive integer gets the default. */
  limit?: number;
}

/** Why a submit was not sent (spec 7.3). */
export type DropReason = "refused" | "unknown" | "gone" | "cancelled" | "closed";

/** What became of a submit. */
export type SubmitResult =
  | { kind: "outcome"; outcome: Outcome }
  /** The server answered 403, 404 or 410: the page is gone. */
  | { kind: "gone"; status: number; problem: Problem }
  /** A timeout, a network failure or a server error: the server may or may not have stored it. */
  | { kind: "unknown"; error: unknown }
  /** The submit was not sent. */
  | { kind: "dropped"; reason: DropReason };

/** Reported by {@link SubmitQueue.subscribe} for every submit when its result is known. */
export interface QueueEvent {
  submit: Submit;
  result: SubmitResult;
  /** True when the page that made the submit was closed first. */
  detached: boolean;
}

/** Thrown by `PageSession.submit` for a submit that was not sent. */
export class SubmitDropped extends Error {
  constructor(
    readonly reason: DropReason,
    readonly submit: Submit,
  ) {
    super(`halyard: submit ${submit.action} not sent: ${reason}`);
    this.name = "SubmitDropped";
  }
}

/** What {@link SubmitQueue.add} needs to know about a submit. */
export interface QueueRequest {
  submit: Submit;
  /** The `touches` of the action. */
  touches: readonly string[];
  /** False for an `any` submit, which is sent at once (spec 6.1). */
  queued: boolean;
  /** Path and subject, for dropping dependent submits (spec 7.3). */
  key: string;
  /** {@link SubmitQueue.tick} no later than the data of the confirmed page the submit was made on (spec 7.3, rule 10). */
  readSeq: number;
  /** Cancels the submit while it is not sent. Ignored once it is sent. */
  signal?: AbortSignal;
}

/** A submit in a {@link SubmitQueue}. */
export class QueuedSubmit {
  /** Set when the page that made it was closed. */
  detached = false;
  /** {@link SubmitQueue.tick} when it was sent. */
  sentSeq = 0;
  /** {@link SubmitQueue.tick} when its answer arrived. */
  answerSeq = 0;
  sent = false;
  readonly result: Promise<SubmitResult>;
  /** @internal */
  done!: (r: SubmitResult) => void;
  /** @internal */
  unlisten: () => void = () => {};

  constructor(readonly req: QueueRequest) {
    this.result = new Promise((resolve) => (this.done = resolve));
  }

  get submit(): Submit {
    return this.req.submit;
  }
}

const defaultTimeout = 30_000;
const defaultLimit = 100;

/**
 * Sends the submits of one client in the order they were made (spec 7.3).
 * Make one per client and give it to every `PageSession` of that client.
 * When the user changes, close it and make a new client and queue.
 */
export class SubmitQueue {
  private readonly timeout: number;
  private readonly limit: number;
  private readonly waiting: QueuedSubmit[] = [];
  private inFlight: QueuedSubmit | null = null;
  private readonly answers: { answer: OwnAnswer; seq: number }[] = [];
  private readonly listeners = new Set<(e: QueueEvent) => void>();
  private readonly invalid = new Set<() => void>();
  private seq = 0;
  private closed = false;

  constructor(
    readonly client: SessionClient,
    opts: QueueOptions = {},
  ) {
    // A malformed option gets the default, so it cannot turn off a bound.
    const t = opts.timeout;
    this.timeout = typeof t === "number" && Number.isFinite(t) && t >= 0 ? t : defaultTimeout;
    const l = opts.limit;
    this.limit = typeof l === "number" && Number.isInteger(l) && l > 0 ? l : defaultLimit;
  }

  /** The submits not sent yet, then the queued one in flight. */
  get pending(): readonly Submit[] {
    return [...this.waiting, ...(this.inFlight ? [this.inFlight] : [])].map((e) => e.submit);
  }

  /** Calls fn for every submit whose result is known; returns an unsubscribe function. */
  subscribe(fn: (e: QueueEvent) => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  /**
   * Calls fn when pages fetched early may be out of date (spec 10.3): a
   * submit is sent, its result is known, or {@link SubmitQueue.invalidate}
   * is called. Returns a function that removes fn.
   */
  onInvalidate(fn: () => void): () => void {
    this.invalid.add(fn);
    return () => this.invalid.delete(fn);
  }

  /** Drops pages fetched early, for example on a user refresh. */
  invalidate(): void {
    for (const fn of this.invalid) fn();
  }

  /** A number that grows with every call, to order page installs and answers. */
  tick(): number {
    return ++this.seq;
  }

  /**
   * Adds a submit. A queued submit is sent when every queued submit before
   * it has its answer; an `any` submit is sent at once. Throws when the
   * queue is closed or full, so the caller shows nothing.
   */
  add(req: QueueRequest): QueuedSubmit {
    if (this.closed) throw new Error("halyard queue: closed");
    req.signal?.throwIfAborted();
    const e = new QueuedSubmit(req);
    if (!req.queued) {
      void this.send(e);
      return e;
    }
    if (this.waiting.length >= this.limit) throw new Error("halyard queue: full");
    this.waiting.push(e);
    if (req.signal) {
      const signal = req.signal;
      const cancel = (): void => this.drop((x) => x === e || x.req.key === e.req.key, "cancelled", e);
      signal.addEventListener("abort", cancel, { once: true });
      e.unlisten = () => signal.removeEventListener("abort", cancel);
    }
    this.pump();
    return e;
  }

  /** Drops the unsent submits of a page path, for example when it is gone. */
  dropPath(path: string, reason: DropReason): void {
    this.drop((e) => e.submit.path === path, reason);
  }

  /** Drops every unsent submit and refuses new ones. The submit in flight still gets its answer. */
  close(): void {
    this.closed = true;
    this.drop(() => true, "closed");
  }

  /** Drops the unsent submits that pred matches; with from, only from that submit on. */
  private drop(pred: (e: QueuedSubmit) => boolean, reason: DropReason, from?: QueuedSubmit): void {
    const start = from ? this.waiting.indexOf(from) : 0;
    if (start < 0) return;
    const out: QueuedSubmit[] = [];
    for (let i = this.waiting.length - 1; i >= start; i--) {
      const e = this.waiting[i]!;
      if (pred(e)) {
        this.waiting.splice(i, 1);
        out.unshift(e);
      }
    }
    for (const e of out) this.finish(e, { kind: "dropped", reason });
  }

  private pump(): void {
    if (this.inFlight || this.closed) return;
    const e = this.waiting.shift();
    if (!e) return;
    this.inFlight = e;
    try {
      const own = this.answers.filter((a) => a.seq > e.req.readSeq).map((a) => a.answer);
      const pre = refreshPreconditions(e.submit, own);
      if (pre) e.submit.preconditions = pre;
    } catch {
      // A malformed own frame gives no token; the recorded ones stay.
    }
    void this.send(e);
  }

  private async send(e: QueuedSubmit): Promise<void> {
    e.unlisten();
    e.sent = true;
    e.sentSeq = this.tick();
    this.invalidate();
    const r = await this.request(e.submit);
    this.invalidate();
    e.answerSeq = this.tick();
    const s = e.submit;
    try {
      if (e.req.queued) {
        this.inFlight = null;
        if (r.kind === "outcome" && r.outcome.outcome === "stored") {
          this.answers.push({ answer: { submit: s, touches: e.req.touches, outcome: r.outcome }, seq: e.answerSeq });
          if (this.answers.length > this.limit) this.answers.shift();
        }
        if (r.kind === "outcome" && r.outcome.outcome === "refused") this.drop((x) => x.req.key === e.req.key, "refused");
      }
      if (r.kind === "unknown") this.drop(() => true, "unknown");
      if (r.kind === "gone") this.dropPath(s.path, "gone");
      this.finish(e, r);
    } finally {
      if (e.req.queued) {
        if (this.inFlight === e) this.inFlight = null;
        this.pump();
      }
    }
  }

  /** Sends one submit and sorts its answer (spec 7.3). */
  private async request(s: Submit): Promise<SubmitResult> {
    const signal = this.timeout > 0 ? AbortSignal.timeout(this.timeout) : undefined;
    try {
      const p = this.client.submit(s, signal);
      return { kind: "outcome", outcome: await (signal ? abortable(p, signal) : p) };
    } catch (err) {
      if (err instanceof ProblemError && err.status >= 400 && err.status < 500) {
        if (err.status === 403 || err.status === 404 || err.status === 410) return { kind: "gone", status: err.status, problem: err.problem };
        return { kind: "outcome", outcome: { outcome: "refused", refused: [err.problem?.code ? err.problem : { code: "invalid" }] } };
      }
      return { kind: "unknown", error: err };
    }
  }

  private finish(e: QueuedSubmit, r: SubmitResult): void {
    e.unlisten();
    e.done(r);
    for (const fn of this.listeners) {
      try {
        fn({ submit: e.submit, result: r, detached: e.detached });
      } catch (err) {
        // A subscriber's error must not stall the queue; report it unhandled.
        queueMicrotask(() => {
          throw err;
        });
      }
    }
  }
}

/** Settles like p, or rejects with signal's reason once it aborts, whichever comes first. */
export function abortable<T>(p: Promise<T>, signal: AbortSignal): Promise<T> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(signal.reason);
    const abort = (): void => reject(signal.reason);
    signal.addEventListener("abort", abort, { once: true });
    p.then(resolve, reject).finally(() => signal.removeEventListener("abort", abort));
  });
}
