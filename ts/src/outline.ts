import { decodeEntryV1, decodeInputV1 } from "./baseline.gen.js";
import { initialValue, queryValues } from "./query.js";
import { tree, type TreeNode } from "./tree.js";
import { pageFacts } from "./facts.js";
import { BASELINE_ENTRY, BASELINE_FORM, BASELINE_INPUT, BASELINE_RELATED, BASELINE_SECTION } from "./baseline.js";
import { isLayout, linkName, type Block, type Page } from "./types.js";

/** How the outline names a block: its label, else its id (the canonical text) or nothing (for the user). */
type Namer = (x: { id: string; label?: string }) => string;

/**
 * The label of an item in the outline text: its label, or its id when the
 * label is empty. Only the outline text does this; it is for tests, agents
 * and developer tools, never shown to the user (spec 3, 13).
 */
const textName: Namer = (x) => x.label || x.id;

/** The label of an item in an outline the user sees: its label, never its id (spec 3, 13). */
const userName: Namer = (x) => x.label ?? "";

/** Options of {@link outline}. */
export interface OutlineOptions {
  /**
   * Draw the outline for the user: no ids, and no input values, which may
   * be ids (spec 3, 13). The result is not the canonical text.
   */
  forUser?: boolean;
  /** With `forUser`: the neutral word for a link end without a label, in the user's language. Default "Item". */
  item?: string;
}

/**
 * Renders the page's canonical outline over the baseline (spec 13). Types
 * outside the baseline show as unsupported. Throws InvalidPage on an
 * invalid page. With `forUser`, it follows the name rule of spec 3.
 */
export function outline(page: Page, opts: OutlineOptions = {}): string {
  const lines: string[] = [];
  const nameOf = opts.forUser ? userName : textName;
  walk(tree(page), 0, lines, nameOf, !!opts.forUser);
  const names = new Map(page.blocks.map((b) => [b.id, opts.forUser ? b.label || (opts.item ?? "Item") : nameOf(b)]));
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

function walk(n: TreeNode, depth: number, lines: string[], nameOf: Namer, forUser: boolean): void {
  const ind = "  ".repeat(depth);
  for (const c of n.children) {
    if (c.markup) {
      const m = c.markup;
      if (isLayout(m)) {
        walk(c, depth, lines, nameOf, forUser);
        continue;
      }
      lines.push(m.kind === BASELINE_SECTION || m.kind === BASELINE_FORM ? `${ind}# ${nameOf(m)}` : `${ind}# ! ${m.kind}: ${nameOf(m)}`);
      walk(c, depth + 1, lines, nameOf, forUser);
    } else if (c.block) {
      blockLines(c.block, ind, lines, nameOf, forUser);
    }
  }
}

function blockLines(b: Block, ind: string, lines: string[], nameOf: Namer, forUser: boolean): void {
  if (b.type === BASELINE_INPUT) {
    const d = decodeInputV1(b.props);
    if (d.ok) {
      const vs = forUser ? [] : (queryValues(d.value.input, initialValue(d.value)) ?? []);
      lines.push(`${ind}- ${nameOf(b)}` + (vs.length ? `: ${vs.join(", ")}` : ""));
      return;
    }
  }
  const e = b.type === BASELINE_ENTRY ? decodeEntryV1(b.props) : null;
  if (!e?.ok) {
    const n = nameOf(b);
    lines.push(`${ind}- ! ${b.type}` + (n || !forUser ? `: ${n}` : ""));
    return;
  }
  lines.push(`${ind}- ${nameOf(b)}`);
  for (const f of e.value.fields) if (f.value !== "") lines.push(`${ind}  ${f.label}: ${f.value}`);
  if (e.value.text !== "") lines.push(`${ind}  > ${e.value.text}`);
}
