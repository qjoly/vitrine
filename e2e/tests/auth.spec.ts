import { expect, expectStage, page as html, test } from "../fixtures";

test("password sign-in returns to the requested page", async ({ browser, api, state }) => {
  const a = await api.create("Deep link", html("<h1>Deep link target</h1>"));
  // A signed-out context: this test is the suite's only browser login.
  const ctx = await browser.newContext({ baseURL: state.baseURL, storageState: { cookies: [], origins: [] } });
  const page = await ctx.newPage();

  await page.goto(`/a/${a.id}`);
  await expect(page).toHaveURL(/\/login\?next=/);

  await page.getByLabel("Email").fill(state.users.admin.email);
  await page.getByLabel("Password").fill("not-the-password");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toBeVisible();

  await page.getByLabel("Password").fill(state.users.admin.password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL(new RegExp(`/a/${a.id}$`));
  await expectStage(page, "Deep link target");
  await ctx.close();
});
