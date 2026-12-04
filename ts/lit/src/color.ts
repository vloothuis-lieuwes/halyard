import { html, LitElement, nothing, type TemplateResult } from "lit";
import { createRef, ref } from "lit/directives/ref.js";
import type { InputRenderer } from "./renderers.js";
import { openModal } from "./modal.js";

/** A text-authoritative color input with an optional native picker. */
export class HyColorElement extends LitElement {
  static override properties = {
    fieldId: { attribute: false }, index: { attribute: false }, label: { attribute: false },
    required: { attribute: false }, value: { attribute: false }, choosing: { state: true },
  };
  fieldId = "";
  index = 0;
  label = "";
  required = false;
  value = "";
  private choosing = false;
  private readonly text = createRef<HTMLInputElement>();
  private readonly picker = createRef<HTMLInputElement>();
  private readonly dialog = createRef<HTMLDialogElement>();

  private dismiss(): void {
    this.dialog.value?.close();
    this.choosing = false;
  }

  protected override createRenderRoot(): HTMLElement { return this; }

  protected override render(): TemplateResult {
    const color = this.value.trim();
    const valid = /^#[0-9a-f]{6}$/i.test(color);
    return html`<input ${ref(this.text)} id=${this.fieldId} type="text" data-hy-input=${this.index}
        ?required=${this.required} .value=${this.value} aria-describedby=${valid ? nothing : `${this.fieldId}-guidance`}
        @input=${(e: Event) => { this.value = (e.target as HTMLInputElement).value; }} />
      <button type="button" aria-label=${`Choose ${this.label} color`} @click=${() => { this.choosing = true; }}>Choose color</button>
      ${this.choosing ? html`<dialog ${ref(this.dialog)} ${ref(openModal)} class="hy-dialog hy-color-dialog"
          aria-labelledby=${`${this.fieldId}-picker-title`}
          @cancel=${(e: Event) => { e.preventDefault(); e.stopPropagation(); this.dismiss(); }}>
        <h2 id=${`${this.fieldId}-picker-title`}>Choose ${this.label} color</h2>
        <label>Preview a color
          <input ${ref(this.picker)} type="color" aria-label=${`Preview ${this.label} color`}
            aria-describedby=${`${this.fieldId}-picker-help`} .value=${valid ? color : "#000000"}
            @input=${(e: Event) => e.stopPropagation()} @change=${(e: Event) => e.stopPropagation()} />
        </label>
        <p id=${`${this.fieldId}-picker-help`} class="hy-caption">Choose a color, then select Use color to apply it.</p>
        <div class="hy-buttons">
          <button type="button" @click=${() => this.dismiss()}>Cancel</button>
          <button type="button" aria-label=${`Use ${this.label} color`} @click=${() => {
            const text = this.text.value;
            const picker = this.picker.value;
            if (!text || !picker) return;
            const selected = picker.value;
            this.dismiss();
            if (text.value !== selected) {
              this.value = selected;
              text.value = selected;
              text.dispatchEvent(new Event("input", { bubbles: true }));
            }
          }}>Use color</button>
        </div>
      </dialog>` : nothing}
      ${valid ? nothing : html`<span id=${`${this.fieldId}-guidance`} class="hy-caption">${this.value ? "Enter a six-digit HEX color or choose a color." : "No color selected."}</span>`}`;
  }
}

if (!customElements.get("hy-color")) customElements.define("hy-color", HyColorElement);

/** Register explicitly for an application-specific input type with Renderers.input. */
export const colorInput: InputRenderer = (input, index, id, value) => html`
  <hy-color .fieldId=${id} .index=${index} .label=${input.label} .required=${input.required === true} .value=${value}></hy-color>`;
