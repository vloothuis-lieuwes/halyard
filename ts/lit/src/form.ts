import { isQueryForm, QUERY_DEBOUNCE_MS, relationPath, type Action, type Input, type Performance } from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import { ref } from "lit/directives/ref.js";
import { openModal } from "./modal.js";
import type { FormRequest, PageContext } from "./context.js";
import "./controls.js";
import type { HyFileElement, HyRelationElement } from "./controls.js";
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

/** The text for a failed hint: the server's `hintText`, else the client's own (spec 6.5.1). */
function hint(input: Input, own: string): string {
  return typeof input.hintText === "string" && input.hintText !== "" ? input.hintText : own;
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
        else if (typeof input.min === "number" && n < input.min) errors[i] = hint(input, `At least ${input.min}.`);
        else if (typeof input.max === "number" && n > input.max) errors[i] = hint(input, `At most ${input.max}.`);
        else if (typeof input.step === "number" && input.step > 0) {
          const k = (n - (input.min ?? 0)) / input.step;
          if (Math.abs(k - Math.round(k)) > 1e-9) errors[i] = hint(input, `Use steps of ${input.step}.`);
        }
        // A query form sends every value as text (spec 6.5.1).
        values[input.name] = query ? text : n;
        return;
      }
      case "file": {
        const f = el as unknown as HyFileElement;
        if (f.uploading) errors[i] = "Wait for the upload to finish.";
        else if (input.required && !f.value) errors[i] = "Choose a file.";
        else if (f.value) values[input.name] = f.value;
        return;
      }
      case "relation": {
        const r = el as unknown as HyRelationElement;
        if (r.localName !== "hy-relation") break;
        if (r.text && !r.value) errors[i] = "Choose one from the list.";
        else if (input.required && !r.value) errors[i] = "Choose one.";
        else values[input.name] = r.value;
        return;
      }
    }
    switch (input.type) {
      default: {
        const text = el.value;
        if (input.required && text.trim() === "") errors[i] = input.type === "choice" ? "Choose one." : "Fill this in.";
        else if ((input.type === "text" || input.type === "longtext") && text !== "") {
          const n = codePoints(text);
          if (typeof input.minLength === "number" && n < input.minLength) errors[i] = hint(input, `At least ${input.minLength} characters.`);
          else if (typeof input.maxLength === "number" && n > input.maxLength) errors[i] = hint(input, `At most ${input.maxLength} characters.`);
        }
        values[input.name] = text;
      }
    }
  });
  return Object.keys(errors).length ? { errors } : { values };
}

function control(ctx: PageContext, input: Input, i: number, id: string): TemplateResult {
  const required = input.required === true;
  const desc = input.hintText ? `${id}-hint` : nothing;
  switch (input.type) {
    case "text":
      break;
    case "longtext":
      return html`<textarea id=${id} data-hy-input=${i} rows="4" ?required=${required} aria-describedby=${desc} .value=${initialText(input)}></textarea>`;
    case "choice": {
      const choices = input.choices ?? [];
      const v = initialText(input);
      const none = !choices.some((c) => c.value === "");
      return html`<select id=${id} data-hy-input=${i} ?required=${required} aria-describedby=${desc}>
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
    case "file":
      return html`<hy-file id=${id} data-hy-input=${i} .label=${input.label} .transport=${ctx.files}></hy-file>`;
    case "relation": {
      // Without a usable source, a relation input is text (spec 6.5.2).
      if (relationPath(input.source, "") === null) break;
      const v = typeof input.value === "string" ? input.value : "";
      const known = (input.choices ?? []).find((c) => c.value === v);
      return html`<hy-relation id=${id} data-hy-input=${i} .label=${input.label} .source=${input.source ?? ""}
        .fetchPage=${(p: string, sig?: AbortSignal) => ctx.fetchPage(p, sig)} .value=${v} .text=${known?.label ?? v}></hy-relation>`;
    }
    default: {
      const custom = ctx.renderers.inputs.get(input.type);
      if (custom) return custom(input, i, id, initialText(input));
    }
  }
  return html`<input id=${id} type="text" data-hy-input=${i} ?required=${required} aria-describedby=${desc} .value=${initialText(input)} />`;
}

/** Milliseconds before a waiting submit says so, so quick answers do not flash it. */
const SAVING_MS = 400;

/** The inputs of a form, with their messages. */
function fields(ctx: PageContext, req: FormRequest): TemplateResult {
  return html`${req.inputs.map((input, i) => {
    const id = `${req.id}-${i}`;
    const err = req.errors[i];
    const text = html`${t(input.label)}${input.required ? html`<span aria-hidden="true"> *</span>` : nothing}`;
    const label =
      input.type === "multichoice"
        ? html`<span class="hy-input-label" id=${id}>${text}</span>`
        : html`<label for=${id}>${text}</label>`;
    return html`<div class="hy-input ${input.type === "boolean" ? "hy-inline" : ""} ${err ? "hy-invalid" : ""}">
      ${input.type === "boolean" ? html`${control(ctx, input, i, id)}${label}` : html`${label}${control(ctx, input, i, id)}`}
      ${err ? html`<div class="hy-error" role="alert" id=${err === input.hintText ? `${id}-hint` : nothing}>${t(err)}</div>` : nothing}
      ${input.hintText && err !== input.hintText ? html`<div class="hy-hint" id=${`${id}-hint`}>${t(input.hintText)}</div>` : nothing}
    </div>`;
  })}`;
}

/** Checks and sends a form: a query form opens its path, any other form submits. Returns false when the form has errors. */
function submitForm(ctx: PageContext, req: FormRequest, form: HTMLFormElement, inline: boolean): void {
  if (req.busy) return;
  const query = isQueryForm(req.action);
  const res = readForm(form, req.inputs, query);
  if ("errors" in res) {
    req.errors = res.errors;
    ctx.update();
    return;
  }
  const perf: Performance = { ...req.perf, values: res.values };
  req.errors = {};
  if (query) {
    if (!inline) ctx.form = null;
    ctx.dirty(req.id, false);
    ctx.update();
    ctx.openQuery(req.action, perf);
    return;
  }
  req.saving = false;
  setTimeout(() => {
    if (req.busy) {
      req.saving = true;
      ctx.update();
    }
  }, SAVING_MS);
  void ctx.send(req.action, perf, req);
}

function buttons(ctx: PageContext, req: FormRequest, cancel: TemplateResult | typeof nothing): TemplateResult {
  return html`<div class="hy-buttons">
    ${cancel}
    <button type="submit" class="hy-main" ?disabled=${req.busy === true}>${req.saving ? "Saving…" : t(req.action.submitLabel || req.action.label)}</button>
  </div>`;
}

/** Closes a form, asking first when it has unsaved edits. */
function closeForm(ctx: PageContext, req: FormRequest): void {
  if (req.edited && !window.confirm("Discard unsaved changes?")) return;
  ctx.dirty(req.id, false);
  ctx.form = null;
  ctx.update();
}

/** The modal dialog of a form request. */
export function formDialog(ctx: PageContext, req: FormRequest): TemplateResult {
  const mark = (): void => {
    if (!req.edited) {
      req.edited = true;
      ctx.dirty(req.id, true);
    }
  };
  return html`<dialog class="hy-dialog hy-form-dialog" aria-labelledby=${`${req.id}-title`}
    ${ref(openModal)}
    @cancel=${(e: Event) => (e.preventDefault(), closeForm(ctx, req))}>
    ${keyed(req.id, html`<form novalidate @input=${mark} @change=${mark} @submit=${(e: SubmitEvent) => (e.preventDefault(), submitForm(ctx, req, e.target as HTMLFormElement, false))}
      @keydown=${(e: KeyboardEvent) => {
        // Cmd or Ctrl Enter sends the form, also from a text area.
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
          e.preventDefault();
          (e.currentTarget as HTMLFormElement).requestSubmit();
        }
      }}>
      <h2 id=${`${req.id}-title`}>${t(req.action.label)}</h2>
      ${req.action.help ? html`<p class="hy-help">${t(req.action.help)}</p>` : nothing}
      ${fields(ctx, req)}
      ${buttons(ctx, req, html`<button type="button" @click=${() => closeForm(ctx, req)}>Cancel</button>`)}
    </form>`)}
  </dialog>`;
}

/** The form of a form page, drawn in the page. A decline page action without a form is its Cancel button. */
export function inlineFormView(ctx: PageContext, action: Action): TemplateResult | ReturnType<typeof keyed> {
  const page = ctx.session.page!;
  let req = ctx.inline;
  if (!req || req.action.id !== action.id) {
    // The form's values come from this page: its tokens go with them (spec 7.3, rule 11).
    const read = ctx.session.read();
    const perf = { ...(page.subject ? { subject: page.subject } : {}), ...(read ? { read } : {}) };
    req = ctx.inline = ctx.request(action, (action.form ?? []).map((i) => ({ ...i })), perf);
  }
  const r = req;
  const cancel = ctx.pageActions().find((a) => a.weight === "decline" && !a.form?.length);
  const mark = (): void => {
    if (!r.edited) {
      r.edited = true;
      ctx.dirty(r.id, true);
    }
  };
  // A new request is a new form, so a form that starts again starts empty.
  return keyed(r.id, html`<form class="hy-inline-form" novalidate aria-labelledby=${`${r.id}-title`} @input=${mark} @change=${mark}
    @submit=${(e: SubmitEvent) => (e.preventDefault(), submitForm(ctx, r, e.target as HTMLFormElement, true))}>
    <h2 id=${`${r.id}-title`}>${t(action.label)}</h2>
    ${action.help ? html`<p class="hy-help">${t(action.help)}</p>` : nothing}
    ${fields(ctx, r)}
    ${buttons(
      ctx,
      r,
      cancel
        ? html`<button type="button" @click=${() => {
            // Cancel discards the edits on purpose.
            ctx.dirty(r.id, false);
            r.edited = false;
            ctx.perform(cancel);
          }}>${t(cancel.label)}</button>`
        : nothing,
    )}
  </form>`);
}


/**
 * The page's query forms as a bar above the page (spec 6.5.1): text applies
 * after a pause in typing, the other inputs at once. Query forms the lens
 * claims are left out.
 */
export function filterBar(ctx: PageContext, claimed: ReadonlySet<string>): TemplateResult | typeof nothing {
  // A query form with a file input is not offered (spec 6.5.2).
  const forms = ctx.pageActions().filter((a) => isQueryForm(a) && !claimed.has(a.id) && !a.form?.some((i) => i.type === "file"));
  if (forms.length === 0) return nothing;
  const typing = !!document.activeElement?.closest(".hy-filters");
  return html`<div class="hy-filters" role="search">
    ${forms.map((a) => {
      const req = ctx.filterRequest(a, typing);
      const apply = (form: HTMLFormElement): void => submitForm(ctx, req, form, true);
      return keyed(
        req.id,
        html`<form class="hy-filter" novalidate aria-label=${a.label}
          @submit=${(e: SubmitEvent) => (e.preventDefault(), apply(e.target as HTMLFormElement))}
          @input=${(e: Event) => {
            const el = e.target as HTMLElement;
            // Typing inside a relation input searches its source; its choice arrives as an input event of the element itself.
            if (el.closest("hy-relation") && el.localName !== "hy-relation") return;
            const form = e.currentTarget as HTMLFormElement;
            // The timer lives on the request, so a redraw between keys does not lose it.
            if (req.timer) clearTimeout(req.timer);
            req.timer = undefined;
            if (el instanceof HTMLInputElement && el.type === "text") req.timer = setTimeout(() => apply(form), QUERY_DEBOUNCE_MS);
            else apply(form);
          }}>
          ${fields(ctx, req)}
        </form>`,
      );
    })}
  </div>`;
}
