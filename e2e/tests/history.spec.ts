import { expect, expectStage, openViewer, page as html, test, toast, type Api } from "../fixtures";
import type { Page } from "@playwright/test";

async function twoVersions(api: Api) {
  const a = await api.create("Plans", html("<h1>Alpha plan</h1>"));
  await api.publish(a.id, html("<h1>Beta plan</h1>"), "Rename the plan");
  return a;
}

const card = (page: Page, n: number) => page.locator(".tl-item").filter({ has: page.locator(".tl-num", { hasText: new RegExp(`^v${n}$`) }) });

test("history shows a diff, opens an old version and restores it", async ({ page, api }) => {
  const a = await twoVersions(api);
  await openViewer(page, a.id, "?panel=history");
  await expectStage(page, "Beta plan");

  await card(page, 2).getByRole("button", { name: "Changes", exact: true }).click();
  const diff = page.getByRole("dialog");
  await expect(diff).toContainText("Changes in v2");
  await expect(diff.locator("tr.del")).toContainText("Alpha plan");
  await expect(diff.locator("tr.add")).toContainText("Beta plan");
  await diff.getByRole("button", { name: "Close" }).click();

  await card(page, 1).locator(".tl-card").click();
  await expect(page).toHaveURL(new RegExp(`/a/${a.id}/v/1$`));
  await expect(page.locator(".stage-banner")).toContainText("Viewing v1");
  await expectStage(page, "Alpha plan");

  await card(page, 1).getByRole("button", { name: "Restore", exact: true }).click();
  const confirm = page.getByRole("dialog");
  await expect(confirm).toContainText("Restore v1?");
  await confirm.getByRole("button", { name: "Restore", exact: true }).click();
  await expect(toast(page, "Restored as v3")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/a/${a.id}$`));
  await expect(page.locator(".vpill")).toHaveText(/^v3/);
  await expectStage(page, "Alpha plan");
  expect(await api.file(a.id, 3)).toContain("Alpha plan");
});

// Regression for #26: going back before the other version's frame loaded showed the stale version.
test("switching back to a version before the other one loads keeps the selected version", async ({ page, api }) => {
  const a = await twoVersions(api);
  await openViewer(page, a.id, "?panel=history");
  await expectStage(page, "Beta plan");

  let release!: () => void;
  const released = new Promise<void>((r) => (release = r));
  let held = false;
  await page.context().route(/\/c\//, async (route) => {
    if (!held && route.request().resourceType() === "document") {
      held = true;
      await released;
    }
    await route.continue().catch(() => {});
  });

  await card(page, 1).locator(".tl-card").click();
  await expect(page.locator(".vpill")).toHaveText(/^v1/);
  await expect.poll(() => held).toBe(true);
  await card(page, 2).locator(".tl-card").click();
  await expect(page).toHaveURL(new RegExp(`/a/${a.id}$`));
  release();

  await expect(page.locator("iframe.stage-frame")).toHaveCount(1);
  await expect(page.locator(".vpill")).toHaveText(/^v2/);
  await expectStage(page, "Beta plan");
  await page.context().unrouteAll({ behavior: "ignoreErrors" });
});
