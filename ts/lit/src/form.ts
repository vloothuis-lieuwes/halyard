import { msg, formatNumber } from "./i18n.js";
import {
  actionForm,
  appInputType,
  baseline,
  initialValue,
  parseRaw,
  QUERY_DEBOUNCE_MS,
  relationPath,
  suggestChoices,
  suggestEntries,
  suggestQuery,
  type SuggestChoice,
  type SuggestEntry,
  type SuggestQuery,
  type Action,
  type Block,
  type FormInput,
  type Markup,
} from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { live } from "lit/directives/live.js";
import { styleMap } from "lit/directives/style-map.js";
import { ref } from "lit/directives/ref.js";
import type { PageContext } from "./context.js";
import "./controls.js";
import { choiceMenu } from "./choice-menu.js";
import { MAX_RELATION_CHOICES, type HyFileElement, type HyRelationElement } from "./controls.js";
import type { InputControl, InputRenderer, InputSuggest } from "./renderers.js";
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
      case "date": {
        // A replacing control may hold text that is not a date; it is never sent (spec 6.5). The server's own value is its to check.
        const text = typeof v === "string" ? v : "";
        if (text === "") {
          if (p.required) errors[id] = msg("fillThisIn");
        } else if (text !== p.value && parseRaw("date", text) === "malformed") errors[id] = msg("enterDate");
        continue;
      }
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
  // An input without a label is named by the neutral word, never its id or name (spec 3).
  const label = b.label || msg("field");
  // Example text inside the empty input; never a value (spec 6.5). A read-only input shows none.
  const hint = p.placeholder && !readonly ? p.placeholder : nothing;
  // A read-only input keeps the core display, except an app type: its raw value is the control's to show (spec 6.5).
  const custom = readonly && !appInputType(p.input) ? undefined : ctx.renderers.inputFor(p, b);
  if (custom) return customControl(ctx, b, p, id, value, readonly, form, custom);
  switch (p.input) {
    case "longtext": {
      // Suggestions in a Markdown input that can be edited (spec 6.5.2).
      const entries = p.format === "markdown" && !readonly ? suggestEntries(p.suggest) : [];
      if (entries.length)
        return html`<hy-suggest .inputId=${id} .block=${b.id} .format=${p.format} .required=${required} .value=${text} .placeholder=${p.placeholder}
          .entries=${entries} .fetchPage=${(path: string, sig?: AbortSignal) => ctx.fetchPage(path, sig)} @input=${onText}></hy-suggest>`;
      return html`<textarea id=${id} data-hy-input=${b.id} data-hy-format=${p.format || nothing} rows="4" ?required=${required}
        ?readonly=${readonly} placeholder=${hint} .value=${live(text)} @input=${onText}></textarea>`;
    }
    case "choice": {
      const none = !p.choices.some((c) => c.value === "");
      // A decoration may colour the chosen value; the colour follows the draft (spec 20.5).
      const color = ctx.renderers.choiceColorOf(b, p.choices, text);
      const colored = (b.decor ?? []).some((d) => ctx.renderers.choiceColors.has(d.name));
      if (colored && !readonly && typeof HTMLElement.prototype.showPopover === "function" && ctx.renderers.coloredChoiceMenu) {
        const choices = p.choices.map(c => ({ ...c, color: ctx.renderers.choiceColorOf(b, p.choices, c.value) }));
        if (none && (!required || !text)) choices.unshift({ value: "", label: required ? msg("choose") : msg("none"), color: null });
        return choiceMenu(id, b.id, label, choices, text, (v, button) => {
          set(v);
          if (form && ctx.resolver?.autosaveAction(form)) ctx.keep(b.id, button.closest("form"));
          ctx.update();
        });
      }
      const onChoice = (e: Event): void => {
        onText(e);
        if (colored) ctx.update();
      };
      const style = color === null ? {} : { "--hy-choice-bg": `var(--${color}-bg)`, "--hy-choice-fg": `var(--${color}-fg)` };
      return html`<select id=${id} data-hy-input=${b.id} class=${color === null ? nothing : "hy-choice-colored"} style=${styleMap(style)}
        ?required=${required} ?disabled=${readonly} .value=${live(text)} @input=${onChoice}>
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
      return html`<input id=${id} type="date" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly} placeholder=${hint} .value=${live(text)} @input=${onText} />`;
    case "number":
      return html`<input id=${id} type="text" inputmode="decimal" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly}
        placeholder=${hint} .value=${live(text)} @input=${onText} />`;
    case "file":
      if (readonly) break;
      return html`<hy-file id=${id} data-hy-input=${b.id} .label=${label} .transport=${ctx.files}
        @input=${(e: Event) => set((e.currentTarget as HyFileElement).value)}></hy-file>`;
    case "relation": {
      // Without a usable source, a relation input is text (spec 6.5.2).
      if (readonly || relationPath(p.source, "") === null) break;
      const known = ctx.relationLabels.get(b.id) || p.choices.find((c) => c.value === text)?.label || "";
      // Create is offered on a screen of the stack, not in a query form (spec 6.5.2).
      const create = ctx.canCreate && !(form && formActions(ctx, form).some((a) => ctx.resolver!.isQueryForm(a))) ? p.create : [];
      return html`<hy-relation id=${id} data-hy-input=${b.id} .label=${label} .source=${p.source} .create=${create}
        .fetchPage=${(path: string, sig?: AbortSignal) => ctx.fetchPage(path, sig)} .value=${text} .text=${known} .unnamed=${msg("selectedItem")} .searchHint=${msg("search")}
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
  }
  // A read-only relation shows the label of its value, never the value, which is an id (spec 3, 6.5.2).
  const shown =
    p.input === "relation" && readonly && relationPath(p.source, "") !== null && text
      ? ctx.relationLabels.get(b.id) || p.choices.find((c) => c.value === text)?.label || msg("selectedItem")
      : text;
  return html`<input id=${id} type="text" data-hy-input=${b.id} ?required=${required} ?readonly=${readonly} placeholder=${hint}
    .value=${live(shown)} @input=${onText} />`;
}

/** The pause before a registered control's suggestions are fetched, as for the core list (spec 6.5.2). */
export const SUGGEST_PAUSE_MS = 200;

/** Fetches the suggestions of one input for a registered control: after a pause, newest call only. */
class Suggester {
  private seq = 0;
  private abort: AbortController | null = null;

  async choices(ctx: PageContext, entries: readonly SuggestEntry[], q: SuggestQuery, signal?: AbortSignal): Promise<SuggestChoice[] | null> {
    const n = ++this.seq;
    this.abort?.abort();
    const ctl = new AbortController();
    this.abort = ctl;
    if (signal?.aborted) ctl.abort();
    signal?.addEventListener("abort", () => ctl.abort(), { once: true });
    if (q.query !== "") {
      await new Promise<void>((done) => {
        const timer = setTimeout(done, SUGGEST_PAUSE_MS);
        ctl.signal.addEventListener("abort", () => (clearTimeout(timer), done()), { once: true });
      });
    }
    if (n !== this.seq || ctl.signal.aborted) return null;
    const e = entries.find((x) => x.trigger === q.trigger);
    const path = e ? relationPath(e.source, q.query) : null;
    if (!path) return [];
    try {
      const page = await ctx.fetchPage(path, ctl.signal);
      return n === this.seq && !ctl.signal.aborted ? suggestChoices(page).slice(0, MAX_RELATION_CHOICES) : null;
    } catch {
      return n === this.seq && !ctl.signal.aborted ? [] : null;
    }
  }
}

const suggesters = new WeakMap<PageContext, Map<string, Suggester>>();

function suggester(ctx: PageContext, id: string): Suggester {
  let m = suggesters.get(ctx);
  if (!m) suggesters.set(ctx, (m = new Map()));
  let s = m.get(id);
  if (!s) m.set(id, (s = new Suggester()));
  return s;
}

/** A registered control of input block b (spec 6.5), in a wrapper that carries the input's id for the form's keys and focus. */
function customControl(ctx: PageContext, b: Block, p: baseline.InputV1, id: string, value: unknown, readonly: boolean, form: string | null, render: InputRenderer): TemplateResult {
  let wrapper: Element | undefined;
  const multi = p.input === "multichoice";
  const bool = p.input === "boolean";
  // A boolean control sees and sets `true` or `false`; the draft stays a boolean.
  const text = bool ? String(value === true) : typeof value === "string" ? value : "";
  const values: readonly string[] = multi && Array.isArray(value) ? value.filter((x): x is string => typeof x === "string") : [];
  // Text-like controls may set the draft with a one-line <input>; a date or multichoice control calls set itself.
  const textLike = p.input === "text" || p.input === "longtext" || appInputType(p.input);
  // A date or multichoice draft applies a form that applies as the user types at once (spec 6.5.1); text waits for the input event.
  const changed = (): void => {
    if (!textLike) wrapper?.dispatchEvent(new Event("input", { bubbles: true }));
  };
  const auto = (): boolean => !!form && !!ctx.resolver?.autosaveAction(form);
  const entries = p.input === "longtext" && p.format === "markdown" ? suggestEntries(p.suggest) : [];
  const suggest: InputSuggest | null = entries.length
    ? {
        entries,
        query: (before) => suggestQuery(entries, before, codePoints(before)),
        choices: (q, signal) => suggester(ctx, b.id).choices(ctx, entries, q, signal),
      }
    : null;
  const control: InputControl = {
    choiceColor: (v) => ctx.renderers.choiceColorOf(b, p.choices, v),
    id,
    labelId: `${id}-label`,
    part: b.id,
    label: b.label || msg("field"),
    props: p,
    value: text,
    values,
    readonly,
    set: (v) => {
      if (readonly || multi || typeof v !== "string") return;
      if (bool && v !== "true" && v !== "false") return;
      // Loading or reformatting the shown text is not an edit.
      if (!ctx.typed.has(b.id) && v === text) return;
      ctx.setTyped(b.id, bool ? v === "true" : v);
      changed();
    },
    setValues: (v) => {
      if (readonly || !multi || !Array.isArray(v) || !v.every((x) => typeof x === "string")) return;
      // Choice values only, once each, in choice order, as the core control sets them.
      const all = p.choices.map((c) => c.value);
      const list = all.filter((x) => v.includes(x));
      const shown = all.filter((x) => values.includes(x));
      // Loading the shown list is not an edit.
      if (!ctx.typed.has(b.id) && list.length === shown.length && list.every((x, i) => x === shown[i])) return;
      ctx.setTyped(b.id, list);
      changed();
    },
    // A pick keeps the input of an autosave form (spec 6.5.4).
    keep: () => {
      if (!readonly && auto()) ctx.keep(b.id, wrapper?.closest("form"));
    },
    enter: () => {
      if (!readonly) wrapper?.dispatchEvent(new CustomEvent("hy-enter", { bubbles: true }));
    },
    suggest,
    decor: ctx.renderers.controlDecor(b),
  };
  // A one-line <input> inside sets the draft with its input events; other elements fire input without a value.
  const onInput = (e: Event): void => {
    if (!textLike || readonly) return;
    const v = (e.target as { value?: unknown }).value;
    if (typeof v === "string") control.set(v);
  };
  // A form that applies as the user types waits for a pause only after typing (spec 6.5.1).
  return html`<div class="hy-custom-input" data-hy-input=${b.id} data-hy-typing=${textLike ? "" : nothing} ${ref((el) => (wrapper = el))} @input=${onInput}>${render(control)}</div>`;
}

/**
 * Draws an input block (spec 6.5): its label, its control with what the
 * user typed or else its initial value, its help and its message. An input
 * outside a form, or with prop `readonly`, cannot be changed.
 */
export function inputBlock(ctx: PageContext, b: Block): TemplateResult {
  const d = baseline.decodeInputV1(b.props);
  if (!d.ok) return unsupported(b.label, b.type);
  const stateHint = ctx.inputPresentation(b.id);
  const p = stateHint === "required" ? { ...d.value, required: true } : d.value;
  const form = ctx.resolver?.formOf(b.id) ?? null;
  const readonly = p.readonly || form === null;
  const value = !readonly && ctx.typed.has(b.id) ? ctx.typed.get(b.id) : initialValue(p);
  const id = ctx.elementId(b.id);
  const err = form ? ctx.formState(form).errors[b.id] : undefined;
  const text = html`${b.label ? t(b.label) : html`<span class="hy-visually-hidden">${msg("field")}</span>`}${p.required && !readonly ? html`<span aria-hidden="true"> *</span>` : nothing}`;
  // A multichoice may be a group, which a <label for> cannot name: the core group takes the label's id, a registered control aria-labelledby.
  const custom = p.input === "multichoice" && !readonly && !!ctx.renderers.inputFor(p, b);
  // A registered boolean control, such as a toggle button, shows the label itself; the label stays its accessible name.
  const ownLabel = p.input === "boolean" && !readonly && !!ctx.renderers.inputFor(p, b);
  // The form's label says the same above it (spec 6.5); it stays the input's accessible name.
  const same = !!form && !!b.label && !(p.required && !readonly) && b.label.trim() === ctx.session.page?.markup?.find((m) => m.id === form)?.label?.trim();
  const label =
    p.input !== "multichoice"
      ? html`<label id=${`${id}-label`} class=${same || ownLabel ? "hy-visually-hidden" : nothing} for=${id}>${text}</label>`
      : html`<span class="hy-input-label ${same ? "hy-visually-hidden" : ""}" id=${custom ? `${id}-label` : id}>${text}</span>`;
  const c = control(ctx, b, p, id, value, readonly, form);
  const st = form !== null && !readonly && ctx.resolver?.autosaveAction(form) ? ctx.autoState(b.id) : null;
  // A stored change shows nothing, and a waiting one only when it is slow (spec 6.5.4).
  const auto = st && (st.status === "error" ? "error" : st.slow ? "saving" : "");
  const state = auto === "saving" ? msg("saving") : auto === "error" && !err ? msg("notSaved") : "";
  // An empty input has no value to read, so a style that draws inputs as text can still show the field.
  const empty = value === undefined || value === null || value === "" || (Array.isArray(value) && value.length === 0);
  const optional = auto !== null && !p.required && !err && !auto && empty && !ctx.typed.has(b.id);
  return html`<div ?data-hy-optional-empty=${optional} ?hidden=${stateHint === "hidden"} class="hy-input ${p.input === "boolean" ? "hy-inline" : ""} ${err ? "hy-invalid" : ""} ${auto !== null ? "hy-autosave" : ""} ${empty ? "hy-empty" : ""}">
    ${p.input === "boolean" ? html`${c}${label}` : html`${label}${c}`}
    ${auto !== null ? html`<span class="hy-save-state ${auto ? `hy-state-${auto}` : ""}" aria-live="polite">${state}</span>` : nothing}
    ${p.help ? html`<div class="hy-help">${t(p.help)}</div>` : nothing}
    ${err ? html`<div class="hy-error" role="alert">${t(err)}</div>` : nothing}
  </div>`;
}

/** Milliseconds before a waiting submit says so, so quick answers do not flash it. */
export const SAVING_MS = 400;

/**
 * The actions of form id that the user runs, in action order, wherever
 * their scope draws them (spec 6.5): all but its autosave action (spec
 * 6.5.4).
 */
export function formActions(ctx: PageContext, id: string): Action[] {
  const r = ctx.resolver;
  const auto = r?.autosaveAction(id);
  return r ? r.formActions(id).filter((a) => a !== auto) : [];
}

/**
 * The form actions drawn after the last block of form markup id: its markup
 * actions that name it (spec 6.5). Other markup actions go in its header.
 */
export function drawnFormActions(ctx: PageContext, id: string): Action[] {
  // A local rule may hide a form action while the draft does not need it.
  return ctx.markupActions(id).filter((a) => actionForm(a) === id && !ctx.formActionHidden(a));
}

/** The input block id a form event came from, or null. */
function inputOf(e: Event): string | null {
  return partOf(e.target as Element | null);
}

/** The input block id an element belongs to: its own input, or the input a part drawn elsewhere names. */
function partOf(el: Element | null): string | null {
  const at = el?.closest?.("[data-hy-input],[data-hy-input-part]");
  return at?.getAttribute("data-hy-input") ?? at?.getAttribute("data-hy-input-part") ?? null;
}

/**
 * The query form a form applies while the user types (spec 6.5.1): its only
 * form action, when that is a query form that refines the page it is on.
 */
function liveQuery(ctx: PageContext, id: string, actions: Action[]): Action | null {
  const r = ctx.resolver;
  const a = actions.length === 1 ? actions[0]! : null;
  if (!r || !a || !r.isQueryForm(a)) return null;
  const to = r.fill(a, id);
  const base = (p: string): string => p.split("?")[0]!;
  return to !== null && base(to) === base(ctx.session.page?.path ?? "") ? a : null;
}

/**
 * Wraps the drawn blocks of form markup m in a form element, with the form
 * actions scoped to it after its last block (spec 6.5). Its actions scoped
 * elsewhere are drawn there. Enter in a one-line input runs the form's
 * Enter action, wherever it is drawn. A form that refines its own page
 * applies its query while the user types: text after a pause, the other
 * inputs at once (spec 6.5.1).
 */
export function formElement(ctx: PageContext, m: Markup, body: unknown): TemplateResult {
  const actions = drawnFormActions(ctx, m.id);
  const st = ctx.formState(m.id);
  const query = liveQuery(ctx, m.id, formActions(ctx, m.id));
  const auto = ctx.resolver?.autosaveAction(m.id) ?? null;
  const enter = (): Action | null => {
    const a = ctx.resolver?.enterAction(m.id) ?? null;
    return a && !ctx.formActionHidden(a) ? a : null;
  };
  const run = (a: Action, form: HTMLFormElement): void => ctx.performForm(a, m.id, form);
  const keep = (e: Event): void => {
    const id = inputOf(e);
    // A relation input is kept by a pick, never by leaving its search text (spec 6.5.4).
    if (id && !(e.type === "focusout" && (e.target as Element).closest("hy-relation"))) ctx.keep(id, e.currentTarget as HTMLFormElement);
  };
  const fold = auto && ctx.session.page && ctx.renderers.foldEmptyInputs?.(ctx.session.page);
  return html`<form ?data-hy-fold-empty=${fold && !st.showEmpty} class="hy-form ${auto ? "hy-autosave-form" : ""}" novalidate data-hy-form=${m.id} aria-label=${m.label ?? nothing}
    ${ref((el) => (st.el = el instanceof HTMLFormElement ? el : undefined))}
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
      const to = partOf(e.relatedTarget as Element | null);
      // A window that loses focus is not left by the user when the control is not typed in (spec 6.5.4).
      const el = e.target as Element;
      const away = !document.hasFocus() && !!el.closest(".hy-custom-input") && !el.matches("input:not([type=radio],[type=checkbox]), textarea, [contenteditable]");
      if (auto && !away && to !== inputOf(e)) keep(e);
    }}
    @input=${(e: Event) => {
      if (!query) return;
      const form = e.currentTarget as HTMLFormElement;
      const el = e.target as HTMLElement;
      // The timer lives on the form state, so a redraw between keys does not lose it.
      if (st.timer) clearTimeout(st.timer);
      st.timer = undefined;
      const typing = (el instanceof HTMLInputElement && el.type === "text") || el instanceof HTMLTextAreaElement || !!el.closest(".hy-custom-input[data-hy-typing]");
      if (typing) st.timer = setTimeout(() => run(query, form), QUERY_DEBOUNCE_MS);
      else run(query, form);
    }}
    @hy-enter=${(e: Event) => {
      // Enter from a registered control (spec 6.5.4): keep in an autosave form, else the main action.
      if (auto) keep(e);
      else {
        const a = enter();
        if (a) run(a, e.currentTarget as HTMLFormElement);
      }
    }}
    @keydown=${(e: KeyboardEvent) => {
      // A control that handled the key itself, such as Escape closing its list, prevented it.
      if (e.defaultPrevented) return;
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
      const a = enter();
      e.preventDefault();
      if (a) run(a, e.currentTarget as HTMLFormElement);
    }}>
    ${body}
    ${fold ? html`<button type="button" class="hy-show-empty" aria-expanded=${String(!!st.showEmpty)}
      @click=${() => { st.showEmpty = !st.showEmpty; ctx.update(); }}>${msg(st.showEmpty ? "hideEmpty" : "showEmpty")}</button>` : nothing}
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
