import { expect, test, type Locator } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import type { Submit } from "@sourcehaven/halyard";

type Move = { from: string; action: string; subject: string; target: string; result: string };
const lanes = new Map([["lane:todo", "To do"], ["lane:doing", "Doing"], ["lane:done", "Done"]]);

// Check clipping by ancestors as well as the viewport. An opaque overlay
// can block a visible control, so also hit-test its center.
async function reachable(control: Locator) {
  await control.scrollIntoViewIfNeeded();
  await expect(control).toBeVisible();
  await expect(control).toBeInViewport({ ratio: 0.99 });
  await expect.poll(() => control.evaluate(el => {
    const rect = el.getBoundingClientRect();
    const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
    return hit !== null && el.contains(hit);
  })).toBe(true);
}

for (const method of ["keyboard", "drag"] as const) {
  test(`generated board moves survive ${method} and reload`, async ({ page }, info) => {
    test.setTimeout(120000);
    const path = info.outputPath("moves.json");
    execFileSync("go", ["test", "-count=1", "-run", "^TestBrowserJourney$", "./cmd/halyard-demo"], {
      cwd: fileURLToPath(new URL("../../../go/", import.meta.url)),
      env: { ...process.env, HALYARD_BROWSER_TRACE: path },
    });
    await info.attach("moves", { path, contentType: "application/json" });
    const { steps }: { steps: Move[] } = JSON.parse(readFileSync(path, "utf8"));
    expect(steps).toHaveLength(8);
    const sent: Submit[] = [];
    const errors: string[] = [];
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/halyard/**", async route => {
      const req = route.request();
      const url = new URL(req.url());
      if (url.pathname === "/halyard/submit") sent.push(req.postDataJSON());
      url.host = method === "drag" ? "127.0.0.1:7733" : "127.0.0.1:7732";
      await route.continue({ url: url.href });
    });
    await page.goto("/");
    const expected = new Map<string, string>();
    const byID = (id: string) => page.locator(`[data-hy-id="${id}"]`);
    for (const [i, step] of steps.entries()) {
      await test.step(`${i + 1}: ${step.subject} to ${step.target}`, async () => {
        const width = method === "drag" ? 1280 : [390, 768, 1280, 360][i % 4]!;
        await page.setViewportSize({ width, height: 800 });
        const card = byID(step.subject);
        const response = page.waitForResponse(r => new URL(r.url()).pathname === "/halyard/submit");
        if (method === "drag") {
          await card.dragTo(byID(step.target), { targetPosition: { x: 30, y: 12 } });
        } else {
          const button = card.getByLabel("Actions", { exact: true });
          await reachable(button);
          await button.focus();
          await expect(button).toBeFocused();
          await page.keyboard.press("Enter");
          const item = card.getByRole("menuitem", { name: lanes.get(step.target)!, exact: true });
          await reachable(item);
          for (let n = 0; n < 12 && !(await item.evaluate(el => el === document.activeElement)); n++)
            await page.keyboard.press("Tab");
          await expect(item).toBeFocused();
          await page.keyboard.press("Enter");
          await expect(item).toBeHidden();
        }
        expect(await (await response).json()).toMatchObject({ outcome: step.result });
        expect(sent).toHaveLength(i + 1);
        expect(sent[i]).toMatchObject({ path: step.from, action: step.action, subject: step.subject, target: step.target });
        expected.set(step.subject, step.target);
        await expect(byID(step.target).locator(card)).toHaveCount(1);
        await expect(card).toHaveCount(1);
        await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
      });
    }
    await page.reload();
    for (const [id, lane] of expected) await expect(byID(lane).locator(byID(id))).toHaveCount(1);
    expect(sent).toHaveLength(steps.length);
    expect(errors).toEqual([]);
  });
}

test("task draft survives resize and dismissal restores keyboard focus", async ({ page }) => {
  await page.goto("/");
  const add = page.getByRole("button", { name: "Add task", exact: true }).first();
  await reachable(add);
  await add.focus();
  await page.keyboard.press("Enter");
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  const field = dialog.getByRole("textbox", { name: /Title/ });
  await field.fill("Résumé 🧪 — مرحبا");
  for (const width of [360, 960, 390]) {
    await page.setViewportSize({ width, height: 720 });
    await reachable(field);
    await expect(field).toBeFocused();
    await expect(field).toHaveValue("Résumé 🧪 — مرحبا");
    await expect.poll(() => dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  }
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(add).toBeFocused();
});

test("generated task forms submit the recorded values and survive reload", async ({ page }, info) => {
  const path = info.outputPath("forms.json");
  execFileSync("go", ["test", "-count=1", "-run", "^TestBrowserForms$", "./cmd/halyard-demo"], {
    cwd: fileURLToPath(new URL("../../../go/", import.meta.url)),
    env: { ...process.env, HALYARD_FORM_TRACE: path },
  });
  await info.attach("forms", { path, contentType: "application/json" });
  type Add = { from: string; action: string; subject: string; focus: string; result: string;
    values: { title: string; priority: string; due: string } };
  const { steps }: { steps: Add[] } = JSON.parse(readFileSync(path, "utf8"));
  const writes = steps.filter(s => s.action === "add");
  expect(writes).toHaveLength(3);
  const sent: Submit[] = [];
  await page.route("**/halyard/**", async route => {
    const req = route.request();
    const url = new URL(req.url());
    if (url.pathname === "/halyard/submit") sent.push(req.postDataJSON());
    url.host = "127.0.0.1:7734";
    await route.continue({ url: url.href });
  });
  await page.goto("/");
  for (const [i, step] of writes.entries()) {
    await page.setViewportSize({ width: i === 1 ? 390 : 1100, height: 800 });
    await page.getByRole("button", { name: "Add task", exact: true }).first().click();
    const dialog = page.getByRole("dialog");
    const title = dialog.getByRole("textbox", { name: /Title/ });
    await expect(title).toHaveValue("");
    await title.fill(step.values.title);
    await dialog.locator("select").selectOption(step.values.priority);
    await dialog.locator('input[type="date"]').fill(step.values.due);
    const reply = page.waitForResponse(r => new URL(r.url()).pathname === "/halyard/submit");
    await dialog.getByLabel("Actions", { exact: true }).click();
    await dialog.getByRole("menuitem", { name: "Add task", exact: true }).click();
    expect(await (await reply).json()).toMatchObject({ outcome: step.result, focus: step.focus });
    expect(sent[i]).toMatchObject({ path: step.from, action: step.action, subject: step.subject, values: step.values });
    await expect(dialog).toBeHidden();
  }
  await page.reload();
  for (const step of writes) {
    await expect(page.locator(`[data-hy-id="${step.focus}"]`)).toContainText(step.values.title);
  }
  expect(sent).toHaveLength(writes.length);
});
