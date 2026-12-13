import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import { html } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers, type InputControl, type InputRenderer } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/t/1" };

function detail(autosave = true): Page {
  return {
    halyard: "2.1",
    path: "/t/1",
    title: "Task",
    position: "1",
    blocks: [
      {
        id: "in:body",
        type: "halyard.input@1",
        label: "Body",
        props: { name: "body", input: "longtext", format: "markdown", value: "Hello", suggest: [{ trigger: "@", source: "/pick/mention" }] },
      },
      { id: "in:note", type: "halyard.input@1", label: "Note", props: { name: "note", input: "longtext", value: "n" } },
      { id: "in:rules", type: "halyard.input@1", label: "Rules", props: { name: "rules", input: "longtext", format: "x-acme-rules", value: "r" } },
      { id: "in:title", type: "halyard.input@1", label: "Title", props: { name: "title", value: "t" } },
    ],
    markup: [{ id: "f", kind: "halyard.form@1", label: "Details", start: "in:body", end: "in:title" }],
    actions: autosave
      ? [{ id: "save", kind: "submit", label: "Save", commit: "change", form: "f", scope: { level: "markup", target: "f" } }]
      : [{ id: "save", kind: "submit", label: "Save", weight: "main", form: "f", scope: { level: "markup", target: "f" } }],
  };
}

class FakeServer {
  page = detail();
  submits: Submit[] = [];
  fetched: string[] = [];
  answer = (_s: Submit): Outcome => ({ outcome: "stored" });

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page": {
        const path = u.searchParams.get("path") ?? "";
        this.fetched.push(path);
        if (path.startsWith("/pick/mention")) {
          return json({
            halyard: "2.1",
            path,
            title: "Pick",
            position: "1",
            blocks: [
              { id: "u1", type: "halyard.entry@1", label: "Alice", props: { insert: "[Alice](/u/1)\u0007" } },
              { id: "u2", type: "halyard.entry@1", label: "No insert" },
            ],
          });
        }
        return json(this.page);
      }
      case "/h/stream":
        return new Response(null, { status: 204 });
      case "/h/submit": {
        const s = JSON.parse(String(init?.body)) as Submit;
        this.submits.push(s);
        return json(this.answer(s));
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

function key(el: Element, k: string, opts: KeyboardEventInit = {}): KeyboardEvent {
  const e = new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...opts });
  el.dispatchEvent(e);
  return e;
}

/** A rich editor as a library would draw it: a contenteditable that records its control. */
function editor(seen: Map<string, InputControl>, tag: string): InputRenderer {
  return (c) => {
    seen.set(c.part, c);
    return html`<div class="ed" data-tag=${tag} id=${c.id} contenteditable="true" aria-labelledby=${c.labelId}
      @keydown=${(e: KeyboardEvent) => {
        if (e.key === "Escape" && (e.currentTarget as HTMLElement).dataset.list === "open") e.preventDefault();
      }}>${c.value}</div>`;
  };
}

describe("registered controls for core inputs (spec 6.5)", () => {
  it("accepts text, longtext with markdown or an app format, date and multichoice, and refuses other core types", () => {
    const r = new Renderers();
    const draw: InputRenderer = () => html``;
    expect(() => r.input("text", draw)).not.toThrow();
    expect(() => r.input("longtext", draw)).not.toThrow();
    expect(() => r.input("longtext", draw, { format: "markdown" })).not.toThrow();
    expect(() => r.input("longtext", draw, { format: "x-acme" })).not.toThrow();
    expect(() => r.input("acme.color", draw)).not.toThrow();
    expect(() => r.input("date", draw)).not.toThrow();
    expect(() => r.input("multichoice", draw)).not.toThrow();
    for (const [type, format] of [["choice"], ["relation"], ["file"], ["boolean"], ["number"], ["date", "x-a"], ["multichoice", "markdown"], ["longtext", "html"], ["longtext", "x-"], ["text", "markdown"], ["acme.color", "markdown"]] as const)
      expect(() => r.input(type, draw, format ? { format } : {}), `${type} ${format ?? ""}`).toThrow();
  });
});

describe("a registered markdown control", () => {
  let server: FakeServer;
  let app: HalyardAppElement;
  let seen: Map<string, InputControl>;
  const ed = (id: string): HTMLElement => app.querySelector<HTMLElement>(`[data-hy-input="${id}"] .ed`)!;

  async function mount(page = detail(), only: "markdown" | "both" = "both"): Promise<void> {
    server.page = page;
    seen = new Map();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers().input("longtext", editor(seen, "md"), { format: "markdown" });
    if (only === "both") app.renderers.input("longtext", editor(seen, "plain"));
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
  }

  beforeEach(() => {
    server = new FakeServer();
    vi.stubGlobal("fetch", server.fetch);
  });

  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("replaces the core control by format, falls back by format, and leaves read-only inputs alone", async () => {
    await mount(detail(), "markdown");
    expect(ed("in:body").dataset.tag).toBe("md");
    // Plain longtext and an unregistered app format keep the core text area.
    expect(app.querySelector('textarea[data-hy-input="in:note"]')).not.toBeNull();
    expect(app.querySelector('textarea[data-hy-input="in:rules"]')).not.toBeNull();
    app.remove();
    await mount();
    // With a plain longtext control, an unknown app format uses it.
    expect(ed("in:note").dataset.tag).toBe("plain");
    expect(ed("in:rules").dataset.tag).toBe("plain");
    // The label names the editor.
    expect(app.querySelector(`#${CSS.escape(seen.get("in:body")!.labelId)}`)?.textContent).toContain("Body");
    app.remove();
    const ro = detail();
    (ro.blocks[0]!.props as Record<string, unknown>).readonly = true;
    await mount(ro);
    expect(app.querySelector('[data-hy-input="in:body"] .ed')).toBeNull();
  });

  it("keeps on leaving, ignores a load that sets the shown text, and stays when focus moves to its own part", async () => {
    await mount();
    const c = seen.get("in:body")!;
    c.set("Hello");
    ed("in:body").dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await settle(app);
    expect(server.submits).toEqual([]);
    seen.get("in:body")!.set("Hello @al");
    const list = document.createElement("ul");
    list.setAttribute("data-hy-input-part", c.part);
    document.body.append(list);
    ed("in:body").dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: list }));
    await settle(app);
    expect(server.submits).toEqual([]);
    list.remove();
    seen.get("in:body")!.set("Hello [Alice](/u/1)");
    ed("in:body").dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ body: "Hello [Alice](/u/1)" }]);
  });

  it("drops the draft on Escape unless the control handled it, and keeps on enter()", async () => {
    await mount();
    seen.get("in:body")!.set("Draft");
    await settle(app);
    // Escape that closes the control's own list leaves the draft.
    ed("in:body").dataset.list = "open";
    key(ed("in:body"), "Escape");
    await settle(app);
    ed("in:body").dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ body: "Draft" }]);
    // Escape otherwise drops it: leaving sends nothing.
    delete ed("in:body").dataset.list;
    seen.get("in:body")!.set("Other");
    await settle(app);
    const esc = key(ed("in:body"), "Escape");
    expect(esc.defaultPrevented).toBe(true);
    await settle(app);
    ed("in:body").dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await settle(app);
    expect(server.submits.length).toBe(1);
    seen.get("in:body")!.set("Kept");
    seen.get("in:body")!.enter();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ body: "Draft" }, { body: "Kept" }]);
  });

  it("runs the main action on enter() outside an autosave form", async () => {
    await mount(detail(false));
    seen.get("in:body")!.set("New");
    seen.get("in:body")!.enter();
    await settle(app);
    expect(server.submits.map((s) => s.action)).toEqual(["save"]);
    expect(server.submits[0]!.values).toMatchObject({ body: "New" });
  });

  it("offers suggestions with the core rules: query, pause, newest only, cleaned choices", async () => {
    await mount();
    const s = seen.get("in:body")!.suggest!;
    expect(seen.get("in:note")!.suggest).toBeNull();
    expect(s.entries.map((e) => e.trigger)).toEqual(["@"]);
    expect(s.query("Hi @al")).toEqual({ trigger: "@", query: "al", start: 3 });
    expect(s.query("Hi al")).toBeNull();
    const first = s.choices({ trigger: "@", query: "a", start: 3 });
    const second = s.choices({ trigger: "@", query: "al", start: 3 });
    expect(await first).toBeNull();
    const got = await second;
    expect(server.fetched.filter((p) => p.startsWith("/pick"))).toEqual(["/pick/mention?q=al"]);
    expect(got).toEqual([{ value: "u1", label: "Alice", insert: "[Alice](/u/1)" }]);
    const ctl = new AbortController();
    const aborted = s.choices({ trigger: "@", query: "b", start: 3 }, ctl.signal);
    ctl.abort();
    expect(await aborted).toBeNull();
  });
});

function picks(): Page {
  return {
    halyard: "2.1",
    path: "/t/1",
    title: "Task",
    position: "1",
    blocks: [
      { id: "in:due", type: "halyard.input@1", label: "Due", props: { name: "due", input: "date", value: "2026-12-12" } },
      {
        id: "in:tags",
        type: "halyard.input@1",
        label: "Tags",
        props: { name: "tags", input: "multichoice", values: ["b"], choices: [{ value: "a", label: "A" }, { value: "b", label: "B" }, { value: "c", label: "C" }] },
      },
      { id: "in:ro", type: "halyard.input@1", label: "Fixed", props: { name: "ro", input: "multichoice", readonly: true, values: ["a"], choices: [{ value: "a", label: "A" }] } },
    ],
    markup: [{ id: "f", kind: "halyard.form@1", label: "Details", start: "in:due", end: "in:ro" }],
    actions: [{ id: "save", kind: "submit", label: "Save", commit: "change", form: "f", scope: { level: "markup", target: "f" } }],
  };
}

describe("registered date and multichoice controls", () => {
  let server: FakeServer;
  let app: HalyardAppElement;
  let seen: Map<string, InputControl>;
  const wrap = (id: string): HTMLElement => app.querySelector<HTMLElement>(`.hy-custom-input[data-hy-input="${id}"]`)!;

  async function mount(): Promise<void> {
    server.page = picks();
    seen = new Map();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    const draw: InputRenderer = (c) => {
      seen.set(c.part, c);
      return html`<input class="own" id=${c.id} type="text" .value=${c.value} />`;
    };
    app.renderers = new Renderers().input("date", draw).input("multichoice", (c) => {
      seen.set(c.part, c);
      return html`<button class="own" id=${c.id} type="button" aria-labelledby=${c.labelId}>${c.values.join(", ")}</button>`;
    });
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
  }

  beforeEach(() => {
    server = new FakeServer();
    vi.stubGlobal("fetch", server.fetch);
  });

  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
  });

  it("hands over the value form of the type and names the control with the label", async () => {
    await mount();
    expect(seen.get("in:due")!.value).toBe("2026-12-12");
    expect(seen.get("in:due")!.values).toEqual([]);
    expect(seen.get("in:tags")!.values).toEqual(["b"]);
    const tags = seen.get("in:tags")!;
    // A list control may be a group, so the label has no for: the control points at it.
    const label = app.querySelector(`#${CSS.escape(tags.labelId)}`)!;
    expect(label.localName).toBe("span");
    expect(label.textContent).toContain("Tags");
    expect(app.querySelector(`[for="${CSS.escape(tags.id)}"]`)).toBeNull();
    // A read-only multichoice keeps the core display, named as a group.
    expect(seen.has("in:ro")).toBe(false);
    expect(app.querySelector('[data-hy-input="in:ro"][type=checkbox]')).not.toBeNull();
    // Only text-like controls are typing for a form that applies as the user types.
    expect(wrap("in:due").hasAttribute("data-hy-typing")).toBe(false);
    expect(wrap("in:tags").hasAttribute("data-hy-typing")).toBe(false);
  });

  it("sends a list from a multichoice control, ignores a load of the shown list and values of the wrong form", async () => {
    await mount();
    const tags = seen.get("in:tags")!;
    tags.setValues(["b"]);
    tags.set("b");
    tags.setValues([1 as unknown as string]);
    tags.setValues("ab" as unknown as string[]);
    tags.keep();
    await settle(app);
    expect(server.submits).toEqual([]);
    seen.get("in:tags")!.setValues(["a", "b"]);
    seen.get("in:tags")!.keep();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ tags: ["a", "b"] }]);
  });

  it("keeps choice values only, once each, in choice order", async () => {
    await mount();
    const tags = seen.get("in:tags")!;
    // The shown list in another order, or doubled, is no edit.
    tags.setValues(["b", "b"]);
    tags.keep();
    await settle(app);
    expect(server.submits).toEqual([]);
    seen.get("in:tags")!.setValues(["c", "zz", "a", "c"]);
    seen.get("in:tags")!.keep();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ tags: ["a", "c"] }]);
  });

  it("drops a list draft on Escape", async () => {
    await mount();
    seen.get("in:tags")!.setValues(["a"]);
    await settle(app);
    const esc = key(wrap("in:tags").querySelector("button")!, "Escape");
    expect(esc.defaultPrevented).toBe(true);
    await settle(app);
    seen.get("in:tags")!.keep();
    await settle(app);
    expect(server.submits).toEqual([]);
  });

  it("applies a form that refines its own page at once when a date or list is set", async () => {
    const page = picks();
    page.actions = [{ id: "q", kind: "open", label: "Filter", form: "f", scope: { level: "markup", target: "f" }, to: "/t/1", intent: "replace" }];
    server.page = page;
    seen = new Map();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    const draw: InputRenderer = (c) => (seen.set(c.part, c), html`<button class="own" id=${c.id} type="button">x</button>`);
    app.renderers = new Renderers().input("date", draw).input("multichoice", draw);
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      seen.get("in:tags")!.setValues(["a"]);
      seen.get("in:due")!.set("2026-12-24");
    } finally {
      vi.useRealTimers();
    }
    await settle(app);
    // No pause: the debounce timer was never run.
    expect(server.fetched.filter((p) => p.includes("?")).at(-1)).toBe("/t/1?due=2026-12-24&tags=a&ro=a");
  });

  it("leaves the server's own date to the server", async () => {
    const page = picks();
    (page.blocks[0]!.props as Record<string, unknown>).value = "2026-1-5";
    server.page = page;
    await mount();
    server.page = page;
    seen.get("in:tags")!.setValues(["a"]);
    seen.get("in:tags")!.keep();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ tags: ["a"] }]);
  });

  it("does not take a date or multichoice control's inner input events as the value", async () => {
    await mount();
    const own = wrap("in:due").querySelector<HTMLInputElement>("input.own")!;
    own.value = "24-12-2026";
    own.dispatchEvent(new Event("input", { bubbles: true }));
    own.dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await settle(app);
    expect(server.submits).toEqual([]);
  });

  it("sends a date the control sets, and never text that is not a date", async () => {
    await mount();
    seen.get("in:due")!.set("31-02-2026");
    seen.get("in:due")!.keep();
    await settle(app);
    expect(server.submits).toEqual([]);
    expect(app.querySelector(".hy-error")?.textContent).toBe("Enter a valid date.");
    seen.get("in:due")!.setValues(["2026-12-24"]);
    seen.get("in:due")!.set("2026-12-24");
    seen.get("in:due")!.keep();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ due: "2026-12-24" }]);
  });
});

describe("a registered app type control", () => {
  let server: FakeServer;
  let app: HalyardAppElement;
  let seen: Map<string, InputControl>;

  beforeEach(async () => {
    server = new FakeServer();
    server.page = {
      halyard: "2.1",
      path: "/t/1",
      title: "Task",
      position: "1",
      blocks: [
        { id: "in:col", type: "halyard.input@1", label: "Colour", props: { name: "col", input: "acme.color", value: "red" },
          decor: [{ name: "acme.mark@1", props: { mark: "x" } }] },
        { id: "in:fix", type: "halyard.input@1", label: "Fixed", props: { name: "fix", input: "acme.color", value: "blue", readonly: true } },
        { id: "in:note", type: "halyard.input@1", label: "Note", props: { name: "note", value: "" } },
      ],
      markup: [{ id: "f", kind: "halyard.form@1", label: "Details", start: "in:col", end: "in:note" }],
      actions: [{ id: "save", kind: "submit", label: "Save", weight: "main", form: "f", scope: { level: "markup", target: "f" } }],
    };
    vi.stubGlobal("fetch", server.fetch);
    seen = new Map();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers().input("acme.color", (c) => {
      seen.set(c.part, c);
      return html`<span class="swatch" id=${c.id}>${c.value}</span>`;
    });
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
  });

  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
  });

  it("draws a read-only input of the type too, and lets it change nothing", async () => {
    expect(seen.get("in:col")!.readonly).toBe(false);
    const fix = seen.get("in:fix")!;
    expect(fix.readonly).toBe(true);
    expect(app.querySelector('[data-hy-input="in:fix"] .swatch')?.textContent).toBe("blue");
    fix.set("green");
    fix.keep();
    seen.get("in:col")!.set("pink");
    await settle(app);
    (app.querySelector(".hy-form .hy-buttons button") as HTMLButtonElement).click();
    await settle(app);
    expect(server.submits.at(-1)?.values).toEqual({ col: "pink", fix: "blue", note: "" });
  });

  it("gets only the decorations the client draws (spec 6.5, 20.3)", () => {
    expect(seen.get("in:col")!.decor).toEqual([]);
    expect(seen.get("in:fix")!.decor).toEqual([]);
  });

  it("marks an input without a value as empty", () => {
    const wrapper = (id: string): Element => app.querySelector(`[data-hy-input="${id}"]`)!.closest(".hy-input")!;
    expect(wrapper("in:note").classList.contains("hy-empty")).toBe(true);
    expect(wrapper("in:col").classList.contains("hy-empty")).toBe(false);
  });
});
