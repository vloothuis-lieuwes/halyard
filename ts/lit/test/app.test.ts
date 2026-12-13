import { afterEach, onTestFinished, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import { html } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { colorInput, Renderers } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list" };

function pages(): Record<string, Page> {
  return {
    "/list": {
      halyard: "2.1",
      path: "/list",
      title: "List",
      position: "1",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: '<img src=x onerror="alert(1)">', props: { text: "‮evil" } },
        { id: "in:q", type: "halyard.input@1", label: "Search", props: { name: "q" } },
      ],
      markup: [{ id: "f:filter", kind: "halyard.form@1", label: "Filter", start: "in:q", end: "in:q" }],
      actions: [
        { id: "add", kind: "open", label: "Add", scope: { level: "page" }, to: "/new", intent: "task" },
        { id: "evil", kind: "open", label: "Evil", scope: { level: "page" }, to: "//evil.test/x" },
        { id: "filter", kind: "open", label: "Filter", form: "f:filter", scope: { level: "markup", target: "f:filter" }, to: "/list", intent: "replace" },
        { id: "open", kind: "open", label: "Open", scope: { level: "page" }, to: "/item" },
      ],
    },
    "/item": { halyard: "2.1", path: "/item", title: "Item", position: "1", blocks: [] },
    "/new": {
      halyard: "2.1",
      path: "/new",
      title: "New item",
      position: "1",
      blocks: [{ id: "in:name", type: "halyard.input@1", label: "Name", props: { name: "name" } }],
      markup: [{ id: "f:new", kind: "halyard.form@1", label: "New item", start: "in:name", end: "in:name" }],
      actions: [
        { id: "save", kind: "submit", label: "Save", scope: { level: "page" } },
        { id: "name", kind: "submit", label: "Name", weight: "main", form: "f:new", scope: { level: "markup", target: "f:new" } },
        { id: "cancel", kind: "dismiss", label: "Cancel", scope: { level: "page" } },
      ],
    },
  };
}

class FakeServer {
  pages = pages();
  submits: Submit[] = [];
  answer: (s: Submit) => Promise<Outcome> = async () => ({ outcome: "stored" });

  auth: (string | null)[] = [];
  forbidden = new Set<string>();
  /** Page fetches wait for this, when set. */
  gate: Promise<void> | null = null;
  /** The status of stream requests. */
  streamStatus = 204;

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
    this.auth.push(new Headers(init?.headers).get("Authorization"));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page": {
        if (this.gate) await this.gate;
        if (this.forbidden.has(u.searchParams.get("path") ?? "")) return json({ code: "forbidden", detail: "No access." }, 403);
        const p = this.pages[u.searchParams.get("path") ?? ""];
        return p ? json(p) : json({ code: "not_found" }, 404);
      }
      case "/h/stream":
        return new Response(null, { status: this.streamStatus });
      case "/h/submit": {
        const s = JSON.parse(String(init?.body)) as Submit;
        this.submits.push(s);
        return json(await this.answer(s));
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

function menuItem(app: HalyardAppElement, scope: Element | Document, label: string): HTMLButtonElement {
  const b = [...scope.querySelectorAll<HTMLButtonElement>(".hy-menu-item")].find((x) => x.textContent?.trim() === label);
  if (!b) throw new Error(`no menu item ${label} in ${app.innerHTML.slice(0, 2000)}`);
  return b;
}

/** Gives page p a form "f:new" over one input block per entry of inputs. */
function setInputs(p: Page, inputs: { label: string; props: Record<string, unknown> }[]): void {
  p.blocks = inputs.map((x) => ({ id: `in:${String(x.props.name)}`, type: "halyard.input@1", label: x.label, props: x.props }));
  p.markup = [{ id: "f:new", kind: "halyard.form@1", label: "New item", start: p.blocks[0]!.id, end: p.blocks.at(-1)!.id }];
}

/** Types v into el as the user does. */
function type(el: HTMLInputElement | HTMLTextAreaElement, v: string): void {
  el.value = v;
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

/** The button of a form action, drawn after the form's blocks. */
function formButton(form: Element, label: string): HTMLButtonElement {
  const b = [...form.querySelectorAll<HTMLButtonElement>(":scope > .hy-buttons > button")].find((x) => x.textContent?.trim() === label);
  if (!b) throw new Error(`no form button ${label} in ${form.innerHTML.slice(0, 2000)}`);
  return b;
}

/** Opens the task page "/new" and returns its form. */
async function openNew(app: HalyardAppElement): Promise<HTMLFormElement> {
  menuItem(app, app.querySelector(".hy-header")!, "Add").click();
  await settle(app);
  return app.querySelector<HTMLFormElement>("dialog.hy-task form.hy-form")!;
}

function dirty(app: HalyardAppElement): boolean {
  return (app as unknown as { dirtyForms: Set<string> }).dirtyForms.size > 0;
}

function titles(app: HalyardAppElement): string[] {
  return [...app.querySelectorAll(".hy-title")].map((h) => h.textContent!.trim());
}

describe("<halyard-app>", () => {
  let server: FakeServer;
  let app: HalyardAppElement;

  beforeEach(async () => {
    server = new FakeServer();
    vi.stubGlobal("fetch", server.fetch);
    if (!HTMLDialogElement.prototype.showModal) {
      HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
        this.setAttribute("open", "");
      };
    }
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
    vi.restoreAllMocks();
  });

  it("never shows or announces the id of an unlabelled block (spec 3)", async () => {
    vi.spyOn(console, "debug").mockImplementation(() => {});
    server.pages["/item"] = {
      halyard: "2.1",
      path: "/item",
      title: "Item",
      position: "1",
      blocks: [
        { id: "zz-entry", type: "halyard.entry@1", props: { text: "Body text" } },
        { id: "zz-odd", type: "acme.unknown@1" },
        { id: "zz-in", type: "halyard.input@1", props: { name: "zz-name" } },
        { id: "zz-rel", type: "halyard.input@1", label: "Project", props: { name: "project", input: "relation", source: "/pick", value: "zz-value", readonly: true } },
        { id: "zz-rel2", type: "halyard.input@1", label: "Owner", props: { name: "owner", input: "relation", source: "/pick", value: "zz-owner", choices: [{ value: "zz-owner", label: "" }] } },
      ],
      markup: [{ id: "f:x", kind: "halyard.form@1", label: "Edit", start: "zz-in", end: "zz-rel2" }],
      actions: [
        { id: "go", kind: "open", label: "Go", scope: { level: "block", target: "zz-entry" }, to: "/list" },
        { id: "save", kind: "submit", label: "Save", form: "f:x", scope: { level: "markup", target: "f:x" } },
      ],
      links: [{ id: "l1", kind: "halyard.related@1", from: "zz-entry", to: "zz-odd" }],
    };
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    const main = app.querySelector("main") ?? app;
    expect(main.textContent).toContain("Body text");
    expect(main.textContent).not.toMatch(/zz-/);
    const named = [...main.querySelectorAll("*")].map((e) => `${e.getAttribute("aria-label") ?? ""} ${e.getAttribute("title") ?? ""} ${e instanceof HTMLInputElement || e instanceof HTMLTextAreaElement ? e.value : ""}`).join(" ");
    expect(named).not.toMatch(/zz-/);
    expect(main.querySelector<HTMLInputElement>('[data-hy-input="zz-rel"]')!.value).toBe("Selected item");
    // An editable relation whose value has no label shows the neutral text as a placeholder, so it is never searched for.
    const rel = main.querySelector('hy-relation[data-hy-input="zz-rel2"] input')!;
    expect((rel as HTMLInputElement).value).toBe("");
    expect(rel.getAttribute("placeholder")).toBe("Selected item");
    expect(main.querySelector(".hy-open")!.getAttribute("aria-label")).toBe("Go: Item");
    // Its row runs the only action, so it has no menu that repeats it.
    expect(main.querySelector('[data-hy-id="zz-entry"] .hy-menu')).toBeNull();
    expect(main.querySelector('label[for] .hy-visually-hidden')!.textContent).toBe("Field");
  });

  it("shows no live state, and a notice once the stream fails", async () => {
    expect(app.querySelector(".hy-badge")).toBeNull();
    expect(app.querySelector(".hy-lost")).toBeNull();
    server.streamStatus = 503;
    await openNew(app);
    await settle(app);
    const notice = app.querySelector(".hy-lost");
    expect(notice?.textContent).toContain("Not up to date");
    expect(notice?.querySelector("button")?.textContent).toBe("Try again");
    expect(app.textContent).not.toContain("Live");
  });

  it("draws page facts after the title: pills by tone, neutral label and value, actions as buttons", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    server.pages["/item"] = {
      ...server.pages["/item"]!,
      facts: [
        { label: "Status", value: "In review", tone: "waiting", action: "status" },
        { label: "Deadline", value: "3 dec. 2026" },
        { label: "Owner", value: "‮Ann", tone: "purple", action: "nope" },
        { label: "Dropped", value: "" },
      ],
      actions: [{ id: "status", kind: "open", label: "Change status", scope: { level: "page" }, to: "/list" }],
    };
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    const heading = app.querySelector(".hy-header .hy-heading")!;
    expect(heading.firstElementChild?.classList.contains("hy-title")).toBe(true);
    const facts = [...heading.querySelectorAll<HTMLElement>(".hy-facts > .hy-fact")];
    expect(facts.map((f) => f.getAttribute("aria-label"))).toEqual(["Status, In review", "Deadline, 3 dec. 2026", "Owner,  Ann"]);
    const [status, deadline, owner] = facts as [HTMLElement, HTMLElement, HTMLElement];
    expect(status.tagName).toBe("BUTTON");
    expect(status.classList.contains("hy-fact-pill")).toBe(true);
    expect(status.classList.contains("hy-tone-waiting")).toBe(true);
    expect(status.textContent?.trim()).toBe("In review");
    expect(status.title).toBe("Status: Change status");
    expect(deadline.tagName).toBe("SPAN");
    expect(deadline.classList.contains("hy-fact-pill")).toBe(false);
    expect(deadline.querySelector(".hy-fact-label")?.textContent).toBe("Deadline");
    expect(deadline.textContent?.replace(/\s+/g, " ").trim()).toBe("Deadline 3 dec. 2026");
    // An unknown tone reads as neutral, and an action naming no page action gives plain text.
    expect(owner.tagName).toBe("SPAN");
    expect(owner.classList.contains("hy-fact-pill")).toBe(false);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining("/facts/2/action: value"));
    // Problems are logged once per page position, not on every frame.
    const logged = warn.mock.calls.length;
    app.requestUpdate();
    await settle(app);
    expect(warn.mock.calls.length).toBe(logged);
    // While the next page loads, the held page's facts run nothing.
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    status.click();
    await settle(app);
    expect(titles(app)).toEqual(["Item"]);
    const heldStatus = app.querySelector<HTMLElement>('.hy-header .hy-fact[aria-label="Status, In review"]')!;
    expect(heldStatus.tagName).toBe("SPAN");
    expect(heldStatus.textContent?.trim()).toBe("Status, In review");
    open();
    server.gate = null;
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-facts")).toBeNull();
  });

  it("keeps the sending badge apart from the facts", async () => {
    server.pages["/new"]!.facts = [{ label: "Status", value: "Draft", tone: "info" }];
    let release!: () => void;
    server.answer = () => new Promise((r) => (release = () => r({ outcome: "stored" })));
    await openNew(app);
    menuItem(app, app.querySelector("dialog.hy-task .hy-header")!, "Save").click();
    await settle(app);
    const header = app.querySelector("dialog.hy-task .hy-header")!;
    expect(header.querySelector(".hy-sending")).not.toBeNull();
    expect(header.querySelector(".hy-facts .hy-sending")).toBeNull();
    expect(header.querySelector(".hy-facts")?.textContent?.trim()).toBe("Status, Draft");
    expect(header.querySelector(".hy-facts .hy-visually-hidden")?.textContent).toBe("Status, ");
    release();
    await settle(app);
  });

  it("shows server text as text only", () => {
    expect(app.querySelector("img")).toBeNull();
    expect(app.textContent).toContain('<img src=x onerror="alert(1)">');
    const text = app.querySelector(".hy-text bdi");
    expect(text?.textContent).toBe("‮evil");
  });

  it("leaves out a form label that repeats the page title, and keeps it as the form's name", async () => {
    server.pages["/new"]!.markup![0]!.label = " New item ";
    const form = await openNew(app);
    expect(form.getAttribute("aria-label")).toBe(" New item ");
    expect(form.querySelector(".hy-markup-header")).toBeNull();
    expect(titles(app)).toEqual(["List", "New item"]);
  });

  it("keeps a form's other actions when its label repeats the page title", async () => {
    server.pages["/new"]!.actions!.push({ id: "clear", kind: "dismiss", label: "Clear", scope: { level: "markup", target: "f:new" } });
    const form = await openNew(app);
    const header = form.querySelector(".hy-markup-header")!;
    expect(header.getAttribute("role")).toBeNull();
    expect(header.textContent).not.toContain("New item");
    expect(menuItem(app, header, "Clear")).toBeTruthy();
  });

  it("draws a form label that differs from the page title", async () => {
    server.pages["/new"]!.markup![0]!.label = "Details";
    const form = await openNew(app);
    expect(form.querySelector(".hy-markup-header[role=heading]")?.textContent?.trim()).toBe("Details");
  });

  it("draws a form's actions after its last block, and Enter runs its main action", async () => {
    setInputs(server.pages["/new"]!, [{ label: "Name", props: { name: "name", help: "Your full name." } }]);
    const form = await openNew(app);
    expect(form.querySelector(".hy-help")?.textContent).toBe("Your full name.");
    const buttons = form.querySelector(":scope > .hy-buttons")!;
    expect(buttons.previousElementSibling?.contains(form.querySelector("input"))).toBe(true);
    expect([...buttons.querySelectorAll("button")].map((b) => b.textContent?.trim())).toEqual(["Name"]);
    // A form action is not a header or menu action.
    expect(app.querySelector("dialog.hy-task .hy-header")?.textContent).not.toContain("Name");
    const input = form.querySelector<HTMLInputElement>("input")!;
    type(input, "Ada");
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "name", subject: "f:new", values: { name: "Ada" } });
  });

  it("shows a placeholder inside empty inputs and never submits it", async () => {
    const hint = '<b>"Beschrijving:"</b>';
    setInputs(server.pages["/new"]!, [
      { label: "Name", props: { name: "name", placeholder: hint } },
      { label: "Notes", props: { name: "notes", input: "longtext", placeholder: "Acceptatiecriteria:" } },
      { label: "Count", props: { name: "count", input: "number", placeholder: "3" } },
      { label: "Due", props: { name: "due", input: "date", placeholder: "yyyy-mm-dd" } },
      { label: "Code", props: { name: "code", readonly: true, placeholder: "none" } },
      { label: "Plain", props: { name: "plain" } },
    ]);
    const form = await openNew(app);
    const el = (name: string) => form.querySelector<HTMLInputElement>(`[data-hy-input="in:${name}"]`)!;
    expect(el("name").getAttribute("placeholder")).toBe(hint);
    expect(el("name").querySelector("b")).toBeNull();
    expect(el("name").value).toBe("");
    expect(el("notes").localName).toBe("textarea");
    expect(el("notes").getAttribute("placeholder")).toBe("Acceptatiecriteria:");
    expect(el("count").getAttribute("placeholder")).toBe("3");
    expect(el("due").getAttribute("placeholder")).toBe("yyyy-mm-dd");
    expect(el("code").hasAttribute("placeholder")).toBe(false);
    expect(el("plain").hasAttribute("placeholder")).toBe(false);
    form.querySelector<HTMLInputElement>("input")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    await settle(app);
    expect(Object.values(server.submits[0]!.values as Record<string, unknown>)).not.toContain(hint);
    expect(Object.values(server.submits[0]!.values as Record<string, unknown>)).not.toContain("Acceptatiecriteria:");
  });

  it("passes the placeholder to the colour control", async () => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color", placeholder: "#rrggbb" } }]);
    const form = await openNew(app);
    expect(form.querySelector('hy-color input[type="text"]')?.getAttribute("placeholder")).toBe("#rrggbb");
  });

  it("keeps what the user typed when a frame replaces the input block", async () => {
    const form = await openNew(app);
    const input = form.querySelector<HTMLInputElement>("input")!;
    type(input, "typed");
    server.answer = async () => ({
      outcome: "stored",
      frame: { position: "2", base: "1", patch: { blocks: [{ id: "in:name", type: "halyard.input@1", label: "Name", props: { name: "name", value: "server" } }] } },
    });
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    expect(form.querySelector<HTMLInputElement>("input")!.value).toBe("typed");
  });

  it("opens the page of a needs_input refusal as a task and shows no error", async () => {
    server.pages["/ask"] = { halyard: "2.1", path: "/ask", title: "Why", position: "1", blocks: [] };
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "needs_input", detail: "Say why." }], to: "/ask" });
    menuItem(app, await openNew(app).then(() => app.querySelector("dialog.hy-task")!), "Save").click();
    await settle(app);
    expect(titles(app).at(-1)).toBe("Why");
    expect(app.querySelector("dialog.hy-task .hy-title")?.textContent).toBe("Why");
    expect(app.querySelector(".hy-refused")).toBeNull();
  });

  it.each(["number", "color", "halyard.color", "a.b.c", "Acme.color"])("refuses %s as an input type a control may take", (type) => {
    expect(() => app.renderers.input(type, colorInput)).toThrow();
  });
  it("marks a longtext textarea with its format", async () => {
    setInputs(server.pages["/new"]!, [
      { label: "Body", props: { name: "body", input: "longtext", format: "markdown" } },
      { label: "Note", props: { name: "note", input: "longtext" } },
    ]);
    const form = await openNew(app);
    const areas = form.querySelectorAll<HTMLTextAreaElement>("textarea");
    expect(areas[0]!.dataset.hyFormat).toBe("markdown");
    expect(areas[1]!.hasAttribute("data-hy-format")).toBe(false);
  });
  it("falls back to text for an unregistered unknown input", async () => {
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color" } }]);
    const form = await openNew(app);
    expect(form.querySelector('input[type="text"]')).not.toBeNull();
    expect(form.querySelector('input[type="color"]')).toBeNull();
  });
  it.each([
    ["preview and cancel", "#123456", "#abcdef", false, false, "#123456"],
    ["unchanged apply", "#123456", "#123456", true, false, "#123456"],
    ["changed apply", "#123456", "#abcdef", true, true, "#abcdef"],
    ["padded text apply", " #123456 ", "#123456", true, true, "#123456"],
  ] as const)("%s protects only actual text edits", async (_case, initial, preview, apply, edited, expected) => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color", value: initial } }]);
    const form = await openNew(app);
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!.click();
    await settle(app);
    const colorDialog = form.querySelector<HTMLDialogElement>("dialog.hy-color-dialog")!;
    const picker = colorDialog.querySelector<HTMLInputElement>('input[type="color"]')!;
    picker.value = preview;
    picker.dispatchEvent(new Event("input", { bubbles: true }));
    picker.dispatchEvent(new Event("change", { bubbles: true }));
    expect(text.value).toBe(initial);
    const button = apply
      ? colorDialog.querySelector<HTMLButtonElement>('button[aria-label="Use Accent color"]')!
      : colorDialog.querySelector<HTMLButtonElement>(".hy-buttons button")!;
    button.click();
    await settle(app);
    expect(text.value).toBe(expected);
    expect(dirty(app)).toBe(edited);
  });
  it("submits an optional blank color as blank, not the native picker default", async () => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color" } }]);
    const form = await openNew(app);
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!.click();
    await settle(app);
    const picker = form.querySelector<HTMLInputElement>('input[type="color"]')!;
    picker.value = "#abcdef";
    picker.dispatchEvent(new Event("input", { bubbles: true }));
    picker.dispatchEvent(new Event("change", { bubbles: true }));
    expect(text.value).toBe("");
    form.querySelector<HTMLDialogElement>("dialog.hy-color-dialog")!
      .dispatchEvent(new Event("cancel", { cancelable: true }));
    await settle(app);
    expect(form.isConnected).toBe(true);
    expect(text.value).toBe("");
    formButton(form, "Name").click();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "" });
  });
  it("applies the unchanged black picker value to an empty field only on confirmation", async () => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color" } }]);
    const form = await openNew(app);
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    expect(text.value).toBe("");
    form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!.click();
    await settle(app);
    form.querySelector<HTMLButtonElement>('button[aria-label="Use Accent color"]')!.click();
    expect(text.value).toBe("#000000");
    formButton(form, "Name").click();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "#000000" });
  });
  it("shows a whitespace-padded HEX in the picker without changing submitted text", async () => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color" } }]);
    const form = await openNew(app);
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    const choose = form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!;
    type(text, " #6750A4 ");
    await settle(app);
    expect(text.value).toBe(" #6750A4 ");
    choose.click();
    await settle(app);
    const picker = form.querySelector<HTMLInputElement>('input[type="color"]')!;
    expect(picker.value).toBe("#6750a4");
    expect(text.hasAttribute("aria-describedby")).toBe(false);
    form.querySelector<HTMLDialogElement>("dialog.hy-color-dialog")!
      .dispatchEvent(new Event("cancel", { cancelable: true }));
    await settle(app);
    formButton(form, "Name").click();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: " #6750A4 " });
  });

  it("uses an explicitly registered color companion without replacing text authority", async () => {
    app.renderers.input("spectra.color", colorInput);
    setInputs(server.pages["/new"]!, [{ label: "Accent", props: { name: "color", input: "spectra.color", required: true } }]);
    const form = await openNew(app);
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    const choose = form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!;
    expect(text.value).toBe("");
    expect(form.textContent).toContain("No color selected.");
    const guidanceId = text.getAttribute("aria-describedby")!;
    expect(form.querySelector(`#${guidanceId}`)?.textContent).toBe("No color selected.");
    formButton(form, "Name").click();
    await settle(app);
    expect(server.submits).toHaveLength(0);
    expect(form.textContent).toContain("Fill this in.");
    type(text, "invalid");
    await settle(app);
    expect(text.value).toBe("invalid");
    expect(form.textContent).toContain("Enter a six-digit HEX color");
    expect(text.getAttribute("aria-describedby")).toBe(guidanceId);
    expect(form.querySelector(`#${guidanceId}`)?.textContent).toBe("Enter a six-digit HEX color or choose a color.");
    type(text, "#123456");
    await settle(app);
    choose.click();
    await settle(app);
    const picker = form.querySelector<HTMLInputElement>('input[type="color"]')!;
    expect(picker.getAttribute("aria-label")).toBe("Preview Accent color");
    expect(form.querySelector(`#${picker.getAttribute("aria-describedby")}`)?.textContent)
      .toBe("Choose a color, then select Use color to apply it.");
    expect(picker.value).toBe("#123456");
    expect(text.hasAttribute("aria-describedby")).toBe(false);
    expect(form.querySelector(`#${guidanceId}`)).toBeNull();
    picker.value = "#abcdef";
    picker.dispatchEvent(new Event("input", { bubbles: true }));
    expect(text.value).toBe("#123456");
    form.querySelector<HTMLButtonElement>('button[aria-label="Use Accent color"]')!.click();
    expect(text.value).toBe("#abcdef");
    formButton(form, "Name").click();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "#abcdef" });
  });

  it("draws the page menu as a labelled button, the main one when no main action is beside it", () => {
    const summary = app.querySelector<HTMLElement>(".hy-header summary.hy-menu-text");
    expect(summary?.textContent).toContain("Actions");
    expect(summary?.classList.contains("hy-main")).toBe(true);
  });

  it("opens a task as a dialog, sends the stack and follows a dismiss outcome", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    const dialog = app.querySelector("dialog.hy-task");
    expect(dialog?.hasAttribute("open")).toBe(true);
    expect(titles(app)).toEqual(["List", "New item"]);

    server.answer = async () => ({ outcome: "stored", dismiss: true, warnings: [{ code: "note", detail: "Saved." }] });
    menuItem(app, dialog!, "Save").click();
    await settle(app);
    expect(server.submits[0]!.stack).toEqual([{ path: "/list" }, { path: "/new", intent: "task" }]);
    expect(app.querySelector("dialog.hy-task")).toBeNull();
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-warnings")?.textContent).toContain("Saved.");
  });

  it("dismisses a task with its close button and a navigation-only dismiss", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>("dialog.hy-task .hy-close")!.click();
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Cancel").click();
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
  });

  it("ignores the navigation of a late outcome and shows its refusal as a notice", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    let release!: (o: Outcome) => void;
    server.answer = () => new Promise((r) => (release = r));
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>("dialog.hy-task .hy-close")!.click();
    await settle(app);
    release({ outcome: "refused", refused: [{ code: "invalid", detail: "No name." }], to: "/new" });
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-toast")?.textContent).toContain("No name.");
  });

  it("shows and announces the notice of a stored outcome as plain text", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    const timer = vi.spyOn(globalThis, "setTimeout");
    server.answer = async () => ({ outcome: "stored", dismiss: true, notice: "Saved <b>x</b>." });
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    const toast = app.querySelector(".hy-toasts[aria-live=polite] .hy-toast");
    expect(toast?.textContent).toContain("Saved <b>x</b>.");
    expect(toast?.querySelector("b")).toBeNull();
    expect(timer).toHaveBeenCalledWith(expect.any(Function), 8000);
  });

  it("does not announce the notice of a submit from a closed page", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    let release!: (o: Outcome) => void;
    server.answer = () => new Promise((r) => (release = r));
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>("dialog.hy-task .hy-close")!.click();
    await settle(app);
    release({ outcome: "stored", notice: "Saved." });
    await settle(app);
    expect(app.querySelector(".hy-toasts")?.textContent).not.toContain("Saved.");
  });

  it("refuses to follow a path to another origin", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    menuItem(app, app.querySelector(".hy-header")!, "Evil").click();
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    expect(warn).toHaveBeenCalled();
  });

  it("keeps screens and pending submits when the token changes", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    let release!: (o: Outcome) => void;
    server.answer = () => new Promise((r) => (release = r));
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    app.token = "t2";
    await settle(app);
    release({ outcome: "stored", dismiss: true });
    await settle(app);
    expect(app.querySelector(".hy-toast")).toBeNull();
    expect(titles(app)).toEqual(["List"]);
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    expect(server.auth.at(-1)).toBe("Bearer t2");
  });

  it("replaces the screen with a query form", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    server.pages["/list?q=x"] = { ...server.pages["/list"]!, path: "/list?q=x", title: "Filtered" };
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("form.hy-form")!;
    type(form.querySelector<HTMLInputElement>("input")!, "x");
    formButton(form, "Filter").click();
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(app.querySelector(".hy-back")).toBeNull();
  });

  it("updates a query form in place: no loading state, focus and caret kept", async () => {
    server.pages["/list"]!.actions = server.pages["/list"]!.actions!.map((a) => (a.id === "filter" ? { ...a, intent: undefined } : a));
    server.pages["/list?q=ab"] = { ...server.pages["/list"]!, path: "/list?q=ab", title: "Filtered" };
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const screen = app.querySelector(".hy-screen")!;
    const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    input.focus();
    type(input, "ab");
    input.setSelectionRange(1, 1);
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    formButton(input.form!, "Filter").click();
    input.focus();
    await settle(app);
    // The old page stays while the new one loads.
    expect(app.querySelector(".hy-loading")).toBeNull();
    expect(titles(app)).toEqual(["List"]);
    // Typing goes on while it loads.
    type(input, "abc");
    input.setSelectionRange(2, 2);
    open();
    server.gate = null;
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(app.querySelector(".hy-screen")).toBe(screen);
    expect(app.querySelector("form.hy-form input")).toBe(input);
    expect(document.activeElement).toBe(input);
    expect(input.value).toBe("abc");
    expect(input.selectionStart).toBe(2);
    // Replaced, not pushed: there is nothing to go back to but the stack below.
    expect(app.querySelector(".hy-back")).toBeNull();
  });

  it("ignores an older update in place that answers after a newer one (spec 10.1)", async () => {
    server.pages["/list"]!.actions = server.pages["/list"]!.actions!.map((a) => (a.id === "filter" ? { ...a, intent: undefined } : a));
    server.pages["/list?q=a"] = { ...server.pages["/list"]!, path: "/list?q=a", title: "A" };
    server.pages["/list?q=ab"] = { ...server.pages["/list"]!, path: "/list?q=ab", title: "AB" };
    const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    type(input, "a");
    formButton(input.form!, "Filter").click();
    await settle(app);
    server.gate = null;
    type(input, "ab");
    formButton(input.form!, "Filter").click();
    await settle(app);
    expect(titles(app)).toEqual(["AB"]);
    open();
    await settle(app);
    expect(titles(app)).toEqual(["AB"]);
    expect(input.value).toBe("ab");
  });

  it("applies a form that refines its own page while the user types", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      server.pages["/list?q=a"] = { ...server.pages["/list"]!, path: "/list?q=a", title: "Filtered" };
      const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
      type(input, "a");
      expect(titles(app)).toEqual(["List"]);
      vi.advanceTimersByTime(260);
    } finally {
      vi.useRealTimers();
    }
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
  });

  it("replaces the history entry for a query form", async () => {
    app.remove();
    server.pages["/list"]!.actions = server.pages["/list"]!.actions!.map((a) => (a.id === "filter" ? { ...a, intent: undefined } : a));
    history.replaceState(null, "", "/#/list");
    app = document.createElement("halyard-app");
    app.routing = "hash";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    server.pages["/list?q=x"] = { ...server.pages["/list"]!, path: "/list?q=x", title: "Filtered" };
    const push = vi.spyOn(history, "pushState");
    const replace = vi.spyOn(history, "replaceState");
    const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    type(input, "x");
    formButton(input.form!, "Filter").click();
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(push).not.toHaveBeenCalled();
    expect(replace).toHaveBeenCalled();
    expect(location.hash).toBe("#/list?q=x");
  });

  it("opens a query form for another page by its intent, so back returns", async () => {
    server.pages["/list"]!.actions = [{ id: "s", kind: "open", label: "Search", form: "f:filter", scope: { level: "markup", target: "f:filter" }, to: "/search" }];
    server.pages["/search?q=x"] = { halyard: "2.1", path: "/search?q=x", title: "Results", position: "1", blocks: [] };
    server.pages["/list"]!.actions.push({ id: "open", kind: "open", label: "Open", scope: { level: "page" }, to: "/item" });
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    type(input, "x");
    formButton(input.form!, "Search").click();
    await settle(app);
    expect(titles(app)).toEqual(["Results"]);
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
  });

  it("keeps the old page on view when a tab replaces the screen", async () => {
    server.pages["/item"] = { ...server.pages["/list"]!, path: "/item", title: "Other tab" };
    const screen = app.querySelector(".hy-screen")!;
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    (app as unknown as { screens: Map<string, { ctx: { open(p: string, m: string): void } }> }).screens.values().next().value!.ctx.open("/item", "replace");
    await settle(app);
    expect(app.querySelector(".hy-loading")).toBeNull();
    expect(titles(app)).toEqual(["List"]);
    open();
    server.gate = null;
    await settle(app);
    expect(titles(app)).toEqual(["Other tab"]);
    expect(app.querySelector(".hy-screen")).toBe(screen);
  });

  it("shows nothing new for a quick drill: no bar, no placeholder", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    expect(titles(app)).toEqual(["Item"]);
    expect(app.querySelector(".hy-loading")).toBeNull();
    expect(app.querySelector(".hy-progress-bar")!.hasAttribute("data-on")).toBe(false);
    expect(app.querySelector(".hy-page")!.hasAttribute("aria-busy")).toBe(false);
  });

  it("keeps the current page on view, inert and busy, while a drill loads, and shows the bar once it is slow", async () => {
    const screen = app.querySelector(".hy-screen")!;
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    // The current page stays, not a placeholder.
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-screen")).toBe(screen);
    expect(app.querySelector(".hy-loading")).toBeNull();
    const page = app.querySelector(".hy-page")!;
    expect(page.getAttribute("aria-busy")).toBe("true");
    expect(page.hasAttribute("inert")).toBe(true);
    const bar = app.querySelector(".hy-progress-bar")!;
    expect(bar.getAttribute("aria-hidden")).toBe("true");
    expect(bar.hasAttribute("data-on")).toBe(false);
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    // Slow: the bar shows, the page stays.
    expect(bar.hasAttribute("data-on")).toBe(true);
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-loading")).toBeNull();
    open();
    server.gate = null;
    await settle(app);
    expect(titles(app)).toEqual(["Item"]);
    expect(bar.hasAttribute("data-on")).toBe(false);
    expect(app.querySelector(".hy-page")!.hasAttribute("aria-busy")).toBe(false);
    expect(app.querySelector(".hy-page")!.hasAttribute("inert")).toBe(false);
  });

  it("opens a task once its page arrives, or with a placeholder once it is slow", async () => {
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    expect(app.querySelector("dialog.hy-task")).toBeNull();
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    expect(app.querySelector("dialog.hy-task .hy-loading")).not.toBeNull();
    open();
    server.gate = null;
    await settle(app);
    expect(app.querySelector("dialog.hy-task .hy-loading")).toBeNull();
    expect(titles(app)).toEqual(["List", "New item"]);
  });

  it("shows a refusal that names an input next to it, and keeps the values", async () => {
    const form = await openNew(app);
    type(form.querySelector<HTMLInputElement>("input")!, "A");
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "invalid", path: "/values/name", detail: "Too short." }] });
    formButton(form, "Name").click();
    await settle(app);
    expect(form.querySelector(".hy-error")?.textContent).toBe("Too short.");
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "invalid", detail: "No." }] });
    formButton(form, "Name").click();
    await settle(app);
    expect(form.querySelector(".hy-error")).toBeNull();
    expect(form.querySelector<HTMLInputElement>("input")!.value).toBe("A");
    expect(app.querySelector("dialog.hy-task .hy-refused")?.textContent).toContain("No.");
  });

  it("shows warnings of a stored outcome from a screen the user left", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    let release!: (o: Outcome) => void;
    server.answer = () => new Promise((r) => (release = r));
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>("dialog.hy-task .hy-close")!.click();
    await settle(app);
    release({ outcome: "stored", warnings: [{ code: "w", detail: "Check it." }] });
    await settle(app);
    expect(app.querySelector(".hy-toast")?.textContent).toContain("Check it.");
  });

  it("never puts the token in the DOM", async () => {
    app.token = "secret-token";
    await settle(app);
    expect(app.outerHTML).not.toContain("secret-token");
  });

  it("dismisses a screen that is gone when history brings it back", async () => {
    shell.menu = "/_menu";
    server.pages["/_menu"] = {
      halyard: "2.1", path: "/_menu", title: "Menu", position: "1",
      blocks: [{ id: "list", type: "halyard.entry@1", label: "List" }],
      actions: [{ id: "go", kind: "open", label: "Open", to: "/list", scope: { level: "block" } }],
    };
    onTestFinished(() => void delete shell.menu);
    app.remove();
    history.replaceState(null, "", "/#/list");
    app = document.createElement("halyard-app");
    app.routing = "hash";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle(app);
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    const withItem = history.state;
    app.querySelector<HTMLElement>('[data-hy-menu] [data-hy-id="list"] .hy-open')!.click();
    await settle(app);
    delete server.pages["/item"];
    window.dispatchEvent(new PopStateEvent("popstate", { state: withItem }));
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    expect(location.hash).toBe("#/list");
  });

  it("survives a refusal with fields of the wrong type", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    server.answer = async () => ({ outcome: "refused", refused: "x", warnings: [null] }) as unknown as Outcome;
    menuItem(app, app.querySelector("dialog.hy-task")!, "Save").click();
    await settle(app);
    expect(titles(app)).toEqual(["List", "New item"]);
  });

  it("shows a 403 in place when a static page is revealed", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    server.forbidden.add("/list");
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    expect(titles(app)).toEqual(["List"]);
    expect(app.querySelector(".hy-unavailable")?.textContent).toContain("No access.");
  });

  it("draws markup deeper than the limit flat, and survives throwing renderers", async () => {
    const r = new Renderers().vocabulary({
      halyardManifest: 1,
      vocabulary: "x",
      blocks: { "boom@1": { props: {} } },
      decorations: { "glow@1": {} },
    });
    r.block("x.boom@1", (p) => ({ value: p, problems: [], ok: true }), () => {
      throw new Error("server text");
    });
    r.decoration("x.glow@1", (p) => ({ value: p, problems: [], ok: true }), () => {
      throw new Error("server text");
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const markup = Array.from({ length: 100 }, (_, i) => ({ id: `m${i}`, kind: "halyard.section@1", label: `m${i}`, start: "b", end: "b", ...(i ? { parent: `m${i - 1}` } : {}) }));
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Deep",
      position: "1",
      blocks: [
        { id: "b", type: "halyard.entry@1", label: "Bottom", decor: [{ name: "x.glow@1" }] },
        { id: "c", type: "x.boom@1", label: "Boom" },
      ],
      markup,
    };
    app.renderers = r;
    await settle(app);
    expect(app.querySelector('[data-hy-id="b"]')?.textContent).toContain("Bottom");
    expect(app.querySelector('[data-hy-id="c"] .hy-unsupported')?.textContent).toContain("Boom");
    let depth = 0;
    for (let el = app.querySelector('[data-hy-id="b"]'); el; el = el.parentElement) if (el.matches("section.hy-markup")) depth++;
    expect(depth).toBe(64);
    expect(warn.mock.calls.flat().join(" ")).not.toContain("server text");
  });

  it("draws unlabelled markup as layout: no section or heading, deep nesting flat", async () => {
    const markup = [
      { id: "s", kind: "halyard.section@1", label: "Shown", start: "a", end: "b" },
      ...Array.from({ length: 200 }, (_, i) => ({ id: `g${i}`, kind: "x.stack@1", start: "b", end: "b", parent: i ? `g${i - 1}` : "s" })),
    ];
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Layout",
      position: "1",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "First" },
        { id: "b", type: "halyard.entry@1", label: "Deep" },
      ],
      markup,
    };
    app.renderers = new Renderers();
    await settle(app);
    expect(app.querySelector('[data-hy-id="b"]')?.textContent).toContain("Deep");
    expect(app.querySelectorAll("section.hy-markup")).toHaveLength(1);
    expect(app.querySelectorAll(".hy-markup-header")).toHaveLength(1);
    expect(app.querySelector(".hy-unsupported")).toBeNull();
  });

  it("places the children of markup in block order, with safe classes and number variables", async () => {
    const ok = <P,>(p: P) => ({ value: p, problems: [], ok: true as const });
    const r = new Renderers().vocabulary({
      halyardManifest: 1,
      vocabulary: "x",
      markup: { "grid@1": { props: {} }, "stack@1": { props: {} } },
      decorations: { "span@1": {}, "glow@1": {} },
    });
    r.place("x.grid@1", ok, (it) => ({
      class: "x-grid Bad x-two",
      vars: { "--x-cols": 2, "bad": 3, "--x-inf": Infinity, "--x-text": "1; color: red" as unknown as number },
      cells: it.children.map((c) => (c.block?.decor?.some((d) => d.name === "x.span@1") ? { class: "x-wide", vars: { "--x-span": 2 } } : undefined)),
    }));
    r.decoration("x.span@1", ok, (v) => v);
    r.decoration("x.glow@1", ok, (v) => html`<div class="x-glow">${v}</div>`);
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Placed",
      position: "1",
      blocks: [
        { id: "owner", type: "halyard.input@1", label: "Owner", props: { name: "owner" } },
        { id: "due", type: "halyard.input@1", label: "Due", props: { name: "due", input: "date" }, decor: [{ name: "x.span@1" }] },
        { id: "s1", type: "halyard.entry@1", label: "Stacked" },
        { id: "s2", type: "halyard.entry@1", label: "Section item" },
        { id: "desc", type: "halyard.input@1", label: "Description", props: { name: "desc", input: "longtext" } },
      ],
      markup: [
        { id: "f", kind: "halyard.form@1", label: "Review", start: "owner", end: "desc" },
        { id: "g", kind: "x.grid@1", start: "owner", end: "s2", parent: "f", decor: [{ name: "x.glow@1" }] },
        { id: "st", kind: "x.stack@1", start: "s1", end: "s1", parent: "g" },
        { id: "sec", kind: "halyard.section@1", label: "More", start: "s2", end: "s2", parent: "g" },
      ],
      actions: [{ id: "send", kind: "submit", label: "Send", weight: "main", form: "f", scope: { level: "markup", target: "f" } }],
    };
    app.renderers = r;
    await settle(app);
    const grid = app.querySelector<HTMLElement>("ul.hy-placed")!;
    expect(grid.closest(".x-glow")).not.toBeNull();
    expect(grid.closest("form")).not.toBeNull();
    expect([...grid.classList]).toEqual(["hy-blocks", "hy-placed", "x-grid", "x-two"]);
    expect(grid.style.getPropertyValue("--x-cols")).toBe("2");
    expect(grid.style.getPropertyValue("--x-inf")).toBe("");
    expect(grid.style.getPropertyValue("--x-text")).toBe("");
    expect(grid.getAttribute("style") ?? "").not.toContain("color");
    const cells = [...grid.children] as HTMLElement[];
    expect(cells.map((c) => c.tagName)).toEqual(["LI", "LI", "LI", "LI"]);
    expect(cells[0]!.dataset["hyId"]).toBe("owner");
    expect(cells[1]!.dataset["hyId"]).toBe("due");
    expect(cells[1]!.classList.contains("x-wide")).toBe(true);
    expect(cells[1]!.style.getPropertyValue("--x-span")).toBe("2");
    expect(cells[2]!.textContent).toContain("Stacked");
    expect(cells[3]!.querySelector("section.hy-markup")?.textContent).toContain("Section item");
    // Reading and focus order stay block order (core 4.6).
    const order = [...app.querySelectorAll<HTMLElement>("[data-hy-id][tabindex]")].map((el) => el.dataset["hyId"]);
    expect(order).toEqual(["owner", "due", "s1", "s2", "desc"]);
    expect(app.querySelectorAll("form input, form textarea")).toHaveLength(3);
  });

  it("colours the chosen value of a choice from a decoration, with checked tokens (spec 20.5)", async () => {
    const ok = <P,>(p: P) => ({ value: p, problems: [], ok: true as const });
    const r = new Renderers().vocabulary({
      halyardManifest: 1,
      vocabulary: "x",
      decorations: {
        "tint@1": { appliesTo: ["halyard.input@1"] },
        "other@1": { appliesTo: ["halyard.input@1"] },
        "boom@1": { appliesTo: ["halyard.input@1"], props: { tone: { type: "string", default: "" } } },
      },
    });
    const tokens: Record<string, string> = { open: "x-blue", done: "Bad; color: red", wip: "x-red" };
    r.choiceColor("x.tint@1", ok, (_p, v) => tokens[v] ?? null);
    r.choiceColor("x.other@1", ok, () => "x-green");
    r.choiceColor("x.boom@1", ok, () => {
      throw new Error("boom");
    });
    expect(r.caps).toContain("x.tint@1");
    const choices = [
      { value: "open", label: "Open" },
      { value: "done", label: "Done" },
      { value: "wip", label: "In progress" },
    ];
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Colours",
      position: "1",
      blocks: [
        { id: "a", type: "halyard.input@1", label: "A", props: { name: "a", input: "choice", value: "open", choices }, decor: [{ name: "x.tint@1" }, { name: "x.other@1" }] },
        { id: "b", type: "halyard.input@1", label: "B", props: { name: "b", input: "choice", value: "done", choices }, decor: [{ name: "x.tint@1" }] },
        { id: "c", type: "halyard.input@1", label: "C", props: { name: "c", input: "choice", value: "gone", choices }, decor: [{ name: "x.tint@1" }] },
        { id: "d", type: "halyard.input@1", label: "D", props: { name: "d", input: "choice", value: "open", choices } },
        { id: "e", type: "halyard.input@1", label: "E", props: { name: "e", input: "choice", value: "open", choices }, decor: [{ name: "x.boom@1", props: { tone: 5 } }] },
      ],
      markup: [{ id: "f", kind: "halyard.form@1", label: "Edit", start: "a", end: "e" }],
      actions: [{ id: "send", kind: "submit", label: "Send", weight: "main", form: "f", scope: { level: "markup", target: "f" } }],
    };
    app.renderers = r;
    await settle(app);
    const sel = (id: string) => app.querySelector<HTMLSelectElement>(`select[data-hy-input="${id}"]`)!;
    // The first colouring decoration counts; the label and the list stay the core control's.
    expect(sel("a").classList.contains("hy-choice-colored")).toBe(true);
    expect(sel("a").style.getPropertyValue("--hy-choice-bg")).toBe("var(--x-blue-bg)");
    expect(sel("a").style.getPropertyValue("--hy-choice-fg")).toBe("var(--x-blue-fg)");
    expect([...sel("a").options].map((o) => o.textContent)).toEqual(["None", "Open", "Done", "In progress"]);
    // A token that is not [a-z][a-z0-9-]* is dropped.
    expect(sel("b").classList.contains("hy-choice-colored")).toBe(false);
    expect(sel("b").getAttribute("style") ?? "").not.toContain("color");
    // A value that is not one of the choices has no colour, nor does an input without the decoration.
    expect(sel("c").classList.contains("hy-choice-colored")).toBe(false);
    expect(sel("d").classList.contains("hy-choice-colored")).toBe(false);
    // A prop of the wrong type reads as its default; a hook that throws colours nothing.
    expect(sel("e").classList.contains("hy-choice-colored")).toBe(false);
    expect([...sel("e").options].map((o) => o.textContent)).toEqual(["None", "Open", "Done", "In progress"]);
    // The colour follows the draft.
    sel("a").value = "wip";
    sel("a").dispatchEvent(new Event("input", { bubbles: true }));
    await settle(app);
    expect(sel("a").style.getPropertyValue("--hy-choice-bg")).toBe("var(--x-red-bg)");
    sel("a").value = "";
    sel("a").dispatchEvent(new Event("input", { bubbles: true }));
    await settle(app);
    expect(sel("a").classList.contains("hy-choice-colored")).toBe(false);
    expect(sel("a").style.getPropertyValue("--hy-choice-bg")).toBe("");
    // A removed decoration is no longer claimed and colours nothing.
    r.remove("x.tint@1");
    expect(r.caps).not.toContain("x.tint@1");
  });

  it("draws placed markup deeper than the limit flat", async () => {
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "x", markup: { "grid@1": { props: {} } } });
    r.place("x.grid@1", (p) => ({ value: p, problems: [], ok: true as const }), () => ({ class: "x-grid" }));
    const markup = Array.from({ length: 300 }, (_, i) => ({ id: `g${i}`, kind: "x.grid@1", start: "b", end: "b", ...(i ? { parent: `g${i - 1}` } : {}) }));
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Deep",
      position: "1",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "First" },
        { id: "b", type: "halyard.entry@1", label: "Deep" },
      ],
      markup,
    };
    app.renderers = r;
    await settle(app);
    expect(app.querySelector('[data-hy-id="b"]')?.textContent).toContain("Deep");
    expect(app.querySelectorAll("ul.hy-placed").length).toBeLessThanOrEqual(64);
  });

  it("draws children as a list when a placement throws or its props do not decode", async () => {
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "x", markup: { "grid@1": { props: {} } } });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    r.place(
      "x.grid@1",
      (p: unknown) => ((p as { bad?: boolean }).bad ? { value: p, problems: [], ok: false as const } : { value: p, problems: [], ok: true as const }),
      () => {
        throw new Error("server text");
      },
    );
    server.pages["/list"] = {
      halyard: "2.1",
      path: "/list",
      title: "Placed",
      position: "1",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A" },
        { id: "b", type: "halyard.entry@1", label: "B" },
      ],
      markup: [
        { id: "g1", kind: "x.grid@1", start: "a", end: "a" },
        { id: "g2", kind: "x.grid@1", start: "b", end: "b", props: { bad: true } },
      ],
    };
    app.renderers = r;
    await settle(app);
    expect(app.querySelector(".hy-placed")).toBeNull();
    expect(app.querySelector('[data-hy-id="a"]')?.textContent).toContain("A");
    expect(app.querySelector('[data-hy-id="b"]')?.textContent).toContain("B");
    expect(warn.mock.calls.flat().join(" ")).toContain("x.grid@1");
    expect(warn.mock.calls.flat().join(" ")).not.toContain("server text");
  });
});

describe("createApp", () => {
  it("registers vocabularies and adds each stylesheet once", async () => {
    const { createApp } = await import("../src/app.js");
    const v = { manifest: { halyardManifest: 1, vocabulary: "styled" }, stylesheet: ".styled{color:red}" };
    const a = createApp({ vocabularies: [v] });
    const b = createApp({ vocabularies: [v] });
    document.body.append(a, b);
    await a.updateComplete;
    await b.updateComplete;
    expect(document.head.querySelectorAll('style[data-hy-vocabulary="styled"]')).toHaveLength(1);
    expect(a.renderers.catalog.manifest("styled")).toBeDefined();
    a.remove();
    b.remove();
  });
});
