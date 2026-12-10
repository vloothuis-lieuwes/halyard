import { describe, expect, it } from "vitest";
import { Resolver, type Action, type Page } from "../src/index.js";

const actions: Action[] = [
  { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/x/{id}" },
  { id: "bare", kind: "open", label: "Bare", scope: { level: "block" } },
  { id: "hole", kind: "open", label: "Hole", scope: { level: "block" }, to: "/x/{nope}" },
  { id: "word", kind: "permission", label: "Word", scope: { level: "block" } },
  { id: "bad", kind: "Not A Kind", label: "Bad", scope: { level: "block" } },
  { id: "vocab", kind: "acme.run@1", label: "Vocab", scope: { level: "block" } },
  { id: "dragd", kind: "dismiss", label: "Drag", scope: { level: "gesture", gesture: "drag" } },
  { id: "quoteo", kind: "open", label: "Quote", scope: { level: "gesture", gesture: "quote" }, to: "/q" },
  { id: "until", kind: "dismiss", label: "Back", scope: { level: "block" }, until: "/x/{nope}" },
  { id: "send", kind: "submit", label: "Send", form: "f", scope: { level: "markup" } },
  { id: "q", kind: "open", label: "Search", form: "f", scope: { level: "markup" }, to: "/s#x" },
  { id: "sendbare", kind: "submit", label: "Send", form: "bare-form", scope: { level: "page" } },
  { id: "sendrow", kind: "submit", label: "Send", form: "f", scope: { level: "block" } },
];

const page: Page = {
  halyard: "2.1",
  path: "/p",
  title: "P",
  position: "1",
  blocks: [
    { id: "a", type: "halyard.entry@1" },
    { id: "in", type: "halyard.input@1", props: { name: "q" } },
    { id: "in2", type: "halyard.input@1", props: { name: "q" } },
  ],
  markup: [
    { id: "f", kind: "halyard.form@1", label: "F", start: "in", end: "in" },
    { id: "bare-form", kind: "halyard.form@1", start: "in2", end: "in2" },
  ],
  actions,
};

describe("Resolver.whyNotUsable", () => {
  const r = new Resolver(page);
  const why = (id: string, subject = "a"): string | null => r.whyNotUsable(actions.find((a) => a.id === id)!, subject);

  it("names the rule that keeps each action out", () => {
    expect(why("open")).toBeNull();
    expect(why("bare")).toBe("open without to");
    expect(why("hole")).toBe("to has a placeholder with no value");
    expect(why("word")).toBe("unknown core kind");
    expect(why("bad")).toBe("kind is neither a core word nor a type name");
    expect(why("vocab")).toBe("vocabulary kind not in the caps");
    expect(why("dragd")).toBe("a gesture runs only open or submit");
    expect(why("quoteo")).toBe("a quote runs only submit");
    expect(why("until")).toBe("until has a placeholder with no value");
    expect(why("send", "f")).toBeNull();
    expect(why("sendbare")).toBe("form cannot be sent");
    expect(why("sendrow")).toBe("form action not at level page or markup");
    expect(why("q", "f")).toBe("query form whose to has #");
  });

  it("agrees with runs and the action lists", () => {
    for (const a of actions) expect(r.runs(a)).toBe(r.whyNotRun(a) === null);
    const offered = new Set(r.blockActions("a").map((a) => a.id));
    for (const a of actions.filter((x) => x.scope.level === "block" && x.kind !== "submit")) {
      expect(offered.has(a.id)).toBe(why(a.id) === null);
    }
    expect(r.markupActions("f").map((a) => a.id)).toEqual(["send"]);
  });

  it("tells which actions are about an item by scope", () => {
    const ids = (id: string): string[] => actions.filter((a) => r.applies(a, id)).map((a) => a.id);
    expect(ids("a")).toEqual(["open", "bare", "hole", "word", "bad", "vocab", "dragd", "quoteo", "until", "sendrow"]);
    expect(ids("f")).toEqual(["send", "q"]);
    expect(ids("bare-form")).toEqual([]);
    expect(ids("")).toEqual(["sendbare"]);
  });
});
