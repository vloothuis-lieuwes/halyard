import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { isDeepStrictEqual } from "node:util";
import {
  applyFrame,
  clone,
  diff,
  diffEdit,
  outline,
  parseQuery,
  SSEParser,
  validate,
  type Decoration,
  type Frame,
  type Manifest,
  type Markup,
  type Nav,
  type OwnAnswer,
  type Op,
  type Page,
  type Region,
  type RegionRule,
  type RegionStacks,
  type Action,
  type Screen,
  type Shell,
  type Submit,
} from "../src/index.js";

export interface VectorCase {
  name: string;
  op: string;
  page: Page;
  new?: Page;
  same?: boolean;
  frame?: Frame;
  edit?: boolean;
  id?: string;
  ids?: string[];
  field?: string;
  /** An action id; for menu_open and menu_stack the entry action itself. */
  action?: string;
  subject?: string;
  target?: string;
  value?: string;
  submit?: Submit;
  pending?: Submit[];
  answers?: OwnAnswer[];
  chunks?: string[];
  chunks_b64?: string[];
  gen?: ScaleGen;
  small?: ScaleGen;
  run?: string[];
  ratio?: number;
  status?: number;
  values?: Record<string, unknown>;
  /** Op `commit`: the kept input's name, its value and its effective value. */
  input?: string;
  kept?: unknown;
  effective?: unknown;
  path?: string;
  manifests?: Manifest[];
  kind?: string;
  raw?: string;
  currency?: string;
  type?: string;
  props?: unknown;
  caps?: string;
  names?: string[];
  profiles?: string[][];
  posted?: string[];
  decor?: Decoration[];
  stack?: Screen[];
  nav?: Nav;
  home?: string;
  item?: unknown;
  shell?: Shell;
  source?: string;
  text?: string;
  create?: { label: string; to: string }[];
  suggest?: { trigger: string; source: string }[];
  caret?: number;
  strict?: boolean;
  regions?: Region[];
  stacks?: RegionStacks;
  from?: string | null;
  from_depth?: number;
  open?: Action;
  to?: string;
  task?: boolean;
  rule?: RegionRule | null;
  before?: Region[];
  after?: Region[];
  expect: unknown;
}

export const vectorDir = join(import.meta.dirname, "..", "..", "spec", "vectors");

export function loadVectors(): { name: string; cases: VectorCase[] }[] {
  return readdirSync(vectorDir)
    .filter((f) => f.endsWith(".json"))
    .sort()
    .map((f) => JSON.parse(readFileSync(join(vectorDir, f), "utf8")) as { name: string; cases: VectorCase[] });
}

/** A generated input of a scale vector (spec/vectors/README.md, "Scale"). */
export interface ScaleGen {
  kind: string;
  n?: number;
  s?: number;
  k?: number;
  d?: number;
  frames?: number;
  chunk?: number;
  pairs?: number;
}

/** A built input: a page, stream chunks or a path. */
export interface ScaleInput {
  page?: Page;
  chunks?: string[];
  path?: string;
}

function scalePage(blocks: number): Page {
  const p: Page = { halyard: "2.1", path: "/scale", title: "Scale", position: "1", blocks: [] };
  for (let i = 0; i < blocks; i++) p.blocks.push({ id: `b${i}`, type: "halyard.entry@1", label: `Item ${i}` });
  return p;
}

function flatPage(n: number): Page {
  const p = scalePage(n);
  p.markup = [{ id: "s", kind: "halyard.section@1", label: "All", start: "b0", end: `b${n - 1}` }];
  return p;
}

/** Cuts ASCII text into chunks of size bytes. */
function cut(text: string, size: number): string[] {
  const out: string[] = [];
  let i = 0;
  for (; text.length - i > size; i += size) out.push(text.slice(i, i + size));
  out.push(text.slice(i));
  return out;
}

export function buildScale(g: ScaleGen): ScaleInput {
  switch (g.kind) {
    case "flat":
      return { page: flatPage(g.n!) };
    case "sections": {
      const p = scalePage(g.s! * g.k!);
      const markup: Markup[] = [];
      for (let j = 0; j < g.s!; j++)
        markup.push({ id: `s${j}`, kind: "halyard.section@1", label: `Section ${j}`, start: `b${j * g.k!}`, end: `b${j * g.k! + g.k! - 1}` });
      p.markup = markup;
      return { page: p };
    }
    case "deep": {
      const p = scalePage(1);
      const markup: Markup[] = [];
      for (let j = 0; j < g.d!; j++) {
        const m: Markup = { id: `m${j}`, kind: "halyard.section@1", label: `Level ${j}`, start: "b0", end: "b0" };
        if (j > 0) m.parent = `m${j - 1}`;
        markup.push(m);
      }
      p.markup = markup;
      return { page: p };
    }
    case "actions": {
      const p = flatPage(1);
      p.actions = [];
      for (let i = 0; i < g.n!; i++) p.actions.push({ id: `a${i}`, kind: "submit", label: `Action ${i}`, scope: { level: "page" } });
      return { page: p };
    }
    case "stream": {
      const parts: string[] = [];
      for (let i = 0; i < g.frames!; i++) parts.push(`event: frame\ndata: {"position": "${i}", "reload": true}\n\n`);
      return { chunks: cut(parts.join(""), g.chunk!) };
    }
    case "bigframe": {
      const data = JSON.stringify({ position: "1", page: flatPage(g.n!) });
      return { chunks: cut(`event: frame\ndata: ${data}\n\n`, g.chunk!) };
    }
    case "query": {
      const pairs: string[] = [];
      for (let i = 0; i < g.pairs!; i++) pairs.push(`a${i}=v${i}`);
      return { path: "/b?" + pairs.join("&") };
    }
  }
  throw new Error(`unknown generator ${g.kind}`);
}

function digest(s: string): { sha256: string; bytes: number } {
  const b = Buffer.from(s, "utf8");
  return { sha256: createHash("sha256").update(b).digest("hex"), bytes: b.length };
}

function json(v: unknown): unknown {
  return JSON.parse(JSON.stringify(v)) as unknown;
}

function diffApplied(old: Page, next: Page, f: Frame): unknown {
  const out = applyFrame(old, f);
  if (!isDeepStrictEqual(json(out), json(next))) throw new Error("applying the diff does not give the new page");
  if (f.page) return { kind: "page" };
  if (f.edit) return { kind: "edit" };
  return { kind: "patch", blocks: (f.patch?.blocks ?? []).map((b) => b.id) };
}

/** Runs one scale task and returns its result in the form of expect. */
export function scaleTask(input: ScaleInput, task: string): unknown {
  const p = input.page!;
  switch (task) {
    case "validate":
      return validate(p)?.code ?? null;
    case "outline":
      return digest(outline(p));
    case "diff_patch": {
      const next = clone(p);
      next.position = "2";
      next.blocks[next.blocks.length - 1]!.label = "Changed";
      return diffApplied(p, next, diff(p, next));
    }
    case "diff_edit": {
      const next = clone(p);
      next.position = "2";
      const last = next.blocks.length - 1;
      const first = next.blocks[0]!.id;
      const moved = next.blocks[last]!.id;
      const before = next.blocks[last - 1]!.id;
      next.blocks = [next.blocks[last]!, ...next.blocks.slice(0, last)];
      for (const m of next.markup ?? []) {
        if (m.start === first) m.start = moved;
        if (m.end === moved) m.end = before;
      }
      return diffApplied(p, next, diffEdit(p, next));
    }
    case "apply_reverse": {
      const ops: Op[] = [];
      for (let i = 1; i < p.blocks.length; i++) ops.push({ op: "move", id: `b${i}`, into: "s" });
      const out = applyFrame(p, { position: "2", base: "1", edit: { ops } });
      if (typeof out === "string") throw new Error(`apply_reverse gave ${out}`);
      return digest(outline(out));
    }
    case "sse": {
      const parser = new SSEParser();
      let count = 0;
      let last = "";
      for (const ch of input.chunks!)
        for (const f of parser.push(ch)) {
          count++;
          last = f.position;
        }
      return { count, last };
    }
    case "parse_query": {
      const pairs = parseQuery(input.path!);
      if (pairs.length === 0) return { count: 0 };
      const l = pairs[pairs.length - 1]!;
      return { count: pairs.length, last: [l[0], l[1]] };
    }
  }
  throw new Error(`unknown task ${task}`);
}
