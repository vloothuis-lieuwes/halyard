import { describe, expect, it } from "vitest";
import {
  baseline,
  canonical,
  Catalog,
  decodeProps,
  filterActionKinds,
  formatCaps,
  optimistic,
  PageSession,
  SubmitQueue,
  parseCaps,
  Resolver,
  sameType,
  type Page,
} from "../src/index.js";
import { decodeCardV1, decodeGlowV1, decorations, encodeCardV1, manifest as demo, names } from "./demo.gen.js";

describe("type names", () => {
  it("canonicalizes", () => {
    expect(canonical("card")).toBe("card@1");
    expect(canonical("card@2")).toBe("card@2");
    expect(canonical("Card")).toBe("Card");
    expect(sameType("card", "card@1")).toBe(true);
    expect(sameType("card@2", "card@1")).toBe(false);
  });
});

describe("caps", () => {
  it("formats and parses", () => {
    expect(formatCaps([...names, "card"])).toBe("board@1,card@1,depends@1,edge@1,glow@1,lane@1");
    expect(parseCaps("card,entry@1")).toEqual(["card@1", "entry@1"]);
    expect(parseCaps("a,,b")).toBeNull();
  });
});

describe("catalog", () => {
  const cat = new Catalog([demo]);

  it("lists the baseline first", () => {
    expect(cat.types()[0]).toEqual({ kind: "block", name: "entry@1" });
    expect(cat.caps()).toEqual(["card@1", "lane@1", "depends@1", "board@1", "edge@1", "glow@1"]);
    expect(cat.kind("card")).toBe("block");
    expect(new Catalog([baseline.manifest, demo]).manifests).toHaveLength(2);
  });

  it("rejects a type name given twice", () => {
    const clash = { halyardManifest: 1, vocabulary: "x", markup: { "card@1": {} } };
    expect(() => new Catalog([demo, clash])).toThrow(/card@1/);
    expect(() => new Catalog([demo, demo])).toThrow(/twice/);
  });

  it("qualifies prop types", () => {
    expect(cat.propTypes("card")).toMatchObject({ facts: "list<halyard.field>", span: "demo.span", count: "integer" });
    expect(cat.propTypes("depends@1")).toBeNull();
    expect(cat.decode("link", "card@1", {})).toBeNull();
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
    expect(decorations).toEqual(["edge@1", "glow@1"]);
    expect(decodeGlowV1({ tone: "loud" })).toEqual({ value: { tone: "neutral" }, problems: [{ path: "/tone", code: "value" }], ok: true });
    expect(cat.decorationApplies("edge@1", "markup", "lane")).toBe(true);
    expect(cat.decorationApplies("edge@1", "markup", "section@1")).toBe(false);
    expect(cat.decorationApplies("glow@1", "link", "related@1")).toBe(false);
    expect(cat.decorationApplies("card@1", "block", "card@1")).toBe(false);
  });

  it("reports a missing core member", () => {
    const r = decodeProps(demo, "block", "card", null)!;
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
    blocks: [{ id: "K", type: "card@1", props: { owner: "a", facts: [{ field: "f", label: "F", value: "old" }] } }],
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
      { id: "set", kind: "settings@1", label: "Settings", scope: { level: "page" } },
      { id: "share", kind: "share@1", label: "Share", scope: { level: "page" } },
    ],
  };

  it("lists action kinds after decorations", () => {
    const types = new Catalog([device]).types();
    expect(types.slice(-2)).toEqual([
      { kind: "decoration", name: "dot@1" },
      { kind: "action", name: "settings@1" },
    ]);
  });

  it("takes caps as a predicate", () => {
    const r = new Resolver(page, { catalog: new Catalog([device]), caps: (n) => n === "settings@1" });
    expect(r.pageActions().map((a) => a.id)).toEqual(["go", "set"]);
    expect(new Resolver(page).pageActions().map((a) => a.id)).toEqual(["go"]);
  });

  it("leaves out vocabulary kinds outside the caps", () => {
    expect(filterActionKinds(page, ["settings"]).actions!.map((a) => a.id)).toEqual(["go", "set"]);
    expect(filterActionKinds(page, ["settings@1", "share@1"])).toBe(page);
  });
});
