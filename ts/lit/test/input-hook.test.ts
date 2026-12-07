import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import { html } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers, type InputControl, type InputRenderer } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/t/1", nav: [{ label: "Task", path: "/t/1" }] };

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
      ? [{ id: "save", kind: "submit", label: "Save", commit: "change", scope: { level: "markup", target: "f" } }]
      : [{ id: "save", kind: "submit", label: "Save", weight: "main", scope: { level: "markup", target: "f" } }],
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
  it("accepts text and longtext with markdown or an app format, and refuses other core types", () => {
    const r = new Renderers();
    const draw: InputRenderer = () => html``;
    expect(() => r.input("text", draw)).not.toThrow();
    expect(() => r.input("longtext", draw)).not.toThrow();
    expect(() => r.input("longtext", draw, { format: "markdown" })).not.toThrow();
    expect(() => r.input("longtext", draw, { format: "x-acme" })).not.toThrow();
    expect(() => r.input("acme.color", draw)).not.toThrow();
    for (const [type, format] of [["choice"], ["relation"], ["file"], ["boolean"], ["date"], ["number"], ["multichoice"], ["longtext", "html"], ["longtext", "x-"], ["text", "markdown"], ["acme.color", "markdown"]] as const)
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
