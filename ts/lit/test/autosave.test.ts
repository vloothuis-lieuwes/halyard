import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { colorInput, Renderers } from "../src/index.js";
import { SLOW_SAVE_MS } from "../src/context.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/t/1" };

function detail(): Page {
  return {
    halyard: "2.1",
    path: "/t/1",
    title: "Task",
    position: "1",
    blocks: [
      { id: "in:title", type: "halyard.input@1", label: "Title", props: { name: "title", value: "Fix login", required: true } },
      {
        id: "in:status",
        type: "halyard.input@1",
        label: "Status",
        props: { name: "status", input: "choice", value: "open", choices: [{ value: "open", label: "Open" }, { value: "done", label: "Done" }] },
      },
      { id: "in:note", type: "halyard.input@1", label: "Note", props: { name: "note", input: "longtext" } },
    ],
    markup: [{ id: "f", kind: "halyard.form@1", label: "Details", start: "in:title", end: "in:note", v: { title: "t1", status: "s1" } }],
    actions: [
      { id: "save", kind: "submit", label: "Save", commit: "change", touches: ["title", "status"], form: "f", scope: { level: "markup", target: "f" } },
      { id: "delete", kind: "submit", label: "Delete", weight: "danger", form: "f", scope: { level: "markup", target: "f" } },
    ],
  };
}

class FakeServer {
  page = detail();
  submits: Submit[] = [];
  fetches = 0;
  /** Submits wait for this, when set. */
  gate: Promise<void> | null = null;
  answer = (_s: Submit): Outcome => ({ outcome: "stored" });

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page":
        this.fetches++;
        return json(this.page);
      case "/h/stream":
        return new Response(null, { status: 204 });
      case "/h/submit": {
        const s = JSON.parse(String(init?.body)) as Submit;
        this.submits.push(s);
        if (this.gate) await this.gate;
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

function type(el: HTMLInputElement | HTMLTextAreaElement, v: string): void {
  el.value = v;
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

function leave(el: Element): void {
  el.dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
}

function key(el: Element, k: string): KeyboardEvent {
  const e = new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true });
  el.dispatchEvent(e);
  return e;
}

function pick(el: HTMLSelectElement, v: string): void {
  el.value = v;
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

describe("autosave forms (spec 6.5.4)", () => {
  let server: FakeServer;
  let app: HalyardAppElement;
  const input = (name: string): HTMLInputElement => app.querySelector<HTMLInputElement>(`[data-hy-input="in:${name}"]`)!;

  beforeEach(async () => {
    server = new FakeServer();
    vi.stubGlobal("fetch", server.fetch);
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
  });

  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
  });

  async function conditional() {
    app.remove();
    server.page.actions![0]!.props = { "example.delivery": true };
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers().formPresentation("example.delivery", (_, values) =>
      new Map([["note", values.get("title") === "Deliver" ? "required" : "hidden"]]));
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
  }

  it("reacts to an autosave draft and restores visibility on Escape without a write", async () => {
    await conditional();
    expect(input("note").closest("[hidden]")).not.toBeNull();
    type(input("title"), "Deliver");
    await settle(app);
    expect(input("note").closest("[hidden]")).toBeNull();
    key(input("title"), "Escape");
    await settle(app);
    expect(input("note").closest("[hidden]")).not.toBeNull();
    expect(server.submits).toHaveLength(0);
  });

  it("keeps an invalid autosave reachable when the rule would hide it", async () => {
    await conditional();
    type(input("title"), "Deliver");
    await settle(app);
    type(input("note"), "");
    leave(input("note"));
    await settle(app);
    expect(input("note").closest(".hy-input")?.querySelector(".hy-error")).not.toBeNull();
    type(input("title"), "Later");
    await settle(app);
    expect(input("note").closest("[hidden]")).toBeNull();
    expect(server.submits).toHaveLength(0);
  });

  it("folds only optional blanks on opted-in pages and reveals them without submitting", async () => {
    expect(app.querySelector(".hy-show-empty")).toBeNull();
    app.renderers.foldEmptyInputs = page => page.path === "/t/1";
    app.requestUpdate();
    await settle(app);
    const folded = () => app.querySelector("form[data-hy-fold-empty]");
    expect(folded()).not.toBeNull();
    expect(input("note").closest("[data-hy-optional-empty]")).not.toBeNull();
    expect(input("title").closest("[data-hy-optional-empty]")).toBeNull();
    app.querySelector<HTMLButtonElement>(".hy-show-empty")!.click();
    await settle(app);
    expect(folded()).toBeNull();
    expect(server.submits).toEqual([]);
  });

  it("draws no button for the autosave action, and keeps the form's other actions", () => {
    const buttons = [...app.querySelectorAll(".hy-form .hy-buttons button")].map((b) => b.textContent?.trim());
    expect(buttons).toEqual(["Delete"]);
    expect(app.querySelector("form.hy-form")?.getAttribute("autocomplete")).toBe("off");
    expect(app.querySelectorAll(".hy-input.hy-autosave").length).toBe(3);
  });

  it("sends one input with only its precondition when the user leaves it", async () => {
    type(input("title"), "Fix logout");
    expect(server.submits).toEqual([]);
    leave(input("title"));
    await settle(app);
    expect(server.submits).toHaveLength(1);
    expect(server.submits[0]).toMatchObject({ action: "save", subject: "f", values: { title: "Fix logout" }, preconditions: { title: "t1" } });
    expect(Object.keys(server.submits[0]!.values!)).toEqual(["title"]);
    expect(app.querySelector('[data-hy-input="in:title"]')?.closest(".hy-input")?.querySelector(".hy-save-state")?.textContent).toBe("");
  });

  it("says that it is saving only when a change waits long", async () => {
    let open = (): void => undefined;
    server.gate = new Promise((r) => (open = r));
    const mark = (): string | null | undefined => app.querySelector('[data-hy-input="in:title"]')?.closest(".hy-input")?.querySelector(".hy-save-state")?.textContent;
    type(input("title"), "Fix logout");
    leave(input("title"));
    await settle(app);
    expect(server.submits).toHaveLength(1);
    expect(mark()).toBe("");
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(true);
    await new Promise((r) => setTimeout(r, SLOW_SAVE_MS));
    await settle(app);
    expect(mark()).toBe("Saving…");
    open();
    await settle(app);
    expect(mark()).toBe("");
  });

  it("drops the draft and the problem of an input that became readonly", async () => {
    server.answer = () => ({ outcome: "refused", refused: [{ code: "invalid", detail: "No." }] });
    type(input("title"), "x");
    leave(input("title"));
    await settle(app);
    expect(app.querySelector(".hy-error")?.textContent).toBe("No.");
    const p = detail();
    p.position = "p9";
    p.blocks.find((b) => b.id === "in:title")!.props!["readonly"] = true;
    server.page = p;
    server.answer = () => ({ outcome: "stored", frame: { position: "p9", page: p } });
    pick(app.querySelector<HTMLSelectElement>('[data-hy-input="in:status"]')!, "done");
    await settle(app);
    expect(app.querySelector(".hy-error")).toBeNull();
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(false);
  });

  it("hides an input's label that equals its form's label, and keeps it as the name (spec 6.5)", async () => {
    const p = detail();
    p.position = "p8";
    p.markup![0]!.label = "Note";
    server.answer = () => ({ outcome: "stored", frame: { position: "p8", page: p } });
    const label = (): HTMLLabelElement => app.querySelector<HTMLLabelElement>(`label[for="${input("note").id}"]`)!;
    expect(label().classList.contains("hy-visually-hidden")).toBe(false);
    pick(app.querySelector<HTMLSelectElement>('[data-hy-input="in:status"]')!, "done");
    await settle(app);
    expect(label().classList.contains("hy-visually-hidden")).toBe(true);
    expect(label().textContent).toBe("Note");
  });

  it("sends nothing when the user leaves an input without a change", async () => {
    leave(input("title"));
    type(input("title"), "Fix login");
    leave(input("title"));
    await settle(app);
    expect(server.submits).toEqual([]);
  });

  it("sends once for Enter and the leave that follows", async () => {
    type(input("title"), "Fix logout");
    expect(key(input("title"), "Enter").defaultPrevented).toBe(true);
    leave(input("title"));
    await settle(app);
    expect(server.submits).toHaveLength(1);
  });

  it("keeps a pick at once", async () => {
    pick(app.querySelector<HTMLSelectElement>('[data-hy-input="in:status"]')!, "done");
    await settle(app);
    expect(server.submits).toHaveLength(1);
    expect(server.submits[0]).toMatchObject({ values: { status: "done" }, preconditions: { status: "s1" } });
  });

  it("keeps a choice changed by keys on leaving, not at once", async () => {
    const sel = app.querySelector<HTMLSelectElement>('[data-hy-input="in:status"]')!;
    key(sel, "ArrowDown");
    pick(sel, "done");
    await settle(app);
    expect(server.submits).toEqual([]);
    leave(sel);
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ status: "done" }]);
  });

  it("keeps a date on leaving, not on each change", async () => {
    server.page.blocks.push({ id: "in:due", type: "halyard.input@1", label: "Due", props: { name: "due", input: "date" } });
    server.page.markup![0]!.end = "in:due";
    app.remove();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    const due = input("due");
    for (const v of ["0002-01-01", "2026-01-01"]) {
      type(due, v);
      due.dispatchEvent(new Event("change", { bubbles: true }));
    }
    await settle(app);
    expect(server.submits).toEqual([]);
    leave(due);
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ due: "2026-01-01" }]);
  });

  it("keeps an app control on a pick and on leaving its text", async () => {
    server.page.blocks.push({ id: "in:accent", type: "halyard.input@1", label: "Accent", props: { name: "accent", input: "acme.color", value: "#000000" } });
    server.page.markup![0]!.end = "in:accent";
    app.remove();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers().input("acme.color", colorInput);
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    const text = app.querySelector<HTMLInputElement>("hy-color input[type=text]")!;
    type(text, "#111111");
    await settle(app);
    expect(server.submits).toEqual([]);
    leave(text);
    await settle(app);
    app.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!.click();
    await settle(app);
    const picker = app.querySelector<HTMLInputElement>("hy-color input[type=color]")!;
    picker.value = "#abcdef";
    app.querySelector<HTMLButtonElement>('button[aria-label="Use Accent color"]')!.click();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ accent: "#111111" }, { accent: "#abcdef" }]);
  });

  it("sends a revert to the page value while a change waits", async () => {
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    const sel = app.querySelector<HTMLSelectElement>('[data-hy-input="in:status"]')!;
    pick(sel, "done");
    await settle(app);
    pick(sel, "open");
    open();
    await settle(app);
    expect(server.submits.map((s) => s.values)).toEqual([{ status: "done" }, { status: "open" }]);
  });

  it("sends a longtext input on leaving, not on Enter", async () => {
    const note = app.querySelector<HTMLTextAreaElement>('[data-hy-input="in:note"]')!;
    type(note, "a");
    key(note, "Enter");
    await settle(app);
    expect(server.submits).toEqual([]);
    leave(note);
    await settle(app);
    // No token for note: it is sent without a precondition.
    expect(server.submits[0]).toMatchObject({ values: { note: "a" } });
    expect(server.submits[0]!.preconditions).toBeUndefined();
  });

  it("drops the draft on Escape", async () => {
    type(input("title"), "Fix logout");
    const e = key(input("title"), "Escape");
    expect(e.defaultPrevented).toBe(true);
    await settle(app);
    expect(input("title").value).toBe("Fix login");
    leave(input("title"));
    await settle(app);
    expect(server.submits).toEqual([]);
  });

  it("does not send a required input with no value", async () => {
    type(input("title"), "");
    leave(input("title"));
    await settle(app);
    expect(server.submits).toEqual([]);
    expect(app.querySelector(".hy-input.hy-invalid .hy-error")).not.toBeNull();
  });

  it("shows a refusal at the input and keeps the draft", async () => {
    server.answer = () => ({ outcome: "refused", refused: [{ code: "invalid", path: "/values/title", detail: "Too long." }] });
    type(input("title"), "Fix logout");
    leave(input("title"));
    await settle(app);
    const box = input("title").closest(".hy-input")!;
    expect(box.querySelector(".hy-error")?.textContent).toBe("Too long.");
    expect(input("title").value).toBe("Fix logout");
    // Leaving again without an edit does not send the refused value again.
    leave(input("title"));
    await settle(app);
    expect(server.submits).toHaveLength(1);
  });

  it("drops the draft and fetches the page on stale", async () => {
    server.answer = () => ({ outcome: "refused", refused: [{ code: "stale", path: "/fields/title", detail: "Changed by someone else." }] });
    const before = server.fetches;
    type(input("title"), "Fix logout");
    leave(input("title"));
    server.page.blocks[0]!.props = { name: "title", value: "Fix sign-in", required: true };
    await settle(app);
    expect(server.fetches).toBeGreaterThan(before);
    expect(input("title").value).toBe("Fix sign-in");
    expect(input("title").closest(".hy-input")?.querySelector(".hy-error")?.textContent).toBe("Changed by someone else.");
  });

  it("ignores navigation on a stored change", async () => {
    server.answer = () => ({ outcome: "stored", to: "/elsewhere" });
    type(input("title"), "Fix logout");
    leave(input("title"));
    await settle(app);
    expect(app.querySelector(".hy-title")?.textContent?.trim()).toBe("Task");
  });
});
