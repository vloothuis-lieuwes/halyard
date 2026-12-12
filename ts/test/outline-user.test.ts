import { describe, expect, it } from "vitest";
import { outline, type Page } from "../src/index.js";

const page: Page = {
  halyard: "2.1",
  path: "/p",
  title: "P",
  position: "1",
  blocks: [
    { id: "zz-a", type: "halyard.entry@1", props: { text: "Body" } },
    { id: "zz-b", type: "acme.x@1" },
    { id: "zz-in", type: "halyard.input@1", label: "Project", props: { name: "p", input: "relation", source: "/s", value: "zz-value" } },
  ],
  links: [{ id: "l", kind: "halyard.related@1", from: "zz-a", to: "zz-b" }],
};

describe("outline (spec 13)", () => {
  it("keeps ids in the canonical text", () => {
    expect(outline(page)).toContain("- zz-a\n");
    expect(outline(page)).toContain("- Project: zz-value\n");
  });

  it("shows no id, and no input value, in the outline for the user (spec 3)", () => {
    const text = outline(page, { forUser: true, item: "Ding" });
    expect(text).not.toContain("zz-");
    expect(text).toContain("- ! acme.x@1\n");
    expect(text).toContain("link related: Ding -> Ding\n");
  });
});
