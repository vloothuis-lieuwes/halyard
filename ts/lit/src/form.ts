import { isQueryForm, type Input } from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { ref } from "lit/directives/ref.js";
import type { FormRequest, PageContext } from "./context.js";
import { describe, t } from "./views.js";

/** Today as `YYYY-MM-DD` in the user's time zone. */
export function today(d = new Date()): string {
  const pad = (n: number, w = 2): string => String(n).padStart(w, "0");
  return `${pad(d.getFullYear(), 4)}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function codePoints(s: string): number {
  let n = 0;
  for (const _ of s) n++;
  return n;
}

function initialText(i: Input): string {
  if (i.type === "date") return typeof i.value === "string" ? i.value : i.required ? today() : "";
  if (i.type === "number") return typeof i.value === "number" && Number.isFinite(i.value) ? String(i.value) : "";
  return typeof i.value === "string" ? i.value : (describe(i.value) ?? "");
}

function isChecked(i: Input, value: string): boolean {
  return Array.isArray(i.value) && i.value.includes(value);
}

/**
 * Reads and checks the values of a form (spec 6.5). Hints are advisory: a
 * hint the client cannot evaluate is ignored. `pattern` is always ignored,
 * because browsers have no linear-time regular expression engine.
 * Returns the values, or the messages per input index.
 */
export function readForm(
  form: HTMLFormElement,
  inputs: Input[],
  query: boolean,
): { values: Record<string, unknown> } | { errors: Record<number, string> } {
  const values: Record<string, unknown> = {};
  const errors: Record<number, string> = {};
  inputs.forEach((input, i) => {
    const els = [...form.querySelectorAll<HTMLInputElement>(`[data-hy-input="${i}"]`)];
    const el = els[0];
    if (!el) return;
    switch (input.type) {
      case "boolean":
        values[input.name] = el.checked;
        return;
      case "multichoice": {
        const list = els.filter((e) => e.checked).map((e) => e.value);
        if (input.required && list.length === 0) errors[i] = "Choose at least one.";
        values[input.name] = list;
        return;
      }
      case "number": {
        const text = el.value.trim();
        if (text === "") {
          if (input.required) errors[i] = "Fill this in.";
          else if (query) values[input.name] = "";
          return;
        }
        const n = Number(text);
        if (!Number.isFinite(n)) errors[i] = "Enter a number.";
        else if (typeof input.min === "number" && n < input.min) errors[i] = `At least ${input.min}.`;
        else if (typeof input.max === "number" && n > input.max) errors[i] = `At most ${input.max}.`;
        else if (typeof input.step === "number" && input.step > 0) {
          const k = (n - (input.min ?? 0)) / input.step;
          if (Math.abs(k - Math.round(k)) > 1e-9) errors[i] = `Use steps of ${input.step}.`;
        }
        // A query form sends every value as text (spec 6.5.1).
        values[input.name] = query ? text : n;
        return;
      }
      default: {
        const text = el.value;
        if (input.required && text.trim() === "") errors[i] = input.type === "choice" ? "Choose one." : "Fill this in.";
        else if ((input.type === "text" || input.type === "longtext") && text !== "") {
          const n = codePoints(text);
          if (typeof input.minLength === "number" && n < input.minLength) errors[i] = `At least ${input.minLength} characters.`;
          else if (typeof input.maxLength === "number" && n > input.maxLength) errors[i] = `At most ${input.maxLength} characters.`;
        }
        values[input.name] = text;
      }
    }
  });
  return Object.keys(errors).length ? { errors } : { values };
}

function control(input: Input, i: number, id: string): TemplateResult {
  const required = input.required === true;
  switch (input.type) {
    case "longtext":
      return html`<textarea id=${id} data-hy-input=${i} rows="4" ?required=${required} .value=${initialText(input)}></textarea>`;
    case "choice": {
      const choices = input.choices ?? [];
      const v = initialText(input);
      const none = !choices.some((c) => c.value === "");
      return html`<select id=${id} data-hy-input=${i} ?required=${required}>
        ${none ? html`<option value="" ?selected=${v === ""}>${required ? "Choose" : "None"}</option>` : nothing}
        ${choices.map((c) => html`<option .value=${c.value} ?selected=${c.value === v}>${c.label}</option>`)}
      </select>`;
    }
    case "multichoice":
      return html`<div class="hy-choices" role="group" aria-labelledby=${id}>
        ${(input.choices ?? []).map(
          (c) => html`<label class="hy-check"><input type="checkbox" data-hy-input=${i} .value=${c.value} ?checked=${isChecked(input, c.value)} />
            ${t(c.label)}</label>`,
        )}
      </div>`;
    case "boolean":
      return html`<input id=${id} type="checkbox" data-hy-input=${i} ?checked=${input.value === true} />`;
    case "date":
      return html`<input id=${id} type="date" data-hy-input=${i} ?required=${required} .value=${initialText(input)} />`;
    case "number":
      return html`<input id=${id} type="text" inputmode="decimal" data-hy-input=${i} ?required=${required} .value=${initialText(input)} />`;
    default:
      return html`<input id=${id} type="text" data-hy-input=${i} ?required=${required} .value=${initialText(input)} />`;
  }
}

/** The modal dialog of a form request. */
export function formDialog(ctx: PageContext, req: FormRequest): TemplateResult {
  const prefix = req.id;
  const query = isQueryForm(req.action);
  const close = (): void => {
    ctx.form = null;
    ctx.update();
  };
  const submit = (e: SubmitEvent): void => {
    e.preventDefault();
    if (req.busy) return;
    const res = readForm(e.target as HTMLFormElement, req.inputs, query);
    if ("errors" in res) {
      req.errors = res.errors;
      ctx.update();
      return;
    }
    const perf = { ...req.perf, values: res.values };
    req.errors = {};
    if (query) {
      ctx.form = null;
      ctx.update();
      ctx.openQuery(req.action, perf);
    } else {
      void ctx.send(req.action, perf, req);
    }
  };
  return html`<dialog class="hy-dialog hy-form-dialog" aria-labelledby=${`${prefix}-title`}
    ${ref((el) => el instanceof HTMLDialogElement && !el.open && el.isConnected && el.showModal())}
    @cancel=${(e: Event) => (e.preventDefault(), close())}>
    <form novalidate @submit=${submit}>
      <h2 id=${`${prefix}-title`}>${t(req.action.label)}</h2>
      ${req.action.help ? html`<p class="hy-help">${t(req.action.help)}</p>` : nothing}
      ${req.inputs.map((input, i) => {
        const id = `${prefix}-${i}`;
        const err = req.errors[i];
        const text = html`${t(input.label)}${input.required ? html`<span aria-hidden="true"> *</span>` : nothing}`;
        const label =
          input.type === "multichoice"
            ? html`<span class="hy-input-label" id=${id}>${text}</span>`
            : html`<label for=${id}>${text}</label>`;
        return html`<div class="hy-input ${input.type === "boolean" ? "hy-inline" : ""} ${err ? "hy-invalid" : ""}">
          ${input.type === "boolean" ? html`${control(input, i, id)}${label}` : html`${label}${control(input, i, id)}`}
          ${err ? html`<div class="hy-error" role="alert">${t(err)}</div>` : nothing}
        </div>`;
      })}
      <div class="hy-buttons">
        <button type="button" @click=${close}>Cancel</button>
        <button type="submit" class="hy-main" ?disabled=${req.busy === true}>${t(req.action.label)}</button>
      </div>
    </form>
  </dialog>`;
}
