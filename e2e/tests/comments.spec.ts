import { expect, openViewer, page as html, stage, test } from "../fixtures";

test("a comment pinned to an element highlights it, takes replies and resolves", async ({ page, api }) => {
  const a = await api.create("Pricing page", html('<h1>Plans</h1><p id="price">Pro costs 42 euros</p>'));
  await openViewer(page, a.id);

  await page.getByRole("button", { name: "Comments", exact: true }).click();
  await page.getByRole("button", { name: "Pin to element" }).click();
  await expect(page.locator(".stage-hint")).toContainText("Click anything on the page");
  await (await stage(page)).locator("#price").click();
  await expect(page.locator(".anchor-chip")).toContainText("Pro costs 42 euros");

  await page.getByPlaceholder("Add a comment…").fill("Should be 43");
  await page.locator(".composer:not(.compact)").getByRole("button", { name: "Send" }).click();
  const thread = page.locator("article.thread").filter({ hasText: "Should be 43" });
  await expect(thread.locator(".comment-anchor")).toContainText("Pro costs 42 euros");
  await expect(page.locator(".vtool-count")).toHaveText("1");
  const [saved] = await api.comments(a.id);
  expect(saved.anchor?.selector).toBe("#price");

  await thread.locator(".comment-anchor").click();
  await expect((await stage(page)).locator("[data-vitrine-overlay]")).toBeVisible();

  await thread.getByRole("button", { name: "Reply" }).click();
  await thread.getByPlaceholder("Reply…").fill("Fixed in the next version");
  await thread.getByRole("button", { name: "Send" }).click();
  await expect(thread.locator(".replies")).toContainText("Fixed in the next version");

  await thread.getByRole("button", { name: "Resolve" }).click();
  await expect(thread).toHaveCount(0);
  await expect(page.locator(".vtool-count")).toHaveCount(0);
});
