/**
 * Finding the element of each drawn block and markup entry (design
 * item-elements). Core marks it with `data-hy-id`, whatever a vocabulary
 * renderer draws, so focus, scroll, keys and the inspector find it.
 *
 * Two sources, both read on demand by {@link markItems}:
 *
 * 1. Parts: `host.block` draws a view through the {@link item} directive,
 *    which records the Lit part it fills. The elements of that part stand
 *    for the block.
 * 2. Inference: an element that a lens draws itself stands for an item
 *    when one of its `data-*` attributes holds the item's id, and that
 *    attribute holds an item id wherever it appears in the view.
 *
 * Elements core marks this way also carry `data-hy-found`; a later pass
 * corrects them. An element with `data-hy-id` and no `data-hy-found` was
 * drawn so by core or a renderer, and is never changed.
 */
import type { Page } from "@sourcehaven/halyard";
import type { ReactiveElement } from "lit";
import { AsyncDirective, directive, type ChildPart, type DirectiveParameters, type PartInfo, PartType } from "lit/async-directive.js";

/** The attribute core sets on elements it found. */
const FOUND = "data-hy-found";

/** Core's own data attributes. They never name the element's item. */
const CORE_ATTRS = new Set([
  "data-hy-id",
  FOUND,
  "data-hy-for",
  "data-hy-form",
  "data-hy-format",
  "data-hy-input",
  "data-hy-input-part",
  "data-hy-mark",
  "data-hy-menu",
  "data-hy-region",
  "data-hy-region-type",
  "data-hy-screen",
  "data-hy-step",
  "data-hy-text",
  "data-hy-vocabulary",
]);

/** Elements that hold another view's items. A pass does not enter them. */
const VIEW_SELECTOR = "[data-hy-screen],[data-hy-for]";

/** Elements whose content is not shown to the user: copies there stand for nothing. */
const HIDDEN_SELECTOR = "[aria-hidden=true],[hidden],[inert]";

/** A value that is a whole number. */
const NUMERIC = /^\d+$/;

/** What a user can focus. */
export const FOCUSABLE = "button,a[href],input,select,textarea,summary,[tabindex]";

/** The part each {@link item} directive fills, by the part's start node, with its block id. */
const parts = new WeakMap<Node, { id: string; part: ChildPart }>();

class ItemDirective extends AsyncDirective {
  private part: ChildPart;
  private id = "";

  constructor(info: PartInfo) {
    super(info);
    if (info.type !== PartType.CHILD) throw new Error("halyard: item() is a child value");
    this.part = info as ChildPart;
  }

  render(id: string, view: unknown): unknown {
    this.id = id;
    return view;
  }

  override update(part: ChildPart, [id, view]: DirectiveParameters<this>): unknown {
    this.part = part;
    this.id = id;
    if (part.startNode) parts.set(part.startNode, { id, part });
    return view;
  }

  protected override disconnected(): void {
    const n = this.part.startNode;
    if (n && parts.get(n)?.part === this.part) parts.delete(n);
  }

  protected override reconnected(): void {
    if (this.part.startNode) parts.set(this.part.startNode, { id: this.id, part: this.part });
  }
}

/**
 * The view of block id, as a directive value whose elements core finds. It adds no
 * element and no node: the part Lit already keeps is recorded, so it fits
 * in any parent, such as `<tbody>`, with no box, role or tab stop.
 */
export const item = directive(ItemDirective);

/**
 * Marks the elements of the items of page drawn under root with
 * `data-hy-id`. It writes only what changed, so a second pass makes no
 * mutations. root is a screen, a region column or a dialog.
 */
export function markItems(root: Element, page: Page | null | undefined): void {
  const ids = new Set<string>();
  const blocks = new Set<string>();
  for (const b of page?.blocks ?? []) ids.add(b.id), blocks.add(b.id);
  for (const m of page?.markup ?? []) ids.add(m.id);
  const inView = (n: Node): boolean => {
    const v = (n instanceof Element ? n : n.parentElement)?.closest(VIEW_SELECTOR);
    return !v || v === root;
  };
  const shown = (el: Element): boolean => {
    for (let n: Element | null = el; n && n !== root; n = n.parentElement) {
      if (n.matches(HIDDEN_SELECTOR) || (n as HTMLElement).style?.display === "none") return false;
    }
    return true;
  };
  const all = [...root.querySelectorAll("*")].filter(inView);
  const want = new Map<Element, string>();
  // 1. Inference. An attribute name counts only when every value it has in the view is an item id.
  const seen = new Map<string, { ok: boolean; n: number; values: Set<string> }>();
  for (const el of all) {
    for (const a of el.attributes) {
      if (!a.name.startsWith("data-") || CORE_ATTRS.has(a.name)) continue;
      const v = seen.get(a.name) ?? { ok: true, n: 0, values: new Set<string>() };
      v.ok &&= ids.has(a.value);
      v.n++;
      v.values.add(a.value);
      seen.set(a.name, v);
    }
  }
  const names = new Set<string>();
  for (const [name, v] of seen) {
    if (!v.ok) continue;
    // Numbers are also depths, rows, columns and steps: numeric values count only when each names one element, and there are two or more.
    if ([...v.values].every((x) => NUMERIC.test(x)) && (v.values.size < 2 || v.values.size < v.n)) continue;
    names.add(name);
  }
  // In document order, so an ancestor is seen before its descendants.
  for (const el of all) {
    if ((el.hasAttribute("data-hy-id") && !el.hasAttribute(FOUND)) || !shown(el)) continue;
    let id: string | null = null;
    for (const a of el.attributes) if (names.has(a.name)) id ??= a.value;
    // The outermost element of an item stands for it; one inside it is a part. Nothing stands for an item inside another block.
    if (id !== null && !within(el.parentElement, root, id, blocks, want)) want.set(el, id);
  }
  // 2. Parts of host.block. Core drew the block there, so they override inference.
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_COMMENT);
  for (let c = walker.nextNode(); c; c = walker.nextNode()) {
    const p = parts.get(c);
    if (!p || !ids.has(p.id) || !inView(c)) continue;
    const els: Element[] = [];
    for (let n = c.nextSibling; n && n !== p.part.endNode; n = n.nextSibling) if (n instanceof Element) els.push(n);
    const parent = c.parentElement;
    if (els.length === 0 && parent && parent !== root && soleContent(parent, c, p.part.endNode) && !want.has(parent) && !parent.hasAttribute("data-hy-id")) {
      // A view with no element of its own: its parent stands for the block when it holds nothing else.
      els.push(parent);
    }
    for (const el of els) {
      // An element a lens drew around the part already stands for the block.
      if (standsFor(el.parentElement, root, p.id, want)) continue;
      if ((!el.hasAttribute("data-hy-id") || el.hasAttribute(FOUND)) && shown(el)) want.set(el, p.id);
    }
  }
  for (const [el, id] of want) {
    if (el.getAttribute("data-hy-id") !== id) el.setAttribute("data-hy-id", id);
    if (!el.hasAttribute(FOUND)) el.setAttribute(FOUND, "");
  }
  for (const el of root.querySelectorAll(`[${FOUND}]`)) {
    if (want.has(el) || !inView(el)) continue;
    el.removeAttribute("data-hy-id");
    el.removeAttribute(FOUND);
  }
}

/** Whether parent holds nothing but the part from start to end: no element and no text outside it. */
function soleContent(parent: Element, start: Node, end: Node | null): boolean {
  let inside = false;
  for (const n of parent.childNodes) {
    if (n === start) inside = true;
    else if (n === end) inside = false;
    else if (!inside && (n instanceof Element || (n instanceof Text && n.data.trim()))) return false;
  }
  return true;
}

/** The id el stands for: found in this pass, or drawn; undefined for none. */
function idOf(el: Element, want: ReadonlyMap<Element, string>): string | undefined {
  const w = want.get(el);
  if (w !== undefined) return w;
  return el.hasAttribute(FOUND) ? undefined : (el.getAttribute("data-hy-id") ?? undefined);
}

/** Whether el or an ancestor below root stands for id. */
function standsFor(el: Element | null, root: Element, id: string, want: ReadonlyMap<Element, string>): boolean {
  for (let n = el; n && n !== root; n = n.parentElement) if (idOf(n, want) === id) return true;
  return false;
}

/** Whether el or an ancestor below root stands for id, or for a block other than id. */
function within(el: Element | null, root: Element, id: string, blocks: ReadonlySet<string>, want: ReadonlyMap<Element, string>): boolean {
  for (let n = el; n && n !== root; n = n.parentElement) {
    const at = idOf(n, want);
    if (at !== undefined && (at === id || blocks.has(at))) return true;
  }
  return false;
}

/** The element that stands for item id under root, after marking root, or null. */
export function itemElement(root: Element, page: Page | null | undefined, id: string): HTMLElement | null {
  markItems(root, page);
  for (const el of root.querySelectorAll<HTMLElement>(`[data-hy-id="${CSS.escape(id)}"]`)) {
    const v = el.closest(VIEW_SELECTOR);
    if (!v || v === root) return el;
  }
  return null;
}

/** What takes the keyboard focus for an item element: itself, else its first focusable descendant; null when it has none. */
export function focusTarget(el: HTMLElement): HTMLElement | null {
  return el.matches(FOCUSABLE) ? el : el.querySelector<HTMLElement>(FOCUSABLE);
}

/**
 * The arrow-key stops of the items under root, after marking it, one per
 * item in document order. An element with `data-hy-id` and a `tabindex`
 * stops, as core's rows do. An element core found for a block stops at its
 * first focusable element that belongs to no other item.
 */
export function keyStops(root: Element, page: Page | null | undefined): { id: string; to: HTMLElement }[] {
  markItems(root, page);
  const blocks = new Set((page?.blocks ?? []).map((b) => b.id));
  const seen = new Set<string>();
  const out: { id: string; to: HTMLElement }[] = [];
  for (const el of root.querySelectorAll<HTMLElement>("[data-hy-id]")) {
    const id = el.getAttribute("data-hy-id")!;
    const v = el.closest(VIEW_SELECTOR);
    if (seen.has(id) || (v && v !== root)) continue;
    let to: HTMLElement | null = el.hasAttribute("tabindex") ? el : null;
    if (!to && el.hasAttribute(FOUND) && blocks.has(id)) {
      const f = focusTarget(el);
      if (f && f.closest("[data-hy-id]")?.getAttribute("data-hy-id") === id) to = f;
    }
    if (!to) continue;
    seen.add(id);
    out.push({ id, to });
  }
  return out;
}

/**
 * Resolves once no element under root waits to render, such as a lens's
 * custom element that renders after the app's own update. Each render may
 * add elements, so it waits four rounds at most; after that it resolves
 * and the caller looks at what is drawn.
 */
export async function drawn(root: Element): Promise<void> {
  for (let i = 0; i < 4; i++) {
    const pending = [...root.querySelectorAll("*")].filter((el) => (el as Partial<ReactiveElement>).isUpdatePending === true) as ReactiveElement[];
    if (!pending.length) return;
    await Promise.all(pending.map((el) => el.updateComplete));
  }
}
