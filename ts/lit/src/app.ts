import {
  HalyardClient,
  isQueryForm,
  MANY_CAP,
  PageSession,
  ProblemError,
  SIDE_CAP,
  SideTracker,
  streamStatus,
  SubmitQueue,
  UPLOAD_CAP,
  validPath,
  type Action,
  type Nav,
  type NavItem,
  type Page,
  type Problem,
  type SessionOptions,
  type Shell,
} from "@sourcehaven/halyard";
import { html, LitElement, nothing, type PropertyValues, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import { ref } from "lit/directives/ref.js";
import { openModal } from "./modal.js";
import { PageContext, type ScreenHost } from "./context.js";
import { boundedFetch, checkBase } from "./fetch.js";
import { fileTransport, type FileTransport } from "./files.js";
import { keyActions, moveFocus } from "./keys.js";
import { formDialog } from "./form.js";
import { Navigator, type Entry, type Routing } from "./navigator.js";
import { Renderers } from "./renderers.js";
import { actionMenu, headerActions, notices, pageBody, streamBadge, t } from "./views.js";

interface ScreenState {
  entry: Entry;
  ctx: PageContext;
  watch: AbortController | null;
  /** The screen showed a page before, so showing it again reveals it (spec 10.1). */
  shown: boolean;
}

interface Notice {
  id: number;
  text: string;
  problems: Problem[];
}

/** How long a notice stays, in milliseconds. */
const NOTICE_MS = 8000;

/** Screens kept with their session, from the top of the stack. Deeper screens fetch their page again when revealed. */
const KEEP_SCREENS = 8;

/** Milliseconds before the progress bar shows, so quick loads do not flash it. */
const PROGRESS_MS = 250;

/** The key of the side page's context. It is never a stack entry. */
const SIDE_KEY = "side";

/** One command palette entry. */
interface PaletteItem {
  label: string;
  group: string;
  run: () => void;
}

/**
 * A whole Halyard client: the shell's navigation and live pages, with the
 * screen stack of spec 10.1 kept in the browser history.
 *
 * ```html
 * <halyard-app server="/halyard"></halyard-app>
 * ```
 *
 * Set `renderers` and `token` as properties. `token` is never an attribute,
 * so it does not appear in the DOM. The element renders into the light DOM,
 * so the page's CSS styles it.
 */
export class HalyardAppElement extends LitElement {
  static override properties = {
    server: { type: String },
    routing: { type: String },
    allowInsecure: { type: Boolean, attribute: "allow-insecure" },
    renderers: { attribute: false },
    token: { attribute: false },
    fetch: { attribute: false },
    files: { attribute: false },
    asset: { attribute: false },
    footer: { attribute: false },
  };

  /** Base URL of the server, absolute or relative to the document. */
  server = "";
  /**
   * `path` makes the page path the URL path, for an app that owns its
   * origin and serves itself for every path. `hash` puts it in the URL
   * fragment, for any static host. `memory` touches neither the URL nor the
   * history, for embedding.
   */
  routing: Routing = "path";
  /** Allows plain `http` to any host. For development only. */
  allowInsecure = false;
  /** The types the client draws. Caps come from here. */
  renderers: Renderers = new Renderers();
  /** Sent as a bearer token on every request when set. */
  token: string | undefined = undefined;
  /**
   * The fetch for every request, for an app with a cookie session. Without
   * it, the client sends no cookies. Either way, no redirect is followed
   * and bodies are capped.
   */
  fetch: typeof fetch | undefined = undefined;
  /** How files move. Default: uploads through the client, downloads with the app's fetch. null turns uploads off. */
  files: FileTransport | null | undefined = undefined;
  /** The URL of a server path for an image, or null. Default: no images. */
  asset: ((path: string) => string | null) | undefined = undefined;
  /** Extra content at the foot of the sidebar, such as a theme switch. The app's own, never server text. */
  footer: (() => unknown) | undefined = undefined;

  private client: HalyardClient | null = null;
  /** One queue for every screen, so submits go in order (spec 7.3). */
  private queue: SubmitQueue | null = null;
  private shell: Shell | null = null;
  private failure: string | null = null;
  private nav: Navigator | null = null;
  private unsubscribe: (() => void) | null = null;
  private readonly screens = new Map<string, ScreenState>();
  private notes: Notice[] = [];
  private noteId = 0;
  private generation = 0;
  private transport: FileTransport | null = null;
  private tracker: SideTracker | null = null;
  private side: { ctx: PageContext; watch: AbortController } | null = null;
  /** Forms with unsaved edits. */
  private readonly dirtyForms = new Set<string>();
  private progress = false;
  private progressTimer: ReturnType<typeof setTimeout> | null = null;
  private palette: { query: string; at: number } | null = null;
  private shortcuts = false;
  private readonly services = {
    notice: (text: string, problems?: Problem[]) => this.notice(text, problems ?? []),
    update: () => this.requestUpdate(),
    reset: (path: string) => this.resetTo(path),
    href: (path: string) => this.nav?.href(path) ?? null,
    current: () => this.nav?.current?.path ?? "",
    asset: (path: string) => (validPath(path) ? (this.asset?.(path) ?? null) : null),
    fetchPage: (path: string, signal?: AbortSignal) => this.client!.page(path, signal),
    dirty: (id: string, on: boolean) => {
      if (on) this.dirtyForms.add(id);
      else this.dirtyForms.delete(id);
    },
  };
  private readonly host: ScreenHost = this.withFiles({
    ...this.services,
    navigate: (n, from, warnings) => this.navigate(n, from, warnings),
    isCurrent: (key) => this.nav?.isCurrent(key) ?? false,
    stackFor: (key) => this.nav?.stackFor(key) ?? [],
  });
  /** The side page is not a stack entry: it sends no stack, and its navigation starts a new stack (spec 10.2). */
  private readonly sideHost: ScreenHost = this.withFiles({
    ...this.services,
    navigate: (n) => {
      if (n.to && validPath(n.to)) this.resetTo(n.to);
    },
    isCurrent: () => true,
    stackFor: () => [],
  });
  private readonly onVisibility = (): void => this.visibility();
  private readonly onBeforeUnload = (e: BeforeUnloadEvent): void => {
    if (this.dirtyForms.size === 0) return;
    e.preventDefault();
    e.returnValue = "";
  };
  private readonly onKey = (e: KeyboardEvent): void => this.key(e);
  private readonly closeMenus = (e: Event): void => {
    const keep = e.type === "click" ? (e.target as Element | null)?.closest?.("details.hy-menu") : null;
    if (e.type === "keydown" && (e as KeyboardEvent).key !== "Escape") return;
    for (const d of this.querySelectorAll("details.hy-menu[open]")) if (d !== keep) d.removeAttribute("open");
  };

  protected override createRenderRoot(): HTMLElement {
    return this;
  }

  override connectedCallback(): void {
    super.connectedCallback();
    document.addEventListener("click", this.closeMenus);
    document.addEventListener("keydown", this.closeMenus);
    document.addEventListener("keydown", this.onKey);
    document.addEventListener("visibilitychange", this.onVisibility);
    window.addEventListener("beforeunload", this.onBeforeUnload);
  }

  override disconnectedCallback(): void {
    super.disconnectedCallback();
    document.removeEventListener("click", this.closeMenus);
    document.removeEventListener("keydown", this.closeMenus);
    document.removeEventListener("keydown", this.onKey);
    document.removeEventListener("visibilitychange", this.onVisibility);
    window.removeEventListener("beforeunload", this.onBeforeUnload);
    this.stop();
  }

  /** A host whose files are this app's transport, read when used. */
  private withFiles(h: Omit<ScreenHost, "files">): ScreenHost {
    const app = this;
    return Object.defineProperty({ ...h }, "files", { get: () => app.transport, enumerable: true }) as ScreenHost;
  }

  protected override willUpdate(changed: PropertyValues<this>): void {
    // The client reads the token for every request, so a new token needs no restart.
    if (
      changed.has("server") ||
      changed.has("renderers") ||
      changed.has("routing") ||
      changed.has("allowInsecure") ||
      changed.has("fetch") ||
      changed.has("files")
    ) {
      this.stop();
      if (this.server) void this.start();
    }
  }

  private stop(): void {
    this.generation++;
    this.unsubscribe?.();
    this.unsubscribe = null;
    this.nav?.stop();
    this.nav = null;
    for (const s of this.screens.values()) {
      s.watch?.abort();
      s.ctx.session.close();
    }
    this.screens.clear();
    this.side?.watch.abort();
    this.side?.ctx.session.close();
    this.side = null;
    this.dirtyForms.clear();
    if (this.progressTimer) clearTimeout(this.progressTimer);
    this.progressTimer = null;
    this.progress = false;
    this.palette = null;
    this.shortcuts = false;
    this.transport = null;
    this.tracker?.close();
    this.tracker = null;
    this.queue?.close();
    this.queue = null;
    this.client = null;
    this.shell = null;
    this.failure = null;
  }

  private async start(): Promise<void> {
    const gen = this.generation;
    let base: string;
    try {
      base = checkBase(this.server, this.allowInsecure);
    } catch {
      this.failure = "The server address must use HTTPS.";
      this.requestUpdate();
      return;
    }
    const fetchFn = boundedFetch(this.fetch);
    const caps = [...this.renderers.caps, SIDE_CAP, MANY_CAP];
    if (this.files !== null) caps.push(UPLOAD_CAP);
    const client = new HalyardClient({ base, caps, fetch: fetchFn, token: () => this.token });
    this.client = client;
    // Downloads may be larger than a page, so they have no body cap; they still follow no redirect.
    const auth = (): Record<string, string> => (this.token ? { Authorization: `Bearer ${this.token}` } : {});
    this.transport =
      this.files === null ? null : (this.files ?? fileTransport(base, boundedFetch(this.fetch, Infinity), (file, signal) => client.upload(file, file.name, signal), auth));
    this.queue = new SubmitQueue(client);
    this.tracker = new SideTracker(this.queue, this.sessionOptions());
    this.failure = null;
    this.requestUpdate();
    let shell: Shell;
    try {
      shell = await client.shell();
    } catch {
      if (gen !== this.generation) return;
      this.failure = "Cannot reach the server.";
      this.requestUpdate();
      return;
    }
    if (gen !== this.generation) return;
    this.shell = shell;
    const nav = new Navigator(this.routing);
    this.nav = nav;
    this.unsubscribe = nav.subscribe(() => this.sync());
    nav.start(shell.home ?? shell.nav[0]?.path ?? "/");
  }

  /** Reloads after a failure to reach the server. */
  retry(): void {
    this.stop();
    if (this.server) void this.start();
  }

  /** The keys of the screens on view: the current one, and under a task the nearest screen that is not a task. */
  private visible(): string[] {
    const stack = this.nav?.stack ?? [];
    const cur = stack[stack.length - 1];
    if (!cur) return [];
    if (cur.intent !== "task") return [cur.key];
    for (let i = stack.length - 2; i >= 0; i--) if (stack[i]!.intent !== "task") return [stack[i]!.key, cur.key];
    return [cur.key];
  }

  /** Brings the screens in line with the stack. */
  private sync(): void {
    const nav = this.nav;
    if (!nav || !this.queue) return;
    const keys = new Set(nav.stack.map((e) => e.key));
    for (const [key, s] of this.screens) {
      if (keys.has(key)) continue;
      // Its submits are still sent and answered; their outcome no longer moves the user (spec 7.3).
      s.watch?.abort();
      s.ctx.session.close();
      this.forget(s.ctx);
      this.screens.delete(key);
    }
    const visible = new Set(this.visible());
    nav.stack.forEach((e, i) => {
      const deep = i < nav.stack.length - KEEP_SCREENS && !visible.has(e.key);
      if (deep) {
        const s = this.screens.get(e.key);
        s?.watch?.abort();
        s?.ctx.session.close();
        if (s) this.forget(s.ctx);
        this.screens.delete(e.key);
        return;
      }
      // A screen that comes back from the browser history is revealed (spec 10.1).
      if (!this.screens.has(e.key)) this.screens.set(e.key, this.newScreen(e, nav.restored));
    });
    for (const [key, s] of this.screens) {
      if (!visible.has(key)) {
        s.watch?.abort();
        s.watch = null;
        continue;
      }
      if (s.watch) continue;
      s.watch = new AbortController();
      void this.show(s, s.watch.signal);
    }
    this.requestUpdate();
  }

  private sessionOptions(): SessionOptions {
    return { types: this.renderers.catalog.propTypes, kinds: this.renderers.kinds };
  }

  /** Drops the unsaved-edit marks of a screen that goes away: its forms go with it. */
  private forget(ctx: PageContext): void {
    for (const f of [ctx.form, ctx.inline]) if (f) this.dirtyForms.delete(f.id);
    ctx.form = null;
    ctx.inline = null;
  }

  private newScreen(e: Entry, shown: boolean): ScreenState {
    const session = new PageSession(this.queue!, e.path, this.sessionOptions());
    session.subscribe(() => this.requestUpdate());
    return { entry: e, ctx: new PageContext(e.key, session, this.renderers, this.host), watch: null, shown };
  }

  /** Watches a screen on view. A screen shown again fetches its page first and leaves when it is not found (spec 10.1). */
  private async show(s: ScreenState, signal: AbortSignal): Promise<void> {
    // Run after sync() has finished, so a dismissal here starts a fresh sync.
    await Promise.resolve();
    if (signal.aborted) return;
    if (s.shown && s.ctx.session.gone) {
      if (s.ctx.session.gone.code === "not_found") {
        this.nav?.dismissEntry(s.entry.key);
        return;
      }
      // Another problem, such as forbidden, may have passed: start again with a fresh session.
      const fresh = this.newScreen(s.entry, true);
      s.ctx.session.close();
      fresh.watch = s.watch;
      this.screens.set(s.entry.key, fresh);
      s = fresh;
    }
    const session = s.ctx.session;
    if (s.shown) {
      try {
        await session.load(signal);
      } catch (e) {
        if (signal.aborted) return;
        if (e instanceof ProblemError && (e.status === 404 || e.status === 410)) {
          this.nav?.dismissEntry(s.entry.key);
          return;
        }
        // Another refusal, such as 403, shows the problem in place (spec 10.1).
        if (e instanceof ProblemError && streamStatus(e.status) === "gone") {
          await session.apply({ position: session.confirmed?.position ?? "", reload: true }).catch(() => {});
        }
      }
    }
    s.shown = true;
    try {
      await session.watch(signal);
    } catch {
      // The session keeps the error in streamError.
    }
  }

  private navigate(n: Nav, from: string, warnings?: Problem[]): void {
    const nav = this.nav;
    if (!nav?.isCurrent(from)) return;
    const res = nav.apply(n);
    const cur = nav.current && this.screens.get(nav.current.key);
    if (!cur) return;
    // A reload that answers 403, 404 or 410 makes the page gone (spec 9).
    if (res === "reload") void cur.ctx.session.apply({ position: cur.ctx.session.confirmed?.position ?? "", reload: true }).catch(() => {});
    if (warnings?.length) {
      cur.ctx.carried = warnings;
      this.requestUpdate();
    }
  }

  /** Asks before work in a form with unsaved edits is lost. */
  private mayDiscard(): boolean {
    if (this.dirtyForms.size === 0) return true;
    if (!window.confirm("Discard unsaved changes?")) return false;
    this.dirtyForms.clear();
    for (const s of this.screens.values()) s.ctx.form = null;
    return true;
  }

  /** Starts a new stack at path, as a shell or side entry does (spec 10.2). */
  private resetTo(path: string): void {
    if (!this.nav || !validPath(path) || !this.mayDiscard()) return;
    const cur = this.nav.current;
    // Choosing the screen that is already the only one fetches it again instead of adding history.
    if (cur && this.nav.stack.length === 1 && cur.path === path) {
      const s = this.screens.get(cur.key);
      if (s) void s.ctx.session.apply({ position: s.ctx.session.confirmed?.position ?? "", reload: true }).catch(() => {});
      return;
    }
    this.nav.reset(path);
  }

  /** A hidden tab closes its streams; showing it again fetches the pages and reopens them. */
  private visibility(): void {
    if (document.visibilityState === "hidden") {
      for (const s of this.screens.values()) {
        s.watch?.abort();
        s.watch = null;
      }
      if (this.side) {
        this.side.watch.abort();
        this.side.ctx.session.close();
        this.tracker?.close();
        this.side = null;
      }
    } else {
      this.sync();
    }
  }

  private notice(text: string, problems: Problem[]): void {
    const id = ++this.noteId;
    this.notes = [...this.notes, { id, text, problems }];
    setTimeout(() => this.dropNotice(id), NOTICE_MS);
    this.requestUpdate();
  }

  private dropNotice(id: number): void {
    this.notes = this.notes.filter((n) => n.id !== id);
    this.requestUpdate();
  }

  /** Follows the side page of the current screen (spec 10.2). */
  private followSide(page: Page | null): void {
    const t = this.tracker;
    if (!t || document.visibilityState === "hidden") return;
    const session = t.follow(page, this.shell);
    if (session === (this.side?.ctx.session ?? null)) return;
    this.side?.watch.abort();
    this.side = null;
    if (!session) return;
    session.subscribe(() => this.requestUpdate());
    const watch = new AbortController();
    this.side = { ctx: new PageContext(SIDE_KEY, session, this.renderers, this.sideHost), watch };
    void session.watch(watch.signal).catch(() => {});
    this.requestUpdate();
  }

  /** Shows the progress bar when a page or submit takes longer than {@link PROGRESS_MS}. */
  private trackProgress(waiting: boolean): void {
    if (!waiting) {
      if (this.progressTimer) clearTimeout(this.progressTimer);
      this.progressTimer = null;
      if (this.progress) {
        this.progress = false;
        this.requestUpdate();
      }
      return;
    }
    if (this.progress || this.progressTimer) return;
    this.progressTimer = setTimeout(() => {
      this.progressTimer = null;
      this.progress = true;
      this.requestUpdate();
    }, PROGRESS_MS);
  }

  protected override updated(): void {
    const cur = this.nav?.current;
    const s = cur && this.screens.get(cur.key);
    if (!s) return;
    this.trackProgress(!s.ctx.session.page && !s.ctx.session.gone || s.ctx.sending > 0);
    if (s.ctx.session.page) this.followSide(s.ctx.session.page);
    if (this.routing !== "memory" && s.ctx.session.page) {
      document.title = this.shell ? `${s.ctx.session.page.title} – ${this.shell.title}` : s.ctx.session.page.title;
    }
    this.applyFocus(this.side?.ctx, SIDE_KEY);
    const focus = s.ctx.session.focus;
    // While a submit waits, its navigation may still drop the focus (spec 10.1).
    if (!focus || s.ctx.sending > 0) return;
    s.ctx.session.takeFocus();
    s.ctx.highlighted = focus;
    const el = this.querySelector(`[data-hy-screen="${CSS.escape(cur.key)}"] [data-hy-id="${CSS.escape(focus)}"]`);
    el?.scrollIntoView?.({ block: "center", behavior: "smooth" });
    setTimeout(() => {
      if (s.ctx.highlighted === focus) {
        s.ctx.highlighted = null;
        this.requestUpdate();
      }
    }, 1500);
    this.requestUpdate();
  }

  /** Selects and shows the side page's `focus` (spec 10.2). */
  private applyFocus(ctx: PageContext | undefined, key: string): void {
    const focus = ctx?.session.focus;
    if (!ctx || !focus || ctx.sending > 0) return;
    ctx.session.takeFocus();
    ctx.highlighted = focus;
    this.querySelector(`[data-hy-screen="${CSS.escape(key)}"] [data-hy-id="${CSS.escape(focus)}"]`)?.scrollIntoView?.({ block: "nearest" });
    setTimeout(() => {
      if (ctx.highlighted === focus) {
        ctx.highlighted = null;
        this.requestUpdate();
      }
    }, 1500);
    this.requestUpdate();
  }

  private groups(): { name: string; items: NavItem[] }[] {
    const out: { name: string; items: NavItem[] }[] = [];
    for (const item of this.shell?.nav ?? []) {
      const name = item.group ?? "";
      const g = out.find((x) => x.name === name);
      if (g) g.items.push(item);
      else out.push({ name, items: [item] });
    }
    return out;
  }

  private sidebar(): TemplateResult {
    const side = this.side?.ctx;
    const showSide = !!side?.session.page && !side.session.gone;
    return html`<nav class="hy-sidebar" aria-label=${this.shell?.title ?? "Navigation"}>
      <div class="hy-shell-title">${t(this.shell?.title)}</div>
      ${showSide ? html`<div class="hy-side" data-hy-screen=${SIDE_KEY}>${pageBody(side!)}</div>` : this.shellNav()}
      ${this.footer ? html`<div class="hy-sidebar-footer">${this.footer()}</div>` : nothing}
    </nav>`;
  }

  /** The shell's navigation, shown when there is no side page (spec 10.2). */
  private shellNav(): TemplateResult {
    const bottom = this.nav?.stack[0]?.path;
    return html`${this.groups().map(
      (g) => html`<div class="hy-nav-group">
        ${g.name ? html`<div class="hy-nav-heading">${t(g.name)}</div>` : nothing}
        <ul>
          ${g.items.map((item) => {
            const url = this.nav?.href(item.path) ?? null;
            const open = (e: MouseEvent): void => {
              if (url && (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)) return;
              e.preventDefault();
              this.resetTo(item.path);
            };
            return html`<li>
              ${url
                ? html`<a class="hy-nav-item" href=${url} aria-current=${item.path === bottom ? "page" : nothing} @click=${open}>${t(item.label)}</a>`
                : html`<button type="button" class="hy-nav-item" aria-current=${item.path === bottom ? "page" : nothing} @click=${open}>${t(item.label)}</button>`}
            </li>`;
          })}
        </ul>
      </div>`,
    )}`;
  }

  /** The context of the screen that takes keys: the task on top, or the current screen. */
  private keyScreen(): ScreenState | undefined {
    const cur = this.nav?.current;
    return cur ? this.screens.get(cur.key) : undefined;
  }

  private key(e: KeyboardEvent): void {
    if (e.defaultPrevented || !this.nav) return;
    const target = e.target as HTMLElement | null;
    const typing = !!target?.closest("input,textarea,select,[contenteditable]");
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "k") {
      const busy = this.keyScreen()?.ctx;
      // A palette over an open form could replace it and lose its edits.
      if (busy?.form || busy?.targets || this.side?.ctx.form || this.side?.ctx.targets) return;
      e.preventDefault();
      this.palette = this.palette ? null : { query: "", at: 0 };
      this.requestUpdate();
      return;
    }
    if (this.palette || this.shortcuts || typing || e.metaKey || e.ctrlKey || e.altKey) return;
    const s = this.keyScreen();
    if (!s || s.ctx.form || s.ctx.targets) return;
    // Keys act only in the current screen, or on the page itself.
    const root = this.querySelector<HTMLElement>(`[data-hy-screen="${CSS.escape(s.entry.key)}"]`);
    if (target && target !== document.body && !root?.contains(target)) return;
    if (e.key === "?") {
      e.preventDefault();
      this.shortcuts = true;
      this.requestUpdate();
      return;
    }
    if ((e.key === "ArrowDown" || e.key === "ArrowUp") && root) {
      e.preventDefault();
      moveFocus(root, s.ctx, e.key === "ArrowDown" ? 1 : -1);
      return;
    }
    if (e.key === "Escape" && s.ctx.chosen.length) {
      e.preventDefault();
      s.ctx.chosen = [];
      this.requestUpdate();
      return;
    }
    if (e.key === "Enter") {
      if (target?.closest("button,a,summary")) return;
      const id = s.ctx.selection;
      const nav = id ? s.ctx.blockActions(id).find((a) => a.kind === "open" && !!a.to) : undefined;
      if (nav) {
        e.preventDefault();
        s.ctx.perform(nav, id);
      }
      return;
    }
    const hit = keyActions(s.ctx).find(([a]) => a.key === e.key);
    if (hit) {
      e.preventDefault();
      s.ctx.perform(hit[0], hit[1].subject, hit[1]);
    }
  }

  /** Palette entries: shell entries, side page entries, then the actions of the current page. */
  private paletteItems(): PaletteItem[] {
    const out: PaletteItem[] = [];
    for (const item of this.shell?.nav ?? []) out.push({ label: item.label, group: item.group || "Go to", run: () => this.resetTo(item.path) });
    const side = this.side?.ctx;
    if (side?.session.page && !side.session.gone) {
      for (const b of side.session.page.blocks) {
        const a = side.blockActions(b.id).find((x) => x.kind === "open" && !!x.to && !isQueryForm(x));
        if (a) out.push({ label: b.label || b.id, group: "Go to", run: () => side.perform(a, b.id) });
      }
    }
    const s = this.keyScreen();
    if (s) for (const a of s.ctx.pageActions()) out.push({ label: a.label, group: "Actions", run: () => s.ctx.perform(a) });
    return out;
  }

  private paletteDialog(): TemplateResult {
    const p = this.palette!;
    const q = p.query.trim().toLowerCase();
    const items = this.paletteItems().filter((i) => !q || i.label.toLowerCase().includes(q)).slice(0, 50);
    const at = Math.min(p.at, Math.max(0, items.length - 1));
    const close = (): void => {
      this.palette = null;
      this.requestUpdate();
    };
    const run = (i: PaletteItem | undefined): void => {
      close();
      i?.run();
    };
    return html`<dialog class="hy-dialog hy-palette" aria-label="Command palette"
      ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), close())}>
      <input type="text" class="hy-palette-input" aria-label="Search" placeholder="Go to or do…" autofocus
        .value=${p.query}
        @input=${(e: Event) => ((p.query = (e.target as HTMLInputElement).value), (p.at = 0), this.requestUpdate())}
        @keydown=${(e: KeyboardEvent) => {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            p.at = Math.max(0, Math.min(items.length - 1, at + (e.key === "ArrowDown" ? 1 : -1)));
            this.requestUpdate();
          } else if (e.key === "Enter") {
            e.preventDefault();
            run(items[at]);
          }
        }} />
      <ul class="hy-palette-list" role="listbox">
        ${items.map(
          (i, n) => html`<li role="option" aria-selected=${n === at ? "true" : "false"} class=${n === at ? "hy-active" : ""}
            @click=${() => run(i)}><span>${t(i.label)}</span><span class="hy-caption">${t(i.group)}</span></li>`,
        )}
        ${items.length === 0 ? html`<li class="hy-caption">Nothing found.</li>` : nothing}
      </ul>
    </dialog>`;
  }

  private shortcutsDialog(): TemplateResult {
    const s = this.keyScreen();
    const own = s ? keyActions(s.ctx).filter(([a]) => !!a.key) : [];
    const close = (): void => {
      this.shortcuts = false;
      this.requestUpdate();
    };
    const row = (k: string, what: TemplateResult | string): TemplateResult => html`<div class="hy-field"><dt><kbd>${k}</kbd></dt><dd>${what}</dd></div>`;
    return html`<dialog class="hy-dialog" aria-label="Keyboard shortcuts"
      ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), close())}>
      <h2>Keyboard shortcuts</h2>
      <dl class="hy-fields">
        ${row("↑ ↓", "Move between items")}
        ${row("Enter", "Open the selected item")}
        ${row("Esc", "Clear the selection or close")}
        ${row("⌘K / Ctrl K", "Command palette")}
        ${row("?", "This list")}
        ${own.map(([a]) => row(a.key!, t(a.label)))}
      </dl>
      <div class="hy-buttons"><button type="button" @click=${close}>Close</button></div>
    </dialog>`;
  }

  private header(s: ScreenState, leave: TemplateResult | typeof nothing): TemplateResult {
    const page = s.ctx.session.page;
    return html`<header class="hy-header">
      ${leave}
      <h1 class="hy-title">${t(page?.title ?? "")}</h1>
      ${streamBadge(s.ctx)}
      ${s.ctx.session.gone ? nothing : actionMenu(s.ctx, headerActions(s.ctx), undefined, "Page actions")}
    </header>`;
  }

  private screen(s: ScreenState, task: boolean): TemplateResult | ReturnType<typeof keyed> {
    const nav = this.nav!;
    const leave = task
      ? html`<button type="button" class="hy-icon-button hy-close" aria-label="Close" @click=${() => nav.dismissEntry(s.entry.key)}>✕</button>`
      : nav.isCurrent(s.entry.key) && nav.stack.length > 1
        ? html`<button type="button" class="hy-icon-button hy-back" aria-label="Back" @click=${() => nav.back()}>‹</button>`
        : nothing;
    // Keyed by screen, so elements that hold state never carry it from one screen to another.
    return keyed(
      s.entry.key,
      html`<div class="hy-screen" data-hy-screen=${s.entry.key}>
        ${this.header(s, leave)}
        <div class="hy-page">${pageBody(s.ctx)}</div>
      </div>`,
    );
  }

  private dialogs(ctx: PageContext): TemplateResult {
    const req = ctx.targets;
    return html`
      ${ctx.form ? formDialog(ctx, ctx.form) : nothing}
      ${req
        ? html`<dialog class="hy-dialog" ${ref(openModal)}
            @cancel=${(e: Event) => (e.preventDefault(), (ctx.targets = null), this.requestUpdate())}>
            <h2>${t(req.action.label)}</h2>
            ${req.targets.length === 0 ? html`<p>There is nowhere to move this.</p>` : nothing}
            <div class="hy-targets">
              ${req.targets.map(
                (x) => html`<button type="button" @click=${() => {
                  ctx.targets = null;
                  ctx.perform(req.action, req.subject, { target: x.id });
                }}>${t(x.label)}</button>`,
              )}
            </div>
            <div class="hy-buttons"><button type="button" @click=${() => ((ctx.targets = null), this.requestUpdate())}>Cancel</button></div>
          </dialog>`
        : nothing}
    `;
  }

  protected override render(): TemplateResult {
    if (this.failure) {
      return html`<div class="hy-app"><div class="hy-unavailable" role="alert">
        <div class="hy-label">${this.failure}</div>
        <button type="button" @click=${() => this.retry()}>Try again</button>
      </div></div>`;
    }
    if (!this.shell || !this.nav) return html`<div class="hy-app"><div class="hy-loading" role="status">Loading…</div></div>`;
    const [baseKey, taskKey] = this.visible();
    const base = baseKey ? this.screens.get(baseKey) : undefined;
    const task = taskKey ? this.screens.get(taskKey) : undefined;
    const baseIsTask = base?.entry.intent === "task";
    return html`<div class="hy-app">
      ${this.progress ? html`<div class="hy-progress" role="progressbar" aria-label="Loading"></div>` : nothing}
      ${this.palette ? this.paletteDialog() : nothing}
      ${this.shortcuts ? this.shortcutsDialog() : nothing}
      ${this.sidebar()}
      <main class="hy-main-area">
        ${base && !baseIsTask ? this.screen(base, false) : nothing}
        ${base && baseIsTask ? this.taskDialog(base) : nothing}
        ${task ? this.taskDialog(task) : nothing}
      </main>
      ${base ? this.dialogs(base.ctx) : nothing}
      ${task ? this.dialogs(task.ctx) : nothing}
      ${this.side ? this.dialogs(this.side.ctx) : nothing}
      <div class="hy-toasts" role="status" aria-live="polite">
        ${this.notes.map(
          (n) => html`<div class="hy-toast">
            <div>${n.text}</div>
            ${notices(n.problems, true)}
            <button type="button" class="hy-icon-button" aria-label="Dismiss" @click=${() => this.dropNotice(n.id)}>✕</button>
          </div>`,
        )}
      </div>
    </div>`;
  }

  private taskDialog(s: ScreenState): TemplateResult {
    return html`<dialog class="hy-dialog hy-task" ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), this.nav?.dismissEntry(s.entry.key))}>
      ${this.screen(s, true)}
    </dialog>`;
  }
}

if (!customElements.get("halyard-app")) customElements.define("halyard-app", HalyardAppElement);

declare global {
  interface HTMLElementTagNameMap {
    "halyard-app": HalyardAppElement;
  }
}
