import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Page } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { deckLens, deckOptions, Renderers } from "../src/index.js";

const entry = (id: string) => ({ id, type: "halyard.entry@1", label: id });

const deck = (): Page => ({
  halyard: "2.1",
  path: "/deck",
  title: "Deck",
  position: "1",
  lens: "t.deck@1",
  blocks: [entry("a"), entry("b"), entry("c")],
  markup: [
    { id: "layout", kind: "halyard.section@1", start: "a", end: "b" },
    { id: "one", kind: "halyard.section@1", label: "One", parent: "layout", start: "a", end: "a" },
  ],
  actions: [
    { id: "go", kind: "submit", label: "Go", scope: { level: "page" } },
    { id: "away", kind: "open", label: "Away", scope: { level: "page" }, to: "/other" },
  ],
});

let pages: Record<string, Page>;
let app: HalyardAppElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await app.updateComplete;
  }
}

const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status, headers: { "Content-Type": "application/json" } });

const q = <T extends Element = HTMLButtonElement>(s: string): T | null => app.querySelector<T>(s);
const count = (): string => q<HTMLElement>(".hy-deck-bar [role=status]")!.textContent!.trim();
async function press(key: string, target: Element = document.body): Promise<void> {
  target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
  await settle();
}
async function click(s: string): Promise<void> {
  q(s)!.click();
  await settle();
}

describe("deck lens", () => {
  let focus: string;

  beforeEach(async () => {
    pages = { "/deck": deck(), "/other": { halyard: "2.1", path: "/other", title: "Other", position: "1", blocks: [] } };
    focus = "";
    vi.stubGlobal("fetch", async (input: RequestInfo | URL): Promise<Response> => {
      const u = new URL(String(input));
      if (u.pathname === "/h/shell") return json({ halyard: "2.1", title: "T", home: "/deck", search: "/search", nav: [{ label: "Other", path: "/other" }] });
      if (u.pathname === "/h/page") return json(pages[u.searchParams.get("path")!]);
      if (u.pathname === "/h/submit") return json(focus ? { outcome: "stored", focus } : { outcome: "refused", refused: [{ code: "invalid", detail: "No." }] });
      return new Response(null, { status: 204 });
    });
    if (!HTMLDialogElement.prototype.showModal) {
      HTMLDialogElement.prototype.showModal = function (this: HTMLDialogElement) {
        this.setAttribute("open", "");
      };
    }
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers()
      .vocabulary({ halyardManifest: 1, vocabulary: "t", lenses: { "deck@1": { props: {} } } })
      .lens("t.deck@1", () => ({ ok: true, value: {}, problems: [] }), deckLens, deckOptions);
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle();
  });

  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
  });

  it("steps through sections and loose blocks, looking through layout", async () => {
    expect(count()).toBe("1 of 3");
    expect(q("[data-hy-id=one]")).not.toBeNull();
    await press("ArrowRight");
    expect(count()).toBe("2 of 3");
    expect(q("[data-hy-id=b]")).not.toBeNull();
    await press("PageDown", q("[data-hy-step='-1']")!);
    expect(count()).toBe("2 of 3");
    await press("ArrowLeft");
    expect(count()).toBe("1 of 3");
  });

  it("presents only on request, and stops on Escape after dialogs", async () => {
    expect(q(".hy-deck-exit")).toBeNull();
    await click(".hy-present");
    expect(q(".hy-presenting")).not.toBeNull();
    expect(q<HTMLElement>(".hy-sidebar")!.hasAttribute("inert")).toBe(true);
    expect(q<HTMLElement>(".hy-header")!.hasAttribute("inert")).toBe(true);
    expect(q<HTMLElement>(".hy-sidebar-resize")!.hasAttribute("inert")).toBe(true);
    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }));
    await settle();
    expect(q(".hy-palette")).toBeNull();
    const dialog = document.createElement("dialog");
    dialog.setAttribute("open", "");
    app.append(dialog);
    await press("Escape");
    expect(q(".hy-presenting")).not.toBeNull();
    dialog.remove();
    await press("Escape");
    expect(q(".hy-presenting")).toBeNull();
    await click(".hy-present");
    await click(".hy-deck-exit");
    expect(q(".hy-presenting")).toBeNull();
  });

  it("shows refusals, and follows a focus to its step", async () => {
    await click(".hy-present");
    await click(".hy-deck-actions button");
    expect(q<HTMLElement>(".hy-deck .hy-refused")!.textContent).toContain("No.");
    focus = "c";
    await click(".hy-deck-actions button");
    expect(count()).toBe("3 of 3");
    expect(q(".hy-presenting")).not.toBeNull();
  });

  it("stops on leaving the page and keeps the step", async () => {
    await press("ArrowRight");
    await click(".hy-present");
    app.querySelectorAll<HTMLElement>(".hy-deck-actions button")[1]!.click();
    await settle();
    expect(q(".hy-deck-exit")).toBeNull();
    await click(".hy-back");
    expect(count()).toBe("2 of 3");
    expect(q(".hy-presenting")).toBeNull();
  });

  it("stops presenting when the page goes away", async () => {
    await click(".hy-present");
    delete pages["/deck"];
    app.retry();
    await settle();
    expect(q(".hy-presenting")).toBeNull();
    expect(q<HTMLElement>(".hy-sidebar")!.hasAttribute("inert")).toBe(false);
  });

  it("draws a page without steps without the lens", async () => {
    pages["/deck"] = { ...deck(), blocks: [], markup: [] };
    app.retry();
    await settle();
    expect(q(".hy-deck")).toBeNull();
    expect(q(".hy-header .hy-menu-item")).not.toBeNull();
  });
});
