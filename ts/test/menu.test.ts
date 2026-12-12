import { describe, expect, it } from "vitest";
import { currentEntry, menuEntries, menuNavigate, menuOpen, menuPathProblems, menuProblems, Resolver, type Action, type Page } from "../src/index.js";

const entry = (id: string): Page["blocks"][number] => ({ id, type: "halyard.entry@1", label: id.toUpperCase() });
const go = (id: string, to: string, more: Partial<Action> = {}): Action => ({
  id: `go-${id}`,
  kind: "open",
  label: "Open",
  to,
  scope: { level: "block", target: id },
  ...more,
});
const menu = (actions: Action[], ids = ["a", "b", "c", "d"]): Resolver =>
  new Resolver({ halyard: "2.1", path: "/_menu", title: "Menu", position: "1", blocks: ids.map(entry), actions });

describe("menu (spec 10.6)", () => {
  it("reports a bad menu path", () => {
    expect(menuPathProblems({ menu: "/_menu" })).toEqual([]);
    expect(menuPathProblems({})).toEqual([]);
    expect(menuPathProblems({ menu: "//evil" })).toHaveLength(1);
    expect(menuPathProblems({ menu: "" })).toHaveLength(1);
  });

  it("reports more than 3 main entries and a bad entry path", () => {
    const main = { weight: "main" as const };
    expect(menuProblems(menu([go("a", "/a", main), go("b", "/b", main), go("c", "/c", main)]))).toEqual([]);
    expect(menuProblems(menu([go("a", "/a", main), go("b", "/b", main), go("c", "/c", main), go("d", "/d", main)]))).toEqual([
      "menu: more than 3 main entries",
    ]);
    expect(menuProblems(menu([go("a", "//x")]))).toEqual(["menu: an entry path breaks the path rules"]);
  });

  it("leaves out and reports a block without a label: an id is never an entry's label (spec 3)", () => {
    const r = new Resolver({ halyard: "2.1", path: "/_menu", title: "Menu", position: "1", blocks: [entry("a"), { id: "b", type: "halyard.entry@1" }], actions: [go("a", "/a"), go("b", "/b")] });
    expect(menuEntries(r).map((e) => e.label)).toEqual(["A"]);
    expect(menuProblems(r)).toEqual(["menu: an entry has no label"]);
  });

  it("marks the exact or longest-prefix entry as current, never a region entry", () => {
    const es = menuEntries(menu([go("a", "/tasks"), go("b", "/tasks/mine?x=1"), go("c", "/tasks/mine", { region: "peek" }), go("d", "/")]));
    expect(currentEntry(es, "/tasks/mine/7")?.id).toBe("b");
    expect(currentEntry(es, "/tasks/other")?.id).toBe("a");
    expect(currentEntry(es, "/tasks?q=1")?.id).toBe("a");
    expect(currentEntry(es, "/")?.id).toBe("d");
    expect(currentEntry(es, "/elsewhere")).toBeNull();
  });

  it("opens an entry in a region, as a task, or as a reset", () => {
    const [peek, task, plain] = menuEntries(menu([go("a", "/p", { region: "peek" }), go("b", "/t", { intent: "task" }), go("c", "/c")]));
    const regions = [{ id: "peek", type: "x.pane@1" }];
    expect(menuOpen(regions, {}, peek!)).toEqual({ peek: ["/p"] });
    expect(menuOpen(regions, {}, peek!, true)).toBeNull();
    expect(menuOpen(regions, {}, plain!)).toBeNull();
    expect(menuNavigate([{ path: "/x" }], task!)).toEqual([{ path: "/x" }, { path: "/t", intent: "task" }]);
    expect(menuNavigate([{ path: "/x" }, { path: "/y" }], plain!)).toEqual([{ path: "/c" }]);
  });
});
