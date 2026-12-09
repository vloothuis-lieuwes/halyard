/**
 * A development toolbar for a Halyard page. **Outline** draws a box around
 * every block, markup entry and mark, with a tag for its id and type, and
 * around each area: screens, regions and the shell navigation with its
 * entries.
 * **Pick** works like the DevTools element picker: point at an item and
 * click to see what {@link HalyardAppElement.inspect} says about it. A
 * click on an outline tag does the same.
 *
 * Import it in development only, so the bundler leaves it out of
 * production builds:
 *
 * ```ts
 * if (import.meta.env.DEV) import("@sourcehaven/halyard-lit/inspect");
 * ```
 *
 * The toolbar is a `<hy-inspect-overlay>` element, added to the document
 * on import. `inspectOverlay().toggle()` and `.pick()` drive it from code.
 * Page text is only ever set as text content.
 */
import { MAX_HELD_FRAMES, type Page, type PageSession } from "@sourcehaven/halyard";
import { render } from "lit";
import type { HalyardAppElement } from "./app.js";
import type { PageContext } from "./context.js";
import { conflicts, editCount, editsOf, resetAll } from "./edit.js";
import type { EditorHost } from "./editor.js";
import { closestDeep, ITEM_SELECTOR, type Inspection, type Selected, type ViewHealth } from "./inspect.js";
import { editsPanelView, healthPanelView, PANEL_STYLE, panelView, problemCount, type EditedView, type PanelEditor, type PanelHandlers } from "./panel.js";

/**
 * Edit mode for the toolbar, added by `@sourcehaven/halyard-lit/inspect-edit`
 * (spec/design/inspector-edit.md). Without it the inspector only reads.
 */
export interface InspectEditor {
  /** The panel editor for the picked item, or for the picked view when sel is absent. */
  panel(host: EditorHost, sel: Selected | undefined): PanelEditor;
  /** Styles of the editor, added to the overlay's shadow root. */
  style: string;
}

/** Elements that stand for an area: a screen, a region column, an empty region, the menu page. */
const AREA_SELECTOR = "[data-hy-screen],.hy-region-empty";
/** Everything the toolbar can outline or pick. */
const ANY_SELECTOR = `${ITEM_SELECTOR},${AREA_SELECTOR}`;

const STYLE = `
:host { all: initial; }
.layer, .ui { position: fixed; inset: 0; pointer-events: none; font: 11px/1.3 ui-monospace, SFMono-Regular, Menlo, monospace; }
/* The toolbar and panel always sit above the outline. */
.layer { z-index: 2147483646; }
.ui { z-index: 2147483647; }
.box { position: fixed; box-sizing: border-box; border: 1px solid var(--c); }
.box.missing { border-style: dashed; }
.box.picked { border-width: 2px; background: color-mix(in srgb, var(--c) 12%, transparent); }
.tag { position: absolute; top: -1px; left: -1px; max-width: 32ch; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  padding: 0 4px; color: #fff; background: var(--c); pointer-events: auto; cursor: pointer; border: 0; font: inherit; text-align: left; }
.picked > .tag { pointer-events: none; }
.markup > .tag { left: auto; right: -1px; }
.block { --c: #1d6fd8; }
.markup { --c: #c46a00; }
.mark { --c: #8b3fc7; }
.missing { --c: #c62828; }
.nav { --c: #2e7d32; }
.area { --c: #00838f; border-style: dotted; border-width: 2px; }
.area > .tag { top: auto; bottom: -1px; }
.area.picked { border-style: solid; }
.bar, .show { position: fixed; left: 12px; bottom: 12px; pointer-events: auto; display: flex; align-items: center; gap: 4px; padding: 4px;
  background: #1e1e1e; color: #eee; border-radius: 6px; box-shadow: 0 2px 8px rgb(0 0 0 / 0.3); }
.bar[hidden], .show[hidden] { display: none; }
.bar .handle { padding: 0 4px; cursor: grab; touch-action: none; user-select: none; border-radius: 3px; }
.bar .handle:active { cursor: grabbing; }
.bar .handle:focus-visible { outline: 2px solid #6aa6ff; }
button { font: inherit; }
.bar button, .show { border: 1px solid #555; border-radius: 4px; padding: 2px 8px; background: #333; color: #eee; cursor: pointer; }
.bar button.health { background: #6b4a00; border-color: #c88a00; color: #fff; }
.bar button.health[data-level="error"] { background: #8e1c1c; border-color: #e05252; }
.bar button.health[hidden] { display: none; }
.bar button[aria-pressed="true"] { background: #1d6fd8; border-color: #1d6fd8; color: #fff; }
.bar button.edits { background: #7a0d62; border-color: #e04fc0; color: #fff; }
.bar button.edits[data-conflict="true"] { background: #6b4a00; border-color: #c88a00; }
.bar button.edits[hidden] { display: none; }
.box.edited { --c: #b0128c; border-style: dashed; border-width: 2px; }
.box.edited.conflict { --c: #a15c00; }
.box.edited > .tag { pointer-events: none; top: auto; bottom: -1px; left: auto; right: -1px; }
.banner { position: fixed; pointer-events: auto; display: flex; align-items: center; gap: 6px; padding: 2px 6px; box-sizing: border-box;
  background: #7a0d62; color: #fff; font: 12px/1.4 system-ui, sans-serif; opacity: 0.94; }
.banner button { border: 1px solid #fff8; border-radius: 4px; padding: 0 6px; background: transparent; color: #fff; cursor: pointer; font: inherit; }
.banner .grow { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar button:focus-visible, .show:focus-visible { outline: 2px solid #6aa6ff; outline-offset: 1px; }
${PANEL_STYLE}`;

/** Events a pick takes from the page, so the app does not act on them. */
const PICK_EVENTS = ["pointerdown", "mousedown", "pointerup", "mouseup", "click", "dblclick", "contextmenu"] as const;

/** The `<hy-inspect-overlay>` element: one per document. */
export class HyInspectOverlayElement extends HTMLElement {
  private readonly root: ShadowRoot;
  /** The outline and picked boxes, below {@link ui}. */
  private readonly layer: HTMLDivElement;
  /** The toolbar and the panel, above the outline. */
  private readonly ui: HTMLDivElement;
  /** The outline and picked boxes; redrawn each frame, apart from the panel so it keeps focus and scroll. */
  private readonly boxes: HTMLDivElement;
  /** The panel's host while it is open. */
  private panel: HTMLDivElement | null = null;
  /** Redraws the open panel, such as to mark it gone. */
  private redrawPanel: ((gone: boolean) => void) | null = null;
  /** Whether the panel was marked as showing an item that left the screen. */
  private gone = false;
  /** The page position and path of the shown item, to notice a new frame. */
  private shownPosition = "";
  private shownPath = "";
  private readonly bar: HTMLDivElement;
  private readonly showButton: HTMLButtonElement;
  private readonly outlineButton: HTMLButtonElement;
  private readonly pickButton: HTMLButtonElement;
  private outlining = false;
  private picking = false;
  private hover: Element | null = null;
  /** The element the panel describes, outlined while the panel is open. */
  private shown: Element | null = null;
  /** Where focus was before the panel took it. */
  private focusBack: HTMLElement | null = null;
  private frame = 0;
  /** Where the user moved the toolbar, or null for its corner. */
  private place: { x: number; y: number } | null = null;
  private readonly observer = new MutationObserver(() => ((this.changed = true), (this.healthDirty = true), this.schedule()));
  /** Whether the document changed since the health badge was counted. */
  private healthDirty = true;
  /** Whether the panel shows the page health, which then follows each count. */
  private healthOpen = false;
  /** Edit mode, when the app loaded it. */
  private editor: InspectEditor | null = null;
  /** Whether the editor shows in the panel; kept across picks. */
  private editing = false;
  /** The id of the shown item ("" for an area) and its view, to find it again when the app redraws it. */
  private shownId = "";
  private shownView: [string, string] | null = null;
  private shownApp: HalyardAppElement | null = null;
  /** Whether the panel shows the list of edits, which then follows each draw. */
  private editsOpen = false;
  private refreshing = false;
  /** Sessions whose changes redraw the overlay, for the banner's count of held updates. */
  private readonly followed = new WeakSet<PageSession>();
  /** The toolbar's edits badge: hidden while nothing is edited. */
  private readonly editsButton: HTMLButtonElement;
  /** The toolbar's health badge: hidden while no page has errors or warnings. */
  private readonly healthButton: HTMLButtonElement;
  /** Whether the document changed since items were last marked. */
  private changed = true;
  private readonly onMove = (): void => {
    if (this.place && !this.bar.hidden) this.moveTo(this.place.x, this.place.y);
    this.schedule();
  };
  private readonly onPointer = (e: PointerEvent): void => {
    if (this.ours(e)) return;
    const el = itemIn(e);
    if (el !== this.hover) {
      this.hover = el;
      this.schedule();
    }
  };
  private readonly onPickEvent = (e: Event): void => {
    if (this.ours(e)) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.type !== "click") return;
    const el = itemIn(e);
    const app = el && appOf(el);
    this.pick(false);
    if (app && el) this.showFor(app, el);
  };
  private readonly onKey = (e: KeyboardEvent): void => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopImmediatePropagation();
    this.pick(false);
  };

  constructor() {
    super();
    this.root = this.attachShadow({ mode: "open" });
    this.layer = document.createElement("div");
    this.layer.className = "layer";
    this.boxes = document.createElement("div");
    this.layer.append(this.boxes);
    this.ui = document.createElement("div");
    this.ui.className = "ui";
    // A constructed sheet, so a policy without 'unsafe-inline' styles allows it.
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(STYLE);
    this.root.adoptedStyleSheets = [sheet];

    this.bar = document.createElement("div");
    this.bar.className = "bar";
    this.bar.setAttribute("role", "toolbar");
    this.bar.setAttribute("aria-label", "Halyard inspector");
    const name = document.createElement("strong");
    name.className = "handle";
    name.textContent = "Halyard";
    name.tabIndex = 0;
    name.title = "Drag, or use the arrow keys, to move the toolbar";
    name.setAttribute("role", "button");
    name.setAttribute("aria-label", "Move the Halyard toolbar");
    this.moveHandle(name);
    this.outlineButton = button("Outline", () => this.toggle());
    this.outlineButton.setAttribute("aria-pressed", "false");
    this.outlineButton.title = "Outline every block, markup entry and mark";
    this.pickButton = button("Pick", () => this.pick());
    this.pickButton.setAttribute("aria-pressed", "false");
    this.pickButton.title = "Point at an item and click to see its data (Escape stops)";
    const hide = button("×", () => {
      this.setHidden(true);
      this.showButton.focus();
    });
    hide.setAttribute("aria-label", "Hide the Halyard toolbar");
    this.healthButton = button("", () => this.showHealth());
    this.healthButton.className = "health";
    this.healthButton.hidden = true;
    this.editsButton = button("", () => this.showEdits());
    this.editsButton.className = "edits";
    this.editsButton.hidden = true;
    this.bar.append(name, this.outlineButton, this.pickButton, this.healthButton, this.editsButton, hide);
    this.showButton = button("HY", () => {
      this.setHidden(false);
      this.outlineButton.focus();
    });
    this.showButton.className = "show";
    this.showButton.setAttribute("aria-label", "Show the Halyard toolbar");
    this.showButton.hidden = true;

    this.ui.append(this.bar, this.showButton);
    this.root.append(this.layer, this.ui);
  }

  /** Lets the handle move the toolbar, by pointer or arrow keys. */
  private moveHandle(handle: HTMLElement): void {
    let from: { x: number; y: number; left: number; top: number } | null = null;
    handle.addEventListener("pointerdown", (e) => {
      if (e.button !== 0) return;
      const r = this.bar.getBoundingClientRect();
      from = { x: e.clientX, y: e.clientY, left: r.left, top: r.top };
      handle.setPointerCapture(e.pointerId);
      e.preventDefault();
    });
    handle.addEventListener("pointermove", (e) => {
      if (from) this.moveTo(from.left + e.clientX - from.x, from.top + e.clientY - from.y);
    });
    const end = (): void => {
      from = null;
    };
    handle.addEventListener("pointerup", end);
    handle.addEventListener("pointercancel", end);
    handle.addEventListener("keydown", (e) => {
      const step = e.shiftKey ? 64 : 16;
      const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key];
      if (!d) return;
      e.preventDefault();
      const r = this.bar.getBoundingClientRect();
      this.moveTo(r.left + d[0]!, r.top + d[1]!);
    });
  }

  /** Puts the toolbar's top left corner at a point, kept inside the window. */
  private moveTo(x: number, y: number): void {
    const r = this.bar.getBoundingClientRect();
    this.place = {
      x: Math.round(Math.min(Math.max(0, x), Math.max(0, innerWidth - r.width))),
      y: Math.round(Math.min(Math.max(0, y), Math.max(0, innerHeight - r.height))),
    };
    for (const el of [this.bar, this.showButton]) {
      Object.assign(el.style, { left: `${this.place.x}px`, top: `${this.place.y}px`, bottom: "auto" });
    }
  }

  connectedCallback(): void {
    this.observer.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["data-hy-id", "data-hy-mark", "class", "open"], characterData: true });
    addEventListener("scroll", this.onMove, { capture: true, passive: true });
    addEventListener("resize", this.onMove, { passive: true });
    this.schedule();
  }

  disconnectedCallback(): void {
    this.observer.disconnect();
    removeEventListener("scroll", this.onMove, { capture: true });
    removeEventListener("resize", this.onMove);
    cancelAnimationFrame(this.frame);
    this.frame = 0;
    // Removed along with a dialog it moved into: back to the body.
    queueMicrotask(() => !this.isConnected && document.body.append(this));
  }

  /** Whether the outline shows. */
  get active(): boolean {
    return this.outlining;
  }

  /** Turns the outline on or off, or flips it; returns the new state. */
  toggle(on = !this.outlining): boolean {
    this.outlining = on;
    this.outlineButton.setAttribute("aria-pressed", String(on));
    if (on) this.setHidden(false);
    this.draw();
    return on;
  }

  /** Starts or ends picking, or flips it; returns the new state. */
  pick(on = !this.picking): boolean {
    if (on === this.picking) return on;
    this.picking = on;
    this.pickButton.setAttribute("aria-pressed", String(on));
    this.hover = null;
    if (on) {
      this.setHidden(false);
      addEventListener("pointermove", this.onPointer, { capture: true, passive: true });
      for (const t of PICK_EVENTS) addEventListener(t, this.onPickEvent, { capture: true });
      addEventListener("keydown", this.onKey, { capture: true });
    } else {
      removeEventListener("pointermove", this.onPointer, { capture: true });
      for (const t of PICK_EVENTS) removeEventListener(t, this.onPickEvent, { capture: true });
      removeEventListener("keydown", this.onKey, { capture: true });
    }
    this.draw();
    return on;
  }

  /** Adds edit mode to the panel. `@sourcehaven/halyard-lit/inspect-edit` calls it on import. */
  useEditor(editor: InspectEditor): void {
    if (this.editor) return;
    this.editor = editor;
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(editor.style);
    this.root.adoptedStyleSheets = [...this.root.adoptedStyleSheets, sheet];
    this.schedule();
  }

  private setHidden(hidden: boolean): void {
    if (hidden) {
      this.pick(false);
      this.toggle(false);
      this.closePanel(false);
    }
    this.bar.hidden = hidden;
    this.showButton.hidden = !hidden;
    // The badge is not counted while the toolbar is hidden.
    if (!hidden) {
      this.healthDirty = true;
      this.schedule();
    }
  }

  /** Whether an event comes from the toolbar, a tag or the panel. */
  private ours(e: Event): boolean {
    return e.composedPath().includes(this);
  }

  private schedule(): void {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.draw();
    });
  }

  /** Draws the outline and the picked item, and follows the open modal. */
  private draw(): void {
    const panel = this.panel;
    const boxes: Node[] = [];
    // While a modal dialog is open, only what it holds can be used, so only that is outlined.
    const modal = [...document.querySelectorAll("dialog")].filter((d) => d.matches(":modal")).at(-1) ?? null;
    const pages = new Map<Element, Map<string, string>>();
    // Items a vocabulary renderer drew get their data-hy-id here; picking reads it too.
    if ((this.outlining || this.picking) && this.changed) {
      this.changed = false;
      for (const app of document.querySelectorAll<HalyardAppElement>("halyard-app")) app.markItems?.();
    }
    if (this.outlining) {
      for (const app of document.querySelectorAll<HalyardAppElement>("halyard-app")) {
        if (typeof app.inspect !== "function") continue;
        for (const el of app.querySelectorAll(ANY_SELECTOR)) {
          if (el.closest(".hy-leaving") || (modal && !modal.contains(el))) continue;
          // An input control inside its own block row is the same item.
          const input = el.getAttribute("data-hy-input");
          if (input !== null && el.parentElement?.closest(`[data-hy-id="${CSS.escape(input)}"]`)) continue;
          const r = el.getBoundingClientRect();
          if (r.width === 0 && r.height === 0) continue;
          if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) continue;
          const box = this.box(app, el, r, pages);
          if (box) boxes.push(box);
        }
      }
    }
    const app = this.hover && appOf(this.hover);
    const picked = app && this.hover!.isConnected ? this.box(app, this.hover!, this.hover!.getBoundingClientRect(), pages) : null;
    if (picked) {
      picked.classList.add("picked");
      boxes.push(picked);
    }
    const shownApp = panel && this.shown?.isConnected && this.shown !== this.hover ? appOf(this.shown) : null;
    const shownBox = shownApp ? this.box(shownApp, this.shown!, this.shown!.getBoundingClientRect(), pages) : null;
    if (shownBox) {
      shownBox.classList.add("picked");
      boxes.push(shownBox);
    }
    if (this.editor) boxes.push(...this.editMarks());
    this.boxes.replaceChildren(...boxes);
    if (this.healthDirty && !this.bar.hidden) {
      this.healthDirty = false;
      const list = this.healthNow();
      const { count, worst } = problemCount(list);
      this.healthButton.hidden = count === 0;
      this.healthButton.textContent = `${worst === "error" ? "✖" : "⚠"} ${count}`;
      this.healthButton.dataset["level"] = worst ?? "";
      const text = `${count} problem${count === 1 ? "" : "s"} on the page: show them`;
      this.healthButton.title = text;
      this.healthButton.setAttribute("aria-label", text);
      if (this.healthOpen) this.redrawPanel?.(false);
    }
    // An edit or a redraw may replace the shown element with a new one for the same item.
    if (panel && this.shown && !this.shown.isConnected) this.shown = this.anchor() ?? this.shown;
    if (panel && this.shown && !this.gone && this.moved(this.shown)) {
      // While editing, the panel follows its item to the new page, so a live frame does not freeze the editor.
      if (this.editing && this.editor && this.shownId && this.anchor()) this.refreshShown();
      else {
        this.gone = true;
        this.redrawPanel?.(true);
      }
    }
    // A modal dialog makes everything outside it inert and draws over it, so the toolbar moves into it.
    const home = modal ?? document.body;
    if (this.parentNode !== home) home.append(this);
  }

  /** A box with a tag for one item, menu entry or area element, or null when it names nothing. */
  private box(app: HalyardAppElement, el: Element, r: DOMRect, pages: Map<Element, Map<string, string>>): HTMLElement | null {
    const d = this.describe(app, el, pages);
    if (!d) return null;
    const box = document.createElement("div");
    box.className = `box ${d.kind}${d.missing ? " missing" : ""}`;
    Object.assign(box.style, { left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px` });
    const tag = button(d.label, (e) => {
      e.preventDefault();
      e.stopPropagation();
      this.showFor(app, el);
    });
    tag.className = "tag";
    tag.title = d.label;
    box.append(tag);
    return box;
  }

  /** The kind and tag text of an element. */
  private describe(app: HalyardAppElement, el: Element, pages: Map<Element, Map<string, string>>): { kind: string; label: string; missing?: boolean } | null {
    if (el.matches(".hy-region-empty")) return { kind: "area", label: `region ${el.getAttribute("data-hy-region") ?? ""}  (empty)` };
    if (el.matches("[data-hy-screen]")) {
      const page = app.inspect(el, { brief: true })["1 page"];
      if (!page) return null;
      const where = page.menu ? "menu" : page.region ? `region ${page.region}` : "screen";
      return { kind: "area", label: `${where} ${page.path}${page.lens ? `  lens ${page.lens}` : ""}${page.stale ? "  (held)" : ""}` };
    }
    const view = el.closest("[data-hy-screen],[data-hy-for]");
    if (!view) return null;
    // A menu entry tells where it leads (spec 10.6).
    const entry = view.matches("[data-hy-menu]") && el.hasAttribute("data-hy-id") ? app.inspect(el)["0 entry"] : undefined;
    if (entry) return { kind: "nav", label: `entry ${entry.path}${entry.region ? ` in ${entry.region}` : ""}${entry.key ? `  [${entry.key}]` : ""}` };
    // One page lookup per view, not per element.
    let types = pages.get(view);
    if (!types) {
      types = typesOf(app.inspect(view, { brief: true })["4 json"]);
      pages.set(view, types);
    }
    const markIds = el.getAttribute("data-hy-mark");
    const id = markIds ?? el.getAttribute("data-hy-id") ?? el.getAttribute("data-hy-input") ?? el.getAttribute("data-hy-form") ?? "";
    const type = types.get(id) ?? "";
    const kind = markIds !== null ? "mark" : (types.get(`kind:${id}`) ?? "block");
    const missing = kind !== "mark" && type !== "" && !app.renderers.draws(kind === "markup" ? "markup" : "block", type);
    return { kind, label: `${id}  ${type}${missing ? "  (not drawn)" : ""}`, missing };
  }

  /** Whether the shown element left the screen, or its page changed since it was shown. */
  private moved(el: Element): boolean {
    if (!el.isConnected) return true;
    const app = appOf(el);
    const now = app?.inspect(el, { brief: true })["1 page"];
    return !now || now.position !== this.shownPosition || now.path !== this.shownPath;
  }

  /** Shows what app says about el in the panel. */
  private showFor(app: HalyardAppElement, el: Element, focus = true): void {
    this.shown = el;
    this.shownApp = app;
    this.shownView = viewKey(el);
    this.shownId = el.matches(ANY_SELECTOR) && !el.matches(AREA_SELECTOR) ? (el.getAttribute("data-hy-mark") || el.getAttribute("data-hy-id") || el.getAttribute("data-hy-input") || el.getAttribute("data-hy-form") || "") : "";
    const i = app.inspect(el);
    this.shownPosition = i["1 page"]?.position ?? "";
    this.shownPath = i["1 page"]?.path ?? "";
    this.show(i, el, focus);
  }

  /** The element that now stands for the shown item or view, or null when its view shows none. */
  private anchor(): Element | null {
    const app = this.shownApp;
    if (!app?.isConnected || !this.shownView) return null;
    const view = findView(app, this.shownView);
    if (!view) return null;
    return this.shownId ? (itemsIn(view).get(this.shownId) ?? null) : view;
  }

  /** Shows the shown item again, once the app has drawn an edit, without taking focus from the panel. */
  private refreshShown(): void {
    if (this.refreshing) return;
    this.refreshing = true;
    const app = this.shownApp;
    void (async () => {
      await app?.updateComplete;
      // A lens may draw its items a frame later.
      await new Promise((r) => requestAnimationFrame(r));
      this.refreshing = false;
      if (!this.panel || this.healthOpen || this.editsOpen) return;
      const el = this.anchor();
      if (app && el) this.showFor(app, el, false);
      else if (!this.gone) {
        this.gone = true;
        this.redrawPanel?.(true);
      }
    })();
  }

  /** Shows an inspection in the panel; a pick in it shows another item of the same view. */
  /** The panel's host, made on first use; it remembers where focus was. */
  private panelHost(): HTMLDivElement {
    if (this.panel) return this.panel;
    const active = document.activeElement;
    this.focusBack = active instanceof HTMLElement && !this.contains(active) ? active : null;
    const panel = document.createElement("div");
    panel.className = "panel-host";
    panel.addEventListener("keydown", (e) => {
      // Keys typed in the panel are not the app's shortcuts.
      e.stopPropagation();
      if (e.key !== "Escape") return;
      e.preventDefault();
      this.closePanel();
    });
    this.ui.append(panel);
    this.panel = panel;
    return panel;
  }

  /**
   * The panel's controls. Picking without a screen looks in the view of el;
   * with one, in the view with that key. A key from {@link healthNow} names
   * its app as "index\nkey", since two apps may share region keys. Views are
   * found again on each pick, since a new frame may replace their elements.
   */
  private handlers(el?: Element): { h: PanelHandlers; refresh(): void } {
    const own = viewKey(el);
    const cache = new Map<string, Map<string, Element>>();
    const items = (screen?: string): { app: HalyardAppElement; items: Map<string, Element> } | null => {
      const apps = [...document.querySelectorAll<HalyardAppElement>("halyard-app")];
      const nl = screen?.indexOf("\n") ?? -1;
      if (screen !== undefined && nl >= 0) {
        const app = apps[Number(screen.slice(0, nl))];
        const key = screen.slice(nl + 1);
        const view = app ? (findView(app, ["data-hy-screen", key]) ?? findView(app, ["data-hy-for", key])) : null;
        return app && view ? { app, items: itemsIn(view) } : null;
      }
      for (const app of apps) {
        const key: [string, string] | null = screen === undefined ? own : null;
        const view = key ? findView(app, key) : screen !== undefined ? (findView(app, ["data-hy-screen", screen]) ?? findView(app, ["data-hy-for", screen])) : null;
        if (view) return { app, items: itemsIn(view) };
      }
      return null;
    };
    const known = (screen?: string): Map<string, Element> => {
      const k = screen ?? "";
      let m = cache.get(k);
      if (!m) {
        m = items(screen)?.items ?? new Map();
        cache.set(k, m);
      }
      return m;
    };
    const h: PanelHandlers = {
      has: (id, screen) => known(screen).has(id),
      pick: (id, screen) => {
        const found = items(screen);
        const target = found?.items.get(id);
        if (found && target) this.showFor(found.app, target);
      },
      logView: (v) => {
        const app = (el && appOf(el)) ?? document.querySelector<HalyardAppElement>("halyard-app");
        const fn = app?.renderers?.viewOf(v.kind, v.name);
        // The browser's console links a logged function to its source.
        // "%s" keeps a name with % in it from being read as a format.
        if (fn) console.log("%s", `halyard: ${v.kind} view of ${v.name}:`, fn);
        else console.log("%s", `halyard: no ${v.kind} view of ${v.name} is registered`);
      },
      close: () => this.closePanel(),
      copy: async (text) => {
        try {
          await navigator.clipboard.writeText(text);
          return true;
        } catch {
          return false;
        }
      },
    };
    return { h, refresh: () => cache.clear() };
  }

  /** Shows an inspection in the panel; a pick in it shows another item of the same view. */
  private show(i: Inspection, el?: Element, focus = true): void {
    const panel = this.panelHost();
    this.healthOpen = false;
    this.editsOpen = false;
    const { h, refresh } = this.handlers(el);
    const ctx = this.editor && el && !i.leaving ? appOf(el)?.inspectContext?.(el) : null;
    if (this.editor && ctx) {
      const host: EditorHost = {
        ctx,
        open: this.editing,
        setOpen: (on) => (this.editing = on),
        refresh: () => this.refreshShown(),
        copy: h.copy,
      };
      h.editor = this.editor.panel(host, i["0 selected"]);
    }
    const draw = (gone: boolean): void => {
      if (!gone) refresh();
      render(panelView(i, h, gone), panel);
    };
    this.gone = false;
    this.redrawPanel = draw;
    draw(false);
    this.schedule();
    if (focus) panel.querySelector<HTMLButtonElement>("button.close")?.focus();
  }

  /** Shows the health of every drawn page in the panel. */
  showHealth(): void {
    const panel = this.panelHost();
    this.shown = null;
    const { h, refresh } = this.handlers();
    const draw = (): void => {
      refresh();
      render(healthPanelView(this.healthNow(), h), panel);
    };
    this.healthOpen = true;
    this.editsOpen = false;
    this.gone = false;
    this.redrawPanel = draw;
    draw();
    panel.querySelector<HTMLButtonElement>("button.close")?.focus();
  }

  /** The health of every drawn page of every app on the page; each screen key names its app by index. */
  private healthNow(): ViewHealth[] {
    return [...document.querySelectorAll<HalyardAppElement>("halyard-app")].flatMap((a, n) =>
      typeof a.health === "function" ? a.health().map((v) => ({ ...v, screen: `${n}\n${v.screen}` })) : [],
    );
  }

  /** The drawn views with edits, in every app; each screen key names its app by index. */
  private editedNow(): (EditedView & { ctx: PageContext; root: Element })[] {
    const out: (EditedView & { ctx: PageContext; root: Element })[] = [];
    [...document.querySelectorAll<HalyardAppElement>("halyard-app")].forEach((app, n) => {
      if (typeof app.inspectViews !== "function") return;
      for (const v of app.inspectViews()) {
        const s = v.ctx.session;
        const set = editsOf(s);
        if (!set) continue;
        // A held frame changes nothing on screen, so the banner's count follows the session itself.
        if (!this.followed.has(s)) {
          this.followed.add(s);
          s.subscribe(() => this.schedule());
        }
        const bad = new Set(conflicts(s));
        const view: EditedView & { ctx: PageContext; root: Element } = {
          screen: `${n}\n${v.key}`,
          path: s.page?.path ?? s.path,
          items: [...set.items.keys()].map((id) => (bad.has(id) ? { id, conflict: true as const } : { id })),
          ctx: v.ctx,
          root: v.root,
          reset: () => this.resetView(v.ctx),
        };
        if (set.lens) view.lens = true;
        out.push(view);
      }
    });
    return out;
  }

  /** Removes the edits of a view and what the user typed under them. */
  private resetView(ctx: PageContext): void {
    // The page context forgets drafts typed under the edits.
    resetAll(ctx.session);
    if (this.editsOpen) queueMicrotask(() => this.editsOpen && this.redrawPanel?.(false));
    else if (this.shownApp) this.refreshShown();
  }

  /** The banners of edited views and the boxes of edited items, and the badge's count. */
  private editMarks(): HTMLElement[] {
    const out: HTMLElement[] = [];
    let count = 0;
    let conflict = false;
    for (const v of this.editedNow()) {
      count += editCount(v.ctx.session);
      const r = v.root.getBoundingClientRect();
      if (r.width === 0 && r.height === 0) continue;
      const banner = document.createElement("div");
      banner.className = "banner";
      Object.assign(banner.style, { left: `${Math.max(0, r.left)}px`, top: `${Math.max(0, r.top)}px`, width: `${Math.min(r.width, innerWidth)}px` });
      const text = document.createElement("span");
      text.className = "grow";
      const held = v.ctx.session.held;
      text.textContent = `Inspector edits are shown. Submits are off on this page. ${held === null ? "Live updates go on." : held === 0 ? "Live updates are paused." : `Live updates are paused: ${held > MAX_HELD_FRAMES ? `more than ${MAX_HELD_FRAMES}` : held} waiting.`}`;
      banner.append(text);
      // Applying the held updates keeps the edits; an update that changes an edited item marks it.
      if (held) banner.append(button("Apply updates", () => void v.ctx.session.flush()));
      banner.append(button("Reset all", () => this.resetView(v.ctx)));
      out.push(banner);
      const els = itemsIn(v.root);
      for (const it of v.items) {
        if (it.conflict) conflict = true;
        const el = els.get(it.id);
        if (!el) continue;
        const b = el.getBoundingClientRect();
        if (b.bottom < 0 || b.top > innerHeight) continue;
        const box = document.createElement("div");
        box.className = `box edited${it.conflict ? " conflict" : ""}`;
        Object.assign(box.style, { left: `${b.left}px`, top: `${b.top}px`, width: `${b.width}px`, height: `${b.height}px` });
        const tag = document.createElement("span");
        tag.className = "tag";
        tag.textContent = it.conflict ? `edited ${it.id} · server changed it` : `edited ${it.id}`;
        box.append(tag);
        out.push(box);
      }
    }
    this.editsButton.hidden = count === 0;
    this.editsButton.textContent = `✎ ${count}`;
    this.editsButton.dataset["conflict"] = String(conflict);
    const label = `${count} local edit${count === 1 ? "" : "s"}${conflict ? ", some changed by the server since" : ""}: show them`;
    this.editsButton.title = label;
    this.editsButton.setAttribute("aria-label", label);
    if (this.editsOpen && !count) this.closePanel(false);
    return out;
  }

  /** Shows the list of local edits in the panel. */
  showEdits(): void {
    const panel = this.panelHost();
    this.shown = null;
    this.shownApp = null;
    const { h, refresh } = this.handlers();
    const draw = (): void => {
      refresh();
      render(editsPanelView(this.editedNow(), h), panel);
    };
    this.healthOpen = false;
    this.editsOpen = true;
    this.gone = false;
    this.redrawPanel = draw;
    draw();
    panel.querySelector<HTMLButtonElement>("button.close")?.focus();
  }

  /** Closes the panel and, when focus says so, gives focus back. */
  private closePanel(focus = true): void {
    if (!this.panel) return;
    this.panel.remove();
    this.panel = null;
    this.redrawPanel = null;
    this.healthOpen = false;
    this.editsOpen = false;
    this.shown = null;
    this.shownApp = null;
    this.schedule();
    const back = this.focusBack;
    this.focusBack = null;
    if (!focus) return;
    if (back?.isConnected) back.focus();
    else (this.bar.hidden ? this.showButton : this.pickButton).focus();
  }
}

/** The attribute and value that name the view of el: its screen, or the view a dialog acts for. */
function viewKey(el: Element | undefined): [string, string] | null {
  const view = el ? closestDeep(el, "[data-hy-screen],[data-hy-for]") : null;
  if (!view) return null;
  const attr = view.hasAttribute("data-hy-for") ? "data-hy-for" : "data-hy-screen";
  return [attr, view.getAttribute(attr)!];
}

function findView(app: HalyardAppElement, [attr, value]: [string, string]): Element | null {
  return app.querySelector(`[${attr}="${CSS.escape(value)}"]`);
}

/** The item elements of a view by id, the first of each, looking into open shadow roots. */
function itemsIn(view: Element): Map<string, Element> {
  const out = new Map<string, Element>();
  const walk = (root: Element | ShadowRoot): void => {
    for (const el of root.querySelectorAll("*")) {
      if (el.matches(ITEM_SELECTOR)) {
        const id = el.getAttribute("data-hy-mark") || el.getAttribute("data-hy-id") || el.getAttribute("data-hy-input") || el.getAttribute("data-hy-form");
        if (id && !out.has(id)) out.set(id, el);
      }
      if (el.shadowRoot) walk(el.shadowRoot);
    }
  };
  walk(view);
  return out;
}

function button(text: string, onClick: (e: MouseEvent) => void): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = text;
  b.addEventListener("click", onClick);
  return b;
}

/** The innermost item or area element on an event's path inside a `<halyard-app>`. */
function itemIn(e: Event): Element | null {
  for (const n of e.composedPath()) {
    if (!(n instanceof Element)) continue;
    if (n.localName === "halyard-app") return null;
    if (!n.matches(ANY_SELECTOR)) continue;
    return appOf(n) ? n : null;
  }
  return null;
}

/** The `<halyard-app>` around an element, across shadow roots. */
function appOf(el: Element): HalyardAppElement | null {
  for (let n: Node | null = el; n; n = n.parentNode ?? (n instanceof ShadowRoot ? n.host : null)) {
    if (n instanceof Element && n.localName === "halyard-app") return typeof (n as HalyardAppElement).inspect === "function" ? (n as HalyardAppElement) : null;
  }
  return null;
}

/** Maps each id on the page to its type or kind, and `kind:<id>` to "block" or "markup". */
function typesOf(page: Page | undefined): Map<string, string> {
  const out = new Map<string, string>();
  for (const b of page?.blocks ?? []) {
    out.set(b.id, b.type);
    out.set(`kind:${b.id}`, "block");
  }
  for (const m of page?.markup ?? []) {
    out.set(m.id, m.kind);
    out.set(`kind:${m.id}`, "markup");
  }
  return out;
}

if (!customElements.get("hy-inspect-overlay")) customElements.define("hy-inspect-overlay", HyInspectOverlayElement);

/** The document's toolbar element, added on first use. */
export function inspectOverlay(): HyInspectOverlayElement {
  let el = document.querySelector<HyInspectOverlayElement>("hy-inspect-overlay");
  if (!el) {
    el = document.createElement("hy-inspect-overlay") as HyInspectOverlayElement;
    document.body.append(el);
  }
  return el;
}

if (typeof document !== "undefined") {
  if (document.body) inspectOverlay();
  else addEventListener("DOMContentLoaded", () => inspectOverlay(), { once: true });
}

declare global {
  interface HTMLElementTagNameMap {
    "hy-inspect-overlay": HyInspectOverlayElement;
  }
}
