import { expect, test, type Locator, type Page } from "@playwright/test";
import type { Submit } from "@sourcehaven/halyard";

import journey from "./move.json" with { type: "json" };

const move = journey.steps[0]!;

async function tabTo(page: Page, target: Locator) {
  await expect(target).toBeVisible();
  for (let n = 0; n < 60; n++) {
    if (await target.evaluate(el => el === document.activeElement)) break;
    await page.keyboard.press("Tab");
  }
  await expect(target).toBeFocused();
  await expect(target).toBeInViewport({ ratio: 1 });
}

async function perform(page: Page, method: "drag" | "keyboard") {
  const submitted: Submit[] = [];
  page.on("request", r => {
    if (new URL(r.url()).pathname === "/halyard/submit") submitted.push(r.postDataJSON());
  });
  await page.goto("/");
  const card = page.locator(`[data-hy-id="${move.subject}"]`);
  const lane = page.locator(`[data-hy-id="${move.target}"]`);
  await expect(card).toContainText("Try magic move");
  await expect(lane).not.toContainText("Try magic move");
  const response = page.waitForResponse(r => new URL(r.url()).pathname === "/halyard/submit");
  if (method === "drag") {
    await card.dragTo(lane, { targetPosition: { x: 30, y: 12 } });
  } else {
    const menu = card.getByLabel("Actions", { exact: true });
    await tabTo(page, menu);
    await page.keyboard.press("Enter");
    const done = card.getByRole("menuitem", { name: "Done", exact: true });
    await tabTo(page, done);
    await page.keyboard.press("Enter");
  }
  expect(await (await response).json()).toMatchObject({ outcome: move.result });
  await expect(lane).toContainText("Try magic move");
  await page.reload();
  await expect(lane).toContainText("Try magic move");
  expect(submitted).toHaveLength(1);
  expect(submitted[0]).toMatchObject({
    path: move.from, action: move.action, subject: move.subject, target: move.target,
  });
  return submitted[0];
}

test("drag and keyboard move the same task and survive reload", async ({ context, page }) => {
  const desktop = await context.newPage();
  const drag = await perform(desktop, "drag");
  await desktop.close();
  await page.route("**/halyard/**", async route => {
    const url = new URL(route.request().url());
    // Forward to the second fixture on loopback.
    url.host = "127.0.0.1:7731";
    await route.continue({ url: url.href });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await perform(page, "keyboard")).toEqual(drag);
});
