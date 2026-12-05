import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HalyardClient, HOLD_MS, PageSession, Prefetcher, ProblemError, SubmitQueue, type Page } from "../src/index.js";

const page: Page = { halyard: "2.1", path: "/a", title: "A", position: "p1", blocks: [] };

class Fake {
  asked: { path: string; resolve: (p: Page) => void; reject: (e: unknown) => void }[] = [];
  private ask(path: string): Promise<Page> {
    return new Promise((resolve, reject) => this.asked.push({ path, resolve, reject }));
  }
  /** Ignores the signal, so a cancelled request still answers late. */
  prefetch = (path: string): Promise<Page> => this.ask(path);
  page = (path: string): Promise<Page> => this.ask(path);
  submit = async () => ({ outcome: "stored" as const });
  stream = async () => "static" as const;
}

const flush = () => vi.advanceTimersByTimeAsync(0);

describe("prefetch (spec 10.3)", () => {
  let c: Fake;
  let q: SubmitQueue;
  let p: Prefetcher;
  beforeEach(() => {
    vi.useFakeTimers();
    c = new Fake();
    q = new SubmitQueue(c);
    p = new Prefetcher(q, c);
  });
  afterEach(() => vi.useRealTimers());

  const fetched = async () => {
    p.prefetch("/a");
    c.asked.at(-1)!.resolve(page);
    await flush();
  };

  it("holds a page once, for 30 s from when it was asked", async () => {
    await fetched();
    expect(p.take("/a")).toEqual(page);
    expect(p.take("/a")).toBeNull();
    p.prefetch("/a");
    await vi.advanceTimersByTimeAsync(HOLD_MS - 1000);
    c.asked.at(-1)!.resolve(page);
    await vi.advanceTimersByTimeAsync(1000);
    expect(p.take("/a")).toBeNull();
  });

  it("drops on invalidation and discards late answers", async () => {
    await fetched();
    q.invalidate();
    expect(p.take("/a")).toBeNull();
    p.prefetch("/a");
    p.drop();
    c.asked.at(-1)!.resolve(page);
    await flush();
    expect(p.take("/a")).toBeNull();
  });

  it("drops when a submit is sent and again at its outcome", async () => {
    let answer!: () => void;
    c.submit = () => new Promise((r) => (answer = () => r({ outcome: "stored" })));
    await fetched();
    const e = q.add({ submit: { path: "/a", position: "p1", action: "x" }, touches: [], queued: true, key: "k", readSeq: 0 });
    expect(p.take("/a")).toBeNull();
    await fetched();
    answer();
    await e.result;
    expect(p.take("/a")).toBeNull();
  });

  it("limits requests in flight and backs off", async () => {
    for (const path of ["/a", "/b", "/c"]) p.prefetch(path);
    expect(c.asked.map((a) => a.path)).toEqual(["/a", "/b"]);
    c.asked[0]!.reject(new ProblemError(429, { code: "unavailable" }, 60_000));
    c.asked[1]!.resolve(page);
    await flush();
    await vi.advanceTimersByTimeAsync(59_000);
    p.prefetch("/a");
    expect(c.asked).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1000);
    p.prefetch("/a");
    expect(c.asked).toHaveLength(3);
    p.prefetch("//evil");
    expect(c.asked).toHaveLength(3);
  });

  it("takes no submit on a held page and replaces it by the fetched one", async () => {
    const s = new PageSession(q, "/a");
    expect(s.hold(page)).toBe(true);
    expect(s.page).toBe(page);
    expect(s.confirmed).toBeNull();
    await expect(s.submit({ id: "x", kind: "submit", label: "X", scope: { level: "page" } })).rejects.toThrow("no page");
    const done = s.load();
    await flush();
    c.asked.at(-1)!.resolve({ ...page, position: "p2" });
    await done;
    expect(s.held).toBeNull();
    expect(s.page!.position).toBe("p2");
  });

  it.each([401, 403, 404, 410])("removes the held page on %i", async (status) => {
    const s = new PageSession(q, "/a");
    s.hold(page);
    const done = s.load();
    await flush();
    c.asked.at(-1)!.reject(new ProblemError(status, { code: "forbidden" }));
    await expect(done).rejects.toThrow();
    expect(s.page).toBeNull();
    expect(!!s.gone).toBe(status !== 401);
  });

  it("marks the held page stale on another failure and on a timeout, and recovers", async () => {
    vi.useRealTimers();
    const tick = () => new Promise((r) => setTimeout(r, 0));
    const s = new PageSession(q, "/a", { holdTimeout: 20 });
    s.hold(page);
    await expect(s.load()).rejects.toThrow();
    expect(s.stale).toBe(true);
    expect(s.page).toBe(page);
    const retry = s.load();
    await tick();
    c.asked.at(-1)!.resolve(page);
    await retry;
    expect(s.stale).toBe(false);
    expect(s.held).toBeNull();
  });

  it("marks the request and drops on a 401 or a new token", async () => {
    let token = "a";
    let status = 200;
    const urls: string[] = [];
    const client = new HalyardClient({
      base: "https://x.test",
      token: () => token,
      fetch: async (u) => {
        urls.push(String(u));
        return new Response(JSON.stringify(page), { status, headers: { "Retry-After": "7" } });
      },
    });
    let changes = 0;
    client.onAccessChange(() => changes++);
    await client.prefetch("/a");
    expect(urls[0]).toContain("prefetch=1");
    token = "b";
    await client.page("/a");
    expect(changes).toBe(1);
    status = 401;
    await expect(client.page("/a")).rejects.toMatchObject({ retryAfter: 7000 });
    expect(changes).toBe(2);
  });
});
