import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Block, Outcome, Page, Shell, Submit, TreeNode } from "@sourcehaven/halyard";
import { html, LitElement, nothing, render } from "lit";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers } from "../src/index.js";
import { item, markItems } from "../src/items.js";

const ok = <P,>(p: P) => ({ value: p, problems: [], ok: true as const });

const page = (blocks: string[], markup: Page["markup"] = []): Page => ({
  halyard: "2.1",
  path: "/p",
  title: "P",
  position: "1",
  blocks: blocks.map((id) => ({ id, type: "halyard.entry@1", label: id })),
  markup,
});

describe("markItems", () => {
  let root: HTMLElement;
  beforeEach(() => {
    root = document.createElement("div");
    root.setAttribute("data-hy-screen", "s");
    document.body.append(root);
  });
  afterEach(() => root.remove());

  it("marks the elements of a block view drawn through item(), also in a table body", () => {
    const draw = (ids: string[]): void => void render(html`<table><tbody>${ids.map((id) => item(id, html`<tr><td>${id}</td></tr>`))}</tbody></table>`, root);
    draw(["a", "b"]);
    markItems(root, page(["a", "b"]));
    expect([...root.querySelectorAll("tr")].map((tr) => tr.dataset["hyId"])).toEqual(["a", "b"]);
    expect(root.querySelector("tbody")!.children).toHaveLength(2);
    // A second pass changes nothing, so an observer of the DOM settles.
    const seen: MutationRecord[] = [];
    const mo = new MutationObserver((r) => seen.push(...r));
    mo.observe(root, { subtree: true, attributes: true, childList: true });
    markItems(root, page(["a", "b"]));
    expect(seen.concat(mo.takeRecords())).toEqual([]);
    mo.disconnect();
    // Rows change places and one goes: the marks follow.
    draw(["b"]);
    markItems(root, page(["a", "b"]));
    expect([...root.querySelectorAll("tr")].map((tr) => [tr.textContent, tr.dataset["hyId"]])).toEqual([["b", "b"]]);
  });

  it("marks the parent of a view that draws only text, when it holds nothing else", () => {
    render(html`<table><tr><td class="one">${item("a", "text a")}</td><td class="two">${item("b", "b")}${item("c", "c")}</td></tr></table>`, root);
    markItems(root, page(["a", "b", "c"]));
    expect(root.querySelector<HTMLElement>(".one")!.dataset["hyId"]).toBe("a");
    expect(root.querySelector<HTMLElement>(".two")!.hasAttribute("data-hy-id")).toBe(false);
  });

  it("infers the outermost element whose data attribute holds an item id", () => {
    render(
      html`<section data-col="m"><article data-x="a" tabindex="0"><span data-ref="a">a</span><b data-ref="m">m</b></article></section>
        <div tabindex="0" data-hy-input="b"></div><div data-kind="zz"></div>
        <p data-field="b">b</p><p data-field="title">title</p>
        <i aria-hidden="true"><span data-x="b"></span></i>`,
      root,
    );
    markItems(root, page(["a", "b"], [{ id: "m", kind: "halyard.section@1", start: "a", end: "a" }]));
    expect(root.querySelector("section")!.getAttribute("data-hy-id")).toBe("m");
    expect(root.querySelector("article")!.getAttribute("data-hy-id")).toBe("a");
    expect(root.querySelector("span")!.hasAttribute("data-hy-id")).toBe(false);
    expect(root.querySelector("b")!.hasAttribute("data-hy-id")).toBe(false);
    // Core's own attributes, an attribute that also holds values that are no id, and hidden copies name nothing.
    expect(root.querySelectorAll("[data-hy-id]")).toHaveLength(2);
  });

  it("corrects what it found when an element changes, and never touches a drawn data-hy-id", () => {
    const draw = (id: string): void => void render(html`<article data-x=${id}></article><p data-hy-id="own" data-x="a"></p>`, root);
    const p = page(["a", "b", "own"]);
    draw("a");
    markItems(root, p);
    expect(root.querySelector("article")!.getAttribute("data-hy-id")).toBe("a");
    draw("b");
    markItems(root, p);
    expect(root.querySelector("article")!.getAttribute("data-hy-id")).toBe("b");
    draw("gone");
    markItems(root, p);
    expect(root.querySelector("article")!.hasAttribute("data-hy-id")).toBe(false);
    expect(root.querySelector("article")!.hasAttribute("data-hy-found")).toBe(false);
    expect(root.querySelector("p")!.getAttribute("data-hy-id")).toBe("own");
  });

  it("takes no numbers that are depths, rows or single values for ids, and no copy inside another block", () => {
    render(
      html`<table data-depth="1"><tr data-depth="2" data-row="1"><td data-row="1">x</td></tr><tr data-depth="2" data-row="2"></tr></table>
        <ol data-hy-block="3"><li data-step="1"></li><li data-step="2"></li></ol><p data-n="3"></p>
        <div data-hy-block="1"></div><div data-hy-block="2"></div>`,
      root,
    );
    markItems(root, page(["1", "2", "3"]));
    expect([...root.querySelectorAll("[data-hy-id]")].map((el) => [el.tagName, el.getAttribute("data-hy-id")])).toEqual([
      ["OL", "3"],
      ["DIV", "1"],
      ["DIV", "2"],
    ]);
  });

  it("skips copies in hidden panels, and keeps the lens's element around a host.block part", () => {
    render(
      html`<div style="display: none"><p data-hy-block="a"></p></div>
        <div class="row" data-row-id="b">${item("b", html`<p><button>b</button></p>`)}</div><div data-row-id="a"></div>`,
      root,
    );
    markItems(root, page(["a", "b"]));
    expect(root.querySelector("p[data-hy-block]")!.hasAttribute("data-hy-id")).toBe(false);
    expect(root.querySelector(".row")!.getAttribute("data-hy-id")).toBe("b");
    expect(root.querySelector(".row p")!.hasAttribute("data-hy-id")).toBe(false);
  });

  it("leaves the items of another view alone", () => {
    render(html`<div data-hy-screen="t"><article data-x="a"></article></div>`, root);
    markItems(root, page(["a"]));
    expect(root.querySelector("article")!.hasAttribute("data-hy-id")).toBe(false);
  });
});

/** A lane a lens draws as its own custom element; it renders after the app's update. */
class XLane extends LitElement {
  static override properties = { blocks: { attribute: false } };
  blocks: Block[] = [];
  open: (b: Block) => void = () => {};
  /** When set, each render draws a new element per item, as a renderer that keys its rows by render does. */
  static flip = false;
  private round = 0;
  override createRenderRoot(): HTMLElement {
    return this;
  }
  override render(): unknown {
    const r = XLane.flip ? this.round++ % 2 : 0;
    return this.blocks.map((b) =>
      r ? html`<article class="x-row" tabindex="0" data-x-item=${b.id} @click=${() => this.open(b)}>${b.label}</article>`
        : html`<div class="x-row" tabindex="0" data-x-item=${b.id} @click=${() => this.open(b)}>${b.label}</div>`,
    );
  }
}
customElements.define("x-lane", XLane);

/** A third-party vocabulary: a lens and a block view that never set data-hy-id. */
function vocabulary(): Renderers {
  const r = new Renderers().vocabulary({
    halyardManifest: 1,
    vocabulary: "x",
    lenses: { "board@1": { props: {} } },
    blocks: { "card@1": { props: {} } },
    regions: { "flyout@1": { props: {} } },
  });
  r.block("x.card@1", ok, (it) => html`<div class="x-card" tabindex="0">${it.name ?? ""}</div>`);
  r.region("x.flyout@1", { placement: "overlay", rule: "reset", transient: true });
  r.lens("x.board@1", ok, (it) => {
    const col = (n: TreeNode): unknown => {
      const m = n.markup!;
      const cards = n.children.filter((c) => c.block?.type === "x.card@1").map((c) => html`<div class="x-slot">${it.host.block(c.block!)}</div>`);
      const rows = n.children.filter((c) => c.block && c.block.type !== "x.card@1").map((c) => c.block!);
      const openAction = it.host.blockActions(rows[0]?.id ?? "").find((a) => a.id === "peek");
      return html`<section class="x-col" data-col=${m.id}><h3>${m.label}</h3>${cards}
        <x-lane .blocks=${rows} .open=${(b: Block) => openAction && it.perform(openAction, b.id)}></x-lane></section>`;
    };
    return html`<div class="x-board">${it.root.children.map((n) => (n.markup ? col(n) : nothing))}</div>`;
  });
  return r;
}

const shell: Shell = { halyard: "2.1", title: "T", home: "/board", regions: [{ id: "peek", type: "x.flyout@1" }] };

function boardPage(): Page {
  return {
    halyard: "2.1",
    path: "/board",
    title: "Board",
    position: "1",
    lens: "x.board@1",
    blocks: [
      { id: "c1", type: "x.card@1", label: "Card 1" },
      { id: "r1", type: "halyard.entry@1", label: "Row 1" },
      { id: "r2", type: "halyard.entry@1", label: "Row 2" },
    ],
    markup: [{ id: "col", kind: "halyard.section@1", label: "Column", start: "c1", end: "r2" }],
    actions: [
      { id: "bump", kind: "submit", label: "Bump", scope: { level: "page" } },
      { id: "peek", kind: "open", label: "Peek", scope: { level: "block" }, to: "/item/{id}", region: "peek" },
    ],
  };
}

class FakeServer {
  pages: Record<string, Page> = { "/board": boardPage(), "/item/r1": { halyard: "2.1", path: "/item/r1", title: "Item r1", position: "1", blocks: [] } };
  answer: (s: Submit) => Outcome = () => ({ outcome: "stored" });
  fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const u = new URL(String(input));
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
      case "/h/submit":
        return json(this.answer(JSON.parse(String(init?.body)) as Submit));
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

describe("items a third-party lens draws", () => {
  let server: FakeServer;
  let app: HalyardAppElement;

  beforeEach(async () => {
    server = new FakeServer();
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = vocabulary();
    app.fetch = server.fetch as typeof fetch;
    app.server = "http://localhost/h";
    document.body.append(app);
    await settle(app);
  });

  afterEach(() => {
    XLane.flip = false;
    app.remove();
    vi.restoreAllMocks();
  });

  const screen = (): HTMLElement => app.querySelector<HTMLElement>(".hy-main-area [data-hy-screen]")!;

  it("draws the lens without data-hy-id of its own", () => {
    expect(screen().querySelector(".x-board")).not.toBeNull();
    expect(screen().querySelectorAll(".x-row")).toHaveLength(2);
  });

  it("scrolls to and highlights an outcome's focus", async () => {
    const seen: string[] = [];
    vi.spyOn(HTMLElement.prototype, "scrollIntoView").mockImplementation(function (this: HTMLElement) {
      seen.push(this.getAttribute("data-hy-id") ?? "");
    });
    for (const focus of ["r2", "c1", "col"]) {
      server.answer = () => ({ outcome: "stored", focus });
      const header = app.querySelector(".hy-header")!;
      [...header.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === "Bump")!.click();
      await settle(app);
    }
    expect(seen).toEqual(["r2", "c1", "col"]);
    expect(screen().querySelector('[data-hy-id="r2"]')!.classList.contains("x-row")).toBe(true);
    expect(screen().querySelector('[data-hy-id="c1"]')!.classList.contains("x-card")).toBe(true);
    expect(screen().querySelector('[data-hy-id="col"]')!.classList.contains("x-col")).toBe(true);
  });

  it("moves the keyboard focus through the lens's items", async () => {
    const down = (): void => void document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    const order: string[] = [];
    for (let i = 0; i < 4; i++) {
      down();

      await settle(app);
      order.push((document.activeElement as HTMLElement).getAttribute("data-hy-id") ?? "");
    }
    expect(order).toEqual(["c1", "r1", "r2", "r2"]);
  });

  it("stops arrow keys once per item: at a found block's own focusable element, not at markup without a tab stop", async () => {
    const p = boardPage();
    for (const b of p.blocks) b.type = "x.card@1";
    server.pages["/board"] = p;
    const r = vocabulary();
    r.lens("x.board@1", ok, (it) =>
      html`<div class="x-wrap">${it.root.children.flatMap((n) => n.children).map((c) => html`<div class="x-wrap-row" data-row-id=${c.block!.id}>${it.host.block(c.block!)}</div>`)}</div>`,
    );
    app.renderers = r;
    await settle(app);
    const order: string[] = [];
    for (let i = 0; i < 3; i++) {
      document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
      await settle(app);
      order.push((document.activeElement as HTMLElement).closest("[data-hy-id]")?.getAttribute("data-hy-id") ?? "");
    }
    expect(order).toEqual(["c1", "r1", "r2"]);
  });

  it("tells which items the lens drew itself, and says it is not an error", () => {
    const by = (el: Element): string | undefined => app.inspect(el)["0 selected"]?.render.by;
    expect(by(screen().querySelector(".x-card")!)).toBe("view");
    expect(by(screen().querySelectorAll(".x-row")[1]!)).toBe("lens");
    expect(by(screen().querySelector(".x-col h3")!)).toBe("lens");
    const findings = app.health()[0]!.findings;
    expect(findings.find((f) => f.code === "drawn-by-lens")?.message).toBe("3 items are drawn by the lens itself, not by a registered view. This is normal for a lens and not an error.");
    expect(findings.some((f) => f.code === "not-recorded")).toBe(false);
  });

  it("lets the inspector find the item under an element", () => {
    const card = screen().querySelector(".x-card")!;
    expect(app.inspect(card)["0 selected"]).toMatchObject({ kind: "block", item: { id: "c1" }, tree: { parents: [{ id: "col" }] } });
    expect(app.inspect(screen().querySelectorAll(".x-row")[1]!)["0 selected"]).toMatchObject({ kind: "block", item: { id: "r2" } });
    expect(app.inspect(screen().querySelector(".x-col h3")!)["0 selected"]).toMatchObject({ kind: "markup", item: { id: "col" } });
  });

  it("gives the focus back to the lens's row when a region page it opened closes", async () => {
    XLane.flip = true;
    screen().querySelector<HTMLElement>('.x-row[data-x-item="r1"]')!.click();
    await settle(app);
    expect(app.querySelector('[data-hy-region="peek"]')?.textContent).toContain("Item r1");
    // The lane draws a new element for each item on every render, so the opener element is gone.
    (screen().querySelector("x-lane") as XLane).requestUpdate();
    await settle(app);
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await settle(app);
    expect(app.querySelector('.hy-regions-overlay:not(.hy-leaving) [data-hy-region="peek"]')).toBeNull();
    const active = document.activeElement as HTMLElement;
    expect(active.classList.contains("x-row")).toBe(true);
    expect(active.getAttribute("data-hy-id")).toBe("r1");
  });

  it("keeps core's list stops: rows, not markup headers with actions", async () => {
    const p = boardPage();
    delete p.lens;
    p.actions = [...(p.actions ?? []), { id: "rename", kind: "open", label: "Rename", scope: { level: "markup", target: "col" }, to: "/board" }];
    server.pages["/board"] = p;
    app.renderers = new Renderers();
    await settle(app);
    const order: string[] = [];
    for (let i = 0; i < 4; i++) {
      document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
      await settle(app);
      order.push((document.activeElement as HTMLElement).getAttribute("data-hy-id") ?? "");
    }
    expect(order).toEqual(["c1", "r1", "r2", "r2"]);
  });
});
