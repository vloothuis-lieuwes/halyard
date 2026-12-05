import { afterEach, describe, expect, it, vi } from "vitest";
import type { Page, Shell } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers } from "../src/index.js";

const shell: Shell = { halyard: "2.1", title: "Test", home: "/list", nav: [{ label: "List", path: "/list" }] };

const list: Page = {
  halyard: "2.1",
  path: "/list",
  title: "List",
  position: "1",
  blocks: [{ id: "a", type: "entry@1", label: "A" }],
  actions: [{ id: "open", kind: "open", label: "Open", to: "/item/{id}", prefetch: true, scope: { level: "block" } }],
};

const item: Page = {
  halyard: "2.1",
  path: "/item/a",
  title: "Item A",
  position: "1",
  blocks: [{ id: "a", type: "entry@1", label: "Held block" }],
  actions: [{ id: "done", kind: "submit", label: "Done", scope: { level: "page" } }],
};

describe("<halyard-app> prefetch", () => {
  let app: HalyardAppElement;
  afterEach(() => {
    app.remove();
    vi.unstubAllGlobals();
  });

  const settle = async (): Promise<void> => {
    for (let i = 0; i < 20; i++) {
      await new Promise((r) => setTimeout(r, 0));
      await app.updateComplete;
    }
  };

  it("prefetches on a press, shows the held page without actions, then the fetched one", async () => {
    const urls: string[] = [];
    let answer: (() => void) | null = null;
    let fail = true;
    const json = (v: unknown, status = 200): Response => new Response(JSON.stringify(v), { status });
    vi.stubGlobal("fetch", async (input: RequestInfo | URL): Promise<Response> => {
      const u = new URL(String(input));
      if (u.pathname === "/h/shell") return json(shell);
      if (u.pathname === "/h/stream") return new Response(null, { status: 204 });
      if (u.searchParams.get("path") === "/list") return json(list);
      urls.push(u.search);
      if (u.searchParams.has("prefetch")) return json(item);
      await new Promise<void>((r) => (answer = r));
      return fail ? json({ code: "unavailable" }, 500) : json({ ...item, title: "Fresh" });
    });
    app = document.createElement("halyard-app");
    app.routing = "memory";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    await settle();
    expect(urls).toEqual([]);
    const row = app.querySelector<HTMLElement>("li.hy-row")!;
    row.dispatchEvent(new Event("pointerdown"));
    await settle();
    expect(urls).toHaveLength(1);
    expect(urls[0]).toContain("prefetch=1");
    row.click();
    await settle();
    expect(app.textContent).toContain("Held block");
    expect(app.querySelector(".hy-page")!.hasAttribute("inert")).toBe(true);
    expect(app.querySelector(".hy-header .hy-menu")).toBeNull();
    answer!();
    await settle();
    expect(app.querySelector(".hy-stale")).not.toBeNull();
    fail = false;
    app.querySelector<HTMLButtonElement>(".hy-stale button")!.click();
    await settle();
    answer!();
    await settle();
    expect(app.querySelector(".hy-stale")).toBeNull();
    expect(app.querySelector(".hy-title")!.textContent).toContain("Fresh");
    expect(app.querySelector(".hy-page")!.hasAttribute("inert")).toBe(false);
    expect(app.querySelector(".hy-header .hy-menu")).not.toBeNull();
  });
});
