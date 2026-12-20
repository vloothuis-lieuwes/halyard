import { expect, it, vi } from "vitest";
import { openModal } from "../src/modal.js";

it("enables light dismissal in browsers with native backdrop support", () => {
  const dialog = document.createElement("dialog");
  Object.defineProperty(dialog, "closedBy", { value: "auto" });
  document.body.append(dialog);
  openModal(dialog);
  expect(dialog.getAttribute("closedby")).toBe("any");
  dialog.remove();
});

it("uses cancel for backdrop clicks in older webviews, excluding padding and drags", () => {
  const dialog = document.createElement("dialog");
  document.body.append(dialog);
  dialog.getBoundingClientRect = () => new DOMRect(10, 10, 100, 100);
  const cancel = vi.fn((e: Event) => e.preventDefault());
  dialog.addEventListener("cancel", cancel);
  openModal(dialog);
  const click = (start: number, end: number) => {
    dialog.dispatchEvent(new PointerEvent("pointerdown", { clientX: start, clientY: 15 }));
    dialog.dispatchEvent(new MouseEvent("click", { clientX: end, clientY: 15 }));
  };
  click(15, 15);
  click(15, 5);
  click(5, 15);
  expect(cancel).not.toHaveBeenCalled();
  click(5, 5);
  expect(cancel).toHaveBeenCalledOnce();
  expect(dialog.open).toBe(true);
  dialog.remove();
});
