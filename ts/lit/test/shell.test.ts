import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { capsHash, type Outcome, type Page, type Shell, type Submit } from "@sourcehaven/halyard";
import { html } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import type { HyRelationElement } from "../src/controls.js";
import { Renderers, type FileTransport } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list", nav: [{ label: "List", path: "/list" }, { label: "Other", path: "/other", key: "t" }] };

const panes = {
  halyardManifest: 1,
  vocabulary: "panes",
  regions: { "sidebar@1": { props: {} }, "inspector@1": { props: {} }, "dock@1": { props: {} } },
};

/** Renderers that draw panes.sidebar@1 (leading, reset) and inspector@1 (trailing, push), but not dock@1. */
const regionRenderers = (): Renderers =>
  new Renderers().vocabulary(panes).region("panes.sidebar@1", { placement: "leading", rule: "reset" }).region("panes.inspector@1", { placement: "trailing", rule: "push" });

const page = (path: string, extra: Partial<Page> = {}): Page => ({ halyard: "2.1", path, title: path, position: "1", blocks: [], ...extra });

class FakeServer {
  pages: Record<string, Page> = {};
  submits: Submit[] = [];
  fetched: string[] = [];
  streams = 0;
  /** Paths whose stream answers 204: static pages. */
  staticPaths = new Set<string>();
  urls: string[] = [];
  /** When set, the server knows only the caps token "s:1" and answers 409 caps-unknown to others. */
  strictCaps = false;
  postedCaps: string[][] = [];
  /** The caps token the server gives; a restart gives a new one and forgets the old. */
  capsToken = "s:1";
  /** Ends the open streams, as a server that stops does. */
  private readonly ends = new Set<() => void>();
  answer: (s: Submit) => Promise<Outcome> = async () => ({ outcome: "stored" });

  /** While set, every request fails as on a server that is down. */
  down = false;

  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    if (this.down) throw new TypeError("Failed to fetch");
    const u = new URL(String(input));
    this.urls.push(String(input));
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });
    if (u.pathname === "/h/caps") {
      this.postedCaps.push((JSON.parse(String(init?.body)) as { caps: string[] }).caps);
      return json({ caps: this.capsToken });
    }
    const caps = u.searchParams.get("caps");
    if (this.strictCaps && caps && caps !== this.capsToken) return json({ code: "caps-unknown" }, 409);
    switch (u.pathname) {
      case "/h/shell":
        return json(shell);
      case "/h/page": {
        const path = u.searchParams.get("path") ?? "";
        this.fetched.push(path);
        const p = this.pages[path] ?? this.pages[path.split("?")[0]!];
        return p ? json({ ...p, path }) : json({ code: "not_found" }, 404);
      }
      case "/h/stream": {
        this.streams++;
        if (this.staticPaths.has(u.searchParams.get("path") ?? "")) return new Response(null, { status: 204 });
        // A live stream that never sends, until the client aborts it.
        const signal = init?.signal;
        const ends = this.ends;
        const sp = u.searchParams.get("path") ?? "";
        const pg = this.pages[sp];
        const frame = pg && u.searchParams.get("position") !== pg.position ? { position: pg.position, page: { ...pg, path: sp } } : null;
        const body = new ReadableStream({
          start(c) {
            if (frame) c.enqueue(new TextEncoder().encode(`event: frame\ndata: ${JSON.stringify(frame)}\n\n`));
            const end = (): void => {
              ends.delete(end);
              c.close();
            };
            ends.add(end);
            signal?.addEventListener("abort", () => (ends.delete(end), c.error(new DOMException("aborted", "AbortError"))));
          },
        });
        return new Response(body, { status: 200, headers: { "Content-Type": "text/event-stream" } });
      }
      case "/h/submit": {
        const s = JSON.parse(String(init?.body)) as Submit;
        this.submits.push(s);
        return json(await this.answer(s));
      }
    }
    return json({ code: "not_found" }, 404);
  };

  /** Restarts the server: open streams end and the caps tokens it gave are unknown. */
  restart(): void {
    this.capsToken = `s:${Number(this.capsToken.slice(2)) + 1}`;
    for (const end of [...this.ends]) end();
  }
}

async function settle(app: HalyardAppElement): Promise<void> {
  for (let i = 0; i < 25; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await app.updateComplete;
  }
}

function titles(app: HalyardAppElement): string[] {
  return [...app.querySelectorAll(".hy-title")].map((h) => h.textContent!.trim());
}

describe("<halyard-app> shell", () => {
  let server: FakeServer;
  let app: HalyardAppElement;

  async function mount(setup: (a: HalyardAppElement) => void = () => {}): Promise<void> {
    app = document.createElement("halyard-app");
    app.renderers = new Renderers();
    app.fetch = server.fetch as typeof fetch;
    setup(app);
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
  }

  beforeEach(() => {
    server = new FakeServer();
    server.pages["/list"] = page("/list", {
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A", class: "c" },
        { id: "b", type: "halyard.entry@1", label: "B", class: "c" },
      ],
      actions: [
        { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", key: "o" },
        { id: "archive", kind: "submit", label: "Archive", scope: { level: "block" }, many: true },
        { id: "find", kind: "open", label: "Find", scope: { level: "page" }, to: "/list", intent: "replace", form: [{ name: "q", label: "Search", type: "text" }] },
      ],
      classes: { c: { actions: ["archive"] } },
    });
    server.pages["/item/a"] = page("/item/a", { title: "Item A" });
    server.pages["/other"] = page("/other", { title: "Other" });
    if (!HTMLDialogElement.prototype.showModal) {
      HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
        this.setAttribute("open", "");
      };
    }
    history.replaceState(null, "", "/list");
  });

  afterEach(() => {
    app?.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    history.replaceState(null, "", "/");
  });

  it("resizes the sidebar with the keyboard, clamps it and remembers it", async () => {
    localStorage.removeItem("halyard.sidebarWidth");
    await mount();
    const handle = app.querySelector<HTMLElement>(".hy-sidebar-resize")!;
    expect(handle.getAttribute("role")).toBe("separator");
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }));
    await settle(app);
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("560px");
    expect(handle.getAttribute("aria-valuenow")).toBe("560");
    expect(localStorage.getItem("halyard.sidebarWidth")).toBe("560");
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
    await settle(app);
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("544px");
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true }));
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
    await settle(app);
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("160px");
    handle.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    await settle(app);
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("");
    expect(localStorage.getItem("halyard.sidebarWidth")).toBeNull();
  });

  it("restores a stored sidebar width, clamped, and ignores one that is not a number", async () => {
    localStorage.setItem("halyard.sidebarWidth", "9999");
    await mount();
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("560px");
    app.remove();
    localStorage.setItem("halyard.sidebarWidth", "1px; color: red");
    await mount();
    expect(app.style.getPropertyValue("--hy-sidebar")).toBe("");
    localStorage.removeItem("halyard.sidebarWidth");
  });

  it("routes by URL path and makes navigation real links", async () => {
    await mount();
    expect(titles(app)).toEqual(["/list"]);
    const open = app.querySelector<HTMLAnchorElement>('[data-hy-id="a"] a.hy-open')!;
    expect(open.getAttribute("href")).toBe("/item/a");
    // A click with a modifier is left to the browser.
    const modified = new MouseEvent("click", { bubbles: true, cancelable: true, metaKey: true });
    open.dispatchEvent(modified);
    expect(modified.defaultPrevented).toBe(false);
    open.click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
    expect(location.pathname).toBe("/item/a");
  });

  it("starts at the URL path, and refuses one it may not follow", async () => {
    history.replaceState(null, "", "/other");
    await mount();
    expect(titles(app)).toEqual(["Other"]);
    app.remove();
    history.replaceState(null, "", "/%5cevil");
    await mount();
    expect(titles(app)).toEqual(["/list"]);
    app.remove();
    history.replaceState(null, "", "/");
    await mount();
    expect(titles(app)).toEqual(["/list"]);
    expect(location.pathname).toBe("/list");
  });

  it("sends cookies only through the app's fetch, and claims registered region types, many and upload", async () => {
    const seen: RequestInit[] = [];
    server.strictCaps = true;
    await mount((a) => {
      a.renderers = regionRenderers();
      a.fetch = (async (i: RequestInfo | URL, init?: RequestInit) => (seen.push(init ?? {}), server.fetch(i, init))) as typeof fetch;
    });
    expect(seen.length).toBeGreaterThan(0);
    expect(seen.every((i) => i.redirect === "error" && i.credentials === undefined)).toBe(true);
    const firstCaps = new URL(server.urls[0]!).searchParams.get("caps")!;
    expect(firstCaps).toMatch(/^h:[A-Za-z0-9_-]{22}$/);
    expect(server.postedCaps).toHaveLength(1);
    const caps = server.postedCaps[0]!;
    expect(firstCaps).toBe(capsHash(caps));
    const pageURL = new URL(server.urls.find((u) => u.includes("/h/page"))!);
    expect(pageURL.searchParams.get("caps")).toBe("s:1");
    expect(caps).toEqual(expect.arrayContaining(["panes.sidebar@1", "panes.inspector@1", "many@1", "upload@1", "nav@1", "edit@1"]));
    expect(caps).not.toContain("panes.dock@1");
    expect(caps).not.toContain("panes.side@1");
  });

  it("shows a leading region, whose navigation starts a new stack and whose submits send no stack", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/item/a"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", {
      blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other", class: "m" }],
      actions: [
        { id: "nav", kind: "open", label: "Go", scope: { level: "block" }, to: "/other" },
        { id: "ping", kind: "submit", label: "Ping", scope: { level: "block" }, to: "/other" },
      ],
      classes: { m: { actions: ["ping"] } },
    });
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
    expect(app.querySelector(".hy-sidebar .hy-nav-item")).toBeNull();
    // A region that shows only its path has no close control.
    expect(app.querySelector('[data-hy-region="nav"] .hy-close')).toBeNull();
    app.querySelector<HTMLAnchorElement>('[data-hy-id="a"] a.hy-open')!.click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
    const menuFetches = server.fetched.filter((p) => p === "/menu").length;
    server.answer = async () => ({ outcome: "stored", to: "/other" });
    const ping = [...app.querySelectorAll<HTMLButtonElement>('[data-hy-region="nav"] .hy-menu-item')].find((b) => b.textContent?.trim() === "Ping")!;
    ping.click();
    await settle(app);
    expect(server.submits[0]!.stack).toBeUndefined();
    expect(titles(app)).toEqual(["Other"]);
    expect(app.querySelector(".hy-back")).toBeNull();
    // The region kept its page while id, type and path stayed.
    expect(menuFetches).toBe(1);
  });

  it("fetches a static region page again after a stored outcome, keeping it on view", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "n", type: "halyard.entry@1", label: "Count 1" }] });
    server.staticPaths.add("/menu");
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector('[data-hy-region="nav"]')?.textContent).toContain("Count 1");
    const before = server.fetched.filter((p) => p === "/menu").length;
    server.pages["/menu"] = page("/menu", { position: "2", blocks: [{ id: "n", type: "halyard.entry@1", label: "Count 2" }] });
    [...app.querySelectorAll<HTMLButtonElement>('[data-hy-id="a"] .hy-menu-item')].find((b) => b.textContent?.trim() === "Archive")!.click();
    await settle(app);
    expect(server.fetched.filter((p) => p === "/menu").length).toBe(before + 1);
    expect(app.querySelector('[data-hy-region="nav"]')?.textContent).toContain("Count 2");
  });

  it("shows an empty region frame, not the flat nav, while the region page loads", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    const inner = server.fetch;
    server.fetch = async (input, init) => {
      if (String(input).includes("path=%2Fmenu")) await gate;
      return inner(input, init);
    };
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector(".hy-sidebar .hy-nav-item")).toBeNull();
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')).not.toBeNull();
    release();
    await settle(app);
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
  });

  it("keeps the region page through a hidden tab, and opens each stream once on show", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    await mount((a) => (a.renderers = regionRenderers()));
    const streams = (): number => server.urls.filter((u) => u.includes("/h/stream")).length;
    expect(streams()).toBe(2);
    const state = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    document.dispatchEvent(new Event("visibilitychange"));
    await settle(app);
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
    state.mockReturnValue("visible");
    document.dispatchEvent(new Event("visibilitychange"));
    document.dispatchEvent(new Event("visibilitychange"));
    await settle(app);
    await settle(app);
    expect(app.querySelector(".hy-sidebar .hy-nav-item")).toBeNull();
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
    expect(streams()).toBe(4);
    expect(server.fetched.filter((p) => p === "/menu").length).toBe(2);
  });

  it("keeps the last region page on view through a restart until the new one arrives", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    await mount((a) => (a.renderers = regionRenderers()));
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    const inner = server.fetch;
    app.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).includes("path=%2Fmenu")) await gate;
      return inner(input, init);
    }) as typeof fetch;
    await settle(app);
    expect(app.querySelector(".hy-sidebar .hy-nav-item")).toBeNull();
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
    release();
    await settle(app);
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.hasAttribute("inert")).toBe(false);
  });

  it("shows the region pages again after a server restart forgets the caps token", async () => {
    server.strictCaps = true;
    server.pages["/list"]!.regions = [
      { id: "nav", type: "panes.sidebar@1", path: "/menu" },
      { id: "info", type: "panes.inspector@1", path: "/info" },
    ];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    server.pages["/info"] = page("/info", { blocks: [{ id: "i", type: "halyard.entry@1", label: "Details" }] });
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector('[data-hy-region="nav"]')?.textContent).toContain("Go other");
    expect(app.querySelector('[data-hy-region="info"]')?.textContent).toContain("Details");
    server.down = true;
    server.restart();
    for (const k of Object.keys(server.pages)) server.pages[k] = { ...server.pages[k]!, position: "r2" };
    await new Promise((r) => setTimeout(r, 300));
    server.down = false;
    // The streams reconnect after the backoff.
    await new Promise((r) => setTimeout(r, 1500));
    await settle(app);
    expect(server.postedCaps.length).toBeGreaterThan(1);
    expect(titles(app)).toContain("/list");
    expect(app.querySelector(".hy-sidebar .hy-nav-item")).toBeNull();
    expect(app.querySelector('[data-hy-region="nav"]')?.textContent).toContain("Go other");
    expect(app.querySelector('[data-hy-region="nav"]')?.hasAttribute("inert")).toBe(false);
    expect(app.querySelector('[data-hy-region="info"]')?.textContent).toContain("Details");
  });

  it("opens an action's page in a trailing region, and closes it", async () => {
    server.pages["/list"]!.regions = [
      { id: "detail", type: "panes.inspector@1" },
      { id: "dock", type: "panes.dock@1", path: "/other" },
    ];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector(".hy-regions-trailing")).toBeNull();
    expect(warn).toHaveBeenCalled();
    expect(server.fetched).not.toContain("/other");
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    expect(titles(app)).toEqual(["/list"]);
    expect(app.querySelector('.hy-regions-trailing [data-hy-region="detail"]')?.textContent).toContain("Item A");
    app.querySelector<HTMLButtonElement>('[data-hy-region="detail"] .hy-close')!.click();
    await settle(app);
    expect(app.querySelector(".hy-regions-trailing")).toBeNull();
  });

  it("chooses blocks and runs a bulk action with subjects", async () => {
    await mount();
    for (const id of ["a", "b"]) {
      const box = app.querySelector<HTMLInputElement>(`[data-hy-id="${id}"] .hy-choose`)!;
      box.checked = true;
      box.dispatchEvent(new Event("change"));
    }
    await settle(app);
    expect(app.querySelector(".hy-bulk")?.textContent).toContain("2 chosen");
    [...app.querySelectorAll<HTMLButtonElement>(".hy-bulk button")].find((b) => b.textContent?.trim() === "Archive")!.click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "archive", subjects: ["a", "b"] });
    expect(server.submits[0]!.subject).toBeUndefined();
    expect(app.querySelector(".hy-bulk")).toBeNull();
  });

  it("applies a filter from the bar with the action's intent", async () => {
    await mount();
    const input = app.querySelector<HTMLInputElement>(".hy-filters input")!;
    input.value = "x y";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await new Promise((r) => setTimeout(r, 400));
    await settle(app);
    expect(server.fetched.at(-1)).toBe("/list?q=x%20y");
    expect(app.querySelector(".hy-back")).toBeNull();
    expect(location.pathname + location.search).toBe("/list?q=x%20y");
  });

  it("uses a query action's submit label in its dialog and opens the query", async () => {
    server.pages["/list"]!.actions!.push({
      id: "search", kind: "open", label: "Search", submitLabel: "Find results",
      scope: { level: "block" }, to: "/other", form: [{ name: "q", label: "Query", type: "text" }],
    });
    server.pages["/list"]!.classes!.c!.actions!.push("search");
    await mount();
    const opener = [...app.querySelectorAll<HTMLButtonElement>('[data-hy-id="a"] .hy-menu-item')].find((b) => b.textContent?.trim() === "Search")!;
    opener.click();
    await settle(app);
    const dialog = app.querySelector<HTMLDialogElement>("dialog.hy-form-dialog")!;
    const title = dialog.querySelector("h2")!;
    expect(title.textContent?.trim()).toBe("Search");
    expect(dialog.getAttribute("aria-labelledby")).toBe(title.id);
    dialog.querySelector<HTMLInputElement>("input")!.value = "hello";
    const button = dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(button.textContent?.trim()).toBe("Find results");
    button.click();
    await settle(app);
    expect(server.fetched.at(-1)).toBe("/other?q=hello");
    expect(server.submits).toHaveLength(0);
  });

  it.each([
    ["custom", "Create", "Create"],
    ["absent", undefined, "Save"],
    ["empty", "", "Save"],
  ])("uses the %s submit label on a main action's form", async (_case, submitLabel, expected) => {
    server.pages["/new"] = page("/new", {
      actions: [{ id: "save", kind: "submit", label: "Save", submitLabel, weight: "main", scope: { level: "page" }, form: [{ name: "t", label: "T", type: "text" }] }],
    });
    history.replaceState(null, "", "/new");
    await mount();
    expect(app.querySelector(".hy-inline-form")).toBeNull();
    app.querySelector<HTMLButtonElement>(".hy-header-actions button")!.click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const title = form.querySelector("h2")!;
    expect(title.textContent?.trim()).toBe("Save");
    expect(app.querySelector("dialog.hy-form-dialog")!.getAttribute("aria-labelledby")).toBe(title.id);
    const button = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(button.textContent?.trim()).toBe(expected);
    form.querySelector<HTMLInputElement>("input")!.value = "value";
    button.click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "save", values: { t: "value" } });
  });

  it("uploads a file from an action's form and sends its id", async () => {
    const uploads: string[] = [];
    const files: FileTransport = {
      upload: async (f) => (uploads.push(f.name), "up-1"),
      download: async () => {},
    };
    server.pages["/new"] = page("/new", {
      actions: [
        { id: "save", kind: "submit", label: "Save", weight: "main", scope: { level: "page" }, form: [{ name: "doc", label: "Document", type: "file", required: true }] },
        { id: "cancel", kind: "open", label: "Back", weight: "decline", scope: { level: "page" }, to: "/list" },
      ],
    });
    history.replaceState(null, "", "/new");
    await mount((a) => (a.files = files));
    app.querySelector<HTMLButtonElement>(".hy-header-actions button")!.click();
    await settle(app);
    const form = app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!;
    const input = form.querySelector<HTMLInputElement>('hy-file input[type="file"]')!;
    Object.defineProperty(input, "files", { value: [new File(["x"], "a.txt")] });
    input.dispatchEvent(new Event("change"));
    await settle(app);
    form.requestSubmit();
    await settle(app);
    expect(uploads).toEqual(["a.txt"]);
    expect(server.submits[0]).toMatchObject({ action: "save", values: { doc: "up-1" } });
  });

  it("offers the blocks of a relation source and sends the chosen id", async () => {
    server.pages["/people"] = page("/people", { blocks: [{ id: "p1", type: "halyard.entry@1", label: "Ann" }] });
    server.pages["/list"]!.actions!.push({
      id: "assign",
      label: "Assign",
      scope: { level: "page" },
      kind: "submit",
      form: [{ name: "who", label: "Who", type: "relation", source: "/people" }],
    });
    await mount();
    app.querySelector<HTMLElement>(".hy-header summary")!.click();
    [...app.querySelectorAll<HTMLButtonElement>(".hy-header .hy-menu-item")].find((b) => b.textContent?.trim() === "Assign")!.click();
    await settle(app);
    const rel = app.querySelector<HyRelationElement>("hy-relation")!;
    const input = rel.querySelector("input")!;
    input.value = "An";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    expect(server.fetched).toContain("/people?q=An");
    rel.querySelector<HTMLElement>('[role="option"]')!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await settle(app);
    app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!.requestSubmit();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "assign", values: { who: "p1" } });
  });

  it("asks before a shell entry discards unsaved edits, and guards unload", async () => {
    server.pages["/list"]!.actions!.push({
      id: "note",
      label: "Note",
      scope: { level: "page" },
      kind: "submit",
      form: [{ name: "text", label: "Text", type: "text" }],
    });
    await mount((a) => (a.routing = "memory"));
    [...app.querySelectorAll<HTMLButtonElement>(".hy-header .hy-menu-item")].find((b) => b.textContent?.trim() === "Note")!.click();
    await settle(app);
    const input = app.querySelector<HTMLInputElement>("dialog.hy-form-dialog input")!;
    input.value = "draft";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(true);
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    [...app.querySelectorAll<HTMLButtonElement>(".hy-nav-item")].find((b) => b.textContent?.trim() === "Other")!.click();
    await settle(app);
    expect(confirm).toHaveBeenCalled();
    expect(titles(app)).toEqual(["/list"]);
    confirm.mockReturnValue(true);
    [...app.querySelectorAll<HTMLButtonElement>(".hy-nav-item")].find((b) => b.textContent?.trim() === "Other")!.click();
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
  });

  it("closes streams in a hidden tab and fetches again when shown", async () => {
    await mount();
    const streams = server.streams;
    const fetches = server.fetched.length;
    const state = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    document.dispatchEvent(new Event("visibilitychange"));
    await settle(app);
    state.mockReturnValue("visible");
    document.dispatchEvent(new Event("visibilitychange"));
    await settle(app);
    expect(server.fetched.length).toBeGreaterThan(fetches);
    expect(server.streams).toBeGreaterThan(streams);
  });

  it("moves with the arrow keys, opens with Enter and runs an action key", async () => {
    await mount((a) => (a.routing = "memory"));
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    await settle(app);
    expect(document.activeElement?.getAttribute("data-hy-id")).toBe("a");
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "o", bubbles: true }));
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
  });

  it("finds and opens a shell entry from the command palette", async () => {
    await mount((a) => (a.routing = "memory"));
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }));
    await settle(app);
    const input = app.querySelector<HTMLInputElement>(".hy-palette-input")!;
    input.value = "oth";
    input.dispatchEvent(new Event("input"));
    await settle(app);
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
  });

  it("lists the keys with ?", async () => {
    await mount((a) => (a.routing = "memory"));
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "?", bubbles: true }));
    await settle(app);
    const d = [...app.querySelectorAll("dialog")].find((x) => x.querySelector("h2")?.textContent === "Keyboard shortcuts");
    expect(d?.hasAttribute("open")).toBe(true);
    expect(d?.textContent).toContain("Open");
  });

  it("opens a shell entry with g and its key, and focuses the query with /", async () => {
    await mount((a) => (a.routing = "memory"));
    const press = (key: string): boolean => document.body.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
    press("?");
    await settle(app);
    const d = [...app.querySelectorAll("dialog")].find((x) => x.querySelector("h2")?.textContent === "Keyboard shortcuts")!;
    expect(d.textContent).toContain("g t");
    expect(d.textContent).toContain("Search on this page");
    d.dispatchEvent(new Event("cancel"));
    await settle(app);
    expect(press("/")).toBe(false);
    expect(document.activeElement).toBe(app.querySelector(".hy-filters input"));
    (document.activeElement as HTMLElement).blur();
    press("g");
    press("x");
    press("t");
    await settle(app);
    expect(titles(app)).not.toEqual(["Other"]);
    press("g");
    press("t");
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
  });

  it("draws a page of a newer major version as its outline", async () => {
    server.pages["/list"] = page("/list", { halyard: "3.0", blocks: [{ id: "x", type: "halyard.entry@1", label: "Plain" }] });
    await mount();
    expect(app.querySelector(".hy-outline")?.textContent).toContain("Plain");
  });

  it("falls back to the list when a lens's shape check fails, and lets a lens claim actions", async () => {
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "v", lenses: { "deck@1": {} } });
    r.lens("v.deck@1", (p) => ({ value: p, problems: [], ok: true }), () => "DECK", {
      check: (p) => p.blocks.length > 0,
      claims: () => new Set(["find"]),
    });
    server.pages["/list"]!.lens = "v.deck@1";
    await mount((a) => (a.renderers = r));
    expect(app.querySelector(".hy-page")?.textContent).toContain("DECK");
    expect(app.querySelector(".hy-filters")).toBeNull();
    server.pages["/other"]!.lens = "v.deck@1";
    [...app.querySelectorAll<HTMLElement>(".hy-nav-item")].find((b) => b.textContent?.trim() === "Other")!.click();
    await settle(app);
    expect(app.querySelector(".hy-page")?.textContent).not.toContain("DECK");
  });

  it("shows the forms of region page actions, and asks before closing one with unsaved edits", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
    server.pages["/item/a"] = page("/item/a", {
      title: "Item A",
      actions: [{ id: "new", kind: "submit", label: "New", scope: { level: "page" }, form: [{ name: "n", label: "Name", type: "text" }] }],
    });
    await mount((a) => (a.renderers = regionRenderers()));
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const views = (app as unknown as { regionViews: Map<string, { ctx: { perform(a: unknown): void; session: { page: Page } } }> }).regionViews;
    const ctx = views.get("detail")!.ctx;
    ctx.perform(ctx.session.page.actions![0]);
    await settle(app);
    expect(app.querySelector("dialog.hy-form-dialog")?.hasAttribute("open")).toBe(true);
    const input = app.querySelector<HTMLInputElement>("dialog.hy-form-dialog input")!;
    input.value = "x";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    app.querySelector<HTMLButtonElement>('[data-hy-region="detail"] .hy-close')!.click();
    await settle(app);
    expect(confirm).toHaveBeenCalled();
    expect(app.querySelector('[data-hy-region="detail"]')).not.toBeNull();
    confirm.mockReturnValue(true);
    app.querySelector<HTMLButtonElement>('[data-hy-region="detail"] .hy-close')!.click();
    await settle(app);
    expect(app.querySelector('[data-hy-region="detail"]')).toBeNull();
  });

  it("forgets unsaved edits of a screen that goes away", async () => {
    server.pages["/item/a"]!.actions = [{ id: "n", kind: "submit", label: "Note", scope: { level: "page" }, form: [{ name: "t", label: "T", type: "text" }] }];
    await mount((a) => (a.routing = "memory"));
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    [...app.querySelectorAll<HTMLButtonElement>(".hy-header .hy-menu-item")].find((b) => b.textContent?.trim() === "Note")!.click();
    await settle(app);
    const input = app.querySelector<HTMLInputElement>("dialog.hy-form-dialog input")!;
    input.value = "x";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(false);
  });

  it("shows main page actions as header buttons and the rest in the menu", async () => {
    server.pages["/p"] = page("/p", {
      actions: [
        { id: "edit", kind: "submit", label: "Edit", weight: "main", key: "e", scope: { level: "page" } },
        { id: "hist", kind: "submit", label: "History", scope: { level: "page" } },
      ],
    });
    history.replaceState(null, "", "/p");
    await mount();
    const buttons = [...app.querySelectorAll<HTMLButtonElement>(".hy-header-actions button")];
    expect(buttons.map((b) => b.textContent?.trim())).toEqual(["Edite"]);
    expect(buttons[0]!.querySelector("kbd")!.textContent).toBe("e");
    const menu = [...app.querySelectorAll(".hy-header .hy-menu-item")].map((b) => b.textContent?.trim());
    expect(menu).toEqual(["History"]);
  });

  it("asks the confirm question before the form", async () => {
    server.pages["/p"] = page("/p", {
      actions: [{ id: "del", kind: "submit", label: "Delete", weight: "danger", confirm: "Sure?", scope: { level: "page" }, form: [{ name: "why", label: "Why", type: "text" }] }],
    });
    history.replaceState(null, "", "/p");
    await mount();
    app.querySelector<HTMLButtonElement>(".hy-header .hy-menu-item")!.click();
    await settle(app);
    expect(app.querySelector("dialog.hy-form-dialog")).toBeNull();
    [...app.querySelectorAll<HTMLButtonElement>("dialog.hy-confirm button")][1]!.click();
    await settle(app);
    expect(app.querySelector("dialog.hy-confirm")).toBeNull();
    expect(app.querySelector("dialog.hy-form-dialog")).not.toBeNull();
    expect(server.submits).toHaveLength(0);
  });

  it.each([
    ["yes", true, 1],
    ["cancel", false, 0],
  ])("asks an action's confirm question first: %s", async (_case, yes, sent) => {
    server.pages["/p"] = page("/p", {
      actions: [{ id: "del", kind: "submit", label: "Delete", weight: "danger", confirm: "Delete this?", scope: { level: "page" } }],
    });
    history.replaceState(null, "", "/p");
    await mount();
    app.querySelector<HTMLButtonElement>(".hy-header .hy-menu-item")!.click();
    await settle(app);
    const dialog = app.querySelector<HTMLDialogElement>("dialog.hy-confirm")!;
    expect(dialog.querySelector("h2")!.textContent?.trim()).toBe("Delete this?");
    expect(server.submits).toHaveLength(0);
    const [cancel, ok] = [...dialog.querySelectorAll<HTMLButtonElement>("button")];
    expect(ok!.classList.contains("hy-danger")).toBe(true);
    (yes ? ok : cancel)!.click();
    await settle(app);
    expect(server.submits).toHaveLength(sent);
    expect(app.querySelector("dialog.hy-confirm")).toBeNull();
  });

  it("clears the choice after a stored bulk action with a form", async () => {
    server.pages["/list"]!.actions![1]!.form = [{ name: "why", label: "Why", type: "text" }];
    await mount();
    const box = app.querySelector<HTMLInputElement>('[data-hy-id="a"] .hy-choose')!;
    box.checked = true;
    box.dispatchEvent(new Event("change"));
    await settle(app);
    [...app.querySelectorAll<HTMLButtonElement>(".hy-bulk button")].find((b) => b.textContent?.trim() === "Archive")!.click();
    await settle(app);
    app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!.requestSubmit();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ subjects: ["a"], values: { why: "" } });
    expect(app.querySelector(".hy-bulk")).toBeNull();
  });

  it("survives a page without a version", async () => {
    server.pages["/list"] = { path: "/list", title: "No version", position: "1", blocks: [] } as unknown as Page;
    await mount();
    expect(titles(app)).toEqual(["No version"]);
  });

  it("downloads with the token, and shows the server's upload problem", async () => {
    const seen: Headers[] = [];
    await mount((a) => {
      a.token = "tok";
      a.fetch = (async (i: RequestInfo | URL, init?: RequestInit) => {
        if (String(i).endsWith("/h/files/x")) {
          seen.push(new Headers(init?.headers));
          return new Response("data", { headers: { "Content-Disposition": 'attachment; filename="../a\u0007b.txt"' } });
        }
        if (String(i).endsWith("/h/upload")) return new Response(JSON.stringify({ code: "busy", detail: "Wait a moment." }), { status: 429 });
        return server.fetch(i, init);
      }) as typeof fetch;
    });
    URL.createObjectURL ??= () => "blob:x";
    URL.revokeObjectURL ??= () => {};
    const files = (app as unknown as { transport: FileTransport }).transport;
    await files.download("/files/x");
    expect(seen[0]!.get("Authorization")).toBe("Bearer tok");
    const el = document.createElement("hy-file") as HTMLElement & { transport: FileTransport };
    el.transport = files;
    document.body.append(el);
    await new Promise((r) => setTimeout(r, 0));
    const input = el.querySelector<HTMLInputElement>("input")!;
    Object.defineProperty(input, "files", { value: [new File(["x"], "a.txt")] });
    input.dispatchEvent(new Event("change"));
    for (let i = 0; i < 10; i++) await new Promise((r) => setTimeout(r, 0));
    expect(el.textContent).toContain("Wait a moment.");
    el.remove();
  });

  it("sends only chosen blocks that are still on the page", async () => {
    server.pages["/list"]!.actions![1]!.form = [{ name: "why", label: "Why", type: "text" }];
    await mount();
    for (const id of ["a", "b"]) {
      const box = app.querySelector<HTMLInputElement>(`[data-hy-id="${id}"] .hy-choose`)!;
      box.checked = true;
      box.dispatchEvent(new Event("change"));
    }
    await settle(app);
    [...app.querySelectorAll<HTMLButtonElement>(".hy-bulk button")].find((b) => b.textContent?.trim() === "Archive")!.click();
    await settle(app);
    // Block a leaves the page while the form is open.
    server.pages["/list"]!.blocks = server.pages["/list"]!.blocks.filter((b) => b.id !== "a");
    const screens = (app as unknown as { screens: Map<string, { ctx: { session: { load(): Promise<unknown> } } }> }).screens;
    await [...screens.values()][0]!.ctx.session.load();
    await settle(app);
    app.querySelector<HTMLFormElement>("dialog.hy-form-dialog form")!.requestSubmit();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ subjects: ["b"] });
  });

  it("draws a page no lens draws with the first layout that takes it", async () => {
    const r = new Renderers();
    r.layout((p) => (p.path === "/other" ? "LAYOUT" : null));
    r.layout((_p, root, _h, list) => html`<div class="wrapped">${list(root)}</div>`);
    await mount((a) => (a.renderers = r));
    expect(app.querySelector(".wrapped .hy-row")).not.toBeNull();
    [...app.querySelectorAll<HTMLElement>(".hy-nav-item")].find((b) => b.textContent?.trim() === "Other")!.click();
    await settle(app);
    expect(app.querySelector(".hy-page")?.textContent).toContain("LAYOUT");
  });

  it("never carries a lens element's state from one screen to another", async () => {
    class Keep extends HTMLElement {
      draft = "";
    }
    if (!customElements.get("keep-state")) customElements.define("keep-state", Keep);
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "v", lenses: { "deck@1": {} } });
    r.lens("v.deck@1", (p) => ({ value: p, problems: [], ok: true }), () => html`<keep-state></keep-state>`);
    server.pages["/list"]!.lens = "v.deck@1";
    server.pages["/item/a"]!.lens = "v.deck@1";
    server.pages["/item/a"]!.blocks = [{ id: "z", type: "halyard.entry@1", label: "Z" }];
    await mount((a) => {
      a.renderers = r;
      a.routing = "memory";
    });
    const screens = (app as unknown as { screens: Map<string, { ctx: { open(p: string): void } }> }).screens;
    [...screens.values()][0]!.ctx.open("/item/a");
    await settle(app);
    (app.querySelector("keep-state") as Keep).draft = "typed on the item";
    // Back to the cached list screen: no loading state in between.
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    expect((app.querySelector("keep-state") as Keep).draft).toBe("");
  });
});
