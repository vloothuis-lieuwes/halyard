import { describe, expect, it } from "vitest";
import { Resolver } from "../src/resolver.js";
import type { Page } from "../src/types.js";

describe("prefetch paths", () => {
  it("stay within 16 per block on a large page", () => {
    const page: Page = { halyard: "2.0", path: "/a", title: "A", position: "1", blocks: [], actions: [] };
    for (let i = 0; i < 5000; i++) page.blocks.push({ id: `b${i}`, type: "entry@1" });
    for (let i = 0; i < 1000; i++) {
      page.actions!.push({
        id: `a${i}`, kind: "open", label: "A", scope: { level: "block" }, to: `/${i}/{id}`, prefetch: "intent",
      });
    }
    const r = new Resolver(page);
    const start = performance.now();
    const got = r.prefetchPaths();
    expect(performance.now() - start).toBeLessThan(5000);
    expect(Object.keys(got)).toHaveLength(16 * 5000);
  });
});
