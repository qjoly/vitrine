import { expect, openViewer, page as html, test, toast } from "../fixtures";

test("a space gives its members access to the artifacts moved into it", async ({ page, api, pageAs }) => {
  const a = await api.create("Growth roadmap", html("<h1>Roadmap</h1>"));

  await page.goto("/");
  await page.getByRole("button", { name: "New space" }).first().click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Name").fill("Growth team");
  await form.getByRole("button", { name: "Create space" }).click();
  await expect(page).toHaveURL(/\/s\/\w+$/);
  await expect(page.getByRole("heading", { name: "Growth team" })).toBeVisible();

  await page.getByRole("button", { name: "1 member" }).click();
  const members = page.getByRole("dialog");
  await members.getByPlaceholder("Add people by name or email, or a group…").fill("bob");
  await members.getByRole("option", { name: /Bob Builder/ }).click();
  await expect(members.locator(".share-item").filter({ hasText: "Bob Builder" }).getByLabel("Role")).toHaveValue("viewer");
  await members.getByRole("button", { name: "Done" }).click();

  await openViewer(page, a.id);
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: "Move to space…" }).click();
  const move = page.getByRole("dialog");
  await move.getByRole("radio", { name: /Growth team/ }).click();
  await move.getByRole("button", { name: "Move" }).click();
  await expect(toast(page, "Moved to “Growth team”")).toBeVisible();

  const bob = await pageAs("bob");
  await bob.goto("/");
  await bob.getByRole("navigation", { name: "Spaces" }).getByRole("link", { name: "Growth team" }).click();
  await expect(bob.getByRole("link", { name: "Growth roadmap" }).first()).toBeVisible();
  expect((await api.get(a.id)).space).toMatchObject({ name: "Growth team" });
});

test("the space dialog's icon picker opens above it and takes Escape first", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "New space" }).first().click();
  const form = page.getByRole("dialog");
  const choose = form.getByRole("button", { name: "Choose an icon" });

  await choose.click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(form).toBeVisible();

  await choose.click();
  await page.getByRole("button", { name: "Use 🚀" }).click();
  await expect(choose).toHaveText("🚀");
});
