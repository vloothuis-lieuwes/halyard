import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Outcome, Page, Shell, Submit } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list", nav: [{ label: "List", path: "/list" }] };

function pages(): Record<string, Page> {
  return {
    "/list": {
      halyard: "2.1",
      path: "/list",
      title: "List",
      position: "1",
      blocks: [{ id: "a", type: "entry@1", label: '<img src=x onerror="alert(1)">', props: { text: "‮evil" } }],
      actions: [
        { id: "add", label: "Add", scope: { level: "page" }, to: "/new", intent: "task" },
        { id: "evil", label: "Evil", scope: { level: "page" }, to: "//evil.test/x" },
        { id: "filter", label: "Filter", scope: { level: "page" }, to: "/list", intent: "replace", form: [{ name: "q", label: "Search", type: "text" }] },
        { id: "open", label: "Open", scope: { level: "page" }, to: "/item" },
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
        { id: "save", label: "Save", scope: { level: "page" }, submit: true },
        { id: "name", label: "Name", scope: { level: "page" }, submit: true, form: [{ name: "name", label: "Name", type: "text" }] },
        { id: "cancel", label: "Cancel", scope: { level: "page" }, dismiss: true },
      ],
    },
  };
}

class FakeServer {
  pages = pages();
  submits: Submit[] = [];
  answer: (s: Submit) => Promise<Outcome> = async () => ({ outcome: "stored" });

  auth: (string | null)[] = [];

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
    this.auth.push(new Headers(init?.headers).get("Authorization"));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page": {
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

  it("opens a query form with the action's intent", async () => {
    menuItem(app, app.querySelector(".hy-header")!, "Open").click();
    await settle(app);
    server.pages["/list?q=x"] = { ...server.pages["/list"]!, path: "/list?q=x", title: "Filtered" };
    server.pages["/item"]!.actions = [{ id: "f", label: "Find", scope: { level: "page" }, to: "/list", intent: "replace", form: [{ name: "q", label: "Q", type: "text" }] }];
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    menuItem(app, app.querySelector(".hy-header")!, "Filter").click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    form.querySelector<HTMLInputElement>("input")!.value = "x";
    form.requestSubmit();
    await settle(app);
    expect(titles(app)).toEqual(["Filtered"]);
    expect(app.querySelector(".hy-back")).toBeNull();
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
});
