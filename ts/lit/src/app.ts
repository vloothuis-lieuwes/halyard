import { SavedViews } from "./saved-views.js";
import { areaView, type Area } from "./area.js";
import { localeOf, msg, setLocale, startLocale, type Locale } from "./i18n.js";
import { leave } from "./leaving.js";
import {
  currentEntry,
  HalyardClient,
  mainEntries,
  menuEntries,
  menuKeys,
  menuOf,
  menuPathProblems,
  menuProblems,
  MANY_CAP,
  PageSession,
  ProblemError,
  regionNavigate,
  samePage,
  regionsOf,
  RegionTracker,
  Resolver,
  SEARCH_DEBOUNCE_MS,
  searchPath,
  searchResults,
  streamStatus,
  SubmitQueue,
  UPLOAD_CAP,
  validPath,
  type Action,
  type MenuEntry,
  type Nav,
  type Page,
  type Choice,
  type Problem,
  type Region,
  type SearchResult,
  type SessionOptions,
  type Shell,
  usableTimeZone,
} from "@sourcehaven/halyard";
import { html, LitElement, nothing, type PropertyValues, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import { ref } from "lit/directives/ref.js";
import { openModal } from "./modal.js";
import { closestDeep, health, inspection, type DrawnView, type Inspection, type ViewHealth } from "./inspect.js";
import { PageContext, type ScreenHost } from "./context.js";
import { boundedFetch, checkBase } from "./fetch.js";
import { fileTransport, type FileTransport } from "./files.js";
import { keyActions, moveFocus } from "./keys.js";
import { drawn, FOCUSABLE, focusTarget, itemElement, markItems } from "./items.js";
import { onQuoteChange, quotes } from "./quote.js";
import { Navigator, type Entry, type Routing } from "./navigator.js";
import { Renderers, type MenuHead, type MenuPlacement, type RegionOptions, type RegionPlacement, type View, type Vocabulary } from "./renderers.js";
import { actionButtons, actionMenu, connectionNotice, factsView, headerActions, hostFor, isDrop, notices, pageBody, streamBadge, t, weightClass } from "./views.js";

interface ScreenState {
  entry: Entry;
  ctx: PageContext;
  watch: AbortController | null;
  /** The screen showed a page before, so showing it again reveals it (spec 10.1). */
  shown: boolean;
  /** Key of the screen's elements. A screen that replaces another in place takes over its elements (spec 10.1). */
  view: string;
  /** The screen this one replaced, shown until this one's page arrives (spec 10.1). */
  prev?: ScreenState | undefined;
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

/** Milliseconds before the progress bar and a loading placeholder show, so quick loads show nothing. */
const PROGRESS_MS = 200;
const SUBMIT_PROGRESS_MS = 500;

/** Whether a screen has something of its own to show: its page or a problem. */
const ready = (ctx: PageContext): boolean => !!(ctx.session.page || ctx.session.gone || ctx.session.streamError);

/**
 * The context key of the page shown in region id: its top page, or with
 * older the page below it. It is never a stack entry, and `~` is not in a
 * region id, so keys of two regions never meet.
 */
const regionKey = (id: string, older = false): string => (older ? `hy-region-${id}~older` : `hy-region-${id}`);

/** The window width below which the client draws the phone layout: tabs, a menu view and sheets. */
const NARROW = "(max-width: 767.98px)";

/** The client's own tab icons: stroked 24px paths. */
const ICONS = {
  home: "M3 11 12 3l9 8M5 9.5V21h5v-6h4v6h5V9.5",
  entry: "M5 4h14v16H5zM9 9h6M9 13h6",
  menu: "M4 6h16M4 12h16M4 18h16",
  search: "M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 1 0 0-13M20 20l-4.8-4.8",
  sidebar: "M4 5h16v14H4zM9.5 5v14",
};
/** One of the app's own icons; cls names where it is drawn. Never server data. */
const chromeIcon = (d: string, cls: string): TemplateResult =>
  html`<svg class="hy-icon ${cls}" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d=${d}></path></svg>`;
const tabIcon = (d: string): TemplateResult => chromeIcon(d, "hy-tabbar-icon");

/** The context key of the menu page (spec 10.6). It is never a stack entry or a region key. */
const MENU_KEY = "hy-menu";

/** The menu page of the current screen (spec 10.6): a live page with its own stream, drawn before the regions. */
interface MenuView {
  /** The menu path of the screen. An update in place changes the page shown, not this. */
  base: string;
  ctx: PageContext;
  watch: AbortController | null;
  /** Whether its stream was opened before: opening it again fetches the page first. */
  opened?: boolean;
}

/** The view of a page a region shows: its context and the watch of its stream. */
interface RegionView {
  id: string;
  type: string;
  /** Whether it shows the page below the top one (spec 10.2.3). */
  older: boolean;
  ctx: PageContext;
  watch: AbortController | null;
  /** Whether its stream was opened before: opening it again fetches the page first (spec 10.2.4). */
  opened?: boolean;
}

/**
 * What pushed a page of an overlay region (spec 10.2.3, toggle): an `open`
 * action on a page, the menu page included, and where focus was then.
 */
interface Opener {
  /**
   * Where the page the action is on is: the key of its screen, or a region
   * id and the page's index in that region's stack as `id#index`, or
   * {@link MENU_KEY} for the menu page. An update in place keeps it.
   */
  place: string;
  /** The action's id. */
  id: string;
  /** The block the action acts on, or "". */
  subject: string;
  /** The control the user activated, or for a key the element that had focus, when the user opened the page. */
  el: HTMLElement | null;
}

/** The events the app watches, in the capture phase, for outside clicks and openers. */
const POINTER_EVENTS = ["pointerdown", "mousedown", "pointerup", "mouseup", "pointercancel", "click", "keydown"] as const;

/** How far a press may move and still be a click, in CSS pixels. */
const DRAG_PX = 5;

/** Elements that can take focus, to find the control of a block. */

/** A region the sidebar, overlay or trailing area draws: its id, the depth of its region stack and the paths it shows. */
interface PaneRegion {
  id: string;
  type: string;
  props?: unknown;
  depth: number;
  shown: string | null;
  /** The page below the top one, when the region shows 2. */
  older: string | null;
}

/** The open find dialog: the typed text, the active row and the item search of spec 10.5. */
interface Palette {
  viewError?: boolean;
  query: string;
  at: number;
  /** The text the results answer. */
  searched: string;
  results: SearchResult[];
  searching: boolean;
  failed: boolean;
  timer: ReturnType<typeof setTimeout> | null;
  abort: AbortController | null;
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
  /** Optional application policy. Restored destinations must still be offered by the current page. */
  navigationTools?: {
    menu(path: string): string;
    recent(): SearchResult[];
    visit(page: Page, panels: Page[]): void;
    restore(page: Page, panels: Page[]): string | null;
  };

  private syncNavigation(page: Page): void {
    const tools = this.navigationTools;
    if (!tools || !this.tracker || !this.initialScreen || this.initialScreen !== this.nav?.current?.key) return;
    const panels: Page[] = [];
    const sources = [this.keyScreen()?.ctx];
    for (const st of this.tracker.regions) {
      if (!st.stack.length) continue;
      const ctx = this.regionViews.get(regionKey(st.region.id))?.ctx;
      if (!ctx?.session.page || ctx.session.path !== st.shown) return;
      if (st.older?.session.page) panels.push(st.older.session.page);
      panels.push(ctx.session.page);
      sources.unshift(ctx);
    }
    const next = tools.restore(page, panels);
    if (next) {
      const entry = this.menuEntries().find(e => e.path === next && e.action.region && !e.action.confirm && !e.action.form && e.action.intent !== "task");
      if (entry?.action.region && this.tracker.get(entry.action.region)) { this.chooseEntry(entry); return; }
      for (const ctx of sources) {
        if (!ctx?.resolver) continue;
        for (const b of ctx.resolver.page.blocks) {
          const a = ctx.blockActions(b.id).find(a => a.kind === "open" && a.region && !a.confirm && !a.form && a.intent !== "task" && ctx.resolver?.fill(a,b.id) === next);
          if (a?.region && this.tracker.get(a.region)) { ctx.perform(a, b.id); return; }
        }
      }
      if (this.menu && !ready(this.menu.ctx)) return;
    }
    tools.visit(page, panels);
  }
  static override properties = {
    server: { type: String },
    routing: { type: String },
    allowInsecure: { type: Boolean, attribute: "allow-insecure" },
    timeZone: { attribute: "time-zone" },
    renderers: { attribute: false },
    token: { attribute: false },
    fetch: { attribute: false },
    files: { attribute: false },
    asset: { attribute: false },
    footer: { attribute: false },
    navigationTools: { attribute: false },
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
  /**
   * The starting time zone, an IANA name, until the shell's `timeZone`
   * replaces it (spec 10). Default: the browser's.
   */
  timeZone: string | undefined = undefined;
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
  /** The views the last render drew, by data-hy-screen key, and the dialogs by the key of the view they act for. For {@link inspect}. */
  private drawn = new Map<string, DrawnView>();
  private drawnDialogs = new Map<string, DrawnView>();
  /** Whether {@link markItems} ran in this task. */
  private marked = false;
  /** Pending creates (spec 6.5.2), by the key of the screen whose relation input opened them: the input and the create entry. */
  private readonly creates = new Map<string, { input: string; entry: string }>();
  /** The key of the screen a replace in progress takes the place of. */
  private replacing: string | null = null;
  private notes: Notice[] = [];
  private noteId = 0;
  private generation = 0;
  private transport: FileTransport | null = null;
  private tracker: RegionTracker | null = null;
  /** The menu page of the current screen, or null when it has none (spec 10.6). */
  private menu: MenuView | null = null;
  /** The path and position of the menu page last checked for problems. */
  private menuChecked: string | null = null;
  /** The last menu page shown, kept on view while the menu of a new screen loads. */
  private heldMenu: MenuView | null = null;
  /** Whether the window is narrow, below {@link NARROW}: tabs, a menu view and sheets (spec 10, on a phone). */
  private narrow = false;
  private narrowQuery: MediaQueryList | null = null;
  private readonly onNarrow = (): void => this.setNarrow(!!this.narrowQuery?.matches);
  /** The menu view of a narrow window while it shows, with the window's scroll before it opened. */
  private menuView: { scroll: number } | null = null;
  /** The region a narrow window shows as a full-screen sheet, and the control that gets focus back when it closes. */
  private sheet: { id: string; back: HTMLElement | null } | null = null;
  /** The home of the place the user is in, when the menu is not the shell's; else the shell's `home` is. */
  private placeHome: string | null = null;
  /** The keys of the screen stack when the views of a narrow window last checked it: a change closes them. */
  private stackSig = "";
  private currentKey?: string;
  /** The views of the pages regions show, by {@link regionKey}. */
  private readonly regionViews = new Map<string, RegionView>();
  /**
   * The last page each region view showed, by {@link regionKey}. It stays on
   * view while the region's new session loads the same page: after a
   * restart, a reconnect, a gone session or an update in place, until a new
   * page arrives or the page changes.
   */
  private readonly heldRegions = new Map<string, RegionView>();
  /** The key of the last screen stack entry that is not a task, for transient regions (spec 10.2.4). */
  private anchor: { key: string; path: string } | null = null;
  /** Whether the tracker has followed a page since the start. Before that, the shell and held pages name the regions. */
  private followed = false;
  private lastVisibility: DocumentVisibilityState | null = null;
  /** Region entries already reported as having a type the client does not draw. */
  private readonly reported = new Set<string>();
  /** Forms with unsaved edits. */
  private readonly dirtyForms = new Set<string>();
  /** A page or submit has taken longer than {@link PROGRESS_MS}: the progress bar shows. */
  private progress = false;
  private trailingPath?: string;
  /**
   * The screens last drawn with something of their own to show, in the main
   * area and as a task. They stay on view, inert, while the screen that
   * takes their place loads (spec 10.1, 10.2.4).
   */
  private lastBase: ScreenState | null = null;
  private lastTask: ScreenState | null = null;
  private taskTrigger: { screen: string; action: string } | null = null;
  private progressTimer: ReturnType<typeof setTimeout> | null = null;
  private palette: Palette | null = null;
  private shortcuts = false;
  /** When the user pressed g, to open a menu entry by its key next (spec 10.4). */
  private gAt = 0;
  /** The key of the screen presented over the whole app. */
  private presenting: string | null = null;
  /** The `lang` attribute the host set, read once before the app sets its own. */
  private hostLang: string | null = null;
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
    stored: () => this.reloadStaticRegions(),
  };
  private readonly host: ScreenHost = this.withFiles({
    area: (ctx, b) => {
      if (this.visible()[0] !== ctx.key) return;
      const slot = this.areas.get(b.id);
      if (!slot || slot.area.type !== b.type) return;
      const { r, area } = slot;
      const page = this.paneContext(r);
      return areaView({
        id: r.id, area, narrow: this.narrow, label: this.sheetLabel(r, page),
        selected: r.depth > 0, current: this.activeArea === r.id, hasPage: !!r.shown,
        pane: () => this.regionPane(r, page),
        activate: () => { this.activeArea = r.id; },
        update: () => this.requestUpdate(),
        back: () => this.closeByUser(r.id),
      });
    },
    ...this.services,
    navigate: (n, from, warnings, choice) => this.navigate(n, from, warnings, choice),
    openCreate: (from, id, path) => this.openCreate(from, id, path),
    isCurrent: (key) => this.nav?.isCurrent(key) ?? false,
    stackFor: (key) => this.nav?.stackFor(key) ?? [],
    openRegion: (a, to, from, subject) =>
      this.nav?.isCurrent(from) === true && this.openRegion(a, to, null, undefined, subject === null ? undefined : this.opener(from, a.id, subject)),
    // A task is drawn in a modal dialog, which would cover the exit control.
    presenting: (key) => (this.screens.get(key)?.entry.intent === "task" ? null : this.presenting === key),
    present: (key) => this.present(key),
  });
  private readonly onVisibility = (): void => this.visibility();
  private readonly onBeforeUnload = (e: BeforeUnloadEvent): void => {
    const keeping = [...this.screens.values(), ...this.regionViews.values()].some((v) => v.ctx.keeping);
    if (this.dirtyForms.size === 0 && !keeping) return;
    e.preventDefault();
    e.returnValue = "";
  };
  private readonly onKey = (e: KeyboardEvent): void => this.key(e);
  /** The openers of the pages of each overlay region's stack, by region id and stack index (spec 10.2.3). */
  private readonly openers = new Map<string, (Opener | null)[]>();
  /** The control and click count of the click or key being handled, to record an opener. */
  private activation: { el: HTMLElement | null; detail: number } | null = null;
  /** A press of the primary button on the screen an overlay covers (spec 10.2.3, outside click), and whether it was released there. */
  private outside: { pointer: number; x: number; y: number; up: boolean } | null = null;
  /** Until when a click is the end of an outside click, and goes nowhere. */
  private swallowClick = 0;
  private readonly onPointer = (e: Event): void => this.pointer(e as PointerEvent | MouseEvent);
  private readonly closeMenus = (e: Event): void => {
    const keep = e.type === "click" ? (e.target as Element | null)?.closest?.("details.hy-menu") : null;
    if (e.type === "keydown" && (e as KeyboardEvent).key !== "Escape") return;
    for (const d of this.querySelectorAll("details.hy-menu[open]")) {
      if (d === keep) continue;
      d.removeAttribute("open");
      // Escape closed a menu: it does not also stop presenting.
      if (e.type === "keydown") e.preventDefault();
    }
  };

  protected override createRenderRoot(): HTMLElement {
    return this;
  }

  override connectedCallback(): void {
    super.connectedCallback();
    this.applySidebarWidth(readSidebarWidth());
    this.sidebarHidden = readSidebarHidden();
    this.narrowQuery = globalThis.matchMedia?.(NARROW) ?? null;
    this.narrowQuery?.addEventListener?.("change", this.onNarrow);
    this.narrow = !!this.narrowQuery?.matches;
    document.addEventListener("click", this.closeMenus);
    document.addEventListener("keydown", this.closeMenus);
    document.addEventListener("keydown", this.onKey);
    for (const t of POINTER_EVENTS) document.addEventListener(t, this.onPointer, true);
    document.addEventListener("visibilitychange", this.onVisibility);
    window.addEventListener("beforeunload", this.onBeforeUnload);
    quotes.connect();
    this.stopQuotes = onQuoteChange(() => this.requestUpdate());
  }

  private stopQuotes: (() => void) | null = null;

  override disconnectedCallback(): void {
    super.disconnectedCallback();
    quotes.disconnect();
    this.bars?.disconnect();
    this.bars = null;
    this.barred = new WeakSet();
    this.narrowQuery?.removeEventListener?.("change", this.onNarrow);
    this.narrowQuery = null;
    this.stopQuotes?.();
    this.stopQuotes = null;
    document.removeEventListener("click", this.closeMenus);
    document.removeEventListener("keydown", this.closeMenus);
    document.removeEventListener("keydown", this.onKey);
    for (const t of POINTER_EVENTS) document.removeEventListener(t, this.onPointer, true);
    document.removeEventListener("visibilitychange", this.onVisibility);
    window.removeEventListener("beforeunload", this.onBeforeUnload);
    this.stop();
    this.heldRegions.clear();
    for (const l of this.leaving) l.done();
    this.leaving = [];
  }

  /** The overlay and the second page of each overlay region the last update drew, with the region's depth. */
  private drawnOverlay: { box: HTMLElement | null; tops: Map<string, { el: HTMLElement; depth: number }> } = { box: null, tops: new Map() };
  /** Closed overlays and second pages that stay on view while their exit animation runs; region is null for a whole overlay. */
  private leaving: { region: string | null; el: HTMLElement; done: () => void }[] = [];

  /** A flyout page scrolls in the region itself when alone and in a
   * column when paired. Match the surviving page by session, since its
   * screen key also changes when it moves between those containers. */
  private overlayScrollers(): Map<PageSession, HTMLElement> {
    const pages = new Map<PageSession, HTMLElement>();
    const selector = ":scope > .hy-region[data-hy-screen], :scope > .hy-region-pages > .hy-region-column";
    for (const el of this.drawnOverlay.box?.querySelectorAll<HTMLElement>(selector) ?? []) {
      const view = this.drawn.get(el.dataset.hyScreen!);
      if (view) pages.set(view.ctx.session, el);
    }
    return pages;
  }

  protected override update(changed: PropertyValues<this>): void {
    // Detached scroll containers report zero. Read before Lit replaces them.
    const positions = new Map<PageSession, { el: HTMLElement; top: number }>();
    for (const [session, el] of this.overlayScrollers()) {
      if (el.scrollTop) positions.set(session, { el, top: el.scrollTop });
    }
    super.update(changed);
    this.animateOverlayExit();
    if (positions.size) {
      for (const [session, el] of this.overlayScrollers()) {
        const saved = positions.get(session);
        if (saved && saved.el !== el) el.scrollTop = saved.top;
      }
    }
    this.measureHeaders();
  }

  /**
   * Puts back what this update removed of the overlay, to leave with the
   * theme's exit animation: the whole overlay when it closed, else the second
   * page of a region whose stack got shorter. A new overlay or second page
   * drops the leaving one at once.
   */
  private animateOverlayExit(): void {
    const app = this.querySelector<HTMLElement>(":scope > .hy-app");
    const box = app?.querySelector<HTMLElement>(":scope > .hy-regions-overlay:not(.hy-leaving)") ?? null;
    const drawn = this.drawnOverlay;
    const depths = new Map(this.paneRegions().map((r) => [r.id, r.depth]));
    this.leaving = this.leaving.filter((l) => {
      if (!l.el.isConnected) return false;
      const back = l.region === null ? !!box : !!box?.querySelector(`.hy-region-pages[data-hy-region="${CSS.escape(l.region)}"]`);
      if (back) l.done();
      return !back;
    });
    if (drawn.box && !drawn.box.isConnected && !box && app) {
      this.leaving.push({ region: null, el: drawn.box, done: leave(drawn.box, app, app.querySelector(":scope > .hy-main-area")) });
    } else if (box) {
      for (const [id, top] of drawn.tops) {
        if (top.el.isConnected || (depths.get(id) ?? 0) >= top.depth) continue;
        this.leaving.push({ region: id, el: top.el, done: leave(top.el, box, null) });
      }
    }
    const tops = new Map<string, { el: HTMLElement; depth: number }>();
    for (const el of box?.querySelectorAll<HTMLElement>(":scope > .hy-region-pages") ?? []) {
      const id = el.getAttribute("data-hy-region");
      const top = el.querySelector<HTMLElement>(":scope > .hy-region-column:last-child");
      if (id && top && depths.has(id)) tops.set(id, { el: top, depth: depths.get(id)! });
    }
    this.drawnOverlay = { box, tops };
  }

  /** A host whose files are this app's transport, read when used. */
  private withFiles(h: Omit<ScreenHost, "files">): ScreenHost {
    const app = this;
    return Object.defineProperty({ ...h }, "files", { get: () => app.transport, enumerable: true }) as ScreenHost;
  }

  /** Adds the stylesheet of each registered vocabulary to the element's root once. */
  private addStylesheets(): void {
    const root = this.getRootNode();
    const target = root instanceof ShadowRoot ? root : document.head;
    for (const [name, css] of this.renderers.stylesheets) {
      const have = [...target.querySelectorAll("style[data-hy-vocabulary]")].some((el) => el.getAttribute("data-hy-vocabulary") === name);
      if (have) continue;
      const el = document.createElement("style");
      el.setAttribute("data-hy-vocabulary", name);
      el.textContent = css;
      target.append(el);
    }
  }

  protected override willUpdate(changed: PropertyValues<this>): void {
    // Removing an open dialog loses its native focus restoration. Close it
    // while the invoking control is still connected, after navigation has
    // accepted dismissal (including any unsaved-draft guard).
    if (this.nav?.current?.intent !== "task") {
      this.querySelector<HTMLDialogElement>(":scope > .hy-app > main > dialog.hy-task[open]")?.close();
    }
    if (changed.has("renderers")) this.addStylesheets();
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
    this.leave = null;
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
    for (const v of this.regionViews.values()) {
      v.watch?.abort();
      this.hold(v);
    }
    this.regionViews.clear();
    this.closeMenu();
    this.heldMenu = null;
    this.activeArea = undefined;
    this.initialScreen = undefined;
    this.areas.clear();
    this.followed = false;
    this.anchor = null;
    this.reported.clear();
    this.dirtyForms.clear();
    if (this.progressTimer) clearTimeout(this.progressTimer);
    this.progressTimer = null;
    this.progress = false;
    this.lastBase = null;
    this.lastTask = null;
    this.currentKey = undefined;
    this.taskTrigger = null;
    this.closePalette();
    this.shortcuts = false;
    this.presenting = null;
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
    // The host's lang is read before the shell's replaces the attribute.
    this.hostLang ??= this.getAttribute("lang") ?? "";
    const boot = { ...startLocale(this.hostLang, document.documentElement.lang, navigator.language), timeZone: usableTimeZone(this.timeZone) };
    this.applyLocale(boot);
    let base: string;
    try {
      base = checkBase(this.server, this.allowInsecure);
    } catch {
      this.failure = msg("serverHttps");
      this.requestUpdate();
      return;
    }
    const fetchFn = boundedFetch(this.fetch);
    const caps = [...this.renderers.caps, MANY_CAP];
    if (this.files !== null) caps.push(UPLOAD_CAP);
    const client = new HalyardClient({ base, caps, fetch: fetchFn, token: () => this.token });
    this.client = client;
    // Downloads may be larger than a page, so they have no body cap; they still follow no redirect.
    const auth = (): Record<string, string> => (this.token ? { Authorization: `Bearer ${this.token}` } : {});
    this.transport =
      this.files === null ? null : (this.files ?? fileTransport(base, boundedFetch(this.fetch, Infinity), (file, signal) => client.upload(file, file.name, signal), auth));
    this.queue = new SubmitQueue(client);
    this.tracker = new RegionTracker(this.queue, this.sessionOptions(), (r) => this.renderers.regionOptions(r.type)?.pages ?? 1);
    this.failure = null;
    this.requestUpdate();
    let shell: Shell;
    try {
      shell = await client.shell();
    } catch {
      if (gen !== this.generation) return;
      this.failure = msg("cannotReach");
      this.requestUpdate();
      return;
    }
    if (gen !== this.generation) return;
    this.shell = shell;
    // A shell without a usable lang or zone keeps the starting one (spec 10).
    const fromShell = localeOf(shell);
    this.applyLocale({ ...(shell.lang ? fromShell : boot), timeZone: fromShell.timeZone ?? boot.timeZone });
    const nav = new Navigator(this.routing);
    this.nav = nav;
    this.unsubscribe = nav.subscribe(() => this.sync());
    // The shell's menu loads together with the first screen; that screen's page may name another (spec 10.6).
    this.reportMenu("shell", menuPathProblems(shell));
    this.syncMenu(menuOf(shell, null));
    nav.start(shell.home ?? "/");
  }

  /** Writes in l, and marks the element with its language or else the host's. */
  private applyLocale(l: Locale): void {
    setLocale(l);
    const lang = l.locale ?? this.hostLang;
    if (lang) this.setAttribute("lang", lang);
    else this.removeAttribute("lang");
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
    // A task covers the current screen without replacing its regions.
    const sig = nav.stack.map((e) => e.key).join(" ");
    if (sig !== this.stackSig) {
      this.stackSig = sig;
      // Responsive layouts can replace the original button while its task
      // is open. Remember the action within its original screen.
      if (nav.current?.intent === "task") {
        const button = document.activeElement?.closest<HTMLElement>("[data-hy-header-action]");
        const screen = button?.closest<HTMLElement>("[data-hy-screen]")?.dataset.hyScreen;
        const action = button?.dataset.hyHeaderAction;
        if (button && screen && action && this.contains(button) && screen === this.visible()[0])
          this.taskTrigger = { screen, action };
      }
      this.menuView = null;
      if (this.anchor?.key !== nav.stack.findLast(e => e.intent !== "task")?.key) this.sheet = null;
    }
    this.restartTransient(nav.stack);
    const keys = new Set(nav.stack.map((e) => e.key));
    // A pending create ends when its create entry, or its screen, leaves the stack (spec 6.5.2).
    for (const [opener, c] of this.creates) if (!keys.has(opener) || !keys.has(c.entry)) this.creates.delete(opener);
    let held: ScreenState | undefined;
    for (const [key, s] of this.screens) {
      if (keys.has(key)) continue;
      if (key === this.replacing && nav.current && !this.screens.has(nav.current.key)) {
        // The replaced screen stays on view until the new page arrives (spec 10.1).
        s.watch?.abort();
        s.watch = null;
        this.screens.delete(key);
        held = s.prev && !ready(s.ctx) ? s.prev : s;
        if (held !== s) this.drop(s);
        else if (s.prev) this.drop(s.prev);
        held.prev = undefined;
        continue;
      }
      // Its submits are still sent and answered; their outcome no longer moves the user (spec 7.3).
      s.watch?.abort();
      s.ctx.session.close();
      this.forget(s.ctx);
      this.screens.delete(key);
    }
    // A task keeps its underlying screen visible and watched. When that
    // screen becomes current again only a live stream can replace a fetch.
    const revealed = nav.current?.key !== this.currentKey ? nav.current?.key : undefined;
    this.currentKey = nav.current?.key;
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
      if (this.screens.has(e.key)) return;
      const s = this.newScreen(e, nav.restored);
      if (held && e === nav.current) {
        s.prev = held;
        s.view = held.view;
        s.ctx.adoptTyped(held.ctx);
        held = undefined;
      }
      this.screens.set(e.key, s);
    });
    if (held) this.drop(held);
    for (const [key, s] of this.screens) {
      if (!visible.has(key)) {
        s.watch?.abort();
        s.watch = null;
        continue;
      }
      if (s.watch) {
        if (key !== revealed || s.ctx.session.stream === "live") continue;
        s.watch.abort();
      }
      s.watch = new AbortController();
      void this.show(s, s.watch.signal);
    }
    this.requestUpdate();
  }

  private sessionOptions(): SessionOptions {
    // The toasts are a polite live region, so a notice shown there is also announced.
    return { types: this.renderers.catalog.propTypes, kinds: this.renderers.kinds, onNotice: (n) => this.notice(n, []) };
  }

  /** Drops the unsaved-edit marks of a screen that goes away: its forms go with it. */
  private forget(ctx: PageContext): void {
    for (const id of ctx.dirtyIds()) this.dirtyForms.delete(id);
  }

  private newScreen(e: Entry, shown: boolean): ScreenState {
    const session = new PageSession(this.queue!, e.path, this.sessionOptions());
    const s: ScreenState = { entry: e, ctx: new PageContext(e.key, session, this.renderers, this.host), watch: null, shown, view: e.key };
    session.subscribe(() => {
      if (s.prev && ready(s.ctx)) {
        this.drop(s.prev);
        s.prev = undefined;
      }
      this.requestUpdate();
    });
    return s;
  }

  /** Closes a screen that left the stack. */
  private drop(s: ScreenState): void {
    s.watch?.abort();
    s.ctx.session.close();
    this.forget(s.ctx);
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

  /** Opens path, a create entry of relation input id on screen from, as a task, and remembers it (spec 6.5.2). */
  private openCreate(from: string, id: string, path: string): void {
    const nav = this.nav;
    if (!nav?.isCurrent(from)) return;
    if (nav.apply({ to: path, intent: "task" }) !== true || !nav.current || nav.current.key === from) return;
    // One pending create per screen: a newer one replaces it.
    this.creates.set(from, { input: id, entry: nav.current.key });
  }

  /**
   * The pending create whose `choice` a stored outcome from screen from
   * may apply (spec 6.5.2): the innermost one whose create entry is from or
   * below it.
   */
  private createFor(from: string): { opener: string; input: string; entry: string } | null {
    const stack = this.nav?.stack ?? [];
    const at = stack.findIndex((e) => e.key === from);
    // A create page may open a create of its own: the innermost one wins.
    let best: { opener: string; input: string; entry: string } | null = null;
    let bestAt = -1;
    for (const [opener, c] of this.creates) {
      const i = stack.findIndex((e) => e.key === c.entry);
      if (i >= 0 && at >= i && i > bestAt) {
        best = { opener, ...c };
        bestAt = i;
      }
    }
    return best;
  }

  private navigate(n: Nav, from: string, warnings?: Problem[], choice?: Choice): void {
    const nav = this.nav;
    if (!nav) return;
    // The replaced screen on view speaks for the screen that replaces it.
    for (const s of this.screens.values()) if (s.prev?.ctx.key === from) from = s.entry.key;
    if (!nav.isCurrent(from)) return;
    const create = choice ? this.createFor(from) : null;
    this.replacing = n.intent === "replace" && n.dismiss !== true ? from : null;
    let res: ReturnType<Navigator["apply"]>;
    try {
      res = nav.apply(n);
    } finally {
      this.replacing = null;
    }
    // The create entry left and its opener is current again: the new item becomes the input's value (spec 6.5.2).
    if (create && choice && res === true && !nav.stack.some((e) => e.key === create.entry) && nav.isCurrent(create.opener)) {
      this.screens.get(create.opener)?.ctx.applyChoice(create.input, choice);
    }
    const cur = nav.current && this.screens.get(nav.current.key);
    if (!cur) return;
    // A reload that answers 403, 404 or 410 makes the page gone (spec 9).
    if (res === "reload") void cur.ctx.session.apply({ position: cur.ctx.session.confirmed?.position ?? "", reload: true }).catch(() => {});
    if (warnings?.length) {
      cur.ctx.carried = warnings;
      this.requestUpdate();
    }
  }

  private leaveRequest = 0;
  private leave: { action: Action; save: () => void; discard: () => void } | null = null;

  /** Offer only an explicit, unambiguous save. Re-check the navigation guard
   * after the decision so a new edit elsewhere is never silently discarded. */
  private mayLeave(contexts: PageContext[], retry: () => void, all = false): boolean {
    if (this.leave) return false;
    const token = ++this.leaveRequest;
    const keeping = contexts.filter((ctx) => ctx.keeping);
    if (keeping.length) {
      void Promise.all(keeping.map((ctx) => ctx.savedChanges())).then((ok) => {
        if (token === this.leaveRequest && ok.every(Boolean)) retry();
      });
      return false;
    }
    const dirty = contexts.flatMap((ctx) => [...ctx.forms.keys()]
      .filter((form) => this.dirtyForms.has(ctx.dirtyId(form)))
      .map((form) => ({ ctx, form })));
    if (dirty.some(({ ctx, form }) => ctx.forms.get(form)?.busy)) return false;
    const only = dirty.length === 1 && (!all || this.dirtyForms.size === 1) ? dirty[0] : undefined;
    if (only) {
      const { ctx, form } = only;
      const candidates = ctx.resolver?.formActions(form).filter((a) =>
        a.kind === "submit" && a.commit !== "change" && a.weight !== "danger" && a.props?.["halyard.saveBeforeLeave"] === true && !ctx.formActionHidden(a));
      const action = candidates?.length === 1 ? candidates[0] : undefined;
      if (action) {
        const nav = this.nav;
        const tracker = this.tracker;
        const current = () => this.nav === nav && this.tracker === tracker && ctx.isCurrent();
        this.leave = {
          action,
          save: () => {
            if (current()) ctx.performForm(action, form, null, false, () => { if (current()) retry(); });
          },
          discard: () => {
            if (!current()) return;
            ctx.clearTyped(form);
            retry();
          },
        };
        this.requestUpdate();
        return false;
      }
    }
    return !(all ? this.dirtyForms.size : dirty.length) || window.confirm(msg("discardChanges"));
  }

  private leaveDialog() {
    const pending = this.leave;
    if (!pending) return nothing;
    const choose = (run?: () => void): void => {
      if (this.leave !== pending) return;
      this.leave = null;
      this.requestUpdate();
      run?.();
    };
    return html`<dialog class="hy-dialog hy-leave" role="alertdialog" aria-label=${msg("saveChanges")} ${ref(openModal)}
        @cancel=${(e: Event) => { e.preventDefault(); choose(); }}>
      <h2>${msg("saveChanges")}</h2>
      <div class="hy-buttons">
        <button type="button" autofocus @click=${() => choose()}>${msg("cancel")}</button>
        <button type="button" @click=${() => choose(pending.discard)}>${msg("discard")}</button>
        <button type="button" class="hy-main" @click=${() => choose(pending.save)}>${t(pending.action.label)}</button>
      </div>
    </dialog>`;
  }

  /** Asks before work in a form with unsaved edits is lost. */
  private mayDiscard(retry: () => void): boolean {
    const contexts = [...this.screens.values(), ...this.regionViews.values()].map((v) => v.ctx);
    if (this.menu) contexts.push(this.menu.ctx);
    if (!this.mayLeave(contexts, retry, true)) return false;
    if (!this.dirtyForms.size) return true;
    this.dirtyForms.clear();
    for (const s of this.screens.values()) s.ctx.clearTyped();
    for (const v of this.regionViews.values()) v.ctx.clearTyped();
    this.menu?.ctx.clearTyped();
    return true;
  }

  /**
   * Asks before pages of region id at depth and above are dropped while
   * one of their forms has unsaved edits (spec 10.2.5). Without depth, every
   * page the region shows counts.
   */
  private mayDropRegion(id: string, depth: number, retry: () => void): boolean {
    const views = [...this.regionViews.values()].filter((v) => {
      if (v.id !== id) return false;
      const d = this.tracker?.depthOf(id, v.ctx.session);
      return d !== null && d !== undefined && d >= depth;
    });
    const dirty = views.filter((v) => v.ctx.dirtyIds().some((x) => this.dirtyForms.has(x)));
    if (!this.mayLeave(views.map((v) => v.ctx), retry)) return false;
    for (const v of dirty) this.forget(v.ctx);
    return true;
  }

  /** The opener of a page the user opens now with action id on the page at place, about block subject. */
  private opener(place: string, id: string, subject: string): Opener {
    const active = document.activeElement instanceof HTMLElement && document.activeElement !== document.body && this.contains(document.activeElement) ? document.activeElement : null;
    return { place, id, subject, el: this.activation?.el ?? active };
  }

  /**
   * Opens to in a region of the current screen (spec 10.2.3), from region
   * from (null for the screen) at depth in its stack. Returns false when
   * there is no such region. In an overlay region, an opener that pushed a
   * page still in its stack closes that page instead (toggle).
   */
  private openRegion(a: Action, to: string, from: string | null, depth?: number, opener?: Opener): boolean {
    const t = this.tracker;
    if (!t || !a.region || !t.get(a.region)) return false;
    const st = t.get(a.region)!;
    const overlay = this.renderers.regionOptions(st.region.type)?.placement === "overlay";
    if (overlay && opener) {
      const ops = this.openers.get(a.region) ?? [];
      const at = ops.findIndex((o, i) => i < st.stack.length && !!o && o.place === opener.place && o.id === opener.id && o.subject === opener.subject);
      if (at >= 0) {
        // The second click of a double click is not a new activation.
        if ((this.activation?.detail ?? 0) < 2) this.closeByUser(a.region, at);
        return true;
      }
    }
    // From the region, the pages above the page it comes from go. An update in place drops nothing: typing carries over (spec 10.1).
    let drop: number | null = -1;
    if (from === a.region) {
      const at = Math.min(depth ?? st.stack.length - 1, st.stack.length - 1);
      const page = at >= 0 ? st.stack[at] : st.region.path;
      drop = page && samePage(page, to) ? null : at + 1;
    }
    if (validPath(to) && st.shown !== to && drop !== null && !this.mayDropRegion(a.region, drop, () => this.openRegion(a, to, from, depth, opener))) return true;
    if (this.inArea(a.region)) {
      this.activeArea = a.region;
      this.requestUpdate();
    }
    t.open({ ...a, to }, from, depth);
    // An update in place keeps the opener of the page.
    if ((overlay || this.inArea(a.region)) && drop !== null) {
      const top = t.get(a.region)!.stack.length - 1;
      const ops = (this.openers.get(a.region) ?? []).slice(0, Math.max(top, 0));
      if (top >= 0) ops[top] = opener ?? null;
      this.openers.set(a.region, ops);
    }
    // In a narrow window, a page the user opens in a region drawn as a sheet shows the sheet.
    if (!this.inArea(a.region) && this.narrow && this.narrowForm(st.region.type) === "sheet" && !overlay && !this.sheet) {
      const back = this.activation?.el ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
      this.openSheet(a.region, back);
    }
    this.syncRegions();
    return true;
  }

  /** Updates the page session shows in region id in place with to (spec 10.2.3). False when to is not the same page. */
  private regionInPlace(id: string, session: PageSession, to: string): boolean {
    const t = this.tracker;
    const depth = t?.depthOf(id, session);
    if (!t || depth === null || depth === undefined) return false;
    const st = t.get(id)!;
    const page = depth >= 0 ? st.stack[depth] : st.region.path;
    if (!page || !validPath(to) || !samePage(page, to)) return false;
    t.inPlace(id, to, depth);
    this.syncRegions();
    return true;
  }

  /** Closes the top page of region id's stack, after asking when it has unsaved edits. */
  private closeRegionTop(id: string): void {
    const n = this.tracker?.get(id)?.stack.length ?? 0;
    if (n) this.closeRegionAt(id, n - 1);
  }

  /** Closes the page at depth in region id's stack and the pages above it, after asking when they have unsaved edits. */
  private closeRegionAt(id: string, depth: number): void {
    const n = this.tracker?.get(id)?.stack.length ?? 0;
    if (depth < 0 || depth >= n || !this.mayDropRegion(id, depth, () => this.closeByUser(id, depth))) return;
    this.tracker!.closeFrom(id, depth);
    this.syncRegions();
  }

  /** Applies navigation n from the page session shows in region id (spec 10.2.5). */
  private regionNav(id: string, session: PageSession, n: Nav): void {
    const st = this.tracker?.get(id);
    const nav = this.nav;
    const depth = this.tracker?.depthOf(id, session);
    if (!st || depth === null || depth === undefined || !nav) return;
    const rule = this.renderers.regionOptions(st.region.type)?.rule;
    const res = regionNavigate(rule, nav.stack, n);
    if (n.to && !validPath(n.to)) return;
    const close = res.close && depth >= 0;
    if (close && !n.to && !this.mayDropRegion(id, depth, () => this.regionNav(id, session, n))) return;
    // A form outcome can replace the query of its own region page.
    if (n.to && !n.dismiss && n.intent === "replace" && this.regionInPlace(id, session, n.to)) return;
    if (n.to && (close || n.intent !== "task") && !this.mayDiscard(() => this.regionNav(id, session, n))) return;
    if (close) this.tracker!.closeFrom(id, depth);
    if (n.to) {
      if (rule === "push" || n.intent === "task") nav.apply(n.intent ? { to: n.to, intent: n.intent } : { to: n.to });
      else nav.reset(n.to);
    }
    this.syncRegions();
  }

  /** A region page is not a stack entry: it sends no stack, and its navigation follows the region type (spec 10.2.5). */
  private regionHost(id: string, session: PageSession): ScreenHost {
    const shown = (): boolean => (this.tracker?.depthOf(id, session) ?? null) !== null;
    return this.withFiles({
      ...this.services,
      navigate: (n) => this.regionNav(id, session, n),
      // An outcome moves the user only while its page is still shown in the region.
      isCurrent: shown,
      stackFor: () => [],
      openRegion: (a, to, _from, subject) => shown() && this.openRegion(a, to, id, this.tracker!.depthOf(id, session)!, subject === null ? undefined : this.opener(`${id}#${String(this.tracker!.depthOf(id, session))}`, a.id, subject)),
      inPlace: (to) => shown() && this.regionInPlace(id, session, to),
    });
  }

  /**
   * Opens to, the filled `to` of action a on the menu page, in a region of
   * the current screen (spec 10.6, choosing an entry). Returns false when
   * the screen has no such region or a task is on top: the path then opens
   * as a screen. Choosing the page a region already shows fetches it again;
   * in an overlay region the toggle rule closes it instead.
   */
  private menuRegion(a: Action, to: string, subject: string | null): boolean {
    const t = this.tracker;
    const st = a.region ? t?.get(a.region) : undefined;
    if (!t || !st || this.nav?.current?.intent === "task" || !validPath(to)) return false;
    const overlay = this.renderers.regionOptions(st.region.type)?.placement === "overlay";
    if (!overlay && st.stack.length === 1 && st.shown === to) {
      const v = this.regionViews.get(regionKey(a.region!));
      if (v && !v.ctx.session.gone) void v.ctx.session.load().catch(() => {});
      return true;
    }
    return this.openRegion(a, to, null, undefined, subject === null ? undefined : this.opener(MENU_KEY, a.id, subject));
  }

  /** Applies navigation n from the menu page (spec 10.6): a task opens over the current screen, any other `to` resets the stack. */
  private menuNav(n: Nav): void {
    const nav = this.nav;
    // A dismiss from the menu page closes nothing.
    if (!nav || !n.to || !validPath(n.to)) return;
    if (n.intent === "task") nav.apply({ to: n.to, intent: "task" });
    else this.resetTo(this.navigationTools?.menu(n.to) ?? n.to);
  }

  /** Opens menu entry e, as from the menu, a key or any other control that offers it (spec 10.6, choosing an entry). */
  private chooseEntry(e: MenuEntry): void {
    // An entry that leads to the menu page itself with another query updates the menu in place first.
    if (this.menuInPlace(e.path)) return;
    if (e.action.region && this.menuRegion(e.action, e.path, e.id)) return;
    this.menuNav(e.action.intent === "task" ? { to: e.path, intent: "task" } : { to: e.path });
  }

  /** The menu page is not a stack entry: it sends no stack, and its navigation resets the screen stack (spec 10.6). */
  private menuHost(session: PageSession): ScreenHost {
    const shown = (): boolean => this.menu?.ctx.session === session;
    return this.withFiles({
      ...this.services,
      navigate: (n) => shown() && this.menuNav(n),
      isCurrent: shown,
      stackFor: () => [],
      // An update in place of the menu page comes before choosing an entry.
      openRegion: (a, to, _from, subject) => shown() && (this.menuInPlace(to) || this.menuRegion(a, to, subject)),
      inPlace: (to) => shown() && this.menuInPlace(to),
    });
  }

  /**
   * Shows the menu page at path, the menu of the current screen (spec
   * 10.6). The same path keeps the page and its stream; another path, or
   * null, closes it. The page shown stays on view until the new one arrives.
   */
  private syncMenu(path: string | null): void {
    if (!this.queue) return;
    if ((this.menu?.base ?? null) !== path) {
      const old = this.menu;
      this.closeMenu();
      if (old?.ctx.session.page && !old.ctx.session.gone) this.heldMenu = old;
      if (path) this.menu = this.newMenu(path, path);
      else this.heldMenu = null;
      // Another menu means another place: its home is where the user landed (narrow tabs).
      this.placeHome = !path || path === menuOf(this.shell, null) ? null : (this.nav?.stack[0]?.path ?? null);
      this.requestUpdate();
    }
    this.watchMenu();
  }

  private newMenu(base: string, path: string): MenuView {
    const session = new PageSession(this.queue!, path, this.sessionOptions());
    const v: MenuView = { base, ctx: new PageContext(MENU_KEY, session, this.renderers, this.menuHost(session)), watch: null };
    // The app draws the lens's head at the head of the menu (spec 10.6, 20.4).
    v.ctx.menuHead = true;
    session.subscribe(() => {
      if (this.menu === v && this.heldMenu && ready(v.ctx)) this.heldMenu = null;
      this.requestUpdate();
    });
    return v;
  }

  /** Closes the menu page and its stream. */
  private closeMenu(): void {
    const v = this.menu;
    if (!v) return;
    v.watch?.abort();
    v.ctx.session.close();
    this.forget(v.ctx);
    this.menu = null;
  }

  /** Opens the stream of the menu page, unless it is open or the document is hidden. */
  private watchMenu(): void {
    const v = this.menu;
    if (!v || v.watch || document.visibilityState === "hidden") return;
    const watch = new AbortController();
    v.watch = watch;
    void this.watchView(v, watch.signal);
  }

  /** Updates the menu page in place with to, the same page with another query (spec 10.6). It lasts until the screen's menu changes. */
  private menuInPlace(to: string): boolean {
    const v = this.menu;
    if (!v || !validPath(to) || !samePage(v.ctx.session.path, to)) return false;
    v.watch?.abort();
    v.ctx.session.close();
    const next = this.newMenu(v.base, to);
    next.ctx.adoptTyped(v.ctx);
    // The page shown stays on view, without a blank, until the new one arrives (spec 10.1).
    if (v.ctx.session.page) this.heldMenu = v;
    this.menu = next;
    this.watchMenu();
    this.requestUpdate();
    return true;
  }

  /** Loads a failed menu page again, with a new session (spec 10.6). */
  private retryMenu(): void {
    const v = this.menu;
    if (!v) return;
    v.watch?.abort();
    v.ctx.session.close();
    this.menu = this.newMenu(v.base, v.ctx.session.path);
    this.watchMenu();
    this.requestUpdate();
  }

  /** Reports what is wrong with a `menu` path or a menu page to developers, once per source and problem (spec 10.6). */
  private reportMenu(source: string, problems: readonly string[]): void {
    for (const p of problems) {
      const k = `menu ${source} ${p}`;
      if (this.reported.has(k)) continue;
      this.reported.add(k);
      console.warn(`halyard: ${source}: ${p}`);
    }
  }

  /** The entries of the menu page shown, in block order (spec 10.6). */
  private menuEntries(): MenuEntry[] {
    const r = this.menu?.ctx.session.page ? this.menu.ctx.resolver : null;
    return r ? menuEntries(r) : [];
  }

  /** Starts a new stack at path, as a menu entry does (spec 10.6). */
  private resetTo(path: string): void {
    if (!this.nav || !validPath(path) || !this.mayDiscard(() => this.resetTo(path))) return;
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
    const state = document.visibilityState;
    // A repeated event changes nothing: streams open once per show.
    if (state === this.lastVisibility) return;
    this.lastVisibility = state;
    if (state === "hidden") {
      for (const s of this.screens.values()) {
        s.watch?.abort();
        s.watch = null;
      }
      for (const v of this.regionViews.values()) {
        v.watch?.abort();
        v.watch = null;
      }
      this.menu?.watch?.abort();
      if (this.menu) this.menu.watch = null;
    } else {
      this.sync();
      this.syncRegions();
      this.watchMenu();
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

  /**
   * Starts transient regions again when the last entry of stack that is not
   * a task becomes another entry (spec 10.2.4). An update in place keeps
   * them: its entry takes the place of the one it updates.
   */
  private restartTransient(stack: readonly Entry[]): void {
    const e = stack.findLast((x) => x.intent !== "task");
    const before = this.anchor;
    this.anchor = e ? { key: e.key, path: e.path } : null;
    if (!before || !e || e.key === before.key || !this.tracker) return;
    if (this.replacing === before.key && samePage(before.path, e.path)) return;
    const ids = this.tracker.regions.filter((st) => this.renderers.regionOptions(st.region.type)?.transient).map((st) => st.region.id);
    if (!ids.length) return;
    for (const id of ids) for (const v of this.regionViews.values()) if (v.id === id) this.forget(v.ctx);
    this.tracker.restart(ids);
    this.syncRegions();
  }

  /** Follows the regions of the current screen (spec 10.2.4). Only region types the client draws are kept. */
  private followRegions(page: Page | null): void {
    const t = this.tracker;
    if (!t) return;
    t.follow(page, this.shell, (r) => this.drawsRegion(r));
    if (page) this.followed = true;
    if (page && this.initialScreen !== this.visible()[0]) {
      this.initialScreen = this.visible()[0];
      this.bindAreas(page);
      if (this.areas.size) this.requestUpdate();
      for (const { r, area } of this.areas.values()) {
        if (!area.initialAction || r.depth) continue;
        const a = page.actions?.find((x) => x.id === area.initialAction);
        if (a?.kind === "open" && a.region === r.id && a.scope.level === "page" && a.to && validPath(a.to) && !a.to.includes("{")) {
          this.activeArea = r.id;
          t.open(a, null);
          break;
        }
      }
    }
    this.syncRegions();
  }

  private activeArea?: string;
  private initialScreen?: string;
  private readonly areas = new Map<string, { r: PaneRegion; area: Area }>();

  private inArea(id: string): boolean {
    return [...this.areas.values()].some((slot) => slot.r.id === id);
  }

  private bindAreas(page?: Page | null): void {
    this.areas.clear();
    if (!page) return;
    for (const r of this.paneRegions()) {
      const o = this.renderers.regionOptions(r.type);
      if (o?.placement !== "trailing" || !o.area) continue;
      const area = o.area(r.id, r.props);
      if (!area || !page.blocks.some((b) => b.id === area.block && b.type === area.type)) continue;
      if (this.areas.has(area.block)) {
        console.warn("halyard: two regions requested the same area block");
        continue;
      }
      this.areas.set(area.block, { r, area });
    }
  }

  private drawsRegion(r: Region): boolean {
    const o = this.renderers.regionOptions(r.type);
    // An overlay shows only what the user opened: an entry with a path is a server bug (spec 10.2.1).
    if (o && o.placement === "overlay" && r.path) {
      const k = `${r.id} ${r.type} path`;
      if (!this.reported.has(k)) {
        this.reported.add(k);
        console.warn(`halyard: region ${r.id} has an overlay type and a path; the client drops it`);
      }
      return false;
    }
    if (o) return true;
    // With caps in use, an unknown region type points to a server bug (spec 10.2.2).
    const k = `${r.id} ${r.type}`;
    if (!this.reported.has(k)) {
      this.reported.add(k);
      console.warn(`halyard: region ${r.id} has type ${r.type}, which the client does not draw`);
    }
    return false;
  }

  /** Gives each region page its context and stream, and closes the views of pages no longer shown (spec 10.2.4). */
  private syncRegions(): void {
    const t = this.tracker;
    if (!t) return;
    let changed = false;
    const live = new Set<string>();
    for (const st of t.regions) {
      const id = st.region.id;
      // An empty overlay keeps no page, so opening it again does not show the last one.
      if (!st.session && this.renderers.regionOptions(st.region.type)?.placement === "overlay") {
        this.heldRegions.delete(regionKey(id));
        this.heldRegions.delete(regionKey(id, true));
      }
      for (const [older, session] of [[false, st.session], [true, st.older?.session ?? null]] as const) {
        if (!session) continue;
        const key = regionKey(id, older);
        live.add(key);
        let v = this.regionViews.get(key);
        // An update in place keeps what the user typed (spec 10.1).
        let typed: PageContext | null = null;
        if (v && v.ctx.session !== session) {
          v.watch?.abort();
          if (samePage(v.ctx.session.path, session.path)) typed = v.ctx;
          else this.forget(v.ctx);
          this.hold(v);
          v = undefined;
        }
        if (!v) {
          session.subscribe(() => {
            // A gone region page leaves the region stack (spec 10.2.6).
            if (session.gone && (this.tracker?.depthOf(id, session) ?? null) !== null) {
              this.tracker!.gone(id, session);
              this.syncRegions();
            }
            this.requestUpdate();
          });
          v = { id, type: st.region.type, older, ctx: new PageContext(key, session, this.renderers, this.regionHost(id, session)), watch: null };
          if (typed) v.ctx.adoptTyped(typed);
          this.regionViews.set(key, v);
          changed = true;
        }
        if (!v.watch && document.visibilityState !== "hidden") {
          const watch = new AbortController();
          v.watch = watch;
          void this.watchView(v, watch.signal);
          changed = true;
        }
      }
    }
    for (const [key, v] of this.regionViews) {
      if (live.has(key)) continue;
      v.watch?.abort();
      this.forget(v.ctx);
      this.regionViews.delete(key);
      changed = true;
    }
    if (this.followed) {
      const ids = new Set(t.regions.map((st) => st.region.id));
      for (const [key, v] of this.heldRegions) if (!ids.has(v.id)) this.heldRegions.delete(key);
    }
    if (changed) this.requestUpdate();
  }

  /** Fetches each static region page and the menu page again after a stored outcome: no stream shows the write. It stays on view meanwhile (spec 10.2.5). */
  private reloadStaticRegions(): void {
    for (const v of [...this.regionViews.values(), ...(this.menu ? [this.menu] : [])]) {
      const session = v.ctx.session;
      if (session.isStatic && !session.gone) void session.load().catch(() => {});
    }
  }

  /** Keeps the page view v shows, so its region shows it until a new page arrives (spec 10.2.4). */
  private hold(v: RegionView): void {
    if (v.ctx.session.page && !v.ctx.session.gone) this.heldRegions.set(regionKey(v.id, v.older), v);
  }

  /** Watches a region page or the menu page. A stream opened before fetches the page again first (spec 10.2.4). */
  private async watchView(v: { ctx: PageContext; opened?: boolean }, signal: AbortSignal): Promise<void> {
    const session = v.ctx.session;
    const again = v.opened === true;
    v.opened = true;
    // A failed fetch keeps the page: the stream answers a refusal again and marks the page gone.
    if (again) await session.load(signal).catch(() => {});
    if (signal.aborted) return;
    await session.watch(signal).catch(() => {});
  }

  /** The regions to draw: the tracker's once it follows a page, before that the shell's and the held ones. */
  private paneRegions(): PaneRegion[] {
    if (this.followed || !this.shell) {
      return (this.tracker?.regions ?? []).map((st) => ({
        id: st.region.id,
        type: st.region.type,
        props: st.region.props,
        depth: st.stack.length,
        shown: st.shown,
        older: st.older?.path ?? null,
      }));
    }
    const out: PaneRegion[] = regionsOf(null, this.shell)
      .filter((r) => this.renderers.regionOptions(r.type))
      .map((r) => ({ id: r.id, type: r.type, props: r.props, depth: 0, shown: r.path ?? null, older: null }));
    for (const v of this.heldRegions.values()) {
      if (v.older || out.some((r) => r.id === v.id)) continue;
      out.push({ id: v.id, type: v.type, depth: 0, shown: v.ctx.session.path, older: null });
    }
    return out;
  }

  /**
   * The context whose page region r shows, the top one or with older the
   * one below it: its own once loaded, else the held page of the same page
   * while a new query of it loads (spec 10.1, updates in place).
   */
  private paneContext(r: PaneRegion, older = false): PageContext | null {
    const key = regionKey(r.id, older);
    const path = older ? r.older : r.shown;
    const v = this.regionViews.get(key);
    if (v && v.ctx.session.page && !v.ctx.session.gone) {
      this.heldRegions.delete(key);
      return v.ctx;
    }
    const held = this.heldRegions.get(key);
    if (held && (!this.followed || (path !== null && samePage(held.ctx.session.path, path)))) return held.ctx;
    // While a page the user opened in the region loads, the region keeps the page it showed (10.2.4).
    if (held && !older && r.depth > 0) return held.ctx;
    return null;
  }

  /**
   * The regions with placement, in display order, with the page each shows.
   * A leading region without a page yet is drawn as an empty frame; a
   * trailing or overlay one is left out, and an overlay shows only what the
   * user opened in it.
   */
  private placed(placement: RegionPlacement): { r: PaneRegion; ctx: PageContext | null }[] {
    const out: { r: PaneRegion; ctx: PageContext | null }[] = [];
    for (const r of this.paneRegions()) {
      if (this.renderers.regionOptions(r.type)?.placement !== placement || this.inArea(r.id)) continue;
      if (placement === "overlay" && !r.depth) continue;
      const ctx = this.paneContext(r);
      if (!ctx && placement !== "leading") continue;
      out.push({ r, ctx });
    }
    return out;
  }

  /**
   * One region with the pages it shows, each with a close control when it
   * is in the region stack (spec 10.2.3). A region type that shows 2 pages
   * draws the older one first.
   */
  private regionPane(r: PaneRegion, ctx: PageContext | null): TemplateResult {
    if (!ctx) {
      return html`<section class="hy-region hy-region-empty" data-hy-region=${r.id} data-hy-region-type=${r.type} aria-label=${msg("panel")} aria-busy="true"></section>`;
    }
    // A held top page that is now the older one is drawn alone until the new top page arrives.
    const older = r.older && !samePage(ctx.session.path, r.older) ? this.paneContext(r, true) : null;
    this.drawView(r.id, false, ctx);
    if (older) this.drawView(r.id, true, older);
    if (!older) {
      const title = ctx.session.page?.title ?? "";
      return html`<section class="hy-region" data-hy-region=${r.id} data-hy-region-type=${r.type} data-hy-screen=${regionKey(r.id)} aria-label=${title || msg("panel")} ?inert=${!this.liveView(r.id, false, ctx)}>
        ${this.regionPage(r, ctx, false, r.depth - 1)}
      </section>`;
    }
    return html`<section class="hy-region hy-region-pages" data-hy-region=${r.id} data-hy-region-type=${r.type} aria-label=${ctx.session.page?.title || msg("panel")}>
      <div class="hy-region-column" data-hy-screen=${regionKey(r.id, true)} aria-label=${older.session.page?.title || msg("panel")} ?inert=${!this.liveView(r.id, true, older)}>
        ${this.regionPage(r, older, true, r.depth - 2)}
      </div>
      <div class="hy-region-column" data-hy-screen=${regionKey(r.id)} aria-label=${ctx.session.page?.title || msg("panel")} ?inert=${!this.liveView(r.id, false, ctx)}>
        ${this.regionPage(r, ctx, false, r.depth - 1)}
      </div>
    </section>`;
  }

  private drawView(id: string, older: boolean, ctx: PageContext): void {
    const key = regionKey(id, older);
    this.drawn.set(key, { key, ctx, region: id, stale: this.regionViews.get(key)?.ctx !== ctx });
  }

  /**
   * Whether ctx is the live view of a region page, or held while a new query
   * of the same page loads, so focus and typing stay (spec 10.1).
   */
  private liveView(id: string, older: boolean, ctx: PageContext): boolean {
    const v = this.regionViews.get(regionKey(id, older));
    return v?.ctx === ctx || (!!v && samePage(v.ctx.session.path, ctx.session.path));
  }

  /** Follow the current page's block order and permissions. Replay the
   * offered action so leaving a dirty region uses the usual guard. */
  private adjacentRows(r: PaneRegion): TemplateResult | typeof nothing {
    const source = r.depth > 1 ? this.regionViews.get(regionKey(r.id, true))?.ctx : this.keyScreen()?.ctx;
    const resolver = source?.resolver;
    if (!source || !resolver || !r.shown || !r.depth) return nothing;
    const rows = new Map<string, () => void>();
    for (const block of resolver.page.blocks) {
      if (source.inputPresentation(block.id) === "hidden") continue;
      for (const a of source.blockActions(block.id)) {
        if (a.kind !== "open" || a.region !== r.id || a.form || a.confirm || a.intent === "task") continue;
        const path = resolver.fill(a, block.id);
        if (path && !rows.has(path)) rows.set(path, () => source.perform(a, block.id));
      }
    }
    const paths = [...rows.keys()];
    const at = paths.indexOf(r.shown);
    if (at < 0 || paths.length < 2) return nothing;
    const step = (delta: number, label: string) => {
      const go = rows.get(paths[at + delta] ?? "");
      return html`<button type="button" class="hy-icon-button" ?disabled=${!go} title=${label} aria-label=${label}
        @click=${go ?? nothing}><svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none"
        stroke="currentColor"><path d=${delta > 0 ? "M3 6l5 5 5-5" : "M3 10l5-5 5 5"} /></svg></button>`;
    };
    return html`<div class="hy-adjacent">${step(1, msg("next"))}${step(-1, msg("previous"))}</div>`;
  }

  /** A region page with its header and close control when it is at depth in the region stack. */
  private regionPage(r: PaneRegion, ctx: PageContext, older: boolean, depth: number): TemplateResult {
    const title = ctx.session.page?.title ?? "";
    const options = this.renderers.regionOptions(r.type);
    const tools = options?.placement === "trailing" && !this.inArea(r.id) && (options.tools || options.adjacent);
    const close = html`<button type="button" class="hy-icon-button hy-close" aria-label=${msg("close")} @click=${() => this.closeByUser(r.id, depth)}>✕</button>`;
    return html`${depth >= 0
        ? html`${tools ? html`<div class="hy-region-tools">
              ${options.adjacent ? this.adjacentRows(r) : nothing}
              ${ctx.session.page ? options.tools?.(ctx.session.page, hostFor(ctx)) : nothing}
              ${close}
            </div>` : nothing}
            <header class="hy-region-header">
              <span class="hy-heading"><span class="hy-region-title">${t(title)}</span>${factsView(ctx)}</span>
              ${!older && options?.placement === "overlay" && options.adjacent ? this.adjacentRows(r) : nothing}
              ${options?.placement === "overlay" && ctx.session.page ? options.tools?.(ctx.session.page, hostFor(ctx)) : nothing}
              ${tools ? nothing : close}
            </header>`
        : nothing}
      ${keyed(
        regionKey(r.id, older) + ctx.session.path.split("?")[0],
        // A region with no page yet shows an empty frame (spec 10.2.4).
        html`<div class="hy-region-page" aria-busy=${ready(ctx) ? nothing : "true"}>${ready(ctx) ? pageBody(ctx) : nothing}</div>`,
      )}`;
  }

  /** Shows the progress bar when a page or submit takes longer than {@link PROGRESS_MS}. */
  private trackProgress(waiting: boolean, delay = PROGRESS_MS): void {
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
    }, delay);
  }

  protected override updated(): void {
    if (this.taskTrigger && this.nav?.current?.intent !== "task") {
      const { screen, action } = this.taskTrigger;
      this.taskTrigger = null;
      if (screen === this.nav?.current?.key && document.activeElement === document.body) {
        this.querySelector<HTMLElement>(
          `[data-hy-screen="${CSS.escape(screen)}"] [data-hy-header-action="${CSS.escape(action)}"]`,
        )?.focus({ preventScroll: true });
      }
    }
    // A sheet whose region has no page any more, such as after its close control, is closed.
    if (this.sheet && !this.sheetRegion(this.sheet.id)) this.closeSheet();
    // Presenting ends when its screen is left, or no longer draws the deck: gone, refused or a failed lens.
    const shown = this.presenting;
    if (shown && (this.visible()[0] !== shown || !this.querySelector(`[data-hy-screen="${CSS.escape(shown)}"] .hy-deck`))) this.stopPresenting();
    const cur = this.nav?.current;
    const s = cur && this.screens.get(cur.key);
    if (!s) {
      // The app itself is loading.
      this.trackProgress(!!this.client && !this.failure);
      return;
    }
    const loading = !s.ctx.session.page && !s.ctx.session.gone;
    const sending = s.ctx.sending > 0 || [...this.regionViews.values()].some((v) => v.ctx.sending > 0);
    this.trackProgress(loading || sending, loading ? PROGRESS_MS : SUBMIT_PROGRESS_MS);
    // A modal task often declares no regions. Keep the screen underneath
    // in charge of its menu, areas and open inspector for the task's lifetime.
    const under = this.screens.get(this.visible()[0] ?? "");
    if (under?.ctx.session.page) this.followRegions(under.ctx.session.page);
    if (under?.ctx.session.page && !under.ctx.session.gone) {
      this.reportMenu(`page ${under.ctx.session.page.path}`, menuPathProblems(under.ctx.session.page));
      this.syncMenu(menuOf(this.shell, under.ctx.session.page));
      if (s === under) this.syncNavigation(under.ctx.session.page);
    }
    // A menu page is checked once per position it arrives at.
    const mp = this.menu?.ctx.session.page;
    const checked = mp ? `${mp.path} ${mp.position}` : null;
    if (mp && checked !== this.menuChecked && this.menu?.ctx.resolver) {
      this.menuChecked = checked;
      this.reportMenu(`menu page ${mp.path}`, menuProblems(this.menu.ctx.resolver));
    }
    if (this.menu) this.applyFocus(this.menu.ctx, MENU_KEY);
    if (this.routing !== "memory" && s.ctx.session.page) {
      document.title = this.shell ? `${s.ctx.session.page.title} – ${this.shell.title}` : s.ctx.session.page.title;
    }
    // Reset only after navigation succeeds. A cancelled guard or a
    // refresh of the current item must preserve its reading position.
    const pane = this.querySelector<HTMLElement>(".hy-regions-trailing");
    const id = pane?.querySelector<HTMLElement>("[data-hy-region]")?.dataset.hyRegion;
    const path = id ? this.regionViews.get(regionKey(id))?.ctx.session.page?.path : undefined;
    if (pane && path && (!this.trailingPath || !samePage(path, this.trailingPath))) pane.scrollTop = 0;
    if (!pane || path) this.trailingPath = path;
    for (const v of this.regionViews.values()) this.applyFocus(v.ctx, regionKey(v.id));
    const focus = s.ctx.session.focus;
    // While a submit waits, its navigation may still drop the focus (spec 10.1).
    if (!focus || s.ctx.sending > 0) return;
    s.ctx.session.takeFocus();
    s.ctx.highlighted = focus;
    // A deck switches to the step that holds the focus.
    s.ctx.deck.id = focus;
    setTimeout(() => {
      if (s.ctx.highlighted === focus) {
        s.ctx.highlighted = null;
        this.requestUpdate();
      }
    }, 1500);
    this.requestUpdate();
    void this.itemOf(cur.key, s.ctx, focus).then((el) => {
      el?.scrollIntoView?.({ block: "center", behavior: globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    });
  }

  /** Selects and shows a region page's `focus` (spec 10.2.5). */
  private applyFocus(ctx: PageContext | undefined, key: string): void {
    const focus = ctx?.session.focus;
    if (!ctx || !focus || ctx.sending > 0) return;
    ctx.session.takeFocus();
    ctx.highlighted = focus;
    void this.itemOf(key, ctx, focus).then((el) => el?.scrollIntoView?.({ block: "nearest" }));
    setTimeout(() => {
      if (ctx.highlighted === focus) {
        ctx.highlighted = null;
        this.requestUpdate();
      }
    }, 1500);
    this.requestUpdate();
  }

  /** Where regions of type go in a narrow window: the region type says, else `menu` for leading and `sheet` for the rest. */
  private narrowForm(type: string): RegionOptions["narrow"] {
    const o = this.renderers.regionOptions(type);
    return o?.narrow ?? (o?.placement === "leading" ? "menu" : "sheet");
  }

  /**
   * Switches between the wide and the narrow layout. Leaving the narrow
   * layout closes the menu view and any sheet; focus that was in them
   * moves to the current screen.
   */
  private setNarrow(on: boolean): void {
    if (on === this.narrow) return;
    this.narrow = on;
    if (!on && (this.menuView || this.sheet)) {
      const lost = this.querySelector(".hy-menu-view, .hy-sheet")?.contains(document.activeElement) ?? false;
      this.menuView = null;
      this.sheet = null;
      if (lost) void this.updateComplete.then(() => this.focusScreen());
    }
    this.requestUpdate();
  }

  /** Moves focus to the current screen. */
  private focusScreen(): void {
    const key = this.nav?.current?.key;
    const el = key ? this.querySelector<HTMLElement>(`[data-hy-screen="${CSS.escape(key)}"]`) : null;
    if (!el) return;
    if (!el.matches(FOCUSABLE)) el.setAttribute("tabindex", "-1");
    el.focus({ preventScroll: true });
  }

  /** Region id as a narrow window draws it as a sheet, while it has a page to show or one loading; else undefined. */
  private sheetRegion(id: string): { r: PaneRegion; ctx: PageContext | null; label: string } | undefined {
    const r = this.paneRegions().find((x) => x.id === id);
    if (!r || this.narrowForm(r.type) !== "sheet" || this.renderers.regionOptions(r.type)?.placement === "overlay" || (!r.depth && !r.shown)) return undefined;
    return { r, ctx: this.paneContext(r), label: this.sheetLabel(r, this.paneContext(r)) };
  }

  /** The name of the button that shows region r as a sheet, and of the sheet. */
  private sheetLabel(r: PaneRegion, ctx: PageContext | null): string {
    const own = this.renderers.regionOptions(r.type)?.sheetLabel?.(r.props);
    return (typeof own === "string" && own.trim()) || ctx?.session.page?.title || msg("panel");
  }

  /** The regions a narrow window draws as sheets behind a header button, each with the page it shows and the button's name. */
  private sheetRegions(): { r: PaneRegion; ctx: PageContext; label: string }[] {
    const out: { r: PaneRegion; ctx: PageContext; label: string }[] = [];
    for (const placement of ["leading", "trailing"] as const) {
      for (const { r, ctx } of this.placed(placement)) {
        if (!ctx || this.narrowForm(r.type) !== "sheet") continue;
        out.push({ r, ctx, label: this.sheetLabel(r, ctx) });
      }
    }
    return out;
  }

  /**
   * The menu view of a narrow window: the menu page, then the regions whose
   * narrow form is `menu`, then the app's footer. It shows in place of the
   * main area while the user has it open.
   */
  private menuViewPane(): TemplateResult | typeof nothing {
    if (!this.menuView) return nothing;
    const regions = (["leading", "trailing"] as const).flatMap((p) => this.placed(p).filter(({ r }) => this.narrowForm(r.type) === "menu"));
    const covered = !!this.sheet || this.placed("overlay").length > 0;
    const menu = this.menuPane();
    return html`<div class="hy-sidebar hy-menu-view" id="hy-menu-view" ?inert=${!!this.presenting || covered}>
      <div class=${menu.headed ? "hy-menu-view-header hy-head-over" : "hy-menu-view-header"}>
        ${this.shellTitle(menu.headed, true)}
        <button type="button" class="hy-icon-button hy-close" aria-label=${msg("close")} @click=${() => this.closeMenuView(true)}>✕</button>
      </div>
      ${menu.view}
      ${regions.map(({ r, ctx }) => this.regionPane(r, ctx))}
      ${this.footer ? html`<div class="hy-sidebar-footer">${this.footer()}</div>` : nothing}
    </div>`;
  }

  /** Shows the menu view of a narrow window, with focus on its header. */
  private openMenuView(): void {
    if (this.menuView || !this.menu) return;
    this.menuView = { scroll: globalThis.scrollY ?? 0 };
    this.requestUpdate();
    void this.updateComplete.then(() => {
      globalThis.scrollTo?.(0, 0);
      this.querySelector<HTMLElement>(".hy-menu-view .hy-shell-title")?.focus({ preventScroll: true });
    });
  }

  /** Closes the menu view. With back, as the user asked: the page scrolls back and focus returns to the control that opens the menu. */
  private closeMenuView(back: boolean): void {
    const v = this.menuView;
    if (!v) return;
    this.menuView = null;
    this.requestUpdate();
    if (!back) return;
    void this.updateComplete.then(() => {
      globalThis.scrollTo?.(0, v.scroll);
      this.querySelector<HTMLElement>(".hy-tabbar-menu, .hy-menu-button")?.focus({ preventScroll: true });
    });
  }

  /** Shows region id as a sheet; focus moves into it, and back gets it when it closes. */
  private openSheet(id: string, back: HTMLElement | null): void {
    this.sheet = { id, back };
    this.requestUpdate();
    void this.updateComplete.then(() => this.querySelector<HTMLElement>(`.hy-sheet[data-hy-sheet="${CSS.escape(id)}"]`)?.focus({ preventScroll: true }));
  }

  /** Closes the sheet; its region keeps its stack. Focus returns to the control that opened it, else its header button, else the screen. */
  private closeSheet(): void {
    const sh = this.sheet;
    if (!sh) return;
    this.sheet = null;
    this.requestUpdate();
    void this.updateComplete.then(() => {
      const usable = (el: HTMLElement | null | undefined): el is HTMLElement => !!el && el.isConnected && !el.closest("[inert],[hidden]");
      const to = usable(sh.back) ? sh.back : this.querySelector<HTMLElement>(`.hy-sheet-open[data-hy-for="${CSS.escape(sh.id)}"]`);
      if (usable(to)) to.focus({ preventScroll: true });
      else this.focusScreen();
    });
  }

  /** The home of the place the user is in (spec 10, on a phone). */
  private homePath(): string {
    return this.placeHome ?? this.shell?.home ?? "/";
  }

  /**
   * The tabs of a narrow window (spec 10, "On a phone"): Home, the main
   * entries, Menu and Search, with the key of the selected one. Null when
   * there would be only Home and Menu: then the header offers the menu.
   */
  private tabs(): { home: string; mains: MenuEntry[]; search: boolean; selected: string } | null {
    if (!this.narrow) return null;
    const entries = this.menuEntries();
    const home = this.homePath();
    // Home already reaches a main entry that leads to home.
    const mains = mainEntries(entries).filter((e) => e.path.split("?")[0] !== home.split("?")[0]);
    const search = !!searchPath(this.shell, "x");
    if (!mains.length && !search) return null;
    let selected = "";
    if (this.menuView) selected = "menu";
    else {
      const anchor = this.screens.get(this.visible()[0] ?? "")?.entry.path ?? "";
      const homeEntry: MenuEntry = { id: "", label: "", path: home, action: { id: "", kind: "open", label: "", scope: { level: "page" } } };
      const best = currentEntry([...entries, homeEntry], anchor);
      if (best && best.path.split("?")[0] === home.split("?")[0]) selected = "home";
      else if (best && mains.includes(best)) selected = `main:${best.id}`;
      else if (best) selected = "menu";
    }
    return { home, mains, search, selected };
  }

  /** The tab bar of a narrow window: a navigation landmark with real links for Home and the main entries. */
  private tabBar(tabs: { home: string; mains: MenuEntry[]; search: boolean; selected: string }, covered: boolean): TemplateResult {
    const plain = (e: MouseEvent): boolean => e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
    const link = (key: string, label: string | TemplateResult, icon: string, path: string, act: () => void): TemplateResult =>
      html`<a class="hy-tabbar-item" href=${this.nav?.href(path) ?? nothing} aria-current=${tabs.selected === key ? "page" : nothing}
        @click=${(e: MouseEvent) => {
          if (!plain(e)) return;
          e.preventDefault();
          act();
        }}>${tabIcon(icon)}<span class="hy-tabbar-label">${label}</span></a>`;
    return html`<nav class="hy-tabbar" aria-label=${msg("tabs")} ?inert=${covered || !!this.presenting}>
      ${link("home", msg("home"), ICONS.home, tabs.home, () => {
        this.closeMenuView(false);
        this.resetTo(tabs.home);
      })}
      ${tabs.mains.map((e) =>
        link(`main:${e.id}`, t(e.label), ICONS.entry, e.path, () => {
          this.closeMenuView(false);
          this.chooseEntry(e);
        }),
      )}
      ${this.menu
        ? html`<button type="button" class="hy-tabbar-item hy-tabbar-menu" aria-expanded=${this.menuView ? "true" : "false"}
            aria-current=${tabs.selected === "menu" ? "page" : nothing}
            @click=${() => (this.menuView ? this.closeMenuView(true) : this.openMenuView())}>${tabIcon(ICONS.menu)}<span class="hy-tabbar-label">${msg("menu")}</span></button>`
        : nothing}
      ${tabs.search
        ? html`<button type="button" class="hy-tabbar-item hy-tabbar-search" aria-haspopup="dialog" @click=${() => this.openPalette()}>${tabIcon(ICONS.search)}<span class="hy-tabbar-label">${msg("search")}</span></button>`
        : nothing}
    </nav>`;
  }

  /** Where a wide window draws the menu page in this draw. See {@link placeMenu}. */
  private placement: MenuPlacement = "side";

  /**
   * Decides where a wide window draws the menu page: where its lens asks
   * ({@link LensOptions.placement}), else in the sidebar. A narrow window
   * keeps its own layout. While a menu loads or after it fails, the
   * placement stays, so the layout does not jump. When the placement
   * changes with focus in the old menu, focus moves to the current screen.
   */
  private placeMenu(): void {
    let next: MenuPlacement = this.placement;
    const m = this.menuState();
    if (!m) next = "side";
    else if (!m.failed) {
      const page = m.ctx.session.page;
      const root = m.ctx.resolver?.root;
      if (page && root) next = this.renderers.menuPlacement(page, root);
    }
    if (next === this.placement) return;
    const lost = !this.narrow && !!this.querySelector(this.placement === "top" ? ".hy-appbar" : ".hy-sidebar")?.contains(document.activeElement);
    this.placement = next;
    if (lost) void this.updateComplete.then(() => this.focusScreen());
  }

  /**
   * The bar at the top of a wide window, for a menu page whose lens asks for
   * it (spec 10.6): the app's name or the lens's head, the menu page, then
   * the app's footer. Leading regions that hold a page show in a column
   * under it (spec 10.2). There is no hide control: the bar is one line.
   */
  private appBar(): TemplateResult {
    const leading = this.placed("leading").filter(({ ctx }) => ctx);
    const menu = this.menuPane();
    return html`<header class=${menu.headed ? "hy-appbar hy-head-over" : "hy-appbar"} ?inert=${!!this.presenting}>
        ${this.shellTitle(menu.headed, false)}
        ${menu.view}
        ${this.footer ? html`<div class="hy-appbar-end">${this.footer()}</div>` : nothing}
      </header>
      ${leading.length
        ? html`<div class="hy-regions-leading" ?inert=${!!this.presenting}>${leading.map(({ r, ctx }) => this.regionPane(r, ctx))}</div>`
        : nothing}`;
  }

  /** The sidebar: the menu page, then the leading regions (spec 10.2, 10.6). */
  private sidebar(): TemplateResult | typeof nothing {
    if (this.narrow) return this.menuViewPane();
    const leading = this.placed("leading");
    this.showForLeading(leading);
    const hidden = this.sidebarHidden;
    const menu = this.menuPane();
    // A hidden sidebar stays drawn, so its pages stay live; hidden keeps focus and screen readers out.
    return html`<div class="hy-sidebar" id="hy-sidebar" ?hidden=${hidden} ?inert=${!!this.presenting}>
      <div class=${menu.headed ? "hy-sidebar-head hy-head-over" : "hy-sidebar-head"}>
        ${this.shellTitle(menu.headed, false)}
        <button type="button" class="hy-icon-button hy-sidebar-toggle" aria-label=${msg("hideSidebar")} title=${`${msg("hideSidebar")} (${SIDEBAR_KEYS})`}
          aria-expanded="true" aria-controls="hy-sidebar" aria-keyshortcuts=${SIDEBAR_ARIA_KEYS} @click=${() => this.setSidebarHidden(true)}>${chromeIcon(ICONS.sidebar, "hy-sidebar-icon")}</button>
      </div>
      ${menu.view}
      ${leading.map(({ r, ctx }) => this.regionPane(r, ctx))}
      ${this.footer ? html`<div class="hy-sidebar-footer">${this.footer()}</div>` : nothing}
    </div>
    <div class="hy-sidebar-resize" role="separator" aria-orientation="vertical" aria-label=${msg("resizeSidebar")} ?hidden=${hidden} ?inert=${!!this.presenting}
      tabindex="0" aria-valuemin=${SIDEBAR_MIN} aria-valuemax=${SIDEBAR_MAX} aria-valuenow=${this.sidebarWidth ?? nothing}
      @pointerdown=${this.onResizeStart} @keydown=${this.onResizeKey} @dblclick=${() => this.setSidebarWidth(undefined)}></div>
    ${hidden
      ? html`<button type="button" class="hy-icon-button hy-sidebar-show" aria-label=${msg("showSidebar")} title=${`${msg("showSidebar")} (${SIDEBAR_KEYS})`}
          aria-expanded="false" aria-controls="hy-sidebar" aria-keyshortcuts=${SIDEBAR_ARIA_KEYS} ?inert=${!!this.presenting}
          ?data-hy-problem=${menu.failed} aria-description=${menu.failed ? msg("menuFailed") : nothing}
          @click=${() => this.setSidebarHidden(false)}>${chromeIcon(ICONS.sidebar, "hy-sidebar-icon")}</button>`
      : nothing}`;
  }

  /** The ids of the leading regions that held a page at the last draw; undefined before the first. */
  private leadingHeld: Set<string> | undefined;

  /** A hidden sidebar shows again when a leading region gets a page, so the page the user opened does not open out of sight. */
  private showForLeading(leading: { r: PaneRegion; ctx: PageContext | null }[]): void {
    const now = new Set(leading.filter(({ ctx }) => ctx).map(({ r }) => r.id));
    const before = this.leadingHeld;
    this.leadingHeld = now;
    if (!this.sidebarHidden || !before || [...now].every((id) => before.has(id))) return;
    queueMicrotask(() => this.setSidebarHidden(false, false));
  }

  /**
   * The app's name at the head of the menu. When the menu page's lens draws
   * its own head in its place, the name stays for screen readers only, so
   * the head never loses the app's own name. focus: the menu view moves
   * focus here when it opens.
   */
  private shellTitle(headed: boolean, focus: boolean): TemplateResult {
    const name = t(this.shell?.title);
    return html`<div class=${headed ? "hy-shell-title hy-visually-hidden" : "hy-shell-title"} tabindex=${focus ? "-1" : nothing}>${headed ? name : this.appTitle()}</div>`;
  }

  /** Whether the user hid the sidebar of a wide window. Their own state: remembered on this device. */
  private sidebarHidden = false;

  /** Hides or shows the sidebar and remembers it. With focus, as the user asked, focus moves to the button that undoes it. */
  private setSidebarHidden(on: boolean, focus = true): void {
    if (this.sidebarHidden === on) return;
    this.sidebarHidden = on;
    writeSidebarHidden(on);
    this.requestUpdate();
    if (!focus) return;
    void this.updateComplete.then(() => this.querySelector<HTMLElement>(on ? ".hy-sidebar-show" : ".hy-sidebar-toggle")?.focus({ preventScroll: true }));
  }

  /** The sidebar width in CSS pixels the user chose, or undefined for the stylesheet's width. */
  private sidebarWidth: number | undefined = undefined;

  private applySidebarWidth(w: number | undefined): void {
    this.sidebarWidth = w;
    if (w === undefined) this.style.removeProperty("--hy-sidebar");
    else this.style.setProperty("--hy-sidebar", `${w}px`);
  }

  /** Sets, clamps and remembers the sidebar width; undefined resets it. */
  private setSidebarWidth(w: number | undefined): void {
    const v = w === undefined ? undefined : clampSidebar(w);
    this.applySidebarWidth(v);
    writeSidebarWidth(v);
    this.requestUpdate();
  }

  private readonly onResizeStart = (e: PointerEvent): void => {
    if (e.button !== 0) return;
    e.preventDefault();
    const handle = e.currentTarget as HTMLElement;
    const left = this.querySelector(".hy-sidebar")?.getBoundingClientRect().left ?? 0;
    handle.setPointerCapture?.(e.pointerId);
    this.classList.add("hy-resizing");
    const move = (m: PointerEvent): void => this.applySidebarWidth(clampSidebar(m.clientX - left));
    const end = (): void => {
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("pointerup", end);
      handle.removeEventListener("pointercancel", end);
      this.classList.remove("hy-resizing");
      this.setSidebarWidth(this.sidebarWidth);
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("pointerup", end);
    handle.addEventListener("pointercancel", end);
  };

  private readonly onResizeKey = (e: KeyboardEvent): void => {
    const step = e.shiftKey ? 64 : 16;
    const now = this.sidebarWidth ?? this.querySelector(".hy-sidebar")?.getBoundingClientRect().width ?? 240;
    if (e.key === "ArrowLeft") this.setSidebarWidth(now - step);
    else if (e.key === "ArrowRight") this.setSidebarWidth(now + step);
    else if (e.key === "Home") this.setSidebarWidth(SIDEBAR_MIN);
    else if (e.key === "End") this.setSidebarWidth(SIDEBAR_MAX);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  /** The menu page to draw: the live one, or the one held on view while a new menu loads; failed when the new one is gone or cannot load. */
  private menuState(): { v: MenuView; ctx: PageContext; failed: boolean; held: boolean } | null {
    const v = this.menu;
    if (!v) return null;
    const s = v.ctx.session;
    const failed = !!s.gone || (!s.page && !!s.streamError);
    const held = !failed && !s.page && !!this.heldMenu;
    return { v, ctx: held ? this.heldMenu!.ctx : v.ctx, failed, held };
  }

  /**
   * The name of the app at the head of the menu, inside the decorations of
   * the menu page it shows (spec 20.4). A failed menu page shows the name alone.
   */
  private appTitle(): View {
    const title = t(this.shell?.title);
    const m = this.menuState();
    const page = m && !m.failed ? m.ctx.session.page : undefined;
    return m && page?.decor ? m.ctx.renderers.decorate(title, "page", "", page.decor, (p) => m.ctx.asset(p)) : title;
  }

  /**
   * The menu page as a navigation landmark (spec 10.6), drawn like a region
   * page. Its current entry is marked. A failed menu page shows the problem
   * with a way to try again; the page shown before stays while a new menu
   * loads. When its lens offers a head ({@link Host.menuHead}), the head
   * leads the landmark in place of the app's name, inside the page's
   * decorations; headed says so.
   */
  private menuPane(): { view: TemplateResult | typeof nothing; headed: boolean; failed: boolean } {
    const m = this.menuState();
    if (!m) return { view: nothing, headed: false, failed: false };
    const { v, ctx, failed, held } = m;
    const s = v.ctx.session;
    const page = ctx.session.page;
    const base = this.screens.get(this.visible()[0] ?? "")?.entry.path ?? "";
    ctx.menuPlacement = this.narrow ? "narrow" : this.placement;
    ctx.currentEntry = page && ctx.resolver ? (currentEntry(menuEntries(ctx.resolver), base)?.id ?? null) : null;
    this.drawn.set(MENU_KEY, { key: MENU_KEY, ctx, menu: true, stale: held });
    // The lens offers its head while it draws the body, so the body is drawn first.
    ctx.head = null;
    const body = !failed && ready(ctx) ? pageBody(ctx) : nothing;
    // Read back what pageBody set: the type checker cannot see it change.
    const head = !failed && page ? (ctx.head as MenuHead | null) : null;
    const title = head && page?.decor ? ctx.renderers.decorate(head.title, "page", "", page.decor, (p) => ctx.asset(p)) : head?.title;
    const view = html`<nav class="hy-region hy-menu-page" data-hy-menu data-hy-screen=${MENU_KEY} aria-label=${page?.title || msg("navigation")} ?inert=${held}>
      ${head ? html`<div class="hy-menu-page-head">${title}${head.after ?? nothing}</div>` : nothing}
      ${failed
        ? html`<div class="hy-unavailable" role="alert">
            <div class="hy-label">${s.gone ? msg("notAvailable") : msg("cannotLoad")}</div>
            ${s.gone?.detail ? html`<p>${t(s.gone.detail)}</p>` : nothing}
            <button type="button" @click=${() => this.retryMenu()}>${msg("tryAgain")}</button>
          </div>`
        : keyed(MENU_KEY + ctx.session.path.split("?")[0], html`<div class="hy-region-page" aria-busy=${ready(ctx) ? nothing : "true"}>${body}</div>`)}
    </nav>`;
    return { view, headed: !!head, failed };
  }

  /** The context of the screen that takes keys: the task on top, or the current screen. */
  private keyScreen(): ScreenState | undefined {
    const cur = this.nav?.current;
    return cur ? this.screens.get(cur.key) : undefined;
  }

  private present(key: string): void {
    if (!this.nav?.isCurrent(key) || this.screens.get(key)?.entry.intent === "task") return;
    this.presenting = key;
    this.requestUpdate();
  }

  private stopPresenting(): void {
    this.presenting = null;
    this.requestUpdate();
  }

  /**
   * Closes the top page of the last overlay region that holds a page, when
   * nothing else takes Escape first: a dialog, the palette or a bulk choice
   * where the key was pressed (spec 10.2.3). Focus moves as after any
   * close by the user. Returns whether it used the key.
   */
  private escapeOverlay(target: HTMLElement | null): boolean {
    if (this.palette || this.shortcuts || this.querySelector("dialog[open]")) return false;
    const at = target?.closest<HTMLElement>("[data-hy-screen]")?.getAttribute("data-hy-screen");
    const own = at ? (this.screens.get(at)?.ctx ?? [...this.regionViews.values()].find((v) => v.ctx.key === at)?.ctx) : this.keyScreen()?.ctx;
    if (own?.chosen.length || own?.targets || own?.confirming || own?.markChoice) return false;
    const last = this.placed("overlay").at(-1);
    if (!last) return false;
    this.closeByUser(last.r.id);
    return true;
  }

  /**
   * Watches presses and clicks in the capture phase (spec 10.2.3): an
   * outside click closes the top page of the last overlay region that holds
   * a page, and nothing under it gets the press, focus or click. Otherwise
   * it notes the control of a click or key, for the opener of a page.
   */
  private pointer(e: PointerEvent | MouseEvent | KeyboardEvent): void {
    if (e.type === "keydown" || (e.type === "click" && Date.now() >= this.swallowClick && !this.outside?.up)) {
      const target = e.target instanceof Element ? e.target : null;
      const control = e.type === "click" ? target?.closest<HTMLElement>(FOCUSABLE) ?? null : null;
      this.activation = { el: control, detail: e instanceof MouseEvent ? e.detail : 0 };
      const at = this.activation;
      setTimeout(() => {
        if (this.activation === at) this.activation = null;
      });
      return;
    }
    const m = e as MouseEvent;
    switch (e.type) {
      case "pointerdown":
        this.outside = this.outsidePress(m) ? { pointer: (e as PointerEvent).pointerId ?? 0, x: m.clientX, y: m.clientY, up: false } : null;
        break;
      case "pointercancel":
        this.outside = null;
        return;
      case "pointerup":
        if (!this.outside || this.outside.pointer !== ((e as PointerEvent).pointerId ?? 0)) return;
        // A drag is not a click: it moved more than a few pixels.
        if (!this.outsidePress(m) || Math.hypot(m.clientX - this.outside.x, m.clientY - this.outside.y) > DRAG_PX) {
          this.outside = null;
          return;
        }
        this.outside.up = true;
        this.swallowClick = Date.now() + 500;
        // It closes after the click went nowhere, so a question about a draft comes after the event.
        setTimeout(() => this.closeOutside());
        break;
      case "click":
        this.outside = null;
        this.swallowClick = 0;
        break;
    }
    if (!this.outside && e.type !== "click") return;
    e.preventDefault();
    e.stopPropagation();
  }

  /**
   * Whether press e counts toward an outside click (spec 10.2.3): the
   * primary button without a modifier key, on the screen an overlay region
   * that holds a page covers, outside every region and scroll bar, with no
   * dialog or palette open and nothing presented.
   */
  private outsidePress(e: MouseEvent): boolean {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return false;
    if (this.presenting || this.palette || this.shortcuts || this.querySelector("dialog[open]")) return false;
    const target = e.target instanceof Element ? e.target : null;
    const main = this.querySelector(":scope > .hy-app > .hy-main-area");
    if (!target || !main?.contains(target) || target.closest("details.hy-menu[open]")) return false;
    if (e.offsetX > target.clientWidth && target.clientWidth > 0) return false;
    if (e.offsetY > target.clientHeight && target.clientHeight > 0) return false;
    return this.placed("overlay").length > 0;
  }

  /** Ends an outside click: an open menu closes first; else the top page of the last overlay region that holds a page closes. */
  private closeOutside(): void {
    this.outside = null;
    const menus = this.querySelectorAll("details.hy-menu[open]");
    if (menus.length) {
      for (const d of menus) d.removeAttribute("open");
      return;
    }
    const last = this.placed("overlay").at(-1);
    if (last) this.closeByUser(last.r.id);
  }

  /**
   * Closes the page at depth of region id's stack (default the top) and the
   * pages above it, as the user asked, after asking about unsaved edits.
   * Focus then moves to the element that had focus when its opener was
   * activated, else to the opener's block, else to the page that remains in
   * the region, else to the current screen (spec 10.2.3).
   */
  private closeByUser(id: string, depth?: number): void {
    const n = this.tracker?.get(id)?.stack.length ?? 0;
    const d = depth ?? n - 1;
    if (d < 0 || d >= n) return;
    const op = this.openers.get(id)?.[d] ?? null;
    this.closeRegionAt(id, d);
    if ((this.tracker?.get(id)?.stack.length ?? 0) > d) return;
    void this.updateComplete.then(async () => {
      const before = document.activeElement;
      const root = op ? this.placeKey(op.place) : null;
      const usable = (el: HTMLElement | null | undefined): el is HTMLElement => !!el && el.isConnected && !el.closest("[inert],[hidden],.hy-leaving");
      let to: HTMLElement | null = null;
      if (usable(op?.el)) to = op.el;
      else if (op?.subject) {
        const view = root ? this.drawn.get(root) : undefined;
        const block = root && view ? await this.itemOf(root, view.ctx, op.subject) : null;
        // The user moved the focus while the view was drawing: leave it there.
        if (document.activeElement !== before && document.activeElement !== document.body) return;
        if (usable(block)) to = focusTarget(block) ?? block;
      }
      to ??= this.querySelector<HTMLElement>(`[data-hy-screen="${CSS.escape(regionKey(id))}"]`);
      to ??= this.nav?.current ? this.querySelector<HTMLElement>(`[data-hy-screen="${CSS.escape(this.nav.current.key)}"]`) : null;
      if (!to) return;
      if (!to.matches(FOCUSABLE)) to.setAttribute("tabindex", "-1");
      to.focus({ preventScroll: true });
    });
  }

  /** The `data-hy-screen` key of the view that shows the page at place of an {@link Opener} now, or null. */
  private placeKey(place: string): string | null {
    const hash = place.lastIndexOf("#");
    if (place === MENU_KEY) return this.menu ? MENU_KEY : null;
    if (hash < 0) return place && this.screens.has(place) ? place : null;
    const st = this.tracker?.get(place.slice(0, hash));
    const depth = Number(place.slice(hash + 1));
    if (!st) return null;
    if (st.stack.length - 1 === depth) return regionKey(st.region.id);
    if (st.older?.depth === depth) return regionKey(st.region.id, true);
    return null;
  }

  private key(e: KeyboardEvent): void {
    if (e.defaultPrevented || !this.nav) return;
    const target = e.target as HTMLElement | null;
    // Inside a shadow root, such as the inspector's panel, the target is the host: the first element on the path is the real one.
    const inner = e.composedPath()[0];
    const typing = !!(inner instanceof Element ? inner : target)?.closest("input,textarea,select,[contenteditable]");
    // An open dialog takes Escape first.
    if (e.key === "Escape" && this.presenting && !this.querySelector("dialog[open]")) {
      e.preventDefault();
      this.stopPresenting();
      return;
    }
    if (e.key === "Escape" && this.sheet && !this.palette && !this.querySelector("dialog[open]")) {
      e.preventDefault();
      this.closeSheet();
      return;
    }
    if (e.key === "Escape" && this.escapeOverlay(target)) {
      e.preventDefault();
      return;
    }
    if (e.key === "Escape" && this.menuView && !this.palette && !this.querySelector("dialog[open]")) {
      e.preventDefault();
      this.closeMenuView(true);
      return;
    }
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "k") {
      // Without a usable search the browser keeps its own Ctrl-K.
      if (this.presenting || (!this.palette && !this.navigationTools && !searchPath(this.shell, "x"))) return;
      const busy = this.keyScreen()?.ctx;
      // A palette over an open form could replace it and lose its edits.
      if (busy?.targets || busy?.confirming || busy?.markChoice || [...this.regionViews.values()].some((v) => v.ctx.targets || v.ctx.confirming || v.ctx.markChoice)) return;
      e.preventDefault();
      if (this.palette) this.closePalette();
      else this.openPalette();
      this.requestUpdate();
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key === "\\") {
      // Alt and Shift may be down: some keyboard layouts need them for the backslash.
      // Ctrl-\ or ⌘\ hides or shows the sidebar of a wide window; never while typing or over a dialog.
      if (this.narrow || this.presenting || this.palette || typing || this.placement === "top" || this.querySelector("dialog[open]")) return;
      e.preventDefault();
      this.setSidebarHidden(!this.sidebarHidden);
      return;
    }
    if (this.palette || this.shortcuts || typing || e.metaKey || e.ctrlKey || e.altKey) return;
    const s = this.keyScreen();
    if (!s || s.ctx.targets || s.ctx.confirming || s.ctx.markChoice) return;
    // g then a navigation key opens that menu entry (spec 10.4).
    const g = this.gAt && Date.now() - this.gAt < 2000;
    this.gAt = 0;
    const entries = this.menuEntries();
    if (g) {
      const path = menuKeys(entries).get(e.key);
      const entry = path ? entries.find((x) => x.action.key === e.key && x.path === path) : undefined;
      if (entry) {
        e.preventDefault();
        this.chooseEntry(entry);
        return;
      }
    } else if (e.key === "g" && menuKeys(entries).size) {
      e.preventDefault();
      this.gAt = Date.now();
      return;
    }
    // Keys act only in the current screen, or on the page itself.
    const root = this.querySelector<HTMLElement>(`[data-hy-screen="${CSS.escape(s.entry.key)}"]`);
    if (target && target !== document.body && !root?.contains(target)) return;
    const by = e.key === "ArrowRight" || e.key === "PageDown" ? 1 : e.key === "ArrowLeft" || e.key === "PageUp" ? -1 : 0;
    const step = by && !e.shiftKey ? root?.querySelector<HTMLButtonElement>(`.hy-deck [data-hy-step="${by}"]`) : null;
    if (step) {
      if (target?.closest("button,a,summary,audio,video,[role=menu]") || this.querySelector("dialog[open]:not(.hy-task)")) return;
      e.preventDefault();
      step.click();
      return;
    }
    if (e.key === "/") {
      // The first text input of the page's query form (spec 10.4).
      const input = root?.querySelector<HTMLInputElement>('[role=search] input:is([type=text],[type=search],:not([type]))');
      if (input) {
        e.preventDefault();
        input.focus();
        input.select();
        return;
      }
    }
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

  private closePalette(): void {
    const p = this.palette;
    if (!p) return;
    if (p.timer) clearTimeout(p.timer);
    p.abort?.abort();
    this.palette = null;
  }

  /** Searches items for the typed text after a pause, cancelling an earlier search (spec 10.5). */
  private typedInPalette(p: Palette, text: string): void {
    p.query = text;
    p.at = 0;
    if (p.timer) clearTimeout(p.timer);
    p.timer = null;
    p.abort?.abort();
    p.abort = null;
    const path = searchPath(this.shell, text);
    if (!path || !this.client) {
      Object.assign(p, { searched: "", results: [], searching: false, failed: false });
      return;
    }
    p.searching = true;
    p.timer = setTimeout(() => void this.searchItems(p, text, path), SEARCH_DEBOUNCE_MS);
  }

  private async searchItems(p: Palette, text: string, path: string): Promise<void> {
    p.timer = null;
    const ctl = new AbortController();
    p.abort = ctl;
    let results: SearchResult[] = [];
    let failed = false;
    try {
      results = searchResults(new Resolver(await this.client!.page(path, ctl.signal)));
    } catch {
      failed = true;
    }
    // A later keystroke or a closed palette makes this answer stale.
    if (ctl.signal.aborted || this.palette !== p || p.query !== text) return;
    Object.assign(p, { searched: text, results, failed, searching: false, abort: null });
    this.requestUpdate();
  }

  /** Opens a found item as a drill from the current screen (spec 10.5). */
  private drillTo(path: string): void {
    const nav = this.nav;
    if (!nav || !validPath(path) || !this.mayDiscard(() => this.drillTo(path))) return;
    if (nav.current) this.navigate({ to: path }, nav.current.key);
    else nav.reset(path);
  }

  private openPalette(): void {
    this.palette = { query: "", at: 0, searched: "", results: [], searching: false, failed: false, timer: null, abort: null };
    this.requestUpdate();
  }

  private paletteDialog(): TemplateResult {
    const p = this.palette!;
    type Match = SearchResult & { run?: () => void };
    const items: Match[] = [];
    const screen = this.keyScreen();
    const resolver = screen?.ctx.resolver;
    const views = this.navigationTools && screen?.entry.intent !== "task" && resolver
      ? SavedViews.forPage(this.server, resolver) : null;
    const saved = views?.list() ?? [];
    const updateView = (name: string, remove = false): void => {
      p.viewError = !views?.update(name, remove);
      p.at = 0;
      this.requestUpdate();
    };
    if (this.navigationTools) {
      const query = p.query.trim().toLocaleLowerCase();
      const matches = (label: string) => label.toLocaleLowerCase().includes(query);
      for (const v of saved) {
        if (query && matches(v.name)) items.push({ label: v.name, path: v.path, detail: msg("savedView") });
      }
      items.push(...this.navigationTools.recent().filter(i => matches(i.label)));
      const visible = [...this.regionViews.values()].filter(v => !v.older && this.tracker?.get(v.id)?.stack.length);
      const ctx = visible.at(-1)?.ctx ?? this.keyScreen()?.ctx;
      if (ctx) for (const a of ctx.pageActions()) {
        if (!a.label || a.form || !matches(a.label)) continue;
        items.push({ label: a.label, path: "", detail: msg("actions"), run: () => ctx.perform(a) });
      }
      for (const e of this.menuEntries()) {
        if (matches(e.label)) items.push({ label: e.label, path: e.path, detail: msg("menu"), run: () => this.chooseEntry(e) });
      }
    }
    if (p.searched === p.query) items.unshift(...p.results);
    const typed = !!searchPath(this.shell, p.query);
    const at = Math.min(p.at, Math.max(0, items.length - 1));
    const close = (): void => {
      this.closePalette();
      this.requestUpdate();
    };
    const run = (i: Match | undefined): void => {
      close();
      if (i?.run) i.run();
      else if (i) this.drillTo(i.path);
    };
    return html`<dialog class="hy-dialog hy-palette" aria-label=${msg("find")}
      ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), close())}>
      <input type="text" class="hy-palette-input" aria-label=${msg("search")} placeholder=${msg("paletteHint")} autofocus
        .value=${p.query}
        @input=${(e: Event) => (this.typedInPalette(p, (e.target as HTMLInputElement).value), this.requestUpdate())}
        @keydown=${(e: KeyboardEvent) => {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            p.at = Math.max(0, Math.min(items.length - 1, at + (e.key === "ArrowDown" ? 1 : -1)));
            void this.updateComplete.then(() => this.querySelector(".hy-palette-list .hy-active")?.scrollIntoView?.({ block: "nearest" }));
            this.requestUpdate();
          } else if (e.key === "Enter") {
            e.preventDefault();
            run(items[at]);
          }
        }} />
      ${views ? html`<details class="hy-saved-views">
        <summary>${saved.length ? msg("savedViews") + " (" + saved.length + ")" : msg("saveView")}</summary>
        <form @submit=${(e: SubmitEvent) => {
          e.preventDefault();
          const form = e.currentTarget as HTMLFormElement;
          updateView(String(new FormData(form).get("name") ?? ""));
          if (!p.viewError) form.reset();
        }}>
          <input required maxlength="80" name="name" aria-label=${msg("viewName")} placeholder=${msg("viewName")} />
          <button class="hy-act" type="submit">${msg("saveView")}</button>
        </form>
        <small>${msg("saveViewHint")}</small>
        ${p.viewError ? html`<div role="alert">${msg("notSaved")}</div>` : nothing}
        ${saved.map(v => html`<div>
          <button type="button" @click=${() => run({ label: v.name, path: v.path })}>${t(v.name)}</button>
          <button class="hy-icon-button" type="button" aria-label=${msg("removeView") + " " + v.name} @click=${() => updateView(v.name, true)}>×</button>
        </div>`)}
      </details>` : nothing}
      <ul class="hy-palette-list" role="listbox">
        ${items.map(
          (i, n) => html`<li role="option" aria-selected=${n === at ? "true" : "false"} class=${n === at ? "hy-active" : ""}
            @click=${() => run(i)}><span>${t(i.label)}${i.detail ? html` <span class="hy-caption hy-palette-detail">${t(i.detail)}</span>` : nothing}</span></li>`,
        )}
        ${p.searching ? html`<li class="hy-caption" role="status">${msg("searching")}</li>` : nothing}
        ${p.failed && !p.searching ? html`<li class="hy-caption" role="status">${msg("searchFailed")}</li>` : nothing}
        ${typed && items.length === 0 && !p.searching && !p.failed ? html`<li class="hy-caption">${msg("nothingFound")}</li>` : nothing}
      </ul>
    </dialog>`;
  }

  private hasQueryInput(s: ScreenState | undefined): boolean {
    return !!s && !!this.querySelector(`[data-hy-screen="${CSS.escape(s.entry.key)}"] [role=search] input`);
  }

  private shortcutsDialog(): TemplateResult {
    const s = this.keyScreen();
    const own = s ? keyActions(s.ctx).filter(([a]) => !!a.key) : [];
    const entries = this.menuEntries();
    const close = (): void => {
      this.shortcuts = false;
      this.requestUpdate();
    };
    const row = (k: string, what: TemplateResult | string): TemplateResult => html`<div class="hy-field"><dt><kbd>${k}</kbd></dt><dd>${what}</dd></div>`;
    return html`<dialog class="hy-dialog" aria-label=${msg("keyboardShortcuts")}
      ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), close())}>
      <h2>${msg("keyboardShortcuts")}</h2>
      <dl class="hy-fields">
        ${row("↑ ↓", msg("keyMove"))}
        ${row("Enter", msg("keyOpen"))}
        ${row("Esc", msg("keyClear"))}
        ${searchPath(this.shell, "x") ? row("⌘K / Ctrl K", msg("find")) : nothing}
        ${row("?", msg("keyThis"))}
        ${this.narrow ? nothing : row(SIDEBAR_KEYS, msg("keySidebar"))}
        ${this.hasQueryInput(s) ? row("/", msg("keySearch")) : nothing}
        ${[...menuKeys(entries)].map(([k, path]) => row(`g ${k}`, t(entries.find((x) => x.action.key === k && x.path === path)!.label)))}
        ${own.map(([a]) => row(a.key!, t(a.label)))}
      </dl>
      <div class="hy-buttons"><button type="button" @click=${close}>${msg("close")}</button></div>
    </dialog>`;
  }

  /**
   * Main page actions as buttons, the rest in a menu (spec 6.1.5). The
   * menu is a labelled button; with no main button beside it, it is drawn
   * as the main button. A single other action is a plain button, as a menu
   * with one item only adds a click; a dangerous one stays in the menu.
   */
  private pageActions(ctx: PageContext, extra: View): TemplateResult {
    const all = headerActions(ctx);
    // A narrow window keeps 1 main action as a button; the others go into the menu.
    const main = all.filter((a) => a.weight === "main").slice(0, this.narrow ? 1 : undefined);
    const rest = all.filter((a) => !main.includes(a));
    if (extra === nothing && rest.length === 1 && rest[0]!.weight !== "danger" && !isDrop(rest[0]!) && (!this.narrow || main.length === 0)) return html`${actionButtons(ctx, [...main, ...rest])}`;
    return html`${actionButtons(ctx, main)}${actionMenu(ctx, rest, undefined, msg("actions"), [], { extra, text: !this.narrow || main.length === 0, main: main.length === 0 })}`;
  }

  /** The screen's header. held: the screen stays on view while another loads, so its facts run nothing. */
  private header(s: ScreenState, leave: TemplateResult | typeof nothing, held = false): TemplateResult {
    const page = s.ctx.session.page;
    const narrow = this.narrow && s.entry.intent !== "task";
    // Without a tab bar, a narrow window offers the menu from the header.
    const menuButton =
      narrow && this.menu && !this.tabs()
        ? html`<button type="button" class="hy-icon-button hy-menu-button" aria-label=${msg("menu")} aria-expanded=${this.menuView ? "true" : "false"}
            @click=${() => this.openMenuView()}>${tabIcon(ICONS.menu)}</button>`
        : nothing;
    const sheets = narrow ? this.sheetRegions() : [];
    const inert = this.presenting === s.entry.key;
    const heading = html`<div class="hy-heading"><h1 class="hy-title">${page ? s.ctx.renderers.decorate(t(page.title), "page", "", page.decor, (p) => s.ctx.asset(p)) : ""}</h1>${factsView(s.ctx, held)}</div>`;
    const badge = streamBadge(s.ctx);
    const extra = page && !s.ctx.session.gone ? s.ctx.renderers.pageMenuItems?.(page, hostFor(s.ctx)) ?? nothing : nothing;
    const acts = !s.ctx.session.gone && (extra !== nothing || headerActions(s.ctx).length > 0);
    const after = html`${badge}
      ${sheets.map(
        ({ r, label }) => html`<button type="button" class="hy-sheet-open" data-hy-for=${r.id} aria-haspopup="dialog"
          @click=${(e: Event) => this.openSheet(r.id, e.currentTarget as HTMLElement)}>${label}</button>`,
      )}
      ${acts ? this.pageActions(s.ctx, extra) : nothing}`;
    if (this.narrow) {
      // The controls stay on view in a bar of their own; the title has the full width under it and scrolls away.
      const bar = menuButton !== nothing || leave !== nothing || badge !== nothing || sheets.length > 0 || acts;
      return html`<header class="hy-header hy-header-narrow" ?inert=${inert}>
        ${bar ? html`<div class="hy-bar">${menuButton}${leave}<span class="hy-bar-space"></span>${after}</div>` : nothing}
        ${heading}
      </header>
      ${connectionNotice(s.ctx)}`;
    }
    return html`<header class="hy-header" ?inert=${inert}>
      ${menuButton}${leave}
      ${heading}
      ${after}
    </header>
    ${connectionNotice(s.ctx)}`;
  }

  /** Watches the height of each screen's sticky header, for what sticks below it. */
  private bars: ResizeObserver | null = null;
  private barred = new WeakSet<Element>();

  /** Sets `--hy-header-height` on each screen to the height of its header, or of its bar in a narrow window. */
  private measureHeaders(): void {
    if (typeof ResizeObserver === "undefined") return;
    this.bars ??= new ResizeObserver((es) => {
      for (const e of es) {
        const el = e.target as HTMLElement;
        if (el.classList.contains("hy-appbar")) {
          if (el.isConnected) this.style.setProperty("--hy-appbar-height", `${el.offsetHeight}px`);
          continue;
        }
        el.closest<HTMLElement>(".hy-screen")?.style.setProperty("--hy-header-height", `${el.offsetHeight}px`);
      }
    });
    const bar = this.querySelector<HTMLElement>(":scope > .hy-app > .hy-appbar");
    if (!bar) this.style.removeProperty("--hy-appbar-height");
    else if (!this.barred.has(bar)) {
      this.barred.add(bar);
      this.bars.observe(bar);
    }
    for (const screen of this.querySelectorAll<HTMLElement>(".hy-screen")) {
      const el = screen.querySelector<HTMLElement>(":scope > .hy-header:not(.hy-header-narrow), :scope > .hy-header > .hy-bar");
      if (!el) screen.style.removeProperty("--hy-header-height");
      else if (!this.barred.has(el)) {
        this.barred.add(el);
        this.bars.observe(el);
      }
    }
  }

  private screen(s: ScreenState, task: boolean): TemplateResult | ReturnType<typeof keyed> {
    const nav = this.nav!;
    const leave = task
      ? html`<button type="button" class="hy-icon-button hy-close" aria-label=${msg("close")} @click=${() => nav.dismissEntry(s.entry.key)}>✕</button>`
      : nav.isCurrent(s.entry.key) && nav.stack.length > 1
        ? html`<button type="button" class="hy-icon-button hy-back" aria-label=${msg("back")} @click=${() => nav.back()}>‹</button>`
        : nothing;
    // Until its page arrives, a screen that replaced another shows the old one (spec 10.1).
    const own = s.prev && !ready(s.ctx) ? s.prev : s;
    // Any other screen keeps the last screen drawn in its place on view, inert, until it has something to show.
    const last = task ? this.heldTask() : this.lastBase;
    const held = !ready(own.ctx) && last && last !== own ? last : null;
    const on = held ?? own;
    if (ready(on.ctx) && !held) {
      if (task) this.lastTask = on;
      else this.lastBase = on;
    }
    // With nothing to show, the placeholder waits as long as the progress bar, so a quick load shows nothing.
    const body = ready(on.ctx) || this.progress ? pageBody(on.ctx) : nothing;
    this.drawn.set(on.entry.key, { key: on.entry.key, ctx: on.ctx, stale: !!held });
    // Keyed by screen, so elements that hold state never carry it from one screen to another.
    // A screen that replaced another in place keeps its elements, and with them focus, caret and scroll.
    return keyed(
      on === held ? held.view : s.view,
      html`<div class="hy-screen" data-hy-screen=${on.entry.key}>
        ${this.header(on, leave, !!held)}
        <div class="hy-page" aria-busy=${ready(s.ctx) ? nothing : "true"} ?inert=${!!held}>${body}</div>
      </div>`,
    );
  }

  private dialogs(ctx: PageContext, key: string): TemplateResult {
    this.drawnDialogs.set(key, { key, ctx });
    const req = ctx.targets;
    const picks = ctx.markChoice;
    const closePicks = (): void => {
      ctx.markChoice = null;
      this.requestUpdate();
    };
    const ask = ctx.confirming;
    const no = (): void => {
      ctx.confirming = null;
      ask?.cancel?.();
      this.requestUpdate();
    };
    return html`
      ${ask
        ? html`<dialog class="hy-dialog hy-confirm" role="alertdialog" data-hy-for=${key} ${ref(openModal)} @cancel=${(e: Event) => (e.preventDefault(), no())}>
            <h2>${t(ask.action.confirm ?? "")}</h2>
            <div class="hy-buttons">
              <button type="button" autofocus @click=${no}>${msg("cancel")}</button>
              <button type="button" class=${weightClass(ask.action)} @click=${() => {
                ctx.confirming = null;
                ask.run();
                this.requestUpdate();
              }}>${t(ask.action.label)}</button>
            </div>
          </dialog>`
        : nothing}
      ${req
        ? html`<dialog class="hy-dialog" data-hy-for=${key} ${ref(openModal)}
            @cancel=${(e: Event) => (e.preventDefault(), (ctx.targets = null), this.requestUpdate())}>
            <h2>${t(req.action.label)}</h2>
            ${req.targets.length === 0 ? html`<p>${msg("nowhereToMove")}</p>` : nothing}
            <div class="hy-targets">
              ${req.targets.map(
                (x) => html`<button type="button" @click=${() => {
                  ctx.targets = null;
                  ctx.perform(req.action, req.subject, { target: x.id });
                }}>${t(x.label)}</button>`,
              )}
            </div>
            <div class="hy-buttons"><button type="button" @click=${() => ((ctx.targets = null), this.requestUpdate())}>${msg("cancel")}</button></div>
          </dialog>`
        : nothing}
      ${picks
        ? html`<dialog class="hy-dialog hy-mark-choice" data-hy-for=${key} ${ref(openModal)} @cancel=${(e: Event) => (e.preventDefault(), closePicks())}>
            ${picks.map(
              ({ mark, actions }) => html`<section role="group" aria-label=${mark.label}>
                <h2>${t(mark.label)}</h2>
                ${ctx.session.page ? ctx.renderers.markContent?.(ctx.session.page, mark.id, hostFor(ctx)) : nothing}
                <div class="hy-buttons">
                  ${actions.map(
                    (a) => html`<button type="button" class=${weightClass(a)} @click=${() => {
                      ctx.markChoice = null;
                      ctx.perform(a, mark.id);
                      this.requestUpdate();
                    }}>${t(a.label)}</button>`,
                  )}
                </div>
              </section>`,
            )}
            <div class="hy-buttons"><button type="button" @click=${closePicks}>${msg("cancel")}</button></div>
          </dialog>`
        : nothing}
    `;
  }

  /**
   * What el shows: the block, markup entry or mark under it, how the client
   * drew it, every action of its levels with whether the client offers it
   * and why not, and the page of its view, as a plain JSON copy.
   * For developer tools; it never includes the token or form drafts. A
   * brief inspection has only the page's identity and JSON, which is shared
   * between calls and must not be changed.
   */
  inspect(el: Element, opts: { brief?: boolean } = {}): Inspection {
    this.markItems();
    if (closestDeep(el, ".hy-leaving")) return { leaving: true };
    const forKey = closestDeep(el, "[data-hy-for]")?.getAttribute("data-hy-for");
    const view = forKey ? this.drawnDialogs.get(forKey) : this.drawn.get(closestDeep(el, "[data-hy-screen]")?.getAttribute("data-hy-screen") ?? "");
    return view ? inspection(view, el, opts.brief) : { none: true };
  }

  /**
   * The page context of the view that holds el, or null. For the
   * inspector's edit mode, which edits the view's page session.
   */
  inspectContext(el: Element): PageContext | null {
    if (closestDeep(el, ".hy-leaving")) return null;
    const forKey = closestDeep(el, "[data-hy-for]")?.getAttribute("data-hy-for");
    const view = forKey ? this.drawnDialogs.get(forKey) : this.drawn.get(closestDeep(el, "[data-hy-screen]")?.getAttribute("data-hy-screen") ?? "");
    return view?.ctx ?? null;
  }

  /** The drawn views of the last render, each with its root element, once per context. For developer tools. */
  inspectViews(): { key: string; ctx: PageContext; root: Element; dialog?: true }[] {
    const out: { key: string; ctx: PageContext; root: Element; dialog?: true }[] = [];
    const seen = new Set<PageContext>();
    for (const [dialog, views] of [[false, this.drawn], [true, this.drawnDialogs]] as const) {
      for (const v of views.values()) {
        if (seen.has(v.ctx)) continue;
        const root = this.querySelector(`[${dialog ? "data-hy-for" : "data-hy-screen"}="${CSS.escape(v.key)}"]`);
        if (!root || root.closest(".hy-leaving")) continue;
        seen.add(v.ctx);
        out.push(dialog ? { key: v.key, ctx: v.ctx, root, dialog: true } : { key: v.key, ctx: v.ctx, root });
      }
    }
    return out;
  }

  /**
   * What is wrong with each drawn page as this client sees it: one entry
   * per screen, region page and dialog view that has findings. For
   * developer tools, such as the inspect toolbar's badge.
   */
  health(): ViewHealth[] {
    const out: ViewHealth[] = [];
    const seen = new Set<PageContext>();
    for (const v of [...this.drawn.values(), ...this.drawnDialogs.values()]) {
      // A dialog acts for a view already counted: the same context, once.
      if (seen.has(v.ctx)) continue;
      seen.add(v.ctx);
      const findings = health(v);
      if (!findings.length) continue;
      const h: ViewHealth = { screen: v.key, path: v.ctx.session.page?.path ?? v.ctx.session.path, findings };
      if (v.region) h.region = v.region;
      out.push(h);
    }
    return JSON.parse(JSON.stringify(out)) as ViewHealth[];
  }

  /**
   * Marks the element of every block and markup entry drawn in each screen
   * and dialog with `data-hy-id`, whatever drew it (design item-elements).
   * For developer tools; core marks on demand before it looks up an item.
   */
  markItems(): void {
    // Once per task: the inspector asks for every element it outlines.
    if (this.marked) return;
    this.marked = true;
    queueMicrotask(() => (this.marked = false));
    for (const v of this.drawn.values()) {
      const root = this.querySelector(`[data-hy-screen="${CSS.escape(v.key)}"]`);
      if (root) markItems(root, v.ctx.session.page);
    }
    for (const v of this.drawnDialogs.values()) {
      const root = this.querySelector(`[data-hy-for="${CSS.escape(v.key)}"]`);
      if (root) markItems(root, v.ctx.session.page);
    }
  }

  /** The element of item id in the view with screen key, once that view is drawn; null when it shows none. */
  private async itemOf(key: string, ctx: PageContext, id: string): Promise<HTMLElement | null> {
    await this.updateComplete;
    const root = this.querySelector(`[data-hy-screen="${CSS.escape(key)}"]`);
    if (!root) return null;
    await drawn(root);
    // Navigation while waiting may have replaced the view, or made it leave.
    const now = this.querySelector(`[data-hy-screen="${CSS.escape(key)}"]`);
    if (now !== root || this.drawn.get(key)?.ctx !== ctx || root.closest(".hy-leaving,[inert],[hidden]")) return null;
    return itemElement(root, ctx.session.page, id);
  }

  protected override render(): TemplateResult {
    this.drawn = new Map();
    this.drawnDialogs = new Map();
    if (this.failure) {
      return html`<div class="hy-app"><div class="hy-unavailable" role="alert">
        <div class="hy-label">${this.failure}</div>
        <button type="button" @click=${() => this.retry()}>${msg("tryAgain")}</button>
      </div></div>`;
    }
    if (!this.shell || !this.nav) {
      return html`<div class="hy-app" aria-busy="true">
        ${this.progressBar()}${this.progress ? html`<div class="hy-loading" role="status">${msg("loading")}</div>` : nothing}
      </div>`;
    }
    const [baseKey, taskKey] = this.visible();
    const base = baseKey ? this.screens.get(baseKey) : undefined;
    const task = taskKey ? this.screens.get(taskKey) : undefined;
    const baseIsTask = base?.entry.intent === "task";
    this.bindAreas(base?.ctx.session.page);
    const narrow = this.narrow;
    // A narrow window draws trailing regions as sheets, one at a time (spec 10, on a phone).
    const trailing = narrow ? [] : this.placed("trailing");
    const overlay = this.placed("overlay");
    const sheet = narrow && this.sheet ? this.sheetRegion(this.sheet.id) : undefined;
    const tabs = narrow ? this.tabs() : null;
    // A sheet or an overlay page covers everything else; dialogs stay outside, so they still work.
    const covered = !!sheet || (narrow && overlay.length > 0);
    this.placeMenu();
    const top = !narrow && this.placement === "top";
    const cls = ["hy-app", trailing.length ? "hy-has-trailing" : "", narrow ? "hy-narrow" : "", top ? "hy-menu-top" : "", !narrow && !top && this.sidebarHidden ? "hy-sidebar-hidden" : "", tabs ? "hy-has-tabs" : "", this.menuView ? "hy-menu-open" : ""];
    return html`<div class=${cls.filter(Boolean).join(" ")}>
      ${this.progressBar()}
      ${this.palette ? this.paletteDialog() : nothing}
      ${this.shortcuts ? this.shortcutsDialog() : nothing}
      ${this.presenting
        ? html`<button type="button" class="hy-deck-exit" @click=${() => this.stopPresenting()}>${msg("exitPresentation")}</button>`
        : nothing}
      ${top ? this.appBar() : this.sidebar()}
      ${overlay.length ? html`<div class="hy-regions-overlay" ?inert=${!!this.presenting || !!sheet}>${overlay.map(({ r, ctx }) => this.regionPane(r, ctx))}</div>` : nothing}
      <main class="hy-main-area" ?hidden=${narrow && !!this.menuView} ?inert=${covered}>
        ${base && !baseIsTask ? this.screen(base, false) : nothing}
        ${base && baseIsTask ? this.taskSlot(base) : nothing}
        ${task ? this.taskSlot(task) : nothing}
      </main>
      ${trailing.length ? html`<aside class="hy-regions-trailing" ?inert=${!!this.presenting}>${trailing.map(({ r, ctx }) => this.regionPane(r, ctx))}</aside>` : nothing}
      ${sheet
        ? html`<div class="hy-sheet" role="dialog" aria-modal="true" aria-label=${sheet.label} data-hy-sheet=${sheet.r.id} tabindex="-1" ?inert=${!!this.presenting}>
            <div class="hy-sheet-header">
              <span class="hy-sheet-title">${sheet.label}</span>
              <button type="button" class="hy-sheet-close" @click=${() => this.closeSheet()}>${msg("close")}</button>
            </div>
            ${this.regionPane(sheet.r, sheet.ctx)}
          </div>`
        : nothing}
      ${tabs ? this.tabBar(tabs, covered) : nothing}
      ${this.leaveDialog()}
      ${base ? this.dialogs(base.ctx, base.entry.key) : nothing}
      ${task ? this.dialogs(task.ctx, task.entry.key) : nothing}
      ${[...this.regionViews.entries()].map(([k, v]) => this.dialogs(v.ctx, k))}
      ${this.menu ? this.dialogs(this.menu.ctx, MENU_KEY) : nothing}
      ${quotes.button()}
      <div class="hy-toasts" role="status" aria-live="polite">
        ${this.notes.map(
          (n) => html`<div class="hy-toast">
            <div>${n.text}</div>
            ${notices(n.problems, true)}
            <button type="button" class="hy-icon-button" aria-label=${msg("dismiss")} @click=${() => this.dropNotice(n.id)}>✕</button>
          </div>`,
        )}
      </div>
    </div>`;
  }

  /**
   * The bar at the top that shows a slow load. It fades in and out, and is
   * decorative: the page that loads carries `aria-busy`.
   */
  private progressBar(): TemplateResult {
    return html`<div class="hy-progress-bar" aria-hidden="true" ?data-on=${this.progress}><div class="hy-progress"></div></div>`;
  }

  /** A task as a dialog. A task with nothing to show yet, and no task on view before it, opens once the load is slow. */
  private taskSlot(s: ScreenState): TemplateResult | typeof nothing {
    const shown = ready(s.ctx) || (s.prev && ready(s.prev.ctx)) || this.progress || this.heldTask();
    return shown ? this.taskDialog(s) : nothing;
  }

  /** The task last drawn, while it is still on the stack, to keep on view while the task over it loads. */
  private heldTask(): ScreenState | null {
    const last = this.lastTask;
    return last && this.nav?.stack.some((e) => e.key === last.entry.key) ? last : null;
  }

  private taskDialog(s: ScreenState): TemplateResult {
    return html`<dialog class="hy-dialog hy-task" ${ref(openModal)}
      @cancel=${(e: Event) => (e.preventDefault(), this.nav?.dismissEntry(s.entry.key))}>
      ${this.screen(s, true)}
    </dialog>`;
  }
}

if (!customElements.get("halyard-app")) customElements.define("halyard-app", HalyardAppElement);

/** Options of {@link createApp}. */
export interface AppOptions {
  /** The vocabularies the app draws, besides the baseline. Caps come from them. */
  vocabularies?: readonly Vocabulary[];
  /** See {@link HalyardAppElement.server}. */
  server?: string;
  /** See {@link HalyardAppElement.routing}. */
  routing?: Routing;
  /** See {@link HalyardAppElement.token}. */
  token?: string;
}

/**
 * Creates a `halyard-app` element whose renderers hold the baseline and
 * the given vocabularies (design vocabulary-split 5). Throws when the
 * vocabularies do not form a valid set (see {@link Renderers.use}). Insert
 * the element into the document to start it.
 *
 * ```ts
 * document.body.append(createApp({ vocabularies: [ui, charts], server: "/halyard" }));
 * ```
 */
export function createApp(opts: AppOptions = {}): HalyardAppElement {
  const renderers = new Renderers({ vocabularies: opts.vocabularies ?? [] });
  const app = document.createElement("halyard-app");
  app.renderers = renderers;
  if (opts.routing !== undefined) app.routing = opts.routing;
  if (opts.token !== undefined) app.token = opts.token;
  if (opts.server !== undefined) app.server = opts.server;
  return app;
}

declare global {
  interface HTMLElementTagNameMap {
    "halyard-app": HalyardAppElement;
  }
}

/** Bounds of a user-chosen sidebar width, in CSS pixels. */
export const SIDEBAR_MIN = 160;
export const SIDEBAR_MAX = 560;
const SIDEBAR_KEY = "halyard.sidebarWidth";

function clampSidebar(w: number): number {
  return Math.round(Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_MIN, w)));
}

/** The remembered width, or undefined when none is stored, it is not a finite number, or storage is unavailable. */
function readSidebarWidth(): number | undefined {
  try {
    const raw = globalThis.localStorage?.getItem(SIDEBAR_KEY);
    if (raw == null) return undefined;
    const n = Number(raw);
    return Number.isFinite(n) ? clampSidebar(n) : undefined;
  } catch {
    return undefined;
  }
}

const SIDEBAR_HIDDEN_KEY = "halyard.sidebarHidden";
/** The keys that hide or show the sidebar, as the shortcuts list and tooltips name them, and for aria-keyshortcuts. */
const SIDEBAR_KEYS = "⌘\\ / Ctrl \\";
const SIDEBAR_ARIA_KEYS = "Control+\\ Meta+\\";

/** Whether the user hid the sidebar: only the stored value "1" counts. False when storage is unavailable. */
function readSidebarHidden(): boolean {
  try {
    return globalThis.localStorage?.getItem(SIDEBAR_HIDDEN_KEY) === "1";
  } catch {
    return false;
  }
}

function writeSidebarHidden(on: boolean): void {
  try {
    if (on) globalThis.localStorage?.setItem(SIDEBAR_HIDDEN_KEY, "1");
    else globalThis.localStorage?.removeItem(SIDEBAR_HIDDEN_KEY);
  } catch {
    // Storage may be full or blocked; the choice still applies for this page.
  }
}

function writeSidebarWidth(w: number | undefined): void {
  try {
    if (w === undefined) globalThis.localStorage?.removeItem(SIDEBAR_KEY);
    else globalThis.localStorage?.setItem(SIDEBAR_KEY, String(w));
  } catch {
    // Storage may be full or blocked; the width still applies for this page.
  }
}
