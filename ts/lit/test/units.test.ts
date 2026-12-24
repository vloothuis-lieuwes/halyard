import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { baseline, EDIT_CAP, NAV_CAP, type FormInput, type Manifest } from "@sourcehaven/halyard";
import { ancestors, boundedFetch, checkBase, dispositionName, downloadURL, hashFor, sanitizeName, MAX_BODY, Navigator, pathFromHash, checkInputs, Renderers, TooLarge } from "../src/index.js";

const tasks: Manifest = {
  halyardManifest: 1,
  vocabulary: "tasks",
  blocks: { "task@1": { props: { status: { type: "string", role: "core" } } } },
  lenses: { "board@1": {} },
};

describe("checkBase", () => {
  it("accepts https and loopback http", () => {
    expect(checkBase("https://example.test/halyard/")).toBe("https://example.test/halyard");
    expect(checkBase("http://127.0.0.1:7730/halyard")).toBe("http://127.0.0.1:7730/halyard");
    expect(checkBase("http://[::1]/h")).toBe("http://[::1]/h");
    expect(checkBase("/halyard", false, "http://localhost:5173/app")).toBe("http://localhost:5173/halyard");
  });

  it("refuses plain http elsewhere and other schemes", () => {
    expect(() => checkBase("http://example.test/h")).toThrow();
    expect(() => checkBase("javascript:alert(1)")).toThrow();
    expect(() => checkBase("/h", false, "http://example.test/")).toThrow();
    expect(checkBase("http://example.test/h", true)).toBe("http://example.test/h");
  });
});

describe("boundedFetch", () => {
  const respond = (body: BodyInit | null, init: ResponseInit = {}): typeof fetch => vi.fn(async () => new Response(body, init));

  it("follows no redirect, and sends no cookies unless the app passes its own fetch", async () => {
    const global = respond("{}");
    vi.stubGlobal("fetch", global);
    await boundedFetch()("https://x.test/a");
    expect(vi.mocked(global).mock.calls[0]![1]).toMatchObject({ redirect: "error", credentials: "omit" });
    vi.unstubAllGlobals();
    const inner = respond("{}");
    await boundedFetch(inner)("https://x.test/a", { credentials: "same-origin" });
    expect(vi.mocked(inner).mock.calls[0]![1]).toMatchObject({ redirect: "error", credentials: "same-origin" });
  });

  it("passes a 204 through", async () => {
    const res = await boundedFetch(respond(null, { status: 204 }))("https://x.test/a");
    expect(res.status).toBe(204);
  });

  it("fails a body over the limit", async () => {
    const big = new Uint8Array(MAX_BODY + 1);
    await expect(boundedFetch(respond(big, { headers: { "Content-Length": String(big.length) } }))("https://x.test/a")).rejects.toThrow(TooLarge);
    const res = await boundedFetch(respond(new Blob([big]).stream()))("https://x.test/a");
    await expect(res.text()).rejects.toThrow(/too large/);
  });

  it("limits each stream event, not the whole stream", async () => {
    const event = "data: " + "x".repeat(1000) + "\n\n";
    const many = event.repeat(Math.ceil(MAX_BODY / event.length) + 10);
    const ok = await boundedFetch(respond(many, { headers: { "Content-Type": "text/event-stream" } }))("https://x.test/s");
    expect((await ok.text()).length).toBe(many.length);
    const one = "data: " + "x".repeat(MAX_BODY + 1) + "\r\n\r\n";
    const bad = await boundedFetch(respond(one, { headers: { "Content-Type": "text/event-stream" } }))("https://x.test/s");
    await expect(bad.text()).rejects.toThrow(/too large/);
  });
});

describe("Renderers", () => {
  it("claims the registered types, edit@1 and nav@1", () => {
    const r = new Renderers().vocabulary(tasks);
    expect(r.caps).toEqual([EDIT_CAP, NAV_CAP]);
    r.block("tasks.task@1", (p) => ({ value: p, problems: [], ok: true }), () => "x");
    expect(r.caps).toEqual(["tasks.task@1", EDIT_CAP, NAV_CAP]);
    expect(r.draws("block", "tasks.task@1")).toBe(true);
    r.remove("tasks.task@1");
    expect(r.caps).toEqual([EDIT_CAP, NAV_CAP]);
    expect(r.draws("block", "halyard.entry@1")).toBe(true);
  });

  it("claims a placed kind once, removes it, and refuses form and section", () => {
    const ok = (p: unknown) => ({ value: p, problems: [], ok: true as const });
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "lay", markup: { "grid@1": {} } });
    r.markup("lay.grid@1", ok).place("lay.grid@1", ok, () => ({}));
    expect(r.caps).toEqual(["lay.grid@1", EDIT_CAP, NAV_CAP]);
    expect(r.draws("markup", "lay.grid@1")).toBe(true);
    r.remove("lay.grid@1");
    expect(r.caps).toEqual([EDIT_CAP, NAV_CAP]);
    r.place("lay.grid@1", ok, () => ({}));
    expect(r.draws("markup", "lay.grid@1")).toBe(true);
    expect(() => r.place("halyard.form@1", ok, () => ({}))).toThrow(/no placement/);
    expect(() => r.place("halyard.section@1", ok, () => ({}))).toThrow(/no placement/);
  });

  it("refuses a type of no added vocabulary or of another kind", () => {
    const r = new Renderers();
    expect(() => r.block("tasks.task@1", baseline.decodeEntryV1, () => "x")).toThrow();
    r.vocabulary(tasks);
    expect(() => r.markup("tasks.task@1", baseline.decodeSectionV1)).toThrow();
  });

  it("registers vocabulary objects and checks them", () => {
    const ok = (p: unknown) => ({ value: p, problems: [], ok: true });
    const tasksVocab = { manifest: tasks, renderers: (r: Renderers) => void r.block("tasks.task@1", ok, () => "x"), stylesheet: ".task{}" };
    const r = new Renderers({ vocabularies: [tasksVocab] });
    expect(r.caps).toEqual(["tasks.task@1", EDIT_CAP, NAV_CAP]);
    expect(r.stylesheets.get("tasks")).toBe(".task{}");
    expect(() => new Renderers({ vocabularies: [tasksVocab, tasksVocab] })).toThrow(/twice/);
    expect(() => new Renderers({ vocabularies: [{ manifest: { halyardManifest: 1, vocabulary: "halyard" } }] })).toThrow(/halyard/);
    const extra: Manifest = { halyardManifest: 1, vocabulary: "extra", requires: ["tasks"], blocks: { "x@1": {} } };
    expect(() => new Renderers({ vocabularies: [{ manifest: extra }] })).toThrow(/not in the set/);
    expect(new Renderers({ vocabularies: [{ manifest: extra }, tasksVocab] }).catalog.kind("extra.x@1")).toBe("block");
    // A vocabulary may draw only types of its own manifest.
    const thief = { manifest: extra, renderers: (r: Renderers) => void r.block("tasks.task@1", ok, () => "stolen") };
    expect(() => new Renderers({ vocabularies: [tasksVocab, thief] })).toThrow(/own manifest/);
    const baselineThief = { manifest: tasks, renderers: (r: Renderers) => void r.block("halyard.entry@1", ok, () => "stolen") };
    expect(() => new Renderers({ vocabularies: [baselineThief] })).toThrow();
  });
});

describe("hash paths", () => {
  it("round-trips paths", () => {
    for (const p of ["/board", "/a b/%2F?q=1&x=#y", "/ünï"]) expect(pathFromHash(hashFor(p))).toBe(p);
  });

  it("refuses what the client may not follow", () => {
    for (const h of ["", "#", "#board", "#//evil.test", "#/\\evil", "#/%0Ax", "#/%E0%A4%A"]) expect(pathFromHash(h)).toBeNull();
  });
});

describe("Navigator", () => {
  beforeEach(() => history.replaceState(null, "", "/#/board"));
  afterEach(() => vi.restoreAllMocks());

  it("starts at the fragment and pushes drills", () => {
    const n = new Navigator("hash");
    n.start("/home");
    expect(n.stack.map((e) => e.path)).toEqual(["/board"]);
    const push = vi.spyOn(history, "pushState");
    expect(n.apply({ to: "/task/1" })).toBe(true);
    expect(push).toHaveBeenCalledTimes(1);
    expect(location.hash).toBe("#/task/1");
    expect(n.apply({ to: "/task/1" })).toBe("reload");
    expect(n.stack).toHaveLength(2);
    n.stop();
  });

  it("replaces history on dismiss and replace, and keeps screens it does not change", () => {
    const n = new Navigator("hash");
    n.start("/home");
    const bottom = n.stack[0]!.key;
    n.apply({ to: "/new", intent: "task" });
    expect(n.current!.intent).toBe("task");
    const push = vi.spyOn(history, "pushState");
    const replace = vi.spyOn(history, "replaceState");
    n.apply({ to: "/task/9", intent: "replace" });
    expect(n.stack.map((e) => [e.path, e.intent])).toEqual([["/board", undefined], ["/task/9", "task"]]);
    n.apply({ dismiss: true });
    expect(push).not.toHaveBeenCalled();
    expect(replace).toHaveBeenCalledTimes(2);
    expect(n.stack.map((e) => e.key)).toEqual([bottom]);
    n.stop();
  });

  it("goes back in history only to the stack it came from", () => {
    const n = new Navigator("hash");
    n.start("/home");
    n.apply({ to: "/a" });
    const back = vi.spyOn(history, "back").mockImplementation(() => {});
    n.back();
    n.back();
    expect(back).toHaveBeenCalledTimes(1);
    window.dispatchEvent(new PopStateEvent("popstate", { state: history.state }));
    n.apply({ to: "/b", intent: "replace" });
    n.back();
    expect(back).toHaveBeenCalledTimes(2);
    n.reset("/x");
    n.apply({ to: "/y" });
    n.dismissEntry(n.current!.key);
    expect(n.stack.map((e) => e.path)).toEqual(["/x"]);
    n.stop();
  });

  it("never brings back a dismissed screen through history", () => {
    const n = new Navigator("hash");
    n.start("/home");
    n.apply({ to: "/t", intent: "task" });
    const withTask = history.state;
    n.apply({ to: "/c" });
    const withC = history.state;
    n.apply({ dismiss: true, until: "/board" });
    expect(n.stack.map((e) => e.path)).toEqual(["/board"]);
    const replace = vi.spyOn(history, "replaceState");
    window.dispatchEvent(new PopStateEvent("popstate", { state: withC }));
    expect(n.stack.map((e) => e.path)).toEqual(["/board"]);
    expect(replace).toHaveBeenCalled();
    window.dispatchEvent(new PopStateEvent("popstate", { state: withTask }));
    expect(n.stack.map((e) => e.path)).toEqual(["/board"]);
    n.stop();
  });

  it("skips the second entry a dismiss leaves with the same stack when going back, not when going forward", () => {
    history.replaceState(null, "", "/");
    const n = new Navigator("hash");
    n.start("/home");
    const home = history.state;
    n.apply({ to: "/start" });
    const start = history.state;
    n.apply({ to: "/test" });
    n.apply({ dismiss: true, until: "/start" });
    const twin = history.state;
    const back = vi.spyOn(history, "back").mockImplementation(() => {});
    const pop = (state: unknown): boolean => window.dispatchEvent(new PopStateEvent("popstate", { state }));
    pop(start);
    expect(back).toHaveBeenCalledTimes(1);
    pop(home);
    expect(n.stack.map((e) => e.path)).toEqual(["/home"]);
    pop(start);
    pop(twin);
    expect(n.stack.map((e) => e.path)).toEqual(["/home", "/start"]);
    expect(back).toHaveBeenCalledTimes(1);
    n.stop();
  });

  it("marks screens that come back from history as restored", () => {
    const n = new Navigator("hash");
    n.start("/home");
    n.apply({ to: "/a" });
    const seen: boolean[] = [];
    n.subscribe(() => seen.push(n.restored));
    window.dispatchEvent(new PopStateEvent("popstate", { state: history.state }));
    n.apply({ to: "/b" });
    expect(seen).toEqual([true, false]);
    n.stop();
  });

  it("restores the stack from the history state", () => {
    const n = new Navigator("hash");
    n.start("/home");
    n.apply({ to: "/a", intent: "task" });
    const keys = n.stack.map((e) => e.key);
    n.stop();
    const m = new Navigator("hash");
    m.start("/home");
    expect(m.stack.map((e) => e.key)).toEqual(keys);
    expect(m.current!.intent).toBe("task");
    m.stop();
  });

  it("refuses paths it may not follow and leaves the stack", () => {
    const n = new Navigator("memory");
    n.start("/home");
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    expect(n.apply({ to: "//evil.test" })).toBe(false);
    expect(n.apply({ dismiss: true, until: "/\tx" })).toBe(false);
    expect(n.stack.map((e) => e.path)).toEqual(["/home"]);
    expect(warn).toHaveBeenCalled();
  });

  it("dismisses to until and falls back to home", () => {
    const n = new Navigator("memory");
    n.start("/home");
    n.apply({ to: "/a" });
    n.apply({ to: "/b" });
    n.apply({ to: "/c" });
    n.apply({ dismiss: true, until: "/a" });
    expect(n.stack.map((e) => e.path)).toEqual(["/home", "/a"]);
    n.apply({ dismiss: true });
    n.apply({ dismiss: true });
    expect(n.stack.map((e) => e.path)).toEqual(["/home"]);
  });
});

describe("checkInputs", () => {
  const input = (name: string, props: Record<string, unknown>): FormInput => ({
    block: { id: `in:${name}`, type: "halyard.input@1", label: name },
    props: baseline.decodeInputV1({ name, ...props }).value,
  });

  it("checks hints, lengths in code points", () => {
    const inputs = [
      input("n", { input: "number", min: "1", max: "9", step: "2" }),
      input("t", { maxLength: 2 }),
      input("u", { maxLength: 2, pattern: "(a+)+$" }),
      input("r", { required: true }),
      input("ok", { input: "number", min: "x" }),
      input("ro", { required: true, readonly: true }),
    ];
    const typed: Record<string, unknown> = { n: "4", t: "abc", u: "😀😀", r: "  ", ok: "-3" };
    const errors = checkInputs(inputs, (i) => typed[i.props.name] ?? "");
    expect(Object.keys(errors).sort()).toEqual(["in:n", "in:r", "in:t"]);
  });

  it("checks length hints on app types", () => {
    const inputs = [input("a", { input: "acme.code", maxLength: 2 })];
    expect(Object.keys(checkInputs(inputs, () => "abc"))).toEqual(["in:a"]);
    expect(checkInputs(inputs, () => "")).toEqual({});
  });

  it("asks for at least one choice of a required multichoice", () => {
    const inputs = [input("m", { input: "multichoice", required: true })];
    expect(checkInputs(inputs, () => [""])).toEqual({ "in:m": "Choose at least one." });
    expect(checkInputs(inputs, () => ["a"])).toEqual({});
  });

  it("refuses a date that is not a real YYYY-MM-DD, as a replacing control may hold", () => {
    const inputs = [input("d", { input: "date" }), input("r", { input: "date", required: true })];
    expect(checkInputs(inputs, () => "")).toEqual({ "in:r": "Fill this in." });
    expect(checkInputs(inputs, () => "2024-02-29")).toEqual({});
    for (const v of ["31-02-2026", "2026-02-30", "2026-2-3", " 2026-01-01", "2026-01-01x", "x".repeat(10_000)])
      expect(checkInputs(inputs, () => v), v).toEqual({ "in:d": "Enter a valid date.", "in:r": "Enter a valid date." });
  });
});

describe("downloads", () => {
  it("stay on the base", () => {
    const root = "https://h.test/halyard";
    expect(downloadURL(root, "/files/a")).toBe("https://h.test/halyard/files/a");
    for (const p of ["/../x", "/%2e%2e/x", "/a/%2E/b", "/a/./b", "/a\\b", "/a%5cb", "/..%2f..%2Fx", "/a%2f%2e%2e/x", "//evil.test/x", "x", "/a\u0000"]) expect(downloadURL(root, p), p).toBeNull();
    expect(downloadURL("https://H.TEST/halyard", "/f")).toBe("https://h.test/halyard/f");
  });

  it("clean the file name", () => {
    expect(dispositionName('attachment; filename="../a\u0007b.txt"')).toBe(".._a_b.txt");
    expect(dispositionName("attachment; filename*=UTF-8''r%C3%A9sum%C3%A9%E2%80%AE.txt; filename=\"x\"")).toBe("r\u00e9sum\u00e9_.txt");
    expect(sanitizeName("a\u2028b\u202ec/d\\e")).toBe("a_b_c_d_e");
    const long = "\u{1F600}".repeat(250);
    expect(Array.from(sanitizeName(long))).toHaveLength(200);
    expect(sanitizeName(long).endsWith("\u{1F600}")).toBe(true);
  });
});

describe("keys", () => {
  it("find the parents of deep markup in linear time", () => {
    const n = 60_000;
    const markup = Array.from({ length: n }, (_, i) => ({ id: `m${i}`, ...(i ? { parent: `m${i - 1}` } : {}) }));
    const t0 = performance.now();
    const out = ancestors(markup, `m${n - 1}`);
    expect(out).toHaveLength(n);
    expect(performance.now() - t0).toBeLessThan(500);
  });
});
