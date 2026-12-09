/**
 * The editors of the inspector's edit mode:
 * the label, type, props and decorations of a picked block or markup
 * entry, and the page's lens. Every edit goes through edit.ts into the
 * view's page session, which then shows it and sends no submit.
 *
 * Page values reach the DOM only through Lit text bindings and the
 * `defaultValue` of form controls, never as markup.
 */
import { html, nothing, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import type { DecodeProblem, Decoration, Member, PageSession } from "@sourcehaven/halyard";
import type { PageContext } from "./context.js";
import * as E from "./edit.js";
import type { PageInfo, Selected } from "./inspect.js";
import type { PanelEditor } from "./panel.js";

/** What the editor needs from the inspector. */
export interface EditorHost {
  /** The page context of the picked item's view. */
  ctx: PageContext;
  /** Whether the editor shows; kept by the inspector across picks. */
  open: boolean;
  setOpen(on: boolean): void;
  /** Redraws the panel with a fresh inspection once the app has drawn the edit. */
  refresh(): void;
  copy(text: string): Promise<boolean>;
}

/** Editor state per page session, kept across panel redraws. */
interface State {
  /** Bumped when the controls must show new values, such as after a reset: it remakes them. */
  gen: number;
  error: string;
  json: boolean;
  /** Props shown as JSON, by `<scope>\n<key>`. */
  asJSON: Set<string>;
}

const states = new WeakMap<PageSession, State>();
/** Edits waiting for a pause in typing, per page session and field. */
const timers = new WeakMap<PageSession, Map<string, ReturnType<typeof setTimeout>>>();

/** Drops the edits still waiting for a pause in typing, so a reset is not undone. */
function cancelTyping(s: PageSession): void {
  for (const t of timers.get(s)?.values() ?? []) clearTimeout(t);
  timers.delete(s);
}
/** How long typing pauses before an edit applies. */
const PAUSE_MS = 150;

function stateOf(s: PageSession): State {
  let st = states.get(s);
  if (!st) {
    st = { gen: 0, error: "", json: false, asJSON: new Set() };
    states.set(s, st);
  }
  return st;
}

/** The panel editor for a picked item or view. */
export function panelEditor(host: EditorHost, sel: Selected | undefined): PanelEditor {
  const ctx = host.ctx;
  const session = ctx.session;
  const st = stateOf(session);
  const can = !!sel && sel.kind !== "mark" && !!session.page && !session.gone && !!E.shownItem(session, sel.id);
  /** Runs an edit, keeps its error for the panel, and redraws. */
  const run = (fn: () => void, remake = false): void => {
    try {
      fn();
      st.error = "";
    } catch (e) {
      st.error = e instanceof Error ? e.message : String(e);
    }
    if (remake) st.gen++;
    host.refresh();
  };
  /** Runs fn after a pause in typing, once per key. */
  const later = (key: string, fn: () => void): void => {
    let mine = timers.get(session);
    if (!mine) timers.set(session, (mine = new Map()));
    clearTimeout(mine.get(key));
    mine.set(
      key,
      setTimeout(() => {
        mine.delete(key);
        run(fn);
      }, PAUSE_MS),
    );
  };
  // The page context forgets drafts typed under the edits when they end.
  const resetItem = (id: string): void =>
    run(() => {
      cancelTyping(session);
      E.resetItem(session, id);
    }, true);
  const resetAll = (): void =>
    run(() => {
      cancelTyping(session);
      E.resetAll(session);
    }, true);
  const copyButton = (label: string, title: string, text: () => string): TemplateResult =>
    html`<button type="button" title=${title} @click=${async (e: Event) => {
      const b = e.currentTarget as HTMLButtonElement;
      const ok = await host.copy(text());
      b.textContent = ok ? "Copied" : "Copy failed";
      setTimeout(() => (b.textContent = label), 1200);
    }}>${label}</button>`;
  const copyPage = (): TemplateResult =>
    copyButton("Copy page", "Copy the page as sent, with the edits, as JSON. It holds this page's data: remove personal data before you commit it as a fixture.", () =>
      JSON.stringify(E.editedConfirmed(session), null, 2),
    );

  return {
    can,
    open: host.open,
    toggle: () => {
      host.setOpen(!host.open);
      host.refresh();
    },
    item: (sel) => {
      const id = sel.id;
      const kind = sel.kind === "markup" ? "markup" : "block";
      const shown = E.shownItem(session, id);
      if (!shown) return html`<p class="muted">The item is no longer on the page.</p>`;
      const set = (member: E.Member, v: unknown, remake = false): void => run(() => E.setMember(session, id, member, v), remake);
      const fail = (message: string): void =>
        run(() => {
          throw new Error(message);
        });
      return html`<div class="editor">
        <p class="note">Edits are local to this client. While they show, this page sends no submit and no upload. Reads the page makes, such as for suggestions, still go to the server.</p>
        ${pauseToggle(session, host)}
        <div class="row-tools">
          ${sel.edited ? html`<button type="button" @click=${() => resetItem(id)}>Reset item</button>` : nothing}
          ${copyButton("Copy edited JSON", "Copy the item as shown, as the server would send it", () => JSON.stringify(E.shownItem(session, id), null, 2))}
          ${sel.edited ? copyButton("Copy diff", "Copy each changed member with its value before and after", () => JSON.stringify({ id, edited: E.diffOf(session, id) }, null, 2)) : nothing}
          ${copyPage()}
        </div>
        ${st.error ? html`<p class="why" role="alert">${clip(st.error)}</p>` : nothing}
        ${sel.edited ? diffView(sel.edited) : nothing}
        <div class="tabs" role="group" aria-label="Edit as">
          <button type="button" aria-pressed=${String(!st.json)} @click=${() => ((st.json = false), host.refresh())}>Form</button>
          <button type="button" aria-pressed=${String(st.json)} @click=${() => ((st.json = true), host.refresh())}>JSON</button>
        </div>
        ${keyed(`${id}\n${st.gen}\n${st.json}\n${sel.edited ? "edited" : ""}`, st.json ? jsonView(session, id, kind, run) : formView(ctx, st, id, kind, set, later, fail))}
      </div>`;
    },
    page: (p: PageInfo) => pageView(ctx, p, run, resetAll, copyPage),
  };
}

/** The switch that holds live updates while the page shows edits. The banner shows how many wait. */
function pauseToggle(session: PageSession, host: EditorHost | null): TemplateResult {
  return html`<label class="pause" title="While the page shows edits, updates from the server wait, so the page does not change under the edit. Apply updates in the banner, or a reset, lets them in.">
    <input type="checkbox" .checked=${E.pausesLive(session)} @change=${(e: Event) => {
      E.setPauseLive(session, (e.target as HTMLInputElement).checked);
      host?.refresh();
    }} />
    Pause live updates while editing
  </label>`;
}

function clip(s: string, n = 400): string {
  return s.length > n ? `${s.slice(0, n)}…` : s;
}

/** A value as short JSON text. */
function show(v: unknown): string {
  const s = JSON.stringify(v);
  return s === undefined ? "(absent)" : clip(s, 160);
}

function diffView(list: E.MemberDiff[]): TemplateResult {
  return html`<table class="diff">
    <tr><th>member</th><th>as sent</th><th>edited</th></tr>
    ${list.map(
      (d) => html`<tr>
        <td class="mono">${d.member}${d.conflict ? html` <span class="chip warn" title="The server changed this member since the edit began. Reset the item to see the server's version.">server changed it</span>` : nothing}</td>
        <td class="mono"><bdi>${"before" in d ? show(d.before) : "(absent)"}</bdi></td>
        <td class="mono"><bdi>${"after" in d ? show(d.after) : "(removed)"}</bdi></td>
      </tr>`,
    )}
  </table>`;
}

/** The JSON Pointer token of a key. */
function pointer(k: string): string {
  return k.replace(/~/g, "~0").replace(/\//g, "~1");
}

const SCALAR = new Set(["string", "integer", "number", "boolean", "enum"]);

/**
 * The rows of a props object: declared members first, in manifest order,
 * then props the manifest does not declare. set(key, undefined) removes
 * a prop.
 */
function propRows(
  st: State,
  scope: string,
  members: Record<string, Member> | undefined,
  props: Record<string, unknown>,
  problems: readonly DecodeProblem[],
  set: (k: string, v: unknown) => void,
  later: (key: string, fn: () => void) => void,
  onError: (message: string) => void,
): TemplateResult {
  const declared = Object.keys(members ?? {});
  const extra = Object.keys(props).filter((k) => !declared.includes(k));
  const row = (k: string): TemplateResult => {
    const m = members?.[k];
    const present = Object.hasOwn(props, k);
    const v = props[k];
    const json = st.asJSON.has(`${scope}\n${k}`) || !m || !SCALAR.has(m.type) || (present && !fits(m, v));
    const ps = problems.filter((p) => p.path === `/${pointer(k)}` || p.path.startsWith(`/${pointer(k)}/`));
    return html`<tr>
      <th class="mono" title=${m?.doc ?? "Not declared by the type's manifest"}>${k}${m ? nothing : html` <span class="chip off">not declared</span>`}</th>
      <td>${json ? jsonControl(m, v, present, (x) => set(k, x), onError) : control(m!, v, present, (x) => set(k, x), (fn) => later(`${scope}\n${k}`, fn))}
        ${ps.map((p) => html`<div class="why mono">${p.path} ${p.code}</div>`)}</td>
      <td class="muted mono">${m?.type ?? ""}</td>
      <td class="acts">
        ${m && SCALAR.has(m.type) ? html`<button type="button" class="link" title="Edit as JSON" @click=${() => toggleJSON(st, scope, k, set, v)}>{ }</button>` : nothing}
        ${present ? html`<button type="button" class="link" title="Remove this prop" aria-label=${`Remove ${k}`} @click=${() => set(k, undefined)}>×</button>` : nothing}
      </td>
    </tr>`;
  };
  return html`<table class="props">${[...declared, ...extra].map(row)}</table>`;
}

function toggleJSON(st: State, scope: string, k: string, set: (k: string, v: unknown) => void, v: unknown): void {
  const key = `${scope}\n${k}`;
  if (st.asJSON.has(key)) st.asJSON.delete(key);
  else st.asJSON.add(key);
  st.gen++;
  // Sets the same value, so the panel redraws with the other control.
  set(k, v);
}

/** Whether v suits the form control of member m. */
function fits(m: Member, v: unknown): boolean {
  switch (m.type) {
    case "string":
      return typeof v === "string";
    case "integer":
    case "number":
      return typeof v === "number";
    case "boolean":
      return typeof v === "boolean";
    case "enum":
      return typeof v === "string";
    default:
      return false;
  }
}

/** A form control for a scalar member. */
function control(m: Member, v: unknown, present: boolean, set: (v: unknown) => void, later: (fn: () => void) => void): TemplateResult {
  const placeholder = m.default !== undefined ? `default ${JSON.stringify(m.default)}` : "absent";
  switch (m.type) {
    case "boolean":
      return html`<select @change=${(e: Event) => {
        const x = (e.target as HTMLSelectElement).value;
        set(x === "" ? undefined : x === "true");
      }}>
        <option value="" ?selected=${!present}>(${placeholder})</option>
        <option value="true" ?selected=${v === true}>true</option>
        <option value="false" ?selected=${v === false}>false</option>
      </select>`;
    case "enum": {
      const values = m.values ?? [];
      return html`<select @change=${(e: Event) => {
        const x = (e.target as HTMLSelectElement).value;
        set(x === "\u0000" ? undefined : x);
      }}>
        <option value=${"\u0000"} ?selected=${!present}>(${placeholder})</option>
        ${present && !values.includes(v as string) ? html`<option .value=${v as string} selected>${v as string} (not allowed)</option>` : nothing}
        ${values.map((x) => html`<option .value=${x} ?selected=${v === x}>${x}</option>`)}
      </select>`;
    }
    case "integer":
    case "number":
      return html`<input type="text" inputmode="decimal" .defaultValue=${present ? String(v) : ""} placeholder=${placeholder} @input=${(e: Event) => {
        const x = (e.target as HTMLInputElement).value;
        const n = Number(x);
        // Text that is not a number is kept as typed, so the client's handling of a bad value shows.
        later(() => set(x.trim() === "" ? undefined : Number.isFinite(n) ? n : x));
      }} />`;
    default: {
      const text = present ? String(v) : "";
      const long = text.length > 60 || text.includes("\n");
      const onInput = (e: Event): void => {
        const x = (e.target as HTMLInputElement | HTMLTextAreaElement).value;
        later(() => set(x));
      };
      return long
        ? html`<textarea rows="3" .defaultValue=${text} placeholder=${placeholder} @input=${onInput}></textarea>`
        : html`<input type="text" .defaultValue=${text} placeholder=${placeholder} @input=${onInput} />`;
    }
  }
}

/** A JSON text area for any value; it applies on blur or Ctrl+Enter when the text parses. */
function jsonControl(m: Member | undefined, v: unknown, present: boolean, set: (v: unknown) => void, onError: (message: string) => void): TemplateResult {
  const commit = (el: HTMLTextAreaElement): void => {
    const text = el.value.trim();
    if (text === "") {
      if (present) set(undefined);
      return;
    }
    try {
      set(E.parseEditJSON(text));
    } catch (e) {
      onError(`JSON: ${e instanceof Error ? e.message : String(e)}`);
    }
  };
  const text = present ? JSON.stringify(v, null, 2) : "";
  return html`<textarea class="json" rows=${Math.min(8, Math.max(1, text.split("\n").length))} spellcheck="false"
    .defaultValue=${text} placeholder=${m?.default !== undefined ? `default ${JSON.stringify(m.default)}` : "absent: type JSON"}
    @change=${(e: Event) => commit(e.target as HTMLTextAreaElement)}
    @keydown=${(e: KeyboardEvent) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        commit(e.target as HTMLTextAreaElement);
      }
    }}></textarea>`;
}

/** The form tab: label, type, props and decorations. */
function formView(
  ctx: PageContext,
  st: State,
  id: string,
  kind: "block" | "markup",
  set: (member: E.Member, v: unknown, remake?: boolean) => void,
  later: (key: string, fn: () => void) => void,
  onError: (message: string) => void,
): TemplateResult {
  const session = ctx.session;
  const item = E.shownItem(session, id)!;
  const rs = ctx.renderers;
  const cat = rs.catalog;
  const type = kind === "block" ? (item as { type: string }).type : (item as { kind: string }).kind;
  const props = (item.props ?? {}) as Record<string, unknown>;
  const decor = Array.isArray(item.decor) ? item.decor : [];
  const types = cat
    .types()
    .filter((t) => t.kind === kind)
    .map((t) => t.name)
    .sort((a, b) => Number(rs.draws(kind, b)) - Number(rs.draws(kind, a)));
  const decorations = cat
    .types()
    .filter((t) => t.kind === "decoration")
    .map((t) => ({ name: t.name, here: rs.draws("decoration", t.name) && cat.decorationApplies(t.name, kind, type) }))
    .sort((a, b) => Number(b.here) - Number(a.here));
  const decorAt = (i: number, d: Decoration | null): void => {
    const next = decor.slice();
    if (d) next[i] = d;
    else next.splice(i, 1);
    set("decor", next.length ? next : undefined, !d);
  };
  const move = (i: number, by: number): void => {
    const j = i + by;
    if (j < 0 || j >= decor.length) return;
    const next = decor.slice();
    [next[i], next[j]] = [next[j]!, next[i]!];
    set("decor", next, true);
  };
  return html`
    <table class="props">
      <tr>
        <th>label</th>
        <td><input type="text" .defaultValue=${item.label ?? ""} placeholder="absent: the id names it" @input=${(e: Event) => {
          const x = (e.target as HTMLInputElement).value;
          later(`label\n${id}`, () => set("label", x));
        }} /></td>
        <td></td>
        <td class="acts">${item.label !== undefined ? html`<button type="button" class="link" title="Remove the label" aria-label="Remove the label" @click=${() => set("label", undefined, true)}>×</button>` : nothing}</td>
      </tr>
      <tr>
        <th>${kind === "block" ? "type" : "kind"}</th>
        <td><input type="text" list="hy-edit-types" spellcheck="false" .defaultValue=${type} @change=${(e: Event) => {
          const x = (e.target as HTMLInputElement).value.trim();
          if (x) set("type", x, true);
        }} />
          <datalist id="hy-edit-types">${types.map((n) => html`<option .value=${n} label=${rs.draws(kind, n) ? "" : "not drawn here"}></option>`)}</datalist></td>
        <td class="muted">${rs.draws(kind, type) ? "drawn here" : html`<span class="why">not drawn here</span>`}</td>
        <td></td>
      </tr>
    </table>
    <div class="sub-head">Props</div>
    ${propRows(st, `props\n${id}`, cat.def(kind, type)?.props, props, cat.decode(kind, type, props)?.problems ?? [], (k, v) => set(`props.${k}`, v), later, onError)}
    ${addProp((k, v) => set(`props.${k}`, v, true), onError)}
    ${kind === "block" ? html`<button type="button" class="link" title="Remove the props the type does not declare" @click=${() => {
      const declared = Object.keys(cat.def(kind, type)?.props ?? {});
      for (const k of Object.keys(props)) if (!declared.includes(k)) set(`props.${k}`, undefined, true);
    }}>Keep only declared props</button>` : nothing}
    <div class="sub-head">Decorations</div>
    ${decor.length
      ? decor.map((d, i) => {
          const name = typeof d?.name === "string" ? d.name : String(d?.name);
          const dprops = (d?.props && typeof d.props === "object" ? d.props : {}) as Record<string, unknown>;
          const drawn = rs.draws("decoration", name) && cat.decorationApplies(name, kind, type) && !!cat.decode("decoration", name, dprops)?.ok;
          return html`<div class="decor">
            <div class="decor-head">
              <code>${name}</code>
              <span class="chip ${drawn ? "ok" : "off"}">${drawn ? "drawn" : "dropped by this client"}</span>
              <span class="acts">
                <button type="button" class="link" title="Move out" aria-label=${`Move ${name} out`} ?disabled=${i === 0} @click=${() => move(i, -1)}>↑</button>
                <button type="button" class="link" title="Move in" aria-label=${`Move ${name} in`} ?disabled=${i === decor.length - 1} @click=${() => move(i, 1)}>↓</button>
                <button type="button" class="link" title="Remove" aria-label=${`Remove ${name}`} @click=${() => decorAt(i, null)}>×</button>
              </span>
            </div>
            ${propRows(st, `decor\n${id}\n${i}`, cat.def("decoration", name)?.props, dprops, cat.decode("decoration", name, dprops)?.problems ?? [], (k, v) => {
              const next: Record<string, unknown> = { ...dprops };
              if (v === undefined) delete next[k];
              else next[k] = v;
              decorAt(i, Object.keys(next).length ? { name, props: next } : { name });
            }, later, onError)}
          </div>`;
        })
      : html`<p class="muted">No decorations.</p>`}
    <form class="add" @submit=${(e: Event) => {
      e.preventDefault();
      const f = e.target as HTMLFormElement;
      const name = (f.elements.namedItem("name") as HTMLInputElement).value.trim();
      if (name) set("decor", [...decor, { name }], true);
    }}>
      <input name="name" type="text" list="hy-edit-decor" spellcheck="false" placeholder="decoration name" aria-label="Decoration to add" />
      <datalist id="hy-edit-decor">${decorations.map((d) => html`<option .value=${d.name} label=${d.here ? "" : "not drawn here"}></option>`)}</datalist>
      <button type="submit">Add decoration</button>
    </form>
  `;
}

/** A row that adds a prop by name, with a JSON value. */
function addProp(add: (k: string, v: unknown) => void, onError: (message: string) => void): TemplateResult {
  return html`<form class="add" @submit=${(e: Event) => {
    e.preventDefault();
    const f = e.target as HTMLFormElement;
    const k = (f.elements.namedItem("key") as HTMLInputElement).value.trim();
    const text = (f.elements.namedItem("value") as HTMLInputElement).value.trim();
    if (!k) return;
    try {
      add(k, text === "" ? "" : E.parseEditJSON(text));
    } catch (err) {
      onError(`JSON: ${err instanceof Error ? err.message : String(err)}`);
    }
  }}>
    <input name="key" type="text" spellcheck="false" placeholder="prop name" aria-label="Prop to add" />
    <input name="value" type="text" spellcheck="false" placeholder='JSON value, such as "text" or 3' aria-label="Its JSON value" />
    <button type="submit">Add prop</button>
  </form>`;
}

/** The members of an item that the JSON tab edits. */
const JSON_MEMBERS = ["type", "label", "props", "decor"];

/** The JSON tab: the item's type, label, props and decorations as one text, to paste an item from an agent. */
function jsonView(session: PageSession, id: string, kind: "block" | "markup", run: (fn: () => void, remake?: boolean) => void): TemplateResult {
  const item = E.shownItem(session, id)! as unknown as Record<string, unknown>;
  const typeKey = kind === "block" ? "type" : "kind";
  const shown: Record<string, unknown> = { [typeKey]: item[typeKey] };
  if (item["label"] !== undefined) shown["label"] = item["label"];
  if (item["props"] !== undefined) shown["props"] = item["props"];
  if (item["decor"] !== undefined) shown["decor"] = item["decor"];
  const applyText = (text: string): void =>
    run(() => {
      const v = E.parseEditJSON(text);
      if (!v || typeof v !== "object" || Array.isArray(v)) throw new Error("the JSON is not an object");
      const o = v as Record<string, unknown>;
      const props = o["props"] ?? {};
      if (typeof props !== "object" || Array.isArray(props) || props === null) throw new Error("props is not an object");
      const changes: [E.Member, unknown][] = [];
      const t = o[typeKey];
      if (t !== undefined) changes.push(["type", t]);
      changes.push(["label", o["label"]], ["decor", o["decor"]]);
      const now = (E.shownItem(session, id)?.props ?? {}) as Record<string, unknown>;
      for (const k of Object.keys(now)) if (!Object.hasOwn(props, k)) changes.push([`props.${k}`, undefined]);
      for (const [k, x] of Object.entries(props)) changes.push([`props.${k}`, x]);
      // All or nothing: a bad member leaves the item as it was.
      E.setMembers(session, id, changes);
      const ignored = Object.keys(o).filter((k) => k !== typeKey && !JSON_MEMBERS.includes(k));
      if (ignored.length) throw new Error(`applied; ignored members that cannot be edited: ${ignored.join(", ")}`);
    }, true);
  return html`<p class="muted">The item's ${typeKey}, label, props and decor. Other members, such as id, class or v, are ignored.</p>
    <textarea class="json whole" rows="14" spellcheck="false" .defaultValue=${JSON.stringify(shown, null, 2)} aria-label="The item as JSON"></textarea>
    <div class="row-tools"><button type="button" @click=${(e: Event) => {
      const area = (e.currentTarget as HTMLElement).closest(".editor")?.querySelector<HTMLTextAreaElement>("textarea.whole");
      if (area) applyText(area.value);
    }}>Apply JSON</button></div>`;
}

/** The page's edit controls: the lens, and the reset of every edit. */
function pageView(ctx: PageContext, p: PageInfo, run: (fn: () => void, remake?: boolean) => void, resetAll: () => void, copyPage: () => TemplateResult): TemplateResult {
  const session = ctx.session;
  if (!session.page || session.gone || p.stale) return html``;
  const lenses = ctx.renderers.catalog
    .types()
    .filter((t) => t.kind === "lens")
    .map((t) => t.name);
  const st = stateOf(session);
  return html`<details open class="editor"><summary>Edit the page</summary>
    <p class="note">Edits are local to this client. While they show, this page sends no submit and no upload. Reads the page makes, such as for suggestions, still go to the server.</p>
    ${pauseToggle(session, null)}
    ${st.error ? html`<p class="why" role="alert">${clip(st.error)}</p>` : nothing}
    ${keyed(`lens\n${st.gen}`, html`<table class="props"><tr>
      <th>lens</th>
      <td><input type="text" list="hy-edit-lenses" spellcheck="false" .defaultValue=${session.page.lens ?? ""} placeholder="none" @change=${(e: Event) => {
        const x = (e.target as HTMLInputElement).value.trim();
        run(() => E.setLens(session, x || null));
      }} />
      <datalist id="hy-edit-lenses">${lenses.map((n) => html`<option .value=${n} label=${ctx.renderers.draws("lens", n) ? "" : "not drawn here"}></option>`)}</datalist></td>
      <td class="acts">${p.lensEdit ? html`<button type="button" class="link" title="Back to the lens as sent" @click=${() => run(() => E.resetLens(session), true)}>reset</button>` : nothing}</td>
    </tr></table>`)}
    ${p.lensEdit ? diffView([p.lensEdit]) : nothing}
    <div class="row-tools">
      ${p.edited || p.lensEdit ? html`<button type="button" @click=${resetAll}>Reset all edits of the page</button>` : nothing}
      ${copyPage()}
    </div>
  </details>`;
}

/** Styles of the editor, for the overlay's shadow root. */
export const EDITOR_STYLE = `
.panel .editor { border-top: 1px solid var(--line); padding: 4px 0; }
.panel .editor .note { margin: 2px 0 4px; color: var(--muted); }
.panel .editor input, .panel .editor select, .panel .editor textarea { font: 11px/1.35 ui-monospace, SFMono-Regular, Menlo, monospace; color: var(--fg); background: var(--bg);
  border: 1px solid var(--line); border-radius: 3px; padding: 1px 4px; box-sizing: border-box; width: 100%; }
.panel .editor textarea { resize: vertical; }
.panel .editor .props td.acts, .panel .editor .acts { white-space: nowrap; width: 1%; }
.panel .editor .row-tools, .panel .editor .tabs { display: flex; flex-wrap: wrap; gap: 4px; margin: 4px 0; }
.panel .editor button:not(.link) { border: 1px solid #999; border-radius: 4px; padding: 1px 8px; background: var(--bg); color: var(--fg); cursor: pointer; font: inherit; }
.panel .editor .tabs button[aria-pressed="true"] { background: #b0128c; border-color: #b0128c; color: #fff; }
.panel .editor label.pause { display: flex; align-items: center; gap: 4px; margin: 2px 0; }
.panel .editor label.pause input { width: auto; }
.panel .editor .sub-head { margin-top: 6px; font-weight: 600; }
.panel .editor .decor { border: 1px dashed var(--line); border-radius: 4px; padding: 2px 4px; margin: 3px 0; }
.panel .editor .decor-head { display: flex; align-items: center; gap: 4px; }
.panel .editor .decor-head .acts { margin-left: auto; }
.panel .editor form.add { display: flex; gap: 4px; margin: 3px 0; }
.panel .editor form.add input { flex: 1; }
.panel .editor form.add button { white-space: nowrap; }
.panel .editor .diff th { width: auto; }
.panel .editor button:disabled { opacity: 0.4; cursor: default; }
`;
