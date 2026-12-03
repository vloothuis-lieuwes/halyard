import { tree, type TreeNode } from "./tree.js";
import { propFields, propText, propTitle, type Page } from "./types.js";

/** Renders the page's canonical outline (spec 13). Throws InvalidPage on an invalid page. */
export function outline(page: Page): string {
  const root = tree(page);
  const lines: string[] = [];
  const walk = (n: TreeNode, depth: number): void => {
    const ind = "  ".repeat(depth);
    for (const c of n.children) {
      if (c.markup) {
        lines.push(`${ind}# ${propTitle(c.markup.props) || c.markup.id}`);
        walk(c, depth + 1);
      } else if (c.block) {
        const b = c.block;
        lines.push(`${ind}- ${propTitle(b.props) || b.id}`);
        for (const f of propFields(b.props)) if (f.value !== "") lines.push(`${ind}  ${f.label}: ${f.value}`);
        const text = propText(b.props);
        if (text !== "") lines.push(`${ind}  > ${text}`);
      }
    }
  };
  walk(root, 0);
  const titles = new Map(page.blocks.map((b) => [b.id, propTitle(b.props) || b.id]));
  for (const l of page.links ?? []) {
    const from = titles.get(l.from);
    const to = titles.get(l.to);
    if (from !== undefined && to !== undefined) lines.push(`link ${l.kind}: ${from} -> ${to}`);
  }
  for (const w of page.warnings ?? []) lines.push(`warning ${w.code}: ${w.detail ?? ""}`);
  return lines.map((l) => l + "\n").join("");
}
