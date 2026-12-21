import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { PageSession, type Action, type DecodeResult, type Manifest, type Page } from "@sourcehaven/halyard";
import { keyActions, PageContext, Renderers, type ActionItem, type ScreenHost } from "../src/index.js";
import { SETTLE_MS } from "../src/kinds.js";

const manifest: Manifest = {
  halyardManifest: 1,
  vocabulary: "d",
  actions: { "beep@1": { doc: "Beeps. Nothing leaves the client.", props: { tone: { type: "string", role: "core" } } } },
};
const decode = (props: unknown): DecodeResult<{ tone: string }> => {
  const tone = (props as { tone?: unknown }).tone;
  return typeof tone === "string" ? { value: { tone }, problems: [], ok: true } : { value: null as never, problems: [], ok: false };
};

const beep = (more: Partial<Action> = {}): Action => ({ id: "b", kind: "d.beep@1", label: "Beep", scope: { level: "page" }, props: { tone: "low" }, ...more });
const pageOf = (actions: Action[], position = "1"): Page => ({
  halyard: "2.1",
  path: "/p",
  title: "P",
  position,
  subject: "x",
  blocks: [{ id: "x", type: "halyard.entry@1", label: "X", props: { text: "some text" }, marks: [{ id: "m", start: 0, end: 4, label: "Some" }] } as Page["blocks"][number]],
  actions,
});

describe("vocabulary action kinds", () => {
  let runs: { props: { tone: string }; subject: string; field: string | undefined; href: string | null }[];
  let notices: string[];
  beforeEach(() => {
    vi.useFakeTimers();
    runs = [];
    notices = [];
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  const run = (it: ActionItem<{ tone: string }>): void => {
    runs.push({ props: it.props, subject: it.subject, field: it.field, href: it.href("/y") });
    it.notice("beeped");
  };
  const renderers = (): Renderers => new Renderers().vocabulary(manifest).action("d.beep@1", decode, run, { offers: (p) => p.tone !== "" });

  function context(page: Page, r = renderers()): { ctx: PageContext; show: (p: Page) => void } {
    const session = { page, overlaid: false } as unknown as PageSession;
    const host = { update: () => undefined, notice: (t: string) => notices.push(t), href: (p: string) => `#${p}` } as unknown as ScreenHost;
    const ctx = new PageContext("k", session, r, host);
    void ctx.resolver;
    return {
      ctx,
      show: (p) => {
        (session as { page: Page }).page = p;
        void ctx.resolver;
      },
    };
  }

  it("claims a registered kind in the caps, and no other", () => {
    expect(renderers().caps).toContain("d.beep@1");
    expect(new Renderers().vocabulary(manifest).caps).not.toContain("d.beep@1");
    expect(renderers().remove("d.beep@1").caps).not.toContain("d.beep@1");
    expect(() => new Renderers().vocabulary(manifest).action("d.other@1", decode, run)).toThrow();
  });

  it("runs on activation with the props, the subject and the field", () => {
    const { ctx } = context(pageOf([beep()]));
    vi.advanceTimersByTime(SETTLE_MS);
    ctx.perform(ctx.pageActions()[0]!);
    expect(runs).toEqual([{ props: { tone: "low" }, subject: "x", field: undefined, href: "#/y" }]);
    expect(notices).toEqual(["beeped"]);
  });

  it("lets a kind fetch one file through the app's file transport, and rejects without one", async () => {
    const saved: string[] = [];
    let got: Promise<void> | null = null;
    const r = new Renderers().vocabulary(manifest).action("d.beep@1", decode, (it) => {
      got = it.download("/files/a", "a.txt");
    });
    const session = { page: pageOf([beep()]), overlaid: false } as unknown as PageSession;
    const files = { upload: () => Promise.reject(new Error("no")), download: async (p: string, n?: string) => void saved.push(`${p} ${n}`) };
    const host = { update: () => undefined, notice: () => undefined, href: () => null, files } as unknown as ScreenHost;
    const ctx = new PageContext("k", session, r, host);
    void ctx.resolver;
    vi.advanceTimersByTime(SETTLE_MS);
    ctx.perform(ctx.pageActions()[0]!);
    await got;
    expect(saved).toEqual(["/files/a a.txt"]);

    const bare = context(pageOf([beep()]), r).ctx;
    vi.advanceTimersByTime(SETTLE_MS);
    bare.perform(bare.pageActions()[0]!);
    await expect(got).rejects.toThrow("no file transport");
  });

  it("does not offer a kind it does not run, bad props, or nothing to do", () => {
    const page = pageOf([beep()]);
    expect(context(page, new Renderers().vocabulary(manifest)).ctx.pageActions()).toEqual([]);
    expect(context(pageOf([beep({ props: {} })])).ctx.pageActions()).toEqual([]);
    const { ctx } = context(pageOf([beep({ props: { tone: "" } })]));
    expect(ctx.pageActions()).toEqual([]);
    expect(ctx.resolver!.whyNotRun(ctx.session.page!.actions![0]!)).toBe("nothing to do for these props");
    vi.advanceTimersByTime(SETTLE_MS);
    ctx.perform(ctx.session.page!.actions![0]!);
    expect(runs).toEqual([]);
  });

  it("waits after the action appeared or its props changed, not after another frame", () => {
    const { ctx, show } = context(pageOf([beep()]));
    const go = (): void => ctx.perform(ctx.pageActions()[0]!);
    go();
    expect(runs).toHaveLength(0);
    vi.advanceTimersByTime(SETTLE_MS);
    show(pageOf([beep({ label: "Beep now" })], "2"));
    go();
    expect(runs).toHaveLength(1);
    show(pageOf([beep({ props: { tone: "high" } })], "3"));
    go();
    expect(runs).toHaveLength(1);
    vi.advanceTimersByTime(SETTLE_MS);
    go();
    expect(runs.at(-1)!.props.tone).toBe("high");
  });

  it("ignores its key, and runs nothing while the user does not act", () => {
    const { ctx } = context(pageOf([beep({ key: "b" }), { id: "s", kind: "submit", label: "S", key: "s", scope: { level: "page" } }]));
    vi.advanceTimersByTime(SETTLE_MS);
    expect(keyActions(ctx).map(([a]) => a.id)).toEqual(["s"]);
    vi.stubGlobal("navigator", { userActivation: { isActive: false } });
    ctx.perform(ctx.pageActions()[0]!);
    expect(runs).toEqual([]);
  });

  it("lets the user pick it on a mark instead of running it at once", () => {
    const { ctx } = context(pageOf([beep({ scope: { level: "mark" } })]));
    vi.advanceTimersByTime(SETTLE_MS);
    ctx.openMarks(["m"]);
    expect(runs).toEqual([]);
    expect(ctx.markChoice).toHaveLength(1);
  });

  it("survives code that throws", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const bad = new Renderers().vocabulary(manifest).action("d.beep@1", decode, () => {
      throw new Error("x");
    });
    const { ctx } = context(pageOf([beep()]), bad);
    vi.advanceTimersByTime(SETTLE_MS);
    expect(() => ctx.perform(ctx.pageActions()[0]!)).not.toThrow();
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });
});
