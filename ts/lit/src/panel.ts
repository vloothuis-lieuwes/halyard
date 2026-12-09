/**
 * The detail panel of the inspect overlay: an {@link Inspection} drawn in
 * Halyard's terms. Every value from the page goes through a Lit text or
 * attribute binding, never through markup.
 */
import { html, nothing, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import type { Problem } from "@sourcehaven/halyard";
import { agentText } from "./agent.js";
import type { ActionRow, DecorRow, FieldRow, Finding, Inspection, PageInfo, PropRow, Selected, TreeRef, ViewHealth, ViewRef } from "./inspect.js";

/** What the panel's controls do. */
export interface PanelHandlers {
  /** Whether the item with this id is drawn in the same view, or in the view with screen key screen, so it can be picked. */
  has(id: string, screen?: string): boolean;
  /** Shows the item with this id from the same view, or from the view with screen key screen. */
  pick(id: string, screen?: string): void;
  /** Logs an app's view function to the console, where the browser links it to its source. */
  logView(v: ViewRef): void;
  close(): void;
  copy(text: string): Promise<boolean>;
  /** Edit mode, when the app loaded it (`@sourcehaven/halyard-lit/inspect-edit`). */
  editor?: PanelEditor;
}

/** The inspector's edit mode in the panel (spec/design/inspector-edit.md). */
export interface PanelEditor {
  /** Whether the selected item can be edited: a block or markup entry of a live view. */
  can: boolean;
  /** Whether the editor shows. */
  open: boolean;
  toggle(): void;
  /** The editor of the selected item, drawn in place of its Props and Decorations while open. */
  item(sel: Selected): TemplateResult;
  /** The edit controls of the page: its lens and the reset of every edit. */
  page(p: PageInfo): TemplateResult;
}

/** Styles of the panel, for the overlay's shadow root. */
export const PANEL_STYLE = `
.panel { --bg: #fff; --fg: #1b1b1b; --muted: #666; --line: #ddd; --head: #f3f3f3; --code: #0b5cad; --ok: #2e7d32; --bad: #c62828; --warn: #a15c00;
  position: fixed; right: 12px; bottom: 12px; width: min(600px, 92vw); max-height: 70vh; display: flex; flex-direction: column; pointer-events: auto;
  background: var(--bg); color: var(--fg); border: 1px solid #888; border-radius: 6px; box-shadow: 0 4px 16px rgb(0 0 0 / 0.25);
  font: 12px/1.4 system-ui, sans-serif; }
.panel header { padding: 6px 8px; background: var(--head); border-bottom: 1px solid var(--line); border-radius: 6px 6px 0 0; }
.panel .top { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.panel .top .tools { margin-left: auto; display: flex; gap: 4px; }
.panel .sub { margin-top: 2px; color: var(--muted); }
.panel .body { overflow: auto; padding: 4px 8px 8px; }
.panel code, .panel .mono, .panel pre { font: 11px/1.35 ui-monospace, SFMono-Regular, Menlo, monospace; }
.panel code { color: var(--code); word-break: break-all; }
.panel td, .panel th, .panel code, .panel .chip, .panel .link, .panel .sub, .panel li { unicode-bidi: isolate; }
.panel .badge { padding: 0 6px; border-radius: 3px; color: #fff; font-weight: 600; }
.panel .k-block { background: #1d6fd8; } .panel .k-markup { background: #c46a00; } .panel .k-mark { background: #8b3fc7; }
.panel .k-page { background: #00838f; } .panel .k-edits { background: #b0128c; }
.panel .body .tools button { border: 1px solid #999; border-radius: 4px; padding: 1px 8px; background: var(--bg); color: var(--fg); cursor: pointer; font: inherit; }
.panel .chip { display: inline-block; padding: 0 5px; margin: 1px 2px 1px 0; border: 1px solid var(--line); border-radius: 9px; white-space: nowrap; }
.panel .chip.ok { color: var(--ok); border-color: currentColor; } .panel .chip.bad { color: var(--bad); border-color: currentColor; }
.panel .chip.warn { color: var(--warn); border-color: currentColor; } .panel .chip.off { color: var(--muted); text-decoration: line-through; }
.panel details { border-top: 1px solid var(--line); padding: 3px 0; }
.panel details:first-child { border-top: 0; }
.panel summary { cursor: pointer; font-weight: 600; padding: 2px 0; }
.panel summary .n { color: var(--muted); font-weight: 400; }
.panel table { border-collapse: collapse; width: 100%; margin: 2px 0; }
.panel th, .panel td { text-align: left; vertical-align: top; padding: 1px 6px 1px 0; }
.panel th { color: var(--muted); font-weight: 400; white-space: nowrap; width: 1%; }
.panel tr + tr td, .panel tr + tr th { border-top: 1px dotted var(--line); }
.panel .why { color: var(--bad); }
.panel .lvl.error { color: var(--bad); } .panel .lvl.warning { color: var(--warn); } .panel .lvl.info { color: var(--muted); }
.panel .gone { color: var(--warn); font-weight: 600; }
.panel .muted { color: var(--muted); }
.panel .chip.edited { color: #b0128c; border-color: currentColor; } .panel .chip.edited.conflict { color: var(--warn); }
.panel .tools button.edit[aria-pressed="true"] { background: #b0128c; border-color: #b0128c; color: #fff; }
.panel ul { margin: 2px 0; padding-left: 16px; }
.panel .crumbs { display: flex; flex-wrap: wrap; align-items: center; gap: 2px; }
.panel .link { border: 0; background: none; padding: 0 2px; color: var(--code); cursor: pointer; font: inherit; text-decoration: underline dotted; }
.panel .link.layout { color: var(--muted); font-style: italic; }
.panel .tools button { border: 1px solid #999; border-radius: 4px; padding: 1px 8px; background: var(--bg); color: var(--fg); cursor: pointer; font: inherit; }
.panel button:focus-visible, .panel summary:focus-visible { outline: 2px solid #6aa6ff; outline-offset: 1px; }
.panel pre { margin: 2px 0; padding: 6px; white-space: pre-wrap; word-break: break-word; background: var(--head); border-radius: 4px; max-height: 40vh; overflow: auto; }
@media (prefers-color-scheme: dark) {
  .panel { --bg: #1e1e1e; --fg: #eee; --muted: #9a9a9a; --line: #3a3a3a; --head: #2a2a2a; --code: #7cb7ff; --ok: #81c784; --bad: #ef7c7c; --warn: #f0b35a; border-color: #555; }
}
`;

/** The panel for an inspection. gone: the item has left the screen since. */
export function panelView(i: Inspection, h: PanelHandlers, gone = false): TemplateResult {
  const { "4 json": page, "2 outline": outlineText, ...rest } = i;
  const json = JSON.stringify(rest, null, 2);
  const sel = i["0 selected"];
  const entry = i["0 entry"];
  const pg = i["1 page"];
  return html`<section class="panel" role="dialog" aria-label="Halyard inspection">
    <header>
      <div class="top">
        ${sel
          ? html`<span class="badge k-${sel.kind}">${sel.kind}</span>${sel.type ? html`<code>${t(sel.type)}</code>` : nothing}${renderChip(sel)}${sel.edited ? html`<span class="chip edited ${sel.edited.some((d) => d.conflict) ? "conflict" : ""}" title=${sel.edited.some((d) => d.conflict) ? "Edited locally; the server changed this item since" : "Edited locally in the inspector"}>edited</span>` : nothing}`
          : html`<span class="badge k-page">page</span><strong>${t(pg?.title ?? (i.leaving ? "leaving view" : "no Halyard view"))}</strong>`}
        <span class="tools">
          ${sel && h.editor?.can ? html`<button type="button" class="edit" aria-pressed=${String(h.editor.open)} title="Change this item locally; nothing is sent to the server" @click=${h.editor.toggle}>Edit</button>` : nothing}
          ${sel || pg ? html`<button type="button" title="Copy this item as context for a coding agent" @click=${(e: Event) => copyTo(e, h, agentText(i))}>Copy for agent</button>` : nothing}
          <button type="button" @click=${(e: Event) => copyTo(e, h, json)}>Copy JSON</button>
          <button type="button" class="close" @click=${h.close}>Close</button>
        </span>
      </div>
      ${sel ? html`<div class="sub"><code>${t(sel.id)}</code>${sel.label ? html` · ${t(sel.label)}` : nothing}${sel.layout ? html` · <span class="muted">layout markup (no label)</span>` : nothing}${sel.block ? html` · in block ${pickButton(sel.block, sel.block, h)}` : nothing}</div>` : nothing}
      ${sel?.views?.length ? html`<div class="sub">drawn by ${sel.views.map((v) => viewButton(v, h))}</div>` : nothing}
      ${sel?.render.problems?.length ? html`<div class="sub">decode: ${sel.render.problems.map((p) => html`<span class="chip warn"><span class="mono">${t(p.path || "(props)")}</span> ${t(p.code)}</span>`)}</div>` : nothing}
      ${gone ? html`<div class="sub gone" role="status">The page has changed since: this shows the item as it was. Pick it again for the live state.</div>` : nothing}
    </header>
    <div class="body">
      ${sel ? selectedView(sel, h) : nothing}
      ${!sel && pg && h.editor ? h.editor.page(pg) : nothing}
      ${entry ? section("Menu entry", null, entryView(entry)) : nothing}
      ${i.leaving ? html`<p class="muted">The element belongs to a view that is leaving the screen.</p>` : nothing}
      ${i.none ? html`<p class="muted">No Halyard view holds the element.</p>` : nothing}
      ${pg ? pageView(pg, i["3 invalid"], !sel, h) : nothing}
      ${outlineText ? html`<details @toggle=${(e: Event) => fillOnOpen(e, () => outlineText)}><summary>Outline</summary><pre></pre></details>` : nothing}
      <details @toggle=${(e: Event) => fillOnOpen(e, () => json)}><summary>JSON</summary><pre></pre></details>
      ${page ? keyed(`${pg?.screen}\n${pg?.path}\n${pg?.position}`, html`<details @toggle=${(e: Event) => fillOnOpen(e, () => JSON.stringify(page, null, 2))}><summary>Page JSON</summary><pre></pre></details>`) : nothing}
    </div>
  </section>`;
}

/** Fills the text of an opened disclosure once, so a large page costs nothing until asked for. */
function fillOnOpen(e: Event, text: () => string): void {
  const d = e.currentTarget as HTMLDetailsElement;
  const pre = d.querySelector("pre");
  if (d.open && pre && !pre.textContent) pre.textContent = text();
}

function renderChip(sel: Selected): TemplateResult {
  const r = sel.render;
  if (r.by === "unsupported") return html`<span class="chip bad" title="This client shows the item as unsupported">unsupported: ${r.why}</span>`;
  const [text, title, cls] = {
    view: ["registered view", "A registered view drew it", "ok"],
    core: ["core view", "The client's own view of a baseline type drew it", "ok"],
    label: ["label only", "Its view drew nothing, so the client shows its label", "warn"],
    layout: ["layout", "Layout markup draws no header of its own", ""],
    lens: ["drawn by the lens", "The page's lens drew it by its own means, not through a registered view. This is normal.", "ok"],
    unknown: ["no record", "The last render did not draw it through a registered view, so the inspector cannot say what drew it. This is not an error.", ""],
  }[r.by];
  return html`<span class="chip ${cls}" title=${title}>${text}</span>`;
}

async function copyTo(e: Event, h: PanelHandlers, text: string): Promise<void> {
  const b = e.currentTarget as HTMLButtonElement;
  // The label is kept on first use, so a second click while "Copied" shows restores the real one.
  const label = (b.dataset["label"] ??= b.textContent ?? "");
  const ok = await h.copy(text);
  b.textContent = ok ? "Copied" : "Copy failed";
  setTimeout(() => (b.textContent = label), 1200);
}

function selectedView(sel: Selected, h: PanelHandlers): TemplateResult {
  const editing = h.editor?.can && h.editor.open;
  return html`
    ${editing ? h.editor!.item(sel) : nothing}
    ${!editing && (sel.props.length || sel.kind !== "mark") ? section("Props", sel.props.length, propsView(sel.props)) : nothing}
    ${sel.fields?.length ? section("Fields", sel.fields.length, fieldsView(sel.fields)) : nothing}
    ${!editing && sel.decor?.length ? section("Decorations", sel.decor.length, html`<div>${sel.decor.map((d) => decorChip(d, h))}</div>`) : nothing}
    ${section("Tree", sel.tree.children.length || null, treeView(sel, h))}
    ${section("Actions", sel.actions.length, actionsView(sel.actions))}
    ${sel.class || sel.v ? section("Class and versions", null, classView(sel)) : nothing}
    ${sel.marks?.length
      ? section(
          "Marks",
          sel.marks.length,
          html`<table>${sel.marks.map(
            (m) => html`<tr><th>${pickButton(m.id, m.id, h)}</th><td>${t(m.label)}</td><td class="mono">${m.start}–${m.end}</td><td>${m.class ? html`class <code>${t(m.class)}</code>` : nothing}</td></tr>`,
          )}</table>`,
        )
      : nothing}
    ${sel.links?.length
      ? section(
          "Links",
          sel.links.length,
          html`<table>${sel.links.map(
            (l) => html`<tr><th><code>${t(l.kind)}</code></th><td>${pickButton(l.from, l.from, h)} → ${pickButton(l.to, l.to, h)}${l.label ? html` · ${t(l.label)}` : nothing}</td></tr>`,
          )}</table>`,
        )
      : nothing}
  `;
}

function section(title: string, n: number | null, body: TemplateResult, open = true): TemplateResult {
  return html`<details ?open=${open}><summary>${title}${n !== null ? html` <span class="n">(${n})</span>` : nothing}</summary>${body}</details>`;
}

/** A value as short text: strings as they are, anything else as JSON. */
function show(v: unknown): string {
  if (typeof v === "string") return JSON.stringify(v);
  const s = JSON.stringify(v);
  return s === undefined ? String(v) : s;
}

/** The most code units of one page value the panel shows; the JSON disclosure has the rest. */
const MAX_TEXT = 240;

function clip(s: string, n = MAX_TEXT): string {
  return s.length > n ? `${s.slice(0, n)}…` : s;
}

/** One page value as text: clipped, and isolated so bidi controls in it cannot reorder what is around it. */
function t(v: unknown): TemplateResult {
  return html`<bdi>${clip(String(v))}</bdi>`;
}

function propsView(rows: PropRow[]): TemplateResult {
  if (!rows.length) return html`<p class="muted">No props.</p>`;
  return html`<table>${rows.map((r) => {
    const v = show(r.value);
    return html`<tr><th class="mono">${t(r.key)}</th><td class="mono" title=${v.length > MAX_TEXT ? clip(v, 2000) : ""}>${t(v)}</td><td class="muted mono">${t(r.type ?? "")}</td></tr>`;
  })}</table>`;
}

function fieldsView(rows: FieldRow[]): TemplateResult {
  return html`<table>${rows.map(
    (f) => html`<tr>
      <th>${t(f.label)}</th>
      <td>${t(f.value)}</td>
      <td class="mono">${f.kind ? html`<span class="chip">${t(f.kind)}</span>` : nothing}${f.raw ? html`<code>${t(f.raw)}</code>` : nothing}${f.currency ? html` <code>${t(f.currency)}</code>` : nothing}</td>
      <td class="muted mono">${f.field ? html`field ${t(f.field)}` : "not editable"}</td>
    </tr>`,
  )}</table>`;
}

/** A button that logs an app's view function, named by its role and function name. */
function viewButton(v: ViewRef, h: PanelHandlers): TemplateResult {
  const label = `${v.kind === "place" ? "placement" : v.kind} view${v.fn ? ` ${v.fn}` : ""}`;
  return html`<button type="button" class="link" title="Log the function to the console; the browser links it to its source" @click=${() => h.logView(v)}>${t(label)}</button> `;
}

function decorChip(d: DecorRow, h: PanelHandlers): TemplateResult {
  const props = d.props && Object.keys(d.props).length ? ` ${clip(JSON.stringify(d.props), 120)}` : "";
  return html`<span class="chip ${d.drawn ? "ok" : "off"}" title=${d.drawn ? "drawn" : `ignored: ${d.why ?? ""}`}><span class="mono">${t(d.name + props)}</span>${d.drawn ? nothing : html` · ${d.why}`}</span>${d.view ? viewButton(d.view, h) : nothing}`;
}

/** A button that picks item id, or its text when the item is not drawn. */
function pickButton(id: string, text: string, h: PanelHandlers, cls = "", title = "", screen?: string): TemplateResult {
  if (!h.has(id, screen)) return html`<span class="mono" title=${clip(title, 400) || "not drawn in this view"}>${t(text)}</span>`;
  return html`<button type="button" class="link ${cls}" title=${clip(title, 400)} @click=${() => h.pick(id, screen)}>${t(text)}</button>`;
}

function refButton(r: TreeRef, h: PanelHandlers): TemplateResult {
  const text = r.label ? `${r.label}` : r.id;
  return pickButton(r.id, text, h, r.layout ? "layout" : "", `${r.kind} ${r.id} ${r.type}${r.layout ? " (layout)" : ""}`);
}

function treeView(sel: Selected, h: PanelHandlers): TemplateResult {
  const place = sel.tree;
  return html`
    <div class="crumbs"><span class="muted">page</span>${place.parents.map((p) => html`<span class="muted">›</span>${refButton(p, h)}`)}<span class="muted">›</span><strong>${t(sel.label || sel.id)}</strong></div>
    ${place.index >= 0 ? html`<div class="muted">child ${place.index + 1} of ${place.siblings}</div>` : nothing}
    ${place.children.length
      ? html`<table>${place.children.map(
          (c) => html`<tr><th><span class="badge k-${c.kind}">${c.kind}</span></th><td>${refButton(c, h)}</td><td class="mono muted">${t(c.type)}${c.layout ? " · layout" : ""}</td></tr>`,
        )}</table>`
      : nothing}
  `;
}

export function actionsView(rows: ActionRow[]): TemplateResult {
  if (!rows.length) return html`<p class="muted">No action of the page applies at this level.</p>`;
  return html`<table>${rows.map(actionRow)}</table>`;
}

function actionRow(a: ActionRow): TemplateResult {
  const where = [a.level, a.gesture, a.field].filter(Boolean).join(" ");
  const target = a.target === undefined ? "" : typeof a.target === "string" ? a.target : JSON.stringify(a.target);
  return html`<tr class=${a.offered ? "offered" : "not-offered"}>
    <th><span class="chip ${a.offered ? "ok" : "off"}" title=${a.offered ? "offered" : "not offered"}>${a.offered ? "✓" : "✗"}</span></th>
    <td>
      <strong>${t(a.label)}</strong> <code>${t(a.id)}</code> <span class="chip">${t(a.kind)}</span><span class="chip">${t(where)}${target ? html` → <span class="mono">${t(target)}</span>` : nothing}</span>
      ${a.byEdit ? html`<span class="chip edited" title="The page as sent does not offer it here; an inspector edit does. Nothing is sent while edits are shown.">only with edits</span>` : nothing}
      ${a.weight ? html`<span class="chip">${t(a.weight)}</span>` : nothing}${a.key ? html`<span class="chip">key ${t(a.key)}</span>` : nothing}${a.running ? html`<span class="chip warn">running</span>` : nothing}
      ${a.to ? html`<div class="mono">to ${t(a.to)}${a.filled ? html` = ${t(a.filled)}` : ""}${a.intent ? html` · ${t(a.intent)}` : ""}${a.region ? html` · region ${t(a.region)}` : ""}</div>` : nothing}
      ${a.confirm ? html`<div>confirm: ${t(a.confirm)}</div>` : nothing}
      ${a.drops ? html`<div class="mono">drops on ${t(a.drops.length ? a.drops.join(", ") : "nothing")}</div>` : nothing}
      ${a.why ? html`<div class="why">${t(a.why)}</div>` : nothing}
    </td>
  </tr>`;
}

function classView(sel: Selected): TemplateResult {
  const c = sel.class;
  return html`<table>
    ${c
      ? html`<tr><th>class</th><td><code>${t(c.id)}</code>${c.missing ? html` <span class="why">not on the page</span>` : nothing}</td></tr>
          ${c.actions ? html`<tr><th>actions</th><td class="mono">${t(c.actions.join(", ") || "none")}</td></tr>` : nothing}
          ${c.edit ? html`<tr><th>edit</th><td class="mono">${t(c.edit.join(", ") || "none")}</td></tr>` : nothing}
          ${c.drop ? html`<tr><th>drop</th><td class="mono">${t(c.drop.join(", ") || "none")}</td></tr>` : nothing}
          ${c.select !== undefined ? html`<tr><th>select</th><td class="mono">${t(c.select)}</td></tr>` : nothing}`
      : nothing}
    ${Object.entries(sel.v ?? {}).map(([k, v]) => html`<tr><th>v.<span class="mono">${t(k)}</span></th><td class="mono">${t(v)}</td></tr>`)}
  </table>`;
}

function problemView(w: Problem): TemplateResult {
  return html`<code>${t(w.code)}</code>${w.subject ? html` ${t(w.subject)}` : nothing}${w.path ? html` ${t(w.path)}` : nothing}${w.detail ? html`: ${t(w.detail)}` : nothing}`;
}

/** The menu entry a block stands for (spec 10.6). */
function entryView(entry: NonNullable<Inspection["0 entry"]>): TemplateResult {
  return html`<table>${Object.entries(entry).map(([k, v]) => html`<tr><th class="mono">${t(k)}</th><td class="mono">${t(show(v))}</td></tr>`)}</table>`;
}

function pageView(p: PageInfo, invalid: string | undefined, open: boolean, h: PanelHandlers): TemplateResult {
  const row = (k: string, v: unknown): TemplateResult | typeof nothing =>
    v === undefined || v === "" ? nothing : html`<tr><th>${k}</th><td class="mono">${t(String(v))}</td></tr>`;
  return html`<details ?open=${open}><summary>Page <span class="n">${t(p.title)}</span></summary>
    <table>
      ${row("title", p.title)}${row("path", p.path)}${row("position", p.position)}${row("subject", p.subject)}
      ${p.lens || p.drawnWith
        ? html`<tr><th>lens</th><td class="mono">${t(p.lens ?? "none")} ${p.lensView ? viewButton(p.lensView, h) : nothing}${p.drawnWith === "lens" ? html`<span class="chip ok">drawn by the lens</span>` : p.drawnWith ? html`<span class="chip ${p.lens ? "warn" : ""}">drawn as ${p.drawnWith === "layout" ? "a registered layout" : "the list"}</span>` : nothing}</td></tr>`
        : nothing}
      ${row("region", p.region)}${row("screen", p.screen)}${row("core", p.halyard)}
      ${p.stale ? html`<tr><th>held</th><td>shows a page that is not the live one</td></tr>` : nothing}
      ${invalid ? html`<tr><th>invalid</th><td class="why mono">${t(invalid)}</td></tr>` : nothing}
    </table>
    ${p.facts?.length
      ? html`<div class="muted">Facts</div><table>${p.facts.map(
          (f) =>
            html`<tr><th>${t(f.label)}</th><td>${t(f.value)}${f.tone !== "neutral" ? html` <span class="chip">${t(f.tone)}</span>` : nothing}${f.raw ? html` <code>${t(`${f.kind} ${f.raw}${f.currency ? ` ${f.currency}` : ""}`)}</code>` : nothing}${f.action ? html` <span class="chip">runs ${t(f.action)}</span>` : nothing}</td></tr>`,
        )}</table>`
      : nothing}
    ${p.warnings?.length ? html`<div class="muted">Warnings</div><ul>${p.warnings.map((w) => html`<li>${problemView(w)}</li>`)}</ul>` : nothing}
    ${p.problems?.length ? html`<div class="muted">Reported by the client</div><ul>${p.problems.map((w) => html`<li><span class="chip warn">${w.source}</span>${problemView(w)}</li>`)}</ul>` : nothing}
    ${p.actions?.length ? html`<div class="muted">Page actions</div>${actionsView(p.actions)}` : nothing}
    ${p.health?.length ? html`<div class="muted">Health</div>${findingsView(p.health, h)}` : nothing}
  </details>`;
}

const LEVEL_ICON = { error: "✖", warning: "⚠", info: "ℹ" } as const;

/** Findings as rows, worst first, each picking its item when it is drawn. */
function findingsView(list: Finding[], h: PanelHandlers, screen?: string): TemplateResult {
  return html`<table class="findings">${list.map(
    (f) => html`<tr class="level-${f.level}">
      <th><span class="lvl ${f.level}" title=${f.level} aria-label=${f.level}>${LEVEL_ICON[f.level]}</span></th>
      <td class="mono">${t(f.code)}</td>
      <td>${t(f.message)}${f.id ? html` · ${pickButton(f.id, f.id, h, "", "", screen)}` : nothing}${f.edited ? html` <span class="chip edited" title="About an item edited in the inspector: not counted in the toolbar badge">edited</span>` : nothing}</td>
    </tr>`,
  )}</table>`;
}

/** Counts of the findings that need attention: errors and warnings. */
export function problemCount(list: readonly ViewHealth[]): { count: number; worst: Finding["level"] | null } {
  let count = 0;
  let worst: Finding["level"] | null = null;
  for (const v of list) {
    for (const f of v.findings) {
      // A finding about an edited item may come from the edit, not from the server.
      if (f.edited) continue;
      if (f.more) {
        count += f.more.error + f.more.warning;
        if (f.more.error) worst = "error";
        else if (f.more.warning && worst === null) worst = "warning";
      }
      if (f.level === "info") continue;
      count++;
      if (f.level === "error" || worst === null) worst = f.level;
    }
  }
  return { count, worst };
}

/** The panel for the health of every drawn page, one section per view. */
export function healthPanelView(list: readonly ViewHealth[], h: PanelHandlers): TemplateResult {
  const { count } = problemCount(list);
  return html`<section class="panel" role="dialog" aria-label="Halyard page health">
    <header>
      <div class="top">
        <span class="badge k-page">health</span><strong>${count ? `${count} problem${count === 1 ? "" : "s"}` : "No problems"}</strong>
        <span class="tools"><button type="button" class="close" @click=${h.close}>Close</button></span>
      </div>
      <div class="sub">Errors and warnings of the pages this client draws, as it sees them. Info rows are folded.</div>
    </header>
    <div class="body">
      ${list.length
        ? list.map((v) => {
            const main = v.findings.filter((f) => f.level !== "info");
            const info = v.findings.filter((f) => f.level === "info");
            return html`<details open><summary>${v.region ? html`region ${t(v.region)} · ` : nothing}${t(v.path)} <span class="n">(${main.length})</span></summary>
              ${main.length ? findingsView(main, h, v.screen) : html`<p class="muted">No errors or warnings.</p>`}
              ${info.length ? html`<details><summary>Info <span class="n">(${info.length})</span></summary>${findingsView(info, h, v.screen)}</details>` : nothing}
            </details>`;
          })
        : html`<p class="muted">Nothing to report.</p>`}
    </div>
  </section>`;
}

/** A view with local edits, for the list of edits. */
export interface EditedView {
  /** The view's screen key, naming its app by index as in {@link healthPanelView}. */
  screen: string;
  path: string;
  items: { id: string; conflict?: true }[];
  /** The page's lens is edited. */
  lens?: true;
  /** Removes the view's edits. */
  reset(): void;
}

/** The panel listing the local edits of every drawn page. */
export function editsPanelView(list: readonly EditedView[], h: PanelHandlers): TemplateResult {
  return html`<section class="panel" role="dialog" aria-label="Halyard local edits">
    <header>
      <div class="top">
        <span class="badge k-edits">edits</span><strong>Local edits</strong>
        <span class="tools"><button type="button" class="close" @click=${h.close}>Close</button></span>
      </div>
      <div class="sub">Changes made in the inspector. They are shown only in this tab, and pages with edits send no submit.</div>
    </header>
    <div class="body">
      ${list.length
        ? list.map(
            (v) => html`<details open><summary>${t(v.path)} <span class="n">(${v.items.length + (v.lens ? 1 : 0)})</span></summary>
              <table>
                ${v.lens ? html`<tr><th>lens</th><td class="muted">the page's lens is edited</td></tr>` : nothing}
                ${v.items.map(
                  (it) => html`<tr><th>${pickButton(it.id, it.id, h, "", "", v.screen)}</th><td>${it.conflict ? html`<span class="chip warn">server changed it</span>` : html`<span class="chip edited">edited</span>`}</td></tr>`,
                )}
              </table>
              <div class="tools"><button type="button" class="reset" @click=${v.reset}>Reset all on this page</button></div>
            </details>`,
          )
        : html`<p class="muted">No local edits.</p>`}
    </div>
  </section>`;
}
