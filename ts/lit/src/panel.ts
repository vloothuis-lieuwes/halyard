/**
 * The detail panel of the inspect overlay: an {@link Inspection} drawn in
 * Halyard's terms. Every value from the page goes through a Lit text or
 * attribute binding, never through markup.
 */
import { html, nothing, type TemplateResult } from "lit";
import { keyed } from "lit/directives/keyed.js";
import type { ActionRow, DecorRow, FieldRow, Inspection, PageInfo, PropRow, Selected, TreeRef } from "./inspect.js";

/** What the panel's controls do. */
export interface PanelHandlers {
  /** Whether the item with this id is drawn in the same view, so it can be picked. */
  has(id: string): boolean;
  /** Shows the item with this id from the same view. */
  pick(id: string): void;
  close(): void;
  copy(text: string): Promise<boolean>;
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
.panel .k-nav { background: #2e7d32; } .panel .k-page { background: #00838f; }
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
.panel .gone { color: var(--warn); font-weight: 600; }
.panel .muted { color: var(--muted); }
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
  const nav = i["0 nav"];
  const pg = i["1 page"];
  return html`<section class="panel" role="dialog" aria-label="Halyard inspection">
    <header>
      <div class="top">
        ${sel
          ? html`<span class="badge k-${sel.kind}">${sel.kind}</span>${sel.type ? html`<code>${sel.type}</code>` : nothing}${renderChip(sel)}`
          : nav
            ? html`<span class="badge k-nav">nav</span><code>${nav.path}</code>`
            : html`<span class="badge k-page">page</span><strong>${pg?.title ?? (i.leaving ? "leaving view" : "no Halyard view")}</strong>`}
        <span class="tools">
          <button type="button" @click=${(e: Event) => copyTo(e, h, json)}>Copy JSON</button>
          <button type="button" class="close" @click=${h.close}>Close</button>
        </span>
      </div>
      ${sel ? html`<div class="sub"><code>${sel.id}</code>${sel.label ? html` · ${sel.label}` : nothing}${sel.layout ? html` · <span class="muted">layout markup (no label)</span>` : nothing}${sel.block ? html` · in block ${pickButton(sel.block, sel.block, h)}` : nothing}</div>` : nothing}
      ${sel?.render.problems?.length ? html`<div class="sub">decode: ${sel.render.problems.map((p) => html`<span class="chip warn"><span class="mono">${p.path || "(props)"}</span> ${p.code}</span>`)}</div>` : nothing}
      ${gone ? html`<div class="sub gone" role="status">The page has changed since: this shows the item as it was. Pick it again for the live state.</div>` : nothing}
    </header>
    <div class="body">
      ${sel ? selectedView(sel, h) : nothing}
      ${nav ? navView(nav) : nothing}
      ${i.leaving ? html`<p class="muted">The element belongs to a view that is leaving the screen.</p>` : nothing}
      ${i.none ? html`<p class="muted">No Halyard view holds the element.</p>` : nothing}
      ${pg ? pageView(pg, i["3 invalid"], !sel && !nav) : nothing}
      ${outlineText ? html`<details><summary>Outline</summary><pre>${outlineText}</pre></details>` : nothing}
      <details><summary>JSON</summary><pre>${json}</pre></details>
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
    unknown: ["not recorded", "The last render did not draw it through the client's views, such as an item a lens draws itself", ""],
  }[r.by];
  return html`<span class="chip ${cls}" title=${title}>${text}</span>`;
}

async function copyTo(e: Event, h: PanelHandlers, text: string): Promise<void> {
  const b = e.currentTarget as HTMLButtonElement;
  const ok = await h.copy(text);
  b.textContent = ok ? "Copied" : "Copy failed";
  setTimeout(() => (b.textContent = "Copy JSON"), 1200);
}

function selectedView(sel: Selected, h: PanelHandlers): TemplateResult {
  return html`
    ${sel.props.length || sel.kind !== "mark" ? section("Props", sel.props.length, propsView(sel.props)) : nothing}
    ${sel.fields?.length ? section("Fields", sel.fields.length, fieldsView(sel.fields)) : nothing}
    ${sel.decor?.length ? section("Decorations", sel.decor.length, html`<div>${sel.decor.map(decorChip)}</div>`) : nothing}
    ${section("Tree", sel.tree.children.length || null, treeView(sel, h))}
    ${section("Actions", sel.actions.length, actionsView(sel.actions))}
    ${sel.class || sel.v ? section("Class and versions", null, classView(sel)) : nothing}
    ${sel.marks?.length
      ? section(
          "Marks",
          sel.marks.length,
          html`<table>${sel.marks.map(
            (m) => html`<tr><th>${pickButton(m.id, m.id, h)}</th><td>${m.label}</td><td class="mono">${m.start}–${m.end}</td><td>${m.class ? html`class <code>${m.class}</code>` : nothing}</td></tr>`,
          )}</table>`,
        )
      : nothing}
    ${sel.links?.length
      ? section(
          "Links",
          sel.links.length,
          html`<table>${sel.links.map(
            (l) => html`<tr><th><code>${l.kind}</code></th><td>${pickButton(l.from, l.from, h)} → ${pickButton(l.to, l.to, h)}${l.label ? html` · ${l.label}` : nothing}</td></tr>`,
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

function clip(s: string, n = 240): string {
  return s.length > n ? `${s.slice(0, n)}…` : s;
}

function propsView(rows: PropRow[]): TemplateResult {
  if (!rows.length) return html`<p class="muted">No props.</p>`;
  return html`<table>${rows.map((r) => {
    const v = show(r.value);
    return html`<tr><th class="mono">${r.key}</th><td class="mono" title=${v.length > 240 ? v : ""}>${clip(v)}</td><td class="muted mono">${r.type ?? ""}</td></tr>`;
  })}</table>`;
}

function fieldsView(rows: FieldRow[]): TemplateResult {
  return html`<table>${rows.map(
    (f) => html`<tr>
      <th>${f.label}</th>
      <td>${f.value}</td>
      <td class="mono">${f.kind ? html`<span class="chip">${f.kind}</span>` : nothing}${f.raw ? html`<code>${f.raw}</code>` : nothing}${f.currency ? html` <code>${f.currency}</code>` : nothing}</td>
      <td class="muted mono">${f.field ? `field ${f.field}` : "not editable"}</td>
    </tr>`,
  )}</table>`;
}

function decorChip(d: DecorRow): TemplateResult {
  const props = d.props && Object.keys(d.props).length ? ` ${clip(JSON.stringify(d.props), 120)}` : "";
  return html`<span class="chip ${d.drawn ? "ok" : "off"}" title=${d.drawn ? "drawn" : `ignored: ${d.why ?? ""}`}><span class="mono">${d.name}${props}</span>${d.drawn ? nothing : html` · ${d.why}`}</span>`;
}

/** A button that picks item id, or its text when the item is not drawn. */
function pickButton(id: string, text: string, h: PanelHandlers, cls = "", title = ""): TemplateResult {
  if (!h.has(id)) return html`<span class="mono" title=${title || "not drawn in this view"}>${text}</span>`;
  return html`<button type="button" class="link ${cls}" title=${title} @click=${() => h.pick(id)}>${text}</button>`;
}

function refButton(r: TreeRef, h: PanelHandlers): TemplateResult {
  const text = r.label ? `${r.label}` : r.id;
  return pickButton(r.id, text, h, r.layout ? "layout" : "", `${r.kind} ${r.id} ${r.type}${r.layout ? " (layout)" : ""}`);
}

function treeView(sel: Selected, h: PanelHandlers): TemplateResult {
  const t = sel.tree;
  return html`
    <div class="crumbs"><span class="muted">page</span>${t.parents.map((p) => html`<span class="muted">›</span>${refButton(p, h)}`)}<span class="muted">›</span><strong>${sel.label || sel.id}</strong></div>
    ${t.index >= 0 ? html`<div class="muted">child ${t.index + 1} of ${t.siblings}</div>` : nothing}
    ${t.children.length
      ? html`<table>${t.children.map(
          (c) => html`<tr><th><span class="badge k-${c.kind}">${c.kind}</span></th><td>${refButton(c, h)}</td><td class="mono muted">${c.type}${c.layout ? " · layout" : ""}</td></tr>`,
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
      <strong>${a.label}</strong> <code>${a.id}</code> <span class="chip">${a.kind}</span><span class="chip">${where}${target ? html` → <span class="mono">${target}</span>` : nothing}</span>
      ${a.weight ? html`<span class="chip">${a.weight}</span>` : nothing}${a.key ? html`<span class="chip">key ${a.key}</span>` : nothing}${a.running ? html`<span class="chip warn">running</span>` : nothing}
      ${a.to ? html`<div class="mono">to ${a.to}${a.filled ? ` = ${a.filled}` : ""}${a.intent ? ` · ${a.intent}` : ""}${a.region ? ` · region ${a.region}` : ""}</div>` : nothing}
      ${a.confirm ? html`<div>confirm: ${a.confirm}</div>` : nothing}
      ${a.drops ? html`<div class="mono">drops on ${a.drops.length ? a.drops.join(", ") : "nothing"}</div>` : nothing}
      ${a.why ? html`<div class="why">${a.why}</div>` : nothing}
    </td>
  </tr>`;
}

function classView(sel: Selected): TemplateResult {
  const c = sel.class;
  return html`<table>
    ${c
      ? html`<tr><th>class</th><td><code>${c.id}</code>${c.missing ? html` <span class="why">not on the page</span>` : nothing}</td></tr>
          ${c.actions ? html`<tr><th>actions</th><td class="mono">${c.actions.join(", ") || "none"}</td></tr>` : nothing}
          ${c.edit ? html`<tr><th>edit</th><td class="mono">${c.edit.join(", ") || "none"}</td></tr>` : nothing}
          ${c.drop ? html`<tr><th>drop</th><td class="mono">${c.drop.join(", ") || "none"}</td></tr>` : nothing}
          ${c.select !== undefined ? html`<tr><th>select</th><td class="mono">${c.select}</td></tr>` : nothing}`
      : nothing}
    ${Object.entries(sel.v ?? {}).map(([k, v]) => html`<tr><th>v.<span class="mono">${k}</span></th><td class="mono">${v}</td></tr>`)}
  </table>`;
}

function navView(nav: NonNullable<Inspection["0 nav"]>): TemplateResult {
  return html`<table>${Object.entries(nav).map(([k, v]) => html`<tr><th class="mono">${k}</th><td class="mono">${clip(show(v))}</td></tr>`)}</table>`;
}

function pageView(p: PageInfo, invalid: string | undefined, open: boolean): TemplateResult {
  const row = (k: string, v: unknown): TemplateResult | typeof nothing =>
    v === undefined || v === "" ? nothing : html`<tr><th>${k}</th><td class="mono">${String(v)}</td></tr>`;
  return html`<details ?open=${open}><summary>Page <span class="n">${p.title}</span></summary>
    <table>
      ${row("title", p.title)}${row("path", p.path)}${row("position", p.position)}${row("subject", p.subject)}
      ${p.lens || p.drawnWith
        ? html`<tr><th>lens</th><td class="mono">${p.lens ?? "none"} ${p.drawnWith === "lens" ? html`<span class="chip ok">drawn by the lens</span>` : p.drawnWith ? html`<span class="chip ${p.lens ? "warn" : ""}">drawn as ${p.drawnWith === "layout" ? "a registered layout" : "the list"}</span>` : nothing}</td></tr>`
        : nothing}
      ${row("region", p.region)}${row("screen", p.screen)}${row("core", p.halyard)}
      ${p.stale ? html`<tr><th>held</th><td>shows a page that is not the live one</td></tr>` : nothing}
      ${invalid ? html`<tr><th>invalid</th><td class="why mono">${invalid}</td></tr>` : nothing}
    </table>
    ${p.facts?.length
      ? html`<div class="muted">Facts</div><table>${p.facts.map(
          (f) => html`<tr><th>${f.label}</th><td>${f.value}${f.tone !== "neutral" ? html` <span class="chip">${f.tone}</span>` : nothing}${f.raw ? html` <code>${f.kind} ${f.raw}${f.currency ? ` ${f.currency}` : ""}</code>` : nothing}${f.action ? html` <span class="chip">runs ${f.action}</span>` : nothing}</td></tr>`,
        )}</table>`
      : nothing}
    ${p.warnings?.length ? html`<div class="muted">Warnings</div><ul>${p.warnings.map((w) => html`<li><code>${w.code}</code>${w.subject ? ` ${w.subject}` : ""}${w.path ? ` ${w.path}` : ""}${w.detail ? `: ${w.detail}` : ""}</li>`)}</ul>` : nothing}
    ${p.problems?.length ? html`<div class="muted">Reported by the client</div><ul>${p.problems.map((w) => html`<li><span class="chip warn">${w.source}</span><code>${w.code}</code>${w.subject ? ` ${w.subject}` : ""}${w.path ? ` ${w.path}` : ""}${w.detail ? `: ${w.detail}` : ""}</li>`)}</ul>` : nothing}
    ${p.actions?.length ? html`<div class="muted">Page actions</div>${actionsView(p.actions)}` : nothing}
  </details>`;
}
