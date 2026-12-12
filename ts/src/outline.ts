import { decodeEntryV1, decodeInputV1 } from "./baseline.gen.js";
import { initialValue, queryValues } from "./query.js";
import { tree, type TreeNode } from "./tree.js";
import { pageFacts } from "./facts.js";
import { BASELINE_ENTRY, BASELINE_FORM, BASELINE_INPUT, BASELINE_RELATED, BASELINE_SECTION } from "./baseline.js";
import { isLayout, linkName, type Block, type Page } from "./types.js";

/**
 * The label of an item in the outline text: its label, or its id when the
 * label is empty. Only the outline does this; it is for tests, agents and
 * developer tools, never shown to the user (spec 3, 13).
 */
function nameOf(x: { id: string; label?: string }): string {
  return x.label || x.id;
}

/**
 * Renders the page's canonical outline over the baseline (spec 13). Types
 * outside the baseline show as unsupported. Throws InvalidPage on an
 * invalid page.
 */
export function outline(page: Page): string {
  const lines: string[] = [];
  walk(tree(page), 0, lines);
  const names = new Map(page.blocks.map((b) => [b.id, nameOf(b)]));
  for (const l of page.links ?? []) {
    const from = names.get(l.from);
    const to = names.get(l.to);
    if (from === undefined || to === undefined) continue;
    const head = l.kind === BASELINE_RELATED ? `link ${linkName(l)}` : `link ! ${l.kind}`;
    lines.push(`${head}: ${from} -> ${to}`);
  }
  for (const f of pageFacts(page).facts) lines.push(`fact ${f.label}: ${f.value}`);
  for (const w of page.warnings ?? []) lines.push(`warning ${w.code}: ${w.detail ?? ""}`);
  return lines.map((l) => l + "\n").join("");
}

function walk(n: TreeNode, depth: number, lines: string[]): void {
  const ind = "  ".repeat(depth);
  for (const c of n.children) {
    if (c.markup) {
      const m = c.markup;
      if (isLayout(m)) {
        walk(c, depth, lines);
        continue;
      }
      lines.push(m.kind === BASELINE_SECTION || m.kind === BASELINE_FORM ? `${ind}# ${nameOf(m)}` : `${ind}# ! ${m.kind}: ${nameOf(m)}`);
      walk(c, depth + 1, lines);
    } else if (c.block) {
      blockLines(c.block, ind, lines);
    }
  }
}

function blockLines(b: Block, ind: string, lines: string[]): void {
  if (b.type === BASELINE_INPUT) {
    const d = decodeInputV1(b.props);
    if (d.ok) {
      const vs = queryValues(d.value.input, initialValue(d.value)) ?? [];
      lines.push(`${ind}- ${nameOf(b)}` + (vs.length ? `: ${vs.join(", ")}` : ""));
      return;
    }
  }
  const e = b.type === BASELINE_ENTRY ? decodeEntryV1(b.props) : null;
  if (!e?.ok) {
    lines.push(`${ind}- ! ${b.type}: ${nameOf(b)}`);
    return;
  }
  lines.push(`${ind}- ${nameOf(b)}`);
  for (const f of e.value.fields) if (f.value !== "") lines.push(`${ind}  ${f.label}: ${f.value}`);
  if (e.value.text !== "") lines.push(`${ind}  > ${e.value.text}`);
}
