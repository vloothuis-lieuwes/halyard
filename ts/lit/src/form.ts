import { msg, formatNumber } from "./i18n.js";
import {
  appInputType,
  baseline,
  initialValue,
  QUERY_DEBOUNCE_MS,
  relationPath,
  suggestEntries,
  type Action,
  type Block,
  type FormInput,
  type Markup,
} from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { live } from "lit/directives/live.js";
import type { PageContext } from "./context.js";
import "./controls.js";
import type { HyFileElement, HyRelationElement } from "./controls.js";
import { t, unsupported, weightClass } from "./views.js";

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

const NUMBER = /^-?(0|[1-9][0-9]*)(\.[0-9]+)?$/;

/** A number hint, or null when it is empty or not in the number form of spec 17 (spec 6.5.3). */
function hint(s: string): number | null {
  return NUMBER.test(s) ? Number(s) : null;
}

/**
 * Checks the values of a form's inputs before a submit or a query (spec
 * 6.5, 6.5.3). value gives the value of an input: what the user typed, else
 * its initial value. el finds the control of an input block, for uploads and
 * relation text. Hints are advisory: a hint the client cannot evaluate is
 * ignored. `pattern` is always ignored, because browsers have no
 * linear-time regular expression engine. Returns messages per input block id.
 */
export function checkInputs(
  inputs: readonly FormInput[],
  value: (i: FormInput) => unknown,
  el: (id: string) => Element | null = () => null,
): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const i of inputs) {
    const p = i.props;
    if (p.readonly) continue;
    const id = i.block.id;
    const v = value(i);
    switch (p.input) {
      case "boolean":
        continue;
      case "multichoice":
        if (p.required && !(Array.isArray(v) && v.some((x) => x !== ""))) errors[id] = msg("chooseAtLeastOne");
        continue;
      case "number": {
        const text = typeof v === "string" ? v.trim() : "";
        if (text === "") {
          if (p.required) errors[id] = msg("fillThisIn");
          continue;
        }
        const n = Number(text);
        const min = hint(p.min);
        const max = hint(p.max);
        const step = hint(p.step);
        if (!Number.isFinite(n)) errors[id] = msg("enterNumber");
        else if (min !== null && n < min) errors[id] = msg("atLeast", formatNumber(min));
        else if (max !== null && n > max) errors[id] = msg("atMost", formatNumber(max));
        else if (step !== null && step > 0) {
          const k = (n - (min ?? 0)) / step;
          if (Math.abs(k - Math.round(k)) > 1e-9) errors[id] = msg("steps", formatNumber(step));
        }
        continue;
      }
      case "file": {
        const f = el(id) as HyFileElement | null;
        if (f?.uploading) errors[id] = msg("waitUpload");
        else if (p.required && !v) errors[id] = msg("chooseFile");
        continue;
      }
      case "relation": {
        const r = el(id) as HyRelationElement | null;
        if (r?.localName !== "hy-relation") break;
        if (r.text && !r.value) errors[id] = msg("chooseFromList");
        else if (p.required && !v) errors[id] = msg("chooseOne");
        continue;
      }
    }
    const text = typeof v === "string" ? v : "";
    if (p.required && text.trim() === "") errors[id] = p.input === "choice" ? msg("chooseOne") : msg("fillThisIn");
    else if ((p.input === "text" || p.input === "longtext" || appInputType(p.input)) && text !== "") {
      const n = codePoints(text);
      if (p.minLength > 0 && n < p.minLength) errors[id] = msg("atLeastChars", formatNumber(p.minLength));
      else if (p.maxLength > 0 && n > p.maxLength) errors[id] = msg("atMostChars", formatNumber(p.maxLength));
    }
  }
  return errors;
}

/** The control of an input block with its props p, showing value; set records what the user typed. */
function control(ctx: PageContext, b: Block, p: baseline.InputV1, id: string, value: unknown, readonly: boolean, form: string | null): TemplateResult {
  const required = p.required;
  const set = (v: unknown): void => ctx.setTyped(b.id, v);
  const text = typeof value === "string" ? value : "";
  const onText = (e: Event): void => set((e.target as HTMLInputElement).value);
  const label = b.label || b.id;
  switch (p.input) {
    case "longtext": {
      // Suggestions in a Markdown input that can be edited (spec 6.5.2).
      const entries = p.format === "markdown" && !readonly ? suggestEntries(p.suggest) : [];
      if (entries.length)
        return html`<hy-suggest .inputId=${id} .block=${b.id} .format=${p.format} .required=${required} .value=${text}
          .entries=${entries} .fetchPage=${(path: string, sig?: AbortSignal) => ctx.fetchPage(path, sig)} @input=${onText}></hy-suggest>`;
      return html`<textarea id=${id} data-hy-input=${b.id} data-hy-format=${p.format || nothing} rows="4" ?required=${required}
        ?readonly=${readonly} .value=${live(text)} @input=${onText}></textarea>`;
    }
    case "choice": {
      const none = !p.choices.some((c) => c.value === "");
      return html`<select id=${id} data-hy-input=${b.id} ?required=${required} ?disabled=${readonly} .value=${live(text)} @input=${onText}>
        ${none ? html`<option value="" ?selected=${text === ""}>${required ? msg("choose") : msg("none")}</option>` : nothing}
        ${p.choices.map((c) => html`<option .value=${c.value} ?selected=${c.value === text}>${c.label}</option>`)}
      </select>`;
    }
    case "multichoice": {
      const list = Array.isArray(value) ? (value as string[]) : [];
      const toggle = (c: string, on: boolean): void => {
        const now = Array.isArray(ctx.typed.get(b.id)) ? (ctx.typed.get(b.id) as string[]) : list;
        set(p.choices.map((x) => x.value).filter((x) => (x === c ? on : now.includes(x))));
      };
      return html`<div class="hy-choices" role="group" aria-labelledby=${id}>
        ${p.choices.map(
          (c) => html`<label class="hy-check"><input type="checkbox" data-hy-input=${b.id} .value=${c.value} ?disabled=${readonly}
            .checked=${live(list.includes(c.value))} @input=${(e: Event) => toggle(c.value, (e.target as HTMLInputElement).checked)} />
            ${t(c.label)}</label>`,
        )}
      </div>`;
    }
    case "boolean":
      return html`<input id=${id} type="checkbox" data-hy-input=${b.id} ?disabled=${readonly} .checked=${live(value === true)}
        @input=${(e: Event) => set((e.target as HTMLInputElement).checked)} />`;
    case "date":
      return html`<input id=${id} type="date" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly} .value=${live(text)} @input=${onText} />`;
    case "number":
      return html`<input id=${id} type="text" inputmode="decimal" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly}
        .value=${live(text)} @input=${onText} />`;
    case "file":
      if (readonly) break;
      return html`<hy-file id=${id} data-hy-input=${b.id} .label=${label} .transport=${ctx.files}
        @input=${(e: Event) => set((e.currentTarget as HyFileElement).value)}></hy-file>`;
    case "relation": {
      // Without a usable source, a relation input is text (spec 6.5.2).
      if (readonly || relationPath(p.source, "") === null) break;
      const known = ctx.relationLabels.get(b.id) ?? p.choices.find((c) => c.value === text)?.label;
      // Create is offered on a screen of the stack, not in a query form (spec 6.5.2).
      const create = ctx.canCreate && !(form && formActions(ctx, form).some((a) => ctx.resolver!.isQueryForm(a, form))) ? p.create : [];
      return html`<hy-relation id=${id} data-hy-input=${b.id} .label=${label} .source=${p.source} .create=${create}
        .fetchPage=${(path: string, sig?: AbortSignal) => ctx.fetchPage(path, sig)} .value=${text} .text=${known ?? text}
        @hy-create=${(e: CustomEvent<string>) => ctx.openCreate(b.id, e.detail)}
        @input=${(e: Event) => {
          const el = e.currentTarget as HyRelationElement;
          // Typing inside the element searches its source; its choice arrives as an input event of the element itself.
          if (e.target === el) {
            ctx.relationLabels.set(b.id, el.text);
            set(el.value);
            // A pick keeps a relation input of an autosave form (spec 6.5.4).
            if (form && ctx.resolver?.autosaveAction(form)) ctx.keep(b.id, el.closest("form"));
          } else e.stopPropagation();
        }}></hy-relation>`;
    }
    case "text":
      break;
    default: {
      const custom = ctx.renderers.inputs.get(p.input);
      if (!custom || readonly) break;
      // A pick in an app control keeps the input of an autosave form (spec 6.5.4).
      const keep = (): void => {
        if (form && ctx.resolver?.autosaveAction(form)) ctx.keep(b.id);
      };
      return html`<div class="hy-custom-input" data-hy-input=${b.id} @input=${(e: Event) => set((e.target as HTMLInputElement).value)}>${custom({ id, label, props: p, value: text, keep })}</div>`;
    }
  }
  return html`<input id=${id} type="text" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly} .value=${live(text)} @input=${onText} />`;
}

/**
 * Draws an input block (spec 6.5): its label, its control with what the
 * user typed or else its initial value, its help and its message. An input
 * outside a form, or with prop `readonly`, cannot be changed.
 */
export function inputBlock(ctx: PageContext, b: Block): TemplateResult {
  const d = baseline.decodeInputV1(b.props);
  if (!d.ok) return unsupported(b.label || b.id, b.type);
  const p = d.value;
  const form = ctx.resolver?.formOf(b.id) ?? null;
  const readonly = p.readonly || form === null;
  const value = !readonly && ctx.typed.has(b.id) ? ctx.typed.get(b.id) : initialValue(p);
  const id = ctx.elementId(b.id);
  const err = form ? ctx.formState(form).errors[b.id] : undefined;
  const text = html`${t(b.label || b.id)}${p.required && !readonly ? html`<span aria-hidden="true"> *</span>` : nothing}`;
  const label = p.input === "multichoice" ? html`<span class="hy-input-label" id=${id}>${text}</span>` : html`<label for=${id}>${text}</label>`;
  const c = control(ctx, b, p, id, value, readonly, form);
  const auto = form !== null && !readonly && ctx.resolver?.autosaveAction(form) ? ctx.autoState(b.id).status : null;
  const state =
    auto === "saving" ? msg("saving") : auto === "saved" ? msg("saved") : auto === "error" && !err ? msg("notSaved") : "";
  return html`<div class="hy-input ${p.input === "boolean" ? "hy-inline" : ""} ${err ? "hy-invalid" : ""} ${auto !== null ? "hy-autosave" : ""}">
    ${p.input === "boolean" ? html`${c}${label}` : html`${label}${c}`}
    ${auto !== null ? html`<span class="hy-save-state ${auto ? `hy-state-${auto}` : ""}" aria-live="polite">${state}</span>` : nothing}
    ${p.help ? html`<div class="hy-help">${t(p.help)}</div>` : nothing}
    ${err ? html`<div class="hy-error" role="alert">${t(err)}</div>` : nothing}
  </div>`;
}

/** Milliseconds before a waiting submit says so, so quick answers do not flash it. */
export const SAVING_MS = 400;

/** The form actions of form markup id that are drawn, in action order (spec 6.5): all but its autosave action (spec 6.5.4). */
export function formActions(ctx: PageContext, id: string): Action[] {
  const r = ctx.resolver;
  const auto = r?.autosaveAction(id);
  return r ? ctx.markupActions(id).filter((a) => r.isFormAction(a, id) && a !== auto) : [];
}

/** The input block id a form event came from, or null. */
function inputOf(e: Event): string | null {
  return (e.target as Element | null)?.closest?.("[data-hy-input]")?.getAttribute("data-hy-input") ?? null;
}

/**
 * The query form a form applies while the user types (spec 6.5.1): its only
 * form action, when that is a query form that refines the page it is on.
 */
function liveQuery(ctx: PageContext, id: string, actions: Action[]): Action | null {
  const r = ctx.resolver;
  const a = actions.length === 1 ? actions[0]! : null;
  if (!r || !a || !r.isQueryForm(a, id)) return null;
  const to = r.fill(a, id);
  const base = (p: string): string => p.split("?")[0]!;
  return to !== null && base(to) === base(ctx.session.page?.path ?? "") ? a : null;
}

/**
 * Wraps the drawn blocks of form markup m in a form element, with the form's
 * actions after its last block (spec 6.5). Enter in a one-line input runs
 * the form's `main` action when it has exactly one. A form that refines its
 * own page applies its query while the user types: text after a pause, the
 * other inputs at once (spec 6.5.1).
 */
export function formElement(ctx: PageContext, m: Markup, body: unknown): TemplateResult {
  const actions = formActions(ctx, m.id);
  const st = ctx.formState(m.id);
  const query = liveQuery(ctx, m.id, actions);
  const auto = ctx.resolver?.autosaveAction(m.id) ?? null;
  const run = (a: Action, form: HTMLFormElement): void => ctx.performForm(a, m.id, form);
  const keep = (e: Event): void => {
    const id = inputOf(e);
    // A relation input is kept by a pick, never by leaving its search text (spec 6.5.4).
    if (id && !(e.type === "focusout" && (e.target as Element).closest("hy-relation"))) ctx.keep(id, e.currentTarget as HTMLFormElement);
  };
  return html`<form class="hy-form ${auto ? "hy-autosave-form" : ""}" novalidate data-hy-form=${m.id} aria-label=${m.label ?? nothing}
    role=${query ? "search" : nothing} autocomplete=${auto ? "off" : nothing}
    @submit=${(e: SubmitEvent) => e.preventDefault()}
    @change=${(e: Event) => {
      // A pick or a toggle is kept at once (spec 6.5.4). Text keeps on Enter or leaving. A date
      // does too: browsers fire change for each part typed, so a change cannot tell a pick.
      const el = e.target as HTMLElement;
      // A choice changed by keys with its list closed is kept on leaving.
      const picked = (el instanceof HTMLSelectElement && el.dataset.hyKeyed === undefined) || (el instanceof HTMLInputElement && el.type === "checkbox");
      if (auto && picked) keep(e);
    }}
    @pointerdown=${(e: Event) => {
      const el = e.target as HTMLElement;
      if (el instanceof HTMLSelectElement) delete el.dataset.hyKeyed;
    }}
    @focusout=${(e: FocusEvent) => {
      // Moving inside one input, such as between the items of a multichoice, is not leaving it.
      const to = (e.relatedTarget as Element | null)?.closest?.("[data-hy-input]")?.getAttribute("data-hy-input");
      if (auto && to !== inputOf(e)) keep(e);
    }}
    @input=${(e: Event) => {
      if (!query) return;
      const form = e.currentTarget as HTMLFormElement;
      const el = e.target as HTMLElement;
      // The timer lives on the form state, so a redraw between keys does not lose it.
      if (st.timer) clearTimeout(st.timer);
      st.timer = undefined;
      const typing = (el instanceof HTMLInputElement && el.type === "text") || el instanceof HTMLTextAreaElement;
      if (typing) st.timer = setTimeout(() => run(query, form), QUERY_DEBOUNCE_MS);
      else run(query, form);
    }}
    @keydown=${(e: KeyboardEvent) => {
      if (auto && e.target instanceof HTMLSelectElement && e.key !== "Enter" && e.key !== "Tab" && e.key !== "Escape") {
        e.target.dataset.hyKeyed = "";
      }
      if (auto && e.key === "Escape" && !e.isComposing) {
        // Escape drops a draft and does nothing else (spec 6.5.4).
        const id = inputOf(e);
        if (id && ctx.dropDraft(id)) {
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }
      if (e.key !== "Enter" || e.isComposing) return;
      const el = e.target as HTMLElement;
      const oneLine = el instanceof HTMLInputElement && el.type !== "checkbox" && el.type !== "file" && !el.closest("hy-relation");
      if (auto) {
        // In an autosave form, Enter keeps the input (spec 6.5.4).
        if (oneLine) {
          e.preventDefault();
          keep(e);
        }
        return;
      }
      // Cmd or Ctrl Enter also runs it from a text area.
      if (!oneLine && !((e.metaKey || e.ctrlKey) && el instanceof HTMLTextAreaElement)) return;
      const main = actions.filter((a) => a.weight === "main");
      e.preventDefault();
      if (main.length === 1) run(main[0]!, e.currentTarget as HTMLFormElement);
    }}>
    ${body}
    ${actions.length
      ? html`<div class="hy-buttons">
          ${actions.map(
            (a) => html`<button type="button" class=${weightClass(a)} title=${a.help ?? nothing} ?disabled=${st.busy === true}
              @click=${(e: Event) => run(a, (e.currentTarget as HTMLElement).closest("form")!)}>${st.saving && st.action === a.id ? msg("saving") : t(a.label)}</button>`,
          )}
        </div>`
      : nothing}
  </form>`;
}
