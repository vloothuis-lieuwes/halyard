import { describe, expect, it } from "vitest";
import {
  clone,
  optimisticMove,
  PageSession,
  ProblemError,
  type Frame,
  type Outcome,
  type Page,
  type Screen,
  type Submit,
} from "../src/index.js";
import { loadVectors } from "./vectors.js";

const board = (): Page => {
  const p = clone(loadVectors().find((f) => f.name === "optimistic")!.cases[0]!.page);
  p.actions = [
    { id: "move", label: "Move", scope: { level: "gesture", gesture: "drop", target: { kind: "section" } }, submit: true, optimistic: "move", touches: ["status"] },
    { id: "prio", label: "Priority", scope: { level: "field", field: "priority" }, submit: true, optimistic: "set", touches: ["priority"] },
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

async function session(c: FakeClient): Promise<PageSession> {
  const s = new PageSession(c, "/board");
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
    const s = new PageSession(c, "/board");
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
    await expect(s.submit({ id: "open", label: "Open", scope: { level: "block" }, to: "/x" })).rejects.toThrow();
  });

  it("keeps several submits pending and applies each outcome to the confirmed page", async () => {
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
    const first = s.submit(move!, { subject: "A", target: "lane:done" });
    const second = s.submit(prio!, { subject: "A", field: "priority", values: { value: "low" } });
    expect(s.pending.map((x) => x.action)).toEqual(["move", "prio"]);
    expect(fieldValue({ ...s.page!, blocks: s.page!.blocks.filter((b) => b.id === "A") })).toBe("low");
    expect(s.page?.markup?.find((m) => m.id === "lane:done")?.end).toBe("A");
    answers[1]!.resolve({ outcome: "refused", refused: [{ code: "stale" }] });
    await second;
    expect(s.pending.map((x) => x.action)).toEqual(["move"]);
    expect(s.page?.markup?.find((m) => m.id === "lane:done")?.end).toBe("A");
    expect(s.page?.blocks.find((b) => b.id === "A")?.props?.["fields"]).toEqual(board().blocks[0]!.props!["fields"]);
    const server = { ...optimisticMove(board(), "A", "lane:done"), position: "p2" };
    answers[0]!.resolve({ outcome: "stored", frame: { position: "p2", page: server } });
    await first;
    expect(s.pending).toEqual([]);
    expect(s.page).toEqual(server);
    expect(s.problems).toEqual([{ code: "stale" }]);
  });

  it("uses vocabulary optimistic kinds", async () => {
    const c = new FakeClient();
    const p = board();
    p.actions!.push({ id: "retitle", label: "Retitle", scope: { level: "block" }, submit: true, optimistic: "title" });
    c.pages = [p];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = new PageSession(c, "/board", {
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
    const s = new PageSession(c, "/board", { backoff: (n) => (waits.push(n), 0) });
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
    const s = new PageSession(c, "/board", { backoff: (n) => (waits.push(n), 0) });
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

  it("applies frames in order while a reload is in flight", async () => {
    const c = new FakeClient();
    c.pages = [board(), { ...board(), position: "p5" }];
    const s = await session(c);
    const reload = s.apply({ position: "p5", reload: true });
    const patch = s.apply({ position: "p6", base: "p5", patch: { blocks: [{ id: "C", type: "entry@1", label: "C6" }] } });
    await Promise.all([reload, patch]);
    expect(s.page?.position).toBe("p6");
    expect(titleOf(s.page, "C")).toBe("C6");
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
      const s = new PageSession(c, "/board", { submitTimeout: 10 });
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

    it("gives up when the caller's signal aborts and passes it to the client", async () => {
      const c = new FakeClient();
      c.pages = [board(), { ...board(), position: "p5" }];
      let seen: AbortSignal | undefined;
      c.submit = (_s: Submit, signal?: AbortSignal) => ((seen = signal), new Promise<Outcome>(() => {}));
      const s = new PageSession(c, "/board", { submitTimeout: 0 });
      await s.load();
      const ctl = new AbortController();
      const done = move(s, ctl.signal);
      expect(seen?.aborted).toBe(false);
      ctl.abort(new Error("cancelled"));
      await expect(done).rejects.toThrow("cancelled");
      expect(seen?.aborted).toBe(true);
      expect(s.pending).toHaveLength(0);
      await until(() => s.page?.position === "p5");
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
      const s = new PageSession(c, "/board", { submitTimeout: 10 });
      await s.load();
      c.page = async () => {
        throw new Error("offline");
      };
      await expect(move(s)).rejects.toMatchObject({ name: "TimeoutError" });
      await until(() => s.streamError instanceof Error);
      expect((s.streamError as Error).message).toBe("offline");
    });

    it("is given up on close without a refetch, and the session submits again", async () => {
      const c = new FakeClient();
      c.pages = [board(), { ...board(), position: "p5" }];
      hang(c);
      const s = await session(c);
      const done = move(s);
      s.close();
      await expect(done).rejects.toThrow("closed");
      expect(s.pending).toHaveLength(0);
      expect(s.page).toEqual(board());
      await new Promise((r) => setTimeout(r, 5));
      expect(c.fetches).toBe(1);
      c.answer = async () => ({ outcome: "stored", frame: { position: "p6", base: "p1", patch: {} } });
      await expect(move(s)).resolves.toMatchObject({ outcome: "stored" });
    });

    it("ignores an outcome that arrives after the timeout", async () => {
      const c = new FakeClient();
      c.pages = [board(), board()];
      const answer = deferred<Outcome>();
      c.answer = () => answer.promise;
      const s = new PageSession(c, "/board", { submitTimeout: 10 });
      await s.load();
      await expect(move(s)).rejects.toMatchObject({ name: "TimeoutError" });
      await until(() => c.fetches === 2);
      answer.resolve({ outcome: "refused", refused: [{ code: "stale" }] });
      await new Promise((r) => setTimeout(r, 5));
      expect(s.problems).toEqual([]);
    });
  });
});
