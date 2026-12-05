import type { Page, TreeNode } from "@sourcehaven/halyard";
import { isQueryForm } from "@sourcehaven/halyard";
import { html, nothing } from "lit";
import { keyed } from "lit/directives/keyed.js";
import type { LensItem, LensOptions, View } from "./renderers.js";
import { t } from "./views.js";

/**
 * The steps of a deck: labelled top-level markup and loose blocks, looking
 * through layout markup (core 4.6).
 */
function steps(list: TreeNode[]): TreeNode[] {
  return list.flatMap((n) => (n.markup && !n.markup.label ? steps(n.children) : [n]));
}

function holds(n: TreeNode, id: string): boolean {
  return n.block?.id === id || n.markup?.id === id || n.children.some((c) => holds(c, id));
}

/** Whether a page has any step. Links need blocks, so they never are the only one. */
const hasSteps = (page: Page): boolean => page.blocks.length > 0 || (page.markup ?? []).some((m) => !!m.label);

/** A lens that shows a page one step at a time, and can present it over the whole app. */
export function deckLens<P>(it: LensItem<P>): View {
  const host = it.host;
  const all: (TreeNode | null)[] = steps(it.root.children);
  // The links are the last step.
  const names = new Set(it.page.blocks.map((b) => b.id));
  if ((it.page.links ?? []).some((l) => names.has(l.from) && names.has(l.to))) all.push(null);
  // The step is kept by id. When it left the page, the nearest one shows.
  const state = host.deck();
  let at = all.findIndex((n) => !!n && holds(n, state.id));
  if (state.id === "" && all[state.at] === null) at = state.at;
  if (at < 0) at = Math.max(0, Math.min(state.at, all.length - 1));
  const step = all[at] ?? null;
  const id = step ? (step.block?.id ?? step.markup!.id) : "";
  state.id = id;
  state.at = at;
  const go = (to: number): void => {
    const n = all[to];
    state.id = n ? (n.block?.id ?? n.markup!.id) : "";
    state.at = to;
    host.update();
  };
  const presenting = host.presenting();
  const button = (label: string, by: 1 | -1): View =>
    html`<button type="button" data-hy-step=${by} ?disabled=${all[at + by] === undefined} @click=${() => go(at + by)}>${label}</button>`;
  return html`<div class=${presenting ? "hy-deck hy-presenting" : "hy-deck"}>
    ${host.notices()}${host.bulkBar()}
    <div class="hy-deck-step">${keyed(id, html`<div>${step ? host.tree([step]) : host.links()}</div>`)}</div>
    <div class="hy-deck-bar">
      ${button("Back", -1)}
      <span class="hy-caption" role="status">${at + 1} of ${all.length}</span>
      ${button("Next", 1)}
      <span class="hy-deck-actions">
        ${it.pageActions.filter((a) => !isQueryForm(a)).map(
          (a) => html`<button type="button" class=${a.weight === "main" ? "hy-main" : a.weight === "decline" ? "hy-decline" : ""}
            ?disabled=${host.running(a.id)} @click=${() => it.perform(a)}>${t(a.label)}</button>`,
        )}
      </span>
      ${presenting === false ? html`<button type="button" class="hy-present" @click=${() => host.present()}>Present</button>` : nothing}
    </div>
  </div>`;
}

/** The options to register {@link deckLens} with. A page without steps is drawn without the lens. */
export const deckOptions: LensOptions<unknown> = {
  check: hasSteps,
  // The lens draws the page actions itself; query forms stay in the filter bar.
  claims: (page) => new Set(hasSteps(page) ? (page.actions ?? []).filter((a) => !isQueryForm(a)).map((a) => a.id) : []),
};
