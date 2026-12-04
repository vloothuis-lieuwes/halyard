import { html, LitElement, nothing, type TemplateResult } from "lit";
import { createRef, ref } from "lit/directives/ref.js";
import type { InputRenderer } from "./renderers.js";

/** A text-authoritative color input with an optional native picker. */
export class HyColorElement extends LitElement {
  static override properties = {
    fieldId: { attribute: false }, index: { attribute: false }, label: { attribute: false },
    required: { attribute: false }, value: { attribute: false },
  };
  fieldId = "";
  index = 0;
  label = "";
  required = false;
  value = "";
  private readonly text = createRef<HTMLInputElement>();
  private readonly picker = createRef<HTMLInputElement>();

  protected override createRenderRoot(): HTMLElement { return this; }

  protected override render(): TemplateResult {
    const color = this.value.trim();
    const valid = /^#[0-9a-f]{6}$/i.test(color);
    return html`<input ${ref(this.text)} id=${this.fieldId} type="text" data-hy-input=${this.index}
        ?required=${this.required} .value=${this.value} aria-describedby=${valid ? nothing : `${this.fieldId}-guidance`}
        @input=${(e: Event) => { this.value = (e.target as HTMLInputElement).value; }} />
      <label>Preview a color
        <input ${ref(this.picker)} type="color" aria-label=${`Choose ${this.label} color`} aria-describedby=${`${this.fieldId}-picker-help`} .value=${valid ? color : "#000000"}
          @input=${(e: Event) => e.stopPropagation()} @change=${(e: Event) => e.stopPropagation()} />
      </label>
      <button type="button" aria-label=${`Use ${this.label} color`} @click=${() => {
        const text = this.text.value;
        const picker = this.picker.value;
        if (!text || !picker) return;
        this.value = picker.value;
        text.value = picker.value;
        text.dispatchEvent(new Event("input", { bubbles: true }));
      }}>Use color</button>
      <span id=${`${this.fieldId}-picker-help`} class="hy-caption">Choose a color, then select Use color to apply it.</span>
      ${valid ? nothing : html`<span id=${`${this.fieldId}-guidance`} class="hy-caption">${this.value ? "Enter a six-digit HEX color or choose a color." : "No color selected."}</span>`}`;
  }
}

if (!customElements.get("hy-color")) customElements.define("hy-color", HyColorElement);

/** Register explicitly for an application-specific input type with Renderers.input. */
export const colorInput: InputRenderer = (input, index, id, value) => html`
  <hy-color .fieldId=${id} .index=${index} .label=${input.label} .required=${input.required === true} .value=${value}></hy-color>`;
