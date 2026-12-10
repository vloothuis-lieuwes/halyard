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
      halyard: "2.1", path: "/s", title: "S", position: "1",
      blocks: [
        { id: "q", type: "halyard.input@1", label: "Q", props: { name: "q" } },
        { id: "m", type: "halyard.input@1", label: "M", props: { name: "m", input: "multichoice" } },
      ],
      markup: [{ id: "f", kind: "halyard.form@1", label: "F", start: "q", end: "m" }],
      actions: [{ id: "s", kind: "open", label: "S", form: "f", scope: { level: "markup", target: "f" }, to: "/s" }],
    };
    const r = new Resolver(page);
    const a = page.actions![0]!;
    const start = performance.now();
    expect(r.query(a, { q: "é".repeat(1 << 20) })).toEqual({ ok: false, reason: "too_long" });
    expect(r.query(a, { m: Array(100000).fill("é") })).toEqual({ ok: false, reason: "too_long" });
    expect(parseQuery("/b?" + "a&".repeat(1022))).toHaveLength(1022);
    expect(performance.now() - start).toBeLessThan(1000);
  });

  it("gathers typed submit values per form", () => {
    const page: Page = {
      halyard: "2.1", path: "/s", title: "S", position: "1",
      blocks: [
        { id: "t", type: "halyard.input@1", label: "T", props: { name: "t", required: true } },
        { id: "b", type: "halyard.input@1", label: "B", props: { name: "b", input: "boolean", value: "true" } },
        { id: "m", type: "halyard.input@1", label: "M", props: { name: "m", input: "multichoice", values: ["x"] } },
        { id: "r", type: "halyard.input@1", label: "R", props: { name: "r", value: "fixed", readonly: true } },
        { id: "o", type: "halyard.input@1", label: "O", props: { name: "o" } },
      ],
      markup: [
        { id: "f", kind: "halyard.form@1", label: "F", start: "t", end: "r", v: { title: "v1" } },
        { id: "g", kind: "halyard.form@1", label: "G", start: "o", end: "o" },
      ],
      actions: [{ id: "s", kind: "submit", label: "S", form: "f", scope: { level: "markup", target: "f" }, touches: ["title"] }],
    };
    const r = new Resolver(page);
    expect(r.formValues("f", {})).toEqual({ ok: false, reason: "required" });
    expect(r.formValues("f", { t: "a", r: "typed", o: "x" })).toEqual({
      ok: true,
      values: { t: "a", b: true, m: ["x"], r: "fixed" },
    });
    expect(r.preconditions(page.actions![0]!, "f")).toEqual({ title: "v1" });
    expect(r.formOf("o")).toBe("g");
  });
});
