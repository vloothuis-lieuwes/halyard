import { afterEach, expect, it, vi } from "vitest";
import type { Page } from "@sourcehaven/halyard";
import { HyRelationElement, MAX_RELATION_CHOICES } from "../src/controls.js";

const page = (n: number): Page => ({
  halyard: "2.1", path: "/people", position: "1", title: "People",
  blocks: Array.from({ length: n }, (_, i) => ({ id: "p" + i, label: "Person " + i, type: "halyard.entry@1" })),
});

async function picker(fetchPage: HyRelationElement["fetchPage"]) {
  const el = new HyRelationElement();
  el.source = "/people";
  el.fetchPage = fetchPage;
  document.body.append(el);
  await el.updateComplete;
  const input = el.querySelector("input")!;
  input.focus();
  await Promise.resolve();
  await el.updateComplete;
  const key = async (key: string) => {
    input.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
    await el.updateComplete;
  };
  return { el, input, key };
}

afterEach(() => {
  document.body.replaceChildren();
  vi.useRealTimers();
});

it("pages through all returned choices and announces the active option", async () => {
  const { el, input, key } = await picker(async () => page(107));
  expect(el.querySelectorAll('[role="option"]')).toHaveLength(MAX_RELATION_CHOICES);
  await key("PageDown");
  await key("PageDown");
  expect(el.querySelector('[aria-selected="true"]')?.textContent).toBe("Person 100");
  expect(el.querySelector('[aria-selected="true"]')?.id).toBe(input.getAttribute("aria-activedescendant"));
  await key("ArrowUp");
  expect(el.querySelector('[aria-selected="true"]')?.getAttribute("aria-posinset")).toBe("100");
  await key("Enter");
  expect(el.value).toBe("p99");
  expect(input.hasAttribute("aria-activedescendant")).toBe(false);
  expect(input.value).toBe("Person 99");
});

it("keeps creation reachable past the last full page", async () => {
  const { el, key } = await picker(async () => page(MAX_RELATION_CHOICES));
  el.create = [{ label: "New", to: "/person/new" }];
  await el.updateComplete;
  const create = vi.fn();
  el.addEventListener("hy-create", create);
  el.querySelector<HTMLButtonElement>(".hy-relation-pages button:last-child")!.click();
  await el.updateComplete;
  await key("Enter");
  expect(create).toHaveBeenCalledOnce();
  expect(el.value).toBe("");
});

it("ignores an earlier search during debounce and a late response after blur", async () => {
  vi.useFakeTimers();
  let first!: (page: Page) => void;
  let last!: (page: Page) => void;
  const { el, input } = await picker((path) => new Promise<Page>((resolve) => {
    if (path === "/people") first = resolve;
    else last = resolve;
  }));
  input.value = "Ada";
  input.dispatchEvent(new Event("input"));
  first(page(2));
  await vi.advanceTimersByTimeAsync(50);
  expect(el.querySelector("li")).toBeNull();
  await vi.advanceTimersByTimeAsync(200);
  input.blur();
  last(page(1));
  await vi.advanceTimersByTimeAsync(0);
  expect(input.getAttribute("aria-expanded")).toBe("false");
  expect(el.querySelector("li")).toBeNull();
});
