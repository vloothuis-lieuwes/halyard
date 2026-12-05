import { canonical, FIELD_LIST, isBulk, isQueryForm, linkName, outline, problemList, VERSION, type Action, type baseline, type Block, type Markup, type Page, type Problem, type TreeNode } from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { live } from "lit/directives/live.js";
import { repeat } from "lit/directives/repeat.js";
import type { OpenMode, PageContext } from "./context.js";
import { plainClick } from "./files.js";
import { filterBar, inlineFormView } from "./form.js";
import type { Host, View } from "./renderers.js";

/** The name of an error, never its message, which may hold server text. */
export function errorName(e: unknown): string {
  return e instanceof Error ? e.name : typeof e;
}

/** Markup nested deeper than this is drawn flat. */
export const MAX_DEPTH = 64;

/** Server text, isolated so it cannot reorder the text around it. */
export function t(s: string | undefined): TemplateResult {
  return html`<bdi>${s ?? ""}</bdi>`;
}

/** `dueDate` → `Due date`. */
export function humanize(name: string): string {
  let out = "";
  for (const c of name) {
    if (out && c !== c.toLowerCase()) out += " " + c.toLowerCase();
    else out += out ? c : c.toUpperCase();
  }
  return out;
}

/** The text of a decoded prop, or null when it is not shown. */
export function describe(v: unknown): string | null {
  if (v === null || v === undefined) return null;
  if (typeof v === "string") return v;
  if (typeof v === "boolean") return v ? "Yes" : "No";
  if (typeof v === "number") return String(v);
  if (Array.isArray(v)) return v.map(describe).filter((s): s is string => !!s).join(", ");
  if (typeof v === "object") {
    return Object.keys(v)
      .sort()
      .map((k) => {
        const d = describe((v as Record<string, unknown>)[k]);
        return d ? `${humanize(k)}: ${d}` : null;
      })
      .filter((s): s is string => !!s)
      .join(", ");
  }
  return null;
}

/** The {@link Host} renderers get for a page context. */
export function hostFor(ctx: PageContext): Host {
  return {
    blockActions: (id) => ctx.blockActions(id),
    markupActions: (id) => ctx.markupActions(id),
    fieldActions: (id, f) => ctx.fieldActions(id, f),
    pageActions: () => ctx.pageActions(),
    perform: (a, subject, opts) => ctx.perform(a, subject, opts),
    open: (p, mode) => ctx.open(p, mode),
    href: (p) => ctx.href(p),
    link: (p, content, mode, cls) => pathLink(ctx, p, content, mode, cls),
    actionHref: (a, subject) => ctx.actionHref(a, subject),
    resolver: () => ctx.resolver,
    submit: (a, perf) => ctx.submit(a, perf),
    running: (id) => ctx.isRunning(id),
    busy: (subject) => ctx.isBusy(subject),
    selection: () => ctx.selection,
    select: (id) => {
      ctx.selection = id;
      ctx.update();
    },
    chosen: () => ctx.chosen,
    choose: (id, on) => ctx.choose(id, on),
    manyActions: () => ctx.manyActions(),
    bulkBar: () => bulkBar(ctx),
    notices: () => (ctx.session.page ? pageNotices(ctx, ctx.session.page) : nothing),
    current: () => ctx.current(),
    files: () => ctx.files,
    asset: (p) => ctx.asset(p),
    dirty: (id, on) => ctx.dirty(id, on),
    update: () => ctx.update(),
    generic: (b) => genericBlock(ctx, b),
    field: (id, f) => fieldLine(ctx, id, f),
    row: (b) => blockRow(ctx, b),
    block: (b) => drawBlock(ctx, b),
    problems: () => ctx.session.problems,
    warnings: () => [...ctx.carried, ...ctx.session.warnings, ...problemList(ctx.session.page?.warnings)],
    takeFocus: () => ctx.session.takeFocus(),
  };
}

/**
 * A real link to a page path. A plain click opens it in place with mode; a
 * click with a modifier is left to the browser, so it can open a new tab.
 * The URL comes only from the app's routing, after the path rules of spec
 * 10.1 and a same-origin check. Without a URL it is a button.
 */
export function pathLink(ctx: PageContext, path: string, content: View, mode: OpenMode = "drill", cls = ""): TemplateResult {
  const url = ctx.href(path);
  const open = (e: MouseEvent): void => {
    if (url && !plainClick(e)) return;
    e.preventDefault();
    ctx.open(path, mode);
  };
  const i = intentHandlers(() => path, (p, now) => ctx.intent(p, now), (p) => ctx.leave(p));
  return url
    ? html`<a class="hy-link ${cls}" href=${url} @click=${open} @pointerenter=${i.enter} @pointerdown=${i.press} @focusin=${i.enter}
        @pointerleave=${i.off} @pointercancel=${i.off} @focusout=${i.off}>${content}</a>`
    : html`<button type="button" class="hy-link ${cls}" @click=${open} @pointerenter=${i.enter} @pointerdown=${i.press} @focusin=${i.enter}
        @pointerleave=${i.off} @pointercancel=${i.off} @focusout=${i.off}>${content}</button>`;
}

function isDrop(a: Action): boolean {
  return a.scope.level === "gesture" && a.scope.gesture === "drop";
}

/**
 * Event handlers that report intent to open path, for a prefetch (spec
 * 10.3): hover and keyboard focus after a short wait, a press at once.
 * A press on another control inside the element says nothing about it.
 */
export function intentHandlers(path: () => string | null, intent: (path: string, now: boolean) => void, leave: (path: string) => void) {
  const on = (now: boolean) => (e: Event) => {
    const control = (e.target as Element).closest("button,summary,details,input,select,textarea,label");
    if (control && control !== e.currentTarget && !control.classList.contains("hy-open")) return;
    const p = path();
    if (p) intent(p, now);
  };
  const off = (e: Event): void => {
    const to = (e as FocusEvent).relatedTarget;
    if (to instanceof Node && (e.currentTarget as Node).contains(to)) return;
    const p = path();
    if (p) leave(p);
  };
  return { enter: on(false), press: on(true), off };
}

/** Closes the menu that holds the event target. */
function closeMenu(e: Event): void {
  (e.target as Element).closest("details")?.removeAttribute("open");
}

/** A menu of actions on subject: the page when subject is undefined. The twin of a drop gesture lists its targets. */
export function actionMenu(ctx: PageContext, actions: Action[], subject?: string, label = "Actions"): View {
  if (actions.length === 0) return nothing;
  const markup = ctx.session.page?.markup ?? [];
  const item = (a: Action): TemplateResult => {
    const targets = isDrop(a) && !(a.form?.length ?? 0) ? (ctx.resolver?.dropTargets(a.id, subject ?? "") ?? []) : [];
    if (targets.length > 0) {
      return html`<div class="hy-menu-group" role="group" aria-label=${a.label}>
        <div class="hy-menu-heading">${t(a.label)}</div>
        ${targets.map(
          (id) => html`<button type="button" role="menuitem" class="hy-menu-item hy-indent"
            @click=${(e: Event) => (closeMenu(e), ctx.perform(a, subject, { target: id }))}>
            ${t(markup.find((m) => m.id === id)?.label || id)}
          </button>`,
        )}
      </div>`;
    }
    const cls = `hy-menu-item ${a.weight === "decline" ? "hy-decline" : a.weight === "main" ? "hy-main" : ""}`;
    const url = ctx.actionHref(a, subject ?? ctx.session.page?.subject ?? "");
    if (url) {
      // Plain navigation is a real link, so it can open in a new tab.
      const i = intentHandlers(() => ctx.screenPath(a, subject ?? ctx.session.page?.subject ?? ""), (p, now) => ctx.intent(p, now), (p) => ctx.leave(p));
      return html`<a role="menuitem" class=${cls} href=${url} title=${a.help ?? nothing}
        @pointerenter=${i.enter} @pointerdown=${i.press} @focusin=${i.enter} @pointerleave=${i.off} @pointercancel=${i.off} @focusout=${i.off}
        @click=${(e: MouseEvent) => {
          closeMenu(e);
          if (!plainClick(e)) return;
          e.preventDefault();
          ctx.perform(a, subject);
        }}>${t(a.label)}</a>`;
    }
    return html`<button type="button" role="menuitem" class=${cls} title=${a.help ?? nothing}
      @click=${(e: Event) => (closeMenu(e), ctx.perform(a, subject))}>${t(a.label)}${ctx.isRunning(a.id) ? html` <span class="hy-caption">…</span>` : nothing}</button>`;
  };
  return html`<details class="hy-menu">
    <summary class="hy-icon-button" aria-label=${label} title=${label}>⋯</summary>
    <div class="hy-menu-list" role="menu">${actions.map(item)}</div>
  </details>`;
}

/** Refusals or warnings. */
export function notices(problems: Problem[], refused: boolean): View {
  if (problems.length === 0) return nothing;
  return html`<ul class="hy-notices ${refused ? "hy-refused" : "hy-warnings"}" role=${refused ? "alert" : "status"}>
    ${problems.map((p) => html`<li>${t(p.detail || p.code)}</li>`)}
  </ul>`;
}

/** A block or markup the client cannot draw (spec 18.4). */
export function unsupported(label: string, type: string): TemplateResult {
  return html`<div class="hy-unsupported">
    <div class="hy-label">${t(label)}</div>
    <div class="hy-caption">Unsupported: ${t(canonical(type))}</div>
  </div>`;
}

/** Draws any block from its manifest: label, then every declared prop with a value. Field lists show their fields with their field actions. */
export function genericBlock(ctx: PageContext, b: Block): View {
  const cat = ctx.renderers.catalog;
  const types = cat.propTypes(b.type) ?? {};
  const props = (cat.decode("block", b.type, b.props ?? {})?.value ?? {}) as Record<string, unknown>;
  const order = (n: string): number => (n === "text" ? 0 : types[n] === FIELD_LIST ? 2 : 1);
  const names = Object.keys(types).sort((x, y) => order(x) - order(y) || (x < y ? -1 : x > y ? 1 : 0));
  return html`<div class="hy-generic">
    <div class="hy-label">${t(b.label || b.id)}</div>
    ${names.map((n) => {
      if (types[n] === FIELD_LIST) {
        const list = (props[n] as baseline.Field[] | undefined) ?? [];
        return list.length ? html`<dl class="hy-fields">${list.map((f) => fieldLine(ctx, b.id, f))}</dl>` : nothing;
      }
      const text = describe(props[n]);
      if (!text) return nothing;
      if (n === "text") return html`<p class="hy-text">${t(text)}</p>`;
      return html`<dl class="hy-fields"><div class="hy-field"><dt>${humanize(n)}</dt><dd>${t(text)}</dd></div></dl>`;
    })}
  </div>`;
}

/** One field of a block, with a menu of its field actions. */
export function fieldLine(ctx: PageContext, id: string, f: baseline.Field): TemplateResult {
  const actions = f.field ? ctx.fieldActions(id, f.field) : [];
  return html`<div class="hy-field">
    <dt>${t(f.label)}</dt>
    <dd>
      ${t(f.value)}
      ${actions.length === 1
        ? html`<button type="button" class="hy-icon-button" title=${actions[0]!.label} aria-label=${actions[0]!.label}
            @click=${() => ctx.perform(actions[0]!, id, { field: f.field })}>✎</button>`
        : actions.length > 1
          ? html`<details class="hy-menu">
              <summary class="hy-icon-button" aria-label=${f.label}>✎</summary>
              <div class="hy-menu-list" role="menu">
                ${actions.map(
                  (a) => html`<button type="button" role="menuitem" class="hy-menu-item"
                    @click=${(e: Event) => (closeMenu(e), ctx.perform(a, id, { field: f.field }))}>${t(a.label)}</button>`,
                )}
              </div>
            </details>`
          : nothing}
    </dd>
  </div>`;
}

function drawBlock(ctx: PageContext, b: Block): View {
  const r = ctx.renderers;
  const name = canonical(b.type);
  const draw = r.draws("block", name) ? r.views.block.get(name) : undefined;
  let v: View | null = null;
  if (draw) {
    try {
      v = draw(b, hostFor(ctx));
    } catch (e) {
      console.warn(`halyard: renderer of ${name} failed: ${errorName(e)}`);
    }
  }
  if (v === null) {
    if (draw) console.debug(`halyard: unsupported block type ${name}`);
    v = unsupported(b.label || b.id, b.type);
  }
  return r.decorate(v, "block", b.type, b.decor);
}

/** One block: its view inside its decorations, with its actions. */
export function blockRow(ctx: PageContext, b: Block): TemplateResult {
  const actions = ctx.blockActions(b.id);
  const primary = actions.find((a) => a.kind === "open" && !!a.to);
  const drag = actions.some((a) => isDrop(a));
  const problem = ctx.session.problems.some((p) => p.subject === b.id);
  const selected = ctx.selection === b.id;
  const busy = ctx.isBusy(b.id);
  const classes = [
    "hy-row",
    primary ? "hy-clickable" : "",
    ctx.highlighted === b.id ? "hy-highlight" : "",
    problem ? "hy-problem" : "",
    selected ? "hy-selected" : "",
    busy ? "hy-busy" : "",
  ];
  const click = (e: MouseEvent): void => {
    if (!primary || (e.target as Element).closest("button,summary,details,a,input,select,textarea,label")) return;
    ctx.perform(primary, b.id);
  };
  const bulk = actions.some(isBulk);
  const chosen = ctx.chosen.includes(b.id);
  const url = primary ? ctx.actionHref(primary, b.id) : null;
  const name = b.label || b.id;
  const i = intentHandlers(() => (primary ? ctx.screenPath(primary, b.id) : null), (p, now) => ctx.intent(p, now), (p) => ctx.leave(p));
  return html`<li class=${classes.filter(Boolean).join(" ")} data-hy-id=${b.id} tabindex="0" aria-invalid=${problem ? "true" : nothing}
    aria-busy=${busy ? "true" : nothing}
    draggable=${drag ? "true" : "false"}
    @focus=${() => {
      if (ctx.selection !== b.id) {
        ctx.selection = b.id;
        ctx.update();
      }
    }}
    @dragstart=${drag ? (e: DragEvent) => dragStart(ctx, b.id, e) : nothing}
    @dragend=${drag ? () => ((ctx.dragging = null), ctx.update()) : nothing}
    @click=${click}
    @pointerenter=${i.enter} @pointerdown=${i.press} @focusin=${i.enter}
    @pointerleave=${i.off} @pointercancel=${i.off} @focusout=${i.off}>
    ${bulk
      ? html`<input type="checkbox" class="hy-choose" aria-label=${`Choose ${name}`} .checked=${live(chosen)}
          @change=${(e: Event) => ctx.choose(b.id, (e.target as HTMLInputElement).checked)} />`
      : nothing}
    <div class="hy-content">${drawBlock(ctx, b)}</div>
    ${actionMenu(ctx, actions, b.id)}
    ${primary
      ? url
        ? html`<a class="hy-icon-button hy-open" href=${url} aria-label=${`${primary.label}: ${name}`}
            @click=${(e: MouseEvent) => {
              if (!plainClick(e)) return;
              e.preventDefault();
              ctx.perform(primary, b.id);
            }}>›</a>`
        : html`<button type="button" class="hy-icon-button hy-open" aria-label=${`${primary.label}: ${name}`}
            @click=${() => ctx.perform(primary, b.id)}>›</button>`
      : nothing}
  </li>`;
}

const DRAG_TYPE = "application/x-halyard-block";

function dragStart(ctx: PageContext, id: string, e: DragEvent): void {
  ctx.dragging = id;
  e.dataTransfer?.setData(DRAG_TYPE, id);
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
  ctx.update();
}

/** The drop action that lets the dragged block land on markup id, if any. */
function dropAction(ctx: PageContext, id: string): Action | null {
  return ctx.dragging ? (ctx.resolver?.dropAction(ctx.dragging, id) ?? null) : null;
}

function dropHandlers(ctx: PageContext, id: string): { over: (e: DragEvent) => void; drop: (e: DragEvent) => void } {
  return {
    over: (e) => {
      if (!dropAction(ctx, id)) return;
      e.preventDefault();
      e.stopPropagation();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    },
    drop: (e) => {
      const a = dropAction(ctx, id);
      if (!a) return;
      e.preventDefault();
      e.stopPropagation();
      const subject = ctx.dragging!;
      ctx.dragging = null;
      ctx.perform(a, subject, { target: id });
    },
  };
}

/** The header of a markup entry: the registered view, or its label, with its actions. */
function markupHeader(ctx: PageContext, m: Markup, level: number): TemplateResult {
  const r = ctx.renderers;
  const name = canonical(m.kind);
  let v: View | null = null;
  if (r.draws("markup", name)) {
    try {
      v = r.views.markup.get(name)!(m, hostFor(ctx)) ?? t(m.label || m.id);
    } catch (e) {
      console.warn(`halyard: renderer of ${name} failed: ${errorName(e)}`);
    }
  }
  v ??= unsupported(m.label || m.id, m.kind);
  return html`<div class="hy-markup-header" role="heading" aria-level=${Math.min(level + 2, 6)}>
    <div class="hy-content">${r.decorate(v, "markup", m.kind, m.decor)}</div>
    ${actionMenu(ctx, ctx.markupActions(m.id), m.id)}
  </div>`;
}

function markupSection(ctx: PageContext, n: TreeNode, depth: number): TemplateResult {
  const m = n.markup!;
  const d = dropHandlers(ctx, m.id);
  const target = !!dropAction(ctx, m.id);
  return html`<section class="hy-markup ${target ? "hy-drop-target" : ""}" data-hy-id=${m.id}
    @dragover=${d.over} @drop=${d.drop}>
    ${markupHeader(ctx, m, depth)}
    ${nodes(ctx, n.children, depth + 1)}
  </section>`;
}

/** The children of the root or a markup entry. Markup deeper than {@link MAX_DEPTH} is drawn flat. */
function nodes(ctx: PageContext, list: TreeNode[], depth: number): View {
  if (list.length === 0) return nothing;
  const out: TemplateResult[] = [];
  let run: Block[] = [];
  const flush = (): void => {
    if (run.length === 0) return;
    const blocks = run;
    out.push(html`<ul class="hy-blocks">${repeat(blocks, (b) => b.id, (b) => blockRow(ctx, b))}</ul>`);
    run = [];
  };
  for (const n of list) {
    if (n.block) {
      run.push(n.block);
    } else if (n.markup) {
      flush();
      if (depth >= MAX_DEPTH) {
        out.push(html`${markupHeader(ctx, n.markup, depth)}${flatBlocks(ctx, n.children)}`);
      } else {
        out.push(markupSection(ctx, n, depth));
      }
    }
  }
  flush();
  return html`${out}`;
}

/** Every block below list, in tree order, without markup. */
function flatBlocks(ctx: PageContext, list: TreeNode[]): TemplateResult {
  const blocks: Block[] = [];
  const stack = [...list].reverse();
  while (stack.length) {
    const n = stack.pop()!;
    if (n.block) blocks.push(n.block);
    else for (let i = n.children.length - 1; i >= 0; i--) stack.push(n.children[i]!);
  }
  return html`<ul class="hy-blocks">${repeat(blocks, (b) => b.id, (b) => blockRow(ctx, b))}</ul>`;
}

/** The page's links, with the labels of their ends. */
function links(ctx: PageContext, page: Page): View {
  const names = new Map(page.blocks.map((b) => [b.id, b.label || b.id]));
  const list = (page.links ?? []).filter((l) => names.has(l.from) && names.has(l.to));
  if (list.length === 0) return nothing;
  const r = ctx.renderers;
  return html`<section class="hy-links">
    <div class="hy-markup-header" role="heading" aria-level="2">Links</div>
    <ul class="hy-blocks">
      ${list.map((l) => {
        const from = names.get(l.from)!;
        const to = names.get(l.to)!;
        const name = canonical(l.kind);
        const custom = r.draws("link", name) ? r.views.link.get(name) : undefined;
        let v: View | null = null;
        if (custom) {
          try {
            v = custom(l, from, to, hostFor(ctx));
          } catch (e) {
            console.warn(`halyard: renderer of ${name} failed: ${errorName(e)}`);
          }
        }
        v ??= html`<div>${t(from)} → ${t(to)}</div>
          <div class="hy-caption">${r.draws("link", name) ? t(linkName(l)) : html`Unsupported: ${t(name)}`}</div>`;
        return html`<li class="hy-row"><div class="hy-content">${v}</div></li>`;
      })}
    </ul>
  </section>`;
}

/** The default layout: the outline of the page as a list (spec 13). */
function listLayout(ctx: PageContext, page: Page, root: TreeNode): TemplateResult {
  const form = formPage(ctx, page);
  return html`
    ${pageNotices(ctx, page)}
    ${bulkBar(ctx)}
    ${form
      ? inlineForm(ctx, form)
      : html`${root.children.length === 0 ? html`<p class="hy-empty">Nothing here.</p>` : nodes(ctx, root.children, 0)}${links(ctx, page)}`}
  `;
}

/** Refusals and warnings of the page. Lenses draw them too. */
export function pageNotices(ctx: PageContext, page: Page): TemplateResult {
  const s = ctx.session;
  return html`${notices(s.problems, true)}${notices([...ctx.carried, ...s.warnings, ...problemList(page.warnings)], false)}`;
}

/** The bar of a bulk choice: how many are chosen, the bulk actions that apply to all, and a way to clear (spec 6.8). */
export function bulkBar(ctx: PageContext): View {
  if (ctx.chosen.length === 0) return nothing;
  const actions = ctx.chosenActions();
  return html`<div class="hy-bulk" role="toolbar" aria-label="Chosen items">
    <span>${ctx.chosen.length} chosen</span>
    ${actions.map(
      (a) => html`<button type="button" class=${a.weight === "decline" ? "hy-decline" : ""} ?disabled=${ctx.isRunning(a.id)}
        @click=${() => ctx.performMany(a)}>${t(a.label)}</button>`,
    )}
    ${actions.length === 0 ? html`<span class="hy-caption">No action applies to all of them.</span>` : nothing}
    <button type="button" class="hy-icon-button" aria-label="Clear the choice" @click=${() => ((ctx.chosen = []), ctx.update())}>✕</button>
  </div>`;
}

/**
 * The action of a form page, or null: a page with no lens, no markup, at
 * most one block without field lists, and exactly one main page action
 * with a form. Its form is drawn in the page instead of a dialog.
 */
export function formPage(ctx: PageContext, page: Page): import("@sourcehaven/halyard").Action | null {
  const r = ctx.resolver;
  if (!r || page.lens || (page.markup?.length ?? 0) > 0 || page.blocks.length > 1) return null;
  const types = page.blocks[0] ? ctx.renderers.catalog.propTypes(page.blocks[0].type) : null;
  if (types && Object.values(types).includes(FIELD_LIST)) {
    const props = (ctx.renderers.catalog.decode("block", page.blocks[0]!.type, page.blocks[0]!.props ?? {})?.value ?? {}) as Record<string, unknown>;
    if (Object.entries(types).some(([n, ty]) => ty === FIELD_LIST && ((props[n] as unknown[] | undefined)?.length ?? 0) > 0)) return null;
  }
  const mains = r.pageActions().filter((a) => a.weight === "main" && (a.form?.length ?? 0) > 0 && !isQueryForm(a));
  return mains.length === 1 ? mains[0]! : null;
}

function inlineForm(ctx: PageContext, action: import("@sourcehaven/halyard").Action): TemplateResult {
  const page = ctx.session.page!;
  return html`${page.blocks[0] ? html`<ul class="hy-blocks">${blockRow(ctx, page.blocks[0])}</ul>` : nothing}
    ${inlineFormView(ctx, action)}`;
}

/** The notice of a held page whose fetch failed, with a retry (spec 10.3). */
export function staleNotice(ctx: PageContext): View {
  const s = ctx.session;
  if (!s.held || !s.stale) return nothing;
  return html`<div class="hy-notices hy-warnings hy-stale" role="alert">
    This page is not up to date.
    <button type="button" @click=${() => void s.load().catch(() => {})}>Try again</button>
  </div>`;
}

/** The body of a screen: the problem, a lens, or the list layout. */
export function pageBody(ctx: PageContext): View {
  const s = ctx.session;
  if (s.gone) {
    return html`<div class="hy-unavailable" role="alert">
      <div class="hy-label">Not available</div>
      <p>${t(s.gone.detail || "This page is no longer available.")}</p>
    </div>`;
  }
  const page = s.page;
  if (!page) {
    return s.streamError
      ? html`<div class="hy-unavailable" role="alert"><div class="hy-label">Cannot load the page</div><p>Trying again.</p></div>`
      : html`<div class="hy-loading" role="status">Loading…</div>`;
  }
  // Chosen blocks that left the page are no longer chosen (spec 6.8).
  ctx.pruneChosen();
  // A page with a newer major version is drawn as its outline (spec 14).
  if (typeof page.halyard === "string" && Number(page.halyard.split(".")[0]) > Number(VERSION.split(".")[0])) {
    return html`<p class="hy-notices hy-warnings" role="status">This page is newer than this app understands. It is shown in a simple form.</p>
      <pre class="hy-outline">${outline(page)}</pre>`;
  }
  const r = ctx.resolver;
  if (!r) return html`<div class="hy-unavailable" role="alert"><div class="hy-label">This page cannot be shown</div></div>`;
  return html`${filterBar(ctx, claimedBy(ctx, page))}${lensOrList(ctx, page, r)}`;
}

/** The page actions a registered lens draws itself, so the header and filter bar leave them out. */
export function claimedBy(ctx: PageContext, page: Page): ReadonlySet<string> {
  if (!page.lens) return new Set();
  const name = canonical(page.lens);
  return ctx.renderers.draws("lens", name) ? (ctx.renderers.claims.get(name)?.(page) ?? new Set()) : new Set();
}

/** The page actions for the header menu: not query forms, not claimed by the lens, not the action of a form page. */
export function headerActions(ctx: PageContext): import("@sourcehaven/halyard").Action[] {
  const page = ctx.session.page;
  if (!page) return [];
  const claimed = claimedBy(ctx, page);
  const form = formPage(ctx, page);
  return ctx.pageActions().filter((a) => !isQueryForm(a) && !claimed.has(a.id) && a !== form);
}

function lensOrList(ctx: PageContext, page: Page, r: import("@sourcehaven/halyard").Resolver): View {
  if (page.lens) {
    const name = canonical(page.lens);
    const lens = ctx.renderers.draws("lens", name) ? ctx.renderers.views.lens.get(name) : undefined;
    if (lens) {
      try {
        const v = lens(page, r.root, hostFor(ctx));
        if (v !== null) return v;
      } catch (e) {
        console.warn(`halyard: lens ${name} failed: ${errorName(e)}`);
      }
    }
  }
  for (const layout of ctx.renderers.layouts) {
    try {
      const v = layout(page, r.root, hostFor(ctx), (root) => listLayout(ctx, page, root));
      if (v !== null) return v;
    } catch (e) {
      console.warn(`halyard: layout failed: ${errorName(e)}`);
    }
  }
  return listLayout(ctx, page, r.root);
}

/** Shows whether the page is live. */
export function streamBadge(ctx: PageContext): TemplateResult {
  const s = ctx.session;
  const [cls, text] = s.gone
    ? ["hy-gone", "Gone"]
    : s.pending.length > 0
      ? ["hy-sending", "Sending"]
      : s.stream === "live"
        ? ["hy-live", "Live"]
        : s.stream === "reconnecting"
          ? ["hy-connecting", "Reconnecting"]
          : s.stream === "connecting" || !s.page
            ? // A stream opens on every navigation; hy-opening hides the badge while that is quick.
              ["hy-connecting hy-opening", "Connecting"]
            : ["hy-static", "Static"];
  return html`<span class="hy-badge ${cls}" role="status">${text}</span>`;
}
