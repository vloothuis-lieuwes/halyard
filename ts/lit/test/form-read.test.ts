import { describe, expect, it } from "vitest";
import { PageSession, SubmitQueue, type Frame, type Outcome, type Page, type Submit } from "@sourcehaven/halyard";
import { PageContext, type ScreenHost } from "../src/context.js";
import { Renderers } from "../src/index.js";

const page = (): Page => ({
  halyard: "2.0",
  path: "/board",
  title: "Board",
  position: "p1",
  blocks: [{ id: "A", type: "halyard.entry@1", label: "Alpha", class: "c1", props: { fields: [{ field: "priority", label: "Priority", value: "high" }] }, v: { priority: "t1" } }],
  classes: { c1: { edit: ["priority"] } },
  actions: [{ id: "prio", kind: "submit", label: "Priority", scope: { level: "field", field: "priority" }, touches: ["priority"] }],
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

describe("PageContext field form", () => {
  it("sends the token of the page the form opened on after a live update (issue 33)", async () => {
    const c = new Client();
    const session = new PageSession(new SubmitQueue(c as never), "/board");
    await session.load();
    const ctx = new PageContext("k", session, new Renderers(), host());
    ctx.perform(session.page!.actions![0]!, "A");
    const form = ctx.form!;
    expect(form.inputs[0]?.value).toBe("high");
    const frame: Frame = {
      position: "p2",
      base: "p1",
      patch: { blocks: [{ id: "A", type: "halyard.entry@1", label: "Alpha", class: "c1", props: { fields: [{ field: "priority", label: "Priority", value: "medium" }] }, v: { priority: "t2" } }] },
    };
    await session.apply(frame);
    await ctx.send(form.action, { ...form.perf, values: { value: "low" } }, form);
    expect(c.submits[0]?.preconditions).toEqual({ priority: "t1" });
  });
});
