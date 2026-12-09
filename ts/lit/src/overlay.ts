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
import type { Page } from "@sourcehaven/halyard";
import { render } from "lit";
import type { HalyardAppElement } from "./app.js";
import { closestDeep, ITEM_SELECTOR, NAV_SELECTOR, type Inspection } from "./inspect.js";
import { PANEL_STYLE, panelView } from "./panel.js";

/** Elements that stand for an area: a screen, a region column, an empty region, the shell navigation. */
const AREA_SELECTOR = "[data-hy-screen],.hy-region-empty,.hy-sidebar";
/** Everything the toolbar can outline or pick. */
const ANY_SELECTOR = `${ITEM_SELECTOR},${NAV_SELECTOR},${AREA_SELECTOR}`;

const STYLE = `
:host { all: initial; }
.layer { position: fixed; inset: 0; pointer-events: none; z-index: 2147483646; font: 11px/1.3 ui-monospace, SFMono-Regular, Menlo, monospace; }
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
.bar button[aria-pressed="true"] { background: #1d6fd8; border-color: #1d6fd8; color: #fff; }
.bar button:focus-visible, .show:focus-visible { outline: 2px solid #6aa6ff; outline-offset: 1px; }
${PANEL_STYLE}`;

/** Events a pick takes from the page, so the app does not act on them. */
const PICK_EVENTS = ["pointerdown", "mousedown", "pointerup", "mouseup", "click", "dblclick", "contextmenu"] as const;

/** The `<hy-inspect-overlay>` element: one per document. */
export class HyInspectOverlayElement extends HTMLElement {
  private readonly root: ShadowRoot;
  private readonly layer: HTMLDivElement;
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
  private readonly observer = new MutationObserver(() => ((this.changed = true), this.schedule()));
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
    this.bar.append(name, this.outlineButton, this.pickButton, hide);
    this.showButton = button("HY", () => {
      this.setHidden(false);
      this.outlineButton.focus();
    });
    this.showButton.className = "show";
    this.showButton.setAttribute("aria-label", "Show the Halyard toolbar");
    this.showButton.hidden = true;

    this.root.append(this.layer, this.bar, this.showButton);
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
    this.observer.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["data-hy-id", "data-hy-mark", "class", "open"] });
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

  private setHidden(hidden: boolean): void {
    if (hidden) {
      this.pick(false);
      this.toggle(false);
      this.closePanel(false);
    }
    this.bar.hidden = hidden;
    this.showButton.hidden = !hidden;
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
          // The sidebar is an area only while it shows the shell navigation; leading regions outline themselves.
          if (el.matches(".hy-sidebar") && !el.querySelector(NAV_SELECTOR)) continue;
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
    this.boxes.replaceChildren(...boxes);
    if (panel && this.shown && !this.gone && this.moved(this.shown)) {
      this.gone = true;
      this.redrawPanel?.(true);
    }
    // A modal dialog makes everything outside it inert and draws over it, so the toolbar moves into it.
    const home = modal ?? document.body;
    if (this.parentNode !== home) home.append(this);
  }

  /** A box with a tag for one item, nav entry or area element, or null when it names nothing. */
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
    if (el.matches(NAV_SELECTOR)) {
      const nav = app.inspect(el, { brief: true })["0 nav"];
      return nav ? { kind: "nav", label: `nav ${nav.path}${nav.region ? ` in ${nav.region}` : ""}${nav.key ? `  [${nav.key}]` : ""}` } : null;
    }
    if (el.matches(".hy-sidebar")) return { kind: "area", label: "shell navigation" };
    if (el.matches(".hy-region-empty")) return { kind: "area", label: `region ${el.getAttribute("data-hy-region") ?? ""}  (empty)` };
    if (el.matches("[data-hy-screen]")) {
      const page = app.inspect(el, { brief: true })["1 page"];
      if (!page) return null;
      const where = page.region ? `region ${page.region}` : "screen";
      return { kind: "area", label: `${where} ${page.path}${page.lens ? `  lens ${page.lens}` : ""}${page.stale ? "  (held)" : ""}` };
    }
    const view = el.closest("[data-hy-screen],[data-hy-for]");
    if (!view) return null;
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
  private showFor(app: HalyardAppElement, el: Element): void {
    this.shown = el;
    const i = app.inspect(el);
    this.shownPosition = i["1 page"]?.position ?? "";
    this.shownPath = i["1 page"]?.path ?? "";
    this.show(i, app, el);
  }

  /** Shows an inspection in the panel; a pick in it shows another item of the same view. */
  private show(i: Inspection, app?: HalyardAppElement, el?: Element): void {
    let panel = this.panel;
    if (!panel) {
      const active = document.activeElement;
      this.focusBack = active instanceof HTMLElement && !this.contains(active) ? active : null;
      panel = document.createElement("div");
      panel.className = "panel-host";
      panel.addEventListener("keydown", (e) => {
        if (e.key !== "Escape") return;
        e.preventDefault();
        e.stopPropagation();
        this.closePanel();
      });
      this.layer.append(panel);
      this.panel = panel;
    }
    // The view is found again on each pick, since a new frame may replace its elements.
    const key = viewKey(el);
    const items = (): Map<string, Element> => {
      const view = app && key ? findView(app, key) : null;
      return view ? itemsIn(view) : new Map();
    };
    let known = items();
    const draw = (gone: boolean): void => {
      if (!gone) known = items();
      render(
        panelView(
          i,
          {
            has: (id) => known.has(id),
            pick: (id) => {
              const target = items().get(id);
              if (app && target) this.showFor(app, target);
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
          },
          gone,
        ),
        panel,
      );
    };
    this.gone = false;
    this.redrawPanel = draw;
    draw(false);
    this.schedule();
    panel.querySelector<HTMLButtonElement>("button.close")?.focus();
  }

  /** Closes the panel and, when focus says so, gives focus back. */
  private closePanel(focus = true): void {
    if (!this.panel) return;
    this.panel.remove();
    this.panel = null;
    this.redrawPanel = null;
    this.shown = null;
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

/** The innermost item, nav entry or area element on an event's path inside a `<halyard-app>`. */
function itemIn(e: Event): Element | null {
  for (const n of e.composedPath()) {
    if (!(n instanceof Element)) continue;
    if (n.localName === "halyard-app") return null;
    if (!n.matches(ANY_SELECTOR) || (n.matches(".hy-sidebar") && !n.querySelector(NAV_SELECTOR))) continue;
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
