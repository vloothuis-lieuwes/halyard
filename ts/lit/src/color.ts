import { msg } from "./i18n.js";
import { html, LitElement, nothing, type TemplateResult } from "lit";
import { createRef, ref } from "lit/directives/ref.js";
import type { InputRenderer } from "./renderers.js";
import { openModal } from "./modal.js";

/** A text-authoritative color input with an optional native picker. */
export class HyColorElement extends LitElement {
  static override properties = {
    fieldId: { attribute: false }, label: { attribute: false },
    required: { attribute: false }, placeholder: { attribute: false }, value: { attribute: false }, keep: { attribute: false }, choosing: { state: true },
  };
  fieldId = "";
  label = "";
  required = false;
  /** Example text inside the empty field (spec 6.5). */
  placeholder = "";
  value = "";
  /** Keeps the input after a pick, in an autosave form (spec 6.5.4). */
  keep: () => void = () => {};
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
    return html`<input ${ref(this.text)} id=${this.fieldId} type="text"
        ?required=${this.required} placeholder=${this.placeholder || nothing} .value=${this.value} aria-describedby=${valid ? nothing : `${this.fieldId}-guidance`}
        @input=${(e: Event) => { this.value = (e.target as HTMLInputElement).value; }} />
      <button type="button" aria-label=${msg("chooseColorOf", this.label)} @click=${() => { this.choosing = true; }}>${msg("chooseColor")}</button>
      ${this.choosing ? html`<dialog ${ref(this.dialog)} ${ref(openModal)} class="hy-dialog hy-color-dialog"
          aria-labelledby=${`${this.fieldId}-picker-title`}
          @cancel=${(e: Event) => { e.preventDefault(); e.stopPropagation(); this.dismiss(); }}>
        <h2 id=${`${this.fieldId}-picker-title`}>Choose ${this.label} color</h2>
        <label>Preview a color
          <input ${ref(this.picker)} type="color" aria-label=${`Preview ${this.label} color`}
            aria-describedby=${`${this.fieldId}-picker-help`} .value=${valid ? color : "#000000"}
            @input=${(e: Event) => e.stopPropagation()} @change=${(e: Event) => e.stopPropagation()} />
        </label>
        <p id=${`${this.fieldId}-picker-help`} class="hy-caption">${msg("colorHelp")}</p>
        <div class="hy-buttons">
          <button type="button" @click=${() => this.dismiss()}>${msg("cancel")}</button>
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
              this.keep();
            }
          }}>${msg("useColor")}</button>
        </div>
      </dialog>` : nothing}
      ${valid ? nothing : html`<span id=${`${this.fieldId}-guidance`} class="hy-caption">${this.value ? msg("colorGuidance") : msg("noColor")}</span>`}`;
  }
}

if (!customElements.get("hy-color")) customElements.define("hy-color", HyColorElement);

/** A control for an app input type whose value is `#rrggbb`; register it with Renderers.input. */
export const colorInput: InputRenderer = (c) => html`
  <hy-color .fieldId=${c.id} .label=${c.label} .required=${c.props.required} .placeholder=${c.props.placeholder}
    .value=${c.value} .keep=${c.keep}></hy-color>`;
