import { navigate, validPath, type Nav, type Screen } from "@sourcehaven/halyard";
import { sameOriginPath } from "./files.js";

/** One screen on the stack. Two entries with the same path are told apart by key. */
export interface Entry extends Screen {
  key: string;
}

/**
 * How the app keeps the stack in the browser: `path` makes the page path
 * the URL path, `hash` puts it in the URL fragment, and `memory` touches
 * neither the URL nor the history.
 */
export type Routing = "path" | "hash" | "memory";

/** What each history entry holds: the stack, the keys of the stack it was pushed from, and its place in the history. */
interface HistoryState {
  halyard: 1;
  stack: Entry[];
  from?: string[];
  at?: number;
}

let counter = 0;

function newKey(): string {
  return `s${Date.now().toString(36)}-${(counter++).toString(36)}`;
}

/** Returns the path in a URL fragment, or null when it is not a path the client may follow. */
export function pathFromHash(hash: string): string | null {
  if (!hash.startsWith("#/")) return null;
  try {
    const p = decodeURI(hash.slice(1));
    return validPath(p) ? p : null;
  } catch {
    return null;
  }
}

/** Returns the page path of a URL path and query, or null for the root URL, which opens home, and for a path the client may not follow. */
export function pathFromURL(pathname: string, search: string, origin: string): string | null {
  if (pathname + search === "/") return null;
  const p = sameOriginPath(pathname + search, origin);
  return p && validPath(p) ? p : null;
}

/** Returns the URL fragment for path. */
export function hashFor(path: string): string {
  return "#" + encodeURI(path);
}

function isEntry(e: unknown): e is Entry {
  if (typeof e !== "object" || e === null) return false;
  const x = e as Entry;
  return typeof x.key === "string" && typeof x.path === "string" && validPath(x.path);
}

function entry(key: string, s: Screen): Entry {
  return s.intent === "task" ? { key, path: s.path, intent: "task" } : { key, path: s.path };
}

function readState(s: unknown): HistoryState | null {
  if (typeof s !== "object" || s === null || (s as HistoryState).halyard !== 1) return null;
  const { stack, from, at } = s as HistoryState;
  if (!Array.isArray(stack) || stack.length === 0 || !stack.every(isEntry)) return null;
  // Two entries with one key would share a screen.
  if (new Set(stack.map((e: Entry) => e.key)).size !== stack.length) return null;
  const out: HistoryState = { halyard: 1, stack: stack.map((e) => entry(e.key, e)) };
  if (Array.isArray(from) && from.every((k) => typeof k === "string")) out.from = from;
  if (Number.isSafeInteger(at)) out.at = at;
  return out;
}

function keys(stack: readonly Entry[]): string[] {
  return stack.map((e) => e.key);
}

function sameKeys(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((k, i) => k === b[i]);
}

function sameScreen(a: Screen | undefined, b: Screen): boolean {
  return !!a && a.path === b.path && (a.intent === "task") === (b.intent === "task");
}

/**
 * Keeps the stack of screens of spec 10.1 and mirrors it in the browser
 * history: each history entry holds the whole stack, and the fragment holds
 * the current path. A push adds a history entry; a replace or a dismiss
 * replaces the current one, so forward does not re-enter a dismissed task.
 */
export class Navigator {
  stack: Entry[] = [];
  /** True when the last change came from the browser history, so its screens are revealed again (spec 10.1). */
  restored = false;
  private home = "/";
  /** Keys of dismissed entries. History never brings them back (spec 10.1). */
  private readonly dismissed = new Set<string>();
  /** Set while a history.back() is on its way, so a second click does not leave the app. */
  private pendingBack = false;
  /** The place of the current entry in the history, to tell back from forward. */
  private at = 0;
  private readonly listeners = new Set<() => void>();
  private readonly onPop = (e: PopStateEvent): void => this.restore(e.state);

  constructor(readonly routing: Routing) {}

  /** Starts at the stack in the history state, the path in the fragment, or home. */
  start(home: string): void {
    this.home = home;
    if (this.routing !== "memory") {
      window.addEventListener("popstate", this.onPop);
      const st = readState(history.state);
      if (st) {
        this.stack = st.stack;
        this.at = st.at ?? 0;
      } else {
        this.stack = [{ key: newKey(), path: this.fromLocation() ?? home }];
        this.write("replace");
      }
    } else {
      this.stack = [{ key: newKey(), path: home }];
    }
    this.changed();
  }

  stop(): void {
    window.removeEventListener("popstate", this.onPop);
  }

  /** Calls fn after every change of the stack; returns an unsubscribe function. */
  subscribe(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  get current(): Entry | undefined {
    return this.stack[this.stack.length - 1];
  }

  /** Reports whether key is the current entry. */
  isCurrent(key: string): boolean {
    return this.current?.key === key;
  }

  /** The stack up to and including the entry key, for a submit from it (spec 10.1). */
  stackFor(key: string): Screen[] {
    const i = this.stack.findIndex((e) => e.key === key);
    return i < 0 ? [] : this.stack.slice(0, i + 1).map(({ path, intent }) => (intent === "task" ? { path, intent } : { path }));
  }

  /**
   * Applies navigation n (spec 10.1). Returns false, and changes nothing,
   * when n names a path the client may not follow. Returns "reload" when a
   * drill opened the current path again.
   */
  apply(n: Nav): boolean | "reload" {
    if ((n.to && !validPath(n.to)) || (n.dismiss === true && n.until && !validPath(n.until))) {
      console.warn("halyard: refused to follow a path");
      return false;
    }
    if (!n.to && n.dismiss !== true) return true;
    const before = this.stack;
    const next = navigate(before, n, this.home);
    if (n.dismiss !== true && n.intent !== "task" && n.intent !== "replace" && next.length === before.length) {
      return "reload";
    }
    // Entries that navigate kept in place keep their key, so their screens stay.
    let kept = 0;
    while (kept < next.length && kept < before.length && sameScreen(before[kept], next[kept]!)) kept++;
    if (n.dismiss !== true && n.intent === "replace") kept = Math.min(kept, next.length - 1);
    this.stack = next.map((s, i) => (i < kept ? before[i]! : entry(newKey(), s)));
    if (n.dismiss === true || n.intent === "replace") this.forget(before);
    this.write(n.dismiss === true || n.intent === "replace" ? "replace" : "push", before);
    this.changed();
    return true;
  }

  /** Starts a new stack at path, as from the shell's navigation. */
  reset(path: string): void {
    if (!validPath(path)) return;
    const before = this.stack;
    this.stack = [{ key: newKey(), path }];
    this.write("push", before);
    this.changed();
  }

  /**
   * Leaves the current screen: the back button. It goes back in the browser
   * history when the previous history entry is this stack without the
   * current screen, and otherwise dismisses it.
   */
  back(): void {
    const cur = this.current;
    if (!cur || this.stack.length <= 1 || this.pendingBack) return;
    const st = this.routing !== "memory" ? readState(history.state) : null;
    if (st?.from && sameKeys(st.from, keys(this.stack.slice(0, -1))) && sameKeys(keys(st.stack), keys(this.stack))) {
      this.pendingBack = true;
      history.back();
      return;
    }
    this.dismissEntry(cur.key);
  }

  /** Removes entry key when it is on the stack, replacing the history entry (spec 10.1). */
  dismissEntry(key: string): void {
    if (!this.stack.some((e) => e.key === key)) return;
    this.dismissed.add(key);
    this.stack = this.stack.filter((e) => e.key !== key);
    if (this.stack.length === 0) this.stack = [{ key: newKey(), path: this.home }];
    this.write("replace");
    this.changed();
  }

  private restore(state: unknown): void {
    this.pendingBack = false;
    const st = readState(state);
    if (st) {
      const back = st.at !== undefined && st.at < this.at;
      if (st.at !== undefined) this.at = st.at;
      // A dismissed screen does not come back through back or forward.
      const kept = st.stack.filter((e) => !this.dismissed.has(e.key));
      // A dismiss left two entries with one stack: going back skips the second (spec 10.1).
      if (back && st.from && sameKeys(keys(kept), keys(this.stack))) {
        history.back();
        return;
      }
      this.stack = kept.length ? kept : [{ key: newKey(), path: this.home }];
      if (kept.length !== st.stack.length) this.write("replace");
    } else {
      // An entry without our state, such as a fragment link of the host page.
      const p = this.fromLocation() ?? this.home;
      if (p !== this.current?.path) this.stack = [{ key: newKey(), path: p }];
      this.write("replace");
    }
    this.restored = true;
    this.changed();
    this.restored = false;
  }

  /** Marks the entries of before that are no longer on the stack as dismissed. */
  private forget(before: readonly Entry[]): void {
    const now = new Set(keys(this.stack));
    for (const e of before) if (!now.has(e.key)) this.dismissed.add(e.key);
  }

  /**
   * The URL of a page path in this routing: the same-origin path, or the
   * fragment. Null in memory routing, or when the path is not one the client
   * may follow; then there is no link and the URL stays as it is.
   */
  href(path: string): string | null {
    if (!validPath(path)) return null;
    if (this.routing === "hash") return hashFor(path);
    if (this.routing === "path") return sameOriginPath(path, location.origin);
    return null;
  }

  private fromLocation(): string | null {
    return this.routing === "hash" ? pathFromHash(location.hash) : pathFromURL(location.pathname, location.search, location.origin);
  }

  private write(how: "push" | "replace", before?: readonly Entry[]): void {
    if (this.routing === "memory") return;
    const state: HistoryState = { halyard: 1, stack: this.stack };
    const url = this.href(this.current!.path) ?? undefined;
    if (how === "push") {
      if (before?.length) state.from = keys(before);
      state.at = ++this.at;
      history.pushState(state, "", url);
    } else {
      const from = readState(history.state)?.from;
      if (from) state.from = from;
      state.at = this.at;
      history.replaceState(state, "", url);
    }
  }

  private changed(): void {
    for (const fn of this.listeners) fn();
  }
}
