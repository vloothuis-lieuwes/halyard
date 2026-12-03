import { decodeEntryV1 } from "./baseline.gen.js";
import { tree, type TreeNode } from "./tree.js";
import { canonical, sameType } from "./typename.js";
import { linkName, nameOf, type Block, type Page } from "./types.js";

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
    const head = sameType(l.kind, "related@1") ? `link ${linkName(l)}` : `link ! ${canonical(l.kind)}`;
    lines.push(`${head}: ${from} -> ${to}`);
  }
  for (const w of page.warnings ?? []) lines.push(`warning ${w.code}: ${w.detail ?? ""}`);
  return lines.map((l) => l + "\n").join("");
}

function walk(n: TreeNode, depth: number, lines: string[]): void {
  const ind = "  ".repeat(depth);
  for (const c of n.children) {
    if (c.markup) {
      const m = c.markup;
      lines.push(sameType(m.kind, "section@1") ? `${ind}# ${nameOf(m)}` : `${ind}# ! ${canonical(m.kind)}: ${nameOf(m)}`);
      walk(c, depth + 1, lines);
    } else if (c.block) {
      blockLines(c.block, ind, lines);
    }
  }
}

function blockLines(b: Block, ind: string, lines: string[]): void {
  const e = sameType(b.type, "entry@1") ? decodeEntryV1(b.props) : null;
  if (!e?.ok) {
    lines.push(`${ind}- ! ${canonical(b.type)}: ${nameOf(b)}`);
    return;
  }
  lines.push(`${ind}- ${nameOf(b)}`);
  for (const f of e.value.fields) if (f.value !== "") lines.push(`${ind}  ${f.label}: ${f.value}`);
  if (e.value.text !== "") lines.push(`${ind}  > ${e.value.text}`);
}
