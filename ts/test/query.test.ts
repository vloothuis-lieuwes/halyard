import { describe, expect, it } from "vitest";
import { parseQuery, queryValues, Resolver, type Page } from "../src/index.js";

describe("query forms", () => {
  it("treats a lone surrogate as the wrong shape", () => {
    expect(queryValues("text", "a\ud800")).toBeNull();
    expect(queryValues("multichoice", ["ok", "\udc00"])).toBeNull();
    expect(queryValues("text", "😀")).toEqual(["😀"]);
  });

  it("drops a pair with a raw lone surrogate", () => {
    expect(parseQuery("/b?a=\ud800&b=1")).toEqual([["b", "1"]]);
  });

  it("stays bounded for the largest inputs", () => {
    const page: Page = {
      halyard: "2.1", path: "/s", title: "S", position: "1", blocks: [],
      actions: [{ id: "s", kind: "open", label: "S", scope: { level: "page" }, to: "/s",
        form: [{ name: "q", label: "Q", type: "text" }, { name: "m", label: "M", type: "multichoice" }] }],
    };
    const r = new Resolver(page);
    const a = page.actions![0]!;
    const start = performance.now();
    expect(r.query(a, "", "", { q: "é".repeat(1 << 20) })).toEqual({ ok: false, reason: "too_long" });
    expect(r.query(a, "", "", { m: Array(100000).fill("é") })).toEqual({ ok: false, reason: "too_long" });
    expect(parseQuery("/b?" + "a&".repeat(1022))).toHaveLength(1022);
    expect(performance.now() - start).toBeLessThan(1000);
  });
});
