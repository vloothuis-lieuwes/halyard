import type { Action, Frame, Intent, Outcome, Page, Screen, Shell, Submit } from "./types.js";

/** The caps name of a client that follows navigation (spec 10.1). */
export const NAV_CAP = "nav@1";

/** The most stack entries a client sends and a server uses (spec 10.1). */
export const MAX_STACK = 32;

/** The navigation of an action or outcome (spec 10.1). */
export interface Nav {
  to?: string;
  intent?: Intent;
  dismiss?: boolean;
  until?: string;
}

/** The problem code of a refusal that asks the user for input (spec 7.2). */
export const NEEDS_INPUT = "needs_input";

/** How many `needs_input` outcomes in a row a client follows (spec 7.2). */
export const NEEDS_INPUT_LIMIT = 8;

/**
 * Returns the path a refused outcome asks for input at (spec 7.2): the
 * outcome has exactly one problem, of code `needs_input`, and a `to` that
 * follows the path rules of 10.1. Otherwise null: the outcome is an
 * ordinary refusal.
 */
export function needsInput(o: Outcome): string | null {
  if (o.outcome !== "refused" || !Array.isArray(o.refused) || o.refused.length !== 1) return null;
  const p: unknown = o.refused[0];
  if (typeof p !== "object" || p === null || (p as { code?: unknown }).code !== NEEDS_INPUT) return null;
  return typeof o.to === "string" && validPath(o.to) ? o.to : null;
}

/**
 * The navigation of an outcome. A refused outcome has none, except one that
 * asks for input: it opens `to` with intent `task` (spec 7.2).
 */
export function outcomeNav(o: Outcome): Nav {
  const ask = needsInput(o);
  if (ask !== null) return { to: ask, intent: "task" };
  if (o.outcome !== "stored") return {};
  return { to: o.to, intent: o.intent, dismiss: o.dismiss, until: o.until };
}

/**
 * Whether a client may follow path p: it starts with `/`, not with `//` or
 * `/\`, and holds no ASCII control character (spec 10.1). Browsers drop tabs
 * and line breaks from a URL, so `/\t/x` would become `//x`.
 */
export function validPath(p: string): boolean {
  return p.startsWith("/") && !p.startsWith("//") && !p.startsWith("/\\") && !/[\u0000-\u001f\u007f]/.test(p);
}

/**
 * Returns the stack after navigation n (spec 10.1). stack is not changed.
 * home is the shell's home path. A navigation with a path the client may
 * not follow leaves the stack as it is.
 */
export function navigate(stack: readonly Screen[], n: Nav, home: string): Screen[] {
  let out = stack.map((e) => ({ ...e }));
  if ((n.to && !validPath(n.to)) || (n.dismiss === true && n.until && !validPath(n.until))) return out;
  if (n.dismiss === true) {
    out = dismiss(out, n.until ?? "");
    if (out.length === 0) out.push({ path: home });
  }
  if (!n.to) return out;
  const last = out[out.length - 1];
  if (n.intent === "task") out.push({ path: n.to, intent: "task" });
  else if (n.intent === "replace") {
    if (last) last.path = n.to;
    else out.push({ path: n.to });
  } else if (!last || last.path !== n.to) out.push({ path: n.to });
  return out;
}

function dismiss(s: Screen[], until: string): Screen[] {
  if (s.length === 0) return s;
  if (!until) return s.slice(0, -1);
  for (let i = s.length - 2; i >= 0; i--) if (s[i]!.path === until) return s.slice(0, i + 1);
  s[s.length - 1] = { path: until };
  return s;
}

/**
 * Returns the stack of a submit as a server may use it (spec 10.1): at most
 * the last {@link MAX_STACK} entries, with intents other than `task` read
 * as `drill`. Empty when the last entry is not the submit's path or the
 * stack is not a list of entries. A hint only: never use it for authority
 * or validation, and do not store or log it.
 */
export function screens(s: Submit): Screen[] {
  const st: unknown = s.stack;
  if (!Array.isArray(st) || st.length === 0) return [];
  if (!st.every((e) => typeof e === "object" && e !== null && typeof (e as Screen).path === "string")) return [];
  const list = st as Screen[];
  if (list[list.length - 1]!.path !== s.path) return [];
  return list.slice(-MAX_STACK).map((e) => (e.intent === "task" ? { path: e.path, intent: "task" } : { path: e.path }));
}

/** Returns the newest entries of stack a client sends with a submit. */
export function stackToSend(stack: readonly Screen[]): Screen[] {
  return stack.slice(-MAX_STACK).map((e) => (e.intent === "task" ? { path: e.path, intent: "task" } : { path: e.path }));
}

/**
 * Returns o as a server sends it to a client whose caps lack `nav@1`
 * (spec 10.1): a dismiss with `until` and no `to` opens `until`, and
 * `intent`, `dismiss` and `until` are removed. o is not changed.
 */
export function navFallbackOutcome(o: Outcome): Outcome {
  if (o.intent === undefined && o.dismiss === undefined && o.until === undefined) return o;
  const { intent: _i, dismiss: d, until, ...rest } = o;
  if (d === true && !rest.to && until) rest.to = until;
  return rest;
}

/**
 * Returns a as a server sends it to a client whose caps lack `nav@1`
 * (spec 10.1), or null when the action must be left out. An action of kind
 * `dismiss` becomes kind `open` with its `to`, else its `until`; without
 * either it is left out. `intent` and `until` are removed from every
 * action. a is not changed.
 */
export function navFallbackAction(a: Action): Action | null {
  if (a.kind !== "dismiss" && a.intent === undefined && a.until === undefined) return a;
  const { intent: _i, until, ...rest } = a;
  if (a.kind === "dismiss") {
    delete rest.prefetch;
    const to = rest.to || until;
    if (!to) return null;
    return { ...rest, kind: "open", to };
  }
  return rest;
}

/** Returns p with {@link navFallbackAction} applied to every action. */
export function navFallbackPage(p: Page): Page {
  if (!p.actions?.some((a) => a.kind === "dismiss" || a.intent !== undefined || a.until !== undefined)) return p;
  const actions: Action[] = [];
  for (const a of p.actions) {
    const c = navFallbackAction(a);
    if (c) actions.push(c);
  }
  return { ...p, actions };
}

/** Applies {@link navFallbackPage} to a page frame. */
export function navFallbackFrame(f: Frame): Frame {
  return f.page ? { ...f, page: navFallbackPage(f.page) } : f;
}

/** Whether k is a navigation key: one character from a-z or 0-9 (spec 10.4). */
export function validNavKey(k: unknown): k is string {
  return typeof k === "string" && /^[a-z0-9]$/.test(k);
}

/**
 * The usable navigation keys of a shell, from key to path (spec 10.4). A key
 * that is not valid, or that an earlier entry carries, is ignored.
 */
export function navKeys(shell: Shell | null | undefined): Map<string, string> {
  const out = new Map<string, string>();
  for (const n of shell?.nav ?? []) if (validNavKey(n.key) && !out.has(n.key)) out.set(n.key, n.path);
  return out;
}
