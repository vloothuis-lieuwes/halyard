import { describe, expect, it } from "vitest";
import { clone, optimisticMove, PageSession, type Frame, type Outcome, type Page, type Submit } from "../src/index.js";
import { loadVectors } from "./vectors.js";

const board = (): Page => {
  const p = clone(loadVectors().find((f) => f.name === "optimistic")!.cases[0]!.page);
  p.actions = [
    { id: "move", label: "Move", scope: { level: "gesture", gesture: "drop", target: { kind: "lane" } }, submit: true, optimistic: "move", touches: ["status"] },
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
  seen: Page | null = null;

  async page(): Promise<Page> {
    this.fetches++;
    return clone(this.pages[Math.min(this.fetches, this.pages.length) - 1]!);
  }

  submit(s: Submit): Promise<Outcome> {
    this.submits.push(s);
    return this.answer(s);
  }

  async stream(_path: string, _position: string, onFrame: (f: Frame) => void | Promise<void>): Promise<void> {
    for (const f of this.frames) await onFrame(f);
  }
}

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

const titleOf = (p: Page | null, id: string): unknown => p?.blocks.find((b) => b.id === id)?.props?.["title"];
const fieldValue = (p: Page | null): unknown =>
  (p?.blocks[0]?.props?.["fields"] as { value: string }[] | undefined)?.[0]?.value;

describe("PageSession", () => {
  it("applies patch frames and refetches on reload", async () => {
    const c = new FakeClient();
    const second = { ...board(), position: "p7" };
    c.pages = [board(), second];
    c.frames = [
      { position: "p2", base: "p1", patch: { blocks: [{ id: "A", type: "card", props: { title: "Alpha 2" } }] } },
      { position: "p3", reload: true },
    ];
    const s = new PageSession(c, "/board");
    const seen: string[] = [];
    s.subscribe((x) => seen.push(x.page!.position));
    await s.watch();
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
    expect(s.base).toEqual(server);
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
      frame: { position: "p2", base: "p1", patch: { blocks: [{ id: "B", type: "card", props: { title: "Beta 2" } }] } },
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

  it("keeps stream frames that arrive while a submit is pending", async () => {
    const c = new FakeClient();
    c.pages = [board()];
    const answer = deferred<Outcome>();
    c.answer = () => answer.promise;
    const s = await session(c);
    const done = s.submit(s.page!.actions![1]!, { subject: "A", field: "priority", values: { value: "low" } });
    await s.apply({ position: "p2", base: "p1", patch: { blocks: [{ id: "C", type: "card", props: { title: "Gamma 2" } }] } });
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
});
