import { expect, it } from "vitest";
import { orders, reduceSchedule } from "./schedules.js";

it("enumerates only feasible event orders and rejects cycles", () => {
  expect(orders({ send: [], answer: ["send"], close: [] })).toEqual([
    ["send", "answer", "close"], ["send", "close", "answer"], ["close", "send", "answer"],
  ]);
  expect(() => orders({ a: ["b"], b: ["a"] })).toThrow("cyclic");
});

it("keeps the interaction and gate needed for a failure", async () => {
  const events = ["edit", "stream", "cancel", "close", "reply"];
  const reduced = await reduceSchedule(events, ["stream", "cancel", "close"], async trace => trace.includes("close"));
  expect(reduced).toEqual(["edit", "close", "reply"]);
});
