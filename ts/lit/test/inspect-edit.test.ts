import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers } from "../src/index.js";
import { PageContext } from "../src/context.js";
import { apply, diffOf, editCount, editsOf, pausesLive, resetAll, resetItem, setLens, setMember, setMembers, setPauseLive, MAX_EDIT_JSON, parseEditJSON } from "../src/edit.js";
import { agentText } from "../src/agent.js";
import { problemCount } from "../src/panel.js";
import { inspectOverlay } from "../src/overlay.js";
import "../src/inspect-edit.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/new" };

function newPage(): Page {
  return {
    halyard: "2.1",
    path: "/new",
    title: "New item",
    position: "1",
    blocks: [
      { id: "in:name", type: "halyard.input@1", label: "Name", props: { name: "name", value: "Ann" }, v: { name: "t1" } },
      { id: "note", type: "halyard.entry@1", label: "Note", props: { text: "plain" } },
    ],
    markup: [{ id: "f:new", kind: "halyard.form@1", label: "New item", start: "in:name", end: "in:name" }],
    actions: [{ id: "name", kind: "submit", label: "Save", weight: "main", form: "f:new", scope: { level: "markup", target: "f:new" } }],
  };
}

class FakeServer {
  page = newPage();
  submits: Submit[] = [];
  answer: (s: Submit) => Promise<Outcome> = async () => ({ outcome: "stored" });
  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page":
        return json(this.page);
      case "/h/stream":
        return new Response(null, { status: 204 });
      case "/h/submit": {
        this.submits.push(JSON.parse(String(init?.body)) as Submit);
        return json(await this.answer(this.submits.at(-1)!));
      }
    }
    return json({ code: "not_found" }, 404);
  };
}

async function settle(app: HalyardAppElement): Promise<void> {
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await app.updateComplete;
  }
}

const frame = (): Promise<void> => new Promise((r) => requestAnimationFrame(() => r()));

describe("inspector edit mode", () => {
  let server: FakeServer;
  let app: HalyardAppElement;
  let ctx: PageContext;

  beforeEach(async () => {
    server = new FakeServer();
    vi.stubGlobal("fetch", server.fetch);
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    ctx = app.inspectContext(app.querySelector('[data-hy-id="note"]')!)!;
    expect(ctx).not.toBeNull();
  });

  afterEach(() => {
    document.querySelector("hy-inspect-overlay")?.remove();
    app.remove();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("shows an edit, keeps the server's page as the base, and ends when the value is the base again", async () => {
    const s = ctx.session;
    setMember(s, "note", "label", "Edited note");
    setMember(s, "note", "props.text", "changed");
    setMember(s, "note", "decor", [{ name: "x.glow@1" }]);
    await settle(app);
    expect(s.overlaid).toBe(true);
    expect(app.querySelector('[data-hy-id="note"]')!.textContent).toContain("Edited note");
    expect(s.base!.blocks[1]!.label).toBe("Note");
    expect(s.read()!.page.blocks[1]!.label).toBe("Note");
    expect(s.page!.blocks[1]!.v).toBeUndefined();
    expect(s.page!.blocks[0]!.v).toEqual({ name: "t1" });
    expect(diffOf(s, "note").map((d) => d.member)).toEqual(["label", "props.text", "decor"]);
    setMember(s, "note", "label", "Note");
    setMember(s, "note", "props.text", "plain");
    setMember(s, "note", "decor", undefined);
    expect(editsOf(s)).toBeNull();
    expect(s.overlaid).toBe(false);
  });

  it("changes only the label, type or kind, props and decor, and the lens", () => {
    const base = newPage();
    const out = apply(base, {
      items: new Map([
        ["note", { kind: "block", members: new Map<string, { value: unknown; base: unknown }>([["type", { value: "x.card@1", base: "halyard.entry@1" }], ["props.text", { value: "y", base: "plain" }]]) }],
        ["f:new", { kind: "markup", members: new Map<string, { value: unknown; base: unknown }>([["type", { value: "x.box@1", base: "halyard.form@1" }]]) }],
      ]),
      lens: { value: "x.board@1", base: null },
    });
    expect(out.blocks[1]).toMatchObject({ id: "note", type: "x.card@1", props: { text: "y" } });
    expect(out.markup![0]).toMatchObject({ id: "f:new", kind: "x.box@1", start: "in:name", end: "in:name" });
    expect(out.lens).toBe("x.board@1");
    expect(out.actions).toBe(base.actions);
    expect(base.blocks[1]!.type).toBe("halyard.entry@1");
    expect(() => setMember(ctx.session, "note", "class", "c1")).toThrow(/cannot be edited/);
    expect(() => setMember(ctx.session, "nope", "label", "x")).toThrow(/not on the page/);
  });

  it("sends no submit while an edit is shown, and says why; after a reset it sends the server's value", async () => {
    setMember(ctx.session, "in:name", "props.value", "Mallory");
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("form.hy-form")!;
    const save = [...form.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Save")!;
    save.click();
    await settle(app);
    expect(server.submits).toEqual([]);
    expect(app.textContent).toContain("Inspector edits are shown on this page");
    resetItem(ctx.session, "in:name");
    ctx.forgetDrafts();
    await settle(app);
    [...app.querySelectorAll<HTMLButtonElement>("form.hy-form button")].find((b) => b.textContent?.trim() === "Save")!.click();
    await settle(app);
    expect(server.submits.length).toBe(1);
    expect(server.submits[0]!.values).toEqual({ name: "Ann" });
  });

  it("refuses uploads while an edit is shown", async () => {
    expect(ctx.files).not.toBeNull();
    setMember(ctx.session, "note", "label", "x");
    await expect(ctx.files!.upload(new File(["a"], "a.txt"))).rejects.toThrow(/Inspector edits/);
    resetAll(ctx.session);
  });

  it("takes over no typed values from a session with edits", () => {
    const typed = new Map<string, unknown>([["in:name", "x"]]);
    const target = { presentation: new Map(), typed: new Map(), forms: new Map(), ids: new Map() } as unknown as PageContext;
    PageContext.prototype.adoptTyped.call(target, { session: { overlaid: true }, typed, forms: new Map(), ids: new Map() } as unknown as PageContext);
    expect(target.typed).not.toBe(typed);
    PageContext.prototype.adoptTyped.call(target, { session: { overlaid: false }, typed, forms: new Map(), ids: new Map() } as unknown as PageContext);
    expect(target.typed).toBe(typed);
  });

  it("keeps an edit across a frame, marks a server change under it, and drops it when its item goes", async () => {
    const s = ctx.session;
    setPauseLive(s, false);
    setMember(s, "note", "label", "Mine");
    setLens(s, "x.board@1");
    expect(editCount(s)).toBe(2);
    const p2 = newPage();
    p2.position = "2";
    p2.blocks[1]!.label = "Server";
    await s.apply({ position: "2", page: p2 });
    expect(s.page!.blocks[1]!.label).toBe("Mine");
    expect(diffOf(s, "note")[0]).toMatchObject({ member: "label", before: "Note", after: "Mine", conflict: true });
    const p3 = newPage();
    p3.position = "3";
    p3.blocks = p3.blocks.slice(0, 1);
    await s.apply({ position: "3", page: p3 });
    await Promise.resolve();
    expect(editsOf(s)?.items.size ?? 0).toBe(0);
    expect(editCount(s)).toBe(1);
    resetAll(s);
    expect(s.overlaid).toBe(false);
  });

  it("holds live updates while the page shows edits, and lets them in on reset", async () => {
    const s = ctx.session;
    setMember(s, "note", "label", "Mine");
    expect(pausesLive(s)).toBe(true);
    expect(s.held).toBe(0);
    const p2 = newPage();
    p2.position = "2";
    p2.blocks[1]!.props = { text: "from the server" };
    await s.apply({ position: "2", page: p2 });
    expect(s.held).toBe(1);
    expect(s.page!.blocks[1]!.props!["text"]).toBe("plain");
    setPauseLive(s, false);
    await Promise.resolve();
    expect(s.held).toBeNull();
    expect(s.page!.blocks[1]).toMatchObject({ label: "Mine", props: { text: "from the server" } });
    setPauseLive(s, true);
    expect(s.held).toBe(0);
    const p3 = newPage();
    p3.position = "3";
    await s.apply({ position: "3", page: p3 });
    expect(s.held).toBe(1);
    resetAll(s);
    await Promise.resolve();
    expect(s.held).toBeNull();
    expect(s.page!.position).toBe("3");
  });

  it("forgets drafts however the edits end, and applies a batch all or nothing", () => {
    const s = ctx.session;
    setLens(s, "x.board@1");
    ctx.typed.set("in:name", "typed under the edit");
    setLens(s, null);
    expect(s.overlaid).toBe(false);
    expect(ctx.typed.size).toBe(0);
    expect(() => setMembers(s, "note", [["label", "ok"], ["decor", "not a list"]])).toThrow(/decor is a list/);
    expect(editsOf(s)).toBeNull();
    setMembers(s, "note", [["label", "ok"], ["props.text", "x"]]);
    expect(diffOf(s, "note").length).toBe(2);
    resetAll(s);
  });

  it("cancels a confirm question, drop targets and mark choice opened under an edit when the edits end", () => {
    const s = ctx.session;
    setMember(s, "note", "label", "x");
    const cancel = vi.fn();
    const run = vi.fn();
    ctx.confirming = { action: s.page!.actions![0]!, run, cancel };
    ctx.targets = { action: s.page!.actions![0]!, subject: "note", targets: [] };
    resetAll(s);
    expect(ctx.confirming).toBeNull();
    expect(cancel).toHaveBeenCalled();
    expect(run).not.toHaveBeenCalled();
    expect(ctx.targets).toBeNull();
  });

  it("limits the size and depth of pasted JSON", () => {
    expect(() => parseEditJSON(`"${"a".repeat(MAX_EDIT_JSON)}"`)).toThrow(/longer/);
    expect(() => parseEditJSON(`${"[".repeat(70)}${"]".repeat(70)}`)).toThrow(/deeper/);
    expect(parseEditJSON('{"a":1}')).toEqual({ a: 1 });
    // The worst allowed text: as deep as the length limit lets it be. It is refused quickly.
    const half = Math.floor(MAX_EDIT_JSON / 2);
    const t0 = performance.now();
    expect(() => parseEditJSON(`${"[".repeat(half)}${"]".repeat(half)}`)).toThrow(/deeper/);
    expect(performance.now() - t0).toBeLessThan(1000);
    expect(() => setMember(ctx.session, "note", "decor", [1, null])).toThrow(/decor is a list of objects/);
    expect(() => setMember(ctx.session, "note", "decor", [{ props: {} }])).toThrow(/decor is a list of objects/);
  });

  it("edits from the panel: the item redraws, the page is marked, and keys stay in the panel", async () => {
    // The test DOM lays nothing out; the overlay skips views of no size.
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 400, 30));
    const ov = inspectOverlay();
    (ov as unknown as { setHidden(h: boolean): void }).setHidden(false);
    const note = app.querySelector('[data-hy-id="note"]')!;
    (ov as unknown as { showFor(a: HalyardAppElement, el: Element): void }).showFor(app, note);
    const root = ov.shadowRoot!;
    const edit = root.querySelector<HTMLButtonElement>("button.edit")!;
    expect(edit.getAttribute("aria-pressed")).toBe("false");
    edit.click();
    await settle(app);
    await frame();
    const label = [...root.querySelectorAll<HTMLTableRowElement>(".editor tr")].find((r) => r.querySelector("th")?.textContent === "label")!.querySelector("input")!;
    const keys = vi.fn();
    document.addEventListener("keydown", keys);
    label.dispatchEvent(new KeyboardEvent("keydown", { key: "g", bubbles: true, composed: true }));
    document.removeEventListener("keydown", keys);
    expect(keys).not.toHaveBeenCalled();
    label.value = '<img src=x onerror="alert(1)">';
    label.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r, 200));
    await settle(app);
    await frame();
    await frame();
    const drawn = app.querySelector('[data-hy-id="note"]')!;
    expect(drawn.textContent).toContain('<img src=x onerror="alert(1)">');
    expect(app.querySelector("img")).toBeNull();
    expect(root.querySelector(".banner")?.textContent).toContain("Submits are off");
    const badge = root.querySelector<HTMLButtonElement>("button.edits")!;
    expect(badge.hidden).toBe(false);
    expect(badge.textContent).toBe("✎ 1");
    expect(root.querySelector('[aria-label="Halyard inspection"]')?.textContent).toContain("edited");
    badge.click();
    const list = root.querySelector('[aria-label="Halyard local edits"]')!;
    expect(list.textContent).toContain("note");
    list.querySelector<HTMLButtonElement>("button.reset")!.click();
    await settle(app);
    expect(ctx.session.overlaid).toBe(false);
    expect(app.querySelector('[data-hy-id="note"]')!.textContent).toContain("Note");
  });

  it("leaves findings about edited items out of the badge, and tells an agent about the edit", () => {
    expect(problemCount([{ screen: "k", path: "/x", findings: [{ level: "error", code: "unsupported", id: "a", message: "m", edited: true }] }]).count).toBe(0);
    const text = agentText({ "0 selected": { kind: "block", id: "a", type: "t", render: { by: "view" }, props: [], tree: { parents: [], index: 0, siblings: 1, children: [] }, actions: [], item: { id: "a", type: "t" }, edited: [{ member: "label", before: "a", after: "b" }] } });
    expect(text).toContain("I changed this item locally in the inspector");
  });
});
