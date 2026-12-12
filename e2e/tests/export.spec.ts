import fs from "node:fs";
import { expect, expectStage, openViewer, page as html, test } from "../fixtures";

test("the viewer menu downloads the page as a PNG and prints it as a PDF", async ({ page, api }) => {
  const a = await api.create("Export check", html('<h1 style="margin:0">Quarterly numbers</h1><div style="height:2400px"></div><p>Bottom line</p>'));
  await openViewer(page, a.id);
  await expectStage(page, "Quarterly numbers");

  // The PNG is rendered and downloaded inside the sandboxed page, at 2x and full height.
  await page.getByRole("button", { name: "More" }).click();
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Download as PNG" }).click()]);
  expect(download.suggestedFilename()).toBe("export-check.png");
  const png = fs.readFileSync(await download.path());
  expect(png.subarray(1, 4).toString()).toBe("PNG");
  const width = png.readUInt32BE(16);
  const height = png.readUInt32BE(20);
  expect(width).toBeGreaterThan(2000);
  expect(height).toBeGreaterThan(2 * 2400);
  await expect(page.locator(".export-pill")).toHaveCount(0);

  // The page prints itself, titled after the artifact so Save as PDF proposes its name.
  const frame = page.frames().find((f) => f.url().includes("/c/"))!;
  await frame.evaluate(() => {
    window.print = () => {
      document.body.dataset.printedAs = document.title;
    };
  });
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: "Download as PDF…" }).click();
  await expect.poll(() => frame.evaluate(() => document.body.dataset.printedAs)).toBe("Export check");
  expect(await frame.evaluate(() => document.title)).toBe("e2e");
  await expect(page).toHaveTitle(/^Export check · /);
});
