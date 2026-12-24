import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { capsHash, type Action, type Manifest, type Outcome, type Page, type Shell, type Submit } from "@sourcehaven/halyard";
import { html } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import type { HyRelationElement } from "../src/controls.js";
import { Renderers, type FileTransport } from "../src/index.js";
import { MAX_FINDINGS } from "../src/inspect.js";
import { problemCount } from "../src/panel.js";
import type { PageContext } from "../src/context.js";
import { keyActions } from "../src/keys.js";
import { hostFor } from "../src/views.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list", menu: "/_menu" };

/** One entry of a test menu page: its block id is its label in lower case. */
interface MenuItem {
  label: string;
  path: string;
  key?: string;
  region?: string;
  intent?: "task";
}

const defaultMenu: MenuItem[] = [
  { label: "List", path: "/list" },
  { label: "Other", path: "/other", key: "t" },
];

/** A menu page (spec 10.6) with one block per item, each with its own entry action. */
function menuPage(items: MenuItem[]): Page {
  return {
    halyard: "2.1",
    path: "/_menu",
    title: "Menu",
    position: "1",
    blocks: items.map((x) => ({ id: x.label.toLowerCase(), type: "halyard.entry@1", label: x.label })),
    actions: items.map(({ label, path, ...rest }) => ({
      id: `go-${label.toLowerCase()}`,
      kind: "open",
      label: "Open",
      to: path,
      scope: { level: "block", target: label.toLowerCase() },
      ...rest,
    })),
  };
}

const panes = {
  halyardManifest: 1,
  vocabulary: "panes",
  regions: { "sidebar@1": { props: {} }, "inspector@1": { props: {} }, "dock@1": { props: {} }, "flyout@1": { props: {} } },
};

/** Renderers that draw panes.sidebar@1 (leading, reset) and inspector@1 (trailing, push), but not dock@1. */
const regionRenderers = (): Renderers =>
  new Renderers().vocabulary(panes).region("panes.sidebar@1", { placement: "leading", rule: "reset" }).region("panes.inspector@1", { placement: "trailing", rule: "push" });

const page = (path: string, extra: Partial<Page> = {}): Page => ({ halyard: "2.1", path, title: path, position: "1", blocks: [], ...extra });

/** A form "f" labelled label over one input block per entry of inputs, with form actions of kind submit or open. */
function form(label: string, inputs: { label: string; props: Record<string, unknown> }[], actions: Partial<Action>[]): Pick<Page, "blocks" | "markup" | "actions"> {
  const blocks = inputs.map((x) => ({ id: `in:${String(x.props.name)}`, type: "halyard.input@1", label: x.label, props: x.props }));
  return {
    blocks,
    markup: [{ id: "f", kind: "halyard.form@1", label, start: blocks[0]!.id, end: blocks.at(-1)!.id }],
    actions: actions.map((a) => ({ kind: "submit", label: "", id: "", form: "f", scope: { level: "markup", target: "f" }, ...a }) as Action),
  };
}

/** Types v into el as the user does. */
function type(el: HTMLInputElement, v: string): void {
  el.value = v;
  el.dispatchEvent(new Event("input", { bubbles: true }));
}

/** The button of a form action, drawn after the form's blocks. */
function formButton(root: ParentNode, label: string): HTMLButtonElement {
  const b = [...root.querySelectorAll<HTMLButtonElement>("form.hy-form > .hy-buttons > button")].find((x) => x.textContent?.trim() === label);
  if (!b) throw new Error(`no form button ${label}`);
  return b;
}

class FakeServer {
  shell: Shell = shell;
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
        return json(this.shell);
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

/** The open control of the menu entry labelled label (spec 10.6). */
function menuEntry(app: HalyardAppElement, label: string): HTMLElement {
  return app.querySelector<HTMLElement>(`[data-hy-menu] [data-hy-id="${label.toLowerCase()}"] .hy-open`)!;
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

  const entry = (label: string): HTMLElement => menuEntry(app, label);

  beforeEach(() => {
    server = new FakeServer();
    server.pages["/_menu"] = menuPage(defaultMenu);
    server.pages["/list"] = page("/list", {
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A", class: "c" },
        { id: "b", type: "halyard.entry@1", label: "B", class: "c" },
        { id: "in:q", type: "halyard.input@1", label: "Search", props: { name: "q" } },
      ],
      actions: [
        { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", key: "o" },
        { id: "archive", kind: "submit", label: "Archive", scope: { level: "block" }, many: true },
        { id: "find", kind: "open", label: "Find", form: "f:find", scope: { level: "markup", target: "f:find" }, to: "/list", intent: "replace" },
      ],
      markup: [{ id: "f:find", kind: "halyard.form@1", label: "Find", start: "in:q", end: "in:q" }],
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

  it("draws page decorations with the page title and the menu page's at the app name", async () => {
    const manifest: Manifest = {
      halyardManifest: 1,
      vocabulary: "acme",
      decorations: {
        "logo@1": { appliesTo: ["page"], props: { path: { type: "string", role: "core" } } },
        "glow@1": { props: {} },
      },
    };
    server.pages["/_menu"] = { ...menuPage(defaultMenu), decor: [{ name: "acme.logo@1", props: { path: "/img/app.png" } }] };
    server.pages["/list"] = page("/list", {
      title: "List",
      decor: [{ name: "acme.logo@1", props: { path: "/img/client.png" } }, { name: "acme.glow@1" }],
    });
    const seen: string[] = [];
    let asset: ((path: string) => string | null) | undefined;
    await mount((a) => {
      a.asset = (path) => `http://localhost/h${path}`;
      a.renderers
        .vocabulary(manifest)
        .decoration("acme.logo@1", (p) => ({ ok: true, value: p as { path: string }, problems: [] }), (title, p, at) => {
          seen.push(at.on);
          asset = at.asset;
          return html`<img class="x-logo" src=${at.asset(p.path) ?? ""} alt="" />${title}`;
        })
        .decoration("acme.glow@1", (p) => ({ ok: true, value: p, problems: [] }), (v) => html`<i class="x-glow">${v}</i>`);
    });
    const head = app.querySelector(".hy-sidebar .hy-shell-title")!;
    expect(head.querySelector<HTMLImageElement>(".x-logo")!.getAttribute("src")).toBe("http://localhost/h/img/app.png");
    expect(head.textContent).toContain("Test");
    const title = app.querySelector(".hy-main-area .hy-title")!;
    expect(title.querySelector<HTMLImageElement>(".x-logo")!.getAttribute("src")).toBe("http://localhost/h/img/client.png");
    expect(title.textContent).toContain("List");
    // A decoration that does not name `page` is left out on a page.
    expect(title.querySelector(".x-glow")).toBeNull();
    expect(new Set(seen)).toEqual(new Set(["page"]));
    // The asset resolver a page decoration gets refuses anything but a server path.
    for (const bad of ["//evil.example/x.png", "https://evil.example/x.png", "/\\evil.example/x.png", "/a\u0000b.png", "javascript:alert(1)", "img.png"]) {
      expect(asset!(bad), bad).toBeNull();
    }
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

  it("hides and shows the sidebar by button and by Ctrl-\\, and remembers it", async () => {
    localStorage.removeItem("halyard.sidebarHidden");
    await mount();
    const sidebar = app.querySelector<HTMLElement>(".hy-sidebar")!;
    const hide = app.querySelector<HTMLButtonElement>(".hy-sidebar-head .hy-sidebar-toggle")!;
    expect(hide.getAttribute("aria-label")).toBe("Hide sidebar");
    expect(hide.getAttribute("aria-expanded")).toBe("true");
    expect(hide.getAttribute("aria-controls")).toBe(sidebar.id);
    expect(app.querySelector(".hy-sidebar-show")).toBeNull();
    hide.click();
    await settle(app);
    expect(sidebar.hidden).toBe(true);
    expect(app.querySelector<HTMLElement>(".hy-sidebar-resize")!.hidden).toBe(true);
    expect(app.querySelector(".hy-app")!.classList.contains("hy-sidebar-hidden")).toBe(true);
    const show = app.querySelector<HTMLButtonElement>(".hy-sidebar-show")!;
    expect(show.getAttribute("aria-label")).toBe("Show sidebar");
    expect(show.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(show);
    expect(localStorage.getItem("halyard.sidebarHidden")).toBe("1");
    // The menu page stays drawn, so it stays live.
    expect(sidebar.querySelector(".hy-menu-page")).not.toBeNull();
    // It stays hidden after a reload.
    app.remove();
    await mount();
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(true);
    // Ctrl-\ shows it again, with focus on the hide button; typing in a field leaves it alone.
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "\\", ctrlKey: true, bubbles: true }));
    await settle(app);
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(false);
    expect(document.activeElement).toBe(app.querySelector(".hy-sidebar-toggle"));
    expect(localStorage.getItem("halyard.sidebarHidden")).toBeNull();
    const field = document.createElement("input");
    document.body.append(field);
    field.dispatchEvent(new KeyboardEvent("keydown", { key: "\\", ctrlKey: true, bubbles: true }));
    await settle(app);
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(false);
    field.remove();
    // A stored value other than "1" does not hide it.
    app.remove();
    localStorage.setItem("halyard.sidebarHidden", "true");
    await mount();
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(false);
    localStorage.removeItem("halyard.sidebarHidden");
  });

  it("shows a hidden sidebar again when a leading region gets a page, and marks a failed menu", async () => {
    localStorage.setItem("halyard.sidebarHidden", "1");
    server.pages["/item/a"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    delete server.pages["/_menu"];
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(true);
    const show = app.querySelector<HTMLElement>(".hy-sidebar-show")!;
    expect(show.hasAttribute("data-hy-problem")).toBe(true);
    expect(show.getAttribute("aria-description")).toBe("The menu cannot load.");
    app.querySelector<HTMLAnchorElement>('[data-hy-id="a"] a.hy-open')!.click();
    await settle(app);
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(false);
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
    localStorage.removeItem("halyard.sidebarHidden");
  });

  it("draws the head a menu lens offers in place of the app name, inside the menu page's decorations", async () => {
    const manifest: Manifest = {
      halyardManifest: 1,
      vocabulary: "acme",
      lenses: { "side@1": {} },
      decorations: { "logo@1": { appliesTo: ["page"], props: {} } },
    };
    const asked: boolean[] = [];
    let fail = false;
    server.pages["/_menu"] = { ...menuPage(defaultMenu), lens: "acme.side@1", decor: [{ name: "acme.logo@1" }] };
    server.pages["/other"]!.lens = "acme.side@1";
    await mount((a) => {
      a.renderers
        .vocabulary(manifest)
        .decoration("acme.logo@1", (p) => ({ ok: true, value: p, problems: [] }), (title) => html`<span class="x-logo"><i class="x-mark"></i>${title}</span>`)
        .lens("acme.side@1", (p) => ({ ok: true, value: p, problems: [] }), (it) => {
          const headed = it.host.menuHead({ title: html`<button class="x-switch">Space ▾</button>`, after: html`<button class="x-plus">+</button>` });
          asked.push(headed);
          if (fail) throw new Error("boom");
          return html`<div class="x-body">${headed ? "" : "SWITCH"}${it.host.tree(it.root.children)}</div>`;
        });
    });
    const head = app.querySelector<HTMLElement>(".hy-sidebar nav[data-hy-menu] > .hy-menu-page-head")!;
    expect(head.querySelector(".x-logo .x-switch")).not.toBeNull();
    // Controls after the title stay outside the decorations (spec 20.4).
    expect(head.querySelector(".x-logo .x-plus")).toBeNull();
    expect(head.querySelector(":scope > .x-plus")).not.toBeNull();
    expect(app.querySelector(".hy-sidebar .x-body")!.textContent).not.toContain("SWITCH");
    // The app name stays for screen readers; the hide button floats on the head's row.
    const name = app.querySelector<HTMLElement>(".hy-sidebar .hy-shell-title")!;
    expect(name.classList.contains("hy-visually-hidden")).toBe(true);
    expect(name.textContent).toBe("Test");
    expect(app.querySelector(".hy-sidebar-head")!.classList.contains("hy-head-over")).toBe(true);
    expect(asked).toContain(true);
    // The same lens on a screen gets false, and its offer is not drawn.
    asked.length = 0;
    entry("Other").click();
    await settle(app);
    expect(asked.at(-1)).toBe(false);
    expect(app.querySelector(".hy-main-area .x-body")!.textContent).toContain("SWITCH");
    expect(app.querySelectorAll(".hy-menu-page-head")).toHaveLength(1);
    // A lens that fails after its offer draws no head: the list and the app name show.
    fail = true;
    vi.spyOn(console, "warn").mockImplementation(() => {});
    app.remove();
    await mount((a) => {
      a.renderers
        .vocabulary(manifest)
        .decoration("acme.logo@1", (p) => ({ ok: true, value: p, problems: [] }), (title) => html`<span class="x-logo">${title}</span>`)
        .lens("acme.side@1", (p) => ({ ok: true, value: p, problems: [] }), (it) => {
          it.host.menuHead({ title: html`<button class="x-switch">Space</button>` });
          throw new Error("boom");
        });
    });
    expect(app.querySelector(".hy-menu-page-head")).toBeNull();
    expect(app.querySelector(".hy-sidebar .hy-shell-title")!.classList.contains("hy-visually-hidden")).toBe(false);
    expect(app.querySelector(".hy-sidebar .hy-shell-title .x-logo")?.textContent).toBe("Test");
  });

  it("draws a menu page in a top bar when its lens asks for it, per screen (spec 10.6)", async () => {
    const manifest: Manifest = { halyardManifest: 1, vocabulary: "acme", lenses: { "bar@1": {} } };
    const asked: (string | null)[] = [];
    let check = true;
    server.pages["/_top"] = { ...menuPage([{ label: "List", path: "/list" }, { label: "Other", path: "/other" }]), path: "/_top", lens: "acme.bar@1" };
    server.pages["/other"] = page("/other", { title: "Other", menu: "/_top", lens: "acme.bar@1" });
    await mount((a) => {
      a.footer = () => html`<button class="x-theme">Theme</button>`;
      a.renderers.vocabulary(manifest).lens(
        "acme.bar@1",
        (p) => ({ ok: true, value: p, problems: [] }),
        (it) => {
          asked.push(it.host.menuPlacement());
          return html`<div class="x-bar">${it.host.tree(it.root.children)}</div>`;
        },
        { check: () => check, placement: () => "top" },
      );
    });
    // The shell's menu has no such lens: the sidebar, as before.
    expect(app.querySelector(".hy-sidebar")).not.toBeNull();
    expect(app.querySelector(".hy-appbar")).toBeNull();
    entry("Other").click();
    await settle(app);
    const bar = app.querySelector<HTMLElement>(".hy-app > header.hy-appbar")!;
    expect(bar).not.toBeNull();
    expect(app.querySelector(".hy-app")!.classList.contains("hy-menu-top")).toBe(true);
    expect(app.querySelector(".hy-sidebar, .hy-sidebar-toggle, .hy-sidebar-resize")).toBeNull();
    // The name, the menu page, then the app's own controls.
    expect([...bar.children].map((c) => c.className)).toEqual(["hy-shell-title", "hy-region hy-menu-page", "hy-appbar-end"]);
    expect(bar.querySelector("nav[data-hy-menu] .x-bar")).not.toBeNull();
    expect(bar.querySelector(".hy-appbar-end .x-theme")).not.toBeNull();
    expect(asked).toContain("top");
    // The same lens on a screen is not the menu page.
    expect(asked).toContain(null);
    expect(app.querySelector(".hy-main-area .x-bar")).not.toBeNull();
    // Ctrl-\ does not hide a bar.
    app.querySelector(".hy-main-area")!.dispatchEvent(new KeyboardEvent("keydown", { key: "\\", ctrlKey: true, bubbles: true }));
    await settle(app);
    expect(app.querySelector(".hy-app")!.classList.contains("hy-sidebar-hidden")).toBe(false);
    // Leaving for a screen with the shell's menu brings the sidebar back; focus that was in the bar goes to the screen.
    const back = menuEntry(app, "List");
    back.focus();
    back.click();
    await settle(app);
    expect(app.querySelector(".hy-appbar")).toBeNull();
    expect(app.querySelector<HTMLElement>(".hy-sidebar")!.hidden).toBe(false);
    expect(app.querySelector(".hy-main-area")!.contains(document.activeElement)).toBe(true);
    // A page the lens cannot draw stays in the sidebar.
    check = false;
    vi.spyOn(console, "warn").mockImplementation(() => {});
    entry("Other").click();
    await settle(app);
    expect(app.querySelector(".hy-appbar")).toBeNull();
    expect(app.querySelector(".hy-sidebar [data-hy-menu]")).not.toBeNull();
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

  it("shows an empty region frame,  while the region page loads", async () => {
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
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')).not.toBeNull();
    release();
    await settle(app);
    expect(app.querySelector('.hy-sidebar [data-hy-region="nav"]')?.textContent).toContain("Go other");
  });

  it("shows an empty region frame when the region's path answers 404, and the main page still works", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/side" }];
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    await mount((a) => (a.renderers = regionRenderers()));
    expect(errors).not.toHaveBeenCalled();
    const frame = app.querySelector('.hy-sidebar [data-hy-region="nav"]');
    expect(frame).not.toBeNull();
    expect(frame?.querySelector(".hy-entry, .hy-title")).toBeNull();
    expect(server.fetched.filter((p) => p === "/side").length).toBe(1);
    app.querySelector<HTMLAnchorElement>('[data-hy-id="a"] a.hy-open')!.click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
  });

  it("keeps the region page through a hidden tab, and opens each stream once on show", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { blocks: [{ id: "go", type: "halyard.entry@1", label: "Go other" }] });
    await mount((a) => (a.renderers = regionRenderers()));
    // The menu page has its own stream, counted apart.
    const streams = (): number => server.urls.filter((u) => u.includes("/h/stream") && !u.includes("%2F_menu")).length;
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

  it("keeps a page-declared inspector mounted under a task and on return", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
    server.pages["/new"] = page("/new", { title: "New" });
    server.pages["/_menu"] = menuPage([...defaultMenu, { label: "New", path: "/new", intent: "task" }]);
    await mount(a => { a.renderers = regionRenderers(); });
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const panel = app.querySelector(".hy-regions-trailing");
    expect(panel?.textContent).toContain("Item A");
    entry("New").click();
    await settle(app);
    expect(app.querySelector("dialog.hy-task")?.textContent).toContain("New");
    expect(app.querySelector(".hy-regions-trailing")).toBe(panel);
    app.querySelector<HTMLButtonElement>("dialog.hy-task .hy-close")!.click();
    await settle(app);
    expect(app.querySelector("dialog.hy-task")).toBeNull();
    expect(app.querySelector(".hy-regions-trailing")).toBe(panel);
    expect(panel?.textContent).toContain("Item A");
  });

  it("moves through offered inspector rows without changing the main screen", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block", target: { class: "c" } }, to: "/item/{id}", region: "detail" };
    server.pages["/item/b"] = page("/item/b", { title: "Item B" });
    await mount(a => { a.renderers = regionRenderers().region("panes.inspector@1", {
      placement: "trailing", rule: "push", adjacent: true, tools: page => page.path,
    }); });
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const buttons = () => app.querySelectorAll<HTMLButtonElement>(".hy-adjacent button");
    expect(buttons()[1]!.disabled).toBe(true);
    buttons()[0]!.click();
    await settle(app);
    expect(app.querySelector(".hy-region-tools")?.textContent).toContain("/item/b");
    expect(buttons()[0]!.disabled).toBe(true);
    buttons()[1]!.click();
    await settle(app);
    expect(app.querySelector(".hy-region-title")?.textContent).toContain("Item A");
    expect(titles(app)).toEqual(["/list"]);
  });

  it("draws a region page's facts in its region header", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
    server.pages["/item/a"]!.facts = [{ label: "Status", value: "Done", tone: "success" }, { label: "Key", value: "A-1" }];
    await mount((a) => (a.renderers = regionRenderers()));
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const header = app.querySelector('[data-hy-region="detail"] .hy-region-header .hy-heading')!;
    expect(header.firstElementChild?.textContent?.trim()).toBe("Item A");
    expect([...header.querySelectorAll(".hy-fact")].map((f) => f.getAttribute("aria-label"))).toEqual(["Status, Done", "Key, A-1"]);
    expect(header.querySelector(".hy-tone-success")?.textContent?.trim()).toBe("Status, Done");
    expect(header.querySelector(".hy-tone-success .hy-visually-hidden")?.textContent).toBe("Status, ");
  });

  it("draws a transient overlay region with 2 pages, updates a page in place, and closes on Escape and on a screen change", async () => {
    const tasks = page("/tasks", {
      title: "Tasks",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A" },
        { id: "b", type: "halyard.entry@1", label: "B" },
        { id: "in:q", type: "halyard.input@1", label: "Search", props: { name: "q" } },
      ],
      actions: [
        { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "peek" },
        { id: "find", kind: "open", label: "Find", form: "f:find", scope: { level: "markup", target: "f:find" }, to: "/tasks" },
      ],
      markup: [{ id: "f:find", kind: "halyard.form@1", label: "Find", start: "in:q", end: "in:q" }],
    });
    server.pages["/tasks"] = tasks;
    server.pages["/item/b"] = page("/item/b", { title: "Item B" });
    server.pages["/_menu"] = menuPage([{ label: "List", path: "/list" }, { label: "Other", path: "/other" }, { label: "Tasks", path: "/tasks", region: "peek" }]);
    server.shell = {
      ...shell,
      regions: [{ id: "peek", type: "panes.flyout@1" }],
    };
    await mount((a) => (a.renderers = regionRenderers().region("panes.flyout@1", { placement: "overlay", rule: "reset", pages: 2, transient: true, tools: (page) => html`<button class="expand">${page.title}</button>` })));
    const overlay = (): Element | null => app.querySelector('.hy-regions-overlay [data-hy-region="peek"][data-hy-region-type="panes.flyout@1"]');
    expect(overlay()).toBeNull();
    entry("Tasks").click();
    await settle(app);
    expect(titles(app)).toEqual(["/list"]);
    expect(overlay()?.textContent).toContain("Tasks");
    expect(overlay()?.querySelector(".hy-region-header .expand")?.textContent).toBe("Tasks");
    // A row opens beside the list; a second row replaces it.
    overlay()!.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const columns = (): string[] => [...overlay()!.querySelectorAll(".hy-region-column .hy-region-title")].map((x) => x.textContent!.trim());
    expect(columns()).toEqual(["Tasks", "Item A"]);
    overlay()!.querySelector<HTMLElement>('.hy-region-column [data-hy-id="b"] .hy-open')!.click();
    await settle(app);
    expect(columns()).toEqual(["Tasks", "Item B"]);
    expect(server.fetched.filter((p) => p === "/tasks").length).toBe(1);
    // A query on the list updates it in place; the detail stays and the screen does not move.
    const input = overlay()!.querySelector<HTMLInputElement>('.hy-region-column input[data-hy-input="in:q"]')!;
    type(input, "x");
    formButton(overlay()!, "Find").click();
    await settle(app);
    expect(server.fetched).toContain("/tasks?q=x");
    expect(columns()).toEqual(["Tasks", "Item B"]);
    expect(titles(app)).toEqual(["/list"]);
    // Escape closes the top page.
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    await settle(app);
    expect(overlay()?.querySelector(".hy-region-column")).toBeNull();
    expect(overlay()?.textContent).toContain("Tasks");
    // Another screen closes the transient region.
    entry("Other").click();
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
    expect(overlay()).toBeNull();
    // Without an exit animation in the theme, nothing stays behind.
    expect(app.querySelector(".hy-leaving")).toBeNull();
  });

  it("keeps a closed overlay and a closed second page on view, inert, while the theme animates them out", async () => {
    const style = document.createElement("style");
    style.textContent = "@keyframes hy-test-leave { to { opacity: 0; } } .hy-leaving { animation-name: hy-test-leave; animation-duration: 50ms; }";
    document.head.append(style);
    try {
      server.pages["/tasks"] = page("/tasks", {
        title: "Tasks",
        blocks: [{ id: "a", type: "halyard.entry@1", label: "A" }],
        actions: [{ id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "peek" }],
      });
      server.pages["/_menu"] = menuPage([...defaultMenu, { label: "Tasks", path: "/tasks", region: "peek" }]);
      server.shell = { ...shell, regions: [{ id: "peek", type: "panes.flyout@1" }] };
      await mount((a) => (a.renderers = regionRenderers().region("panes.flyout@1", { placement: "overlay", rule: "reset", pages: 2, transient: true })));
      const escape = (): boolean => document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      const leaving = (): HTMLElement[] => [...app.querySelectorAll<HTMLElement>(".hy-leaving")];
      entry("Tasks").click();
      await settle(app);
      app.querySelector<HTMLElement>('[data-hy-region="peek"] [data-hy-id="a"] .hy-open')!.click();
      await settle(app);
      // Closing the second page leaves it beside the list until its animation ends.
      escape();
      await settle(app);
      const page2 = leaving() as [HTMLElement];
      expect(page2).toHaveLength(1);
      expect(page2[0].matches(".hy-regions-overlay:not(.hy-leaving) > .hy-region-column")).toBe(true);
      expect(page2[0].textContent).toContain("Item A");
      expect(page2[0].inert).toBe(true);
      expect(page2[0].getAttribute("aria-hidden")).toBe("true");
      expect(page2[0].querySelector("[data-hy-screen]")).toBeNull();
      // Focus goes back to the row that opened the page (spec 10.2.3).
      expect(document.activeElement?.closest('[data-hy-screen="hy-region-peek"] [data-hy-id="a"]')).not.toBeNull();
      page2[0].dispatchEvent(new Event("animationend"));
      expect(leaving()).toHaveLength(0);
      // Closing the overlay leaves the whole overlay; opening it again drops the leaving one at once.
      escape();
      await settle(app);
      expect(app.querySelector(".hy-regions-overlay:not(.hy-leaving)")).toBeNull();
      expect(leaving().map((x) => x.className)).toEqual(["hy-regions-overlay hy-leaving"]);
      expect(leaving()[0]!.querySelector("[data-hy-region]")).toBeNull();
      entry("Tasks").click();
      await settle(app);
      expect(leaving()).toHaveLength(0);
      expect(app.querySelectorAll(".hy-regions-overlay")).toHaveLength(1);
      // Without animationend, the element goes after its animation time.
      escape();
      await settle(app);
      expect(leaving()).toHaveLength(1);
      await new Promise((r) => setTimeout(r, 200));
      expect(leaving()).toHaveLength(0);
      // An outside click leaves with the same animation.
      entry("Tasks").click();
      await settle(app);
      press(app.querySelector('.hy-main-area [data-hy-id="a"]')!);
      await settle(app);
      expect(leaving().map((x) => x.className)).toEqual(["hy-regions-overlay hy-leaving"]);
    } finally {
      style.remove();
    }
  });

  /** A flyout over /list: shell entry Tasks opens /tasks in region peek, whose rows open /item/{id} beside it. */
  async function mountFlyout(): Promise<void> {
    server.pages["/tasks"] = page("/tasks", {
      title: "Tasks",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A" },
        { id: "b", type: "halyard.entry@1", label: "B" },
        { id: "in:q", type: "halyard.input@1", label: "Search", props: { name: "q" } },
      ],
      actions: [
        { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "peek" },
        { id: "find", kind: "open", label: "Find", form: "f:find", scope: { level: "markup", target: "f:find" }, to: "/tasks" },
      ],
      markup: [{ id: "f:find", kind: "halyard.form@1", label: "Find", start: "in:q", end: "in:q" }],
    });
    server.pages["/item/b"] = page("/item/b", { title: "Item B" });
    server.pages["/_menu"] = menuPage([{ label: "List", path: "/list" }, { label: "Tasks", path: "/tasks", region: "peek" }]);
    server.shell = { ...shell, regions: [{ id: "peek", type: "panes.flyout@1" }] };
    await mount((a) => (a.renderers = regionRenderers().region("panes.flyout@1", { placement: "overlay", rule: "reset", pages: 2, transient: true })));
  }
  const tasksEntry = (): HTMLElement => entry("Tasks");
  const flyout = (): Element | null => app.querySelector('.hy-regions-overlay:not(.hy-leaving) [data-hy-region="peek"]');
  const flyoutColumns = (): string[] => [...(flyout()?.querySelectorAll(".hy-region-column .hy-region-title") ?? [])].map((x) => x.textContent!.trim());
  /** Presses the primary button on down and releases it on up, with the click that follows, as a pointer does. */
  function press(down: Element, up: Element = down, init: MouseEventInit = {}): void {
    const opts = { bubbles: true, cancelable: true, composed: true, button: 0, ...init };
    down.dispatchEvent(new PointerEvent("pointerdown", { ...opts, pointerId: 1 }));
    down.dispatchEvent(new MouseEvent("mousedown", opts));
    up.dispatchEvent(new PointerEvent("pointerup", { ...opts, pointerId: 1 }));
    up.dispatchEvent(new MouseEvent("mouseup", opts));
    const common = down === up ? down : app;
    common.dispatchEvent(new MouseEvent("click", { ...opts, detail: 1 }));
  }

  it("keeps the list scroll position when a flyout gains or loses its second column", async () => {
    await mountFlyout();
    tasksEntry().click();
    await settle(app);
    const list = (): HTMLElement => (flyout()!.querySelector(".hy-region-column") ?? flyout()) as HTMLElement;
    const open = (id: string) => list().querySelector<HTMLElement>(`[data-hy-id="${id}"] .hy-open`)!.click();
    list().scrollTop = 408;
    open("b");
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item B"]);
    expect(list().scrollTop).toBe(408);
    expect(flyout()!.querySelector(".hy-region-column:last-child")!.scrollTop).toBe(0);
    list().scrollTop = 160;
    open("a");
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item A"]);
    expect(list().scrollTop).toBe(160);
    open("a");
    await settle(app);
    expect(flyoutColumns()).toEqual([]);
    expect(list().scrollTop).toBe(160);
  });

  it("closes an overlay page when its opener is activated again, and focus goes back to it (spec 10.2.3)", async () => {
    await mountFlyout();
    tasksEntry().click();
    await settle(app);
    expect(flyout()?.textContent).toContain("Tasks");
    // The same menu entry closes what it opened, and focus returns to it.
    tasksEntry().click();
    await settle(app);
    expect(flyout()).toBeNull();
    expect(document.activeElement).toBe(tasksEntry());
    tasksEntry().click();
    await settle(app);
    const row = (id: string): HTMLElement => flyout()!.querySelector<HTMLElement>(`[data-hy-id="${id}"] .hy-open`)!;
    row("a").click();
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item A"]);
    // The same row closes the page beside the list; focus goes to that row.
    row("a").click();
    await settle(app);
    expect(flyoutColumns()).toEqual([]);
    expect(flyout()?.textContent).toContain("Tasks");
    expect(document.activeElement?.closest('[data-hy-region="peek"] [data-hy-id="a"]')).not.toBeNull();
    // Another row opens; the second click of a double click does not close it.
    row("b").click();
    await settle(app);
    row("b").dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 2 }));
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item B"]);
    // An update in place of the list keeps the opener of the page beside it.
    const input = flyout()!.querySelector<HTMLInputElement>('.hy-region-column input[data-hy-input="in:q"]')!;
    type(input, "x");
    formButton(flyout()!, "Find").click();
    await settle(app);
    expect(server.fetched).toContain("/tasks?q=x");
    expect(flyoutColumns()).toEqual(["Tasks", "Item B"]);
    flyout()!.querySelector<HTMLElement>('.hy-region-column [data-hy-id="b"] .hy-open')!.click();
    await settle(app);
    expect(flyoutColumns()).toEqual([]);
    // The menu entry pushed the bottom page: it closes the whole stack.
    row("a").click();
    await settle(app);
    tasksEntry().click();
    await settle(app);
    expect(flyout()).toBeNull();
    expect(titles(app)).toEqual(["/list"]);
  });

  it("closes the top overlay page on a click on the screen it covers, which reaches nothing there (spec 10.2.3)", async () => {
    await mountFlyout();
    tasksEntry().click();
    await settle(app);
    flyout()!.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item A"]);
    const screenRow = (): HTMLElement => app.querySelector<HTMLElement>('.hy-main-area [data-hy-id="a"] .hy-open')!;
    // A drag from the overlay to the screen closes nothing.
    press(flyout()!.querySelector(".hy-region-title")!, screenRow());
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item A"]);
    // Another button, or a modifier key, is not an outside click.
    press(screenRow(), screenRow(), { button: 2 });
    press(screenRow(), screenRow(), { shiftKey: true });
    await settle(app);
    expect(flyoutColumns()).toEqual(["Tasks", "Item A"]);
    // A click on a row behind the overlay only closes the top page; the row's action does not run.
    const before = server.fetched.length;
    press(screenRow());
    await settle(app);
    expect(flyoutColumns()).toEqual([]);
    expect(flyout()?.textContent).toContain("Tasks");
    expect(titles(app)).toEqual(["/list"]);
    expect(server.fetched.length).toBe(before);
    expect(document.activeElement?.closest('[data-hy-region="peek"] [data-hy-id="a"]')).not.toBeNull();
    press(screenRow());
    await settle(app);
    expect(flyout()).toBeNull();
    expect(titles(app)).toEqual(["/list"]);
    expect(document.activeElement).toBe(tasksEntry());
    // With no overlay, the same click acts as usual.
    press(screenRow());
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
  });

  it("does not take a drag on the screen, or a click while a dialog is open, as an outside click (spec 10.2.3)", async () => {
    await mountFlyout();
    tasksEntry().click();
    await settle(app);
    const row = app.querySelector<HTMLElement>('.hy-main-area [data-hy-id="a"]')!;
    press(row, row, { clientX: 10, clientY: 10 });
    const opts = { bubbles: true, cancelable: true, button: 0, pointerId: 1 };
    row.dispatchEvent(new PointerEvent("pointerdown", { ...opts, clientX: 10, clientY: 10 }));
    row.dispatchEvent(new PointerEvent("pointerup", { ...opts, clientX: 80, clientY: 10 }));
    row.dispatchEvent(new MouseEvent("click", { ...opts, detail: 1 }));
    await settle(app);
    expect(flyout()).toBeNull();
    tasksEntry().click();
    await settle(app);
    row.dispatchEvent(new PointerEvent("pointerdown", { ...opts, clientX: 10, clientY: 10 }));
    row.dispatchEvent(new PointerEvent("pointerup", { ...opts, clientX: 80, clientY: 10 }));
    await settle(app);
    expect(flyout()?.textContent).toContain("Tasks");
    const dialog = document.createElement("dialog");
    dialog.setAttribute("open", "");
    app.append(dialog);
    press(row);
    await settle(app);
    expect(flyout()?.textContent).toContain("Tasks");
    dialog.remove();
  });

  it("asks before an outside click or a toggle drops unsaved edits in the overlay (spec 10.2.5)", async () => {
    await mountFlyout();
    server.pages["/tasks"] = page("/tasks", { title: "Tasks", ...form("Edit", [{ label: "Name", props: { name: "n" } }], [{ id: "save", label: "Save" }]) });
    tasksEntry().click();
    await settle(app);
    type(flyout()!.querySelector<HTMLInputElement>('input[data-hy-input="in:n"]')!, "draft");
    await settle(app);
    const ask = vi.fn(() => false);
    vi.stubGlobal("confirm", ask);
    press(app.querySelector('.hy-main-area [data-hy-id="a"]')!);
    await settle(app);
    expect(ask).toHaveBeenCalledTimes(1);
    expect(flyout()?.textContent).toContain("Tasks");
    expect(titles(app)).toEqual(["/list"]);
    tasksEntry().click();
    await settle(app);
    expect(ask).toHaveBeenCalledTimes(2);
    expect(flyout()?.textContent).toContain("Tasks");
    ask.mockReturnValue(true);
    tasksEntry().click();
    await settle(app);
    expect(flyout()).toBeNull();
    vi.unstubAllGlobals();
  });

  it("keeps the overlay when a click on the screen closes an open menu first (spec 10.2.3)", async () => {
    await mountFlyout();
    tasksEntry().click();
    await settle(app);
    const menu = document.createElement("details");
    menu.className = "hy-menu";
    menu.open = true;
    app.querySelector(".hy-main-area")!.append(menu);
    press(app.querySelector('.hy-main-area [data-hy-id="b"]')!);
    await settle(app);
    expect(menu.open).toBe(false);
    expect(flyout()?.textContent).toContain("Tasks");
    menu.remove();
  });

  it("keeps an overlay region and its pages on view while a page opened in it loads (spec 10.2.4)", async () => {
    server.pages["/tasks"] = page("/tasks", {
      title: "Tasks",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A" },
        { id: "b", type: "halyard.entry@1", label: "B" },
      ],
      actions: [{ id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "peek" }],
    });
    server.pages["/item/b"] = page("/item/b", { title: "Item B" });
    server.pages["/_menu"] = menuPage([{ label: "List", path: "/list" }, { label: "Tasks", path: "/tasks", region: "peek" }]);
    server.shell = { ...shell, regions: [{ id: "peek", type: "panes.flyout@1" }] };
    let release: () => void = () => {};
    let gate: Promise<void> | null = null;
    const inner = server.fetch;
    server.fetch = async (input, init) => {
      if (gate && String(input).includes("%2Fitem%2F")) await gate;
      return inner(input, init);
    };
    await mount((a) => (a.renderers = regionRenderers().region("panes.flyout@1", { placement: "overlay", rule: "reset", pages: 2, transient: true })));
    const overlay = (): Element | null => app.querySelector(".hy-regions-overlay");
    const columns = (): string[] => [...overlay()!.querySelectorAll(".hy-region-column .hy-region-title")].map((x) => x.textContent!.trim());
    entry("Tasks").click();
    await settle(app);
    const drawn = overlay();
    expect(drawn?.textContent).toContain("Tasks");
    // The list stays alone until the page it opened arrives.
    gate = new Promise((r) => (release = r));
    drawn!.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    expect(overlay()).toBe(drawn);
    expect(overlay()!.querySelector(".hy-region-column")).toBeNull();
    expect(overlay()!.querySelector('[data-hy-region="peek"]')?.textContent).toContain("Tasks");
    release();
    await settle(app);
    expect(overlay()).toBe(drawn);
    expect(columns()).toEqual(["Tasks", "Item A"]);
    // A second row keeps the first detail on view until its own arrives.
    gate = new Promise((r) => (release = r));
    overlay()!.querySelector<HTMLElement>('.hy-region-column [data-hy-id="b"] .hy-open')!.click();
    await settle(app);
    expect(overlay()).toBe(drawn);
    expect(columns()).toEqual(["Tasks", "Item A"]);
    release();
    await settle(app);
    expect(overlay()).toBe(drawn);
    expect(columns()).toEqual(["Tasks", "Item B"]);
  });

  it("opens a menu entry with region in that region, and as a screen without it (spec 10.2.3)", async () => {
    server.pages["/_menu"] = menuPage([{ label: "List", path: "/list" }, { label: "Mine", path: "/item/a", region: "detail", key: "m" }]);
    server.shell = { ...shell };
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    await mount((a) => (a.renderers = regionRenderers()));
    expect(app.querySelector('[data-hy-menu] [data-hy-id="mine"]')!.getAttribute("aria-current")).toBeNull();
    entry("Mine").click();
    await settle(app);
    expect(titles(app)).toEqual(["/list"]);
    expect(app.querySelector('.hy-regions-trailing [data-hy-region="detail"]')?.textContent).toContain("Item A");
    // Choosing it again fetches the region page again and adds nothing.
    const before = server.fetched.filter((p) => p === "/item/a").length;
    entry("Mine").click();
    await settle(app);
    expect(server.fetched.filter((p) => p === "/item/a").length).toBe(before + 1);
    expect(app.querySelectorAll('[data-hy-region="detail"] .hy-close').length).toBe(1);
    app.querySelector<HTMLButtonElement>('[data-hy-region="detail"] .hy-close')!.click();
    await settle(app);
    expect(app.querySelector(".hy-regions-trailing")).toBeNull();
    // Its key opens it in the region as well.
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "g", bubbles: true }));
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "m", bubbles: true }));
    await settle(app);
    expect(titles(app)).toEqual(["/list"]);
    expect(app.querySelector('[data-hy-region="detail"]')?.textContent).toContain("Item A");
  });

  it("applies the app's preferred route on a direct sidebar click", async () => {
    server.pages["/_menu"] = menuPage([{ label: "Mine", path: "/item/b" }]);
    await mount(a => {
      a.navigationTools = {
        menu: path => path === "/item/b" ? "/item/a" : path,
        recent: () => [], restore: () => null, visit: () => {},
      };
    });
    entry("Mine").click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
  });

  it("opens a menu entry with region as a screen when the screen has no such region", async () => {
    server.pages["/_menu"] = menuPage([{ label: "List", path: "/list" }, { label: "Mine", path: "/item/a", region: "detail" }]);
    server.shell = { ...shell };
    await mount((a) => (a.renderers = regionRenderers()));
    entry("Mine").click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
  });

  it("fetches the menu with the first screen and draws it as a navigation landmark before the regions (spec 10.6)", async () => {
    server.pages["/list"]!.regions = [{ id: "nav", type: "panes.sidebar@1", path: "/side" }];
    server.pages["/side"] = page("/side", { blocks: [{ id: "s", type: "halyard.entry@1", label: "Side" }] });
    // The first page answers only when released: the menu request must not wait for it.
    let release: () => void = () => {};
    const held = new Promise<void>((r) => (release = r));
    const inner = server.fetch;
    server.fetch = async (input, init) => {
      if (String(input).includes("/h/page") && String(input).includes("path=%2Flist")) await held;
      return inner(input, init);
    };
    await mount((a) => (a.renderers = regionRenderers()));
    expect(server.fetched).toEqual(["/_menu"]);
    expect(app.querySelector('[data-hy-menu] [data-hy-id="other"]')).not.toBeNull();
    expect(titles(app)).not.toContain("/list");
    release();
    await settle(app);
    expect(server.fetched.slice(0, 2)).toEqual(["/_menu", "/list"]);
    const nav = app.querySelector("nav.hy-menu-page[data-hy-menu]")!;
    expect(nav.getAttribute("aria-label")).toBe("Menu");
    const sidebar = [...app.querySelector(".hy-sidebar")!.children].map((x) => x.getAttribute("data-hy-menu") !== null ? "menu" : (x.getAttribute("data-hy-region") ?? ""));
    expect(sidebar.filter(Boolean)).toEqual(["menu", "nav"]);
    expect(nav.querySelector('[data-hy-id="list"]')!.getAttribute("aria-current")).toBe("page");
    expect(nav.querySelector('[data-hy-id="other"]')!.getAttribute("aria-current")).toBeNull();
  });

  it("keeps the menu while the screen's menu path stays, and follows a page's own menu (spec 10.6)", async () => {
    server.pages["/_space"] = { ...menuPage([{ label: "Space", path: "/item/a" }]), path: "/_space", title: "Space" };
    server.pages["/item/a"]!.menu = "/_space";
    await mount();
    entry("Other").click();
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
    expect(server.fetched.filter((p) => p === "/_menu")).toHaveLength(1);
    expect(app.querySelector('[data-hy-menu] [data-hy-id="other"]')!.getAttribute("aria-current")).toBe("page");
    entry("List").click();
    await settle(app);
    app.querySelector<HTMLElement>('.hy-main-area [data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    expect(titles(app)).toEqual(["Item A"]);
    expect(app.querySelector("[data-hy-menu]")!.getAttribute("aria-label")).toBe("Space");
    expect(entry("Space")).not.toBeNull();
    expect(entry("Other")).toBeNull();
  });

  it("reports a bad menu path and a menu page with more than 3 main entries to developers (spec 10.6)", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    server.shell = { ...shell, menu: "/_menu" };
    server.pages["/other"]!.menu = "//evil";
    server.pages["/_menu"] = menuPage([1, 2, 3, 4].map((i) => ({ label: `M${i}`, path: `/m${i}` })));
    server.pages["/_menu"].actions = server.pages["/_menu"].actions!.map((a) => ({ ...a, weight: "main" }));
    server.pages["/_menu"].blocks.push({ id: "other", type: "halyard.entry@1", label: "Other" });
    server.pages["/_menu"].actions!.push({ id: "go-other", kind: "open", label: "Open", to: "/other", scope: { level: "block", target: "other" } });
    await mount();
    expect(warn.mock.calls.map((c) => String(c[0]))).toContain("halyard: menu page /_menu: menu: more than 3 main entries");
    entry("Other").click();
    await settle(app);
    expect(titles(app)).toEqual(["Other"]);
    expect(warn.mock.calls.map((c) => String(c[0]))).toContain("halyard: page /other: menu: the path breaks the path rules");
    // A bad page menu counts as absent: the shell's stays.
    expect(server.fetched.filter((p) => p === "/_menu")).toHaveLength(1);
  });

  it("updates the menu in place before choosing an entry (spec 10.6)", async () => {
    server.pages["/_menu"] = menuPage([...defaultMenu, { label: "More", path: "/_menu?all=1", region: "peek" }]);
    server.pages["/list"]!.regions = [{ id: "peek", type: "panes.inspector@1" }];
    await mount((a) => (a.renderers = regionRenderers()));
    entry("More").click();
    await settle(app);
    expect(server.fetched).toContain("/_menu?all=1");
    // The region stays empty: the entry did not open there.
    expect(app.querySelector(".hy-regions-trailing")).toBeNull();
    expect(titles(app)).toEqual(["/list"]);
  });

  it("shows a failed menu with a retry, and the screen stays (spec 10.6)", async () => {
    const menu = server.pages["/_menu"]!;
    delete server.pages["/_menu"];
    await mount();
    expect(titles(app)).toEqual(["/list"]);
    const failed = app.querySelector("[data-hy-menu] .hy-unavailable[role=alert]");
    expect(failed).not.toBeNull();
    server.pages["/_menu"] = menu;
    failed!.querySelector<HTMLButtonElement>("button")!.click();
    await settle(app);
    expect(app.querySelector("[data-hy-menu] .hy-unavailable")).toBeNull();
    expect(entry("Other")).not.toBeNull();
  });

  it("opens a menu entry with intent task over the current screen (spec 10.6)", async () => {
    server.pages["/new"] = page("/new", { title: "New" });
    server.pages["/_menu"] = menuPage([...defaultMenu, { label: "New", path: "/new", intent: "task" }]);
    await mount();
    entry("New").click();
    await settle(app);
    expect(app.querySelector("dialog.hy-task")?.textContent).toContain("New");
    expect(app.querySelector(".hy-main-area")?.textContent).toContain("/list");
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

  it("reopens a named filter from the palette and lets the user remove it", async () => {
    history.replaceState(null, "", "/list?q=blue");
    await mount(a => {
      a.navigationTools = { menu: p => p, recent: () => [], restore: () => null, visit: () => {} };
    });
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }));
    await settle(app);
    const input = app.querySelector<HTMLInputElement>(".hy-saved-views input")!;
    input.value = "Blue";
    input.form!.dispatchEvent(new Event("submit", { cancelable: true }));
    await settle(app);
    type(app.querySelector<HTMLInputElement>(".hy-palette-input")!, "blu");
    await settle(app);
    expect(app.querySelector(".hy-palette-list")?.textContent).toContain("Blue");
    app.querySelector<HTMLButtonElement>('.hy-saved-views button[aria-label="Remove view Blue"]')!.click();
    await settle(app);
    expect(app.querySelector(".hy-palette-list")?.textContent).not.toContain("Blue");
  });

  it("applies a filter from the bar with the action's intent", async () => {
    await mount();
    const input = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    type(input, "x y");
    await new Promise((r) => setTimeout(r, 400));
    await settle(app);
    expect(server.fetched.at(-1)).toBe("/list?q=x%20y");
    expect(app.querySelector(".hy-back")).toBeNull();
    expect(location.pathname + location.search).toBe("/list?q=x%20y");
  });

  it("opens a query form for another page with the form's values", async () => {
    const f = form("Search", [{ label: "Query", props: { name: "q" } }], [{ id: "search", kind: "open", label: "Search", to: "/other" }]);
    server.pages["/p"] = page("/p", f);
    history.replaceState(null, "", "/p");
    await mount();
    type(app.querySelector<HTMLInputElement>("form.hy-form input")!, "hello");
    formButton(app, "Search").click();
    await settle(app);
    expect(server.fetched.at(-1)).toBe("/other?q=hello");
    expect(server.submits).toHaveLength(0);
  });

  it("sends a form's values with the form as subject from a submit drawn in an aside", async () => {
    const f = form("New ticket", [{ label: "Title", props: { name: "title" } }], []);
    f.blocks!.push({ id: "hint", type: "halyard.entry@1", label: "Hint" });
    f.markup!.push({ id: "side", kind: "x.aside@1", label: "Side", start: "hint", end: "hint" });
    f.actions = [
      { id: "create", kind: "submit", label: "Create", weight: "main", form: "f", scope: { level: "markup", target: "side" } },
      { id: "draft", kind: "submit", label: "Draft", form: "f", scope: { level: "page" } },
    ];
    server.pages["/p"] = page("/p", f);
    history.replaceState(null, "", "/p");
    await mount();
    // Neither is drawn under the form.
    expect(app.querySelectorAll("form.hy-form .hy-buttons button")).toHaveLength(0);
    type(app.querySelector<HTMLInputElement>("form.hy-form input")!, "Leak");
    const create = [...app.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent?.trim() === "Create");
    expect(create?.closest("form")).toBeNull();
    create!.click();
    await settle(app);
    expect(server.submits.at(-1)).toMatchObject({ action: "create", subject: "f", values: { title: "Leak" } });
    // Enter in the form runs its main action, wherever it is drawn.
    const again = app.querySelector<HTMLInputElement>("form.hy-form input")!;
    type(again, "Two");
    again.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    await settle(app);
    expect(server.submits.map((s) => s.action)).toEqual(["create", "create"]);
    expect(server.submits.at(-1)).toMatchObject({ subject: "f", values: { title: "Two" } });
    // A page form action is drawn with the page's actions and sends the form too.
    type(app.querySelector<HTMLInputElement>("form.hy-form input")!, "Three");
    const draft = [...app.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.trim() === "Draft" && !b.closest("form"));
    draft!.click();
    await settle(app);
    expect(server.submits.at(-1)).toMatchObject({ action: "draft", subject: "f", values: { title: "Three" } });
  });

  it("offers no form actions in a form that holds or lies in another form", async () => {
    const f = form("Outer", [{ label: "T", props: { name: "t" } }], [{ id: "save", label: "Save" }]);
    f.markup!.push({ id: "g", kind: "halyard.form@1", label: "Inner", parent: "f", start: "in:t", end: "in:t" });
    f.actions!.push({ id: "inner", kind: "submit", label: "Inner", form: "g", scope: { level: "markup", target: "g" } });
    server.pages["/p"] = page("/p", f);
    history.replaceState(null, "", "/p");
    await mount();
    expect(app.querySelectorAll("form.hy-form")).toHaveLength(1);
    expect(app.querySelectorAll("form.hy-form .hy-buttons button")).toHaveLength(0);
  });

  it("shows an input outside a form as read-only", async () => {
    server.pages["/p"] = page("/p", { blocks: [{ id: "in:x", type: "halyard.input@1", label: "X", props: { name: "x", value: "v" } }] });
    history.replaceState(null, "", "/p");
    await mount();
    const input = app.querySelector<HTMLInputElement>('[data-hy-input="in:x"]')!;
    expect(input.readOnly).toBe(true);
    expect(input.value).toBe("v");
  });

  it("uploads a file from a form and sends its id", async () => {
    const uploads: string[] = [];
    const files: FileTransport = {
      upload: async (f) => (uploads.push(f.name), "up-1"),
      download: async () => {},
    };
    server.pages["/new"] = page("/new", form("New", [{ label: "Document", props: { name: "doc", input: "file", required: true } }], [{ id: "save", label: "Save", weight: "main" }]));
    history.replaceState(null, "", "/new");
    await mount((a) => (a.files = files));
    const input = app.querySelector<HTMLInputElement>('form.hy-form hy-file input[type="file"]')!;
    Object.defineProperty(input, "files", { value: [new File(["x"], "a.txt")] });
    input.dispatchEvent(new Event("change"));
    await settle(app);
    formButton(app, "Save").click();
    await settle(app);
    expect(uploads).toEqual(["a.txt"]);
    expect(server.submits[0]).toMatchObject({ action: "save", subject: "f", values: { doc: "up-1" } });
  });

  function conditionalForm() {
    server.pages["/list"] = page("/list", form("Edit", [
      { label: "Kind", props: { name: "kind", input: "text", required: true, value: "basic" } },
      { label: "Note", props: { name: "note", input: "text", value: "original" } },
    ], [{ id: "save", label: "Save", props: { "example.form": { show: "advanced" } } }]));
  }

  const field = (name: string) => app.querySelector<HTMLInputElement>(`[data-hy-input="in:${name}"]`)!;
  const conditions = () => new Renderers().formPresentation("example.form", (config, values) => {
    const active = values.get("kind") === (config as { show: string }).show;
    return new Map([["note", active ? "required" : "hidden"], ["kind", "hidden"]]);
  });

  it("makes conditional inputs required, keeping drafts through hiding without submitting hidden edits", async () => {
    conditionalForm();
    await mount((a) => (a.renderers = conditions()));
    expect(field("kind").closest("[hidden]")).toBeNull();
    expect(field("note").closest("[hidden]")).not.toBeNull();
    type(field("kind"), "advanced");
    await settle(app);
    expect(field("note").required).toBe(true);
    expect(field("note").closest("[hidden]")).toBeNull();
    type(field("note"), "");
    formButton(app, "Save").click();
    await settle(app);
    expect(server.submits).toHaveLength(0);
    expect(app.querySelector(".hy-input.hy-invalid")).not.toBeNull();
    type(field("note"), "unsaved");
    type(field("kind"), "basic");
    await settle(app);
    type(field("kind"), "advanced");
    await settle(app);
    expect(field("note").value).toBe("unsaved");
    type(field("kind"), "basic");
    formButton(app, "Save").click();
    await settle(app);
    expect(server.submits[0]?.values).toEqual({ kind: "basic", note: "original" });
  });

  it("shows a hidden field when the server names it in a refusal", async () => {
    conditionalForm();
    server.answer = async () => ({ outcome: "refused", refused: [{ path: "/values/note", detail: "Check note", code: "invalid" }] });
    await mount((a) => (a.renderers = conditions()));
    formButton(app, "Save").click();
    await settle(app);
    expect(field("note").closest("[hidden]")).toBeNull();
    expect(app.querySelector(".hy-input.hy-invalid")?.textContent).toContain("Check note");
    type(field("note"), "fixed");
    await settle(app);
    expect(field("note").closest("[hidden]")).toBeNull();
    formButton(app, "Save").click();
    await settle(app);
    expect(server.submits.at(-1)?.values).toMatchObject({ note: "fixed" });
  });

  it("falls back to the baseline when a presentation cannot read its configuration", async () => {
    conditionalForm();
    const warning = vi.spyOn(console, "warn").mockImplementation(() => {});
    await mount((a) => (a.renderers = new Renderers().formPresentation("example.form", () => { throw new Error("bad configuration"); })));
    expect(field("note").closest("[hidden]")).toBeNull();
    expect(warning).toHaveBeenCalledWith("halyard: form presentation failed, using the original form");
  });

  it("leaves a form usable without its presentation extension", async () => {
    conditionalForm();
    await mount();
    expect(field("note").closest("[hidden]")).toBeNull();
    type(field("note"), "kept");
    formButton(app, "Save").click();
    await settle(app);
    expect(server.submits[0]?.values).toEqual({ kind: "basic", note: "kept" });
  });

  function composerForm() {
    const f = form("Comment", [
      { label: "Add a comment", props: { name: "open", input: "boolean", value: "false" } },
      { label: "Comment", props: { name: "text", input: "longtext" } },
    ], [{ id: "post", label: "Post", weight: "main", props: { "example.form": true } }]);
    f.blocks[0]!.decor = [{ name: "x.toggle@1" }];
    server.pages["/c"] = page("/c", f);
    history.replaceState(null, "", "/c");
  }

  const composer = () => {
    const ok = <P,>(p: P) => ({ value: p, problems: [], ok: true as const });
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "x", decorations: { "toggle@1": { appliesTo: ["halyard.input@1"] } } });
    r.decoration("x.toggle@1", ok, (v) => v);
    r.input("boolean", (c) => html`<button type="button" id=${c.id} class="x-toggle" aria-pressed=${c.value} @click=${() => c.set(c.value === "true" ? "false" : "true")}>${c.label}</button>`, { decor: "x.toggle@1" });
    r.formPresentation("example.form", (_c, values) => new Map([["text", values.get("open") === true ? "required" : "hidden"]]));
    r.formActionPresentation("example.form", (_c, values) => new Set(values.get("open") === true ? [] : ["post"]));
    return r;
  };

  it("draws a decorated boolean with a registered control and hides a form action by a local rule", async () => {
    composerForm();
    await mount((a) => (a.renderers = composer()));
    const toggle = app.querySelector<HTMLButtonElement>("button.x-toggle")!;
    expect(toggle.textContent).toBe("Add a comment");
    expect(app.querySelector('input[type="checkbox"]')).toBeNull();
    expect(app.querySelectorAll("form.hy-form > .hy-buttons > button")).toHaveLength(0);
    expect(field("text").closest("[hidden]")).not.toBeNull();
    toggle.click();
    await settle(app);
    expect(app.querySelector("button.x-toggle")!.getAttribute("aria-pressed")).toBe("true");
    expect(field("text").closest("[hidden]")).toBeNull();
    type(field("text"), "Looks good");
    formButton(app, "Post").click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "post", values: { open: true, text: "Looks good" } });
  });

  it("hides a page-scoped form action, its key and host.submit until the rule shows it", async () => {
    composerForm();
    const post = server.pages["/c"]!.actions![0]!;
    post.scope = { level: "page" };
    post.key = "x";
    await mount((a) => (a.renderers = composer()));
    const screens = (app as unknown as { screens: Map<string, { ctx: PageContext }> }).screens;
    const ctx = [...screens.values()][0]!.ctx;
    const shown = () => [...app.querySelectorAll("button")].some((b) => b.textContent?.trim().startsWith("Post"));
    const act = ctx.resolver!.pageActions()[0]!;
    const host = hostFor(ctx);
    expect(shown()).toBe(false);
    expect(host.formActionHidden!(act)).toBe(true);
    expect(keyActions(ctx)).toEqual([]);
    expect(await host.submit(act, { subject: "f", values: {} })).toBeNull();
    ctx.perform(act, "f");
    await settle(app);
    expect(server.submits).toEqual([]);
    app.querySelector<HTMLButtonElement>("button.x-toggle")!.click();
    await settle(app);
    expect(shown()).toBe(true);
    expect(keyActions(ctx)).toHaveLength(1);
  });

  it("does not offer a hidden form action when leaving", async () => {
    composerForm();
    server.pages["/c"]!.actions![0]!.props!["halyard.saveBeforeLeave"] = true;
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    await mount((a) => (a.renderers = composer()));
    const toggle = () => app.querySelector<HTMLButtonElement>("button.x-toggle")!;
    const leave = async () => { entry("Other").click(); await settle(app); };
    toggle().click();
    await settle(app);
    type(field("text"), "Draft");
    await leave();
    const buttons = [...app.querySelectorAll<HTMLButtonElement>("dialog.hy-leave button")];
    expect(buttons.map((b) => b.textContent)).toContain("Post");
    buttons.find((b) => b.textContent === "Cancel")!.click();
    await settle(app);
    toggle().click();
    await settle(app);
    await leave();
    expect(app.querySelector("dialog.hy-leave")).toBeNull();
    expect(confirm).toHaveBeenCalledOnce();
    expect(server.submits).toEqual([]);
  });

  it("does not hide the actions of an autosave form", async () => {
    server.pages["/c"] = page("/c", form("Edit", [{ label: "Name", props: { name: "n" } }],
      [{ id: "update", label: "Save", commit: "change", touches: ["n"] }, { id: "publish", label: "Publish", props: { "example.all": true } }]));
    history.replaceState(null, "", "/c");
    await mount((a) => (a.renderers = new Renderers().formActionPresentation("example.all", () => new Set(["publish"]))));
    expect(formButton(app, "Publish")).toBeTruthy();
  });

  it("shows a form action again after the server refuses a value", async () => {
    composerForm();
    server.answer = async () => ({ outcome: "refused", refused: [{ code: "invalid", path: "/values/text" }] });
    await mount((a) => (a.renderers = composer()));
    app.querySelector<HTMLButtonElement>("button.x-toggle")!.click();
    await settle(app);
    type(field("text"), "No");
    formButton(app, "Post").click();
    await settle(app);
    app.querySelector<HTMLButtonElement>("button.x-toggle")!.click();
    await settle(app);
    expect(app.querySelector("button.x-toggle")!.getAttribute("aria-pressed")).toBe("false");
    expect(formButton(app, "Post")).toBeTruthy();
  });

  it("keeps a boolean without the decoration a checkbox, and every action without the rule", async () => {
    composerForm();
    server.pages["/c"]!.blocks[0]!.decor = [];
    await mount((a) => (a.renderers = composer().formActionPresentation("example.other", () => new Set(["post"]))));
    expect(app.querySelector('input[type="checkbox"]')).not.toBeNull();
    composerForm();
    await mount();
    expect(app.querySelector('input[type="checkbox"]')).not.toBeNull();
    expect(formButton(app, "Post")).toBeTruthy();
    expect(field("text").closest("[hidden]")).toBeNull();
  });

  it("shows every form action when its presentation fails", async () => {
    composerForm();
    const warning = vi.spyOn(console, "warn").mockImplementation(() => {});
    await mount((a) => (a.renderers = new Renderers().formActionPresentation("example.form", () => { throw new Error("bad"); })));
    expect(formButton(app, "Post")).toBeTruthy();
    expect(warning).toHaveBeenCalledWith("halyard: form action presentation failed, showing every action");
  });

  it("refuses to register a decorated control for a type other than boolean", () => {
    expect(() => new Renderers().input("text", () => html``, { decor: "x.toggle@1" })).toThrow();
    expect(() => new Renderers().input("boolean", () => html``)).toThrow();
  });

  it("offers the blocks of a relation source and sends the chosen id", async () => {
    server.pages["/people"] = page("/people", { blocks: [{ id: "p1", type: "halyard.entry@1", label: "Ann" }] });
    server.pages["/p"] = page("/p", form("Assign", [{ label: "Who", props: { name: "who", input: "relation", source: "/people" } }], [{ id: "assign", label: "Assign" }]));
    history.replaceState(null, "", "/p");
    await mount();
    const rel = app.querySelector<HyRelationElement>("hy-relation")!;
    const input = rel.querySelector("input")!;
    input.value = "An";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    expect(server.fetched).toContain("/people?q=An");
    rel.querySelector<HTMLElement>('[role="option"]')!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await settle(app);
    formButton(app, "Assign").click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "assign", values: { who: "p1" } });
  });

  it("creates an item from a relation input and takes it as the value", async () => {
    server.pages["/people"] = page("/people", { blocks: [{ id: "p1", type: "halyard.entry@1", label: "Ann" }] });
    server.pages["/person/new"] = page("/person/new", form("New person", [{ label: "Name", props: { name: "name" } }], [{ id: "make", label: "Make", weight: "main" }]));
    server.pages["/p"] = page(
      "/p",
      form(
        "Assign",
        [
          { label: "Note", props: { name: "note" } },
          { label: "Who", props: { name: "who", input: "relation", source: "/people", create: [{ label: "New person", to: "/person/new" }] } },
        ],
        [{ id: "assign", label: "Assign" }],
      ),
    );
    server.answer = async (s) =>
      s.action === "make" ? { outcome: "stored", dismiss: true, choice: { value: "p9", label: "Jan Vos" } } : { outcome: "stored" };
    history.replaceState(null, "", "/p");
    await mount();
    type(app.querySelector<HTMLInputElement>('[data-hy-input="in:note"]')!, "kept");
    const rel = app.querySelector<HyRelationElement>("hy-relation")!;
    const input = rel.querySelector("input")!;
    input.value = "jan";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    const create = rel.querySelector<HTMLElement>("li.hy-create")!;
    expect(create.textContent).toContain("New person");
    create.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await settle(app);
    expect(server.fetched).toContain("/person/new?q=jan");
    formButton(app.querySelector("dialog") ?? app, "Make").click();
    await settle(app);
    const back = app.querySelector<HyRelationElement>("hy-relation")!;
    expect(back.querySelector("input")!.value).toBe("Jan Vos");
    expect(app.querySelector<HTMLInputElement>('[data-hy-input="in:note"]')!.value).toBe("kept");
    formButton(app, "Assign").click();
    await settle(app);
    expect(server.submits.at(-1)).toMatchObject({ action: "assign", values: { who: "p9", note: "kept" } });
  });

  it("ignores a choice when the create outcome opens another page", async () => {
    server.pages["/people"] = page("/people");
    server.pages["/person/new"] = page("/person/new", form("New person", [{ label: "Name", props: { name: "name" } }], [{ id: "make", label: "Make" }]));
    server.pages["/person/p9"] = page("/person/p9");
    server.pages["/p"] = page("/p", form("Assign", [{ label: "Who", props: { name: "who", input: "relation", source: "/people", create: [{ label: "New", to: "/person/new" }] } }], [{ id: "assign", label: "Assign" }]));
    server.answer = async () => ({ outcome: "stored", dismiss: true, to: "/person/p9", choice: { value: "p9", label: "Jan" } });
    history.replaceState(null, "", "/p");
    await mount();
    const rel = app.querySelector<HyRelationElement>("hy-relation")!;
    rel.querySelector("input")!.dispatchEvent(new Event("focus"));
    await settle(app);
    rel.querySelector<HTMLElement>("li.hy-create")!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await settle(app);
    formButton(app.querySelector("dialog") ?? app, "Make").click();
    await settle(app);
    expect(titles(app).at(-1)).toBe("/person/p9");
  });

  it("hands a nested create's item to the inner input", async () => {
    server.pages["/people"] = page("/people");
    server.pages["/projects"] = page("/projects");
    server.pages["/person/new"] = page("/person/new", form("New person", [{ label: "Name", props: { name: "name" } }], [{ id: "make-person", label: "Make person" }]));
    server.pages["/project/new"] = page(
      "/project/new",
      form("New project", [{ label: "Lead", props: { name: "lead", input: "relation", source: "/people", create: [{ label: "New person", to: "/person/new" }] } }], [
        { id: "make-project", label: "Make project" },
      ]),
    );
    server.pages["/p"] = page("/p", form("Assign", [{ label: "Project", props: { name: "project", input: "relation", source: "/projects", create: [{ label: "New project", to: "/project/new" }] } }], [{ id: "assign", label: "Assign" }]));
    server.answer = async (s) =>
      s.action === "make-person"
        ? { outcome: "stored", dismiss: true, choice: { value: "P-9", label: "Jan" } }
        : { outcome: "stored", dismiss: true, choice: { value: "PRJ-1", label: "Apollo" } };
    history.replaceState(null, "", "/p");
    await mount();
    const openCreate = async (): Promise<void> => {
      const rel = [...app.querySelectorAll<HyRelationElement>("hy-relation")].at(-1)!;
      rel.querySelector("input")!.dispatchEvent(new Event("focus"));
      await settle(app);
      rel.querySelector<HTMLElement>("li.hy-create")!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
      await settle(app);
    };
    await openCreate();
    await openCreate();
    expect(titles(app).at(-1)).toBe("/person/new");
    formButton([...app.querySelectorAll("dialog")].at(-1) ?? app, "Make person").click();
    await settle(app);
    const lead = [...app.querySelectorAll<HyRelationElement>("hy-relation")].at(-1)!;
    expect(lead.querySelector("input")!.value).toBe("Jan");
    expect(app.querySelector<HyRelationElement>("hy-relation")!.querySelector("input")!.value).toBe("");
    formButton([...app.querySelectorAll("dialog")].at(-1) ?? app, "Make project").click();
    await settle(app);
    expect(app.querySelector<HyRelationElement>("hy-relation")!.querySelector("input")!.value).toBe("Apollo");
    expect(server.submits.find((s) => s.action === "make-project")).toMatchObject({ values: { lead: "P-9" } });
  });

  it("inserts a suggestion after a trigger in a Markdown input", async () => {
    server.pages["/mention"] = page("/mention", {
      blocks: [
        { id: "TKT-1", type: "halyard.entry@1", label: "Login", props: { insert: "`TKT-1`" } },
        { id: "x", type: "halyard.entry@1", label: "No insert" },
      ],
    });
    server.pages["/p"] = page(
      "/p",
      form("Note", [{ label: "Body", props: { name: "body", input: "longtext", format: "markdown", suggest: [{ trigger: "@", source: "/mention" }] } }], [{ id: "save", label: "Save" }]),
    );
    history.replaceState(null, "", "/p");
    await mount();
    const area = app.querySelector<HTMLTextAreaElement>("hy-suggest textarea")!;
    const typeChar = (text: string): void => {
      area.value = text;
      area.setSelectionRange(text.length, text.length);
      area.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: text.at(-1) }));
    };
    typeChar("mail a@");
    await settle(app);
    expect(app.querySelector("hy-suggest [role=listbox]")).toBeNull();
    typeChar("Fixed in @");
    typeChar("Fixed in @lo");
    await new Promise((r) => setTimeout(r, 250));
    await settle(app);
    expect(server.fetched).toContain("/mention?q=lo");
    const options = [...app.querySelectorAll<HTMLElement>("hy-suggest [role=option]")];
    expect(options.map((o) => o.textContent?.trim())).toEqual(["Login"]);
    area.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    await settle(app);
    expect(area.value).toBe("Fixed in `TKT-1`");
    expect(app.querySelector("hy-suggest [role=listbox]")).toBeNull();
    formButton(app, "Save").click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ values: { body: "Fixed in `TKT-1`" } });
  });

  it("asks before a shell entry discards unsaved edits, and guards unload", async () => {
    await mount((a) => (a.routing = "memory"));
    type(app.querySelector<HTMLInputElement>("form.hy-form input")!, "draft");
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(true);
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    entry("Other").click();
    await settle(app);
    expect(confirm).toHaveBeenCalled();
    expect(titles(app)).toEqual(["/list"]);
    confirm.mockReturnValue(true);
    entry("Other").click();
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

  it("offers recent pages even without remote search when navigation tools are enabled", async () => {
    await mount(a => {
      a.routing = "memory";
      a.navigationTools = {
        menu: path => path, recent: () => [{ label: "Compass", path: "/compass" }],
        restore: () => null, visit: () => {},
      };
    });
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }));
    await settle(app);
    expect(app.querySelector(".hy-palette-list")?.textContent).toContain("Compass");
  });

  it("leaves Ctrl-K to the browser without a usable search", async () => {
    await mount((a) => (a.routing = "memory"));
    const e = new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true, cancelable: true });
    document.body.dispatchEvent(e);
    await settle(app);
    expect(e.defaultPrevented).toBe(false);
    expect(app.querySelector(".hy-palette")).toBeNull();
  });

  describe("item search in the find dialog (spec 10.5)", () => {
    const found = page("/search", {
      blocks: [
        { id: "T1", type: "halyard.entry@1", label: "Fix login", props: { text: "TKT-1" } },
        { id: "T2", type: "halyard.entry@1", label: "<img src=x onerror=alert(1)>" },
      ],
      actions: [{ id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/tickets/{id}" }],
    });
    const openPalette = async (): Promise<HTMLInputElement> => {
      document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }));
      await settle(app);
      return app.querySelector<HTMLInputElement>(".hy-palette-input")!;
    };
    const pause = async (): Promise<void> => {
      await new Promise((r) => setTimeout(r, 250));
      await settle(app);
    };
    const rows = (): string[] => [...app.querySelectorAll(".hy-palette-list li[role=option]")].map((li) => [...li.querySelectorAll("bdi")].map((b) => b.textContent).join(" "));

    it("lists only found items and opens one as a drill", async () => {
      server.shell = { ...shell, search: "/search" };
      server.pages["/search"] = found;
      server.pages["/tickets/T1"] = page("/tickets/T1", { title: "Ticket 1" });
      await mount((a) => (a.routing = "memory"));
      const input = await openPalette();
      type(input, "  fix ");
      await settle(app);
      expect(app.querySelector(".hy-palette-list")!.textContent).toContain("Searching");
      await pause();
      expect(server.fetched).toContain("/search?q=fix");
      expect(rows()).toEqual(["Fix login TKT-1", "<img src=x onerror=alert(1)>"]);
      expect(app.querySelector(".hy-palette-list img")).toBeNull();
      input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
      await settle(app);
      expect(titles(app)).toEqual(["Ticket 1"]);
      expect(server.fetched).toContain("/tickets/T1");
    });

    it("waits for a pause, fetches only the latest text and skips white space", async () => {
      server.shell = { ...shell, search: "/search" };
      server.pages["/search"] = found;
      await mount((a) => (a.routing = "memory"));
      const input = await openPalette();
      for (const v of ["f", "fi", "fix"]) type(input, v);
      type(input, "   ");
      await pause();
      expect(server.fetched.filter((p) => p.startsWith("/search"))).toEqual([]);
      expect(rows()).toEqual([]);
      // An empty query shows the hint, not "Nothing found".
      expect(app.querySelector(".hy-palette-list")!.textContent).not.toContain("Nothing found");
      type(input, "o");
      type(input, "ot");
      await pause();
      expect(server.fetched.filter((p) => p.startsWith("/search"))).toEqual(["/search?q=ot"]);
      // Shell entries are not listed, only found items (spec 10.5).
      expect(rows()).toEqual(["Fix login TKT-1", "<img src=x onerror=alert(1)>"]);
    });

    it("cancels a search the user typed past and ignores its late answer", async () => {
      server.shell = { ...shell, search: "/search" };
      server.pages["/search"] = found;
      let release = (): void => {};
      const held = new Promise<void>((r) => (release = r));
      let heldSignal: AbortSignal | null | undefined;
      const inner = server.fetch;
      server.fetch = async (input, init) => {
        const u = new URL(String(input));
        if (u.searchParams.get("path") === "/search?q=one") {
          heldSignal = init?.signal;
          await held;
          return new Response(JSON.stringify({ ...page("/search?q=one"), blocks: [{ id: "L", type: "halyard.entry@1", label: "Late" }], actions: found.actions }), { status: 200, headers: { "Content-Type": "application/json" } });
        }
        return inner(input, init);
      };
      await mount((a) => (a.routing = "memory"));
      const input = await openPalette();
      type(input, "one");
      await pause();
      expect(heldSignal).toBeDefined();
      type(input, "two");
      expect(heldSignal?.aborted).toBe(true);
      await pause();
      release();
      await pause();
      expect(rows()).toEqual(["Fix login TKT-1", "<img src=x onerror=alert(1)>"]);
    });

    it("ignores a search path that breaks the path rules", async () => {
      server.shell = { ...shell, search: "//evil.example/s" };
      await mount((a) => (a.routing = "memory"));
      expect(await openPalette()).toBeNull();
      expect(server.urls.some((u) => u.includes("evil"))).toBe(false);
    });

    it("shows a failed search", async () => {
      server.shell = { ...shell, search: "/missing" };
      await mount((a) => (a.routing = "memory"));
      const input = await openPalette();
      type(input, "oth");
      await pause();
      expect(rows()).toEqual([]);
      expect(app.querySelector(".hy-palette-list")!.textContent).toContain("Search failed.");
    });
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
    expect(document.activeElement).toBe(app.querySelector("[role=search] input"));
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
    expect(app.querySelector("form.hy-form")).toBeNull();
    server.pages["/other"]!.lens = "v.deck@1";
    entry("Other").click();
    await settle(app);
    expect(app.querySelector(".hy-page")?.textContent).not.toContain("DECK");
  });

  it.each([
    ["yes", true],
    ["cancel", false],
  ])("asks a lens submit's confirm question first and resolves its outcome: %s", async (_case, yes) => {
    const r = new Renderers().vocabulary({ halyardManifest: 1, vocabulary: "v", lenses: { "deck@1": {} } });
    let host: import("../src/index.js").Host | null = null;
    r.lens("v.deck@1", (p) => ({ value: p, problems: [], ok: true }), (it) => ((host = it.host), "DECK"));
    server.pages["/p"] = page("/p", {
      lens: "v.deck@1",
      blocks: [{ id: "a", type: "halyard.entry@1", label: "A" }],
      actions: [{ id: "tick", kind: "submit", label: "Tick", confirm: "Tick it?", scope: { level: "block" } }],
    });
    history.replaceState(null, "", "/p");
    await mount((a) => (a.renderers = r));
    const action = server.pages["/p"]!.actions![0]!;
    const out = host!.submit(action, { subject: "a", values: { task: "0" } });
    await settle(app);
    expect(server.submits).toHaveLength(0);
    const [cancel, ok] = [...app.querySelectorAll<HTMLButtonElement>("dialog.hy-confirm button")];
    (yes ? ok : cancel)!.click();
    await settle(app);
    const got = await out;
    expect(got?.outcome ?? null).toBe(yes ? "stored" : null);
    expect(server.submits).toHaveLength(yes ? 1 : 0);
    if (yes) expect(server.submits[0]).toMatchObject({ action: "tick", subject: "a", values: { task: "0" } });
  });

  it.each([true, false])("waits for autosave before switching selection (stored %s)", async (stored) => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0]!.region = "detail";
    server.pages["/item/a"] = page("/item/a", form("Edit", [{ label: "Name", props: { name: "n" } }],
      [{ id: "update", label: "Save", commit: "change", touches: ["n"] }]));
    server.pages["/item/a"]!.markup![0]!.v = { n: "t1" };
    let release!: () => void;
    const wait = new Promise<void>((resolve) => { release = resolve; });
    server.answer = async () => {
      await wait;
      return stored ? { outcome: "stored" } : { outcome: "refused", refused: [{ code: "invalid", detail: "Invalid name" }] };
    };
    await mount((a) => (a.renderers = regionRenderers()));
    const select = async (id: string) => {
      app.querySelector<HTMLElement>(`[data-hy-id="${id}"] .hy-open`)!.click();
      await settle(app);
    };
    await select("a");
    const field = () => app.querySelector<HTMLInputElement>('[data-hy-region="detail"] form.hy-form input')!;
    type(field(), "renamed");
    field().dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
    await select("b");
    expect(server.submits).toHaveLength(1);
    expect(server.fetched).not.toContain("/item/b");
    release();
    await settle(app);
    expect(server.fetched.includes("/item/b")).toBe(stored);
    if (!stored) expect(field().value).toBe("renamed");
  });

  it.each(["Cancel", "Discard", "Save", "Refuse"])("guards replacing a create form with %s", async (choice) => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0]!.region = "detail";
    server.pages["/item/a"] = page("/item/a", form("New task", [{ label: "Name", props: { name: "n" } }],
      [{ id: "create", label: "Save", props: { "halyard.saveBeforeLeave": true } }]));
    server.answer = async () => choice === "Refuse"
      ? { outcome: "refused", refused: [{ code: "invalid", detail: "Invalid name" }] }
      : { outcome: "stored" };
    await mount((a) => (a.renderers = regionRenderers()));
    const select = async (id: string) => {
      app.querySelector<HTMLElement>(`[data-hy-id="${id}"] .hy-open`)!.click();
      await settle(app);
    };
    const field = () => app.querySelector<HTMLInputElement>('[data-hy-region="detail"] form.hy-form input')!;
    await select("a");
    type(field(), "new task");
    await select("b");
    expect(server.fetched).not.toContain("/item/b");
    const button = choice === "Refuse" ? "Save" : choice;
    const buttons = [...app.querySelectorAll<HTMLButtonElement>("dialog.hy-leave button")];
    buttons.find((b) => b.textContent === button)!.click();
    await settle(app);
    expect(app.querySelector("dialog.hy-leave")).toBeNull();
    if (button === "Save") expect(server.submits).toMatchObject([{ action: "create", values: { n: "new task" } }]);
    else expect(server.submits).toHaveLength(0);
    if (choice === "Cancel" || choice === "Refuse") {
      expect(server.fetched).not.toContain("/item/b");
      expect(field().value).toBe("new task");
    } else expect(server.fetched).toContain("/item/b");
  });

  it("restores the default region page after closing the selected item", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1", path: "/summary" }];
    server.pages["/summary"] = page("/summary", { title: "Team summary", blocks: [{ id: "count", type: "halyard.entry@1", label: "Three overdue" }] });
    server.pages["/list"]!.actions![0]!.region = "detail";
    await mount((a) => (a.renderers = regionRenderers()));
    const detail = () => app.querySelector<HTMLElement>('[data-hy-region="detail"]')!;
    expect(detail().textContent).toContain("Three overdue");
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    expect(detail().textContent).toContain("Item A");
    detail().querySelector<HTMLButtonElement>(".hy-close")!.click();
    await settle(app);
    expect(detail().textContent).toContain("Three overdue");
  });

  it.each(["drag", "menu"])("targets only the allowed card group by %s", async (via) => {
    server.pages["/list"] = page("/list", {
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A", class: "card" },
        { id: "b", type: "halyard.entry@1", label: "B" },
      ],
      markup: [
        { id: "first", kind: "halyard.section@1", label: "First", start: "a", end: "a" },
        { id: "second", kind: "halyard.section@1", label: "Second", start: "b", end: "b" },
      ],
      classes: { card: { actions: [], drop: ["second"] } },
      actions: [{ id: "join", kind: "submit", label: "Join", scope: { level: "gesture", gesture: "drop", target: { kind: "halyard.section@1" } } }],
    });
    await mount();
    const item = (id: string) => app.querySelector<HTMLElement>(`[data-hy-id="${id}"]`)!;
    if (via === "drag") {
      item("a").dispatchEvent(new Event("dragstart", { bubbles: true }));
      await settle(app);
      expect(item("first").classList.contains("hy-drop-target")).toBe(false);
      expect(item("second").classList.contains("hy-drop-target")).toBe(true);
      item("second").dispatchEvent(new Event("drop", { bubbles: true }));
    } else {
      const targets = item("a").querySelectorAll<HTMLButtonElement>('.hy-menu-group[aria-label="Join"] button');
      expect([...targets].map((b) => b.textContent?.trim())).toEqual(["Second"]);
      targets[0]!.click();
    }
    await settle(app);
    expect(server.submits).toMatchObject([{ action: "join", subject: "a", target: "second" }]);
  });

  describe("responsive areas", () => {
    let resize: (width: number) => void;

    async function planner(direct = false, two = false) {
      const listeners: ((width: number) => void)[] = [];
      resize = (width) => listeners.forEach((f) => f(width));
      vi.stubGlobal("ResizeObserver", class {
        constructor(private callback: (entries: unknown[]) => void) {}
        observe(el: Element) {
          if (el.classList.contains("hy-blocks")) listeners.push((width) => this.callback([{ contentRect: { width } }]));
        }
        disconnect() {}
      });
      const p = server.pages["/list"]!;
      p.blocks.push({ id: "slot", type: "halyard.entry@1", label: "Detail" });
      p.regions = [{ id: "tasks-detail", type: "panes.dock@1", path: "/summary" }];
      p.actions![0]!.region = "tasks-detail";
      if (two) {
        p.blocks.push({ id: "risk-slot", type: "halyard.entry@1", label: "Risk" });
        p.regions.push({ id: "risks-detail", type: "panes.dock@1" });
        p.actions!.push({ id: "risk", kind: "open", to: "/risk", region: "risks-detail", scope: { level: "page" }, label: "View risk" });
        server.pages["/risk"] = page("/risk", { title: "Risk", blocks: [{ id: "expiry", type: "halyard.entry@1", label: "Expiry" }] });
      }
      p.actions!.push({ id: "selected", kind: "open", to: "/item/a", region: "tasks-detail", scope: { level: "page" }, label: "Selected task" });
      server.pages["/summary"] = page("/summary", { title: "Workload", blocks: [{ id: "count", type: "halyard.entry@1", label: "Three overdue" }] });
      server.pages["/item/a"] = page("/item/a", { title: "Item A", ...form("Edit", [{ label: "Name", props: { name: "n" } }],
        [{ id: "save", label: "Save", props: { "halyard.saveBeforeLeave": true } }]) });
      await mount((a) => (a.renderers = regionRenderers().region("panes.dock@1", {
        placement: "trailing", rule: "push", transient: true, area: (id) => ({
          block: id === "tasks-detail" ? "slot" : "risk-slot", type: "halyard.entry@1", drill: (width) => width < 840, initialAction: direct ? "selected" : undefined,
        }),
      })));
    }

    const slot = () => app.querySelector<HTMLElement>("hy-area")!;
    const select = () => app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    const field = () => slot().querySelector<HTMLInputElement>("input")!;

    it("reflows a live edit without fetching or submitting it again", async () => {
      await planner();
      expect(slot().textContent).toContain("Three overdue");
      expect(app.querySelector(".hy-regions-trailing")).toBeNull();
      select();
      await settle(app);
      type(field(), "draft");
      for (let n = 0; n < 20; n++) {
        resize(n % 2 ? 840 : 839);
        await app.updateComplete;
        expect(!!slot().querySelector("dialog")).toBe(!(n % 2));
        expect(field().value).toBe("draft");
      }
      expect(server.fetched.filter((p) => p === "/item/a")).toHaveLength(1);
      expect(server.submits).toHaveLength(0);
    });

    it("does not drill into a default, and guards Back on a selected task", async () => {
      await planner();
      resize(420);
      await settle(app);
      expect(slot().querySelector("dialog")).toBeNull();
      slot().querySelector<HTMLButtonElement>(".hy-area-open")!.click();
      await settle(app);
      expect(slot().querySelector("dialog")?.textContent).toContain("Three overdue");
      slot().querySelector<HTMLButtonElement>(".hy-sheet-header button")!.click();
      await settle(app);
      select();
      await settle(app);
      type(field(), "draft");
      slot().querySelector<HTMLButtonElement>(".hy-sheet-header button")!.click();
      await settle(app);
      app.querySelector<HTMLButtonElement>(".hy-leave button")!.click();
      await settle(app);
      expect(field().value).toBe("draft");
      slot().querySelector("dialog")!.dispatchEvent(new Event("cancel", { cancelable: true }));
      await settle(app);
      app.querySelectorAll<HTMLButtonElement>(".hy-leave button")[1]!.click();
      await settle(app);
      expect(slot().querySelector("dialog")).toBeNull();
      expect(slot().textContent).toContain("Workload");
    });

    it("shows only the focused detail when two selected regions become narrow", async () => {
      await planner(false, true);
      select();
      await settle(app);
      const risk = [...app.querySelectorAll<HTMLElement>("button,a")].find((b) => b.textContent?.trim() === "View risk");
      risk!.click();
      await settle(app);
      expect(app.querySelector('[data-hy-area="risks-detail"]')?.textContent).toContain("Expiry");
      field().focus();
      resize(420);
      await settle(app);
      expect(app.querySelectorAll("dialog.hy-area-detail")).toHaveLength(1);
      expect(slot().querySelector("dialog")?.textContent).toContain("Item A");
      slot().querySelector<HTMLButtonElement>(".hy-sheet-header button")!.click();
      await settle(app);
      app.querySelector<HTMLButtonElement>('[data-hy-area="risks-detail"] .hy-area-open')!.click();
      await settle(app);
      expect(app.querySelector("dialog.hy-area-detail")?.textContent).toContain("Expiry");
    });

    it("opens a direct selection once, without re-opening it on Back", async () => {
      await planner(true);
      resize(390);
      await settle(app);
      expect(slot().querySelector("dialog")?.textContent).toContain("Item A");
      slot().querySelector<HTMLButtonElement>(".hy-sheet-header button")!.click();
      await settle(app);
      expect(slot().querySelector("dialog")).toBeNull();
      expect(server.fetched.filter((p) => p === "/item/a")).toHaveLength(1);
    });
  });

  it("keeps an independent draft when a selection changes another region with the same form IDs", async () => {
    server.pages["/list"]!.regions = [
      { id: "detail", type: "panes.inspector@1" },
      { id: "notes", type: "panes.inspector@1", path: "/notes" },
    ];
    server.pages["/list"]!.actions![0]!.region = "detail";
    for (const path of ["/notes", "/item/a", "/item/b"]) {
      server.pages[path] = page(path, form("Edit", [{ label: "Name", props: { name: "n" } }], [{ id: "save", label: "Save" }]));
    }
    await mount((a) => (a.renderers = regionRenderers()));
    const select = async (id: string) => {
      app.querySelector<HTMLElement>(`[data-hy-id="${id}"] .hy-open`)!.click();
      await settle(app);
    };
    const field = (id: string) => app.querySelector<HTMLInputElement>(`[data-hy-region="${id}"] form.hy-form input`)!;
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    type(field("notes"), "keep");
    await select("a");
    expect(confirm).not.toHaveBeenCalled();
    type(field("detail"), "unfinished");
    await select("b");
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(field("detail").value).toBe("unfinished");
    expect(server.fetched).not.toContain("/item/b");
    confirm.mockReturnValue(true);
    await select("b");
    expect(field("detail").value).toBe("");
    expect(field("notes").value).toBe("keep");
    formButton(app.querySelector('[data-hy-region="notes"]')!, "Save").click();
    await settle(app);
    expect(server.submits.at(-1)).toMatchObject({ path: "/notes", values: { n: "keep" } });
  });

  it("shows the forms of region page actions, and asks before closing one with unsaved edits", async () => {
    server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1" }];
    server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
    server.pages["/item/a"] = page("/item/a", {
      title: "Item A",
      ...form("New", [{ label: "Name", props: { name: "n" } }], [{ id: "new", label: "New" }]),
    });
    await mount((a) => (a.renderers = regionRenderers()));
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    const input = app.querySelector<HTMLInputElement>('[data-hy-region="detail"] form.hy-form input')!;
    type(input, "x");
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
    Object.assign(server.pages["/item/a"]!, form("Note", [{ label: "T", props: { name: "t" } }], [{ id: "n", label: "Note" }]));
    await mount((a) => (a.routing = "memory"));
    app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
    await settle(app);
    type(app.querySelector<HTMLInputElement>('[data-hy-screen] form.hy-form input[data-hy-input="in:t"]')!, "x");
    app.querySelector<HTMLButtonElement>(".hy-back")!.click();
    await settle(app);
    const unload = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(unload);
    expect(unload.defaultPrevented).toBe(false);
  });

  it("offers custom page menu items even without page actions", async () => {
    server.pages["/p"] = page("/p", { actions: [] });
    history.replaceState(null, "", "/p");
    await mount((a) => {
      a.renderers!.pageMenuItems = () => html`<button class="hy-menu-item">Download</button>`;
    });
    expect(app.querySelector(".hy-header .hy-menu-list button")?.textContent).toBe("Download");
  });

  it("groups creation actions and keeps destructive actions last", async () => {
    server.pages["/p"] = page("/p", {
      actions: [
        { id: "delete", kind: "submit", label: "Delete", weight: "danger", scope: { level: "page" } },
        { id: "create", kind: "open", to: "/new", label: "Task", props: { menu: "Create" }, scope: { level: "page" } },
        { id: "help", kind: "open", to: "/help", label: "Help", scope: { level: "page" } },
      ],
    });
    history.replaceState(null, "", "/p");
    await mount();
    const menu = app.querySelector(".hy-header .hy-menu-list")!;
    expect([...menu.querySelectorAll(".hy-menu-item")].map(b => b.textContent?.trim())).toEqual(["Help", "Task", "Delete"]);
    expect(menu.querySelector('[role="group"][aria-label="Create"] a')?.textContent?.trim()).toBe("Task");
    expect(menu.querySelector("hr + .hy-danger")).toBeTruthy();
  });

  it("shows main page actions as header buttons and the rest in the menu", async () => {
    server.pages["/p"] = page("/p", {
      actions: [
        { id: "edit", kind: "submit", label: "Edit", weight: "main", key: "e", scope: { level: "page" } },
        { id: "hist", kind: "submit", label: "History", scope: { level: "page" } },
        { id: "copy", kind: "submit", label: "Copy", scope: { level: "page" } },
      ],
    });
    history.replaceState(null, "", "/p");
    await mount();
    const buttons = [...app.querySelectorAll<HTMLButtonElement>(".hy-header-actions button")];
    expect(buttons.map((b) => b.textContent?.trim())).toEqual(["Edite"]);
    expect(buttons[0]!.querySelector("kbd")!.textContent).toBe("e");
    const menu = [...app.querySelectorAll(".hy-header .hy-menu-item")].map((b) => b.textContent?.trim());
    expect(menu).toEqual(["History", "Copy"]);
  });

  it("shows a single other page action as a button, not a menu of one item", async () => {
    server.pages["/p"] = page("/p", { actions: [{ id: "hist", kind: "submit", label: "History", scope: { level: "page" } }] });
    history.replaceState(null, "", "/p");
    await mount();
    expect([...app.querySelectorAll(".hy-header-actions button")].map((b) => b.textContent?.trim())).toEqual(["History"]);
    expect(app.querySelector(".hy-header .hy-menu")).toBeNull();
  });

  it("asks a form action's confirm question before it sends the form", async () => {
    server.pages["/p"] = page("/p", form("Delete", [{ label: "Why", props: { name: "why" } }], [{ id: "del", label: "Delete", weight: "danger", confirm: "Sure?" }]));
    history.replaceState(null, "", "/p");
    await mount();
    type(app.querySelector<HTMLInputElement>("form.hy-form input")!, "old");
    formButton(app, "Delete").click();
    await settle(app);
    expect(server.submits).toHaveLength(0);
    [...app.querySelectorAll<HTMLButtonElement>("dialog.hy-confirm button")][1]!.click();
    await settle(app);
    expect(app.querySelector("dialog.hy-confirm")).toBeNull();
    expect(server.submits[0]).toMatchObject({ action: "del", values: { why: "old" } });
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

  it("sends a field action of kind submit without values", async () => {
    server.pages["/p"] = page("/p", {
      blocks: [{ id: "a", type: "halyard.entry@1", label: "A", class: "c", props: { fields: [{ field: "due", label: "Due", value: "today" }] } }],
      classes: { c: { edit: ["due"] } },
      actions: [{ id: "due", kind: "submit", label: "Set due", scope: { level: "field", field: "due" } }],
    });
    history.replaceState(null, "", "/p");
    await mount();
    app.querySelector<HTMLButtonElement>('[data-hy-id="a"] .hy-field button')!.click();
    await settle(app);
    expect(server.submits[0]).toMatchObject({ action: "due", subject: "a", field: "due" });
    expect(server.submits[0]!.values).toBeUndefined();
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

  it("draws a page no lens draws with the first layout that takes it", async () => {
    const r = new Renderers();
    r.layout((p) => (p.path === "/other" ? "LAYOUT" : null));
    r.layout((_p, root, _h, list) => html`<div class="wrapped">${list(root)}</div>`);
    await mount((a) => (a.renderers = r));
    expect(app.querySelector(".wrapped .hy-row")).not.toBeNull();
    entry("Other").click();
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

  describe("marks and quotes", () => {
    const text = "The token expires after one hour.";
    beforeEach(() => {
      server.pages["/doc"] = page("/doc", {
        blocks: [
          {
            id: "d",
            type: "halyard.entry@1",
            label: "Doc",
            class: "c",
            props: { text },
            marks: [
              { id: "m1", start: 4, end: 9, label: "Ann: which token?", class: "own" },
              { id: "m2", start: 4, end: 17, label: "Bob" },
            ],
          },
        ],
        actions: [
          { id: "thread", kind: "open", label: "Open thread", scope: { level: "mark" }, to: "/thread/{id}" },
          { id: "resolve", kind: "submit", label: "Resolve", scope: { level: "mark" } },
          { id: "comment", kind: "submit", label: "Comment", scope: { level: "gesture", gesture: "quote" } },
        ],
        classes: { c: { actions: ["comment"] }, own: { actions: ["resolve"] } },
      });
      server.pages["/thread/m1"] = page("/thread/m1");
      server.pages["/thread/m2"] = page("/thread/m2");
    });

    it("draws marks over the text, unchanged, and lists them in the block menu", async () => {
      server.shell = { ...shell, home: "/doc" };
      await mount((a) => (a.routing = "memory"));
      const p = app.querySelector<HTMLElement>("[data-hy-text]")!;
      expect(p.textContent).toBe(text);
      const marks = [...p.querySelectorAll("mark")].map((m) => m.textContent);
      expect(marks).toEqual(["token", " expires"]);
      const menu = app.querySelector(".hy-main-area .hy-row .hy-menu-list")!;
      const headings = [...menu.querySelectorAll(".hy-mark-heading")].map((h) => h.textContent?.trim());
      expect(headings).toEqual(["Ann: which token?", "Bob"]);
      const items = [...menu.querySelectorAll(".hy-menu-item")].map((b) => b.textContent?.trim());
      expect(items).toEqual(["Comment", "Open thread", "Resolve", "Open thread"]);
    });

    it("runs the only action of one mark, and lets the user pick where marks overlap", async () => {
      server.shell = { ...shell, home: "/doc" };
      await mount((a) => {
        a.routing = "memory";
        a.renderers.markContent = (_page, id) => html`<p>${id === "m1" ? "First" : "Second"}</p>`;
      });
      const [both, one] = [...app.querySelectorAll<HTMLElement>("[data-hy-text] mark")];
      one!.click();
      await settle(app);
      expect(server.fetched).toContain("/thread/m2");
      app.querySelector<HTMLButtonElement>(".hy-back")?.click();
      await settle(app);
      app.querySelector<HTMLElement>("[data-hy-text] mark")!.click();
      await settle(app);
      const dialog = app.querySelector(".hy-mark-choice")!;
      expect([...dialog.querySelectorAll("section p")].map((p) => p.textContent)).toEqual(["First", "Second"]);
      expect([...dialog.querySelectorAll("h2")].map((h) => h.textContent?.trim())).toEqual(["Ann: which token?", "Bob"]);
      [...dialog.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Resolve")!.click();
      await settle(app);
      expect(server.submits.at(-1)).toMatchObject({ action: "resolve", subject: "m1" });
      expect(both).toBeDefined();
    });

    it("offers the quote action over a text selection and sends the selected text", async () => {
      server.shell = { ...shell, home: "/doc" };
      await mount((a) => (a.routing = "memory"));
      const p = app.querySelector<HTMLElement>("[data-hy-text]")!;
      const node = [...p.querySelector("bdi")!.childNodes].find((n) => n.nodeType === Node.TEXT_NODE && n.textContent!.includes("after"))!;
      const range = document.createRange();
      range.setStart(node, 1);
      range.setEnd(node, 6);
      const sel = document.getSelection()!;
      sel.removeAllRanges();
      sel.addRange(range);
      document.dispatchEvent(new Event("selectionchange"));
      await settle(app);
      const button = app.querySelector<HTMLButtonElement>(".hy-quote-button")!;
      expect(button.textContent?.trim()).toBe("Comment");
      expect(button.tabIndex).toBe(-1);
      button.click();
      await settle(app);
      expect(server.submits.at(-1)).toEqual(expect.objectContaining({
        action: "comment",
        subject: "d",
        values: { quote: "after", prefix: "The token expires ", suffix: " one hour." },
      }));
    });

    it("draws 256 marks over a long text quickly, with bounded output", async () => {
      const n = 65536;
      const long = "x".repeat(n);
      const shapes = [
        Array.from({ length: 256 }, (_, i) => ({ id: `m${i}`, start: 0, end: n, label: "Comment" })),
        Array.from({ length: 256 }, (_, i) => ({ id: `m${i}`, start: i * 2, end: i * 2 + 1, label: "Comment" })),
        Array.from({ length: 256 }, (_, i) => ({ id: `m${i}`, start: i, end: n - i, label: "Comment" })),
      ];
      server.shell = { ...shell, home: "/doc" };
      for (const [k, list] of shapes.entries()) {
        server.pages["/doc"] = page("/doc", { position: String(k), blocks: [{ id: "d", type: "halyard.entry@1", label: "Doc", props: { text: long }, marks: list }] });
        const t0 = performance.now();
        await mount((a) => (a.routing = "memory"));
        expect(performance.now() - t0).toBeLessThan(1000);
        const p = app.querySelector<HTMLElement>("[data-hy-text]")!;
        expect(p.textContent).toBe(long);
        expect(p.querySelectorAll("mark").length).toBeLessThanOrEqual(513);
        expect(p.outerHTML.length).toBeLessThan(n + 513 * 200);
        app.remove();
      }
    });

    it("shows mark labels with line separators, control characters and Markdown as text only", async () => {
      const odd = "a\u2028b\u0085c\u001b[31m**d**<b>e</b>";
      server.pages["/doc"]!.blocks[0]!.marks = [{ id: "m1", start: 4, end: 9, label: odd }];
      server.shell = { ...shell, home: "/doc" };
      await mount((a) => (a.routing = "memory"));
      const heading = app.querySelector(".hy-mark-heading")!;
      expect(heading.textContent?.trim()).toBe(odd);
      expect(heading.querySelector("b")).toBeNull();
      expect(app.querySelector("[data-hy-text] mark")!.getAttribute("title")).toBe(odd);
    });

    it("sends the quote twin without values when nothing is selected", async () => {
      server.shell = { ...shell, home: "/doc" };
      await mount((a) => (a.routing = "memory"));
      document.getSelection()?.removeAllRanges();
      document.dispatchEvent(new Event("selectionchange"));
      [...app.querySelectorAll<HTMLButtonElement>(".hy-row .hy-menu-item")].find((b) => b.textContent?.trim() === "Comment")!.click();
      await settle(app);
      expect(server.submits.at(-1)).toMatchObject({ action: "comment", subject: "d" });
      expect(server.submits.at(-1)!.values).toBeUndefined();
    });
  });
  describe("in a narrow window (spec 10, on a phone)", () => {
    /** The change listeners of the stubbed media query, to change the width. */
    let width: { matches: boolean; listeners: (() => void)[] };

    beforeEach(() => {
      width = { matches: true, listeners: [] };
      vi.stubGlobal("matchMedia", (q: string) => ({
        media: q,
        get matches() {
          return width.matches;
        },
        addEventListener: (_: string, fn: () => void) => width.listeners.push(fn),
        removeEventListener: () => {},
      }));
      vi.stubGlobal("scrollTo", () => {});
      // An earlier test may leave the document at about:blank, where links have no origin.
      (window as unknown as { happyDOM?: { setURL(u: string): void } }).happyDOM?.setURL("http://localhost/list");
    });

    const setWidth = async (narrow: boolean): Promise<void> => {
      width.matches = narrow;
      for (const fn of width.listeners) fn();
      await settle(app);
    };
    const tabs = (): string[] => [...app.querySelectorAll(".hy-tabbar .hy-tabbar-item")].map((x) => `${x.textContent!.trim()}${x.getAttribute("aria-current") ? "*" : ""}`);
    const menuTab = (): HTMLButtonElement => app.querySelector<HTMLButtonElement>(".hy-tabbar-menu")!;
    const main = (): HTMLElement => app.querySelector<HTMLElement>(".hy-main-area")!;

    it("keeps the narrow layout for a menu page that asks for the top bar", async () => {
      const asked: (string | null)[] = [];
      server.pages["/_menu"] = { ...menuPage(defaultMenu), lens: "acme.bar@1" };
      await mount((a) =>
        a.renderers.vocabulary({ halyardManifest: 1, vocabulary: "acme", lenses: { "bar@1": {} } }).lens(
          "acme.bar@1",
          (p) => ({ ok: true, value: p, problems: [] }),
          (it) => {
            asked.push(it.host.menuPlacement());
            return html`${it.host.tree(it.root.children)}`;
          },
          { placement: () => "top" },
        ),
      );
      expect(app.querySelector(".hy-appbar")).toBeNull();
      expect(app.querySelector(".hy-app")!.classList.contains("hy-menu-top")).toBe(false);
      app.querySelector<HTMLButtonElement>(".hy-menu-button, .hy-tabbar-menu")!.click();
      await settle(app);
      expect(asked.at(-1)).toBe("narrow");
      // A wider window draws the bar.
      await setWidth(false);
      expect(app.querySelector(".hy-appbar [data-hy-menu]")).not.toBeNull();
      expect(asked.at(-1)).toBe("top");
    });

    it("shows a tab bar of Home, the main entries, Menu and Search, and no sidebar", async () => {
      server.shell = { ...shell, search: "/find?q={q}" };
      server.pages["/_menu"] = menuPage([
        { label: "List", path: "/list" },
        { label: "Other", path: "/other" },
        { label: "Mine", path: "/mine" },
      ]);
      server.pages["/_menu"]!.actions = server.pages["/_menu"]!.actions!.map((a) => ({ ...a, weight: "main" }));
      await mount();
      expect(app.querySelector(".hy-app")!.classList.contains("hy-narrow")).toBe(true);
      expect(app.querySelector(".hy-sidebar")).toBeNull();
      expect(app.querySelector(".hy-tabbar")!.getAttribute("aria-label")).toBe("Main navigation");
      // List leads to home, which Home already reaches.
      expect(tabs()).toEqual(["Home*", "Other", "Mine", "Menu", "Search"]);
      expect(app.querySelector<HTMLAnchorElement>(".hy-tabbar a.hy-tabbar-item:nth-child(2)")!.getAttribute("href")).toBe("/other");
      app.querySelector<HTMLAnchorElement>(".hy-tabbar a.hy-tabbar-item:nth-child(2)")!.click();
      await settle(app);
      expect(titles(app)).toEqual(["Other"]);
      expect(tabs()).toEqual(["Home", "Other*", "Mine", "Menu", "Search"]);
      app.querySelector<HTMLButtonElement>(".hy-tabbar-search")!.click();
      await settle(app);
      expect(app.querySelector("dialog.hy-palette")).not.toBeNull();
    });

    it("opens the menu view from the Menu tab, closes it on Escape and gives focus back", async () => {
      server.shell = { ...shell, search: "/find?q={q}" };
      await mount();
      expect(menuTab().getAttribute("aria-expanded")).toBe("false");
      menuTab().click();
      await settle(app);
      const view = app.querySelector<HTMLElement>(".hy-menu-view")!;
      expect(view.querySelector("[data-hy-menu]")).not.toBeNull();
      expect(main().hidden).toBe(true);
      expect(menuTab().getAttribute("aria-expanded")).toBe("true");
      expect(tabs()).toContain("Menu*");
      expect(document.activeElement).toBe(view.querySelector(".hy-shell-title"));
      document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle(app);
      expect(app.querySelector(".hy-menu-view")).toBeNull();
      expect(main().hidden).toBe(false);
      expect(document.activeElement).toBe(menuTab());
    });

    it("closes the menu view when an entry is chosen, and marks Menu for a screen the menu reached", async () => {
      server.shell = { ...shell, search: "/find?q={q}" };
      await mount();
      menuTab().click();
      await settle(app);
      entry("Other").click();
      await settle(app);
      expect(app.querySelector(".hy-menu-view")).toBeNull();
      expect(titles(app)).toEqual(["Other"]);
      expect(tabs()).toEqual(["Home", "Menu*", "Search"]);
      // Home resets the stack to home.
      app.querySelector<HTMLAnchorElement>(".hy-tabbar a.hy-tabbar-item")!.click();
      await settle(app);
      expect(titles(app)).toEqual(["/list"]);
      expect(tabs()).toEqual(["Home*", "Menu", "Search"]);
    });

    it("offers the menu from the header when there would be only Home and Menu", async () => {
      await mount();
      expect(app.querySelector(".hy-tabbar")).toBeNull();
      const button = app.querySelector<HTMLButtonElement>(".hy-header .hy-menu-button")!;
      expect(button.getAttribute("aria-label")).toBe("Menu");
      button.click();
      await settle(app);
      expect(app.querySelector(".hy-menu-view")).not.toBeNull();
      app.querySelector<HTMLButtonElement>(".hy-menu-view .hy-close")!.click();
      await settle(app);
      expect(app.querySelector(".hy-menu-view")).toBeNull();
      expect(document.activeElement).toBe(app.querySelector(".hy-header .hy-menu-button"));
    });

    it("offers a default region page without opening it on arrival", async () => {
      server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1", path: "/summary" }];
      server.pages["/summary"] = page("/summary", { title: "Team summary", blocks: [{ id: "count", type: "halyard.entry@1", label: "Three overdue" }] });
      server.pages["/list"]!.actions![0]!.region = "detail";
      await mount((a) => (a.renderers = regionRenderers()));
      expect(app.querySelector(".hy-sheet")).toBeNull();
      const summary = app.querySelector<HTMLButtonElement>('.hy-sheet-open[data-hy-for="detail"]')!;
      expect(summary.textContent?.trim()).toBe("Team summary");
      summary.click();
      await settle(app);
      expect(app.querySelector(".hy-sheet")?.textContent).toContain("Three overdue");
      app.querySelector<HTMLButtonElement>(".hy-sheet-close")!.click();
      await settle(app);
      app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!.click();
      await settle(app);
      expect(app.querySelector(".hy-sheet")?.textContent).toContain("Item A");
    });

    it("shows a trailing region as a modal sheet behind a header button, and gives focus back when it closes", async () => {
      server.shell = { ...shell, search: "/find?q={q}" };
      server.pages["/list"]!.regions = [{ id: "detail", type: "panes.inspector@1", props: { label: "Details" } }];
      server.pages["/list"]!.actions![0] = { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}", region: "detail" };
      await mount((a) => {
        a.renderers = new Renderers()
          .vocabulary(panes)
          .region("panes.inspector@1", { placement: "trailing", rule: "push", sheetLabel: (p) => (p as { label?: string } | undefined)?.label });
      });
      expect(app.querySelector(".hy-sheet-open")).toBeNull();
      const open = app.querySelector<HTMLElement>('[data-hy-id="a"] .hy-open')!;
      open.focus();
      open.click();
      await settle(app);
      const sheet = app.querySelector<HTMLElement>(".hy-sheet")!;
      expect(sheet.getAttribute("role")).toBe("dialog");
      expect(sheet.getAttribute("aria-modal")).toBe("true");
      expect(sheet.getAttribute("aria-label")).toBe("Details");
      expect(sheet.textContent).toContain("Item A");
      expect(app.querySelector(".hy-regions-trailing")).toBeNull();
      expect(main().inert).toBe(true);
      expect(app.querySelector<HTMLElement>(".hy-tabbar")!.inert).toBe(true);
      expect(document.activeElement).toBe(sheet);
      sheet.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle(app);
      expect(app.querySelector(".hy-sheet")).toBeNull();
      expect(main().inert).toBe(false);
      expect(document.activeElement).toBe(open);
      // The region keeps its page: the header button shows it again, and gets focus back.
      const button = app.querySelector<HTMLButtonElement>('.hy-header .hy-sheet-open[data-hy-for="detail"]')!;
      expect(button.textContent!.trim()).toBe("Details");
      button.click();
      await settle(app);
      expect(app.querySelector(".hy-sheet")?.textContent).toContain("Item A");
      app.querySelector<HTMLButtonElement>(".hy-sheet .hy-sheet-close")!.click();
      await settle(app);
      expect(document.activeElement).toBe(app.querySelector('.hy-sheet-open[data-hy-for="detail"]'));
      // Closing the region's page closes its sheet and drops the button.
      button.click();
      await settle(app);
      app.querySelector<HTMLButtonElement>('.hy-sheet [data-hy-region="detail"] .hy-close')!.click();
      await settle(app);
      expect(app.querySelector(".hy-sheet")).toBeNull();
      expect(app.querySelector(".hy-sheet-open")).toBeNull();
    });

    it("closes the menu view and sheets when the window grows, and draws the wide layout", async () => {
      server.shell = { ...shell, search: "/find?q={q}" };
      await mount();
      menuTab().click();
      await settle(app);
      await setWidth(false);
      expect(app.querySelector(".hy-app")!.classList.contains("hy-narrow")).toBe(false);
      expect(app.querySelector(".hy-tabbar")).toBeNull();
      expect(app.querySelector(".hy-sidebar [data-hy-menu]")).not.toBeNull();
      expect(main().hidden).toBe(false);
      await setWidth(true);
      expect(app.querySelector(".hy-menu-view")).toBeNull();
      expect(tabs()).toEqual(["Home*", "Menu", "Search"]);
    });

    it("keeps 1 main page action as a button and moves the others into the actions menu", async () => {
      server.pages["/list"]!.actions!.push(
        { id: "m1", kind: "open", label: "First", scope: { level: "page" }, to: "/other", weight: "main" },
        { id: "m2", kind: "open", label: "Second", scope: { level: "page" }, to: "/other", weight: "main" },
      );
      await mount();
      const header = app.querySelector(".hy-header")!;
      const buttons = [...header.querySelectorAll("button, a")].filter((b) => !b.closest("details")).map((b) => b.textContent!.trim());
      expect(buttons).toContain("First");
      expect(buttons).not.toContain("Second");
      expect(header.querySelector("details.hy-menu")!.textContent).toContain("Second");
    });
  });
});

describe("inspect", () => {
  let server: FakeServer;
  let app: HalyardAppElement;

  beforeEach(async () => {
    server = new FakeServer();
    server.pages["/list"] = page("/list", {
      title: "List",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A", class: "c", props: { text: "hello world" }, marks: [{ id: "m1", start: 0, end: 5, label: "Hi" }] },
        { id: "b", type: "halyard.entry@1", label: "B", class: "c" },
      ],
      markup: [{ id: "s", kind: "halyard.section@1", label: "S", start: "a", end: "b" }],
      links: [{ id: "k", kind: "halyard.related@1", from: "a", to: "b" }],
      actions: [
        { id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/item/{id}" },
        { id: "move", kind: "submit", label: "Move", scope: { level: "gesture", gesture: "drop", target: "s" } },
        { id: "q", kind: "submit", label: "Quote", scope: { level: "mark" } },
      ],
      classes: { c: { actions: [], drop: ["*"] } },
    });
    server.pages["/list"].regions = [{ id: "nav", type: "panes.sidebar@1", path: "/menu" }];
    server.pages["/menu"] = page("/menu", { title: "Menu", blocks: [{ id: "a", type: "halyard.entry@1", label: "Menu A" }] });
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
  });

  afterEach(() => app.remove());

  it("shows only pending bulk metadata", () => {
    const el = app.querySelector('.hy-main-area [data-hy-id="a"]')!;
    const session = app.inspectContext(el)!.session;
    expect(app.inspect(el)["5 session"]?.history).toBeUndefined();
    session.recordHistory(true);
    expect(app.inspect(el)["5 session"]?.history).toEqual([]);
    const pending = vi.spyOn(session, "pending", "get").mockReturnValue([{
      action: "move", path: "/list", position: "1", subjects: ["a", "b"], values: { text: "private draft" },
      subjectPreconditions: { a: { owner: "private token" }, b: { owner: "v2", status: "v3" } },
    }]);
    try {
      const result = app.inspect(app.querySelector('.hy-main-area [data-hy-id="a"]')!);
      expect(result["5 session"]?.pending).toEqual([{ action: "move", subjects: ["a", "b"], fields: ["owner", "status"] }]);
      expect(JSON.stringify(result)).not.toContain("private");
    } finally {
      pending.mockRestore();
    }
  });

  it("describes a block with its actions, drop targets, links and enclosing markup", () => {
    const el = app.querySelector('.hy-main-area [data-hy-id="a"]')!;
    const got = app.inspect(el);
    const sel = got["0 selected"]!;
    expect(sel.kind).toBe("block");
    expect((sel.item as { label: string }).label).toBe("A");
    expect(sel.actions.filter((a) => a.offered).map((a) => a.id)).toEqual(["open", "move"]);
    expect(sel.actions.find((a) => a.id === "move")!.drops).toEqual(["s"]);
    expect(sel.links?.map((l) => l.id)).toEqual(["k"]);
    expect(sel.tree.parents.map((p) => p.id)).toEqual(["s"]);
    expect(got["1 page"]).toMatchObject({ title: "List", path: "/list", position: "1" });
    expect(got["1 page"]!.region).toBeUndefined();
    expect(got["2 outline"]).toContain("# S");
    expect(got["5 session"]).toMatchObject({ confirmedPosition: "1", overlaid: false, pending: [] });
    expect(app.inspect(el, { brief: true })["5 session"]).toBeUndefined();
    expect(got["4 json"]!.blocks).toHaveLength(2);
    // A copy: editing it does not touch the session's page.
    (got["4 json"]!.blocks[0] as { label: string }).label = "changed";
    expect(app.inspect(el)["4 json"]!.blocks[0]!.label).toBe("A");
    expect(Object.keys(got)[0]).toBe("0 selected");
  });

  it("describes rendering, props, fields, decorations, tree, class and versions", async () => {
    server.pages["/list"] = page("/list", {
      title: "List",
      facts: [{ label: "Status", value: "Open", tone: "waiting" }],
      warnings: [{ code: "slow", detail: "Slow" }],
      blocks: [
        {
          id: "a",
          type: "halyard.entry@1",
          label: "A",
          class: "c",
          v: { cost: "7" },
          props: { text: "t", fields: [{ field: "cost", label: "Cost", value: "€ 12.50", kind: "money", raw: "12.50", currency: "EUR" }] },
          decor: [{ name: "x.glow@1", props: { k: 1 } }, { name: "nope" }],
        },
        { id: "b", type: "acme.card@1", label: "B" },
        { id: "c", type: "halyard.entry@1", class: "gone" },
        { id: "d", type: "not a type" },
      ],
      markup: [
        { id: "s", kind: "halyard.section@1", label: "S", start: "a", end: "c" },
        { id: "l", kind: "halyard.section@1", parent: "s", start: "b", end: "c" },
      ],
      actions: [
        { id: "del", kind: "submit", label: "Delete", weight: "danger", confirm: "Sure?", key: "d", scope: { level: "block" } },
        { id: "go", kind: "open", label: "Go", scope: { level: "block", target: { type: "halyard.entry@1" } }, to: "/x/{id}", intent: "task" },
        { id: "set", kind: "submit", label: "Set cost", scope: { level: "field", field: "cost" } },
        { id: "ext", kind: "acme.run@1", label: "Run", scope: { level: "block" } },
        { id: "sec", kind: "submit", label: "Sec", scope: { level: "markup" } },
        { id: "top", kind: "open", label: "Top", scope: { level: "page" }, to: "/top" },
      ],
      classes: { c: { actions: ["del"], edit: [] } },
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const at = (id: string) => app.inspect(app.querySelector(`.hy-main-area [data-hy-id="${id}"]`)!);
    const a = at("a")["0 selected"]!;
    expect(a).toMatchObject({ kind: "block", id: "a", type: "halyard.entry@1", label: "A", render: { by: "core" }, v: { cost: "7" } });
    expect(a.props.map((p) => [p.key, p.type])).toEqual([["text", "string"], ["fields", "list<halyard.field>"]]);
    expect(a.fields).toEqual([{ prop: "fields", field: "cost", label: "Cost", value: "€ 12.50", kind: "money", raw: "12.50", currency: "EUR" }]);
    expect(a.decor).toEqual([
      { name: "x.glow@1", props: { k: 1 }, drawn: false, why: "not drawn by this client" },
      { name: "nope", drawn: false, why: "not a type name" },
    ]);
    expect(a.class).toEqual({ id: "c", actions: ["del"], edit: [] });
    expect(a.tree).toMatchObject({ index: 0, siblings: 2, parents: [{ id: "s", kind: "markup", label: "S" }] });
    const rows = Object.fromEntries(a.actions.map((r) => [r.id, r]));
    expect(Object.keys(rows)).toEqual(["del", "go", "set", "ext"]);
    expect(rows["del"]).toMatchObject({ offered: true, weight: "danger", confirm: "Sure?", key: "d", level: "block" });
    expect(rows["go"]).toMatchObject({ offered: true, to: "/x/{id}", filled: "/x/a", intent: "task", target: { type: "halyard.entry@1" } });
    expect(rows["set"]).toMatchObject({ offered: false, why: "class c does not edit cost", field: "cost" });
    expect(rows["ext"]).toMatchObject({ offered: false, why: "vocabulary kind not in the caps" });

    const b = at("b")["0 selected"]!;
    expect(b.render).toEqual({ by: "unsupported", why: "unknown type" });
    expect(b.tree.parents.map((p) => p.id)).toEqual(["s", "l"]);
    expect(b.tree.parents[1]!.layout).toBe(true);
    expect(b.actions.find((r) => r.id === "del")).toMatchObject({ offered: false, why: "block has no class" });
    expect(b.actions.find((r) => r.id === "go")).toBeUndefined();

    const c = at("c")["0 selected"]!;
    expect(c.class).toEqual({ id: "gone", missing: true });
    expect(c.actions.find((r) => r.id === "del")).toMatchObject({ offered: false, why: "class gone is not on the page" });

    expect(at("d")["0 selected"]!.render).toEqual({ by: "unsupported", why: "not a type name" });

    const s = app.inspect(app.querySelector('.hy-main-area [data-hy-id="s"]')!)["0 selected"]!;
    expect(s).toMatchObject({ kind: "markup", type: "halyard.section@1", render: { by: "core" } });
    expect(s.tree.children.map((ch) => ch.id)).toEqual(["a", "l"]);
    expect(s.actions).toEqual([expect.objectContaining({ id: "sec", offered: true })]);

    const pg = at("a")["1 page"]!;
    expect(pg.facts).toEqual([expect.objectContaining({ label: "Status", value: "Open", tone: "waiting" })]);
    expect(pg.warnings).toEqual([{ code: "slow", detail: "Slow" }]);
    expect(pg.actions).toEqual([expect.objectContaining({ id: "top", offered: true, level: "page" })]);
    expect(pg.halyard).toBe("2.1");
  });

  it("explains drops, drags, page actions, decorations and markup drawn by its label", async () => {
    const manifest: Manifest = {
      halyardManifest: 1,
      vocabulary: "acme",
      markup: { "lane@1": { props: { title: { type: "string", role: "core" } } } },
      decorations: { "glow@1": { appliesTo: ["block"], props: { level: { type: "integer", role: "core" } } } },
    };
    server.pages["/list"] = page("/list", {
      title: "List",
      blocks: [
        { id: "a", type: "halyard.entry@1", label: "A", class: "d", decor: [{ name: "acme.glow@1", props: { level: 1 } }, { name: "acme.glow@1" }] },
        { id: "b", type: "halyard.entry@1", label: "B", class: "c" },
      ],
      markup: [
        { id: "l1", kind: "acme.lane@1", label: "One", start: "a", end: "a", decor: [{ name: "acme.glow@1", props: { level: 1 } }] },
        { id: "l2", kind: "acme.lane@1", label: "Two", start: "b", end: "b", props: { title: "Two" } },
      ],
      actions: [
        { id: "move", kind: "submit", label: "Move", scope: { level: "gesture", gesture: "drop", target: { kind: "acme.lane@1" } } },
        { id: "slide", kind: "submit", label: "Slide", scope: { level: "gesture", gesture: "drag" } },
        { id: "home", kind: "open", label: "Home", scope: { level: "page" }, to: "/x/{nope}" },
      ],
      classes: { c: { actions: [], drop: ["l2"] }, d: { actions: [], drop: ["elsewhere"] } },
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers()
      .vocabulary(manifest)
      .markup("acme.lane@1", (p) => ({ ok: typeof (p as { title?: unknown }).title === "string", value: p, problems: [] }), (it) => html`<b>${it.markup.label}</b>`)
      .decoration("acme.glow@1", (p) => ({ ok: true, value: p, problems: [] }), (v) => v);
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const at = (id: string) => app.inspect(app.querySelector(`.hy-main-area [data-hy-id="${id}"]`)!);
    const a = at("a")["0 selected"]!;
    expect(a.actions.find((r) => r.id === "move")).toMatchObject({ offered: false, drops: [], why: "no drop target matches" });
    expect(a.actions.find((r) => r.id === "slide")).toMatchObject({ offered: false, why: "class d does not list it" });
    expect(a.decor).toEqual([
      { name: "acme.glow@1", props: { level: 1 }, drawn: true, view: { kind: "decoration", name: "acme.glow@1", fn: "" } },
      { name: "acme.glow@1", drawn: false, why: "props do not decode", view: { kind: "decoration", name: "acme.glow@1", fn: "" } },
    ]);
    expect(at("b")["0 selected"]!.actions.find((r) => r.id === "move")).toMatchObject({ offered: true, drops: ["l2"] });
    const l1 = at("l1")["0 selected"]!;
    expect(l1.render).toMatchObject({ by: "label", problems: [{ path: "/title", code: "missing" }] });
    expect(l1.decor).toEqual([{ name: "acme.glow@1", props: { level: 1 }, drawn: false, why: "does not apply here", view: { kind: "decoration", name: "acme.glow@1", fn: "" } }]);
    expect(at("l2")["0 selected"]!.render).toEqual({ by: "view" });
    const pg = at("a")["1 page"]!;
    expect(pg.drawnWith).toBe("list");
    expect(pg.actions).toEqual([expect.objectContaining({ id: "home", offered: false, why: "to has a placeholder with no value" })]);
  });

  it("gives no action rows on an invalid page, and a brief inspection on request", async () => {
    server.pages["/list"] = page("/list", {
      blocks: [{ id: "a", type: "halyard.entry@1", label: "A" }],
      markup: [{ id: "s", kind: "halyard.section@1", label: "S", start: "a", end: "nope" }],
      actions: [{ id: "open", kind: "open", label: "Open", scope: { level: "block" }, to: "/x" }],
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const view = app.querySelector(".hy-main-area [data-hy-screen]")!;
    const got = app.inspect(view);
    expect(got["3 invalid"]).toBeTruthy();
    expect(got["1 page"]!.actions).toBeUndefined();
    const brief = app.inspect(view, { brief: true });
    expect(Object.keys(brief)).toEqual(["1 page", "4 json"]);
    expect(app.inspect(view, { brief: true })["4 json"]).toBe(brief["4 json"]);
  });

  it("inspects a large page in bounded time", async () => {
    const n = 200;
    server.pages["/list"] = page("/list", {
      blocks: Array.from({ length: n }, (_, i) => ({ id: `b${i}`, type: "halyard.entry@1", label: "x".repeat(2000), class: "c", props: { text: "y".repeat(2000) } })),
      markup: Array.from({ length: n / 10 }, (_, i) => ({ id: `s${i}`, kind: "halyard.section@1", label: `S${i}`, start: `b${i * 10}`, end: `b${i * 10 + 9}` })),
      actions: Array.from({ length: 100 }, (_, i) => ({ id: `a${i}`, kind: "submit", label: "z".repeat(2000), scope: i < 2 ? { level: "gesture", gesture: "drop" } : { level: "block" } })),
      classes: { c: { actions: ["a1"], drop: ["*"] } },
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const el = app.querySelector('.hy-main-area [data-hy-id="b5"]')!;
    const start = performance.now();
    const got = app.inspect(el);
    const ms = performance.now() - start;
    expect(got["0 selected"]!.actions).toHaveLength(100);
    expect(ms).toBeLessThan(3000);
    const t0 = performance.now();
    for (let i = 0; i < 100; i++) app.inspect(el, { brief: true });
    expect(performance.now() - t0).toBeLessThan(1000);
    // Drawing the page dominates the setup on a slow runner; the bounds above time the inspection only.
  }, 30_000);

  it("reports the health of each drawn page and names the view functions", async () => {
    const manifest: Manifest = {
      halyardManifest: 1,
      vocabulary: "acme",
      blocks: { "card@1": { props: { size: { type: "integer" } } } },
      decorations: { "glow@1": { appliesTo: ["block"] } },
    };
    function cardView(): ReturnType<typeof html> {
      return html`<b>card</b>`;
    }
    server.pages["/list"] = page("/list", {
      facts: [{ label: "Status", value: "" }],
      blocks: [
        { id: "a", type: "acme.card@1", label: "A", props: { size: "big" }, decor: [{ name: "acme.glow@1" }] },
        { id: "b", type: "acme.other@1", label: "B" },
      ],
      actions: [
        { id: "run", kind: "acme.run@1", label: "Run", scope: { level: "page" } },
        { id: "ok", kind: "open", label: "Ok", scope: { level: "page" }, to: "/x" },
      ],
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers().vocabulary(manifest).block("acme.card@1", (p) => ({ ok: true, value: p, problems: [] }), cardView);
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const list = app.health();
    expect(list).toHaveLength(1);
    const codes = list[0]!.findings.map((f) => [f.level, f.code, f.id ?? ""]);
    expect(codes).toEqual([
      ["error", "unsupported", "b"],
      ["warning", "facts", ""],
      ["warning", "reading", "a"],
      ["warning", "action-unused", "run"],
      ["info", "decoration", "a"],
    ]);
    expect(list[0]!.findings.find((f) => f.code === "action-unused")!.message).toContain("vocabulary kind not in the caps");
    const a = app.inspect(app.querySelector('.hy-main-area [data-hy-id="a"]')!);
    expect(a["0 selected"]!.views).toEqual([{ kind: "block", name: "acme.card@1", fn: "cardView" }]);
    expect(app.renderers.viewOf("block", "acme.card@1")).toBe(cardView);
    expect(a["1 page"]!.health).toHaveLength(5);
    // A view drawn after the last full render shows in the health at once.
    const views = (app as unknown as { drawn: Map<string, { ctx: { drawnAs: Map<string, string>; session: { page: { path: string } | null } } }> }).drawn;
    const ctx = [...views.values()].find((v) => v.ctx.session.page?.path === "/list")!.ctx;
    ctx.drawnAs.set("a", "unsupported");
    expect(app.health()[0]!.findings.filter((f) => f.code === "unsupported").map((f) => f.id)).toEqual(["a", "b"]);
    // Registering a decoration updates the cached page findings.
    app.renderers.decoration("acme.glow@1", (p) => ({ ok: true, value: p, problems: [] }), (c) => c);
    expect(app.health()[0]!.findings.some((f) => f.code === "decoration")).toBe(false);
    app.renderers.remove("acme.card@1");
    expect(app.renderers.viewOf("block", "acme.card@1")).toBeUndefined();
    // A registration that fails keeps no view function.
    expect(() => app.renderers.block("acme.card", (p) => ({ ok: true, value: p, problems: [] }), cardView)).toThrow();
    expect(app.renderers.viewOf("block", "acme.card")).toBeUndefined();
  });

  it("caps the findings of a page with very many problems and counts the rest", async () => {
    server.pages["/list"] = page("/list", {
      blocks: Array.from({ length: 800 }, (_, n) => ({ id: `b${n}`, type: "acme.other@1", label: `B${n}` })),
    });
    app.remove();
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const t0 = performance.now();
    const list = app.health();
    expect(performance.now() - t0).toBeLessThan(2000);
    const findings = list[0]!.findings;
    expect(findings).toHaveLength(MAX_FINDINGS + 1);
    expect(findings.at(-1)).toMatchObject({ code: "truncated", more: { error: 300, warning: 0 } });
    expect(problemCount(list).count).toBe(800);
  }, 30_000);

  it("tells region pages apart from the screen when ids are equal", () => {
    const el = app.querySelector('[data-hy-region="nav"] [data-hy-id="a"]')!;
    const got = app.inspect(el);
    expect((got["0 selected"]!.item as { label: string }).label).toBe("Menu A");
    expect(got["1 page"]).toMatchObject({ title: "Menu", region: "nav" });
  });

  it("describes a mark and its actions", () => {
    const el = app.querySelector('.hy-main-area mark[data-hy-mark="m1"]')!;
    const sel = app.inspect(el)["0 selected"]!;
    expect(sel.kind).toBe("mark");
    expect(sel.block).toBe("a");
    expect(sel.tree.parents.map((p) => p.id)).toEqual(["s", "a"]);
    expect(sel.label).toBe("Hi");
    expect(sel.render.by).toBe("core");
    // A mark without a class has no submit actions (spec 6.3).
    expect(sel.actions).toEqual([expect.objectContaining({ id: "q", offered: false, why: "mark has no class" })]);
  });

  it("gives the page alone for an element outside every item, and nothing outside every view", () => {
    const got = app.inspect(app.querySelector(".hy-main-area .hy-title")!);
    expect(got["0 selected"]).toBeUndefined();
    expect(got["1 page"]!.title).toBe("List");
    expect(app.inspect(app)).toEqual({ none: true });
  });

  it("reports a leaving element", () => {
    const el = app.querySelector('.hy-main-area [data-hy-id="b"]')!;
    el.classList.add("hy-leaving");
    expect(app.inspect(el)).toEqual({ leaving: true });
  });

  it("describes a menu entry and the menu page (spec 10.6)", async () => {
    server.pages["/_menu"] = menuPage(defaultMenu);
    app.remove();
    delete server.pages["/list"]!.regions;
    app = document.createElement("halyard-app");
    app.renderers = regionRenderers();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
    const got = app.inspect(menuEntry(app, "Other"));
    expect(got["0 entry"]).toEqual({ id: "other", label: "Other", path: "/other", action: "go-other", key: "t" });
    expect(got["1 page"]).toMatchObject({ path: "/_menu", menu: true, screen: "hy-menu" });
    expect(app.inspect(menuEntry(app, "List"))["0 entry"]).toMatchObject({ path: "/list", current: true });
  });
});
