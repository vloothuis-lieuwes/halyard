import { afterEach, describe, expect, it, vi } from "vitest";
import type { Page, Shell } from "@sourcehaven/halyard";
import "../src/app.js";
import type { HalyardAppElement } from "../src/app.js";
import { formatRaw, localeOf, msg, Renderers, setLocale } from "../src/index.js";

afterEach(() => setLocale(localeOf(null)));

describe("client texts", () => {
  it("uses Dutch for an nl shell", () => {
    setLocale(localeOf({ lang: "nl" }));
    expect(msg("cancel")).toBe("Annuleren");
    expect(msg("pageGone")).toBe("Geen pagina gevonden.");
    expect(msg("fillThisIn")).toBe("Vul dit in.");
    expect(msg("chosen", 3)).toBe("3 gekozen");
  });

  it("reads en-GB as en and an unknown language as en", () => {
    expect(localeOf({ lang: "en-GB" }).lang).toBe("en");
    expect(localeOf({ lang: "nl-BE" }).lang).toBe("nl");
    setLocale(localeOf({ lang: "xx" }));
    expect(msg("cancel")).toBe("Cancel");
    setLocale(localeOf({ lang: "%%" }));
    expect(msg("cancel")).toBe("Cancel");
  });

  it("formats an instant in the shell's time zone", () => {
    setLocale(localeOf({ lang: "en-GB", timeZone: "Asia/Tokyo" }));
    expect(formatRaw("instant", "2026-12-03T14:00:00Z")).toContain("23:00");
    setLocale(localeOf({ lang: "en-GB", timeZone: "America/New_York" }));
    expect(formatRaw("instant", "2026-12-03T14:00:00Z")).toContain("09:00");
  });

  it("falls back to the device's zone for a bad time zone", () => {
    const l = localeOf({ lang: "en-GB", timeZone: "Not/AZone" });
    expect(l.timeZone).toBeUndefined();
    setLocale(l);
    const device = new Intl.DateTimeFormat("en-GB", { dateStyle: "medium", timeStyle: "short" }).format(new Date("2026-12-03T14:00:00Z"));
    expect(formatRaw("instant", "2026-12-03T14:00:00Z")).toBe(device);
  });

  it("formats numbers, money and dates by lang and never shifts a date", () => {
    setLocale(localeOf({ lang: "nl", timeZone: "Pacific/Kiritimati" }));
    expect(formatRaw("number", "1234.5")).toBe("1.234,5");
    expect(formatRaw("money", "12.50", "EUR")).toContain("12,50");
    expect(formatRaw("date", "2026-12-03")).toContain("3");
    expect(formatRaw("date", "2026-12-03")).toContain("2026");
    expect(formatRaw("number", "bad")).toBeNull();
  });
});

describe("<halyard-app> with an nl shell", () => {
  it("writes its own texts in Dutch and sets lang", async () => {
    const shell: Shell = { halyard: "2.1", title: "Taken", lang: "nl", timeZone: "Europe/Amsterdam", home: "/e", nav: [] };
    const page: Page = { halyard: "2.1", path: "/e", title: "E", position: "1", blocks: [] };
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const u = new URL(String(input));
      const json = (v: unknown): Response => new Response(JSON.stringify(v), { headers: { "Content-Type": "application/json" } });
      if (u.pathname === "/h/shell") return json(shell);
      if (u.pathname === "/h/page") return json(page);
      return new Response(null, { status: 204 });
    });
    const app = document.createElement("halyard-app") as HalyardAppElement;
    app.routing = "memory";
    app.renderers = new Renderers();
    app.server = "http://127.0.0.1:1/h";
    document.body.append(app);
    for (let i = 0; i < 20; i++) {
      await new Promise((r) => setTimeout(r, 0));
      await app.updateComplete;
    }
    expect(app.getAttribute("lang")).toBe("nl");
    expect(app.textContent).toContain("Leeg.");
    app.remove();
    vi.unstubAllGlobals();
  });
});
