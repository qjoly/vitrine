import { expect, expectStage, page as html, test } from "../fixtures";

test("a signed-out visitor reads a public page; a private one asks to sign in", async ({ browser, api, state }) => {
  const pub = await api.create("Launch notes", html("<h1>Public launch notes</h1>"), { visibility: "public" });
  const priv = await api.create("Private draft", html("<h1>Private draft</h1>"));
  const ctx = await browser.newContext({ baseURL: state.baseURL, storageState: { cookies: [], origins: [] } });
  const page = await ctx.newPage();
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`/a/${pub.id}`);
  await expectStage(page, "Public launch notes");
  await expect(page).toHaveURL(new RegExp(`/a/${pub.id}$`));
  await expect(page.getByRole("heading", { name: "Launch notes" })).toBeVisible();
  await expect(page.locator(".vbar").getByRole("link", { name: "Sign in" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Share" })).toHaveCount(0);
  await page.getByRole("button", { name: "Comments" }).click();
  await expect(page.locator(".composer-signin")).toBeVisible();
  await expect(page.locator(".composer textarea")).toHaveCount(0);

  await page.goto(`/a/${priv.id}`);
  await expect(page).toHaveURL(/\/login\?next=/);
  expect(errors).toEqual([]);
  await ctx.close();
});
