import { isTypeName, type Page } from "@sourcehaven/halyard";

/** Milliseconds an action of a vocabulary kind waits after it appeared or changed (spec 6.1.4, rule 4). */
export const SETTLE_MS = 500;

/**
 * Remembers since when each action of a vocabulary kind has its kind and
 * props, so a live update cannot put another effect under a click.
 */
export class Settled {
  private seen = new Map<string, { sig: string; at: number }>();

  /** Notes the actions of page, at time now. */
  note(page: Page, now = Date.now()): void {
    const next = new Map<string, { sig: string; at: number }>();
    for (const a of page.actions ?? []) {
      if (typeof a.kind !== "string" || !isTypeName(a.kind)) continue;
      const sig = JSON.stringify([a.kind, a.props ?? null]);
      const before = this.seen.get(a.id);
      next.set(a.id, before?.sig === sig ? before : { sig, at: now });
    }
    this.seen = next;
  }

  /** Whether action id has been the same for long enough to run. */
  ready(id: string, now = Date.now()): boolean {
    const e = this.seen.get(id);
    return !!e && now - e.at >= SETTLE_MS;
  }
}

/** Whether the user is acting on the page now. True where the browser does not say. */
export function userActs(): boolean {
  return globalThis.navigator?.userActivation?.isActive ?? true;
}
