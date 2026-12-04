import { validPath, type Nav } from "./nav.js";
import type { SubmitQueue } from "./queue.js";
import { PageSession, type SessionOptions } from "./session.js";
import type { Page, Screen, Shell } from "./types.js";

/** The caps name of a client that shows side pages (spec 10.2). */
export const SIDE_CAP = "side@1";

/**
 * The side path of a screen whose page is `page` (spec 10.2): the page's
 * `side`, else the shell's. Null when there is none or when the path breaks
 * the path rules of spec 10.1; the client then shows no side page.
 */
export function sidePath(page: Page | null | undefined, shell: Shell | null | undefined): string | null {
  const side = page?.side || shell?.side || "";
  return side && validPath(side) ? side : null;
}

/**
 * Returns the stack after navigation n from the side page (spec 10.2): a
 * valid `to` replaces the whole stack with one drill entry; `intent`,
 * `dismiss` and `until` have no effect. stack is not changed. Before it
 * replaces a stack that holds a form with unsaved edits, ask the user.
 */
export function sideNavigate(stack: readonly Screen[], n: Nav): Screen[] {
  if (!n.to || !validPath(n.to)) return stack.map((e) => ({ ...e }));
  return [{ path: n.to }];
}

/**
 * Keeps one side page and its session while consecutive screens name the
 * same side path, and swaps it when the path changes (spec 10.2). Submit
 * from the side session without a `stack`. When the side session is
 * `gone`, show no side page until the path changes.
 */
export class SideTracker {
  /** The current side path, or null when there is no side page. */
  path: string | null = null;
  /** The session of the side page, or null. */
  session: PageSession | null = null;

  constructor(
    private readonly queue: SubmitQueue,
    private readonly opts: SessionOptions = {},
  ) {}

  /**
   * Call with the page of each new current screen and the shell. Returns
   * the side session: the same one while the side path stays, a new one
   * (not yet loaded) when it changes, or null when there is none. The old
   * session is closed. A page that is still loading (null) keeps the side
   * page.
   */
  follow(page: Page | null, shell: Shell | null): PageSession | null {
    if (!page) return this.session;
    const next = sidePath(page, shell);
    if (next === this.path) return this.session;
    this.session?.close();
    this.path = next;
    this.session = next ? new PageSession(this.queue, next, this.opts) : null;
    return this.session;
  }

  /** Closes the side session. */
  close(): void {
    this.session?.close();
    this.session = null;
    this.path = null;
  }
}
