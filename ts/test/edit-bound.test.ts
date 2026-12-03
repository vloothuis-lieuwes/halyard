import { describe, expect, it } from "vitest";
import { applyFrame, RELOAD } from "../src/frame.js";
import { maxOps } from "../src/edit.js";
import type { Frame, Page } from "../src/types.js";

// n root blocks and an edit of k moves, each moving block i after block
// i-1: every op walks the tree.
function boundPage(n: number, k: number): [Page, Frame] {
  const page: Page = { halyard: "2.0", path: "/b", title: "B", position: "p1", blocks: [] };
  for (let i = 0; i < n; i++) page.blocks.push({ id: `b${i}`, type: "entry@1" });
  const ops = [];
  for (let i = 0; i < k; i++) {
    const j = i % n;
    ops.push(j > 0 ? { op: "move", id: `b${j}`, after: `b${j - 1}` } : { op: "move", id: `b${j}` });
  }
  return [page, { position: "p2", base: "p1", edit: { ops } } as Frame];
}

describe("edit op cap (spec 9.1)", () => {
  it("reloads an edit over the cap", () => {
    const [p, f] = boundPage(10, 0);
    const [, over] = boundPage(10, maxOps(p) + 1);
    expect(applyFrame(p, f)).not.toBe(RELOAD);
    expect(applyFrame(p, over)).toBe(RELOAD);
  });

  it("applies an edit at the cap in bounded time", () => {
    const n = 5000;
    const [p, f] = boundPage(n, n + 64);
    const start = performance.now();
    expect(applyFrame(p, f)).not.toBe(RELOAD);
    expect(performance.now() - start).toBeLessThan(10_000);
  });
});
