import { expect, test } from "@playwright/test";
import { readFileSync, writeFileSync } from "node:fs";
import type { Submit } from "@sourcehaven/halyard";

const fixture = JSON.parse(readFileSync(new URL("../../../spec/client-moves.json", import.meta.url), "utf8"));

test("differential moves", async ({ browser }) => {
  const rows: string[][] = [];
  for (const scenario of fixture.cases) {
    const page = await browser.newPage();
    const sent: Submit[] = [];
    await page.route("**/halyard/**", async route => {
      const request = route.request();
      switch (new URL(request.url()).pathname) {
        case "/halyard/shell": return route.fulfill({ json: { halyard: "2.1", title: "Test", home: fixture.page.path } });
        case "/halyard/page": return route.fulfill({ json: fixture.page });
        case "/halyard/stream": return route.fulfill({ status: 204 });
        case "/halyard/submit":
          sent.push(request.postDataJSON());
          return route.fulfill({ json: scenario.answer });
        default: return route.continue();
      }
    });
    await page.goto("/");
    const card = page.locator(`[data-hy-id="${fixture.step.subject}"]`);
    await expect(card).toContainText("Alpha");
    await card.getByLabel("Actions", { exact: true }).click();
    await card.getByRole("menuitem", { name: "Done", exact: true }).click();
    const detail = page.locator(".hy-refused li").first();
    if (scenario.detail) await expect(detail).toHaveText(scenario.detail);
    const label = scenario.answer.frame?.page.blocks[0].label ?? fixture.page.blocks[0].label;
    const displayed = card.locator(".hy-label");
    await expect(displayed).toHaveText(label);
    const lane = page.locator('[data-hy-id="todo"], [data-hy-id="done"]').filter({ has: card });
    await expect(lane).toHaveAttribute("data-hy-id", scenario.lane);
    expect(sent).toHaveLength(1);
    const s = sent[0]!;
    expect(s).toMatchObject({ ...fixture.step, path: fixture.page.path, position: fixture.page.position });
    rows.push([scenario.name, s.path, s.position, s.action, s.subject ?? "", s.target ?? "",
      (await lane.getAttribute("data-hy-id"))!, await detail.isVisible() ? (await detail.innerText()).trim() : "", (await displayed.innerText()).trim()]);
    await page.close();
  }
  if (process.env.HALYARD_DIFF_DIR)
    writeFileSync(process.env.HALYARD_DIFF_DIR + "/browser.json", JSON.stringify(rows));
});
