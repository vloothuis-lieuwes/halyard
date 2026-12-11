import { describe, expect, it } from "vitest";
import {
  baseline,
  Catalog,
  decodeProps,
  filterActionKinds,
  formatCaps,
  optimistic,
  PageSession,
  SubmitQueue,
  parseCaps,
  Resolver,
  parseTypeName,
  isCoreWord,
  capsHash,
  type Page,
} from "../src/index.js";
import { decodeCardV1, decodeGlowV1, decorations, encodeCardV1, manifest as demo, names } from "./demo.gen.js";

describe("type names", () => {
  it("accepts only vocab.name@major", () => {
    expect(parseTypeName("halyard-ui.card@2")).toEqual({ vocab: "halyard-ui", name: "card", major: 2 });
    for (const bad of ["card", "card@1", "ui.card", "a.b.c@1", ".x@1", "x.@1", "x.y@", "x.y@01", "X.y@1", "x.y@1@2"]) {
      expect(parseTypeName(bad), bad).toBeNull();
    }
    expect(isCoreWord("open")).toBe(true);
    expect(isCoreWord("demo.open@1")).toBe(false);
  });
});

describe("caps", () => {
  it("formats and parses", () => {
    expect(formatCaps([...names, "demo.card@1"])).toBe("demo.board@1,demo.card@1,demo.depends@1,demo.edge@1,demo.glow@1,demo.lane@1");
    expect(parseCaps("demo.card@1,halyard.entry@1,nav@1,later@1")).toEqual(["demo.card@1", "halyard.entry@1", "nav@1"]);
    expect(parseCaps("card,entry@1")).toBeNull();
    expect(parseCaps("a,,b")).toBeNull();
  });

  it("hashes like the spec", () => {
    expect(capsHash([])).toBe("h:47DEQpj8HBSa-_TImW-5JA");
    expect(capsHash(["ui.card@1"])).toBe("h:u3ejseM92G0bjY33c6m8bQ");
    const long = Array.from({ length: 300 }, (_, i) => `v.t${i}@1`);
    expect(capsHash(long)).toMatch(/^h:[A-Za-z0-9_-]{22}$/);
  });
});

describe("catalog", () => {
  const cat = new Catalog([demo]);

  it("lists the baseline first", () => {
    expect(cat.types()[0]).toEqual({ kind: "block", name: "halyard.entry@1" });
    expect(cat.caps()).toEqual([...names]);
    expect(cat.kind("demo.card@1")).toBe("block");
    expect(cat.kind("card@1")).toBeNull();
    expect(new Catalog([baseline.manifest, demo]).manifests).toHaveLength(2);
  });

  it("orders manifests by vocabulary", () => {
    const z = { halyardManifest: 1, vocabulary: "zz" };
    const a = { halyardManifest: 1, vocabulary: "aa" };
    expect(new Catalog([z, demo, a]).manifests.map((m) => m.vocabulary)).toEqual(["halyard", "aa", "demo", "zz"]);
  });

  it("rejects a vocabulary given twice or named halyard", () => {
    expect(() => new Catalog([demo, demo])).toThrow(/twice/);
    expect(() => new Catalog([{ halyardManifest: 1, vocabulary: "halyard" }])).toThrow(/halyard/);
  });

  it("checks requires and references", () => {
    const ext = (extra: object) => ({ halyardManifest: 1, vocabulary: "ext", ...extra });
    const lens = { lenses: { "l@1": { blocks: ["demo.card@1"] } } };
    expect(() => new Catalog([demo, ext(lens)])).toThrow(/requires/);
    expect(new Catalog([demo, ext({ ...lens, requires: ["demo"] })]).kind("ext.l@1")).toBe("lens");
    expect(() => new Catalog([ext({ ...lens, requires: ["demo"] })])).toThrow(/not in the set/);
    expect(() => new Catalog([demo, ext({ lenses: { "l@1": { blocks: ["card@1"] } } })])).toThrow(/full type name/);
    expect(() => new Catalog([ext({ requires: ["halyard"] })])).toThrow(/not allowed/);
    const a = { halyardManifest: 1, vocabulary: "a", requires: ["b"] };
    const b2 = { halyardManifest: 1, vocabulary: "b", requires: ["a"] };
    expect(() => new Catalog([a, b2])).toThrow(/cycle/);
    const span = { blocks: { "x@1": { props: { s: { type: "demo.span", role: "core" } } } } };
    expect(() => new Catalog([demo, ext(span)])).toThrow(/requires/);
    const c = new Catalog([demo, ext({ ...span, requires: ["demo"] })]);
    expect(c.decode("block", "ext.x@1", { s: { start: "a" } })).toMatchObject({ ok: true, value: { s: { start: "a", end: "" } } });
    expect(new Catalog([ext({ decorations: { "d@1": { appliesTo: ["other.thing@1"] } } })]).kind("ext.d@1")).toBe("decoration");
  });

  it("qualifies prop types", () => {
    expect(cat.propTypes("demo.card@1")).toMatchObject({ facts: "list<halyard.field>", span: "demo.span", count: "integer" });
    expect(cat.propTypes("demo.depends@1")).toBeNull();
    expect(cat.decode("link", "demo.card@1", {})).toBeNull();
  });
});

describe("generated code", () => {
  it("decodes tolerantly and encodes every member", () => {
    const r = decodeCardV1({ owner: "ann", tone: "loud", count: 1.5, facts: [{ label: "P", value: "1" }, { value: "x" }] });
    expect(r.ok).toBe(true);
    expect(r.problems.map((p) => `${p.path} ${p.code}`)).toEqual(["/count type", "/facts/1/label missing", "/tone value"]);
    expect(r.value.tone).toBe("neutral");
    expect(r.value.facts).toEqual([{ currency: "", field: "", kind: "", label: "P", raw: "", value: "1" }]);
    expect(r.value.span).toBeUndefined();
    const props = encodeCardV1(r.value);
    expect(Object.keys(props)).toEqual(["count", "done", "facts", "owner", "ratio", "spans", "tags", "tone"]);
    expect(decodeCardV1(props)).toEqual({ value: r.value, problems: [], ok: true });
  });

  it("decodes decorations", () => {
    const cat = new Catalog([demo]);
    expect(decorations).toEqual(["demo.edge@1", "demo.glow@1"]);
    expect(decodeGlowV1({ tone: "loud" })).toEqual({ value: { tone: "neutral" }, problems: [{ path: "/tone", code: "value" }], ok: true });
    expect(cat.decorationApplies("demo.edge@1", "markup", "demo.lane@1")).toBe(true);
    expect(cat.decorationApplies("demo.edge@1", "markup", "halyard.section@1")).toBe(false);
    expect(cat.decorationApplies("demo.glow@1", "link", "halyard.related@1")).toBe(false);
    expect(cat.decorationApplies("demo.card@1", "block", "demo.card@1")).toBe(false);
    // A page decoration names `page`; an absent appliesTo leaves pages out.
    expect(cat.decorationApplies("demo.glow@1", "page", "")).toBe(false);
    const pages = new Catalog([
      { halyardManifest: 1, vocabulary: "logo", decorations: { "mark@1": { appliesTo: ["page"] }, "any@1": {} } },
    ]);
    expect(pages.decorationApplies("logo.mark@1", "page", "")).toBe(true);
    expect(pages.decorationApplies("logo.mark@1", "block", "halyard.entry@1")).toBe(false);
    expect(pages.decorationApplies("logo.any@1", "page", "")).toBe(false);
  });

  it("reports a missing core member", () => {
    const r = decodeProps(demo, "block", "demo.card@1", null)!;
    expect(r.ok).toBe(false);
    expect(r.problems).toEqual([{ path: "/owner", code: "missing" }]);
  });

  it("drops undeclared members when encoding", () => {
    const v = { ...decodeCardV1({ owner: "a", span: { start: "s" } }).value, extra: 1 };
    expect(encodeCardV1(v).span).toEqual({ end: "", start: "s" });
    expect(encodeCardV1(v)).not.toHaveProperty("extra");
  });
});

describe("set with a types lookup", () => {
  const page = (): Page => ({
    halyard: "2.0",
    path: "/p",
    title: "P",
    position: "1",
    blocks: [{ id: "K", type: "demo.card@1", props: { owner: "a", facts: [{ field: "f", label: "F", value: "old" }] } }],
    actions: [{ id: "set", kind: "submit", label: "Set", scope: { level: "field", field: "f" }, optimistic: "set" }],
  });
  const submit = { path: "/p", position: "1", action: "set", subject: "K", values: { value: "new" } };
  const factOf = (p: Page | null): unknown => (p?.blocks[0]?.props?.["facts"] as { value: string }[] | undefined)?.[0]?.value;

  it("updates the manifest's field lists", () => {
    expect(factOf(optimistic(page(), submit, { types: new Catalog([demo]).propTypes }))).toBe("new");
  });

  it("waits for an unknown type", () => {
    expect(optimistic(page(), submit)).toBeNull();
  });

  it("works in a session", async () => {
    const client = { page: async () => page(), submit: () => new Promise<never>(() => {}) };
    const s = new PageSession(new SubmitQueue(client), "/p", { types: new Catalog([demo]).propTypes });
    await s.load();
    void s.submit(page().actions![0]!, { subject: "K", values: { value: "new" } });
    expect(factOf(s.page)).toBe("new");
    expect(factOf(s.confirmed)).toBe("old");
  });
});

describe("action kinds", () => {
  const device = {
    halyardManifest: 1,
    vocabulary: "device",
    actions: { "settings@1": { doc: "Opens settings." } },
    decorations: { "dot@1": {} },
  };
  const page: Page = {
    halyard: "2.1",
    path: "/k",
    title: "K",
    position: "1",
    blocks: [],
    actions: [
      { id: "go", kind: "open", label: "Go", scope: { level: "page" }, to: "/go" },
      { id: "set", kind: "device.settings@1", label: "Settings", scope: { level: "page" } },
      { id: "share", kind: "x.share@1", label: "Share", scope: { level: "page" } },
    ],
  };

  it("lists action kinds after decorations", () => {
    const types = new Catalog([device]).types();
    expect(types.slice(-2)).toEqual([
      { kind: "decoration", name: "device.dot@1" },
      { kind: "action", name: "device.settings@1" },
    ]);
  });

  it("takes caps as a predicate", () => {
    const r = new Resolver(page, { catalog: new Catalog([device]), caps: (n) => n === "device.settings@1" });
    expect(r.pageActions().map((a) => a.id)).toEqual(["go", "set"]);
    expect(new Resolver(page).pageActions().map((a) => a.id)).toEqual(["go"]);
  });

  it("leaves out vocabulary kinds outside the caps", () => {
    expect(filterActionKinds(page, ["device.settings@1"]).actions!.map((a) => a.id)).toEqual(["go", "set"]);
    expect(filterActionKinds(page, ["device.settings@1", "x.share@1"])).toBe(page);
  });
});
