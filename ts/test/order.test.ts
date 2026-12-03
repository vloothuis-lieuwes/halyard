import { describe, expect, it } from "vitest";
import { refreshPreconditions, type Frame, type Submit } from "../src/index.js";

describe("refreshPreconditions", () => {
  it("keeps the recorded token when the frame's token is not a string", () => {
    const s: Submit = { path: "/b", position: "p1", action: "prio", subject: "A", preconditions: { priority: "t1" } };
    const frame = { position: "p2", base: "p1", patch: { blocks: [{ id: "A", type: "entry@1", v: { priority: 7 } }] } } as unknown as Frame;
    const out = refreshPreconditions(s, [{ submit: { ...s }, touches: ["priority"], outcome: { outcome: "stored", frame } }]);
    expect(out).toEqual({ priority: "t1" });
  });

  it("keeps the recorded token when the frame is malformed", () => {
    const s: Submit = { path: "/b", position: "p1", action: "prio", subject: "A", preconditions: { priority: "t1" } };
    const frame = { position: "p2", page: { blocks: "nope" } } as unknown as Frame;
    const out = refreshPreconditions(s, [{ submit: { ...s }, touches: ["priority"], outcome: { outcome: "stored", frame } }]);
    expect(out).toEqual({ priority: "t1" });
  });
});
