import { isQuote, quoteValues, type Action, type QuoteValues } from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import type { DirectiveResult } from "lit/directive.js";
import { ref } from "lit/directives/ref.js";
import type { PageContext } from "./context.js";
import { t } from "./views.js";

/**
 * The text selection of the quote gesture (spec 6.4). A view marks the
 * element that shows a block's text with {@link quoteTarget}. While the
 * user's text selection lies inside one such element and the block has a
 * quote action, a floating button offers it. Selecting sends nothing.
 */

interface Target {
  ctx: PageContext;
  block: string;
}

/** A text selection inside one block's displayed text. */
export interface Quoted extends Target {
  values: QuoteValues;
  action: Action;
  rect: { top: number; left: number; bottom: number };
}

const targets = new WeakMap<Element, Target>();

/** A directive for the element that shows block's text, so the user can quote from it. */
export function quoteTarget(ctx: PageContext, block: string): DirectiveResult {
  return ref((el) => {
    if (el) targets.set(el, { ctx, block });
  });
}

/** The quote action of block id, if the block offers one (spec 6.4). */
export function quoteAction(ctx: PageContext, block: string): Action | null {
  return ctx.blockActions(block).find(isQuote) ?? null;
}

function textElement(n: Node | null): Element | null {
  const el = n instanceof Element ? n : (n?.parentElement ?? null);
  return el?.closest("[data-hy-text]") ?? null;
}

/** Reads the current text selection: the block, the values and where it is, or null when it is not inside one block's text. */
export function readSelection(sel: Selection | null): Quoted | null {
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return null;
  const range = sel.getRangeAt(0);
  const el = textElement(range.startContainer);
  if (!el || el !== textElement(range.endContainer)) return null;
  const target = targets.get(el);
  if (!target) return null;
  const action = quoteAction(target.ctx, target.block);
  if (!action) return null;
  const before = document.createRange();
  before.setStart(el, 0);
  before.setEnd(range.startContainer, range.startOffset);
  const from = before.toString().length;
  const values = quoteValues(el.textContent ?? "", from, from + range.toString().length);
  if (!values) return null;
  // Some test DOMs have no client rects for a range; the button then sits at the top.
  const r = typeof range.getBoundingClientRect === "function" ? range.getBoundingClientRect() : { top: 0, left: 0, bottom: 0 };
  return { ...target, values, action, rect: { top: r.top, left: r.left, bottom: r.bottom } };
}

/**
 * Follows the document's text selection for the floating quote button. A
 * menu that takes the selection away keeps it from just before it opened,
 * for the quote twin (spec 6.4).
 */
export class QuoteTracker {
  current: Quoted | null = null;
  private frozen: Quoted | null = null;

  constructor(private readonly changed: () => void) {}

  private readonly onChange = (): void => {
    const next = readSelection(document.getSelection());
    if (next === null && this.current === null) return;
    this.current = next;
    this.changed();
  };

  private readonly onMenu = (e: Event): void => {
    if ((e.target as Element | null)?.closest?.(".hy-menu")) this.frozen = this.current;
  };

  connect(): void {
    document.addEventListener("selectionchange", this.onChange);
    document.addEventListener("pointerdown", this.onMenu, true);
    document.addEventListener("focusin", this.onMenu, true);
  }

  disconnect(): void {
    document.removeEventListener("selectionchange", this.onChange);
    document.removeEventListener("pointerdown", this.onMenu, true);
    document.removeEventListener("focusin", this.onMenu, true);
  }

  /** The values of the text selection in block of ctx, from before a menu opened or now; null when there is none. */
  take(ctx: PageContext, block: string): QuoteValues | null {
    const q = this.frozen ?? this.current;
    this.frozen = null;
    return q && q.ctx === ctx && q.block === block ? q.values : null;
  }

  /** The floating button over the selection. It does not take focus, so the selection stays. */
  button(): TemplateResult | typeof nothing {
    const q = this.current;
    if (!q) return nothing;
    const top = Math.max(0, q.rect.top - 36);
    return html`<button type="button" class="hy-quote-button" tabindex="-1" style="top:${top}px;left:${Math.max(0, q.rect.left)}px"
      @mousedown=${(e: Event) => e.preventDefault()}
      @click=${() => {
        this.current = null;
        q.ctx.perform(q.action, q.block, { values: q.values });
        document.getSelection()?.removeAllRanges();
        this.changed();
      }}>${t(q.action.label)}</button>`;
  }
}

/** The one tracker of the document; the app connects it. */
export const quotes = new QuoteTracker(() => {
  for (const f of listeners) f();
});
const listeners = new Set<() => void>();

/** Calls f when the floating button changes. Returns a function that stops it. */
export function onQuoteChange(f: () => void): () => void {
  listeners.add(f);
  return () => listeners.delete(f);
}
