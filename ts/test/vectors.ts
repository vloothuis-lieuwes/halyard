import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Frame, Page } from "../src/index.js";

export interface VectorCase {
  name: string;
  op: string;
  page: Page;
  new?: Page;
  frame?: Frame;
  id?: string;
  field?: string;
  action?: string;
  subject?: string;
  target?: string;
  value?: string;
  expect: unknown;
}

export const vectorDir = join(import.meta.dirname, "..", "..", "spec", "vectors");

export function loadVectors(): { name: string; cases: VectorCase[] }[] {
  return readdirSync(vectorDir)
    .filter((f) => f.endsWith(".json"))
    .sort()
    .map((f) => JSON.parse(readFileSync(join(vectorDir, f), "utf8")) as { name: string; cases: VectorCase[] });
}
