import { describe, expect, it } from "vitest";
import { cleanNotice, maxNotice, noticeOf } from "../src/index.js";

describe("notice", () => {
  it("cleans control and bidi characters and cuts the length", () => {
    expect(cleanNotice("Created TKT-9.")).toBe("Created TKT-9.");
    expect(cleanNotice("Closed\u202e TKT-1\u0007.")).toBe("Closed  TKT-1 .");
    expect(cleanNotice("a\nb\u001b[31m")).toBe("a b [31m");
    expect(cleanNotice("\u2067x\u2069\u200f")).toBe(" x  ");
    expect(cleanNotice("a\u0085b\u2028c")).toBe("a b c");
    expect(cleanNotice("\u202e\u0000".repeat(500))).toBe(" ".repeat(maxNotice));
    expect(Array.from(cleanNotice("😀".repeat(300)))).toHaveLength(maxNotice);
  });

  it("reads notices of stored outcomes only", () => {
    expect(noticeOf({ outcome: "refused", notice: "x" })).toBe("");
    expect(noticeOf({ outcome: "stored", notice: "x" })).toBe("x");
    expect(noticeOf(undefined)).toBe("");
  });
});
