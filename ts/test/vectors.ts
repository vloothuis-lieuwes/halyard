import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Decoration, Frame, Manifest, Nav, OwnAnswer, Page, Screen, Shell, Submit } from "../src/index.js";

export interface VectorCase {
  name: string;
  op: string;
  page: Page;
  new?: Page;
  same?: boolean;
  frame?: Frame;
  edit?: boolean;
  id?: string;
  field?: string;
  action?: string;
  subject?: string;
  target?: string;
  value?: string;
  submit?: Submit;
  pending?: Submit[];
  answers?: OwnAnswer[];
  chunks?: string[];
  status?: number;
  values?: Record<string, unknown>;
  path?: string;
  manifests?: Manifest[];
  kind?: string;
  type?: string;
  props?: unknown;
  caps?: string;
  names?: string[];
  decor?: Decoration[];
  stack?: Screen[];
  nav?: Nav;
  home?: string;
  item?: unknown;
  shell?: Shell;
  source?: string;
  text?: string;
  strict?: boolean;
  expect: unknown;
}

export const vectorDir = join(import.meta.dirname, "..", "..", "spec", "vectors");

export function loadVectors(): { name: string; cases: VectorCase[] }[] {
  return readdirSync(vectorDir)
    .filter((f) => f.endsWith(".json"))
    .sort()
    .map((f) => JSON.parse(readFileSync(join(vectorDir, f), "utf8")) as { name: string; cases: VectorCase[] });
}
