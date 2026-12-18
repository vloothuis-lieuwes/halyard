import { msg } from "./i18n.js";
import {
  ProblemError,
  createEntries,
  relationChoices,
  relationPath,
  suggestChoices,
  suggestQuery,
  type Choice,
  type Page,
  type SuggestChoice,
  type SuggestEntry,
  type SuggestQuery,
} from "@sourcehaven/halyard";
import { html, LitElement, nothing, type TemplateResult } from "lit";
import { live } from "lit/directives/live.js";
import type { FileTransport } from "./files.js";

/** The most relation choices rendered at once. */
export const MAX_RELATION_CHOICES = 50;

/** Milliseconds a relation input waits after typing before it fetches. */
const RELATION_DEBOUNCE_MS = 200;

/**
 * A `file` input (spec 6.5.2): it uploads the picked file at once and holds
 * the upload id as `value`. `uploading` is true while the upload runs; the
 * form waits for it. Removing the element aborts the upload.
 */
export class HyFileElement extends LitElement {
  static override properties = { label: { type: String }, transport: { attribute: false } };
  label = "";
  transport: FileTransport | null = null;
  /** The upload id, or "" when no file is uploaded. */
  value = "";
  uploading = false;
  private name = "";
  private error = "";
  private abort: AbortController | null = null;

  protected override createRenderRoot(): HTMLElement {
    return this;
  }

  override disconnectedCallback(): void {
    super.disconnectedCallback();
    this.abort?.abort();
  }

  private async pick(e: Event): Promise<void> {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    this.abort?.abort();
    this.value = "";
    this.error = "";
    this.name = file?.name ?? "";
    if (!file || !this.transport) {
      this.requestUpdate();
      return;
    }
    const ctl = new AbortController();
    this.abort = ctl;
    this.uploading = true;
    this.requestUpdate();
    try {
      const id = await this.transport.upload(file, ctl.signal);
      // A later pick replaces this one; its id must not win.
      if (this.abort === ctl) this.value = id;
    } catch (e) {
      if (!ctl.signal.aborted && this.abort === ctl) this.error = uploadError(e);
    } finally {
      if (this.abort === ctl) {
        this.uploading = false;
        this.abort = null;
      }
      this.requestUpdate();
      this.dispatchEvent(new Event("input", { bubbles: true }));
    }
  }

  protected override render(): TemplateResult {
    return html`<input type="file" aria-label=${this.label} ?disabled=${!this.transport} @change=${(e: Event) => void this.pick(e)} />
      ${this.uploading ? html`<span class="hy-caption" role="status">${msg("uploading")} <bdi>${this.name}</bdi>…</span>` : nothing}
      ${this.error ? html`<span class="hy-error" role="alert">${this.error}</span>` : nothing}`;
  }
}

/** The message for a failed upload: the server's problem, which says what to do (spec 11.1). */
function uploadError(e: unknown): string {
  if (!(e instanceof ProblemError)) return msg("uploadFailed");
  if (e.problem.detail) return e.problem.detail;
  if (e.status === 413) return msg("fileTooLarge");
  if (e.status === 429) return msg("tooManyFiles");
  if (e.status === 403) return msg("uploadForbidden");
  return msg("uploadFailed");
}

/**
 * A `relation` input (spec 6.5.2): the user types, it fetches `source`
 * with the text as `q` and offers the blocks of that page. `value` is the
 * chosen block id. Arrow keys move, Enter chooses, Escape closes.
 */
export class HyRelationElement extends LitElement {
  static override properties = {
    label: { type: String },
    source: { type: String },
    create: { attribute: false },
    fetchPage: { attribute: false },
    unnamed: { type: String },
    searchHint: { type: String },
  };
  label = "";
  source = "";
  /** Shown as a placeholder while a value is chosen whose label is not known, such as "Selected item"; never sent as search text (spec 3). */
  unnamed = "";
  searchHint = "";
  /** The input's `create` entries (spec 6.5.2). Picking one fires `hy-create` with the path, and the screen opens it as a task. */
  create: readonly { label: string; to: string }[] = [];
  fetchPage: ((path: string, signal?: AbortSignal) => Promise<Page>) | null = null;
  /** The chosen block id, or "". */
  value = "";
  /** The text shown for the chosen value. */
  text = "";
  private choices: Choice[] = [];
  private open = false;
  private at = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private abort: AbortController | null = null;
  private failed = false;
  private listId = `hy-rel-${Math.random().toString(36).slice(2)}`;

  protected override createRenderRoot(): HTMLElement {
    return this;
  }

  override disconnectedCallback(): void {
    super.disconnectedCallback();
    this.close();
  }

  private close(): void {
    this.abort?.abort();
    this.abort = null;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.open = false;
    this.failed = false;
    this.choices = [];
    this.at = 0;
    this.requestUpdate();
  }

  private typed(text: string): void {
    // Invalidate the previous search immediately, including during debounce.
    this.close();
    this.text = text;
    this.value = "";
    this.timer = setTimeout(() => void this.search(text), RELATION_DEBOUNCE_MS);
  }

  private async search(text: string): Promise<void> {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    const path = relationPath(this.source, text);
    if (!path || !this.fetchPage) return;
    this.abort?.abort();
    const ctl = new AbortController();
    this.abort = ctl;
    try {
      const page = await this.fetchPage(path, ctl.signal);
      if (ctl.signal.aborted) return;
      this.choices = relationChoices(page);
      this.failed = false;
      this.open = true;
      this.at = 0;
    } catch {
      if (ctl.signal.aborted) return;
      this.failed = true;
      this.choices = [];
      // Create stays offered when the search fails.
      this.open = this.creates().length > 0;
      this.at = 0;
    }
    this.requestUpdate();
  }

  private choose(c: Choice | undefined): void {
    if (!c) return;
    // A search still waiting would reopen the list.
    this.close();
    this.value = c.value;
    this.text = c.label;
    this.dispatchEvent(new Event("input", { bubbles: true }));
  }

  /** The create controls for the text typed (spec 6.5.2). */
  private creates(): { label: string; path: string }[] {
    return createEntries(this.create, this.value ? "" : this.text);
  }

  /** Opens a create entry: closes the list, and asks the screen to open path as a task (spec 6.5.2). */
  private startCreate(path: string): void {
    this.close();
    this.dispatchEvent(new CustomEvent("hy-create", { detail: path, bubbles: true }));
  }

  private pick(i: number): void {
    if (i < this.choices.length) this.choose(this.choices[i]);
    else {
      const c = this.creates()[i - this.choices.length];
      if (c) this.startCreate(c.path);
    }
  }

  private move(index: number): void {
    const n = this.choices.length + this.creates().length;
    this.at = Math.max(0, Math.min(n - 1, index));
    this.requestUpdate();
    void this.updateComplete.then(() => {
      this.querySelector(".hy-active")?.scrollIntoView?.({ block: "nearest" });
    });
  }

  private key(e: KeyboardEvent): void {
    const paging = this.open && (e.key === "PageDown" || e.key === "PageUp");
    if (paging || e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      e.stopPropagation();
      if (!this.open) {
        void this.search(this.text);
        return;
      }
      const step = paging ? MAX_RELATION_CHOICES : 1;
      this.move(this.at + (e.key === "ArrowDown" || e.key === "PageDown" ? step : -step));
    } else if (e.key === "Enter" && this.open) {
      e.preventDefault();
      this.pick(this.at);
    } else if (e.key === "Escape" && (this.open || this.timer || this.abort)) {
      e.preventDefault();
      e.stopPropagation();
      this.close();
    }
  }

  protected override render(): TemplateResult {
    const creates = this.creates();
    const total = this.choices.length + creates.length;
    const start = Math.floor(this.at / MAX_RELATION_CHOICES) * MAX_RELATION_CHOICES;
    const end = Math.min(start + MAX_RELATION_CHOICES, total);
    const option = (i: number) => `${this.listId}-${i}`;
    return html`<input type="text" role="combobox" aria-label=${this.label} aria-expanded=${this.open ? "true" : "false"}
        aria-controls=${this.open ? this.listId : nothing} aria-autocomplete="list" .value=${this.text}
        aria-activedescendant=${this.open && total ? option(this.at) : nothing}
        placeholder=${this.value && !this.text && this.unnamed ? this.unnamed : this.searchHint || nothing}
        @input=${(e: Event) => this.typed((e.target as HTMLInputElement).value)}
        @focus=${() => !this.value && void this.search(this.text)}
        @blur=${() => this.close()}
        @keydown=${(e: KeyboardEvent) => this.key(e)} />
      ${this.failed ? html`<span class="hy-error" role="alert">${msg("choicesFailed")}</span>` : nothing}
      ${this.open ? html`<div class="hy-relation-popup">
        <ul class="hy-relation-list" role="listbox" id=${this.listId}>
          ${!this.choices.length ? html`<li class="hy-caption">${msg("nothingFound")}</li>` : nothing}
          ${Array.from({ length: end - start }, (_, offset) => {
            const i = start + offset;
            const create = i >= this.choices.length;
            const c = create ? creates[i - this.choices.length]! : this.choices[i]!;
            return html`<li role="option" id=${option(i)} aria-posinset=${i + 1} aria-setsize=${total}
              aria-selected=${i === this.at ? "true" : "false"}
              class=${[create ? "hy-create" : "", i === this.at ? "hy-active" : ""].join(" ").trim()}
              @mousedown=${(e: Event) => (e.preventDefault(), this.pick(i))}>${create ? "+ " : nothing}<bdi>${c.label}</bdi></li>`;
          })}
        </ul>
        ${total > MAX_RELATION_CHOICES ? html`<div class="hy-relation-pages" @mousedown=${(e: Event) => e.preventDefault()}>
          <button type="button" tabindex="-1" ?disabled=${!start} @click=${() => this.move(start - MAX_RELATION_CHOICES)}>${msg("back")}</button>
          <span role="status">${start + 1}–${end} / ${total}</span>
          <button type="button" tabindex="-1" ?disabled=${end === total} @click=${() => this.move(end)}>${msg("next")}</button>
        </div>` : nothing}
      </div>` : nothing}`;
  }
}

if (!customElements.get("hy-file")) customElements.define("hy-file", HyFileElement);
if (!customElements.get("hy-relation")) customElements.define("hy-relation", HyRelationElement);

/**
 * A Markdown text area with suggestions (spec 6.5.2): typing a trigger of
 * `entries` at the start of a word opens a list fetched from its source;
 * a pick replaces the trigger and the query with the choice's `insert`.
 * While the list is open, the arrow keys move, Enter and Tab pick, and
 * Escape closes it only. The text area's own input events reach the form.
 */
export class HySuggestElement extends LitElement {
  static override properties = {
    inputId: { attribute: false },
    block: { attribute: false },
    format: { attribute: false },
    required: { attribute: false },
    placeholder: { attribute: false },
    value: { attribute: false },
    entries: { attribute: false },
    fetchPage: { attribute: false },
  };
  inputId = "";
  block = "";
  format = "";
  required = false;
  /** Example text inside the empty textarea (spec 6.5). */
  placeholder = "";
  value = "";
  /** The entries {@link suggestEntries} keeps. */
  entries: readonly SuggestEntry[] = [];
  fetchPage: ((path: string, signal?: AbortSignal) => Promise<Page>) | null = null;
  private q: SuggestQuery | null = null;
  private choices: SuggestChoice[] = [];
  private at = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private abort: AbortController | null = null;
  private listId = `hy-sug-${Math.random().toString(36).slice(2)}`;

  protected override createRenderRoot(): HTMLElement {
    return this;
  }

  override disconnectedCallback(): void {
    super.disconnectedCallback();
    this.close();
  }

  private get area(): HTMLTextAreaElement | null {
    return this.querySelector("textarea");
  }

  /** The query before the caret of the text area, or null. */
  private query(): SuggestQuery | null {
    const a = this.area;
    if (!a || a.selectionStart !== a.selectionEnd) return null;
    const caret = Array.from(a.value.slice(0, a.selectionStart)).length;
    return suggestQuery(this.entries, a.value, caret);
  }

  private typed(e: Event): void {
    // Keep the text the user typed, so a render of the list does not put back an older value.
    this.value = (e.target as HTMLTextAreaElement).value;
    if (this.q) {
      this.follow();
      return;
    }
    // Only a typed character opens the list: not a paste, a drop, composing, or text set by the page.
    if (!(e instanceof InputEvent) || e.isComposing || e.inputType !== "insertText") return;
    const q = this.query();
    if (!q) return;
    this.q = q;
    this.choices = [];
    this.at = 0;
    this.schedule(q);
  }

  /** Follows the caret while the list is open: a new query fetches again; no query of the entry closes it. */
  private follow(): void {
    if (!this.q) return;
    const q = this.query();
    if (!q || q.trigger !== this.q.trigger || q.start !== this.q.start) {
      this.close();
      return;
    }
    if (q.query !== this.q.query) {
      this.q = q;
      this.schedule(q);
    }
  }

  private schedule(q: SuggestQuery): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.search(q), q.query === "" ? 0 : RELATION_DEBOUNCE_MS);
    this.requestUpdate();
  }

  private async search(q: SuggestQuery): Promise<void> {
    const e = this.entries.find((x) => x.trigger === q.trigger);
    const path = e ? relationPath(e.source, q.query) : null;
    if (!path || !this.fetchPage) return;
    this.abort?.abort();
    const ctl = new AbortController();
    this.abort = ctl;
    try {
      const page = await this.fetchPage(path, ctl.signal);
      if (ctl.signal.aborted || this.q !== q) return;
      this.choices = suggestChoices(page).slice(0, MAX_RELATION_CHOICES);
      this.at = 0;
    } catch {
      if (ctl.signal.aborted) return;
      this.choices = [];
    }
    this.requestUpdate();
  }

  private close(): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.abort?.abort();
    if (!this.q) return;
    this.q = null;
    this.choices = [];
    this.requestUpdate();
  }

  private pick(c: SuggestChoice | undefined): void {
    const a = this.area;
    const q = this.q;
    if (!c || !a || !q) return;
    const cps = Array.from(a.value);
    const head = cps.slice(0, q.start).join("");
    const caret = Array.from(a.value.slice(0, a.selectionStart)).length;
    const tail = cps.slice(caret).join("");
    this.close();
    a.value = this.value = head + c.insert + tail;
    const at = head.length + c.insert.length;
    a.setSelectionRange(at, at);
    // The form records the new text as typed; a plain Event opens no list.
    a.dispatchEvent(new Event("input", { bubbles: true }));
  }

  private key(e: KeyboardEvent): void {
    if (!this.q || e.isComposing) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      this.at = Math.max(0, Math.min(this.choices.length - 1, this.at + (e.key === "ArrowDown" ? 1 : -1)));
      this.requestUpdate();
    } else if ((e.key === "Enter" || e.key === "Tab") && this.choices.length > 0) {
      e.preventDefault();
      e.stopPropagation();
      this.pick(this.choices[this.at]);
    } else if (e.key === "Escape") {
      // Closes the list and does nothing else, such as dropping a draft (spec 6.5.4).
      e.preventDefault();
      e.stopPropagation();
      this.close();
    }
  }

  protected override render(): TemplateResult {
    const active = this.q && this.choices[this.at] ? `${this.listId}-${this.at}` : nothing;
    return html`<textarea id=${this.inputId} data-hy-input=${this.block} data-hy-format=${this.format || nothing} rows="4"
        ?required=${this.required} placeholder=${this.placeholder || nothing} .value=${live(this.value)} aria-autocomplete="list" aria-controls=${this.listId}
        aria-expanded=${this.q ? "true" : "false"} aria-activedescendant=${active}
        @input=${(e: Event) => this.typed(e)} @keydown=${(e: KeyboardEvent) => this.key(e)}
        @keyup=${() => this.follow()} @click=${() => this.follow()} @blur=${() => this.close()}></textarea>
      ${this.q
        ? html`<ul class="hy-relation-list hy-suggest-list" role="listbox" id=${this.listId}>
            ${this.choices.map(
              (c, i) => html`<li role="option" id=${`${this.listId}-${i}`} aria-selected=${i === this.at ? "true" : "false"}
                class=${i === this.at ? "hy-active" : ""} @mousedown=${(e: Event) => (e.preventDefault(), this.pick(c))}><bdi>${c.label}</bdi></li>`,
            )}
            ${this.choices.length === 0 ? html`<li class="hy-caption">${msg("nothingFound")}</li>` : nothing}
          </ul>`
        : nothing}`;
  }
}

if (!customElements.get("hy-suggest")) customElements.define("hy-suggest", HySuggestElement);
