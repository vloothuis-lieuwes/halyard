import { describe, expect, it } from "vitest";
import {
  bulkActions,
  HalyardClient,
  PageSession,
  ProblemError,
  relationChoices,
  Resolver,
  RegionTracker,
  applyShellFallback,
  capsFallbackShell,
  capsHash,
  Catalog,
  SubmitQueue,
  UPLOAD_HEADER,
  type Outcome,
  type Page,
  type Shell,
  regionsOf,
  type Submit,
} from "../src/index.js";

const list = (): Page => ({
  halyard: "2.1",
  path: "/list",
  title: "List",
  position: "p1",
  regions: [{ id: "nav", type: "x.pane@1", path: "/s/x/_side" }],
  blocks: [
    { id: "A", type: "halyard.entry@1", label: "Alpha", class: "c1" },
    { id: "B", type: "halyard.entry@1", class: "c1" },
    { id: "C", type: "halyard.entry@1", class: "c2" },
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
    expect(bulkActions(r, ["A", "B"]).map((a) => a.action.id)).toEqual(["close"]);
    expect(bulkActions(r, ["A", "C"]).map((a) => [a.action.id, a.subjects])).toEqual([["close", ["A"]]]);
    expect(bulkActions(r, [])).toEqual([]);
  });

  it("submits subjects with subject preconditions, without subject or preconditions", async () => {
    const sent: Submit[] = [];
    const page = { ...list(), blocks: list().blocks.map((b) => ({ ...b, v: { status: "s1" } })) };
    const client = {
      page: async (): Promise<Page> => page,
      submit: async (s: Submit): Promise<Outcome> => (sent.push(s), { outcome: "stored", frame: { position: "p1", page } }),
    };
    const s = new PageSession(new SubmitQueue(client), "/list");
    await s.load();
    await s.submit(page.actions![0]!, { subjects: ["A", "B"], subject: "A", field: "x", stack: [{ path: "/list" }] });
    expect(sent[0]).toEqual({ path: "/list", position: "p1", action: "close", subjects: ["A", "B"], subjectPreconditions: { A: { status: "s1" }, B: { status: "s1" } }, stack: [{ path: "/list" }] });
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

describe("regions", () => {
  const client = { page: async (path: string): Promise<Page> => ({ ...list(), path }), submit: async (): Promise<Outcome> => ({ outcome: "stored" }) };
  const shell = { halyard: "2.1", title: "App", nav: [], regions: [{ id: "nav", type: "x.pane@1", path: "/_side" }] };
  const open = (to: string, region: string) => ({ id: "o", kind: "open" as const, label: "O", scope: { level: "block" as const }, to, region });

  it("keeps a region session while id, type and path stay", () => {
    const t = new RegionTracker(new SubmitQueue(client));
    t.follow(list(), shell);
    const first = t.get("nav")!.session;
    expect(first?.path).toBe("/s/x/_side");
    t.follow({ ...list(), path: "/other" }, shell);
    expect(t.get("nav")!.session).toBe(first);
    t.follow(null, shell);
    expect(t.get("nav")!.session).toBe(first);
    t.follow({ ...list(), regions: undefined }, shell);
    expect(t.get("nav")!.session).not.toBe(first);
    expect(t.get("nav")!.session?.path).toBe("/_side");
    t.follow({ ...list(), regions: [] }, shell);
    expect(t.regions).toEqual([]);
  });

  it("opens, pushes and closes region pages", () => {
    const t = new RegionTracker(new SubmitQueue(client));
    t.follow(list(), shell);
    expect(t.open(open("/e/1", "nav"), null)).toBe(true);
    expect(t.get("nav")!.shown).toBe("/e/1");
    t.open(open("/e/2", "nav"), "nav");
    expect(t.get("nav")!.stack).toEqual(["/e/1", "/e/2"]);
    expect(t.open(open("/e/3", "nowhere"), null)).toBe(false);
    t.closeTop("nav");
    t.closeTop("nav");
    expect(t.get("nav")!.session?.path).toBe("/s/x/_side");
    t.gone("nav");
    expect(t.get("nav")!.session).toBeNull();
  });

  it("keeps a live session for each of 2 shown pages, and moves a session between them", () => {
    const t = new RegionTracker(new SubmitQueue(client), {}, () => 2);
    const flyout = { ...shell, regions: [{ id: "peek", type: "x.pane@1" }] };
    t.follow({ ...list(), regions: undefined }, flyout);
    t.open(open("/tasks", "peek"), null);
    const listSession = t.get("peek")!.session!;
    t.open(open("/e/1", "peek"), "peek");
    expect(t.get("peek")!.older).toMatchObject({ depth: 0, path: "/tasks", session: listSession });
    expect(t.depthOf("peek", listSession)).toBe(0);
    // From the older page, another row replaces the top one.
    t.open(open("/e/2", "peek"), "peek", 0);
    expect(t.get("peek")!.stack).toEqual(["/tasks", "/e/2"]);
    expect(t.get("peek")!.older?.session).toBe(listSession);
    expect(t.inPlace("peek", "/tasks?page=2", 0)).toBe(true);
    expect(t.get("peek")!.stack).toEqual(["/tasks?page=2", "/e/2"]);
    expect(t.inPlace("peek", "/e/9", 0)).toBe(false);
    // A gone older page leaves with the page above it.
    t.gone("peek", t.get("peek")!.older!.session);
    expect(t.get("peek")!.stack).toEqual([]);
    t.open(open("/tasks", "peek"), null);
    t.restart(["peek"]);
    expect(t.get("peek")).toMatchObject({ stack: [], session: null, older: null });
  });

  it("lets a listener that calls gone on close see the new regions, not swap again", () => {
    const t = new RegionTracker(new SubmitQueue(client));
    t.follow(list(), shell);
    const s = t.get("nav")!.session!;
    let calls = 0;
    s.subscribe(() => {
      if (++calls > 5) throw new Error("gone re-entered");
      if (t.get("nav")?.session === s) t.gone("nav");
    });
    t.gone("nav");
    expect(calls).toBe(1);
    expect(t.get("nav")).toMatchObject({ session: null, shown: null, pathGone: true });
  });

  it("drops shell regions outside the caps and falls back", () => {
    const m = { halyardManifest: 1, vocabulary: "x", regions: { "pane@1": { props: {} }, "pane@2": { props: {}, fallback: [{ to: "x.pane@1" }] } } };
    const s = { ...shell, regions: [{ id: "a", type: "x.pane@2" }, { id: "b", type: "x.dock@1" }] };
    const fb = applyShellFallback(new Catalog([m]), ["x.pane@1"], s);
    expect(fb.regions).toEqual([{ id: "a", type: "x.pane@1" }]);
    expect(capsFallbackShell(s, [])).toEqual({ halyard: "2.1", title: "App", nav: [] });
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
      return new Response(JSON.stringify({ halyard: "2.1", title: "T", nav: [], regions: [{ id: "nav", type: "x.pane@1" }] }), { status: 200 });
    }) as typeof globalThis.fetch;
    const c = new HalyardClient({ base: "http://x/h/", token: "tok", fetch, caps: ["x.pane@1"] });
    expect((await c.shell()).regions?.[0]?.id).toBe("nav");
    expect(calls[0]!.url).toBe(`http://x/h/shell?caps=${encodeURIComponent(capsHash(["x.pane@1"]))}`);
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

describe("regionsOf with wrong types (spec 10.2.1)", () => {
  it("drops entries of the wrong type and never throws", () => {
    const shell = { halyard: "2.1", title: "A", nav: [] } as unknown as Shell;
    const bad = (regions: unknown) => regionsOf({ halyard: "2.1", path: "/x", title: "X", position: "1", blocks: [], regions } as unknown as Page, shell);
    expect(bad({})).toEqual([]);
    expect(bad([null, 5, "x", [], { id: 5, type: "x.pane@1" }, { id: "a", type: 5 }, { id: "b", type: "x.pane@1", path: 5 }, { id: "ok", type: "x.pane@1" }]))
      .toEqual([{ id: "ok", type: "x.pane@1" }]);
  });
});
