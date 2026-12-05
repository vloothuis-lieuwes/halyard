// Runs PageSession against `halyard scenarios` (spec/proposals/client-scenarios.md).
// Set HALYARD_SCENARIOS to the server's URL, for example http://127.0.0.1:8790;
// without it only the schema checks run.
import { randomUUID } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { Ajv2020 } from "ajv/dist/2020.js";
import { describe, expect, it } from "vitest";
import { HalyardClient, outline, PageSession, ProblemError, SubmitQueue, type SessionClient } from "../src/index.js";
import { vectorDir } from "./vectors.js";

const specDir = join(vectorDir, "..");
const scenarioDir = join(specDir, "scenarios");

describe("scenario files", () => {
  const read = (p: string): { $id: string } => JSON.parse(readFileSync(p, "utf8")) as { $id: string };
  const ajv = new Ajv2020({ allErrors: true, strict: false });
  ajv.addSchema(read(join(specDir, "schema", "manifest.schema.json")));
  ajv.addSchema(read(join(specDir, "schema", "halyard.schema.json")));
  const validate = ajv.compile(read(join(specDir, "schema", "scenario.schema.json")));
  for (const f of readdirSync(scenarioDir).filter((n) => n.endsWith(".json"))) {
    it(f, () => {
      const ok = validate(read(join(scenarioDir, f)));
      expect(validate.errors ?? [], f).toEqual([]);
      expect(ok).toBe(true);
    });
  }
});

interface Check {
  name: string;
  verdict: "pass" | "warn" | "fail" | "skip";
}

interface Report {
  state: "running" | "done";
  verdict?: "pass" | "warn" | "fail";
  open?: {
    step?: number;
    checkpoint?: string;
    do?: { action: string; subject?: string; target?: string; field?: string; values?: Record<string, unknown> };
    expect?: { outline?: string[]; gone?: string | null; announced?: string[] };
  };
  checks: Check[];
}

interface Entry {
  name: string;
  home: string;
  caps?: string[];
  variants?: string[];
}

const server = process.env.HALYARD_SCENARIOS?.replace(/\/+$/, "");
const backoff = 20;

const sleep = (ms: number): Promise<void> => new Promise((r) => setTimeout(r, ms));

async function json<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) throw new Error(`${url}: ${res.status}`);
  return (await res.json()) as T;
}

const heard = new WeakMap<PageSession, string[]>();
const announced = (s: PageSession): string[] => heard.get(s) ?? [];

function matches(s: PageSession, exp: NonNullable<Report["open"]>["expect"]): boolean {
  if (s.pending.length) return false;
  if (exp?.outline && !(s.page && exp.outline.includes(outline(s.page)))) return false;
  if (exp?.announced && exp.announced.length > announced(s).length) return false;
  if (exp?.gone !== undefined && (exp.gone === null ? s.gone !== null : s.gone?.code !== exp.gone)) return false;
  return true;
}

/** Resolves once ok(s) holds, checked on every session change, or after 2 s so the server can report what it has. */
function until(s: PageSession, ok: (s: PageSession) => boolean): Promise<void> {
  if (ok(s)) return Promise.resolve();
  return new Promise((resolve) => {
    const done = (): void => {
      clearTimeout(timer);
      off();
      resolve();
    };
    const timer = setTimeout(done, 2000);
    const off = s.subscribe(() => {
      if (ok(s)) done();
    });
  });
}

/** Waits until the session shows what the checkpoint expects. */
const settle = (s: PageSession, exp: NonNullable<Report["open"]>["expect"]): Promise<void> => until(s, () => matches(s, exp));

/** Plays one run of a scenario with a PageSession and returns the server's report. */
async function play(e: Entry, variant: string | undefined, wrap: (c: HalyardClient) => SessionClient = (c) => c): Promise<Report> {
  const base = `${server}/s/${e.name}/ts-${randomUUID().slice(0, 8)}/`;
  const q = new URLSearchParams({ backoff: String(backoff) });
  if (variant) q.set("variant", variant);
  await json<unknown>(`${base}shell?${q}`);
  const client = new HalyardClient({ base, caps: e.caps ?? [] });
  const notices: string[] = [];
  const session = new PageSession(new SubmitQueue(wrap(client)), e.home, { backoff: () => backoff, onNotice: (n) => notices.push(n) });
  heard.set(session, notices);
  const done = new Set<number>();
  const watching = session.watch().catch(() => {});
  const posted = new Set<string>();
  try {
    for (;;) {
      const r = await json<Report>(`${base}report`);
      if (r.state === "done") return r;
      const act = r.open?.do;
      if (act && r.open?.step !== undefined && !done.has(r.open.step)) {
        done.add(r.open.step);
        // The server records its page answer before the session has applied it.
        await until(session, (x) => !!x.page?.actions?.some((y) => y.id === act.action));
        const a = session.page?.actions?.find((x) => x.id === act.action);
        if (a) {
          const { action: _, ...perf } = act;
          session.submit(a, perf).catch(() => {});
        }
      }
      const id = r.open?.checkpoint;
      if (id && !posted.has(id)) {
        posted.add(id);
        await settle(session, r.open?.expect);
        const res = await fetch(`${base}observe`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            checkpoint: id,
            position: session.confirmed?.position ?? "",
            outline: session.page ? outline(session.page) : "",
            gone: session.gone,
            announced: notices,
          }),
        });
        if (res.status !== 204) throw new Error(`observe ${id}: ${res.status}`);
      }
      await sleep(25);
    }
  } finally {
    session.close();
    await watching;
  }
}

/** A client that treats a gone stream answer as a normal end, so the session reconnects. It must fail. */
const reconnectsAfterGone = (c: HalyardClient): SessionClient => ({
  page: (p, s) => c.page(p, s),
  submit: (x, s) => c.submit(x, s),
  stream: async (path, position, onFrame, signal, onOpen) => {
    try {
      return await c.stream(path, position, onFrame, signal, onOpen);
    } catch (e) {
      if (e instanceof ProblemError) return;
      throw e;
    }
  },
});

/** Scenarios whose checkpoint c1 must be announced. */
const announcing = new Set(["outcome-notice", "outcome-notice-refused", "outcome-notice-clean"]);

const failed = (r: Report): string[] => r.checks.filter((c) => c.verdict === "fail").map((c) => c.name);

describe.skipIf(!server)("scenarios", async () => {
  const entries = server ? (await json<{ scenarios: Entry[] }>(`${server}/`)).scenarios : [];
  for (const e of entries) {
    for (const v of e.variants ?? [undefined]) {
      it.concurrent(v ? `${e.name} (${v})` : e.name, async () => {
        const r = await play(e, v);
        expect(failed(r)).toEqual([]);
        expect(r.verdict).not.toBe("fail");
        // One run per scenario: two concurrent runs share the scenario server.
        if (announcing.has(e.name)) expect(r.checks.find((c) => c.name === "checkpoint c1 announced")?.verdict).toBe("pass");
      }, 30_000);
    }
  }

  it.concurrent("a session that reconnects after a 403 fails stream-gone-status", async () => {
    const e = entries.find((x) => x.name === "stream-gone-status")!;
    const r = await play(e, "403", reconnectsAfterGone);
    expect(r.verdict).toBe("fail");
    expect(failed(r)).toContain("never stream /board");
  }, 30_000);
});
