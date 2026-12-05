import { ProblemError } from "./client.js";
import { validPath } from "./nav.js";
import type { SubmitQueue } from "./queue.js";
import { validate } from "./tree.js";
import type { Page } from "./types.js";

/** The longest a page may be held, from when it was asked for (spec 10.3). */
export const HOLD_MS = 30_000;
const MAX_IN_FLIGHT = 2;
const MAX_HELD = 8;
/** The wait after a 429 or 503 without Retry-After, and the longest wait taken from it. */
const PAUSE_MS = 30_000;
const MAX_PAUSE_MS = 5 * 60_000;

/** What a {@link Prefetcher} needs from a client. {@link HalyardClient} fits. */
export interface PrefetchClient {
  prefetch(path: string, signal?: AbortSignal): Promise<Page>;
  onAccessChange?(fn: () => void): () => void;
}

interface Entry {
  sent: number;
  /** Null while the request is in flight. */
  page: Page | null;
  abort: AbortController;
}

/**
 * Fetches pages before the user chooses them and holds them in memory (spec
 * 10.3). Which paths may be prefetched is the caller's check: see
 * `Resolver.prefetchPaths`. It drops everything when the queue is
 * invalidated, and on a 401 or a new token. Make one per client and queue.
 */
export class Prefetcher {
  private readonly pages = new Map<string, Entry>();
  private readonly unsubscribe: (() => void)[] = [];
  private blockedUntil = 0;
  private closed = false;

  constructor(
    queue: SubmitQueue,
    private readonly client: PrefetchClient,
  ) {
    this.unsubscribe.push(queue.onInvalidate(() => this.drop()));
    const off = client.onAccessChange?.(() => this.drop());
    if (off) this.unsubscribe.push(off);
  }

  /**
   * Asks for path in the background. It does nothing for a path a client may
   * not follow, one already held or asked for, while too many requests are
   * in flight, or after the server asked to back off.
   */
  prefetch(path: string): void {
    if (this.closed || !validPath(path)) return;
    const now = Date.now();
    let inFlight = 0;
    for (const [k, e] of this.pages) {
      if (now - e.sent >= HOLD_MS) {
        e.abort.abort();
        this.pages.delete(k);
      } else if (!e.page) inFlight++;
    }
    if (this.pages.has(path) || inFlight >= MAX_IN_FLIGHT || this.pages.size >= MAX_HELD || now < this.blockedUntil) return;
    const e: Entry = { sent: now, page: null, abort: new AbortController() };
    this.pages.set(path, e);
    void this.fetch(path, e);
  }

  private async fetch(path: string, e: Entry): Promise<void> {
    const timer = setTimeout(() => e.abort.abort(), HOLD_MS);
    try {
      const p = await this.client.prefetch(path, e.abort.signal);
      // A request that was cancelled or dropped is no longer in the map: its late answer is discarded.
      if (this.pages.get(path) !== e) return;
      if (validate(p)) this.pages.delete(path);
      else e.page = p;
    } catch (err) {
      // A failed prefetch shows nothing.
      if (err instanceof ProblemError && (err.status === 429 || err.status === 503)) {
        this.blockedUntil = Date.now() + Math.min(err.retryAfter || PAUSE_MS, MAX_PAUSE_MS);
      }
      if (this.pages.get(path) === e) this.pages.delete(path);
    } finally {
      clearTimeout(timer);
    }
  }

  /** Cancels the request for path while it is in flight, for example when the user moved away. A held page stays. */
  cancel(path: string): void {
    const e = this.pages.get(path);
    if (!e || e.page) return;
    e.abort.abort();
    this.pages.delete(path);
  }

  /**
   * Returns the held page of path, or null, and forgets it. A request still
   * in flight is cancelled: the caller fetches the page now. Give the page
   * to `PageSession.hold`.
   */
  take(path: string): Page | null {
    const e = this.pages.get(path);
    if (!e) return null;
    this.pages.delete(path);
    if (!e.page) e.abort.abort();
    return e.page && Date.now() - e.sent < HOLD_MS ? e.page : null;
  }

  /** Forgets every held page and cancels the requests in flight. Call it on a user refresh and when the credentials change. */
  drop(): void {
    for (const e of this.pages.values()) e.abort.abort();
    this.pages.clear();
  }

  /** Drops everything and stops listening. */
  close(): void {
    this.closed = true;
    for (const off of this.unsubscribe) off();
    this.drop();
  }
}
