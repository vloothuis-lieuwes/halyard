import { describe, expect, it } from "vitest";
import { markSegments, marks, quoteProblem, quoteValues, type Block, type Mark } from "../src/index.js";

const block = (text: string, list: unknown): Block => ({ id: "b", type: "halyard.entry@1", props: { text }, marks: list });
const mark = (id: string, start: number, end: number, label = "Comment"): Mark => ({ id, start, end, label });

describe("marks", () => {
  it("counts a lone surrogate as one code point", () => {
    const b = block("a\ud800b", [mark("x", 1, 2), mark("y", 2, 3), mark("z", 3, 4)]);
    expect(marks(b).map((m) => m.id)).toEqual(["x", "y"]);
  });

  it("splits 256 marks over a long text in linear time with bounded output", () => {
    const n = 65536;
    const text = "x".repeat(n);
    const cases: Mark[][] = [
      Array.from({ length: 256 }, (_, i) => mark(`all${i}`, 0, n)),
      Array.from({ length: 256 }, (_, i) => mark(`run${i}`, i * 2, i * 2 + 1)),
      Array.from({ length: 256 }, (_, i) => mark(`nest${i}`, i, n - i)),
    ];
    for (const list of cases) {
      const kept = marks(block(text, list));
      expect(kept).toHaveLength(256);
      const t0 = performance.now();
      const segs = markSegments(text, kept);
      expect(performance.now() - t0).toBeLessThan(1000);
      expect(segs.length).toBeLessThanOrEqual(513);
      expect(segs.map((s) => s.text).join("")).toBe(text);
      expect(segs.reduce((k, s) => k + s.marks.length, 0)).toBeLessThanOrEqual(513 * 256);
    }
  });

  it("keeps covering marks in mark order", () => {
    const segs = markSegments("abcdef", [mark("late", 1, 5), mark("early", 0, 3)]);
    expect(segs.map((s) => [s.text, s.marks.map((m) => m.id)])).toEqual([
      ["a", ["early"]],
      ["bc", ["late", "early"]],
      ["de", ["late"]],
      ["f", []],
    ]);
  });

  it("accepts line separators, control characters and Markdown in quote values within bounds", () => {
    const odd = "a b\u0085c\u001b[31m**d**<b>e</b>";
    expect(quoteProblem({ quote: odd, prefix: odd, suffix: odd })).toBe("");
    expect(quoteProblem({ quote: "x", prefix: odd.repeat(3) })).toBe("/values/prefix");
    expect(quoteValues(`  ${odd}  `, 0, odd.length + 4)?.quote).toBe(odd);
  });
});
