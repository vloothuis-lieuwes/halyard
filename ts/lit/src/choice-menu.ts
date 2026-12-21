import { html, nothing, type TemplateResult } from "lit";
import { styleMap } from "lit/directives/style-map.js";

type Option = { label: string; value: string; color: string | null };

/** A single-choice menu. Keep the options in the form's DOM, with the
 * popover in the top layer so a scrolling panel never clips them. */
export function choiceMenu(id: string, block: string, label: string, options: Option[], value: string, set: (v: string, button: HTMLButtonElement) => void): TemplateResult {
  const selected = options.find(o => o.value === value);
  const dot = (o?: Option) => html`<span aria-hidden="true" class="hy-choice-dot"
    style=${styleMap({ background: o?.color ? `var(--${o.color}-fg)` : "transparent" })}></span>`;
  const show = (button: HTMLElement) => {
    const menu = button.nextElementSibling as HTMLElement;
    if (menu.matches(":popover-open")) return menu.hidePopover();
    const r = button.getBoundingClientRect();
    menu.style.maxHeight = "";
    menu.showPopover();
    const below = innerHeight - r.bottom;
    const up = below < menu.offsetHeight + 8 && r.top > below;
    menu.style.maxHeight = Math.max(48, Math.min(320, (up ? r.top : below) - 12)) + "px";
    menu.style.left = Math.max(4, Math.min(r.left, innerWidth - menu.offsetWidth - 4)) + "px";
    menu.style.top = (up ? r.top - menu.offsetHeight - 4 : r.bottom + 4) + "px";
    (menu.querySelector<HTMLElement>('[aria-checked=true]') ?? menu.querySelector("button"))?.focus();
  };
  const key = (e: KeyboardEvent) => {
    const menu = e.currentTarget as HTMLElement;
    const items = Array.from(menu.querySelectorAll("button"));
    const n = items.indexOf(e.target as HTMLButtonElement);
    const trigger = menu.previousElementSibling as HTMLElement;
    if (e.key === "Escape" || e.key === "Tab") {
      menu.hidePopover();
      trigger.focus();
      if (e.key === "Tab") return;
    } else if (e.key === "Home") items[0]?.focus();
    else if (e.key === "End") items.at(-1)?.focus();
    else if (e.key === "ArrowUp" || e.key === "ArrowDown") items[(n + (e.key === "ArrowUp" ? -1 : 1) + items.length) % items.length]?.focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return html`<div class="hy-choice-picker" data-hy-input=${block}>
    <button id=${id} type="button" class="hy-choice-trigger" aria-haspopup="menu" aria-controls=${id+"-options"}
      aria-expanded="false" aria-label=${label+" "+(selected?.label ?? "")}
      popovertarget=${id+"-options"} @click=${(e: Event) => { e.preventDefault(); show(e.currentTarget as HTMLElement); }}
      @keydown=${(e: KeyboardEvent) => { if (["ArrowDown","ArrowUp"].includes(e.key)) { e.preventDefault(); e.stopPropagation(); show(e.currentTarget as HTMLElement); } }}>
      ${dot(selected)}${selected?.label}<span aria-hidden="true" class="hy-choice-arrow">▾</span>
    </button>
    <div popover="auto" class="hy-choice-menu" id=${id+"-options"} role="menu" aria-label=${label}
      @toggle=${(e: ToggleEvent) => (e.currentTarget as HTMLElement).previousElementSibling?.setAttribute("aria-expanded", String(e.newState === "open"))}
      @keydown=${key}>${options.map(o => html`<button role="menuitemradio" type="button" tabindex="-1"
        aria-checked=${String(o.value === value)} @click=${(e: Event) => {
          const menu = (e.currentTarget as HTMLElement).parentElement!;
          const button = menu.previousElementSibling as HTMLButtonElement;
          menu.hidePopover();
          button.focus();
          if (value !== o.value) {
            set(o.value, button);
            button.dispatchEvent(new Event("input", { bubbles: true }));
          }
        }}>${dot(o)}${o.label}${o.value === value ? html`<span aria-hidden="true">✓</span>` : nothing}</button>`)}</div>
  </div>`;
}
