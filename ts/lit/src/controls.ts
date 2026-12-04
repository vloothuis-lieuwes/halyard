import { ProblemError, relationChoices, relationPath, type Choice, type Page } from "@sourcehaven/halyard";
import { html, LitElement, nothing, type TemplateResult } from "lit";
import type { FileTransport } from "./files.js";

/** The most choices a relation input offers (vocabulary 13). */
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
      ${this.uploading ? html`<span class="hy-caption" role="status">Uploading <bdi>${this.name}</bdi>…</span>` : nothing}
      ${this.error ? html`<span class="hy-error" role="alert">${this.error}</span>` : nothing}`;
  }
}

/** The message for a failed upload: the server's problem, which says what to do (spec 11.1). */
function uploadError(e: unknown): string {
  if (!(e instanceof ProblemError)) return "The file could not be uploaded.";
  if (e.problem.detail) return e.problem.detail;
  if (e.status === 413) return "The file is too large.";
  if (e.status === 429) return "Too many files wait to be sent. Submit the form, or wait and try again.";
  if (e.status === 403) return "You may not upload this file.";
  return "The file could not be uploaded.";
}

/**
 * A `relation` input (spec 6.5.2): the user types, it fetches `source`
 * with the text as `q` and offers the blocks of that page. `value` is the
 * chosen block id. Arrow keys move, Enter chooses, Escape closes.
 */
export class HyRelationElement extends LitElement {
  static override properties = { label: { type: String }, source: { type: String }, fetchPage: { attribute: false } };
  label = "";
  source = "";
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
    this.abort?.abort();
    if (this.timer) clearTimeout(this.timer);
  }

  private typed(text: string): void {
    this.text = text;
    this.value = "";
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.search(text), RELATION_DEBOUNCE_MS);
  }

  private async search(text: string): Promise<void> {
    const path = relationPath(this.source, text);
    if (!path || !this.fetchPage) return;
    this.abort?.abort();
    const ctl = new AbortController();
    this.abort = ctl;
    try {
      const page = await this.fetchPage(path, ctl.signal);
      if (ctl.signal.aborted) return;
      this.choices = relationChoices(page).slice(0, MAX_RELATION_CHOICES);
      this.failed = false;
      this.open = true;
      this.at = 0;
    } catch {
      if (ctl.signal.aborted) return;
      this.failed = true;
      this.choices = [];
    }
    this.requestUpdate();
  }

  private choose(c: Choice | undefined): void {
    if (!c) return;
    // A search still waiting would reopen the list.
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.abort?.abort();
    this.value = c.value;
    this.text = c.label;
    this.open = false;
    this.requestUpdate();
    this.dispatchEvent(new Event("input", { bubbles: true }));
  }

  private key(e: KeyboardEvent): void {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!this.open) void this.search(this.text);
      this.at = Math.max(0, Math.min(this.choices.length - 1, this.at + (e.key === "ArrowDown" ? 1 : -1)));
      this.requestUpdate();
    } else if (e.key === "Enter" && this.open) {
      e.preventDefault();
      this.choose(this.choices[this.at]);
    } else if (e.key === "Escape" && this.open) {
      e.preventDefault();
      e.stopPropagation();
      this.open = false;
      this.requestUpdate();
    }
  }

  protected override render(): TemplateResult {
    return html`<input type="text" role="combobox" aria-label=${this.label} aria-expanded=${this.open ? "true" : "false"}
        aria-controls=${this.listId} aria-autocomplete="list" .value=${this.text}
        @input=${(e: Event) => this.typed((e.target as HTMLInputElement).value)}
        @focus=${() => !this.value && !this.choices.length && void this.search(this.text)}
        @blur=${() => {
          if (this.open) {
            this.open = false;
            this.requestUpdate();
          }
        }}
        @keydown=${(e: KeyboardEvent) => this.key(e)} />
      ${this.failed ? html`<span class="hy-error" role="alert">The choices could not be loaded.</span>` : nothing}
      ${this.open
        ? html`<ul class="hy-relation-list" role="listbox" id=${this.listId}>
            ${this.choices.map(
              (c, i) => html`<li role="option" aria-selected=${i === this.at ? "true" : "false"} class=${i === this.at ? "hy-active" : ""}
                @mousedown=${(e: Event) => (e.preventDefault(), this.choose(c))}><bdi>${c.label}</bdi></li>`,
            )}
            ${this.choices.length === 0 ? html`<li class="hy-caption">Nothing found.</li>` : nothing}
          </ul>`
        : nothing}`;
  }
}

if (!customElements.get("hy-file")) customElements.define("hy-file", HyFileElement);
if (!customElements.get("hy-relation")) customElements.define("hy-relation", HyRelationElement);
