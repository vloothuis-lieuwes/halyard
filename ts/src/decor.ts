import type { Catalog } from "./manifest.js";
import { canonical } from "./typename.js";
import type { Decoration } from "./types.js";

/** A decoration a client draws: its canonical name and its decoded props, with defaults. */
export interface Decorated {
  name: string;
  props: Record<string, unknown>;
}

/**
 * Returns the decorations a client draws on an item of kind k and type typ,
 * outermost first (spec 20.3). It drops a decoration the client does not
 * render, one that is not a decoration of the catalog or does not apply to
 * the item, and one whose props fail to decode. Nothing takes its place.
 */
export function decorFor(
  catalog: Catalog,
  renders: (name: string) => boolean,
  k: "block" | "markup",
  typ: string,
  decor: readonly Decoration[] | undefined,
): Decorated[] {
  const out: Decorated[] = [];
  for (const d of decor ?? []) {
    if (!renders(d.name) || !catalog.decorationApplies(d.name, k, typ)) continue;
    const r = catalog.decode("decoration", d.name, d.props);
    if (r?.ok) out.push({ name: canonical(d.name), props: r.value });
  }
  return out;
}
