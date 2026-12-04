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

  protected override createRenderRoot(): HTMLElement { return this; }

  protected override render(): TemplateResult {
    const color = this.value.trim();
    const valid = /^#[0-9a-f]{6}$/i.test(color);
    return html`<input ${ref(this.text)} id=${this.fieldId} type="text" data-hy-input=${this.index}
        ?required=${this.required} .value=${this.value} aria-describedby=${valid ? nothing : `${this.fieldId}-guidance`}
        @input=${(e: Event) => { this.value = (e.target as HTMLInputElement).value; }} />
      <label>Choose a color
        <input type="color" aria-label=${`Choose ${this.label} color`} .value=${valid ? color : "#000000"}
          @input=${(e: Event) => {
            this.value = (e.target as HTMLInputElement).value;
            // Make the authoritative input current before this event reaches the form.
            if (this.text.value) this.text.value.value = this.value;
          }} />
      </label>
      ${valid ? nothing : html`<span id=${`${this.fieldId}-guidance`} class="hy-caption">${this.value ? "Enter a six-digit HEX color or choose a color." : "No color selected."}</span>`}`;
  }
}

if (!customElements.get("hy-color")) customElements.define("hy-color", HyColorElement);

/** Register explicitly for an application-specific input type with Renderers.input. */
export const colorInput: InputRenderer = (input, index, id, value) => html`
  <hy-color .fieldId=${id} .index=${index} .label=${input.label} .required=${input.required === true} .value=${value}></hy-color>`;
