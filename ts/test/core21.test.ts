import { describe, expect, it } from "vitest";
import {
  bulkActions,
  HalyardClient,
  PageSession,
  ProblemError,
  relationChoices,
  Resolver,
  SideTracker,
  SubmitQueue,
  UPLOAD_HEADER,
  type Outcome,
  type Page,
  type Submit,
} from "../src/index.js";

const list = (): Page => ({
  halyard: "2.1",
  path: "/list",
  title: "List",
  position: "p1",
  side: "/s/x/_side",
  blocks: [
    { id: "A", type: "entry@1", label: "Alpha", class: "c1" },
    { id: "B", type: "entry@1", class: "c1" },
    { id: "C", type: "entry@1", class: "c2" },
  ],
  actions: [
    { id: "close", kind: "submit", label: "Close", scope: { level: "block" }, many: true, touches: ["status"] },
    { id: "archive", kind: "submit", label: "Archive", scope: { level: "block" } },
  ],
  classes: { c1: { actions: ["close", "archive"] }, c2: { actions: ["archive"] } },
});

describe("bulk actions", () => {
  it("lists the bulk actions every selected block offers", () => {
    const r = new Resolver(list());
    expect(bulkActions(r, ["A", "B"]).map((a) => a.id)).toEqual(["close"]);
    expect(bulkActions(r, ["A", "C"])).toEqual([]);
    expect(bulkActions(r, [])).toEqual([]);
  });

  it("submits subjects without subject or preconditions", async () => {
    const sent: Submit[] = [];
    const page = { ...list(), blocks: list().blocks.map((b) => ({ ...b, v: { status: "s1" } })) };
    const client = {
      page: async (): Promise<Page> => page,
      submit: async (s: Submit): Promise<Outcome> => (sent.push(s), { outcome: "stored", frame: { position: "p1", page } }),
    };
    const s = new PageSession(new SubmitQueue(client), "/list");
    await s.load();
    await s.submit(page.actions![0]!, { subjects: ["A", "B"], subject: "A", field: "x", stack: [{ path: "/list" }] });
    expect(sent[0]).toEqual({ path: "/list", position: "p1", action: "close", subjects: ["A", "B"], stack: [{ path: "/list" }] });
  });
});

describe("relation inputs", () => {
  it("offers the source page's blocks as choices", () => {
    expect(relationChoices(list())).toEqual([
      { value: "A", label: "Alpha" },
      { value: "B", label: "B" },
      { value: "C", label: "C" },
    ]);
  });
});

describe("side pages", () => {
  const client = { page: async (path: string): Promise<Page> => ({ ...list(), path }), submit: async (): Promise<Outcome> => ({ outcome: "stored" }) };
  const shell = { halyard: "2.1", title: "App", nav: [], side: "/_side" };

  it("keeps the side session while the path stays", () => {
    const t = new SideTracker(new SubmitQueue(client));
    const first = t.follow(list(), shell);
    expect(first?.path).toBe("/s/x/_side");
    expect(t.follow({ ...list(), path: "/other" }, shell)).toBe(first);
    expect(t.follow(null, shell)).toBe(first);
    const next = t.follow({ ...list(), side: undefined }, shell);
    expect(next).not.toBe(first);
    expect(next?.path).toBe("/_side");
    expect(t.follow({ ...list(), side: "//evil.example" }, shell)).toBeNull();
    expect(t.path).toBeNull();
  });
});

describe("client", () => {
  it("sends caps with the shell and uploads with the header", async () => {
    const calls: { url: string; init: RequestInit }[] = [];
    const fetch = (async (url: string, init: RequestInit) => {
      calls.push({ url, init });
      if (url.includes("/upload")) {
        if (calls.length > 2) return new Response(JSON.stringify({ code: "invalid" }), { status: 413 });
        return new Response(JSON.stringify({ id: "u1" }), { status: 200 });
      }
      return new Response(JSON.stringify({ halyard: "2.1", title: "T", nav: [], side: "/_side" }), { status: 200 });
    }) as typeof globalThis.fetch;
    const c = new HalyardClient({ base: "http://x/h/", token: "tok", fetch, caps: ["side@1"] });
    expect((await c.shell()).side).toBe("/_side");
    expect(calls[0]!.url).toBe("http://x/h/shell?caps=side%401");
    expect(await c.upload(new Blob(["hi"]), "a.txt")).toBe("u1");
    const up = calls[1]!;
    expect(up.url).toBe("http://x/h/upload");
    const headers = up.init.headers as Record<string, string>;
    expect(headers[UPLOAD_HEADER]).toBe("1");
    expect(headers["Authorization"]).toBe("Bearer tok");
    expect(headers["Content-Type"]).toBeUndefined();
    expect((up.init.body as FormData).get("file")).toBeInstanceOf(Blob);
    await expect(c.upload(new Blob(["x"]))).rejects.toBeInstanceOf(ProblemError);
  });
});
