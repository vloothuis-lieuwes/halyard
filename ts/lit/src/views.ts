import { msg, formatNumber, formatRaw } from "./i18n.js";
import { actionForm, BASELINE_FORM, FIELD_LIST, linkName, markSegments, outline, pageFacts, problemList, VERSION, type Action, type baseline, type Block, type Markup, type Page, type Problem, type TreeNode } from "@sourcehaven/halyard";
import { html, nothing, type TemplateResult } from "lit";
import { live } from "lit/directives/live.js";
import { repeat } from "lit/directives/repeat.js";
import { ref } from "lit/directives/ref.js";
import type { OpenMode, PageContext } from "./context.js";
import { plainClick } from "./files.js";
import { formElement, inputBlock } from "./form.js";
import { item } from "./items.js";
import { quoteTarget } from "./quote.js";
import type { Host, MarkItem, Placement, PlaceStyle, View } from "./renderers.js";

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
  if (typeof v === "boolean") return v ? msg("yes") : msg("no");
  if (typeof v === "number") return formatNumber(v);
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
    formActionHidden: (a) => ctx.formActionHidden(a),
    menuItems,
    marks: (id) => ctx.marks(id),
    openMarks: (ids) => ctx.openMarks(ids),
    markedText: (b) => markedText(ctx, b),
    quoteTarget: (id) => quoteTarget(ctx, id),
    quote: (id, values) => ctx.quote(id, values),
    perform: (a, subject, opts) => ctx.perform(a, subject, opts),
    open: (p, mode) => ctx.open(p, mode),
    openQuery: (a, form, values) => ctx.openQuery(a, form, values),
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
    menuHead: (head) => {
      if (head && ctx.menuHead) ctx.head = head;
      return ctx.menuHead;
    },
    menuPlacement: () => ctx.menuPlacement,
    files: () => ctx.files,
    asset: (p) => ctx.asset(p),
    dirty: (id, on) => ctx.dirty(id, on),
    update: () => ctx.update(),
    tree: (list) => nodes(ctx, list, 0),
    links: () => (ctx.session.page ? links(ctx, ctx.session.page) : nothing),
    deck: () => ctx.deck,
    presenting: () => ctx.presenting(),
    present: () => ctx.present(),
    generic: (b) => genericBlock(ctx, b),
    input: (b) => inputBlock(ctx, b),
    field: (id, f) => fieldLine(ctx, id, f),
    row: (b) => blockRow(ctx, b),
    block: (b) => html`${item(b.id, drawBlock(ctx, b))}`,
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
  return url
    ? html`<a class="hy-link ${cls}" href=${url} @click=${open}>${content}</a>`
    : html`<button type="button" class="hy-link ${cls}" @click=${open}>${content}</button>`;
}

export function isDrop(a: Action): boolean {
  return a.scope.level === "gesture" && a.scope.gesture === "drop";
}

/** The class of an action's weight (spec 6.1.5). */
export function weightClass(a: Action): string {
  return a.weight === "main" ? "hy-main" : a.weight === "danger" ? "hy-danger" : a.weight === "decline" ? "hy-decline" : "";
}

/** Page actions of weight `main` as header buttons with their key hint (spec 6.1.5). */
export function actionButtons(ctx: PageContext, actions: Action[]): View {
  if (actions.length === 0) return nothing;
  return html`<div class="hy-header-actions">${actions.map(
    (a) => html`<button type="button" data-hy-header-action=${a.id} class=${weightClass(a)} title=${a.help ?? nothing} ?disabled=${ctx.isRunning(a.id)}
      @click=${() => ctx.perform(a)}>${t(a.label)}${a.key ? html`<kbd>${a.key}</kbd>` : nothing}</button>`,
  )}</div>`;
}

/** Closes the menu that holds the event target. */
function closeMenu(e: Event): void {
  (e.target as Element).closest("details")?.removeAttribute("open");
}

/**
 * A menu of actions on subject: the page when subject is undefined. The twin
 * of a drop gesture lists its targets. After the actions come the block's
 * marks, by label, each with its actions, even when it has none (spec 3.1).
 */
/** How {@link actionMenu} draws its button. */
export interface MenuLook {
  /** A button with the label as its text, instead of "⋯". */
  text?: boolean;
  /** Draw the text button as the main button. */
  main?: boolean;
  extra?: View;
}

function menuItems(actions: Action[], draw: (action: Action) => View, extra: View = nothing): View {
  const ordinary: Action[] = [];
  const danger: Action[] = [];
  const groups = new Map<string, Action[]>();
  for (const action of actions) {
    const name = action.props?.["menu"];
    if (action.weight === "danger") danger.push(action);
    else if (typeof name === "string" && name.trim()) {
      if (!groups.has(name)) groups.set(name, []);
      groups.get(name)!.push(action);
    } else ordinary.push(action);
  }
  return html`${ordinary.map(draw)}${Array.from(groups, ([name, group]) => html`
    <div class="hy-menu-section" role="group" aria-label=${name}>
      <div class="hy-menu-heading">${t(name)}</div>
      ${group.map(draw)}
    </div>`)}
    ${extra}
    ${danger.length && (ordinary.length || groups.size || extra !== nothing) ? html`<hr role="separator" />` : nothing}
    ${danger.map(draw)}`;
}

export function actionMenu(ctx: PageContext, actions: Action[], subject?: string, label = msg("actions"), marks: readonly MarkItem[] = [], look: MenuLook = {}): View {
  if (actions.length === 0 && marks.length === 0 && (!look.extra || look.extra === nothing)) return nothing;
  const markup = ctx.session.page?.markup ?? [];
  const item = (a: Action): TemplateResult => {
    const targets = isDrop(a) ? (ctx.resolver?.dropTargets(a.id, subject ?? "") ?? []) : [];
    if (targets.length > 0) {
      return html`<div class="hy-menu-group" role="group" aria-label=${a.label}>
        <div class="hy-menu-heading">${t(a.label)}</div>
        ${targets.map(
          (id) => html`<button type="button" role="menuitem" class="hy-menu-item hy-indent"
            @click=${(e: Event) => (closeMenu(e), ctx.perform(a, subject, { target: id }))}>
            ${t(markup.find((m) => m.id === id)?.label || msg("item"))}
          </button>`,
        )}
      </div>`;
    }
    const cls = `hy-menu-item ${weightClass(a)}`;
    const url = ctx.actionHref(a, subject ?? ctx.session.page?.subject ?? "");
    if (url) {
      // Plain navigation is a real link, so it can open in a new tab.
      return html`<a role="menuitem" class=${cls} href=${url} title=${a.help ?? nothing}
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
  const button = look.text
    ? html`<summary class="hy-menu-text ${look.main ? "hy-main" : ""}">${label}<span class="hy-menu-chevron" aria-hidden="true">▾</span></summary>`
    : html`<summary class="hy-icon-button" aria-label=${label} title=${label}>⋯</summary>`;
  return html`<details class="hy-menu">
    ${button}
    <div class="hy-menu-list" role="menu">${menuItems(actions, item, look.extra)}${marks.map(
      ({ mark, actions: acts }) => html`<div class="hy-menu-group" role="group" aria-label=${mark.label}>
        <div class="hy-menu-heading hy-mark-heading">${t(mark.label)}</div>
        ${acts.map(
          (a) => html`<button type="button" role="menuitem" class="hy-menu-item hy-indent ${weightClass(a)}" title=${a.help ?? nothing}
            @click=${(e: Event) => (closeMenu(e), ctx.perform(a, mark.id))}>${t(a.label)}</button>`,
        )}
      </div>`,
    )}</div>
  </details>`;
}

/**
 * The text of block b with its kept marks (spec 3.1), in an element the
 * user can quote from (spec 6.4). A run covered by marks is a `<mark>`;
 * clicking it activates those marks. The text itself is unchanged.
 */
export function markedText(ctx: PageContext, b: Block): View {
  const text = b.props?.["text"];
  if (typeof text !== "string" || text === "") return nothing;
  const marks = ctx.resolver?.marksOf(b.id) ?? [];
  const runs = markSegments(text, marks).map((s) => {
    if (s.marks.length === 0) return html`${s.text}`;
    // The title names the first mark only, so the output stays bounded.
    const title = s.marks.length > 1 ? msg("markMore", s.marks[0]!.label, formatNumber(s.marks.length - 1)) : s.marks[0]!.label;
    return html`<mark class="hy-mark" data-hy-mark=${s.marks[0]!.id} title=${title} @click=${(e: Event) => {
      e.stopPropagation();
      // A click that ends a text selection does not activate the marks.
      if (!document.getSelection()?.isCollapsed) return;
      ctx.openMarks(s.marks.map((m) => m.id));
    }}>${s.text}</mark>`;
  });
  return html`<p class="hy-text" data-hy-text ${quoteTarget(ctx, b.id)}><bdi>${runs}</bdi></p>`;
}

/** Refusals or warnings. */
export function notices(problems: Problem[], refused: boolean): View {
  if (problems.length === 0) return nothing;
  return html`<ul class="hy-notices ${refused ? "hy-refused" : "hy-warnings"}" role=${refused ? "alert" : "status"}>
    ${problems.map((p) => html`<li>${t(p.detail || p.code)}</li>`)}
  </ul>`;
}

/** An unsupported placeholder: the label, when there is one, and the type. Never the id (spec 3, 18.4). */
export function unsupported(label: string | undefined, type: string): TemplateResult {
  return html`<div class="hy-unsupported">
    ${label ? html`<div class="hy-label">${t(label)}</div>` : nothing}
    <div class="hy-caption">Unsupported: ${t(type)}</div>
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
    ${b.label ? html`<div class="hy-label">${t(b.label)}</div>` : nothing}
    ${names.map((n) => {
      if (types[n] === FIELD_LIST) {
        const list = (props[n] as baseline.Field[] | undefined) ?? [];
        return list.length ? html`<dl class="hy-fields">${list.map((f) => fieldLine(ctx, b.id, f))}</dl>` : nothing;
      }
      const text = describe(props[n]);
      if (!text) return nothing;
      if (n === "text") return typeof b.props?.["text"] === "string" ? markedText(ctx, b) : html`<p class="hy-text">${t(text)}</p>`;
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
      ${t(formatRaw(f.kind, f.raw, f.currency) ?? f.value)}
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
  const area = ctx.area(b);
  if (area !== undefined) {
    ctx.drawnAs.set(b.id, "view");
    return area;
  }
  const r = ctx.renderers;
  const name = b.type;
  const draw = r.draws("block", name) ? r.views.block.get(name) : undefined;
  let v: View | null = null;
  if (draw) {
    try {
      v = draw(b, hostFor(ctx));
    } catch (e) {
      console.warn(`halyard: renderer of ${name} failed: ${errorName(e)}`);
    }
  }
  ctx.drawnAs.set(b.id, v === null ? "unsupported" : "view");
  if (v === null) {
    if (draw) console.debug(`halyard: unsupported block type ${name}`);
    v = unsupported(b.label, b.type);
  }
  return r.decorate(v, "block", b.type, b.decor, (p) => ctx.asset(p));
}

/** One block: its view inside its decorations, with its actions. */
export function blockRow(ctx: PageContext, b: Block, cell?: { class: string; style: Vars }): TemplateResult {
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
    ctx.currentEntry === b.id ? "hy-current" : "",
    cell?.class ?? "",
  ];
  const click = (e: MouseEvent): void => {
    if (!primary || (e.target as Element).closest("button,summary,details,a,input,select,textarea,label")) return;
    // A click that ends a text selection selects text; it opens nothing (spec 6.4).
    if (!document.getSelection()?.isCollapsed) return;
    ctx.perform(primary, b.id);
  };
  const bulk = ctx.selectKey(b.id) !== null;
  const chosen = ctx.chosen.includes(b.id);
  const url = primary ? ctx.actionHref(primary, b.id) : null;
  // A control needs a name; a block without a label gets the neutral word, never its id (spec 3).
  const name = b.label || msg("item");
  return html`<li ?hidden=${ctx.inputPresentation(b.id) === "hidden"} class=${classes.filter(Boolean).join(" ")} ${cell ? cssVars(cell.style) : nothing} data-hy-id=${b.id} tabindex="0" aria-invalid=${problem ? "true" : nothing}
    aria-current=${ctx.currentEntry === b.id ? "page" : nothing}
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
    @click=${click}>
    ${bulk
      ? html`<input type="checkbox" class="hy-choose" aria-label=${msg("chooseItem", name)} .checked=${live(chosen)}
          @change=${(e: Event) => ctx.choose(b.id, (e.target as HTMLInputElement).checked)} />`
      : nothing}
    <div class="hy-content">${drawBlock(ctx, b)}</div>
    ${/* The row itself opens the primary action, so the menu leaves it out. */ actionMenu(ctx, actions.filter((a) => a !== primary), b.id, undefined, ctx.marks(b.id))}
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

/**
 * Whether the label of form markup m repeats the page title (trimmed, exact
 * text), as on a task page that holds one form (spec 6.5). The client then
 * leaves out the label heading; the form element keeps the label as its
 * accessible name.
 */
function repeatsTitle(ctx: PageContext, m: Markup): boolean {
  const label = m.label?.trim() ?? "";
  return label !== "" && label === (ctx.session.page?.title ?? "").trim() && isOuterForm(ctx, m);
}

/**
 * The header of a markup entry: the registered view, or its label, with its
 * actions. A form draws its form actions after its last block instead
 * (spec 6.5); other markup, such as an aside, draws form actions scoped to
 * it here, as any markup action. A form whose label repeats the page title
 * draws no label, only its other actions.
 */
function markupHeader(ctx: PageContext, m: Markup, level: number): View {
  const r = ctx.renderers;
  const name = m.kind;
  const actions = ctx.markupActions(m.id).filter((a) => !isOuterForm(ctx, m) || actionForm(a) !== m.id);
  let v: View | null = null;
  if (r.draws("markup", name)) {
    try {
      v = r.views.markup.get(name)!(m, hostFor(ctx));
      ctx.drawnAs.set(m.id, v == null ? "label" : "view");
      if (v == null && repeatsTitle(ctx, m)) {
        return actions.length ? html`<div class="hy-markup-header"><div class="hy-content"></div>${actionMenu(ctx, actions, m.id)}</div>` : nothing;
      }
      v ??= t(m.label ?? "");
    } catch (e) {
      console.warn(`halyard: renderer of ${name} failed: ${errorName(e)}`);
    }
  }
  if (v == null) {
    ctx.drawnAs.set(m.id, "unsupported");
    v = unsupported(m.label, m.kind);
  }
  return html`<div class="hy-markup-header" role="heading" aria-level=${Math.min(level + 2, 6)}>
    <div class="hy-content">${r.decorate(v, "markup", m.kind, m.decor, (p) => ctx.asset(p))}</div>
    ${actionMenu(ctx, actions, m.id)}
  </div>`;
}

/** Whether m is a form drawn as a form element: form markup without a form ancestor (spec 6.5). */
function isOuterForm(ctx: PageContext, m: Markup): boolean {
  const r = ctx.resolver;
  return m.kind === BASELINE_FORM && !!r && r.formOf(m.id) === null;
}

function markupSection(ctx: PageContext, n: TreeNode, depth: number, nest: number): TemplateResult {
  const m = n.markup!;
  const d = dropHandlers(ctx, m.id);
  const target = !!dropAction(ctx, m.id);
  return html`<section class="hy-markup ${target ? "hy-drop-target" : ""}" data-hy-id=${m.id}
    @dragover=${d.over} @drop=${d.drop}>
    ${isOuterForm(ctx, m)
      ? formElement(ctx, m, html`${markupHeader(ctx, m, depth)}${children(ctx, m, n.children, depth + 1, nest)}`)
      : html`${markupHeader(ctx, m, depth)}${children(ctx, m, n.children, depth + 1, nest)}`}
  </section>`;
}

/** The children of the root or a markup entry. Markup deeper than {@link MAX_DEPTH} is drawn flat. */
function nodes(ctx: PageContext, list: TreeNode[], depth: number, nest = 0): View {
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
      out.push(html`${markupNode(ctx, n, depth, nest)}`);
    }
  }
  flush();
  return html`${out}`;
}

/** A markup node as the list draws it: a section, or for layout markup its children. */
function markupNode(ctx: PageContext, n: TreeNode, depth: number, nest: number): View {
  const m = n.markup!;
  if (!m.label) {
    // Layout markup (core 4.6): no section, heading or actions; children at
    // this depth, inside its decorations. Layout nested deeper than
    // MAX_DEPTH is drawn flat.
    if (nest + depth >= MAX_DEPTH) return flatBlocks(ctx, n.children);
    return ctx.renderers.decorate(children(ctx, m, n.children, depth, nest + 1), "markup", m.kind, m.decor, (p) => ctx.asset(p));
  }
  if (nest + depth >= MAX_DEPTH) {
    const flat = html`${markupHeader(ctx, m, depth)}${flatBlocks(ctx, n.children)}`;
    return isOuterForm(ctx, m) ? formElement(ctx, m, flat) : flat;
  }
  return markupSection(ctx, n, depth, nest);
}

const CLASS_NAME = /^[a-z][a-z0-9-]*$/;
const VAR_NAME = /^--[A-Za-z0-9_-]+$/;

/** The class names of a placement that are safe to put in the DOM. */
function placeClass(s: PlaceStyle | undefined): string {
  return typeof s?.class === "string" ? s.class.split(/\s+/).filter((c) => CLASS_NAME.test(c)).join(" ") : "";
}

/** CSS variables by name. */
type Vars = Record<string, string>;

/** The number variables of a placement; other names and values are dropped. */
function placeVars(s: PlaceStyle | undefined): Vars {
  const out: Vars = {};
  if (!s?.vars || typeof s.vars !== "object") return out;
  for (const [k, v] of Object.entries(s.vars)) if (VAR_NAME.test(k) && typeof v === "number" && Number.isFinite(v)) out[k] = String(v);
  return out;
}

/** The variables last set on each element, so a redraw removes the ones that are gone. */
const varsSet = new WeakMap<Element, string[]>();

/**
 * Sets vars on the element with `style.setProperty`. The CSSOM is allowed
 * under `style-src 'self'`, unlike a style attribute, which a template
 * binding would write on the first render.
 */
function cssVars(vars: Vars): unknown {
  return ref((el) => {
    if (!(el instanceof HTMLElement)) return;
    for (const k of varsSet.get(el) ?? []) if (!(k in vars)) el.style.removeProperty(k);
    for (const [k, v] of Object.entries(vars)) el.style.setProperty(k, v);
    varsSet.set(el, Object.keys(vars));
  });
}

/** The placement of markup m's children, or null to draw them as a plain list. */
function placementOf(ctx: PageContext, m: Markup, list: readonly TreeNode[]): Placement | null {
  const r = ctx.renderers;
  const fn = r.views.place.get(m.kind);
  if (!fn || r.catalog.kind(m.kind) !== "markup") return null;
  try {
    const p = fn(m, list);
    return p && typeof p === "object" ? p : null;
  } catch (e) {
    console.warn(`halyard: placement of ${m.kind} failed: ${errorName(e)}`);
    return null;
  }
}

/**
 * The children of markup m. With a placement, each child is one cell of one
 * list, in block order: a block as its row, labelled markup as its section,
 * unlabelled markup as its own children. Without one, a plain list.
 */
function children(ctx: PageContext, m: Markup, list: TreeNode[], depth: number, nest: number): View {
  if (list.length === 0) return nothing;
  const p = placementOf(ctx, m, list);
  if (!p) return nodes(ctx, list, depth, nest);
  const cells = Array.isArray(p.cells) ? p.cells : [];
  return html`<ul class="hy-blocks hy-placed ${placeClass(p)}" ${cssVars(placeVars(p))}>
    ${repeat(
      list,
      (c) => c.block?.id ?? c.markup?.id ?? "",
      (c, i) => {
        const cell = { class: `hy-cell ${placeClass(cells[i])}`, style: placeVars(cells[i]) };
        if (c.block) return blockRow(ctx, c.block, cell);
        return html`<li class=${cell.class} ${cssVars(cell.style)}>${c.markup ? markupNode(ctx, c, depth, nest) : nothing}</li>`;
      },
    )}
  </ul>`;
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
  const names = new Map(page.blocks.map((b) => [b.id, b.label || msg("item")]));
  const list = (page.links ?? []).filter((l) => names.has(l.from) && names.has(l.to));
  if (list.length === 0) return nothing;
  const r = ctx.renderers;
  return html`<section class="hy-links">
    <div class="hy-markup-header" role="heading" aria-level="2">${msg("links")}</div>
    <ul class="hy-blocks">
      ${list.map((l) => {
        const from = names.get(l.from)!;
        const to = names.get(l.to)!;
        const name = l.kind;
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
  return html`
    ${pageNotices(ctx, page)}
    ${bulkBar(ctx)}
    ${root.children.length === 0 ? html`<p class="hy-empty">${msg("nothingHere")}</p>` : nodes(ctx, root.children, 0)}${links(ctx, page)}
  `;
}

/** Refusals and warnings of the page. Lenses draw them too. */
export function pageNotices(ctx: PageContext, page: Page): TemplateResult {
  const s = ctx.session;
  return html`${notices(s.problems, true)}${notices([...ctx.carried, ...s.warnings, ...problemList(page.warnings)], false)}`;
}

/** The bar of a bulk choice: how many are chosen, the bulk actions that apply to any, with "(n of m)" when not to all, and a way to clear (spec 6.8). */
export function bulkBar(ctx: PageContext): View {
  if (ctx.chosen.length === 0) return nothing;
  const actions = ctx.chosenActions();
  return html`<div class="hy-bulk" role="toolbar" aria-label=${msg("chosenItems")}>
    <span>${msg("chosen", formatNumber(ctx.chosen.length))}</span>
    ${actions.map(
      ({ action: a, subjects }) => html`<button type="button" class=${weightClass(a)} ?disabled=${ctx.isRunning(a.id)}
        @click=${() => ctx.performMany(a)}>${t(a.label)}${subjects.length < ctx.chosen.length ? ` ${msg("nOfM", formatNumber(subjects.length), formatNumber(ctx.chosen.length))}` : ""}</button>`,
    )}
    ${actions.length === 0 ? html`<span class="hy-caption">${msg("noActionApplies")}</span>` : nothing}
    <button type="button" class="hy-icon-button" aria-label=${msg("clearChoice")} @click=${() => ((ctx.chosen = []), ctx.update())}>✕</button>
  </div>`;
}

/** The body of a screen: the problem, a lens, or the list layout. */
export function pageBody(ctx: PageContext): View {
  // The lens offers a head of the menu again on every draw.
  ctx.head = null;
  const s = ctx.session;
  if (s.gone) {
    return html`<div class="hy-unavailable" role="alert">
      <div class="hy-label">${msg("notAvailable")}</div>
      <p>${t(s.gone.detail || msg("pageGone"))}</p>
    </div>`;
  }
  const page = s.page;
  if (!page) {
    return s.streamError
      ? html`<div class="hy-unavailable" role="alert"><div class="hy-label">${msg("cannotLoad")}</div><p>${msg("tryingAgain")}</p></div>`
      : html`<div class="hy-loading" role="status">${msg("loading")}</div>`;
  }
  // Chosen blocks that left the page are no longer chosen (spec 6.8).
  ctx.pruneChosen();
  // A page with a newer major version is drawn as its outline (spec 14).
  if (typeof page.halyard === "string" && Number(page.halyard.split(".")[0]) > Number(VERSION.split(".")[0])) {
    return html`<p class="hy-notices hy-warnings" role="status">${msg("newerPage")}</p>
      <pre class="hy-outline">${outline(page, { forUser: true, item: msg("item") })}</pre>`;
  }
  const r = ctx.resolver;
  if (!r) return html`<div class="hy-unavailable" role="alert"><div class="hy-label">${msg("cannotShow")}</div></div>`;
  return lensOrList(ctx, page, r);
}

/** The page actions a registered lens draws itself, so the header and filter bar leave them out. */
export function claimedBy(ctx: PageContext, page: Page): ReadonlySet<string> {
  if (!page.lens) return new Set();
  const name = page.lens;
  return ctx.renderers.draws("lens", name) ? (ctx.renderers.claims.get(name)?.(page) ?? new Set()) : new Set();
}

/** The page actions for the header: those the lens does not claim. */
export function headerActions(ctx: PageContext): import("@sourcehaven/halyard").Action[] {
  const page = ctx.session.page;
  if (!page) return [];
  const claimed = claimedBy(ctx, page);
  return ctx.pageActions().filter((a) => !claimed.has(a.id));
}

function lensOrList(ctx: PageContext, page: Page, r: import("@sourcehaven/halyard").Resolver): View {
  ctx.drawnAs.clear();
  ctx.drawnWith = "list";
  if (page.lens) {
    const name = page.lens;
    const lens = ctx.renderers.draws("lens", name) ? ctx.renderers.views.lens.get(name) : undefined;
    if (lens) {
      try {
        const v = lens(page, r.root, hostFor(ctx));
        if (v !== null) {
          ctx.drawnWith = "lens";
          return v;
        }
      } catch (e) {
        // A failed lens offers no head: the list draws the whole page.
        ctx.head = null;
        console.warn(`halyard: lens ${name} failed: ${errorName(e)}`);
      }
    }
  }
  for (const layout of ctx.renderers.layouts) {
    try {
      const v = layout(page, r.root, hostFor(ctx), (root) => listLayout(ctx, page, root));
      if (v !== null) {
        ctx.drawnWith = "layout";
        return v;
      }
    } catch (e) {
      console.warn(`halyard: layout failed: ${errorName(e)}`);
    }
  }
  return listLayout(ctx, page, r.root);
}

/** The paths and positions of the pages whose fact problems were already reported, the latest 256. */
const factsReported = new Set<string>();

/**
 * The page's facts, in order, for its header after the title (spec 2.2). A
 * fact with a tone other than neutral is a pill showing its value, with its
 * label as visually hidden text; a neutral fact shows its label and value.
 * A fact whose action the client offers is a button that runs it, unless
 * the page is gone or held on view while another loads: then every fact is
 * plain text. Problems go to the console once per page position (spec 19).
 */
export function factsView(ctx: PageContext, held = false): View {
  const page = ctx.session.page;
  if (!page?.facts) return nothing;
  const { facts, problems } = pageFacts(page);
  const key = `${page.path}\n${page.position}`;
  if (problems.length > 0 && !factsReported.has(key)) {
    if (factsReported.size >= 256) factsReported.delete(factsReported.values().next().value!);
    factsReported.add(key);
    console.warn(`halyard: page facts: ${problems.map((p) => `${p.path}: ${p.code}`).join(", ")}`);
  }
  if (facts.length === 0) return nothing;
  const offered = ctx.session.gone || held ? [] : ctx.pageActions();
  return html`<span class="hy-facts">${facts.map((f) => {
    const value = formatRaw(f.kind, f.raw, f.currency) ?? f.value;
    const pill = f.tone !== "neutral";
    const cls = pill ? `hy-fact hy-fact-pill hy-tone-${f.tone}` : "hy-fact";
    const name = `${f.label}, ${value}`;
    const a = f.action ? offered.find((x) => x.id === f.action) : undefined;
    if (!a) {
      const body = pill
        ? html`${f.label ? html`<span class="hy-visually-hidden">${t(f.label)}, </span>` : nothing}${t(value)}`
        : html`<span class="hy-fact-label">${t(f.label)}</span> ${t(value)}`;
      return html`<span class=${cls} role="group" aria-label=${name} title=${pill ? f.label : nothing}>${body}</span>`;
    }
    const body = pill ? t(value) : html`<span class="hy-fact-label">${t(f.label)}</span> ${t(value)}`;
    return html`<button type="button" class=${cls} aria-label=${name} title=${pill ? `${f.label}: ${a.label}` : a.label}
      ?disabled=${ctx.isRunning(a.id)} @click=${() => ctx.perform(a)}>${body}</button>`;
  })}</span>`;
}

/** Shows that a submit is on its way. A live page shows nothing (spec 11). */
export function streamBadge(ctx: PageContext): TemplateResult | typeof nothing {
  return ctx.session.pending.length > 0
    ? html`<span class="hy-badge hy-sending" role="status">${msg("stateSending")}</span>`
    : nothing;
}

/**
 * Says that the screen's page may be out of date: its stream failed and has
 * not opened again. The style keeps it hidden for its first seconds, so a
 * quick reconnect shows nothing. Try again reconnects at once.
 */
export function connectionNotice(ctx: PageContext): TemplateResult | typeof nothing {
  const s = ctx.session;
  if (!s.connectionLost || !s.page || s.gone) return nothing;
  const retry = (): void => {
    if (!s.retry()) void s.load().catch(() => {});
  };
  return html`<div class="hy-lost" role="status"><span>${msg("notUpToDate")}</span><button type="button" @click=${retry}>${msg("tryAgain")}</button></div>`;
}
