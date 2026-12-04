import { validate } from "./tree.js";
import type { Page } from "./types.js";

/** The longest match key in characters (spec 4.5). */
export const MAX_MATCH = 128;

/** Reports whether v is a match key: a string of 1 to 128 printable ASCII characters (spec 4.5). */
export function wellFormedMatch(v: unknown): v is string {
  return typeof v === "string" && v.length >= 1 && v.length <= MAX_MATCH && /^[\x20-\x7e]+$/.test(v);
}

interface Item {
  id: string;
  match: unknown;
}

function usable(items: Item[]): Map<string, string> {
  const count = new Map<string, number>();
  const owner = new Map<string, string>();
  for (const it of items) {
    if (!wellFormedMatch(it.match)) continue;
    count.set(it.match, (count.get(it.match) ?? 0) + 1);
    owner.set(it.match, it.id);
  }
  const out = new Map<string, string>();
  for (const [k, n] of count) if (n === 1) out.set(k, owner.get(k)!);
  return out;
}

function idPairable(a: unknown, b: unknown): boolean {
  if (typeof a !== "string" && typeof b !== "string") return true;
  return wellFormedMatch(a) && wellFormedMatch(b) && a === b;
}

/**
 * Returns the pairs of old id and new id of two pages (spec 4.5): by usable
 * match key and, when `same` says they are two states of one page, by id.
 * Pairs follow the new items: blocks, then markup. An invalid page gives none.
 */
export function pair(old: Page, next: Page, same: boolean): [string, string][] {
  if (validate(old) || validate(next)) return [];
  const items = (p: Page): Item[][] => [
    p.blocks.map((b) => ({ id: b.id, match: b.match })),
    (p.markup ?? []).map((m) => ({ id: m.id, match: m.match })),
  ];
  const [ob, om] = items(old);
  const [nb, nm] = items(next);
  const oldKeys = usable([...ob!, ...om!]);
  const newAll = [...nb!, ...nm!];
  const newKeys = usable(newAll);
  const used = new Set<string>();
  const pairOf = new Map<number, string>();
  newAll.forEach((it, i) => {
    if (!wellFormedMatch(it.match) || newKeys.get(it.match) !== it.id) return;
    const o = oldKeys.get(it.match);
    if (o !== undefined && !used.has(o)) {
      used.add(o);
      pairOf.set(i, o);
    }
  });
  if (same) {
    const step = (olds: Item[], offset: number, news: Item[]): void => {
      const byId = new Map(olds.map((o) => [o.id, o]));
      news.forEach((it, j) => {
        const i = offset + j;
        if (pairOf.has(i)) return;
        const o = byId.get(it.id);
        if (o && !used.has(o.id) && idPairable(o.match, it.match)) {
          used.add(o.id);
          pairOf.set(i, o.id);
        }
      });
    };
    step(ob!, 0, nb!);
    step(om!, nb!.length, nm!);
  }
  const out: [string, string][] = [];
  newAll.forEach((it, i) => {
    const o = pairOf.get(i);
    if (o !== undefined) out.push([o, it.id]);
  });
  return out;
}
