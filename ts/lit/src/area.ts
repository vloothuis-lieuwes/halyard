import { html, render, nothing, type TemplateResult } from "lit";
import { ref } from "lit/directives/ref.js";
import { msg } from "./i18n.js";
import { openModal } from "./modal.js";

/** A vocabulary binds a trailing region to a dedicated block in the main
 * layout. The parent allocates space, independent of the region's content. */
export interface Area {
  block: string;
  type: string;
  drill: (available: number) => boolean;
  /** A page-level open action for a direct selection, never a submit. */
  initialAction?: string;
}

interface AreaView {
  id: string;
  area: Area;
  narrow: boolean;
  label: string;
  selected: boolean;
  current: boolean;
  hasPage: boolean;
  pane(): TemplateResult;
  activate(): void;
  back(): void;
  update(): void;
}

/** One mounted layout slot. Its page session belongs to the region tracker. */
class AreaSlot extends HTMLElement {
  private observer?: ResizeObserver;
  private width?: number;
  private options?: AreaView;
  private summary = false;

  connectedCallback(): void {
    this.content?.setConnected(true);
    const group = this.closest("[data-hy-area-group], .hy-placed, .hy-blocks");
    if (!group || !globalThis.ResizeObserver) return;
    this.observer = new ResizeObserver((entries) => {
      const width = entries[0]?.contentRect.width;
      if (!this.isConnected || !width || width === this.width) return;
      this.width = width;
      if (this.options && this.options.area.drill(width) !== this.hasAttribute("data-drill")) this.options.update();
    });
    this.observer.observe(group);
  }

  disconnectedCallback(): void {
    this.observer?.disconnect();
    this.observer = undefined;
    this.content?.setConnected(false);
  }

  private content?: import("lit").RootPart;

  present(v: AreaView): void {
    this.options = v;
    const drill = this.width === undefined ? v.narrow : v.area.drill(this.width);
    if (!drill || v.selected || !v.hasPage) this.summary = false;
    this.toggleAttribute("data-drill", drill);
    this.toggleAttribute("data-empty", !v.hasPage);
    this.content = render(!v.hasPage ? nothing : drill ? this.detail(v) : v.pane(), this);
  }

  private detail(v: AreaView) {
    const leave = () => {
      if (v.selected) v.back();
      else {
        this.summary = false;
        v.update();
        queueMicrotask(() => this.querySelector<HTMLButtonElement>(".hy-area-open")?.focus());
      }
    };
    if (v.selected ? !v.current : !this.summary) {
      return html`<button type="button" class="hy-area-open" @click=${() => {
        if (v.selected) v.activate();
        else this.summary = true;
        v.update();
      }}>${v.label}</button>`;
    }
    return html`<dialog class="hy-area-detail" aria-label=${v.label} ${ref(openModal)}
        @cancel=${(e: Event) => { e.preventDefault(); leave(); }}>
      <div class="hy-sheet-header">
        <button type="button" autofocus @click=${leave}>${msg("back")}</button>
        <span class="hy-sheet-title">${v.label}</span>
      </div>
      ${v.pane()}
    </dialog>`;
  }
}

if (!customElements.get("hy-area")) customElements.define("hy-area", AreaSlot);

/** The ref keeps the observer on the same element across live frames. */
export function areaView(v: AreaView) {
  return html`<hy-area data-hy-area=${v.id}
    @focusin=${() => { if (v.selected) v.activate(); }}
    ${ref((el) => { if (el instanceof AreaSlot) el.present(v); })}></hy-area>`;
}
