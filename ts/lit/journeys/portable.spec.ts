import { expect, test } from "@playwright/test";
import { readFileSync } from "node:fs";
import type { Journey, Submit } from "@sourcehaven/halyard";

test("portable journey through keyboard and accessible form controls", async ({ page }) => {
  const j: Journey = JSON.parse(readFileSync(process.env.HALYARD_JOURNEY ??
    new URL("../../../spec/client-journey.json", import.meta.url), "utf8"));
  let board = j.events[0]!.before;
  let form = j.events[0]!.after;
  const sent: Submit[] = [];
  await page.route("**/halyard/**", async route => {
    const req = route.request();
    const url = new URL(req.url());
    switch (url.pathname) {
      case "/halyard/shell": return route.fulfill({ json: { halyard: "2.1", title: "Test", home: j.start } });
      case "/halyard/page": {
        const path = url.searchParams.get("path");
        if (path === form.path || path === board.path)
          return route.fulfill({ json: path === form.path ? form : board });
        return route.fulfill({ status: 404 });
      }
      case "/halyard/stream": return route.fulfill({ status: 204 });
      case "/halyard/submit": {
        const event = j.events[2 * sent.length + 1]!;
        sent.push(req.postDataJSON());
        board = event.after;
        return route.fulfill({ json: event.outcome });
      }
      default: return route.continue();
    }
  });
  await page.goto("/");
  for (const e of j.events) {
    const dialog = page.getByRole("dialog");
    if (e.step.action === "new") {
      form = e.after;
      const add = page.getByRole("button", { name: "Add task", exact: true }).first();
      await add.focus();
      await page.keyboard.press("Enter");
      await expect(dialog).toBeVisible();
    } else {
      const field = dialog.getByRole("textbox", { name: /Title/ });
      const title = String(e.step.values!.title);
      await field.fill(title);
      await expect(field).toBeFocused();
      await field.press("Enter");
      await expect(dialog).toBeHidden();
      expect(sent.at(-1)).toEqual(e.submit);
      await expect(page.locator(`[data-hy-id="${e.step.focus}"]`)).toContainText(title);
    }
  }
  expect(sent).toHaveLength(2);
});
