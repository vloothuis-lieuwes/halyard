import { orders, reduceSchedule } from "./schedules.js";
import { describe, expect, it, vi } from "vitest";
import {
  clone,
  optimisticMove,
  PageSession,
  ProblemError,
  SubmitDropped,
  SubmitQueue,
  type QueueEvent,
  type Frame,
  type Outcome,
  type Page,
  type Screen,
  type Submit,
  MAX_HELD_FRAMES,
} from "../src/index.js";
import { readFileSync } from "node:fs";
import { loadVectors, vectorDir } from "./vectors.js";
const cases = JSON.parse(readFileSync(vectorDir + "/../session-cases.json", "utf8"));

const board = (): Page => {
  const p = clone(loadVectors().find((f) => f.name === "optimistic")!.cases[0]!.page);
  p.actions = [
    { id: "move", kind: "submit", label: "Move", scope: { level: "gesture", gesture: "drop", target: { kind: "section" } }, optimistic: "move", touches: ["status"] },
    { id: "prio", kind: "submit", label: "Priority", scope: { level: "field", field: "priority" }, optimistic: "set", touches: ["priority"] },
  ];
  p.classes = { c1: { edit: ["priority"], drop: ["*"] }, c2: { drop: ["*"] } };
  return p;
};

class FakeClient {
  pages: Page[] = [];
  submits: Submit[] = [];
  fetches = 0;
  answer: (s: Submit) => Promise<Outcome> = async () => ({ outcome: "stored" });
  frames: Frame[] = [];
  streams: Stream[] = [];
  positions: string[] = [];

  async page(): Promise<Page> {
    this.fetches++;
    return clone(this.pages[Math.min(this.fetches, this.pages.length) - 1]!);
  }

  submit(s: Submit): Promise<Outcome> {
    this.submits.push(s);
    return this.answer(s);
  }

  async stream(
    _path: string,
    position: string,
    onFrame: (f: Frame) => void | Promise<void>,
    signal?: AbortSignal,
    onOpen?: () => void,
  ): Promise<"static" | void> {
    this.positions.push(position);
    const next = this.streams.shift();
    if (next) return next(onFrame, signal!, onOpen);
    onOpen?.();
    for (const f of this.frames) await onFrame(f);
    this.frames = [];
    if (signal?.aborted) return;
    await new Promise<void>((r) => signal?.addEventListener("abort", () => r(), { once: true }));
  }
}

type Stream = (onFrame: (f: Frame) => void | Promise<void>, signal: AbortSignal, onOpen?: () => void) => Promise<"static" | void>;

const until = async (cond: () => boolean): Promise<void> => {
  for (let i = 0; i < 100 && !cond(); i++) await new Promise((r) => setTimeout(r, 0));
  expect(cond()).toBe(true);
};

function deferred<T>(): { promise: Promise<T>; resolve: (v: T) => void; reject: (e: unknown) => void } {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => ((resolve = res), (reject = rej)));
  return { promise, resolve, reject };
}

const open = (c: FakeClient, opts: ConstructorParameters<typeof PageSession>[2] = {}, timeout = 30_000): PageSession =>
  new PageSession(new SubmitQueue(c, { timeout }), "/board", opts);

async function session(c: FakeClient): Promise<PageSession> {
  const s = open(c);
  await s.load();
  return s;
}

const titleOf = (p: Page | null, id: string): unknown => p?.blocks.find((b) => b.id === id)?.label;
const fieldValue = (p: Page | null): unknown =>
  (p?.blocks[0]?.props?.["fields"] as { value: string }[] | undefined)?.[0]?.value;

describe("PageSession", () => {
  it("applies patch frames and refetches on reload", async () => {
    const c = new FakeClient();
    const second = { ...board(), position: "p7" };
    c.pages = [board(), second];
    c.frames = [
      { position: "p2", base: "p1", patch: { blocks: [{ id: "A", type: "entry@1", label: "Alpha 2" }] } },
      { position: "p3", reload: true },
    ];
    const s = open(c);
    const seen: string[] = [];
    s.subscribe((x) => {
      if (seen.at(-1) !== x.page?.position) seen.push(x.page!.position);
    });
    const watching = s.watch();
    await until(() => s.page?.position === "p7");
    s.close();
    await watching;
    expect(s.stream).toBe("idle");
    expect(seen).toEqual(["p1", "p2", "p7"]);
    expect(c.fetches).toBe(2);
    expect(titleOf(s.page, "A")).toBe("Alpha");
  });

  it("refetches when a patch names an unknown id", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p9" }];
    const s = await session(c);
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [{ id: "Z", type: "card" }] } });
    expect(s.page?.position).toBe("p9");
  });

  it("shows a move optimistically and applies the stored frame", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = await session(c);
    const move = s.page!.actions![0]!;
    const done = s.submit(move, { subject: "A", target: "lane:done" });
    expect(s.page).toEqual(optimisticMove(board(), "A", "lane:done"));
    expect(c.submits[0]).toEqual({
      path: "/board",
      position: "p1",
      action: "move",
      subject: "A",
      target: "lane:done",
      preconditions: { status: "s1" },
    });
    const server = { ...optimisticMove(board(), "A", "lane:done"), position: "p2" };
    answer.resolve({ outcome: "stored", warnings: [{ code: "w" }], frame: { position: "p2", page: server } });
    await done;
    expect(s.page).toEqual(server);
    expect(s.confirmed).toEqual(server);
    expect(s.warnings).toEqual([{ code: "w" }]);
    expect(s.problems).toEqual([]);
  });

  it("rolls back a refused move, applies the frame and exposes problems", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const refused = [{ code: "stale", path: "/fields/status", subject: "A" }];
    c.answer = async () => ({
      outcome: "refused",
      refused,
      frame: { position: "p2", base: "p1", patch: { blocks: [{ id: "B", type: "entry@1", label: "Beta 2" }] } },
    });
    const s = await session(c);
    const out = await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(out.outcome).toBe("refused");
    expect(s.page?.blocks.map((b) => b.id)).toEqual(["A", "B", "C"]);
    expect(s.page?.markup).toEqual(board().markup);
    expect(titleOf(s.page, "B")).toBe("Beta 2");
    expect(s.problems).toEqual(refused);
  });

  it("rolls back a refused set without a frame", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = await session(c);
    const done = s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "low" } });
    expect(fieldValue(s.page)).toBe("low");
    answer.resolve({ outcome: "refused", refused: [{ code: "forbidden" }] });
    await done;
    expect(fieldValue(s.page)).toBe("high");
    expect(s.problems).toEqual([{ code: "forbidden" }]);
    expect(c.submits[0]?.preconditions).toEqual({ priority: "p1" });
  });

  it("rolls back when the submit fails", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.answer = async () => {
      throw new Error("network");
    };
    const s = await session(c);
    await expect(s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" })).rejects.toThrow("network");
    expect(s.page).toEqual(board());
  });

  it("refetches after a stored submit without a frame", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p5" }];
    const s = await session(c);
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.page?.position).toBe("p5");
  });

  it("sends the newest 32 stack entries with a submit", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    const stack: Screen[] = Array.from({ length: 39 }, (_, i) => ({ path: `/s${i}` }));
    stack.push({ path: "/board", intent: "task" });
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done", stack });
    const sent = c.submits[0]!.stack!;
    expect(sent).toHaveLength(32);
    expect(sent[0]).toEqual({ path: "/s8" });
    expect(sent.at(-1)).toEqual({ path: "/board", intent: "task" });
  });

  it("sends no stack when the caller has none", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(c.submits[0]!.stack).toBeUndefined();
  });

  it("keeps stream frames that arrive while a submit is pending", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = await session(c);
    const done = s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "low" } });
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [{ id: "C", type: "entry@1", label: "Gamma 2" }] } });
    expect(fieldValue(s.page)).toBe("low");
    expect(titleOf(s.page, "C")).toBe("Gamma 2");
    answer.resolve({ outcome: "refused", refused: [{ code: "stale" }] });
    await done;
    expect(fieldValue(s.page)).toBe("high");
    expect(titleOf(s.page, "C")).toBe("Gamma 2");
  });

  it("refuses a navigation action", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    await expect(s.submit({ id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/x" })).rejects.toThrow();
  });

  it("shows queued submits and applies each outcome to the confirmed page", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers: ReturnType<typeof deferred<Outcome>>[] = [];
    c.answer = () => {
      const d = deferred<Outcome>();
      answers.push(d);
      return d.promise;
    };
    const s = await session(c);
    const [move, prio] = s.page!.actions!;
    const first = s.submit(move!, { subject: "B", target: "lane:done" });
    const second = s.submit(prio!, { subject: "A", field: "priority", values: { value: "low" } });
    expect(s.pending.map((x) => x.action)).toEqual(["move", "prio"]);
    expect(c.submits.map((x) => x.action)).toEqual(["move"]);
    expect(fieldValue(s.page)).toBe("low");
    expect(s.page?.markup?.find((m) => m.id === "lane:done")?.end).toBe("B");
    const server = { ...optimisticMove(board(), "B", "lane:done"), position: "p2" };
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", page: server } });
    await first;
    expect(c.submits.map((x) => x.action)).toEqual(["move", "prio"]);
    expect(s.pending.map((x) => x.action)).toEqual(["prio"]);
    expect(s.confirmed).toEqual(server);
    expect(fieldValue(s.page)).toBe("low");
    answers[1]!.resolve({ outcome: "refused", refused: [{ code: "stale" }] });
    await second;
    expect(s.pending).toEqual([]);
    expect(s.page).toEqual(server);
    expect(s.problems).toEqual([{ code: "stale" }]);
  });

  it("uses vocabulary optimistic kinds", async () => {
    const c = new FakeClient();
    const p = board();
    p.actions!.push({ id: "retitle", kind: "submit", label: "Retitle", scope: { level: "block" }, optimistic: "title" });
    c.pages = [p];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = open(c, {
      kinds: {
        title: (page, sub) => {
          const out = clone(page);
          const b = out.blocks.find((x) => x.id === sub.subject);
          if (!b) return null;
          b.label = String(sub.values?.["title"]);
          return out;
        },
      },
    });
    await s.load();
    const done = s.submit(p.actions![2]!, { subject: "B", values: { title: "Bee" } });
    expect(titleOf(s.page, "B")).toBe("Bee");
    expect(titleOf(s.confirmed, "B")).toBe("Beta");
    answer.resolve({ outcome: "refused" });
    await done;
    expect(titleOf(s.page, "B")).toBe("Beta");
  });

  it("selects the outcome focus when it is on the page", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.answer = async () => ({ outcome: "stored", focus: "B", frame: { position: "p2", base: "p1", patch: {} } });
    const s = await session(c);
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.focus).toBe("B");
    expect(s.takeFocus()).toBe("B");
    expect(s.focus).toBeNull();
    c.answer = async () => ({ outcome: "stored", focus: "Z", frame: { position: "p3", base: "p2", patch: {} } });
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.focus).toBeNull();
  });

  it("bounds opt-in history and excludes payloads", async () => {
    const c = new FakeClient();
    c.pages = [board(), board()];
    const s = await session(c);
    expect(s.history).toBeUndefined();
    s.recordHistory(true);
    for (let i = 0; i < 101; i++) await s.apply({ position: "p1", base: "p1", patch: {} });
    c.answer = async () => ({ outcome: "stored" });
    await s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "private" } });
    expect(s.history).toHaveLength(100);
    expect(s.history?.slice(-3)).toEqual(["queue: added", "queue: stored", "reload: missing frame"]);
    expect(JSON.stringify(s.history)).not.toContain("private");
    s.recordHistory(false);
    expect(s.history).toBeUndefined();
  });

  it("settles a stored submit even when observers throw", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const fail = () => { throw new Error("observer"); };
    const s = open(c, { onNotice: fail });
    await s.load();
    s.subscribe(fail);
    const later = vi.fn();
    s.subscribe(later);
    c.answer = async () => ({ outcome: "stored", notice: "Done", frame: { position: "p2", base: "p1", patch: {} } });
    const report = vi.spyOn(globalThis, "queueMicrotask").mockImplementation(() => {});
    try {
      const out = await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
      expect(out.outcome).toBe("stored");
      expect(s.pending).toHaveLength(0);
      expect(later).toHaveBeenCalled();
      expect(report.mock.calls.length).toBeGreaterThan(later.mock.calls.length);
    } finally {
      report.mockRestore();
    }
  });

  it("announces a stored notice once, after the frame and focus", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const got: string[] = [];
    const s: PageSession = open(c, {
      onNotice: (n) => {
        expect(s.pending).toHaveLength(0);
        expect(s.confirmed?.position).toBe("p2");
        expect(s.focus).toBe("B");
        got.push(n);
      },
    });
    await s.load();
    c.answer = async () => ({ outcome: "stored", focus: "B", notice: "Moved\u202e A.", frame: { position: "p2", base: "p1", patch: {} } });
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(got).toEqual(["Moved  A."]);
    c.answer = async () => ({ outcome: "refused", refused: [{ code: "stale" }], notice: "x" });
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(got).toEqual(["Moved  A."]);
  });

  it("stops streaming and submitting after a gone frame", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const gone = { code: "forbidden", detail: "No access." };
    c.frames = [{ position: "p2", gone }, { position: "p3", reload: true }];
    const s = await session(c);
    await s.watch();
    expect(s.gone).toEqual(gone);
    expect(s.stream).toBe("idle");
    expect(c.positions).toEqual(["p1"]);
    expect(c.fetches).toBe(1);
    await expect(s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" })).rejects.toThrow("gone");
  });

  it("stops watching when an outcome frame is gone", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    const watching = s.watch();
    await until(() => s.stream === "live");
    c.answer = async () => ({ outcome: "refused", refused: [{ code: "not_found" }], frame: { position: "p2", gone: { code: "not_found" } } });
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    await watching;
    expect(s.gone).toEqual({ code: "not_found" });
    expect(s.stream).toBe("idle");
  });

  it("keeps only well-formed problems and focus of an outcome", async () => {
    const c = new FakeClient();
    c.pages = [board(), board()];
    const s = await session(c);
    c.answer = async () => ({ outcome: "refused", refused: "x" }) as unknown as Outcome;
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.problems).toEqual([]);
    c.answer = async () => ({ outcome: "refused", refused: [null, { code: 1 }, { code: "stale" }] }) as unknown as Outcome;
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.problems).toEqual([{ code: "stale" }]);
    c.answer = async () => ({ outcome: "stored", warnings: { code: "w" }, focus: 7 }) as unknown as Outcome;
    await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(s.warnings).toEqual([]);
    expect(s.focus).toBeNull();
  });

  it("returns the outcome of a submit that deletes its own page", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    c.page = async () => Promise.reject(new ProblemError(404, { code: "not_found" }));
    c.answer = async () => ({ outcome: "stored", to: "/board" });
    const out = await s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    expect(out.to).toBe("/board");
    expect(s.gone).toEqual({ code: "not_found" });
  });

  it("treats a refused stream as gone", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [async () => Promise.reject(new ProblemError(404, { code: "not_found" }))];
    const s = await session(c);
    await s.watch();
    expect(s.gone).toEqual({ code: "not_found" });
    expect(c.positions).toEqual(["p1"]);
  });

  it("stops watching a static page without reconnecting or going gone", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [async () => "static"];
    const waits: number[] = [];
    const s = open(c, { backoff: (n) => (waits.push(n), 0) });
    const states: string[] = [];
    s.subscribe((x) => {
      if (states.at(-1) !== x.stream) states.push(x.stream);
    });
    await s.watch();
    expect(c.positions).toEqual(["p1"]);
    expect(waits).toEqual([]);
    expect(s.gone).toBeNull();
    expect(s.streamError).toBeNull();
    expect(s.page?.position).toBe("p1");
    expect(c.fetches).toBe(1);
    expect(states.at(-1)).toBe("idle");
    expect(states).not.toContain("reconnecting");
    expect(s.isStatic).toBe(true);
  });

  it("resets backoff after ten seconds open", async () => {
    let now = 0;
    const clock = vi.spyOn(performance, "now").mockImplementation(() => now);
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [0, 9999, 10000].map(ms => async (_frame, _sig, opened) => {
      opened?.();
      now += ms;
    });
    const waits: number[] = [];
    const s = open(c, { backoff: n => (waits.push(n), 0) });
    const watching = s.watch();
    try {
      await until(() => c.positions.length === 4);
      expect(waits).toEqual([0, 1, 0]);
    } finally {
      clock.mockRestore();
      s.close();
      await watching;
    }
  });

  it("backs off across repeated short successful connections", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = Array.from({ length: cases.shortStreams.closes }, () => async (_frame, _sig, opened) => { opened?.(); });
    const waits: number[] = [];
    const s = open(c, { backoff: n => (waits.push(n), 0) });
    const watching = s.watch();
    await until(() => c.positions.length === cases.shortStreams.closes + 1);
    s.close();
    await watching;
    expect(waits).toEqual(cases.shortStreams.attempts);
  });

  it("reconnects from the confirmed position with backoff", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [
      async (onFrame, _sig, onOpen) => {
        onOpen?.();
        await onFrame({ position: "p2", base: "p1", patch: { blocks: [{ id: "A", type: "entry@1", label: "A2" }] } });
      },
      async () => Promise.reject(new Error("network")),
      async () => Promise.reject(new Error("network")),
    ];
    const waits: number[] = [];
    const s = open(c, { backoff: (n) => (waits.push(n), 0) });
    const states: string[] = [];
    s.subscribe((x) => {
      if (states.at(-1) !== x.stream) states.push(x.stream);
    });
    const watching = s.watch();
    await until(() => c.positions.length === 4 && s.stream === "live");
    expect(s.streamError).toBeNull();
    s.close();
    await watching;
    expect(c.positions).toEqual(["p1", "p2", "p2", "p2"]);
    expect(waits).toEqual([0, 1, 2]);
    expect(c.fetches).toBe(1);
    expect(states).toEqual(["connecting", "live", "reconnecting", "live", "idle"]);
  });

  it("marks a failed stream as a lost connection until it opens, and retry reconnects at once", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [async () => Promise.reject(new Error("network"))];
    const s = open(c, { backoff: () => 3_600_000 });
    const watching = s.watch();
    await until(() => s.connectionLost && s.stream === "reconnecting");
    expect(s.retry()).toBe(true);
    await until(() => s.stream === "live");
    expect(s.connectionLost).toBe(false);
    expect(s.retry()).toBe(false);
    s.close();
    await watching;
  });

  it("does not count a normal end as a lost connection", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.streams = [async (_f, _sig, onOpen) => onOpen?.()];
    const s = open(c, { backoff: () => 3_600_000 });
    const watching = s.watch();
    await until(() => s.stream === "reconnecting");
    expect(s.connectionLost).toBe(false);
    expect(s.retry()).toBe(true);
    await until(() => s.stream === "live");
    s.close();
    await watching;
    expect(s.connectionLost).toBe(false);
  });

  it("covers frames that arrive while a fetch waits, and applies frames that arrive while it runs", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p5" }];
    const s = await session(c);
    const fetching = deferred<void>();
    const real = c.page.bind(c);
    c.page = async () => {
      await fetching.promise;
      return real();
    };
    const reload = s.apply({ position: "p5", reload: true });
    const covered = s.apply({ position: "p3", base: "p1", patch: { blocks: [{ id: "C", type: "entry@1", label: "C3" }] } });
    await until(() => c.fetches === 1);
    await new Promise((r) => setTimeout(r, 0));
    const later = s.apply({ position: "p6", base: "p5", patch: { blocks: [{ id: "C", type: "entry@1", label: "C6" }] } });
    fetching.resolve();
    await Promise.all([reload, covered, later]);
    expect(c.fetches).toBe(2);
    expect(s.page?.position).toBe("p6");
    expect(titleOf(s.page, "C")).toBe("C6");
  });

  it("ignores a frame at the confirmed position", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    let calls = 0;
    s.subscribe(() => calls++);
    await s.apply({ position: "p1", page: { ...board(), title: "Other" } });
    expect(s.page).toEqual(board());
    expect(calls).toBe(0);
  });

  describe("submit that never answers", () => {
    const hang = (c: FakeClient): void => {
      c.answer = () => new Promise<Outcome>(() => {});
    };
    const move = (s: PageSession, signal?: AbortSignal): Promise<Outcome> =>
      s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" }, signal);

    it("times out, drops the change, notifies and refetches", async () => {
      const c = new FakeClient();
      c.pages = [board(), { ...board(), position: "p5" }];
      hang(c);
      const s = open(c, {}, 10);
      await s.load();
      let calls = 0;
      s.subscribe(() => calls++);
      const done = move(s);
      expect(s.pending).toHaveLength(1);
      expect(s.page).not.toEqual(board());
      const before = calls;
      await expect(done).rejects.toMatchObject({ name: "TimeoutError" });
      expect(s.pending).toHaveLength(0);
      expect(calls).toBeGreaterThan(before);
      await until(() => s.page?.position === "p5");
      expect(c.fetches).toBe(2);
      expect(s.page).toEqual({ ...board(), position: "p5" });
    });

    it("ignores the caller's signal once the submit is sent", async () => {
      const c = new FakeClient();
      c.pages = [board()];
      const answer = deferred<Outcome>();
      let seen: AbortSignal | undefined;
      c.submit = (_s: Submit, signal?: AbortSignal) => ((seen = signal), answer.promise);
      const s = await session(c);
      const ctl = new AbortController();
      const done = move(s, ctl.signal);
      ctl.abort(new Error("cancelled"));
      expect(seen?.aborted).toBe(false);
      answer.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
      await expect(done).resolves.toMatchObject({ outcome: "stored" });
      expect(s.page?.position).toBe("p2");
    });

    it("throws at once for an aborted signal without showing the change", async () => {
      const c = new FakeClient();
      c.pages = [board()];
      hang(c);
      const s = await session(c);
      await expect(move(s, AbortSignal.abort(new Error("early")))).rejects.toThrow("early");
      expect(c.submits).toHaveLength(0);
      expect(s.page).toEqual(board());
    });

    it("keeps a refetch failure in streamError", async () => {
      const c = new FakeClient();
      c.pages = [board()];
      hang(c);
      const s = open(c, {}, 10);
      await s.load();
      c.page = async () => {
        throw new Error("offline");
      };
      await expect(move(s)).rejects.toMatchObject({ name: "TimeoutError" });
      await until(() => s.streamError instanceof Error);
      expect((s.streamError as Error).message).toBe("offline");
    });

    it("keeps sending after close, reports the answer, and applies nothing", async () => {
      const c = new FakeClient();
      c.pages = [board()];
      const answer = deferred<Outcome>();
      c.answer = () => answer.promise;
      const q = new SubmitQueue(c);
      const events: QueueEvent[] = [];
      q.subscribe((e) => events.push(e));
      const s = new PageSession(q, "/board");
      await s.load();
      const done = move(s);
      s.close();
      expect(s.pending).toHaveLength(0);
      expect(s.page).toEqual(board());
      answer.resolve({ outcome: "refused", refused: [{ code: "stale" }], frame: { position: "p2", base: "p1", patch: {} } });
      await expect(done).resolves.toMatchObject({ outcome: "refused" });
      expect(s.page?.position).toBe("p1");
      expect(s.problems).toEqual([]);
      expect(events).toEqual([{ submit: c.submits[0], result: { kind: "outcome", outcome: expect.objectContaining({ outcome: "refused" }) }, detached: true }]);
      c.answer = async () => ({ outcome: "stored", frame: { position: "p6", base: "p1", patch: {} } });
      await expect(move(s)).resolves.toMatchObject({ outcome: "stored" });
    });

    it("ignores an outcome that arrives after the timeout", async () => {
      const c = new FakeClient();
      c.pages = [board(), board()];
      const answer = deferred<Outcome>();
      c.answer = () => answer.promise;
      const s = open(c, {}, 10);
      await s.load();
      await expect(move(s)).rejects.toMatchObject({ name: "TimeoutError" });
      await until(() => c.fetches === 2);
      answer.resolve({ outcome: "refused", refused: [{ code: "stale" }] });
      await new Promise((r) => setTimeout(r, 5));
      expect(s.problems).toEqual([]);
    });
  });
});

describe("submits in order", () => {
  type Answers = ReturnType<typeof deferred<Outcome>>[];
  const held = (c: FakeClient): Answers => {
    const answers: Answers = [];
    c.answer = () => {
      const d = deferred<Outcome>();
      answers.push(d);
      return d.promise;
    };
    return answers;
  };
  const prio = (s: PageSession, value: string, subject = "A", signal?: AbortSignal): Promise<Outcome> =>
    s.submit(s.page!.actions![1]!, { subject, field: "priority", values: { value } }, signal);
  const blockA = (v: Record<string, string>, value: string) => ({
    id: "A",
    type: "entry@1",
    label: "Alpha",
    class: "c1",
    v,
    props: { fields: [{ field: "priority", label: "Priority", value }] },
  });
  const settle = () => new Promise((r) => setTimeout(r, 0));


  describe("bounded schedules", () => {
    type Gate = "queue" | "cancel" | "stream" | "close" | "reply";
    type Result = "refused" | "reload fails" | "timeout";
    const schedules = orders<Gate>({ queue: [], cancel: ["queue"], stream: [], close: ["stream", "queue"], reply: ["queue"] });

    async function run(events: Gate[], result: Result) {
      vi.useFakeTimers();
      try {
        const c = new FakeClient();
        c.pages = [board()];
        const answers = held(c);
        const s = open(c, {}, 100);
        await s.load();
        const controller = new AbortController();
        const first = prio(s, "medium").catch((err: unknown) => err);
        let second: Promise<unknown> | undefined;
        let closed = false, answered = false, streamed = false, queued = false;
        const observed: { position?: string; displayed: unknown; pending: number; focus: string | null }[] = [];
        s.subscribe(() => observed.push({ position: s.page?.position, displayed: fieldValue(s.page), pending: s.pending.length, focus: s.focus }));
        const refreshError = new Error("refresh failed");
        c.page = async () => { throw refreshError; };
        for (const gate of events) {
          switch (gate) {
            case "queue":
              second = prio(s, "low", "A", controller.signal).catch((err: unknown) => err);
              queued = true;
              break;
            case "cancel":
              controller.abort();
              await second;
              queued = false;
              break;
            case "stream":
              await s.apply({ base: "p1", position: "p2", patch: { blocks: [{ ...board().blocks[1]!, label: "Updated" }] } });
              streamed = true;
              break;
            case "close":
              s.close();
              closed = true;
              break;
            case "reply": {
              if (result === "timeout") {
                await vi.advanceTimersByTimeAsync(100);
                expect(await first).toMatchObject({ name: "TimeoutError" });
                // A late success must have no effects.
                answers[0]!.resolve({ outcome: "stored", focus: "A" });
              } else {
                answers[0]!.resolve({ outcome: "refused", refused: [{ code: "stale" }],
                  ...(result === "reload fails" ? { frame: { position: "p3", reload: true } } : {}) });
                expect(await first).toMatchObject({ outcome: "refused" });
              }
              if (queued) expect(await second).toBeInstanceOf(SubmitDropped);
              if (!closed && result !== "refused") expect(s.streamError).toBe(refreshError);
              answered = true;
              queued = false;
              break;
            }
          }
          await vi.advanceTimersByTimeAsync(0);
          expect(c.submits).toHaveLength(1);
          expect(s.focus).toBeNull();
          expect(titleOf(s.page, "B")).toBe(streamed ? "Updated" : "Beta");
          expect(fieldValue(s.page)).toBe(closed || answered ? "high" : queued ? "low" : "medium");
          expect(s.pending.length).toBe(closed || answered ? 0 : queued ? 2 : 1);
          if (closed) expect(s.problems).toEqual([]);
        }
        // Listener assertions belong outside subscribe since observer errors are isolated.
        let advanced = false;
        for (const snapshot of observed) {
          if (snapshot.position === "p2") advanced = true;
          if (advanced) expect(snapshot.position).toBe("p2");
          if (!snapshot.pending) expect(snapshot.displayed).toBe("high");
          expect(snapshot.focus).toBeNull();
        }
      } finally {
        vi.useRealTimers();
      }
    }

    for (const result of ["refused", "reload fails", "timeout"] as const) {
      for (const events of schedules) {
        it(result + " / " + events.join(" "), async () => {
          try {
            await run(events, result);
          } catch (error) {
            const reduced = await reduceSchedule<Gate>(events, ["cancel", "queue", "close", "stream"], async candidate => {
              if (candidate.includes("cancel") && !candidate.includes("queue")) return false;
              try { await run(candidate, result); } catch (other) { return String(other) === String(error); }
              return false;
            });
            throw new Error("Reproduce on A: " + reduced.join(" "), { cause: error });
          }
        });
      }
    }
  });

  it("sends the second submit only after the first is answered (fault 1)", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const a = prio(s, "medium");
    const b = prio(s, "low");
    await settle();
    expect(c.submits).toHaveLength(1);
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } } });
    await a;
    await until(() => c.submits.length === 2);
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p3", base: "p2", patch: { blocks: [blockA({ status: "s1", priority: "p3" }, "low")] } } });
    await b;
    expect(fieldValue(s.page)).toBe("low");
  });

  it("keeps bulk read tokens after a stream frame", async () => {
    const c = new FakeClient();
    const { read: initial, stream, sent } = cases.concurrentEdit;
    const page = board();
    page.blocks[0]!.v = { priority: initial };
    c.pages = [page];
    const s = await session(c);
    const read = s.read()!;
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: stream }, "medium")] } });
    await s.submit({ ...s.page!.actions![1]!, many: true }, { subjects: ["A", "B"], values: { value: "low" }, read });
    expect(c.submits[0]?.subjectPreconditions?.A).toEqual({ priority: sent });
  });

  it("keeps the tokens of the page a form opened on after a stream frame (issue 33)", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    const read = s.read()!;
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } });
    await s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "low" }, read });
    expect(c.submits[0]?.preconditions).toEqual({ priority: "p1" });
  });

  it("takes its own write's token over a form's read point", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const read = s.read()!;
    const a = prio(s, "medium");
    const b = s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "low" }, read });
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } } });
    await a;
    await until(() => c.submits.length === 2);
    expect(c.submits[1]?.preconditions).toEqual({ priority: "p2" });
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p3", base: "p2", patch: {} } });
    await b;
  });

  it("takes the token of its own earlier write, not the one it saw (fault 2)", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const a = prio(s, "medium");
    const b = prio(s, "low");
    expect(c.submits[0]?.preconditions).toEqual({ priority: "p1" });
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } } });
    await a;
    await until(() => c.submits.length === 2);
    expect(c.submits[1]?.preconditions).toEqual({ priority: "p2" });
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p3", base: "p2", patch: {} } });
    await b;
  });

  it("takes the token of a write answered while its page was being fetched", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p5" }];
    const answers = held(c);
    const s = await session(c);
    const fetching = deferred<void>();
    const real = c.page.bind(c);
    c.page = async () => (await fetching.promise, real());
    const reload = s.apply({ position: "p5", reload: true });
    const a = prio(s, "medium");
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p6", base: "p5", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } } });
    await settle();
    const b = prio(s, "low");
    fetching.resolve();
    await Promise.all([reload, a]);
    await until(() => c.submits.length === 2);
    expect(c.submits[1]?.preconditions).toEqual({ priority: "p2" });
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p7", base: "p6", patch: {} } });
    await b;
  });

  it("does not let a late outcome frame replace a newer page (fault 3)", async () => {
    const c = new FakeClient();
    const newest = { ...board(), position: "p9", title: "Newest" };
    c.pages = [board(), newest];
    const answers = held(c);
    const s = await session(c);
    const a = prio(s, "low");
    await s.apply({ position: "p3", base: "p1", patch: { blocks: [{ id: "C", type: "entry@1", label: "Gamma 3" }] } });
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", page: { ...board(), position: "p2", title: "Old" } } });
    await a;
    expect(c.fetches).toBe(2);
    expect(s.page).toEqual(newest);
    expect(s.pending).toEqual([]);
  });

  it("keeps the problems of one subject when another subject is submitted (fault 4)", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    c.answer = async () => ({ outcome: "refused", refused: [{ code: "stale", subject: "A" }] });
    await prio(s, "low", "A");
    c.answer = async () => ({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await s.submit(s.page!.actions![0]!, { subject: "B", target: "lane:done" });
    expect(s.problems).toEqual([{ code: "stale", subject: "A" }]);
    await prio(s, "high", "A");
    expect(s.problems).toEqual([]);
  });

  it("drops the queued submits on a refused subject and sends the others", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const a = prio(s, "medium", "A");
    const a2 = prio(s, "low", "A");
    const b = s.submit(s.page!.actions![0]!, { subject: "B", target: "lane:done" });
    answers[0]!.resolve({ outcome: "refused", refused: [{ code: "forbidden" }] });
    await a;
    await expect(a2).rejects.toEqual(new SubmitDropped("refused", { path: "/board", position: "p1", action: "prio", subject: "A", field: "priority", values: { value: "low" }, preconditions: { priority: "p1" } }));
    await until(() => c.submits.length === 2);
    expect(c.submits.map(x => x.subject)).toEqual(cases.dependentRefusal.sent);
    expect(fieldValue(s.page)).toBe("high");
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await b;
  });

  it("drops every queued submit after an unknown result and does not resend", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), path: "/other" }, { ...board(), position: "p5" }];
    const answers = held(c);
    const q = new SubmitQueue(c);
    const s = new PageSession(q, "/board");
    const other = new PageSession(q, "/other");
    await s.load();
    await other.load();
    const a = prio(s, "medium", "A");
    const b = s.submit(s.page!.actions![0]!, { subject: "B", target: "lane:done" });
    const o = prio(other, "low", "C");
    answers[0]!.reject(new Error("network"));
    await expect(a).rejects.toThrow("network");
    await expect(b).rejects.toBeInstanceOf(SubmitDropped);
    await expect(o).rejects.toMatchObject({ reason: "unknown" });
    expect(c.submits).toHaveLength(cases.lostResponse.requests);
    expect(other.pending).toEqual([]);
    await until(() => s.page?.position === "p5");
  });

  it("sends an any submit at once, but queues one with touches", async () => {
    const c = new FakeClient();
    const p = board();
    p.actions!.push(
      { id: "like", kind: "submit", label: "+1", scope: { level: "block" }, order: "any" },
      { id: "fake", kind: "submit", label: "Fake", scope: { level: "block" }, order: "any", touches: ["priority"] },
    );
    c.pages = [p];
    const answers = held(c);
    const s = await session(c);
    void prio(s, "low").catch(() => {});
    void s.submit(p.actions![2]!, { subject: "B" });
    void s.submit(p.actions![3]!, { subject: "B" }).catch(() => {});
    await settle();
    expect(c.submits.map((x) => x.action)).toEqual(["prio", "like"]);
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await until(() => c.submits.length === 3);
    expect(c.submits[2]?.action).toBe("fake");
  });

  it("cancels an unsent submit and the later ones on its subject", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const a = prio(s, "medium", "A");
    const ctl = new AbortController();
    const b = prio(s, "low", "A", ctl.signal);
    const b2 = prio(s, "high", "A");
    const other = s.submit(s.page!.actions![0]!, { subject: "B", target: "lane:done" });
    ctl.abort(new Error("cancelled"));
    await expect(b).rejects.toThrow("cancelled");
    await expect(b2).rejects.toMatchObject({ reason: "cancelled" });
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await a;
    await until(() => c.submits.length === 2);
    expect(c.submits[1]?.subject).toBe("B");
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p3", base: "p2", patch: {} } });
    await other;
  });

  it("treats a 400 as refused and a 404 as gone", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    c.answer = async () => Promise.reject(new ProblemError(400, { code: "invalid", detail: "bad" }));
    await expect(prio(s, "low")).resolves.toEqual({ outcome: "refused", refused: [{ code: "invalid", detail: "bad" }] });
    expect(s.problems).toEqual([{ code: "invalid", detail: "bad" }]);
    c.answer = async () => Promise.reject(new ProblemError(404, { code: "not_found" }));
    await expect(prio(s, "low")).rejects.toBeInstanceOf(ProblemError);
    expect(s.gone).toEqual({ code: "not_found" });
  });

  it("selects the focus only for the page's latest submit", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answers = held(c);
    const s = await session(c);
    const a = s.submit(s.page!.actions![0]!, { subject: "A", target: "lane:done" });
    const b = s.submit(s.page!.actions![0]!, { subject: "C", target: "lane:done" });
    answers[0]!.resolve({ outcome: "stored", focus: "B", frame: { position: "p2", base: "p1", patch: {} } });
    await a;
    expect(s.focus).toBeNull();
    await until(() => answers.length === 2);
    answers[1]!.resolve({ outcome: "stored", focus: "C", frame: { position: "p3", base: "p2", patch: {} } });
    await b;
    expect(s.focus).toBe("C");
  });

  it("refuses a submit beyond the limit, and every submit after close", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    held(c);
    const q = new SubmitQueue(c, { limit: 1 });
    const s = new PageSession(q, "/board");
    await s.load();
    void prio(s, "a").catch(() => {});
    const waiting = prio(s, "b");
    await expect(prio(s, "c")).rejects.toThrow("full");
    expect(s.pending).toHaveLength(2);
    q.close();
    await expect(waiting).rejects.toMatchObject({ reason: "closed" });
    await expect(prio(s, "d")).rejects.toThrow("closed");
  });

  it("keeps sending when a subscriber throws", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    c.answer = async () => ({ outcome: "stored", frame: { position: "p1", page: board() } });
    const q = new SubmitQueue(c);
    q.subscribe(() => {
      throw new Error("subscriber");
    });
    const errors: unknown[] = [];
    const onError = (e: unknown): void => void errors.push(e);
    process.on("uncaughtException", onError);
    try {
      const s = new PageSession(q, "/board");
      await s.load();
      const a = prio(s, "medium");
      const b = prio(s, "low");
      await Promise.all([a, b]);
      await settle();
      expect(c.submits).toHaveLength(2);
      expect(errors).toHaveLength(2);
    } finally {
      process.off("uncaughtException", onError);
    }
  });

  it("resolves a stored submit when the fetch after it fails", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = await session(c);
    c.page = async () => {
      throw new Error("offline");
    };
    await expect(prio(s, "low")).resolves.toEqual({ outcome: "stored" });
    expect((s.streamError as Error).message).toBe("offline");
    expect(s.pending).toEqual([]);
  });

  it("takes the token of a write answered while the fetch it reads from ran", async () => {
    const c = new FakeClient();
    const withB = { ...board(), position: "p2", blocks: [blockA({ status: "s1", priority: "p2" }, "medium"), ...board().blocks.slice(1)] };
    c.pages = [board(), board(), withB];
    const answers = held(c);
    const s = await session(c);
    const gates = [deferred<void>(), deferred<void>()];
    const real = c.page.bind(c);
    let asked = 0;
    c.page = async () => (await gates[asked++]!.promise, real());
    const a = s.submit(s.page!.actions![0]!, { subject: "B", target: "lane:done" });
    const b = prio(s, "medium");
    answers[0]!.resolve({ outcome: "stored" });
    await until(() => c.submits.length === 2 && asked === 1);
    answers[1]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: { blocks: [blockA({ status: "s1", priority: "p2" }, "medium")] } } });
    await settle();
    gates[0]!.resolve();
    await a;
    // The first fetch was served before B's write: the page shows the old token.
    expect(s.confirmed?.blocks[0]?.v).toEqual({ status: "s1", priority: "p1" });
    const c3 = prio(s, "low");
    await until(() => c.submits.length === 3);
    expect(c.submits[2]?.preconditions).toEqual({ priority: "p2" });
    gates[1]!.resolve();
    await b;
    answers[2]!.resolve({ outcome: "stored", frame: { position: "p3", base: "p2", patch: {} } });
    await c3;
  });

  it("drops queued submits when an any submit has an unknown result", async () => {
    const c = new FakeClient();
    const p = board();
    p.actions!.push({ id: "like", kind: "submit", label: "+1", scope: { level: "block" }, order: "any" });
    c.pages = [p, p];
    const answers = held(c);
    const s = await session(c);
    const queued = prio(s, "medium");
    const waiting = prio(s, "low");
    const like = s.submit(p.actions![2]!, { subject: "B" });
    answers[1]!.reject(new Error("network"));
    await expect(like).rejects.toThrow("network");
    await expect(waiting).rejects.toMatchObject({ reason: "unknown" });
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await queued;
  });

  it("makes no fetch for the outcome of a closed page", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = await session(c);
    const done = prio(s, "low");
    s.close();
    answer.resolve({ outcome: "stored" });
    await done;
    await settle();
    expect(c.fetches).toBe(1);
  });

  it("queues an action with an unknown order value", async () => {
    const c = new FakeClient();
    const p = board();
    p.actions!.push({ id: "odd", kind: "submit", label: "Odd", scope: { level: "block" }, order: 7 as unknown as string });
    c.pages = [p];
    const answers = held(c);
    const s = await session(c);
    void prio(s, "low").catch(() => {});
    void s.submit(p.actions![2]!, { subject: "B" }).catch(() => {});
    await settle();
    expect(c.submits.map((x) => x.action)).toEqual(["prio"]);
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", base: "p1", patch: {} } });
    await until(() => c.submits.length === 2);
  });

  it("gives malformed queue options their defaults", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    held(c);
    const q = new SubmitQueue(c, { limit: Number.NaN, timeout: Number.NaN });
    const s = new PageSession(q, "/board");
    await s.load();
    // One in flight, then the default limit of 100 waiting.
    for (let i = 0; i < 101; i++) void prio(s, String(i)).catch(() => {});
    await expect(prio(s, "x")).rejects.toThrow("full");
    q.close();
  });
});

describe("autosave changes (spec 6.5.4)", () => {
  const detail = (title = "t1", status = "s1"): Page => ({
    halyard: "2.1",
    path: "/t/1",
    title: "Task",
    position: "1",
    blocks: [
      { id: "in:title", type: "halyard.input@1", label: "Title", props: { name: "title", value: "a" } },
      { id: "in:status", type: "halyard.input@1", label: "Status", props: { name: "status", value: "open" } },
    ],
    markup: [{ id: "f", kind: "halyard.form@1", label: "Task", start: "in:title", end: "in:status", v: { title, status } }],
    actions: [{ id: "save", kind: "submit", label: "Save", commit: "change", touches: ["title", "status"], form: "f", scope: { level: "markup", target: "f" } }],
  });
  const formFrame = (title: string, status: string): Frame => ({
    base: "1",
    position: "2",
    patch: { markup: [detail(title, status).markup![0]!] },
  });
  const start = async (c: FakeClient): Promise<PageSession> => {
    c.pages = [detail(), detail()];
    const s = new PageSession(new SubmitQueue(c), "/t/1");
    await s.load();
    return s;
  };

  it("sends only the changed input's precondition", async () => {
    const c = new FakeClient();
    const s = await start(c);
    await s.submit(s.page!.actions![0]!, { subject: "f", values: { status: "done" } });
    expect(c.submits[0]!.preconditions).toEqual({ status: "s1" });
  });

  it("does not drop a queued change of another input when one is refused", async () => {
    const c = new FakeClient();
    const first = deferred<Outcome>();
    c.answer = (x) => (x.values!.title !== undefined ? first.promise : Promise.resolve({ outcome: "stored" }));
    const s = await start(c);
    const a = s.page!.actions![0]!;
    const t = s.submit(a, { subject: "f", values: { title: "b" } });
    const st = s.submit(a, { subject: "f", values: { status: "done" } });
    first.resolve({ outcome: "refused", refused: [{ code: "invalid", path: "/values/title" }] });
    await t;
    await expect(st).resolves.toMatchObject({ outcome: "stored" });
    expect(c.submits.map((x) => Object.keys(x.values!))).toEqual([["title"], ["status"]]);
  });

  it("takes no token for one input from the outcome of another", async () => {
    const c = new FakeClient();
    const first = deferred<Outcome>();
    c.answer = (x) => (x.values!.status !== undefined ? first.promise : Promise.resolve({ outcome: "stored" }));
    const s = await start(c);
    const a = s.page!.actions![0]!;
    const st = s.submit(a, { subject: "f", values: { status: "done" } });
    const t = s.submit(a, { subject: "f", values: { title: "b" } });
    // The status outcome shows another user's title token t9.
    first.resolve({ outcome: "stored", frame: formFrame("t9", "s2") });
    await st;
    await t;
    expect(c.submits[1]!.preconditions).toEqual({ title: "t1" });
  });

  it("takes the newer token from the outcome of an earlier change of the same input", async () => {
    const c = new FakeClient();
    const first = deferred<Outcome>();
    c.answer = (x) => (x.values!.status === "done" ? first.promise : Promise.resolve({ outcome: "stored" }));
    const s = await start(c);
    const a = s.page!.actions![0]!;
    const one = s.submit(a, { subject: "f", values: { status: "done" } });
    const two = s.submit(a, { subject: "f", values: { status: "open" } });
    first.resolve({ outcome: "stored", frame: formFrame("t9", "s2") });
    await one;
    await two;
    expect(c.submits[1]!.preconditions).toEqual({ status: "s2" });
  });

  it("takes the tokens of the read point the draft started on", async () => {
    const c = new FakeClient();
    const s = await start(c);
    const read = s.read()!;
    await s.apply(formFrame("t5", "s5"));
    await s.submit(s.page!.actions![0]!, { subject: "f", values: { title: "b" }, read });
    expect(c.submits[0]!.preconditions).toEqual({ title: "t1" });
  });

  it("shows an overlay, keeps the base, and sends no submit while it is set", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const s = open(c);
    await s.load();
    const base = s.page!;
    const id = base.blocks[0]!.id;
    s.setOverlay((p) => ({ ...p, blocks: p.blocks.map((b) => (b.id === id ? { ...b, label: "edited" } : b)) }));
    expect(s.overlaid).toBe(true);
    expect(s.page!.blocks[0]!.label).toBe("edited");
    expect(s.base!.blocks[0]!.label).not.toBe("edited");
    expect(s.read()!.page.blocks[0]!.label).not.toBe("edited");
    const err = await s.submit(base.actions![1]!, { subject: id, values: { priority: "low" } }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(SubmitDropped);
    expect((err as SubmitDropped).reason).toBe("sandboxed");
    expect(c.submits).toEqual([]);
    s.setOverlay(null);
    expect(s.overlaid).toBe(false);
    expect(s.page).toBe(s.base);
    await s.submit(base.actions![1]!, { subject: id, values: { priority: "low" } });
    expect(c.submits.length).toBe(1);
  });

  it("holds stream frames in order, applies them on flush and release, and never holds gone", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p9" }];
    const s = open(c);
    await s.load();
    expect(s.held).toBeNull();
    await s.hold(true);
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [{ id: "A", type: "entry@1", label: "Alpha 2" }] } });
    await s.apply({ position: "p3", base: "p2", patch: { blocks: [{ id: "A", type: "entry@1", label: "Alpha 3" }] } });
    expect(s.held).toBe(2);
    expect(s.page!.position).toBe("p1");
    await s.flush();
    expect(s.page!.position).toBe("p3");
    expect(titleOf(s.page, "A")).toBe("Alpha 3");
    expect(s.held).toBe(0);
    await s.apply({ position: "p4", base: "p3", patch: { blocks: [{ id: "A", type: "entry@1", label: "Alpha 4" }] } });
    expect(s.held).toBe(1);
    await s.hold(false);
    expect(s.held).toBeNull();
    expect(titleOf(s.page, "A")).toBe("Alpha 4");
    await s.hold(true);
    for (let i = 0; i <= MAX_HELD_FRAMES; i++) await s.apply({ position: `q${i}`, reload: true });
    expect(s.held).toBe(MAX_HELD_FRAMES + 1);
    await s.hold(false);
    expect(c.fetches).toBe(2);
    expect(s.page!.position).toBe("p9");
    await s.hold(true);
    await s.apply({ position: "p10", gone: { code: "forbidden" } });
    expect(s.gone?.code).toBe("forbidden");
  });

  it("fetches again instead of replaying held frames when a fetch installed a newer page meanwhile", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p5" }, { ...board(), position: "p6" }];
    const s = open(c);
    await s.load();
    await s.hold(true);
    await s.apply({ position: "p2", page: { ...board(), position: "p2" } });
    await s.load();
    expect(s.page!.position).toBe("p5");
    await s.hold(false);
    expect(s.page!.position).toBe("p6");
    expect(c.fetches).toBe(3);
  });
});

it("replays shared session journeys", async () => {
  const fixture = JSON.parse(readFileSync(process.env.HALYARD_HISTORIES ?? vectorDir + "/../session-journeys.json", "utf8"));
  expect(fixture.journeys.length).toBeGreaterThan(0);
  for (const journey of fixture.journeys) {
    const client = new FakeClient();
    client.pages = [fixture.page];
    const gate = deferred<Outcome>();
    client.answer = () => gate.promise;
    const s = await session(client);
    const submitted = s.submit(s.page!.actions![0]!, { subject: "A", field: "priority", values: { value: fixture.value } });
    for (const { frame, ...step } of journey) {
      switch (step.event) {
        case "submit": expect(client.submits[0]?.preconditions).toEqual({ priority: "v1" }); break;
        case "stream": await s.apply(frame ?? fixture.stream); break;
        case "answer": gate.resolve(fixture.answer); await submitted; break;
        default: throw new Error("Unknown session event");
      }
      expect({
        event: step.event, position: s.confirmed?.position, confirmed: fieldValue(s.confirmed),
        shown: fieldValue(s.page), pending: s.pending.length, problems: s.problems.map(p => p.code),
      }).toEqual(step);
    }
    expect(client.submits).toHaveLength(1);
    s.close();
  }
});
