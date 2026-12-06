import { describe, expect, it } from "vitest";
import { searchPath, type Shell } from "../src/index.js";

describe("searchPath", () => {
  it("ignores a search that is not a string", () => {
    for (const search of [5, {}, ["/s"], null]) {
      const shell = { halyard: "2.1", title: "T", nav: [], search } as unknown as Shell;
      expect(searchPath(shell, "a")).toBeNull();
    }
  });
});
