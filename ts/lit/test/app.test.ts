import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { colorInput, Renderers } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list", nav: [{ label: "List", path: "/list" }] };

function pages(): Record<string, Page> {
  return {
    "/list": {
      halyard: "2.1",
      path: "/list",
      title: "List",
      position: "1",
      blocks: [{ id: "a", type: "halyard.entry@1", label: '<img src=x onerror="alert(1)">', props: { text: "‮evil" } }],
      actions: [
        { id: "add", kind: "open", label: "Add", scope: { level: "page" }, to: "/new", intent: "task" },
        { id: "evil", kind: "open", label: "Evil", scope: { level: "page" }, to: "//evil.test/x" },
        { id: "filter", kind: "open", label: "Filter", scope: { level: "page" }, to: "/list", intent: "replace", form: [{ name: "q", label: "Search", type: "text" }] },
        { id: "open", kind: "open", label: "Open", scope: { level: "page" }, to: "/item" },
      ],
    },
    "/item": { halyard: "2.1", path: "/item", title: "Item", position: "1", blocks: [] },
    "/new": {
      halyard: "2.1",
      path: "/new",
      title: "New item",
      position: "1",
      blocks: [],
      actions: [
        { id: "save", kind: "submit", label: "Save", scope: { level: "page" } },
        { id: "name", kind: "submit", label: "Name", scope: { level: "page" }, form: [{ name: "name", label: "Name", type: "text" }] },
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
        return new Response(null, { status: 204 });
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

  it("shows server text as text only", () => {
    expect(app.querySelector("img")).toBeNull();
    expect(app.textContent).toContain('<img src=x onerror="alert(1)">');
    const text = app.querySelector(".hy-text bdi");
    expect(text?.textContent).toBe("‮evil");
  });

  it.each([
    ["custom", "Create", "Create"],
    ["absent", undefined, "Name"],
    ["empty", "", "Name"],
  ])("uses the %s submit label in a dialog without changing its opener or title", async (_case, submitLabel, expected) => {
    server.pages["/new"]!.actions![1]!.submitLabel = submitLabel;
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const dialog = app.querySelector<HTMLDialogElement>("dialog.hy-form-dialog")!;
    const form = dialog.querySelector<HTMLFormElement>("form")!;
    const title = form.querySelector("h2")!;
    expect(title.textContent?.trim()).toBe("Name");
    expect(dialog.getAttribute("aria-labelledby")).toBe(title.id);
    const button = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(button.textContent?.trim()).toBe(expected);
    form.querySelector<HTMLInputElement>("input")!.value = "Ada";
    button.click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "name", values: { name: "Ada" } });
  });
  it("keeps core text inputs when a custom text renderer is registered", async () => {
    app.renderers.input("text", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "name", label: "Name", type: "text", value: "hello" }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    expect(text.value).toBe("hello");
    expect(form.querySelector('input[type="color"]')).toBeNull();
    text.value = "ordinary text";
    form.requestSubmit();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ name: "ordinary text" });
  });
  it("marks a longtext textarea with its format", async () => {
    server.pages["/new"]!.actions![1]!.form = [
      { name: "body", label: "Body", type: "longtext", format: "markdown" },
      { name: "note", label: "Note", type: "longtext" },
    ];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const areas = app.querySelectorAll<HTMLTextAreaElement>("dialog.hy-form-dialog textarea");
    expect(areas[0]!.dataset.hyFormat).toBe("markdown");
    expect(areas[1]!.hasAttribute("data-hy-format")).toBe(false);
  });
  it("falls back to text for an unregistered unknown input", async () => {
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color" }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    expect(app.querySelector('dialog.hy-form-dialog input[type="text"]')).not.toBeNull();
    expect(app.querySelector('dialog.hy-form-dialog input[type="color"]')).toBeNull();
  });
  it.each([
    ["preview and cancel", "#123456", "#abcdef", false, false, "#123456"],
    ["unchanged apply", "#123456", "#123456", true, false, "#123456"],
    ["changed apply", "#123456", "#abcdef", true, true, "#abcdef"],
    ["padded text apply", " #123456 ", "#123456", true, true, "#123456"],
  ] as const)("%s protects only actual text edits", async (_case, initial, preview, apply, dirty, expected) => {
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    app.renderers.input("spectra.color", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color", value: initial }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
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
    form.querySelector<HTMLButtonElement>(':scope > .hy-buttons > button[type="button"]')!.click();
    await settle(app);
    expect(confirm).toHaveBeenCalledTimes(dirty ? 1 : 0);
    expect(app.querySelector("dialog.hy-form-dialog") !== null).toBe(dirty);
  });
  it("submits an optional blank color as blank, not the native picker default", async () => {
    app.renderers.input("spectra.color", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color" }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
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
    expect(app.querySelector<HTMLDialogElement>("dialog.hy-form-dialog")!.open).toBe(true);
    expect(text.value).toBe("");
    form.requestSubmit();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "" });
  });
  it("applies the unchanged black picker value to an empty field only on confirmation", async () => {
    app.renderers.input("spectra.color", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color" }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    expect(text.value).toBe("");
    form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!.click();
    await settle(app);
    form.querySelector<HTMLButtonElement>('button[aria-label="Use Accent color"]')!.click();
    expect(text.value).toBe("#000000");
    form.requestSubmit();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "#000000" });
  });
  it("shows a whitespace-padded HEX in the picker without changing submitted text", async () => {
    app.renderers.input("spectra.color", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color" }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    const choose = form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!;
    text.value = " #6750A4 ";
    text.dispatchEvent(new Event("input", { bubbles: true }));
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
    form.requestSubmit();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: " #6750A4 " });
  });


  it("uses an explicitly registered color companion without replacing text authority", async () => {
    app.renderers.input("spectra.color", colorInput);
    server.pages["/new"]!.actions![1]!.form = [{ name: "color", label: "Accent", type: "spectra.color", required: true }];
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const text = form.querySelector<HTMLInputElement>('input[type="text"]')!;
    const choose = form.querySelector<HTMLButtonElement>('button[aria-label="Choose Accent color"]')!;
    expect(text.value).toBe("");
    expect(form.textContent).toContain("No color selected.");
    const guidanceId = text.getAttribute("aria-describedby")!;
    expect(form.querySelector(`#${guidanceId}`)?.textContent).toBe("No color selected.");
    form.requestSubmit();
    await settle(app);
    expect(server.submits).toHaveLength(0);
    expect(form.textContent).toContain("Fill this in.");
    text.value = "invalid";
    text.dispatchEvent(new Event("input", { bubbles: true }));
    await settle(app);
    expect(text.value).toBe("invalid");
    expect(form.textContent).toContain("Enter a six-digit HEX color");
    expect(text.getAttribute("aria-describedby")).toBe(guidanceId);
    expect(form.querySelector(`#${guidanceId}`)?.textContent).toBe("Enter a six-digit HEX color or choose a color.");
    text.value = "#123456";
    text.dispatchEvent(new Event("input", { bubbles: true }));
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
    form.requestSubmit();
    await settle(app);
    expect(server.submits[0]!.values).toEqual({ color: "#abcdef" });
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
    server.pages["/item"]!.actions = [{ id: "f", kind: "open", label: "Find", scope: { level: "page" }, to: "/list", intent: "replace", form: [{ name: "q", label: "Q", type: "text" }] }];
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>(".hy-filters form")!;
    form.querySelector<HTMLInputElement>("input")!.value = "x";
    form.requestSubmit();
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
    const input = app.querySelector<HTMLInputElement>(".hy-filters input")!;
    input.focus();
    input.value = "ab";
    input.setSelectionRange(1, 1);
    let open!: () => void;
    server.gate = new Promise((r) => (open = r));
    input.form!.requestSubmit();
    await settle(app);
    // The old page stays while the new one loads.
    expect(app.querySelector(".hy-loading")).toBeNull();
    expect(titles(app)).toEqual(["List"]);
    // Typing goes on while it loads.
    input.value = "abc";
    input.setSelectionRange(2, 2);
    open();
    server.gate = null;
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(app.querySelector(".hy-screen")).toBe(screen);
    expect(app.querySelector(".hy-filters input")).toBe(input);
    expect(document.activeElement).toBe(input);
    expect(input.value).toBe("abc");
    expect(input.selectionStart).toBe(2);
    // Replaced, not pushed: there is nothing to go back to but the stack below.
    expect(app.querySelector(".hy-back")).toBeNull();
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
    const input = app.querySelector<HTMLInputElement>(".hy-filters input")!;
    input.value = "x";
    input.form!.requestSubmit();
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(push).not.toHaveBeenCalled();
    expect(replace).toHaveBeenCalled();
    expect(location.hash).toBe("#/list?q=x");
  });

  it("opens a query form for another page by its intent, so back returns", async () => {
    server.pages["/list"]!.actions = [{ id: "s", kind: "open", label: "Search", scope: { level: "page" }, to: "/search", form: [{ name: "q", label: "Q", type: "text" }] }];
    server.pages["/search?q=x"] = { halyard: "2.1", path: "/search?q=x", title: "Results", position: "1", blocks: [] };
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const input = app.querySelector<HTMLInputElement>(".hy-filters input")!;
    input.value = "x";
    input.form!.requestSubmit();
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

  it("keeps a form open with a refusal that names its input", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Add").click();
    await settle(app);
    menuItem(app, app.querySelector("dialog.hy-task")!, "Name").click();
    await settle(app);
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "invalid", path: "/values/name", detail: "Too short." }] });
    app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!.requestSubmit();
    await settle(app);
    expect(app.querySelector("dialog.hy-form-dialog .hy-error")?.textContent).toBe("Too short.");
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "invalid", detail: "No." }] });
    app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!.requestSubmit();
    await settle(app);
    expect(app.querySelector("dialog.hy-form-dialog")).toBeNull();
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
    app.querySelector<HTMLButtonElement>(".hy-nav-item")!.click();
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
