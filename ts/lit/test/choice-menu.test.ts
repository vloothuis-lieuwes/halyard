import { render } from "lit";
import { expect, it, vi } from "vitest";
import { choiceMenu } from "../src/choice-menu.js";

it("marks the current choice, renders every swatch and reports new picks once", () => {
  const host = document.createElement("div");
  const set = vi.fn();
  render(choiceMenu("id", "status", "Status", [
    { label: "Todo", value: "todo", color: "blue" },
    { label: "Done", value: "done", color: "green" },
  ], "todo", set), host);
  const trigger = host.querySelector("button")!;
  const menu = host.querySelector<HTMLElement>('[role="menu"]')!;
  menu.hidePopover = vi.fn();
  const options = menu.querySelectorAll("button");
  expect(options[0]!.getAttribute("aria-checked")).toBe("true");
  expect(options[1]!.querySelector(".hy-choice-dot")!.getAttribute("style")).toContain("--green-fg");
  options[0]!.click();
  expect(set).not.toHaveBeenCalled();
  options[1]!.click();
  expect(set).toHaveBeenCalledExactlyOnceWith("done", trigger);
});
