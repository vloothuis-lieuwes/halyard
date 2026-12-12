import { afterEach, describe, expect, it, vi } from "vitest";
import type { Page, Shell } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { Renderers } from "../src/index.js";

// Pieces random hostile server text is built from: markup, script URLs,
// controls, line separators and bidi controls.
const atoms = [
  "<script>alert(1)</script>", "<img src=x onerror=alert(1)>", "<a href=javascript:x>", "<svg onload=a>",
  "<style>*{}</style>", "<iframe src=//e>", '"', "'", "<", ">", "&", "&lt;", "javascript:", "//evil.example",
  "/\\evil", "{{x}}", "${x}", "\u0000", "\u001b[2J", "\u0085", "\u009b", "\u2028", "\u202e", "\u2066",
  "\ud800", "a", " ", "/ok", "?q=1", "#f", "\n",
];

function rng(seed: number): () => number {
  let s = seed >>> 0;
  return () => {
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function hostile(r: () => number, n: number): string {
  let out = "";
  const len = Math.floor(r() * (n + 1));
  for (let i = 0; i < len; i++) out += atoms[Math.floor(r() * atoms.length)];
  return out;
}

const types = ["halyard.entry@1", "halyard.text@1", "halyard.field@1", "unknown.type@1"];

function page(r: () => number): Page {
  return {
    halyard: "2.1",
    path: "/p",
    title: hostile(r, 6),
    position: "1",
    blocks: Array.from({ length: 4 }, (_, i) => ({
      id: `b${i}`,
      type: types[Math.floor(r() * types.length)]!,
      label: hostile(r, 6),
      props: { text: hostile(r, 6), markdown: hostile(r, 6), value: hostile(r, 4), key: hostile(r, 2) },
    })),
    actions: [
      { id: "o", kind: "open", label: hostile(r, 4), scope: { level: "page" }, to: hostile(r, 4) },
      { id: "s", kind: "submit", label: hostile(r, 4), scope: { level: "page" }, form: [
        { name: "t", label: hostile(r, 4), type: "longtext", format: "markdown", value: hostile(r, 6) },
        { name: "c", label: hostile(r, 4), type: "choice", choices: [{ value: "x", label: hostile(r, 4) }] },
      ] },
    ],
  } as Page;
}

// The app's own icons (svg.hy-icon) are not server data.
const forbidden = "script, img, iframe, object, embed, style, link, svg:not(.hy-icon), base, meta, form[action]";

async function settle(app: HalyardAppElement): Promise<void> {
  for (let i = 0; i < 10; i++) {
    await new Promise((res) => setTimeout(res, 0));
    await app.updateComplete;
  }
}

describe("properties", () => {
  afterEach(() => {
    document.body.innerHTML = "";
    vi.unstubAllGlobals();
  });

  it("hostile server text never becomes markup, handlers or off-site links", async () => {
    const r = rng(1);
    const shell: Shell = { halyard: "2.1", title: "T", home: "/p" };
    for (let run = 0; run < 150; run++) {
      const p = page(r);
      vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
        const u = new URL(String(input));
        const body = u.pathname === "/h/shell" ? shell : u.pathname === "/h/page" ? p : null;
        return body ? new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } }) : new Response(null, { status: 204 });
      });
      const app = document.createElement("halyard-app") as HalyardAppElement;
      app.routing = "memory";
      app.renderers = new Renderers();
      app.server = "http://127.0.0.1:1/h";
      document.body.append(app);
      await settle(app);
      const ctx = JSON.stringify(p).slice(0, 400);
      expect(app.querySelector(forbidden), ctx).toBeNull();
      for (const el of app.querySelectorAll("*")) {
        for (const a of el.attributes) {
          expect(a.name.startsWith("on"), `${a.name} on ${el.tagName}: ${ctx}`).toBe(false);
          if (a.name === "href" || a.name === "src" || a.name === "action") {
            const u = new URL(a.value, "http://127.0.0.1:1/");
            expect(u.origin, `${a.name}=${a.value}: ${ctx}`).toBe("http://127.0.0.1:1");
          }
        }
      }
      app.remove();
    }
  }, 60000);
});
