import { describe, expect, it } from "vitest";
import {
  applyFallback,
  Catalog,
  fallbackCandidates,
  fallbackFrame,
  MAX_APPLICATIONS,
  MAX_FALLBACK_ENTRIES,
  FallbackError,
  fillTemplate,
  resolvePointer,
  templateText,
  type FallbackProblem,
  type Frame,
  type Manifest,
  type Page,
} from "../src/index.js";

const fbManifest = (fallback: unknown[]): Manifest =>
  ({
    halyardManifest: 1,
    vocabulary: "fb",
    blocks: {
      "old@1": { props: { x: { type: "string", role: "core" }, y: { type: "string", default: "" } } },
      "new@1": { props: { x: { type: "string", default: "" } }, fallback },
    },
    markup: { "lane@1": { props: {} } },
  }) as Manifest;

describe("catalog fallback checks", () => {
  const cases: [string, unknown[], string][] = [
    ["ok", [{ to: "fb.old@1", props: { x: { from: "/props/x" } } }], ""],
    ["not in set", [{ to: "fb.gone@1" }], "not in the set"],
    ["other kind", [{ to: "fb.lane@1" }], "target is a markup"],
    ["unknown member", [{ to: "fb.old@1", props: { x: { value: "a" }, z: { value: 1 } } }], "z is not a member"],
    ["core not given", [{ to: "fb.old@1", props: { y: { value: "a" } } }], "core member x"],
    ["self", [{ to: "fb.new@1" }], "cycle"],
  ];
  for (const [name, entries, want] of cases) {
    it(name, () => {
      const build = (): Catalog => new Catalog([fbManifest(entries)]);
      if (want) expect(build).toThrow(want);
      else expect(build).not.toThrow();
    });
  }

  it("finds a cycle", () => {
    const m = {
      halyardManifest: 1,
      vocabulary: "fb",
      blocks: { "a@1": { fallback: [{ to: "fb.b@1" }] }, "b@1": { fallback: [{ to: "fb.a@1" }] } },
    } as Manifest;
    expect(() => new Catalog([m])).toThrow("cycle");
  });
});

describe("candidates", () => {
  it("keeps routes within the budget of steps", () => {
    const m = {
      halyardManifest: 1,
      vocabulary: "fb",
      blocks: {
        "c@6": { fallback: [{ to: "fb.c@5" }] },
        "c@5": { fallback: [{ to: "fb.c@4" }] },
        "c@4": { fallback: [{ to: "fb.c@3" }] },
        "c@3": { fallback: [{ to: "fb.c@2" }] },
        "c@2": { fallback: [{ to: "halyard.entry@1" }] },
      },
    } as Manifest;
    const cat = new Catalog([m]);
    const five = fallbackCandidates(cat, "fb.c@5", []);
    expect(five).toHaveLength(1);
    expect(five[0]!.map((s) => s.to)).toEqual(["fb.c@4", "fb.c@3", "fb.c@2", "halyard.entry@1"]);
    expect(fallbackCandidates(cat, "fb.c@6", [])).toEqual([]);
    expect(fallbackCandidates(cat, "fb.c@5", ["fb.c@5"])).toEqual([]);
  });
});

describe("template text", () => {
  it("writes numbers as ECMAScript does", () => {
    const cases: [number, string][] = [
      [1e21, "1e+21"],
      [1.5e-7, "1.5e-7"],
      [1e-6, "0.000001"],
      [2.0, "2"],
      [0.1, "0.1"],
      [-3.25, "-3.25"],
      [-7, "-7"],
      [-0, "0"],
    ];
    for (const [n, want] of cases) expect(templateText(n)).toBe(want);
    expect(templateText(NaN)).toBe("");
    expect(templateText(true)).toBe("true");
    expect(templateText(null)).toBe("");
    expect(templateText({})).toBe("");
  });

  it("fills templates", () => {
    expect(fillTemplate("{{a}} {/x}", { x: 2 })).toEqual({ text: "{a} 2", ok: true });
    expect(fillTemplate("a{/missing}b", {})).toEqual({ text: "ab", ok: true });
    expect(fillTemplate("a {/x", { x: 1 }).ok).toBe(false);
    expect(fillTemplate("{/x}}", { x: 1 }).ok).toBe(false);
  });
});

describe("JSON pointers", () => {
  const v = { a: ["x", "y"], "b/c": 1, "d~e": 2, "": 3 };
  const cases: [string, unknown, boolean][] = [
    ["/a/1", "y", true],
    ["/a/01", undefined, false],
    ["/a/-", undefined, false],
    ["/a/2", undefined, false],
    ["/b~1c", 1, true],
    ["/d~0e", 2, true],
    ["/", 3, true],
    ["/a/0/x", undefined, false],
    ["/a~2", undefined, false],
    ["a", undefined, false],
    ["/a/1234567890", undefined, false],
    ["/toString", undefined, false],
  ];
  for (const [ptr, want, ok] of cases) {
    it(JSON.stringify(ptr), () => {
      const r = resolvePointer(v, ptr);
      expect(r.ok).toBe(ok);
      if (r.ok) expect(r.v).toBe(want);
    });
  }
  it("resolves the empty pointer to the whole value", () => {
    expect(resolvePointer(v, "")).toEqual({ ok: true, v });
  });
});

const cardManifest = {
  halyardManifest: 1,
  vocabulary: "fb",
  blocks: {
    "card@1": { props: { who: { type: "string", role: "core" } } },
    "card@2": {
      props: { owner: { type: "string", default: "nobody" } },
      fallback: [{ to: "fb.card@1", props: { who: { from: "/props/owner" } } }, { to: "halyard.entry@1" }],
    },
  },
} as Manifest;

const onePage = (typ: string): Page => ({
  halyard: "2.1",
  path: "/p",
  title: "P",
  position: "1",
  blocks: [{ id: "A", type: typ, label: "Alpha" }],
});

describe("applyFallback", () => {
  it("spends a budget of entry applications", () => {
    const failing = { fallback: [{ to: "fb.need@1", props: { x: { from: "/no" } } }] };
    const m = {
      halyardManifest: 1,
      vocabulary: "fb",
      blocks: {
        "need@1": { props: { x: { type: "string", role: "core" } } },
        "w@1": { fallback: [{ to: "fb.w@2" }, { to: "fb.w@3" }, { to: "fb.w@4" }, { to: "fb.w@5" }, { to: "fb.w@6" }] },
        "w@2": failing,
        "w@3": failing,
        "w@4": failing,
        "w@5": failing,
        "w@6": failing,
      },
    } as Manifest;
    const probs: FallbackProblem[] = [];
    const p = applyFallback(new Catalog([m]), ["fb.need@1"], onePage("fb.w@1"), { report: (x) => probs.push(x) });
    expect(p.blocks[0]).toEqual({ id: "A", type: "halyard.entry@1", label: "Alpha" });
    expect(probs).toEqual([{ id: "A", from: "fb.w@1", to: "fb.w@6", reason: "budget" }]);
  });

  it("returns the page itself when every item is renderable", () => {
    const page = onePage("fb.card@1");
    expect(applyFallback(new Catalog([cardManifest]), ["fb.card@1"], page)).toBe(page);
  });

  it("keeps its input", () => {
    const page: Page = {
      ...onePage("fb.card@2"),
      actions: [{ id: "a", kind: "submit", label: "a", scope: { level: "block", target: { type: "fb.card@2" } } }],
    };
    const out = applyFallback(new Catalog([cardManifest]), ["fb.card@1"], page);
    expect(page.blocks[0]!.type).toBe("fb.card@2");
    expect(page.actions![0]!.scope.target).toEqual({ type: "fb.card@2" });
    expect(out.blocks[0]).toEqual({ id: "A", type: "fb.card@1", label: "Alpha", props: { who: "nobody" } });
    expect(out.actions![0]!.scope.target).toEqual({ type: "fb.card@1" });
  });

  it("throws under strict checking and reports no values", () => {
    const probs: FallbackProblem[] = [];
    const run = (): Page =>
      applyFallback(new Catalog([cardManifest]), [], onePage("fb.mystery@1"), { strict: true, report: (x) => probs.push(x) });
    expect(run).toThrow(FallbackError);
    expect(probs).toEqual([{ id: "A", from: "fb.mystery@1", to: "", reason: "no_route" }]);
  });

  it("fails a label that is not a string", () => {
    const m = {
      halyardManifest: 1,
      vocabulary: "fb",
      blocks: { "n@1": { fallback: [{ to: "halyard.entry@1", label: { value: 3 } }] } },
    } as Manifest;
    const probs: FallbackProblem[] = [];
    const p = applyFallback(new Catalog([m]), [], onePage("fb.n@1"), { report: (x) => probs.push(x) });
    expect(p.blocks[0]!.type).toBe("halyard.entry@1");
    expect(probs.map((x) => x.reason)).toEqual(["label_not_string"]);
  });
});

describe("fallbackFrame", () => {
  const cat = new Catalog([cardManifest]);
  const caps = ["fb.card@1"];

  it("drops a patch or edit that holds a type outside caps", () => {
    const patch: Frame = { position: "2", base: "1", patch: { blocks: [{ id: "A", type: "fb.card@2" }] } };
    expect(fallbackFrame(cat, caps, patch)).toBeNull();
    const edit: Frame = { position: "2", base: "1", edit: { ops: [{ op: "insert", block: { id: "B", type: "fb.card@2" } }] } };
    expect(fallbackFrame(cat, caps, edit)).toBeNull();
  });

  it("keeps a renderable patch", () => {
    const ok: Frame = { position: "2", base: "1", patch: { blocks: [{ id: "A", type: "fb.card@1" }] } };
    expect(fallbackFrame(cat, caps, ok)).toBe(ok);
  });

  it("rewrites a page frame", () => {
    const fr: Frame = { position: "2", page: onePage("fb.card@2") };
    expect(fallbackFrame(cat, caps, fr)!.page!.blocks[0]!.type).toBe("fb.card@1");
    expect(fr.page!.blocks[0]!.type).toBe("fb.card@2");
  });
});

describe("fallback limits", () => {
  const name = (level: number, i: number) => `l${level}-${i}@1`;
  const entries = (level: number) => Array.from({ length: MAX_FALLBACK_ENTRIES }, (_, i) => ({ to: `fb.${name(level, i)}` }));

  it("refuses more than 8 entries", () => {
    const blocks: Record<string, unknown> = {
      "w@1": { fallback: Array.from({ length: MAX_FALLBACK_ENTRIES + 1 }, (_, i) => ({ to: `fb.t@${i + 1}` })) },
    };
    for (let i = 1; i <= MAX_FALLBACK_ENTRIES + 1; i++) blocks[`t@${i}`] = {};
    expect(() => new Catalog([{ halyardManifest: 1, vocabulary: "fb", blocks } as never])).toThrow(/more than 8 entries/);
  });

  it("builds at most 8 candidates in the widest set", () => {
    const blocks: Record<string, unknown> = { "root@1": { fallback: entries(1) } };
    for (let level = 1; level <= 3; level++) {
      for (let i = 0; i < MAX_FALLBACK_ENTRIES; i++) blocks[name(level, i)] = { fallback: entries(level + 1) };
    }
    for (let i = 0; i < MAX_FALLBACK_ENTRIES; i++) blocks[name(4, i)] = {};
    const cat = new Catalog([{ halyardManifest: 1, vocabulary: "fb", blocks } as never]);
    const got = fallbackCandidates(cat, "fb.root@1", [`fb.${name(4, 7)}`]);
    expect(got.length).toBeGreaterThan(0);
    expect(got.length).toBeLessThanOrEqual(MAX_APPLICATIONS);
    expect(got[0]!.length).toBe(4);
    expect(fallbackCandidates(cat, "fb.root@1", [])).toEqual([]);
  });
});
