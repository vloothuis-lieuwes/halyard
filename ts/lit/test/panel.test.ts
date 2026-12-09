import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "lit";
import type { Inspection } from "../src/inspect.js";
import { panelView, type PanelHandlers } from "../src/panel.js";
import { inspectOverlay } from "../src/overlay.js";

const evil = '<img src=x onerror="alert(1)">';

function inspection(): Inspection {
  return {
    "0 selected": {
      kind: "block",
      id: "a",
      type: "acme.card@1",
      label: evil,
      render: { by: "unsupported", why: "props do not decode", problems: [{ path: "title", code: "missing" }] },
      props: [{ key: "due", type: "string", value: "2026-12-03" }],
      fields: [{ prop: "fields", field: "cost", label: "Cost", value: "€ 12.50", kind: "money", raw: "12.50", currency: "EUR" }],
      decor: [{ name: "x.glow@1", drawn: false, why: "not drawn by this client" }],
      tree: {
        parents: [
          { id: "s", kind: "markup", type: "halyard.section@1", label: "S" },
          { id: "g", kind: "markup", type: "acme.grid@1", layout: true },
        ],
        index: 1,
        siblings: 3,
        children: [],
      },
      actions: [
        { id: "del", label: "Delete", kind: "submit", level: "block", offered: true, weight: "danger", confirm: "Sure?" },
        { id: "set", label: "Set", kind: "submit", level: "field", field: "cost", offered: false, why: "class c does not edit cost" },
      ],
      class: { id: "c", actions: ["del"] },
      v: { cost: "7" },
      item: { id: "a", type: "acme.card@1", label: evil },
    },
    "1 page": {
      title: "List",
      path: "/list",
      position: "p1",
      screen: "k",
      lens: "acme.board@1",
      lensDrawn: false,
      facts: [{ label: "Status", value: "Open", tone: "waiting", kind: "", raw: "", currency: "", action: "" }],
      problems: [{ source: "refused", code: "stale", subject: "a" }],
    },
    "2 outline": "- ! acme.card@1: x\n",
    "4 json": { halyard: "2.1", path: "/list", title: "List", position: "p1", blocks: [] },
  };
}

function handlers(over: Partial<PanelHandlers> = {}): PanelHandlers {
  return { has: () => true, pick: vi.fn(), close: vi.fn(), copy: vi.fn(async () => true), ...over };
}

describe("panelView", () => {
  it("draws the item in Halyard's terms, with page text as text only", () => {
    const host = document.createElement("div");
    render(panelView(inspection(), handlers()), host);
    const text = host.textContent!.replace(/\s+/g, " ");
    expect(host.querySelector("img")).toBeNull();
    expect(text).toContain(evil);
    expect(text).toContain("unsupported: props do not decode");
    expect(text).toContain("title missing");
    expect(text).toContain("acme.card@1");
    expect(text).toContain("12.50");
    expect(text).toContain("EUR");
    expect(text).toContain("not drawn by this client");
    expect(text).toContain("child 2 of 3");
    expect(text).toContain("class c does not edit cost");
    expect(text).toContain("confirm: Sure?");
    expect(text).toContain("outline instead");
    expect(text).toContain("refused");
    expect(host.querySelectorAll("tr.offered")).toHaveLength(1);
    expect(host.querySelectorAll("tr.not-offered")).toHaveLength(1);
    // Raw JSON stays behind a closed disclosure.
    const json = [...host.querySelectorAll("details")].find((d) => d.querySelector("summary")!.textContent === "JSON")!;
    expect(json.open).toBe(false);
    expect(json.querySelector("pre")!.textContent).toContain('"kind": "block"');
    expect(json.querySelector("pre")!.textContent).not.toContain('"4 json"');
  });

  it("picks a parent and leaves an item that is not drawn as text", () => {
    const pick = vi.fn();
    const host = document.createElement("div");
    render(panelView(inspection(), handlers({ pick, has: (id) => id === "s" })), host);
    const crumbs = host.querySelector(".crumbs")!;
    const buttons = crumbs.querySelectorAll("button");
    expect(buttons).toHaveLength(1);
    buttons[0]!.click();
    expect(pick).toHaveBeenCalledWith("s");
    expect(crumbs.textContent).toContain("g");
  });

  it("copies the inspection without the page", async () => {
    const copy = vi.fn(async (_text: string) => true);
    const host = document.createElement("div");
    render(panelView(inspection(), handlers({ copy })), host);
    [...host.querySelectorAll("button")].find((b) => b.textContent === "Copy JSON")!.click();
    await Promise.resolve();
    const text = copy.mock.calls[0]![0];
    expect(JSON.parse(text)["0 selected"].id).toBe("a");
    expect(text).not.toContain('"4 json"');
  });
});

describe("hy-inspect-overlay panel", () => {
  afterEach(() => document.querySelector("hy-inspect-overlay")?.remove());

  it("opens as a dialog, takes focus and closes on Escape", () => {
    const ov = inspectOverlay();
    const before = document.createElement("button");
    document.body.append(before);
    before.focus();
    (ov as unknown as { show(i: Inspection): void }).show(inspection());
    const root = ov.shadowRoot!;
    const dialog = root.querySelector('[role="dialog"]')!;
    expect(dialog.getAttribute("aria-label")).toBe("Halyard inspection");
    expect(root.activeElement?.textContent).toBe("Close");
    dialog.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, composed: true }));
    expect(root.querySelector('[role="dialog"]')).toBeNull();
    expect(document.activeElement).toBe(before);
    before.remove();
  });
});
