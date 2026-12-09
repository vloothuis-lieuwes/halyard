import { manifest as baselineManifest, type Fact as DecodedFact } from "./baseline.gen.js";
import { byCodePoint } from "./caps.js";
import { decodeStruct } from "./manifest.js";
import { cleanText } from "./notice.js";
import type { Page, Tone } from "./types.js";

/** The most facts a server sends on a page (spec 17). */
export const FACTS_BUDGET = 4;
/** The most code points of label and value, summed over all facts, a server sends (spec 17). */
export const FACTS_BUDGET_TEXT = 120;
/** The most facts a client keeps (spec 2.2). */
export const MAX_FACTS = 8;
/** The most code points a client keeps of a fact's label or value (spec 2.2). */
export const MAX_FACT_TEXT = 256;

/** A fact as a client shows it: every member set, label and value cleaned and cut. */
export interface ShownFact extends DecodedFact {
  tone: Tone;
}

/**
 * One finding of reading facts (spec 19). Codes are those of tolerant
 * decoding, plus `cut` (more than {@link MAX_FACTS} entries, or a label or
 * value cut) and `budget` (over the server budget; still shown).
 */
export interface FactProblem {
  path: string;
  code: "missing" | "type" | "value" | "cut" | "budget";
}

/**
 * Returns the facts a client shows for the page, in order, and the problems
 * it reports (spec 2.2, 19), sorted by path, then code. A client keeps the
 * first {@link MAX_FACTS} entries. It drops an entry that does not decode
 * against the struct `fact` or whose cleaned value is empty or whitespace
 * only. An unknown tone reads as neutral. An action that names no action of
 * the page with scope level `page` reads as "". Labels and values are
 * cleaned and cut. Kept facts over the server budget are shown and reported.
 */
export function pageFacts(page: Page): { facts: ShownFact[]; problems: FactProblem[] } {
  const facts: ShownFact[] = [];
  const problems: FactProblem[] = [];
  const list: unknown = page.facts;
  if (!Array.isArray(list) || list.length === 0) return { facts, problems };
  const add = (path: string, code: FactProblem["code"]) => problems.push({ path, code });
  const pageActions = new Set((page.actions ?? []).filter((a) => a.scope?.level === "page").map((a) => a.id));
  let entries: unknown[] = list;
  if (entries.length > MAX_FACTS) {
    add("/facts", "cut");
    entries = entries.slice(0, MAX_FACTS);
  }
  let text = 0;
  entries.forEach((entry, i) => {
    const base = `/facts/${i}`;
    const r = decodeStruct<ShownFact>(baselineManifest, "fact", entry)!;
    for (const p of r.problems) add(base + p.path, p.code);
    if (!r.ok) return;
    const f = r.value;
    const [value, valueCut] = cleanText(f.value, MAX_FACT_TEXT);
    if (/^\p{White_Space}*$/u.test(value)) {
      add(`${base}/value`, "value");
      return;
    }
    text += Array.from(f.label).length + Array.from(f.value).length;
    if (f.action !== "" && !pageActions.has(f.action)) {
      add(`${base}/action`, "value");
      f.action = "";
    }
    let cut: boolean;
    [f.label, cut] = cleanText(f.label, MAX_FACT_TEXT);
    if (cut) add(`${base}/label`, "cut");
    f.value = value;
    if (valueCut) add(`${base}/value`, "cut");
    facts.push(f);
  });
  if (facts.length > FACTS_BUDGET || text > FACTS_BUDGET_TEXT) add("/facts", "budget");
  problems.sort((a, b) => byCodePoint(a.path, b.path) || byCodePoint(a.code, b.code));
  return { facts, problems };
}
