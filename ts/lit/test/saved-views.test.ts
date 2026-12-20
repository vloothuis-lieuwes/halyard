import { afterEach, expect, it, vi } from "vitest";
import { SavedViews } from "../src/saved-views.js";

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

it("stores query variants by server and route, replacing duplicate names", () => {
  const view = new SavedViews("/api", "/work?sort=name", new Set(["sort", "q"]));
  expect(view.update(" Sorted ")).toBe(true);
  const filtered = new SavedViews("/api", "/work?q=test&sort=due", new Set(["sort", "q"]));
  expect(filtered.update("Sorted")).toBe(true);
  expect(view.list()).toEqual([{ name: "Sorted", path: filtered.path }]);
  expect(new SavedViews("/other", "/work", new Set(["sort", "q"])).list()).toEqual([]);
  expect(new SavedViews("/api", "/another", new Set(["sort", "q"])).list()).toEqual([]);
  expect(view.update("Sorted", true)).toBe(true);
  expect(view.list()).toEqual([]);
});

it("ignores malformed and unrelated destinations and handles blocked storage", () => {
  const view = new SavedViews("/api", "/work", new Set(["sort", "q"]));
  view.update("Valid");
  localStorage.setItem(localStorage.key(0)!, JSON.stringify([null, { name: "Other", path: "/admin" }]));
  expect(view.list()).toEqual([]);
  vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => { throw new Error("quota"); } });
  expect(view.update("New")).toBe(false);
});

it("saves only offered query fields and keeps the current context", () => {
  const view = new SavedViews("/api", "/work?world=old&q=red&q=green", new Set(["q"]));
  view.update("Colours");
  expect(localStorage.getItem(localStorage.key(0)!)).not.toContain("old");
  const next = new SavedViews("/api", "/work?world=new", new Set(["q"]));
  expect(next.list()[0]?.path).toBe("/work?world=new&q=red&q=green");
});
