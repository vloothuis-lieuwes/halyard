import { describe, expect, it } from "vitest";
import { PageSession, SubmitQueue, type Outcome, type Page, type Submit } from "@sourcehaven/halyard";
import { PageContext, type ScreenHost } from "../src/context.js";
import { Renderers } from "../src/index.js";

const page = (): Page => ({
  halyard: "2.0",
  path: "/board",
  title: "Board",
  position: "p1",
  blocks: [
    { id: "A", type: "halyard.entry@1", label: "Alpha", props: { fields: [{ field: "priority", label: "Priority", value: "high" }] } },
    { id: "in:p", type: "halyard.input@1", label: "Priority", props: { name: "priority", value: "high" } },
  ],
  markup: [{ id: "f", kind: "halyard.form@1", label: "Priority", start: "in:p", end: "in:p", v: { priority: "t1" } }],
  actions: [
    { id: "prio", kind: "submit", label: "Priority", form: "f", scope: { level: "markup", target: "f" }, touches: ["priority"] },
    { id: "edit", kind: "open", label: "Edit", scope: { level: "field", field: "priority" }, to: "/edit", intent: "task" },
  ],
});

class Client {
  submits: Submit[] = [];
  async page(): Promise<Page> {
    return page();
  }
  async submit(s: Submit): Promise<Outcome> {
    this.submits.push(s);
    return { outcome: "stored" };
  }
  async stream(): Promise<"static"> {
    return "static";
  }
}

const host = (): ScreenHost =>
  ({
    navigate() {},
    isCurrent: () => true,
    stackFor: () => [],
    notice() {},
    update() {},
    reset() {},
    href: () => null,
    current: () => "/board",
    files: null,
    asset: () => null,
    fetchPage: async () => page(),
    dirty() {},
  }) as ScreenHost;

describe("PageContext forms", () => {
  it("sends the form's values by name and its tokens as preconditions", async () => {
    const c = new Client();
    const session = new PageSession(new SubmitQueue(c as never), "/board");
    await session.load();
    const ctx = new PageContext("k", session, new Renderers(), host());
    ctx.setTyped("in:p", "low");
    ctx.performForm(session.page!.actions![0]!, "f");
    await new Promise((r) => setTimeout(r, 0));
    expect(c.submits[0]).toMatchObject({ action: "prio", subject: "f", values: { priority: "low" }, preconditions: { priority: "t1" } });
    // A stored submit clears what the user typed.
    expect(ctx.typed.has("in:p")).toBe(false);
  });

  it("offers a field action of any kind only for a field the class lists in edit", async () => {
    const c = new Client();
    const session = new PageSession(new SubmitQueue(c as never), "/board");
    await session.load();
    const ctx = new PageContext("k", session, new Renderers(), host());
    expect(ctx.fieldActions("A", "priority")).toEqual([]);
  });
});
