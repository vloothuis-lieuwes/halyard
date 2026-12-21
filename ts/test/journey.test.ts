import { readFileSync } from "node:fs";
import { join } from "node:path";
import { Ajv2020 } from "ajv/dist/2020.js";
import { expect, it } from "vitest";
import { replayJourney, type Journey } from "../src/index.js";
import { vectorDir } from "./vectors.js";

const spec = join(vectorDir, "..");
const read = (file: string) => JSON.parse(readFileSync(file, "utf8"));
const j: Journey = read(process.env.HALYARD_JOURNEY ?? join(spec, "client-journey.json"));

it("validates compact recordings and full journeys", () => {
  const ajv = new Ajv2020({ strict: false });
  for (const name of ["manifest", "halyard"]) ajv.addSchema(read(join(spec, "schema", name + ".schema.json")));
  const valid = ajv.compile(read(join(spec, "schema", "trace.schema.json")));
  for (const fixture of [j, read(join(spec, "client-refusal.json")), ...(process.env.HALYARD_APP_JOURNEY ? [read(process.env.HALYARD_APP_JOURNEY)] : [])]) {
    expect(valid(fixture), JSON.stringify(valid.errors)).toBe(true);
  }
  expect(valid({ version: 1, start: j.start, actors: 1, caps: "nav@1", seed: 1, steps: j.events.map(e => e.step) })).toBe(true);
  expect(valid({ ...j, version: 2 })).toBe(false);
  expect(valid({ ...j, events: [{ ...j.events[0], submit: j.events[1]!.submit }] })).toBe(false);
});

it("replays generated tasks with a stateful property", async () => {
  const titles = new Map<string, unknown>();
  await replayJourney(j, ({ submit, outcome, after }) => {
    if (submit) {
      expect(titles.has(outcome!.focus!)).toBe(false);
      titles.set(outcome!.focus!, submit.values!.title);
      for (const [id, title] of titles) expect(after.blocks.find(b => b.id === id)?.label).toBe(title);
    }
  });
  expect(titles.size).toBe(2);
  const bad = structuredClone(j);
  bad.events[1]!.submit!.position = "wrong";
  await expect(replayJourney(bad, () => {})).rejects.toThrow("step 2: submit");
});

it("keeps stale actors independent across refusal, storage and correction", async () => {
  const labels: string[] = [];
  await replayJourney(read(join(spec, "client-refusal.json")), e => { labels.push(e.after.blocks[0]!.label!); });
  expect(labels).toEqual(["Alpha", "Alpha saved", "Alpha corrected"]);
});

if (process.env.HALYARD_APP_JOURNEY) {
  it("replays an app transcript", async () => {
    await replayJourney(read(process.env.HALYARD_APP_JOURNEY!), () => {});
  }, 120_000);
}
