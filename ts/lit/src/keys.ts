import type { Action, Performance } from "@sourcehaven/halyard";
import type { PageContext } from "./context.js";
import { focusTarget, itemElements } from "./items.js";

/**
 * The actions an action `key` may run, nearest scope first: the selected
 * block, its fields, the markup that holds it, then the page. Each comes
 * with where it runs.
 */
export function keyActions(ctx: PageContext): [Action, Performance][] {
  const r = ctx.resolver;
  if (!r) return [];
  const id = ctx.selection;
  const out: [Action, Performance][] = [];
  const page = r.page;
  const block = page.blocks.find((b) => b.id === id);
  if (block) {
    out.push(...r.blockActions(id).map((a): [Action, Performance] => [a, { subject: id }]));
    for (const f of fieldNames(ctx, block.id)) out.push(...r.fieldActions(id, f).map((a): [Action, Performance] => [a, { subject: id, field: f }]));
  }
  for (const m of ancestors(page.markup ?? [], block ? containing(ctx, id) : id)) {
    out.push(...r.markupActions(m).map((a): [Action, Performance] => [a, { subject: m }]));
  }
  out.push(...r.pageActions().map((a): [Action, Performance] => [a, page.subject ? { subject: page.subject } : {}]));
  return out;
}

function fieldNames(ctx: PageContext, id: string): string[] {
  const b = ctx.session.page?.blocks.find((x) => x.id === id);
  if (!b) return [];
  const out: string[] = [];
  const types = ctx.renderers.catalog.propTypes(b.type) ?? {};
  const props = (ctx.renderers.catalog.decode("block", b.type, b.props ?? {})?.value ?? {}) as Record<string, unknown>;
  for (const [name, t] of Object.entries(types)) {
    if (t !== "list<halyard.field>") continue;
    for (const f of (props[name] as { field?: string }[] | undefined) ?? []) if (f.field) out.push(f.field);
  }
  return out;
}

/** The id of the markup whose subtree holds block id, from the resolved tree, or "". */
function containing(ctx: PageContext, id: string): string {
  const root = ctx.resolver?.root;
  if (!root) return "";
  const stack: { node: typeof root; parent: string }[] = [{ node: root, parent: "" }];
  while (stack.length) {
    const { node, parent } = stack.pop()!;
    for (const c of node.children) {
      if (c.block?.id === id) return parent;
      if (c.markup) stack.push({ node: c, parent: c.markup.id });
    }
  }
  return "";
}

/** first and its parents, nearest first. The parent map is built once, so deep markup costs linear time. */
export function ancestors(markup: readonly { id: string; parent?: string }[], first: string): string[] {
  const parent = new Map<string, string>();
  for (const m of markup) if (!parent.has(m.id)) parent.set(m.id, m.parent ?? "");
  const out: string[] = [];
  const seen = new Set<string>();
  for (let m = first; m && !seen.has(m); m = parent.get(m) ?? "") {
    seen.add(m);
    out.push(m);
  }
  return out;
}

/** Moves the keyboard focus to the next or previous item of the screen root, and selects it. */
export function moveFocus(root: HTMLElement, ctx: PageContext, step: 1 | -1): void {
  // One stop per item, at its first element that can take the focus and is not part of another item.
  const items = itemElements(root, ctx.session.page).flatMap((el) => {
    const to = focusTarget(el);
    return to && to.closest("[data-hy-id]") === el ? [{ id: el.getAttribute("data-hy-id")!, to }] : [];
  });
  if (!items.length) return;
  const at = items.findIndex((x) => x.id === ctx.selection);
  const next = items[at < 0 ? 0 : Math.max(0, Math.min(items.length - 1, at + step))]!;
  next.to.focus();
  ctx.selection = next.id;
  ctx.update();
}
